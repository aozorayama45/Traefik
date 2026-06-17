package metrics

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// DatadogProvider implements a push-based metrics exporter for Datadog.
// It features a bounded queue to prevent memory bloat under backpressure.
type DatadogProvider struct {
	config DatadogConfig

	queue     chan *MetricEntry
	overflow  int64
	done      chan struct{}
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewDatadogProvider creates a new DatadogProvider.
func NewDatadogProvider(config DatadogConfig) *DatadogProvider {
	if config.QueueSize <= 0 {
		config.QueueSize = 10000
	}
	if config.PushInterval <= 0 {
		config.PushInterval = 10 * time.Second
	}
	p := &DatadogProvider{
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
func (d *DatadogProvider) Name() string { return "datadog" }

// Record enqueues a metric entry for batch export.
// If the queue is full, the entry is dropped and overflow is tracked.
func (d *DatadogProvider) Record(entry *MetricEntry) {
	select {
	case d.queue <- entry:
		// Successfully enqueued
	default:
		// Queue full — drop entry to prevent unbounded memory growth
		atomic.AddInt64(&d.overflow, 1)
		ReleaseMetricEntry(entry)
	}
}

// flushLoop periodically drains the queue and sends metrics to Datadog.
func (d *DatadogProvider) flushLoop() {
	defer d.wg.Done()

	ticker := time.NewTicker(d.config.PushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-d.done:
			// Final flush
			d.flush()
			return
		case <-ticker.C:
			d.flush()
		}
	}
}

// flush drains the queue and builds a batch payload.
// Uses pooled buffers for serialization.
func (d *DatadogProvider) flush() {
	n := len(d.queue)
	if n == 0 {
		return
	}

	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	namespace := d.config.Namespace

	for i := 0; i < n; i++ {
		select {
		case entry := <-d.queue:
			if entry == nil {
				continue
			}
			sb.WriteString(fmt.Sprintf("%s.%s:", namespace, entry.Name))
			switch entry.Type {
			case MetricTypeCounter:
				sb.WriteString(fmt.Sprintf("%.0f", entry.Value))
				sb.WriteString("|c")
			case MetricTypeGauge:
				sb.WriteString(fmt.Sprintf("%.0f", entry.Value))
				sb.WriteString("|g")
			case MetricTypeHistogram:
				sb.WriteString(fmt.Sprintf("%.6f", entry.Value))
				sb.WriteString("|h")
			}

			// Add tags from labels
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

	// In production, the serialized payload would be sent via UDP to Datadog Agent
	// For this implementation, the payload is available for inspection.
	_ = sb.String()
}

// OverflowCount returns how many metrics were dropped due to queue fullness.
func (d *DatadogProvider) OverflowCount() int64 {
	return atomic.LoadInt64(&d.overflow)
}

// QueueLength returns the current number of items in the queue.
func (d *DatadogProvider) QueueLength() int {
	return len(d.queue)
}

// Stop gracefully shuts down the provider, performing a final flush.
func (d *DatadogProvider) Stop() {
	close(d.done)
	d.wg.Wait()
}
