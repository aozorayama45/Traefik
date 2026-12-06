package server

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

func TestServerMemoryLeak(t *testing.T) {
	s := NewServer()
	defer s.Close()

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

	for i := 0; i < 500; i++ {
		s.SwitchConfigs(&Configuration{
			Data: map[string]string{
				"route": fmt.Sprintf("route-%d", i),
			},
		})
	}

	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()

	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)
	goroutinesAfter := runtime.NumGoroutine()

	goroutineDelta := goroutinesAfter - goroutinesBefore
	if goroutineDelta > 5 {
		t.Errorf("Goroutine leak detected: before %d, after %d (delta %d)", goroutinesBefore, goroutinesAfter, goroutineDelta)
	}

	allocDelta := int64(msAfter.Alloc) - int64(msBefore.Alloc)
	if allocDelta > 500*1024 {
		t.Errorf("Memory leak detected: Alloc increased by %d bytes", allocDelta)
	}
}