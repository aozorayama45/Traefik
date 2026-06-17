package metrics

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// InfluxDBProvider implements a push-based metrics exporter for InfluxDB.
// It features a bounded queue to prevent memory bloat under backpressure.
type InfluxDBProvider struct {
	config InfluxDBConfig

	queue     chan *MetricEntry
	overflow  int64
	done      chan struct{}
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewInfluxDBProvider creates a new InfluxDBProvider.
func NewInfluxDBProvider(config InfluxDBConfig) *InfluxDBProvider {
	if config.QueueSize <= 0 {
		config.QueueSize = 10000
	}
	if config.PushInterval <= 0 {
		config.PushInterval = 10 * time.Second
	}
	p := &InfluxDBProvider{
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
func (i *InfluxDBProvider) Name() string { return "influxdb" }

// Record enqueues a metric entry for batch export.
// If the queue is full, the entry is dropped and overflow is tracked.
func (i *InfluxDBProvider) Record(entry *MetricEntry) {
	select {
	case i.queue <- entry:
		// Successfully enqueued
	default:
		// Queue full — drop entry to prevent unbounded memory growth
		atomic.AddInt64(&i.overflow, 1)
		ReleaseMetricEntry(entry)
	}
}

// flushLoop periodically drains the queue and formats metrics for InfluxDB.
func (i *InfluxDBProvider) flushLoop() {
	defer i.wg.Done()

	ticker := time.NewTicker(i.config.PushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-i.done:
			i.flush()
			return
		case <-ticker.C:
			i.flush()
		}
	}
}

// flush drains the queue and builds a batch payload in InfluxDB line protocol format.
// Uses pooled buffers for serialization.
func (i *InfluxDBProvider) flush() {
	n := len(i.queue)
	if n == 0 {
		return
	}

	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	database := i.config.Database

	for j := 0; j < n; j++ {
		select {
		case entry := <-i.queue:
			if entry == nil {
				continue
			}

			// InfluxDB line protocol: measurement,tag=val field=val timestamp
			sb.WriteString(entry.Name)

			// Tags
			if len(entry.Labels) > 0 {
				for k, v := range entry.Labels {
					sb.WriteString(",")
					sb.WriteString(k)
					sb.WriteString("=")
					sb.WriteString(escapeInfluxTag(v))
				}
			}

			// Fields
			sb.WriteString(" ")
			switch entry.Type {
			case MetricTypeCounter:
				sb.WriteString(fmt.Sprintf("value=%.0f", entry.Value))
			case MetricTypeGauge:
				sb.WriteString(fmt.Sprintf("value=%.0f", entry.Value))
			case MetricTypeHistogram:
				sb.WriteString(fmt.Sprintf("value=%.6f", entry.Value))
			}

			// Timestamp in nanoseconds
			sb.WriteString(fmt.Sprintf(" %d", time.Now().UnixNano()))
			sb.WriteString("\n")

			ReleaseMetricEntry(entry)
		default:
			return
		}
	}

	// In production, this would POST to InfluxDB HTTP API
	_ = database
	_ = sb.String()
}

// OverflowCount returns how many metrics were dropped due to queue fullness.
func (i *InfluxDBProvider) OverflowCount() int64 {
	return atomic.LoadInt64(&i.overflow)
}

// QueueLength returns the current number of items in the queue.
func (i *InfluxDBProvider) QueueLength() int {
	return len(i.queue)
}

// Stop gracefully shuts down the provider, performing a final flush.
func (i *InfluxDBProvider) Stop() {
	close(i.done)
	i.wg.Wait()
}

// escapeInfluxTag escapes special characters in InfluxDB tag values.
func escapeInfluxTag(v string) string {
	sb := AcquireBuilder()
	defer ReleaseBuilder(sb)

	for _, c := range v {
		switch c {
		case ',', '=', ' ':
			sb.WriteRune('\\')
			sb.WriteRune(c)
		default:
			sb.WriteRune(c)
		}
	}
	return sb.String()
}
