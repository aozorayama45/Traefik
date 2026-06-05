package main

import (
	"fmt"
	"net/http"

	"github.com/aozorayama45/Traefik/pkg/metrics"
	metricsMiddleware "github.com/aozorayama45/Traefik/pkg/middlewares/metrics"
)

func main() {
	fmt.Println("Starting Traefik Metrics Optimization Demo...")

	config := metrics.Config{
		MaxCardinality: 10000,
	}
	registry := metrics.NewPrometheusRegistry(config)
	registry.Register()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Hello, Bounty Hunter!"))
	})

	handler := metricsMiddleware.NewMetricsMiddleware(registry, "demo-service", "demo-router")(mux)

	fmt.Println("Server listening on :8080")
	if err := http.ListenAndServe(":8080", handler); err != nil {
		fmt.Printf("Error starting server: %v\n", err)
	}
}
