package server

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/aozorayama45/Traefik/pkg/metrics"
	"github.com/aozorayama45/Traefik/pkg/middlewares/metrics"
	"github.com/aozorayama45/Traefik/pkg/server/router"
)

// Configuration holds the dynamic configuration data.
type Configuration struct {
	Data map[string]string
}

// Server is the main server struct with integrated metrics collection.
type Server struct {
	currentConfiguration atomic.Value // holds *Configuration
	routerManager        *router.Manager
	metricsRegistry      *metrics.Registry
	httpServer           *http.Server
	mu                   sync.Mutex
	cancel               context.CancelFunc
	ctx                  context.Context
}

// NewServer creates and initializes a new Server with metrics support.
func NewServer() *Server {
	ctx, cancel := context.WithCancel(context.Background())

	// Initialize metrics with default configuration
	cfg := metrics.DefaultConfig()
	registry := metrics.NewRegistry(cfg)

	s := &Server{
		routerManager:   router.NewManager(),
		metricsRegistry: registry,
		ctx:             ctx,
		cancel:          cancel,
	}
	s.currentConfiguration.Store(&Configuration{})

	// Create a simple HTTP handler that wraps the router with metrics middleware
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Wrap with metrics middleware
	handler := middlewares.NewMetricsMiddleware(registry, mux)

	s.httpServer = &http.Server{
		Handler: handler,
	}

	return s
}

// MetricsRegistry returns the metrics registry for inspection.
func (s *Server) MetricsRegistry() *metrics.Registry {
	return s.metricsRegistry
}

// SwitchConfigs updates the server configuration and cleans up old resources.
func (s *Server) SwitchConfigs(newConfig *Configuration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Store the new configuration
	s.currentConfiguration.Store(newConfig)

	// Update the router manager with the new configuration
	s.routerManager.Update(newConfig.Data, s.ctx)

	// Reset cardinality tracker on config switch to prevent stale entries
	s.metricsRegistry.ResetCardinality()
}

// Close stops the server and cleans up all resources.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cancel()
	s.routerManager.Close()
	s.metricsRegistry.Stop()

	if s.httpServer != nil {
		_ = s.httpServer.Close()
	}
}
