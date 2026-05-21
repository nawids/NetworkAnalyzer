package alert

import (
	"fmt"
	"sync"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// Sender is the interface used by AlertEngine to dispatch notifications.
// Using an interface here makes the engine testable with a mock.
type Sender interface {
	Send(alert types.AlertMessage) error
}

// AlertEngine evaluates probe results against configured thresholds and
// dispatches consolidated alert emails when breaches occur.
type AlertEngine struct {
	config    *config.Config
	notifier  Sender
	lastAlert map[string]time.Time // metric name → time of last alert sent
	mu        sync.Mutex
}

// NewAlertEngine creates an AlertEngine with the given configuration and notifier.
func NewAlertEngine(cfg *config.Config, notifier Sender) *AlertEngine {
	return &AlertEngine{
		config:    cfg,
		notifier:  notifier,
		lastAlert: make(map[string]time.Time),
	}
}

// Evaluate checks the probe result against all enabled thresholds.
// For each enabled threshold that is breached and whose cooldown has elapsed,
// the breach is collected. If any qualifying breaches exist, Notifier.Send is
// called exactly once with a consolidated AlertMessage. The lastAlert map is
// updated under the mutex for every metric that is included in the alert.
func (a *AlertEngine) Evaluate(result types.ProbeResult) error {
	thresholds := a.config.Thresholds
	cooldown := time.Duration(a.config.AlertCooldownMinutes) * time.Minute

	// Collect all breaches for enabled thresholds whose cooldown has elapsed.
	var breaches []types.ThresholdBreach

	a.mu.Lock()
	now := time.Now()

	// Download: breach if measured < threshold (lower is worse).
	if thresholds.DownloadMbps.Enabled {
		if result.DownloadMbps < thresholds.DownloadMbps.Value {
			if a.cooldownElapsed("download", now, cooldown) {
				breaches = append(breaches, types.ThresholdBreach{
					Metric:    "download",
					Measured:  result.DownloadMbps,
					Threshold: thresholds.DownloadMbps.Value,
				})
			}
		}
	}

	// Upload: breach if measured < threshold (lower is worse).
	if thresholds.UploadMbps.Enabled {
		if result.UploadMbps < thresholds.UploadMbps.Value {
			if a.cooldownElapsed("upload", now, cooldown) {
				breaches = append(breaches, types.ThresholdBreach{
					Metric:    "upload",
					Measured:  result.UploadMbps,
					Threshold: thresholds.UploadMbps.Value,
				})
			}
		}
	}

	// Latency: breach if measured > threshold (higher is worse).
	if thresholds.LatencyMs.Enabled {
		if result.LatencyMs > thresholds.LatencyMs.Value {
			if a.cooldownElapsed("latency", now, cooldown) {
				breaches = append(breaches, types.ThresholdBreach{
					Metric:    "latency",
					Measured:  result.LatencyMs,
					Threshold: thresholds.LatencyMs.Value,
				})
			}
		}
	}

	// PacketLoss: breach if measured > threshold (higher is worse).
	if thresholds.PacketLossPct.Enabled {
		if result.PacketLossPct > thresholds.PacketLossPct.Value {
			if a.cooldownElapsed("packet_loss", now, cooldown) {
				breaches = append(breaches, types.ThresholdBreach{
					Metric:    "packet_loss",
					Measured:  result.PacketLossPct,
					Threshold: thresholds.PacketLossPct.Value,
				})
			}
		}
	}

	if len(breaches) == 0 {
		a.mu.Unlock()
		return nil
	}

	// Update lastAlert for every metric included in this alert.
	for _, b := range breaches {
		a.lastAlert[b.Metric] = now
	}
	a.mu.Unlock()

	// Send a single consolidated alert outside the lock.
	msg := types.AlertMessage{
		ProbeTimestamp: result.Timestamp,
		Breaches:       breaches,
	}
	if err := a.notifier.Send(msg); err != nil {
		return fmt.Errorf("alert: notifier failed: %w", err)
	}
	return nil
}

// cooldownElapsed reports whether enough time has passed since the last alert
// for the given metric. Must be called with a.mu held.
// A zero cooldown means alerts are always allowed.
func (a *AlertEngine) cooldownElapsed(metric string, now time.Time, cooldown time.Duration) bool {
	if cooldown == 0 {
		return true
	}
	last, seen := a.lastAlert[metric]
	if !seen {
		return true
	}
	return now.Sub(last) >= cooldown
}
