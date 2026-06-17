package metrics

import (
	"fmt"
	"testing"
	"time"
)

// BenchmarkMetrics_RecordRequest measures allocations in the hot path.
// Target: 40% reduction in allocations per request.
func BenchmarkMetrics_RecordRequest(b *testing.B) {
	cfg := DefaultConfig()
	cfg.CardinalityLimit = 100000
	registry := NewRegistry(cfg)
	registry.InitProviders()
	defer registry.Stop()

	paths := []string{
		"/api/users/12345",
		"/api/products/67890",
		"/api/orders/abc-def-ghi",
		"/static/css/main.css",
		"/health",
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		path := paths[i%len(paths)]
		registry.RecordRequest(RequestMetrics{
			Service:    "api",
			Router:     "main",
			EntryPoint: "web",
			Method:     "GET",
			Path:       fmt.Sprintf("%s?page=%d", path, i),
			StatusCode: 200,
			Duration:   50 * time.Millisecond,
		})
	}
}

// BenchmarkMetrics_NormalizePath measures allocation efficiency of path normalization.
func BenchmarkMetrics_NormalizePath(b *testing.B) {
	paths := []string{
		"/api/users/12345",
		"/api/users/550e8400-e29b-41d4-a716-446655440000",
		"/api/products/67890/posts/abc-def",
		"/health",
		"/",
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		NormalizePath(paths[i%len(paths)])
	}
}

// BenchmarkMetrics_LabelPool measures the efficiency of label pool reuse.
func BenchmarkMetrics_LabelPool(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		labels := AcquireLabels()
		labels["service"] = "api"
		labels["method"] = "GET"
		labels["path"] = "/test"
		labels["status"] = "200"
		ReleaseLabels(labels)
	}
}

// BenchmarkMetrics_BufferPool measures buffer pool efficiency.
func BenchmarkMetrics_BufferPool(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		buf := AcquireBuffer()
		*buf = append(*buf, "traefik_requests_total{service=\"api\",method=\"GET\"} 42\n"...)
		ReleaseBuffer(buf)
	}
}

// BenchmarkMetrics_DatadogProvider measures push-based provider performance.
func BenchmarkMetrics_DatadogProvider(b *testing.B) {
	config := DatadogConfig{
		QueueSize:    100000,
		PushInterval: 1 * time.Hour,
	}
	provider := NewDatadogProvider(config)
	defer provider.Stop()

	labels := AcquireLabels()
	labels["service"] = "api"
	labels["method"] = "GET"
	labels["path"] = "/test"

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		entry := AcquireMetricEntry()
		entry.Name = "request_total"
		entry.Type = MetricTypeCounter
		entry.Value = 1
		entry.Labels = labels
		provider.Record(entry)
	}

	ReleaseLabels(labels)
}

// BenchmarkMetrics_PrometheusSnapshot measures serialization efficiency.
func BenchmarkMetrics_PrometheusSnapshot(b *testing.B) {
	config := PrometheusConfig{
		Buckets: []float64{0.1, 0.3, 1.2, 5.0},
	}
	provider := NewPrometheusProvider(config)
	defer provider.Stop()

	// Pre-populate with some data
	for i := 0; i < 100; i++ {
		labels := AcquireLabels()
		labels["service"] = fmt.Sprintf("svc-%d", i)
		labels["method"] = "GET"
		labels["path"] = fmt.Sprintf("/api/%d", i)

		entry := AcquireMetricEntry()
		entry.Name = "request_total"
		entry.Type = MetricTypeCounter
		entry.Value = float64(i)
		entry.Labels = labels
		provider.Record(entry)
		ReleaseMetricEntry(entry)

		histEntry := AcquireMetricEntry()
		histEntry.Name = "request_duration_seconds"
		histEntry.Type = MetricTypeHistogram
		histEntry.Value = 0.5
		histEntry.Labels = labels
		provider.Record(histEntry)
		ReleaseMetricEntry(histEntry)
	}

	b.ResetTimer()
	b.ReportAllocs()

	for i := 0; i < b.N; i++ {
		provider.Snapshot()
	}
}
