package metrics

import "time"

// Config holds the configuration for the metrics subsystem.
type Config struct {
	// Prometheus specific
	Prometheus PrometheusConfig `json:"prometheus,omitempty" yaml:"prometheus,omitempty"`

	// Datadog specific
	Datadog DatadogConfig `json:"datadog,omitempty" yaml:"datadog,omitempty"`

	// InfluxDB specific
	InfluxDB InfluxDBConfig `json:"influxDB,omitempty" yaml:"influxDB,omitempty"`

	// StatsD specific
	StatsD StatsDConfig `json:"statsD,omitempty" yaml:"statsD,omitempty"`

	// CardinalityLimit caps the maximum number of unique label combinations
	// tracked across all metric types. When exceeded, new label combinations
	// are silently dropped. Default: 10000
	CardinalityLimit int `json:"cardinalityLimit,omitempty" yaml:"cardinalityLimit,omitempty"`

	// EnablePathNormalization enables automatic normalization of dynamic
	// path segments (e.g., UUIDs, numeric IDs) into template patterns.
	// Default: true
	EnablePathNormalization bool `json:"enablePathNormalization,omitempty" yaml:"enablePathNormalization,omitempty"`

	// AddEntryPointsLabels controls whether entrypoint labels are added.
	AddEntryPointsLabels bool `json:"addEntryPointsLabels,omitempty" yaml:"addEntryPointsLabels,omitempty"`

	// AddRoutersLabels controls whether router labels are added.
	AddRoutersLabels bool `json:"addRoutersLabels,omitempty" yaml:"addRoutersLabels,omitempty"`

	// AddServicesLabels controls whether service labels are added.
	AddServicesLabels bool `json:"addServicesLabels,omitempty" yaml:"addServicesLabels,omitempty"`
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		CardinalityLimit:        10000,
		EnablePathNormalization: true,
		AddEntryPointsLabels:    true,
		AddRoutersLabels:        true,
		AddServicesLabels:       true,
		Prometheus: PrometheusConfig{
			Buckets:          []float64{0.1, 0.3, 1.2, 5.0},
			AddEntryPoints:   true,
			AddRouters:       true,
			AddServices:      true,
			ManualRouting:    true,
		},
		Datadog: DatadogConfig{
			Address:       "localhost:8125",
			PushInterval:  10 * time.Second,
			QueueSize:     10000,
			Namespace:     "traefik",
		},
		InfluxDB: InfluxDBConfig{
			Address:       "localhost:8086",
			Database:      "traefik",
			PushInterval:  10 * time.Second,
			QueueSize:     10000,
		},
		StatsD: StatsDConfig{
			Address:       "localhost:8125",
			PushInterval:  10 * time.Second,
			QueueSize:     10000,
			Prefix:        "traefik",
		},
	}
}

// PrometheusConfig holds configuration for the Prometheus metrics provider.
type PrometheusConfig struct {
	Buckets          []float64 `json:"buckets,omitempty" yaml:"buckets,omitempty"`
	AddEntryPoints   bool      `json:"addEntryPoints,omitempty" yaml:"addEntryPoints,omitempty"`
	AddRouters       bool      `json:"addRouters,omitempty" yaml:"addRouters,omitempty"`
	AddServices      bool      `json:"addServices,omitempty" yaml:"addServices,omitempty"`
	ManualRouting    bool      `json:"manualRouting,omitempty" yaml:"manualRouting,omitempty"`
}

// DatadogConfig holds configuration for the Datadog metrics provider.
type DatadogConfig struct {
	Address      string        `json:"address,omitempty" yaml:"address,omitempty"`
	PushInterval time.Duration `json:"pushInterval,omitempty" yaml:"pushInterval,omitempty"`
	QueueSize    int           `json:"queueSize,omitempty" yaml:"queueSize,omitempty"`
	Namespace    string        `json:"namespace,omitempty" yaml:"namespace,omitempty"`
}

// InfluxDBConfig holds configuration for the InfluxDB metrics provider.
type InfluxDBConfig struct {
	Address      string        `json:"address,omitempty" yaml:"address,omitempty"`
	Database     string        `json:"database,omitempty" yaml:"database,omitempty"`
	PushInterval time.Duration `json:"pushInterval,omitempty" yaml:"pushInterval,omitempty"`
	QueueSize    int           `json:"queueSize,omitempty" yaml:"queueSize,omitempty"`
}

// StatsDConfig holds configuration for the StatsD metrics provider.
type StatsDConfig struct {
	Address      string        `json:"address,omitempty" yaml:"address,omitempty"`
	PushInterval time.Duration `json:"pushInterval,omitempty" yaml:"pushInterval,omitempty"`
	QueueSize    int           `json:"queueSize,omitempty" yaml:"queueSize,omitempty"`
	Prefix       string        `json:"prefix,omitempty" yaml:"prefix,omitempty"`
}
