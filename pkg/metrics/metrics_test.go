package metrics

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"/api/users/12345", "/api/users/{id}"},
		{"/api/users/550e8400-e29b-41d4-a716-446655440000", "/api/users/{id}"},
		{"/api/users/12345/posts/67890", "/api/users/{id}/posts/{id}"},
		{"/api/users/12345/comments/67890", "/api/users/{id}/comments/{id}"},
		{"/", "/"},
		{"/health", "/health"},
		{"/static/css/main.css", "/static/css/main.css"},
		{"/api/v1/products/a1b2c3d4e5f6g7h8", "/api/v1/products/{id}"},
		{"/api/v2/items/0a1b2c3d4e5f6a7b8c9d", "/api/v2/items/{id}"},
		{"/long/path/with/12345/segments/67890", "/long/path/with/{id}/segments/{id}"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := NormalizePath(tt.input)
			if got != tt.expected {
				t.Errorf("NormalizePath(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestNormalizePathPreservesStaticPaths(t *testing.T) {
	// Static paths should not be modified
	staticPaths := []string{
		"/",
		"/api",
		"/api/v1",
		"/static",
		"/health",
		"/metrics",
		"/dashboard",
		"/api/users",
	}

	for _, path := range staticPaths {
		t.Run(path, func(t *testing.T) {
			got := NormalizePath(path)
			if got != path {
				t.Errorf("NormalizePath(%q) = %q, want %q (static path should be preserved)", path, got, path)
			}
		})
	}
}

func TestSanitizeLabelValue(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"simple", "simple"},
		{"with spaces", "with_spaces"},
		{"with.dots", "with_dots"},
		{"with-dashes", "with_dashes"},
		{`with"quotes"`, "with_quotes_"},
		{"with/slashes", "with_slashes"},
		{"multi\nline", "multi_line"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := sanitizeLabelValue(tt.input)
			if got != tt.expected {
				t.Errorf("sanitizeLabelValue(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestLabelPoolReuse(t *testing.T) {
	labels := AcquireLabels()
	labels["test"] = "value"
	ReleaseLabels(labels)

	// After release, the pool should return a clean map
	reused := AcquireLabels()
	if len(reused) != 0 {
		t.Errorf("Expected clean map from pool, got %d entries", len(reused))
	}
	ReleaseLabels(reused)
}

func TestBufferPoolReuse(t *testing.T) {
	buf := AcquireBuffer()
	*buf = append(*buf, "hello world"...)
	ReleaseBuffer(buf)

	reused := AcquireBuffer()
	if len(*reused) != 0 {
		t.Errorf("Expected clean buffer from pool, got len %d", len(*reused))
	}
	ReleaseBuffer(reused)
}

func TestFormatStatusCode(t *testing.T) {
	tests := []struct {
		code     int
		expected string
	}{
		{200, "2xx"},
		{201, "2xx"},
		{301, "3xx"},
		{404, "4xx"},
		{500, "5xx"},
		{99, "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			got := formatStatusCode(tt.code)
			if got != tt.expected {
				t.Errorf("formatStatusCode(%d) = %q, want %q", tt.code, got, tt.expected)
			}
		})
	}
}

func TestCardinalityTracker(t *testing.T) {
	tracker := newCardinalityTracker(5)

	// Track 5 different keys — all should succeed
	for i := 0; i < 5; i++ {
		key := metricKey{name: "test", labels: string(rune('a' + i))}
		if !tracker.tryTrack(key) {
			t.Errorf("Expected key %d to be tracked", i)
		}
	}

	// Track the same key again — should succeed (already tracked)
	dupeKey := metricKey{name: "test", labels: "a"}
	if !tracker.tryTrack(dupeKey) {
		t.Error("Expected duplicate key to still be trackable")
	}

	// Track a 6th unique key — should be rejected (limit reached)
	overflowKey := metricKey{name: "test", labels: "z"}
	if tracker.tryTrack(overflowKey) {
		t.Error("Expected overflow key to be rejected")
	}

	if tracker.OverflowCount() != 1 {
		t.Errorf("Expected overflow count 1, got %d", tracker.OverflowCount())
	}
}

func TestCardinalityTrackerReset(t *testing.T) {
	tracker := newCardinalityTracker(3)

	tracker.tryTrack(metricKey{name: "a", labels: "1"})
	tracker.tryTrack(metricKey{name: "b", labels: "2"})
	tracker.tryTrack(metricKey{name: "c", labels: "3"})

	if tracker.Len() != 3 {
		t.Errorf("Expected 3 tracked keys, got %d", tracker.Len())
	}

	tracker.Reset()

	if tracker.Len() != 0 {
		t.Errorf("Expected 0 tracked keys after reset, got %d", tracker.Len())
	}
}

func TestRegistryRecordRequest(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CardinalityLimit = 100
	registry := NewRegistry(cfg)
	registry.InitProviders()

	// Record a request
	registry.RecordRequest(RequestMetrics{
		Service:    "api",
		Router:     "main",
		EntryPoint: "web",
		Method:     "GET",
		Path:       "/api/users/12345",
		StatusCode: 200,
		Duration:   500 * time.Millisecond,
	})

	if registry.RequestCount() != 1 {
		t.Errorf("Expected 1 request, got %d", registry.RequestCount())
	}

	if registry.CardinalityCount() != 1 {
		t.Errorf("Expected 1 cardinality entry, got %d", registry.CardinalityCount())
	}
}

func TestRegistryCardinalityLimit(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CardinalityLimit = 5
	cfg.EnablePathNormalization = false // disable normalization to trigger limit faster
	registry := NewRegistry(cfg)
	registry.InitProviders()

	// Record requests with different paths to exceed cardinality limit
	for i := 0; i < 10; i++ {
		registry.RecordRequest(RequestMetrics{
			Method:     "GET",
			Path:       "/api/users/12345",
			StatusCode: 200 + i,
			Duration:   100 * time.Millisecond,
		})
	}

	// With cardinality limit 5 and EnablePathNormalization false,
	// each status code creates a new label combination
	if registry.CardinalityCount() > 5 {
		t.Errorf("Cardinality count %d exceeds limit 5", registry.CardinalityCount())
	}
}

func TestPrometheusSnapshot(t *testing.T) {
	config := PrometheusConfig{
		Buckets: []float64{0.1, 0.5, 1.0},
	}
	provider := NewPrometheusProvider(config)
	defer provider.Stop()

	labels := AcquireLabels()
	labels["service"] = "api"
	labels["method"] = "GET"

	entry := AcquireMetricEntry()
	entry.Name = "request_total"
	entry.Type = MetricTypeCounter
	entry.Value = 1
	entry.Labels = labels
	provider.Record(entry)
	ReleaseMetricEntry(entry)

	// Record a histogram entry
	histEntry := AcquireMetricEntry()
	histEntry.Name = "request_duration_seconds"
	histEntry.Type = MetricTypeHistogram
	histEntry.Value = 0.3
	histEntry.Labels = labels
	provider.Record(histEntry)
	ReleaseMetricEntry(histEntry)

	snapshot := provider.Snapshot()
	if !strings.Contains(snapshot, "traefik_requests_total") {
		t.Error("Snapshot missing request_total metric")
	}
	if !strings.Contains(snapshot, "traefik_request_duration_seconds") {
		t.Error("Snapshot missing duration histogram")
	}
}

func TestDatadogBoundedQueue(t *testing.T) {
	config := DatadogConfig{
		QueueSize:    10,
		PushInterval: 1 * time.Hour, // prevent flush during test
	}
	provider := NewDatadogProvider(config)
	defer provider.Stop()

	// Fill the queue
	for i := 0; i < 10; i++ {
		entry := AcquireMetricEntry()
		entry.Name = "test"
		entry.Type = MetricTypeCounter
		entry.Value = float64(i)
		provider.Record(entry)
	}

	if provider.QueueLength() != 10 {
		t.Errorf("Expected queue length 10, got %d", provider.QueueLength())
	}

	// This should overflow
	overflowEntry := AcquireMetricEntry()
	overflowEntry.Name = "overflow"
	overflowEntry.Type = MetricTypeCounter
	overflowEntry.Value = 1
	provider.Record(overflowEntry)

	if provider.OverflowCount() != 1 {
		t.Errorf("Expected 1 overflow, got %d", provider.OverflowCount())
	}
}

func TestInfluxDBBoundedQueue(t *testing.T) {
	config := InfluxDBConfig{
		QueueSize:    10,
		PushInterval: 1 * time.Hour,
	}
	provider := NewInfluxDBProvider(config)
	defer provider.Stop()

	for i := 0; i < 10; i++ {
		entry := AcquireMetricEntry()
		entry.Name = "test"
		entry.Type = MetricTypeCounter
		entry.Value = float64(i)
		provider.Record(entry)
	}

	if provider.QueueLength() != 10 {
		t.Errorf("Expected queue length 10, got %d", provider.QueueLength())
	}

	overflowEntry := AcquireMetricEntry()
	overflowEntry.Name = "overflow"
	overflowEntry.Type = MetricTypeCounter
	overflowEntry.Value = 1
	provider.Record(overflowEntry)

	if provider.OverflowCount() != 1 {
		t.Errorf("Expected 1 overflow, got %d", provider.OverflowCount())
	}
}

func TestStatsDBoundedQueue(t *testing.T) {
	config := StatsDConfig{
		QueueSize:    10,
		PushInterval: 1 * time.Hour,
	}
	provider := NewStatsDProvider(config)
	defer provider.Stop()

	for i := 0; i < 10; i++ {
		entry := AcquireMetricEntry()
		entry.Name = "test"
		entry.Type = MetricTypeCounter
		entry.Value = float64(i)
		provider.Record(entry)
	}

	if provider.QueueLength() != 10 {
		t.Errorf("Expected queue length 10, got %d", provider.QueueLength())
	}

	overflowEntry := AcquireMetricEntry()
	overflowEntry.Name = "overflow"
	overflowEntry.Type = MetricTypeCounter
	overflowEntry.Value = 1
	provider.Record(overflowEntry)

	if provider.OverflowCount() != 1 {
		t.Errorf("Expected 1 overflow, got %d", provider.OverflowCount())
	}
}

func TestFormatPromValue(t *testing.T) {
	if v := formatPromValue(42.5); v != "42.500000" {
		t.Errorf("Expected 42.500000, got %s", v)
	}
	if v := formatPromValue(math.Inf(1)); v != "0" {
		t.Errorf("Expected 0 for +Inf, got %s", v)
	}
	if v := formatPromValue(math.NaN()); v != "0" {
		t.Errorf("Expected 0 for NaN, got %s", v)
	}
}

func TestInfluxTagEscaping(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"simple", "simple"},
		{"tag,with,commas", `tag\,with\,commas`},
		{"key = value", `key\ \=\ value`},
		{"normal", "normal"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := escapeInfluxTag(tt.input)
			if got != tt.expected {
				t.Errorf("escapeInfluxTag(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestRegistryStop(t *testing.T) {
	cfg := DefaultConfig()
	registry := NewRegistry(cfg)
	registry.InitProviders()

	// Record something
	registry.RecordRequest(RequestMetrics{
		Method:    "GET",
		Path:      "/test",
		Duration:   100 * time.Millisecond,
	})

	// Should not panic
	registry.Stop()
}

func TestRegistryResetCardinality(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CardinalityLimit = 100
	registry := NewRegistry(cfg)

	registry.RecordRequest(RequestMetrics{Method: "GET", Path: "/a", Duration: 100 * time.Millisecond})
	registry.RecordRequest(RequestMetrics{Method: "GET", Path: "/b", Duration: 100 * time.Millisecond})

	if registry.CardinalityCount() == 0 {
		t.Error("Expected cardinality count > 0")
	}

	registry.ResetCardinality()

	if registry.CardinalityCount() != 0 {
		t.Errorf("Expected 0 after reset, got %d", registry.CardinalityCount())
	}
}
