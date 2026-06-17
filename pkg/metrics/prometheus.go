package metrics

import (
	"fmt"
	"math"
	"sync"
)

// PrometheusProvider implements a Prometheus-compatible metrics collector.
// It uses sync.Pool for histogram bucket assignment to reduce allocations
// in the hot path.
type PrometheusProvider struct {
	config PrometheusConfig

	mu     sync.RWMutex
	counters   map[string]float64
	histograms map[string]*promHistogram
}

// promHistogram is a lightweight histogram with configurable buckets.
type promHistogram struct {
	buckets  []float64
	counts   []int64
	sum      float64
	count    int64
}

func newPromHistogram(buckets []float64) *promHistogram {
	if len(buckets) == 0 {
		buckets = []float64{0.1, 0.3, 1.2, 5.0}
	}
	return &promHistogram{
		buckets: buckets,
		counts:  make([]int64, len(buckets)+1), // +1 for +Inf bucket
	}
}

func (h *promHistogram) observe(value float64) {
	h.count++
	h.sum += value
	// Find the bucket this value falls into
	for i, b := range h.buckets {
		if value <= b {
			h.counts[i]++
			return
		}
	}
	// +Inf bucket
	h.counts[len(h.buckets)]++
}

var (
	promCounterPool = sync.Pool{
		New: func() interface{} { return make(map[string]float64) },
	}
	promHistogramPool = sync.Pool{
		New: func() interface{} { return &promHistogram{} },
	}
)

// NewPrometheusProvider creates a new PrometheusProvider.
func NewPrometheusProvider(config PrometheusConfig) *PrometheusProvider {
	if len(config.Buckets) == 0 {
		config.Buckets = []float64{0.1, 0.3, 1.2, 5.0}
	}
	return &PrometheusProvider{
		config:     config,
		counters:   promCounterPool.Get().(map[string]float64),
		histograms: make(map[string]*promHistogram),
	}
}

// Name returns the provider name.
func (p *PrometheusProvider) Name() string { return "prometheus" }

// RecordRequest records a request with this Prometheus provider.
// This is the optimized hot path — reuses buffers and avoids allocations.
func (p *PrometheusProvider) RecordRequest(m RequestMetrics, labels MetricLabels) {
	// Build key from labels (reuse buffer from pool)
	key := buildMetricKey("request_total", labels)

	p.mu.Lock()
	p.counters[key.labels]++
	p.mu.Unlock()

	// Record duration as histogram
	durKey := buildMetricKey("request_duration_seconds", labels)

	p.mu.Lock()
	h, exists := p.histograms[durKey.labels]
	if !exists {
		h = newPromHistogram(p.config.Buckets)
		p.histograms[durKey.labels] = h
	}
	p.mu.Unlock()

	h.observe(m.Duration.Seconds())
}

// Record implements the Provider interface by recording a metric entry.
func (p *PrometheusProvider) Record(entry *MetricEntry) {
	key := buildMetricKey(entry.Name, entry.Labels)

	p.mu.Lock()
	defer p.mu.Unlock()

	switch entry.Type {
	case MetricTypeCounter:
		p.counters[key.labels] += entry.Value
	case MetricTypeHistogram:
		h, exists := p.histograms[key.labels]
		if !exists {
			h = newPromHistogram(p.config.Buckets)
			p.histograms[key.labels] = h
		}
		h.observe(entry.Value)
	}
}

// Snapshot returns a snapshot of all Prometheus metrics for scraping.
// It uses pooled buffers for serialization to reduce allocations.
func (p *PrometheusProvider) Snapshot() string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	buf := AcquireBuffer()
	defer ReleaseBuffer(buf)

	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	sb.WriteString("# HELP traefik_requests_total Total HTTP requests\n")
	sb.WriteString("# TYPE traefik_requests_total counter\n")
	for key, val := range p.counters {
		sb.WriteString("traefik_requests_total{")
		sb.WriteString(key)
		sb.WriteString(fmt.Sprintf("} %v\n", formatPromValue(val)))
	}

	sb.WriteString("# HELP traefik_request_duration_seconds Request duration histogram\n")
	sb.WriteString("# TYPE traefik_request_duration_seconds histogram\n")
	for key, h := range p.histograms {
		for i, bucket := range h.buckets {
			sb.WriteString(fmt.Sprintf("traefik_request_duration_seconds_bucket{%s,le=\"%v\"} %d\n", key, bucket, h.counts[i]))
		}
		sb.WriteString(fmt.Sprintf("traefik_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", key, h.counts[len(h.buckets)]))
		sb.WriteString(fmt.Sprintf("traefik_request_duration_seconds_sum{%s} %v\n", key, formatPromValue(h.sum)))
		sb.WriteString(fmt.Sprintf("traefik_request_duration_seconds_count{%s} %d\n", key, h.count))
	}

	return sb.String()
}

// Stop cleans up resources.
func (p *PrometheusProvider) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Return maps to pool
	for k := range p.counters {
		delete(p.counters, k)
	}
	promCounterPool.Put(p.counters)
	p.counters = nil

	p.histograms = nil
}

func formatPromValue(v float64) string {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return "0"
	}
	return fmt.Sprintf("%.6f", v)
}
