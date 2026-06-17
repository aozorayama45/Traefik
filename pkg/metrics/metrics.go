package metrics

import (
	"regexp"
	"strings"
	"sync"
)

// Pattern for detecting common dynamic path segments:
// - UUIDs: xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
// - Numeric IDs: sequences of digits
// - Hex IDs: sequences of hex characters (length >= 8)
// - Base64-like: alphanumeric strings of length >= 16
var (
	uuidPattern     = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	numericPattern  = regexp.MustCompile(`/\d+(/|$)`)
	hexPattern      = regexp.MustCompile(`/[0-9a-f]{8,}(/|$)`)
	longAlphaPattern = regexp.MustCompile(`/[a-zA-Z0-9]{16,}(/|$)`)
)

// NormalizePath converts a dynamic URL path into a template pattern.
// Example: /api/users/12345/posts/abc-def -> /api/users/{id}/posts/{id}
func NormalizePath(path string) string {
	// Apply patterns in order from most specific to least
	result := path
	result = uuidPattern.ReplaceAllString(result, "{id}")
	result = hexPattern.ReplaceAllString(result, "/{id}$1")
	result = longAlphaPattern.ReplaceAllString(result, "/{id}$1")
	result = numericPattern.ReplaceAllString(result, "/{id}$1")

	// Remove trailing slash
	result = strings.TrimSuffix(result, "/")
	if result == "" {
		result = "/"
	}
	return result
}

// sanitizeLabelValue ensures label values don't contain characters that
// would break metrics systems (Prometheus, Datadog, etc.)
func sanitizeLabelValue(v string) string {
	return strings.NewReplacer(
		`"`, `_`,
		`\`, `_`,
		"\n", `_`,
		"\r", `_`,
		".", "_",
		"-", "_",
		"/", "_",
		" ", "_",
	).Replace(v)
}

// MetricLabels is a reusable map of label key-value pairs.
// We use sync.Pool to recycle these and reduce allocations.
type MetricLabels map[string]string

var labelPool = sync.Pool{
	New: func() interface{} {
		return make(MetricLabels, 8)
	},
}

// AcquireLabels gets a MetricLabels from the pool.
func AcquireLabels() MetricLabels {
	return labelPool.Get().(MetricLabels)
}

// ReleaseLabels returns a MetricLabels to the pool after clearing it.
func ReleaseLabels(l MetricLabels) {
	for k := range l {
		delete(l, k)
	}
	labelPool.Put(l)
}

// bufferPool is a pool for byte buffers used during serialization.
var bufferPool = sync.Pool{
	New: func() interface{} {
		b := make([]byte, 0, 1024)
		return &b
	},
}

// AcquireBuffer gets a byte buffer from the pool.
func AcquireBuffer() *[]byte {
	return bufferPool.Get().(*[]byte)
}

// ReleaseBuffer returns a byte buffer to the pool after resetting.
func ReleaseBuffer(buf *[]byte) {
	*buf = (*buf)[:0]
	bufferPool.Put(buf)
}

// stringsBuilderPool is a pool for strings.Builder used in label/tag serialization.
var stringsBuilderPool = sync.Pool{
	New: func() interface{} {
		return new(strings.Builder)
	},
}

// AcquireBuilder gets a strings.Builder from the pool.
func AcquireBuilder() *strings.Builder {
	sb := stringsBuilderPool.Get().(*strings.Builder)
	sb.Reset()
	return sb
}

// ReleaseBuilder returns a strings.Builder to the pool.
func ReleaseBuilder(sb *strings.Builder) {
	sb.Reset()
	stringsBuilderPool.Put(sb)
}

// metricKey is a combination of metric name and normalized labels used to
// deduplicate high-cardinality metrics.
type metricKey struct {
	name   string
	labels string // canonical, sorted representation
}

// cardinalityTracker monitors and enforces cardinality limits.
type cardinalityTracker struct {
	mu       sync.RWMutex
	seen     map[metricKey]struct{}
	maxKeys  int
	overflow int64 // counter for dropped metric entries
}

// newCardinalityTracker creates a tracker with the given limit.
func newCardinalityTracker(limit int) *cardinalityTracker {
	if limit <= 0 {
		limit = 10000
	}
	return &cardinalityTracker{
		seen:    make(map[metricKey]struct{}, limit),
		maxKeys: limit,
	}
}

// tryTrack returns true if this metric key is within the cardinality limit.
// Returns false if the limit has been exceeded (overflow).
func (ct *cardinalityTracker) tryTrack(key metricKey) bool {
	ct.mu.RLock()
	if _, exists := ct.seen[key]; exists {
		ct.mu.RUnlock()
		return true
	}
	ct.mu.RUnlock()

	ct.mu.Lock()
	defer ct.mu.Unlock()

	// Double-check after acquiring write lock
	if _, exists := ct.seen[key]; exists {
		return true
	}

	if len(ct.seen) >= ct.maxKeys {
		ct.overflow++
		return false
	}

	ct.seen[key] = struct{}{}
	return true
}

// Reset clears all tracked keys (used when configuration changes).
func (ct *cardinalityTracker) Reset() {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ct.seen = make(map[metricKey]struct{}, ct.maxKeys)
	ct.overflow = 0
}

// OverflowCount returns the number of dropped metric entries.
func (ct *cardinalityTracker) OverflowCount() int64 {
	ct.mu.RLock()
	defer ct.mu.RUnlock()
	return ct.overflow
}

// Len returns the current number of tracked label combinations.
func (ct *cardinalityTracker) Len() int {
	ct.mu.RLock()
	defer ct.mu.RUnlock()
	return len(ct.seen)
}
