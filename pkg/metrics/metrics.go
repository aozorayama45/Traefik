package metrics

import (
	"sync"
)

// Config holds the configuration for metrics.
type Config struct {
	MaxCardinality       int
	AddEntryPointsLabels bool
	AddRoutersLabels     bool
	AddServicesLabels    bool
}

// Registry defines the interface for metrics collection.
type Registry interface {
	Register()
	IsMaxCardinalityReached() bool
	IncrementRequestCounter(service, router, method, proto, status string, value int64)
	ObserveRequestDuration(service, router, method, proto, status string, duration float64)
}

// LabelMapPool is a pool for map[string]string to reduce allocations.
var LabelMapPool = sync.Pool{
	New: func() interface{} {
		return make(map[string]string)
	},
}

// GetLabelMap gets a map from the pool.
func GetLabelMap() map[string]string {
	return LabelMapPool.Get().(map[string]string)
}

// PutLabelMap returns a map to the pool after clearing it.
func PutLabelMap(m map[string]string) {
	if m == nil {
		return
	}
	for k := range m {
		delete(m, k)
	}
	LabelMapPool.Put(m)
}

// ByteBufferPool is a pool for byte slices to reduce allocations.
var ByteBufferPool = sync.Pool{
	New: func() interface{} {
		b := make([]byte, 0, 256)
		return &b
	},
}

// GetByteBuffer gets a byte slice from the pool.
func GetByteBuffer() *[]byte {
	b := ByteBufferPool.Get().(*[]byte)
	*b = (*b)[:0]
	return b
}

// PutByteBuffer returns a byte slice to the pool.
func PutByteBuffer(b *[]byte) {
	if b == nil {
		return
	}
	*b = (*b)[:0]
	ByteBufferPool.Put(b)
}

// CardinalityTracker tracks the number of unique metric keys.
type CardinalityTracker struct {
	mu             sync.RWMutex
	keys           map[string]struct{}
	maxCardinality int
}

func NewCardinalityTracker(max int) *CardinalityTracker {
	if max <= 0 {
		max = 10000 // Default limit
	}
	return &CardinalityTracker{
		keys:           make(map[string]struct{}),
		maxCardinality: max,
	}
}

func (c *CardinalityTracker) RegisterBytes(key []byte) bool {
	c.mu.RLock()
	_, exists := c.keys[string(key)] // Compiler optimization: no allocation for map lookup!
	c.mu.RUnlock()
	if exists {
		return true
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	keyStr := string(key)
	if _, exists := c.keys[keyStr]; exists {
		return true
	}
	if len(c.keys) >= c.maxCardinality {
		return false
	}
	c.keys[keyStr] = struct{}{}
	return true
}

func (c *CardinalityTracker) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.keys)
}

// SanitizePath sanitizes dynamic segments of a path to control cardinality.
func SanitizePath(path string) string {
	if path == "" || path == "/" {
		return path
	}

	// First pass: check if we actually need to sanitize anything
	needsSanitization := false
	start := 0
	for i := 0; i <= len(path); i++ {
		if i == len(path) || path[i] == '/' {
			if i > start {
				segment := path[start:i]
				if isUUID(segment) || isNumeric(segment) {
					needsSanitization = true
					break
				}
			}
			start = i + 1
		}
	}

	if !needsSanitization {
		return path
	}

	buf := GetByteBuffer()
	defer PutByteBuffer(buf)

	start = 0
	for i := 0; i <= len(path); i++ {
		if i == len(path) || path[i] == '/' {
			if i > start {
				segment := path[start:i]
				if isUUID(segment) {
					*buf = append(*buf, "{uuid}"...)
				} else if isNumeric(segment) {
					*buf = append(*buf, "{id}"...)
				} else {
					*buf = append(*buf, segment...)
				}
			}
			if i < len(path) {
				*buf = append(*buf, '/')
			}
			start = i + 1
		}
	}
	return string(*buf)
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func isNumeric(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// MultiRegistry delegates to multiple registries.
type MultiRegistry struct {
	registries []Registry
}

func NewMultiRegistry(registries ...Registry) *MultiRegistry {
	return &MultiRegistry{registries: registries}
}

func (m *MultiRegistry) Register() {
	for _, r := range m.registries {
		r.Register()
	}
}

func (m *MultiRegistry) IsMaxCardinalityReached() bool {
	for _, r := range m.registries {
		if r.IsMaxCardinalityReached() {
			return true
		}
	}
	return false
}

func (m *MultiRegistry) IncrementRequestCounter(service, router, method, proto, status string, value int64) {
	for _, r := range m.registries {
		r.IncrementRequestCounter(service, router, method, proto, status, value)
	}
}

func (m *MultiRegistry) ObserveRequestDuration(service, router, method, proto, status string, duration float64) {
	for _, r := range m.registries {
		r.ObserveRequestDuration(service, router, method, proto, status, duration)
	}
}

// MetricPayload represents a metric data point for push exporters.
type MetricPayload struct {
	Name   string
	Value  float64
	Labels map[string]string
}

// PushExporter implements a bounded queue for push-based metrics providers.
type PushExporter struct {
	queue  chan MetricPayload
	maxBuf int
}

func NewPushExporter(maxBuf int) *PushExporter {
	if maxBuf <= 0 {
		maxBuf = 10000
	}
	return &PushExporter{
		queue:  make(chan MetricPayload, maxBuf),
		maxBuf: maxBuf,
	}
}

func (pe *PushExporter) Push(metric MetricPayload) bool {
	select {
	case pe.queue <- metric:
		return true
	default:
		// Drop metric to prevent OOM under heavy load
		PutLabelMap(metric.Labels)
		return false
	}
}
