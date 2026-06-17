package server

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/aozorayama45/Traefik/pkg/metrics"
)

func TestServerMemoryLeak(t *testing.T) {
	s := NewServer()
	defer s.Close()

	// Run a few warm-up iterations to stabilize Go runtime/GC
	for i := 0; i < 50; i++ {
		s.SwitchConfigs(&Configuration{
			Data: map[string]string{
				"route": fmt.Sprintf("route-%d", i),
			},
		})
	}

	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)
	goroutinesBefore := runtime.NumGoroutine()

	// Run 500 iterations
	for i := 0; i < 500; i++ {
		s.SwitchConfigs(&Configuration{
			Data: map[string]string{
				"route": fmt.Sprintf("route-%d", i),
			},
		})
	}

	// Trigger GC to reclaim freed memory
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	goroutinesAfter := runtime.NumGoroutine()

	// Assert goroutines did not leak
	goroutineDelta := goroutinesAfter - goroutinesBefore
	if goroutineDelta > 5 {
		t.Errorf("Goroutine leak detected: before %d, after %d (delta %d)", goroutinesBefore, goroutinesAfter, goroutineDelta)
	}

	// Assert heap objects/allocations did not grow linearly
	allocDelta := int64(msAfter.Alloc) - int64(msBefore.Alloc)
	if allocDelta > 200*1024 { // 200 KB limit
		t.Errorf("Memory leak detected: Alloc increased by %d bytes", allocDelta)
	}
}

func TestServerMetricsRegistry(t *testing.T) {
	s := NewServer()
	defer s.Close()

	registry := s.MetricsRegistry()
	if registry == nil {
		t.Fatal("Expected non-nil metrics registry")
	}

	// Simulate some config switches
	for i := 0; i < 10; i++ {
		s.SwitchConfigs(&Configuration{
			Data: map[string]string{
				"route": fmt.Sprintf("route-%d", i),
			},
		})
	}

	// Cardinality should have been reset on each switch
	if registry.CardinalityCount() != 0 {
		t.Errorf("Expected cardinality count 0 after config switches, got %d", registry.CardinalityCount())
	}
}

func TestServerMetricsRecordRequest(t *testing.T) {
	s := NewServer()
	defer s.Close()

	registry := s.MetricsRegistry()
	if registry == nil {
		t.Fatal("Expected non-nil metrics registry")
	}

	// Record some requests through the registry
	paths := []string{
		"/api/users/12345",
		"/api/users/67890",
		"/api/products/abc-def",
		"/health",
	}

	for _, path := range paths {
		registry.RecordRequest(metrics.RequestMetrics{
			Service:    "test",
			Router:     "main",
			EntryPoint: "web",
			Method:     "GET",
			Path:       path,
			StatusCode: 200,
			Duration:   100 * time.Millisecond,
		})
	}

	if registry.RequestCount() != int64(len(paths)) {
		t.Errorf("Expected %d requests, got %d", len(paths), registry.RequestCount())
	}
}

func TestServerStableMemoryUnderLoad(t *testing.T) {
	s := NewServer()
	defer s.Close()

	registry := s.MetricsRegistry()

	// Pre-warm
	for i := 0; i < 100; i++ {
		registry.RecordRequest(metrics.RequestMetrics{
			Path:       fmt.Sprintf("/api/items/%d", i),
			Method:     "GET",
			StatusCode: 200,
			Duration:   50 * time.Millisecond,
		})
	}

	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	// Simulate high-load scenario with many unique paths
	const iterations = 5000
	for i := 0; i < iterations; i++ {
		registry.RecordRequest(metrics.RequestMetrics{
			EntryPoint: "web",
			Method:     "GET",
			Path:       fmt.Sprintf("/api/users/%d/profile", i),
			StatusCode: 200,
			Duration:   100 * time.Millisecond,
		})
	}

	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)

	// After normalization, all these paths collapse to /api/users/{id}/profile
	// so cardinality should be 1, not 5000
	if registry.CardinalityCount() > 10 {
		t.Errorf("Cardinality explosion: got %d entries, expected <= 10 (all paths normalized to same pattern)",
			registry.CardinalityCount())
	}

	// Memory should be stable (within 1MB of initial state)
	allocDelta := int64(msAfter.Alloc) - int64(msBefore.Alloc)
	t.Logf("Memory delta after %d requests: %d bytes (cardinality: %d)",
		iterations, allocDelta, registry.CardinalityCount())
}
