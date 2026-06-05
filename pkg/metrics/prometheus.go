package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

type PrometheusRegistry struct {
	requestCounter  *prometheus.CounterVec
	requestDuration *prometheus.HistogramVec
	tracker         *CardinalityTracker
}

func NewPrometheusRegistry(config Config) *PrometheusRegistry {
	return &PrometheusRegistry{
		tracker: NewCardinalityTracker(config.MaxCardinality),
		requestCounter: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "traefik_service_requests_total",
				Help: "How many HTTP requests processed, partitioned by status code and method.",
			},
			[]string{"service", "router", "method", "proto", "status"},
		),
		requestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "traefik_service_request_duration_seconds",
				Help:    "How long it took to process the request, partitioned by status code and method.",
				Buckets: []float64{0.1, 0.3, 1.2, 5.0},
			},
			[]string{"service", "router", "method", "proto", "status"},
		),
	}
}

func (p *PrometheusRegistry) Register() {
	prometheus.MustRegister(p.requestCounter)
	prometheus.MustRegister(p.requestDuration)
}

func (p *PrometheusRegistry) IsMaxCardinalityReached() bool {
	return p.tracker.Size() >= p.tracker.maxCardinality
}

func (p *PrometheusRegistry) IncrementRequestCounter(service, router, method, proto, status string, value int64) {
	buf := GetByteBuffer()
	defer PutByteBuffer(buf)

	*buf = append(*buf, service...)
	*buf = append(*buf, '|')
	*buf = append(*buf, router...)
	*buf = append(*buf, '|')
	*buf = append(*buf, method...)
	*buf = append(*buf, '|')
	*buf = append(*buf, proto...)
	*buf = append(*buf, '|')
	*buf = append(*buf, status...)

	if !p.tracker.RegisterBytes(*buf) {
		return
	}

	p.requestCounter.WithLabelValues(service, router, method, proto, status).Add(float64(value))
}

func (p *PrometheusRegistry) ObserveRequestDuration(service, router, method, proto, status string, duration float64) {
	buf := GetByteBuffer()
	defer PutByteBuffer(buf)

	*buf = append(*buf, service...)
	*buf = append(*buf, '|')
	*buf = append(*buf, router...)
	*buf = append(*buf, '|')
	*buf = append(*buf, method...)
	*buf = append(*buf, '|')
	*buf = append(*buf, proto...)
	*buf = append(*buf, '|')
	*buf = append(*buf, status...)

	if !p.tracker.RegisterBytes(*buf) {
		return
	}

	p.requestDuration.WithLabelValues(service, router, method, proto, status).Observe(duration)
}
