package metrics

import (
	"net/http"
	"time"

	"github.com/aozorayama45/Traefik/pkg/metrics"
)

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func NewMetricsMiddleware(registry metrics.Registry, serviceName, routerName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			sanitizedService := metrics.SanitizePath(serviceName)
			sanitizedRouter := metrics.SanitizePath(routerName)

			rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			next.ServeHTTP(rw, r)

			duration := time.Since(start).Seconds()
			statusStr := http.StatusText(rw.statusCode)
			if statusStr == "" {
				statusStr = "Unknown"
			}

			registry.IncrementRequestCounter(sanitizedService, sanitizedRouter, r.Method, r.Proto, statusStr, 1)
			registry.ObserveRequestDuration(sanitizedService, sanitizedRouter, r.Method, r.Proto, statusStr, duration)
		})
	}
}
