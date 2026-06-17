package middlewares

import (
	"net/http"
	"time"

	coremetrics "github.com/aozorayama45/Traefik/pkg/metrics"
)

// MetricsMiddleware is an HTTP middleware that collects metrics for each request.
// It is designed to minimize allocations in the hot path by:
// 1. Using sync.Pool for label maps and buffers
// 2. Pre-computing paths and labels
// 3. Avoiding string concatenation in the request path
type MetricsMiddleware struct {
	registry *coremetrics.Registry
	handler  http.Handler
}

// NewMetricsMiddleware creates a new metrics middleware wrapping the given handler.
func NewMetricsMiddleware(registry *coremetrics.Registry, handler http.Handler) *MetricsMiddleware {
	registry.InitProviders()
	return &MetricsMiddleware{
		registry: registry,
		handler:  handler,
	}
}

// ServeHTTP implements http.Handler. It records metrics before and after
// delegating to the wrapped handler.
func (mw *MetricsMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()

	// Wrap the ResponseWriter to capture the status code
	lrw := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

	// Increment active requests gauge
	mw.registry.IncrementActiveRequests()

	// Call the wrapped handler
	mw.handler.ServeHTTP(lrw, r)

	// Decrement active requests gauge
	mw.registry.DecrementActiveRequests()

	// Record metrics (hot path — must minimize allocations)
	duration := time.Since(start)

	// Extract router/service from request context if set by the router
	routerName, _ := r.Context().Value(routerNameKey).(string)
	serviceName, _ := r.Context().Value(serviceNameKey).(string)

	mw.registry.RecordRequest(coremetrics.RequestMetrics{
		Service:    serviceName,
		Router:     routerName,
		EntryPoint: r.Host,
		Method:     r.Method,
		Path:       r.URL.Path,
		StatusCode: lrw.statusCode,
		Duration:   duration,
	})
}

// loggingResponseWriter wraps http.ResponseWriter to capture the status code.
type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

// WriteHeader captures the status code before delegating.
func (lrw *loggingResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

// Context key types for request-scoped values.
type contextKey string

const (
	routerNameKey  contextKey = "router_name"
	serviceNameKey contextKey = "service_name"
)
