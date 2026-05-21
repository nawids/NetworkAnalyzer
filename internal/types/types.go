// Package types defines shared data models used across all components of the
// network quality monitor.
package types

import "time"

// ProbeStatus represents the outcome of a probe execution.
type ProbeStatus string

const (
	// ProbeSuccess indicates the probe completed successfully.
	ProbeSuccess ProbeStatus = "success"
	// ProbeFailed indicates the probe failed (e.g. all endpoints unreachable).
	ProbeFailed ProbeStatus = "failed"
)

// ProbeResult holds the measurements collected during a single probe run.
type ProbeResult struct {
	ID            int64
	Timestamp     time.Time   // UTC
	DownloadMbps  float64
	UploadMbps    float64
	LatencyMs     float64
	JitterMs      float64
	PacketLossPct float64
	Status        ProbeStatus // "success" | "failed"
	FailureReason string      // empty on success
	EndpointURL   string      // URL of the endpoint used for speed measurement
}

// MetricStats holds aggregate statistics for a single metric over a time range.
type MetricStats struct {
	Min float64
	Max float64
	Avg float64
}

// ProbeStats holds aggregate statistics for all metrics over a time range.
type ProbeStats struct {
	Download   MetricStats
	Upload     MetricStats
	Latency    MetricStats
	Jitter     MetricStats
	PacketLoss MetricStats
	TotalCount int
	FailCount  int
}

// ThresholdBreach describes a single metric that exceeded its configured threshold.
type ThresholdBreach struct {
	Metric    string
	Measured  float64
	Threshold float64
}

// AlertMessage is the payload sent to the Notifier when one or more thresholds
// are breached in a single probe.
type AlertMessage struct {
	ProbeTimestamp time.Time
	Breaches       []ThresholdBreach
}
