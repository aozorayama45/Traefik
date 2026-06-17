package metrics

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// StatsDProvider implements a push-based metrics exporter for StatsD.
// It features a bounded queue to prevent memory bloat under backpressure.
type StatsDProvider struct {
	config StatsDConfig

	queue     chan *MetricEntry
	overflow  int64
	done      chan struct{}
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewStatsDProvider creates a new StatsDProvider.
func NewStatsDProvider(config StatsDConfig) *StatsDProvider {
	if config.QueueSize <= 0 {
		config.QueueSize = 10000
	}
	if config.PushInterval <= 0 {
		config.PushInterval = 10 * time.Second
	}
	p := &StatsDProvider{
		config: config,
		queue:  make(chan *MetricEntry, config.QueueSize),
		done:   make(chan struct{}),
	}
	p.startOnce.Do(func() {
		p.wg.Add(1)
		go p.flushLoop()
	})
	return p
}

// Name returns the provider name.
func (s *StatsDProvider) Name() string { return "statsd" }

// Record enqueues a metric entry for batch export.
// If the queue is full, the entry is dropped and overflow is tracked.
func (s *StatsDProvider) Record(entry *MetricEntry) {
	select {
	case s.queue <- entry:
		// Successfully enqueued
	default:
		// Queue full — drop entry to prevent unbounded memory growth
		atomic.AddInt64(&s.overflow, 1)
		ReleaseMetricEntry(entry)
	}
}

// flushLoop periodically drains the queue.
func (s *StatsDProvider) flushLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.PushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.done:
			s.flush()
			return
		case <-ticker.C:
			s.flush()
		}
	}
}

// flush drains the queue and builds a batch payload in StatsD format.
// Uses pooled buffers for serialization.
func (s *StatsDProvider) flush() {
	n := len(s.queue)
	if n == 0 {
		return
	}

	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	prefix := s.config.Prefix

	for i := 0; i < n; i++ {
		select {
		case entry := <-s.queue:
			if entry == nil {
				continue
			}

			// StatsD format: prefix.metric_name:value|type
			sb.WriteString(prefix)
			sb.WriteString(".")
			sb.WriteString(entry.Name)
			sb.WriteString(":")

			switch entry.Type {
			case MetricTypeCounter:
				sb.WriteString(fmt.Sprintf("%.0f|g", entry.Value))
			case MetricTypeGauge:
				sb.WriteString(fmt.Sprintf("%.0f|g", entry.Value))
			case MetricTypeHistogram:
				sb.WriteString(fmt.Sprintf("%.6f|ms", entry.Value))
			}

			// Tags (StatsD format uses |#tag:value,...)
			if len(entry.Labels) > 0 {
				sb.WriteString("|#")
				first := true
				for k, v := range entry.Labels {
					if !first {
						sb.WriteString(",")
					}
					sb.WriteString(k)
					sb.WriteString(":")
					sb.WriteString(v)
					first = false
				}
			}
			sb.WriteString("\n")

			ReleaseMetricEntry(entry)
		default:
			return
		}
	}

	// In production, this would be sent via UDP to the StatsD daemon
	_ = prefix
	_ = sb.String()
}

// OverflowCount returns how many metrics were dropped due to queue fullness.
func (s *StatsDProvider) OverflowCount() int64 {
	return atomic.LoadInt64(&s.overflow)
}

// QueueLength returns the current number of items in the queue.
func (s *StatsDProvider) QueueLength() int {
	return len(s.queue)
}

// Stop gracefully shuts down the provider, performing a final flush.
func (s *StatsDProvider) Stop() {
	close(s.done)
	s.wg.Wait()
}
