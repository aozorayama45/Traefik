package metrics

import (
	"strconv"
	"testing"
)

func TestSanitizePath(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"/users/12345/profile", "/users/{id}/profile"},
		{"/users/123e4567-e89b-12d3-a456-426614174000/details", "/users/{uuid}/details"},
		{"/static/path/here", "/static/path/here"},
		{"/", "/"},
		{"", ""},
	}

	for _, test := range tests {
		actual := SanitizePath(test.input)
		if actual != test.expected {
			t.Errorf("SanitizePath(%q) = %q; want %q", test.input, actual, test.expected)
		}
	}
}

func BenchmarkMetrics(b *testing.B) {
	config := Config{
		MaxCardinality: 100000,
	}
	registry := NewPrometheusRegistry(config)

	services := make([]string, 1000)
	routers := make([]string, 1000)
	for i := 0; i < 1000; i++ {
		services[i] = "/users/" + strconv.Itoa(i) + "/profile"
		routers[i] = "/api/v1/items/" + strconv.Itoa(i)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx := i % 1000
		sanitizedService := SanitizePath(services[idx])
		sanitizedRouter := SanitizePath(routers[idx])

		registry.IncrementRequestCounter(sanitizedService, sanitizedRouter, "GET", "HTTP/1.1", "200", 1)
		registry.ObserveRequestDuration(sanitizedService, sanitizedRouter, "GET", "HTTP/1.1", "200", 0.05)
	}
}
