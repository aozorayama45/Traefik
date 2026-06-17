package metrics

import (
	"sync"
	"sync/atomic"
	"time"
)

// MetricType represents the type of metric.
type MetricType int

const (
	MetricTypeCounter MetricType = iota
	MetricTypeGauge
	MetricTypeHistogram
)

// MetricEntry represents a single metric data point with its labels.
type MetricEntry struct {
	Name   string
	Labels MetricLabels
	Value  float64
	Type   MetricType
}

var metricEntryPool = sync.Pool{
	New: func() interface{} {
		return &MetricEntry{}
	},
}

// AcquireMetricEntry gets a MetricEntry from the pool.
func AcquireMetricEntry() *MetricEntry {
	return metricEntryPool.Get().(*MetricEntry)
}

// ReleaseMetricEntry returns a MetricEntry to the pool after resetting.
func ReleaseMetricEntry(entry *MetricEntry) {
	entry.Name = ""
	entry.Labels = nil
	entry.Value = 0
	entry.Type = MetricTypeCounter
	metricEntryPool.Put(entry)
}

// RequestMetrics holds collected data for a single HTTP request.
type RequestMetrics struct {
	Service     string
	Router      string
	EntryPoint  string
	Method      string
	Path        string
	StatusCode  int
	Duration    time.Duration
	RequestSize int64
}

// Registry is the central metrics collection point.
// It is safe for concurrent use.
type Registry struct {
	config  Config
	tracker *cardinalityTracker

	// requestCount is the total number of requests processed.
	requestCount int64

	// activeGauge tracks currently in-flight requests (for Datadog/StatsD gauges).
	activeGauge int64

	// Providers
	prometheusProvider *PrometheusProvider
	datadogProvider    *DatadogProvider
	influxDBProvider   *InfluxDBProvider
	statsdProvider     *StatsDProvider

	mu   sync.RWMutex
	once sync.Once
}

// NewRegistry creates a new metrics Registry with the given configuration.
func NewRegistry(cfg Config) *Registry {
	r := &Registry{
		config:  cfg,
		tracker: newCardinalityTracker(cfg.CardinalityLimit),
	}
	return r
}

// InitProviders initializes all metric providers. Should be called after
// configuration is fully set up.
func (r *Registry) InitProviders() {
	r.once.Do(func() {
		r.prometheusProvider = NewPrometheusProvider(r.config.Prometheus)
		r.datadogProvider = NewDatadogProvider(r.config.Datadog)
		r.influxDBProvider = NewInfluxDBProvider(r.config.InfluxDB)
		r.statsdProvider = NewStatsDProvider(r.config.StatsD)
	})
}

// RecordRequest records metrics for a single HTTP request.
// It is the main hot-path entry point for metrics collection.
func (r *Registry) RecordRequest(m RequestMetrics) {
	atomic.AddInt64(&r.requestCount, 1)

	// Build canonical label key for cardinality control
	labels := AcquireLabels()
	defer ReleaseLabels(labels)

	if r.config.AddEntryPointsLabels && m.EntryPoint != "" {
		labels["entrypoint"] = sanitizeLabelValue(m.EntryPoint)
	}
	if r.config.AddRoutersLabels && m.Router != "" {
		labels["router"] = sanitizeLabelValue(m.Router)
	}
	if r.config.AddServicesLabels && m.Service != "" {
		labels["service"] = sanitizeLabelValue(m.Service)
	}

	// Normalize path to prevent high-cardinality labels from URLs
	path := m.Path
	if r.config.EnablePathNormalization {
		path = NormalizePath(path)
	}
	labels["path"] = sanitizeLabelValue(path)
	labels["method"] = sanitizeLabelValue(m.Method)
	labels["status_code"] = sanitizeLabelValue(formatStatusCode(m.StatusCode))

	// Check cardinality limit
	key := buildMetricKey("request_total", labels)
	if !r.tracker.tryTrack(key) {
		// Cardinality limit reached — drop this metric silently
		return
	}

	// Record with Prometheus if active
	if r.prometheusProvider != nil {
		r.prometheusProvider.RecordRequest(m, labels)
	}

	// Record with push-based providers
	entry := AcquireMetricEntry()
	entry.Name = "request_total"
	entry.Type = MetricTypeCounter
	entry.Value = 1
	entry.Labels = labels

	if r.datadogProvider != nil {
		r.datadogProvider.Record(entry)
	}
	if r.influxDBProvider != nil {
		r.influxDBProvider.Record(entry)
	}
	if r.statsdProvider != nil {
		r.statsdProvider.Record(entry)
	}
	ReleaseMetricEntry(entry)

	// Record duration histogram
	durationEntry := AcquireMetricEntry()
	durationEntry.Name = "request_duration_seconds"
	durationEntry.Type = MetricTypeHistogram
	durationEntry.Value = m.Duration.Seconds()
	durationEntry.Labels = labels

	if r.datadogProvider != nil {
		r.datadogProvider.Record(durationEntry)
	}
	if r.influxDBProvider != nil {
		r.influxDBProvider.Record(durationEntry)
	}
	if r.statsdProvider != nil {
		r.statsdProvider.Record(durationEntry)
	}
	ReleaseMetricEntry(durationEntry)
}

// IncrementActiveRequests increments the gauge for in-flight requests.
func (r *Registry) IncrementActiveRequests() {
	atomic.AddInt64(&r.activeGauge, 1)
}

// DecrementActiveRequests decrements the gauge for in-flight requests.
func (r *Registry) DecrementActiveRequests() {
	atomic.AddInt64(&r.activeGauge, -1)
}

// ActiveRequests returns the current count of in-flight requests.
func (r *Registry) ActiveRequests() int64 {
	return atomic.LoadInt64(&r.activeGauge)
}

// RequestCount returns the total request count.
func (r *Registry) RequestCount() int64 {
	return atomic.LoadInt64(&r.requestCount)
}

// CardinalityLimit returns the configured cardinality limit.
func (r *Registry) CardinalityLimit() int {
	return r.config.CardinalityLimit
}

// CardinalityCount returns the current number of tracked label combinations.
func (r *Registry) CardinalityCount() int {
	return r.tracker.Len()
}

// OverflowCount returns how many metrics were dropped due to cardinality limits.
func (r *Registry) OverflowCount() int64 {
	return r.tracker.OverflowCount()
}

// Stop gracefully shuts down all metric providers.
func (r *Registry) Stop() {
	if r.prometheusProvider != nil {
		r.prometheusProvider.Stop()
	}
	if r.datadogProvider != nil {
		r.datadogProvider.Stop()
	}
	if r.influxDBProvider != nil {
		r.influxDBProvider.Stop()
	}
	if r.statsdProvider != nil {
		r.statsdProvider.Stop()
	}
}

// ResetCardinality resets the cardinality tracker (useful on config reload).
func (r *Registry) ResetCardinality() {
	r.tracker.Reset()
}

// buildMetricKey creates a canonical key from metric name and labels.
func buildMetricKey(name string, labels MetricLabels) metricKey {
	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	sb.WriteString(name)
	for k, v := range labels {
		sb.WriteString(",")
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(v)
	}
	return metricKey{name: name, labels: sb.String()}
}

// formatStatusCode returns a string representation of an HTTP status code.
func formatStatusCode(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "2xx"
	case code >= 300 && code < 400:
		return "3xx"
	case code >= 400 && code < 500:
		return "4xx"
	case code >= 500:
		return "5xx"
	default:
		return "unknown"
	}
}

// Provider is the interface that all metric exporters must implement.
type Provider interface {
	Name() string
	Record(entry *MetricEntry)
	Stop()
}
