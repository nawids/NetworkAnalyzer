package alert

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// mockSender records every AlertMessage it receives and can be configured to
// return an error.
type mockSender struct {
	mu       sync.Mutex
	calls    []types.AlertMessage
	returnErr error
}

func (m *mockSender) Send(alert types.AlertMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, alert)
	return m.returnErr
}

func (m *mockSender) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *mockSender) lastCall() types.AlertMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[len(m.calls)-1]
}

// baseConfig returns a minimal valid Config with all thresholds disabled and a
// zero cooldown so tests can opt-in to specific behaviour.
func baseConfig() *config.Config {
	return &config.Config{
		ProbeIntervalMinutes: 5,
		Endpoints: []config.EndpointConfig{
			{URL: "http://example.com", Method: "download"},
		},
		LatencyTargetHost:    "8.8.8.8",
		RetentionDays:        90,
		DashboardPort:        8080,
		AlertCooldownMinutes: 0, // no cooldown by default in tests
		Thresholds: config.ThresholdConfig{
			DownloadMbps:  config.ThresholdValue{Value: 50.0, Enabled: false},
			UploadMbps:    config.ThresholdValue{Value: 10.0, Enabled: false},
			LatencyMs:     config.ThresholdValue{Value: 100.0, Enabled: false},
			PacketLossPct: config.ThresholdValue{Value: 1.0, Enabled: false},
		},
	}
}

// probeAt returns a ProbeResult with the given timestamp and values that breach
// all thresholds defined in baseConfig (download < 50, upload < 10,
// latency > 100, packetLoss > 1).
func probeAt(ts time.Time) types.ProbeResult {
	return types.ProbeResult{
		Timestamp:     ts,
		DownloadMbps:  10.0,  // < 50 → breach
		UploadMbps:    1.0,   // < 10 → breach
		LatencyMs:     200.0, // > 100 → breach
		PacketLossPct: 5.0,   // > 1 → breach
		Status:        types.ProbeSuccess,
	}
}

// TestDisabledThresholdProducesNoAlert verifies that a disabled threshold never
// triggers an alert even when the measured value clearly breaches the limit.
func TestDisabledThresholdProducesNoAlert(t *testing.T) {
	cfg := baseConfig()
	// All thresholds remain disabled (default from baseConfig).

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	result := probeAt(time.Now())
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 0 {
		t.Errorf("expected 0 Send calls for disabled thresholds, got %d", sender.callCount())
	}
}

// TestEnabledThresholdWithBreachTriggersAlert verifies that an enabled threshold
// whose value is breached causes exactly one Send call.
func TestEnabledThresholdWithBreachTriggersAlert(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps.Enabled = true // enable only download

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	result := probeAt(time.Now())
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 1 {
		t.Fatalf("expected 1 Send call, got %d", sender.callCount())
	}

	msg := sender.lastCall()
	if len(msg.Breaches) != 1 {
		t.Fatalf("expected 1 breach in message, got %d", len(msg.Breaches))
	}
	if msg.Breaches[0].Metric != "download" {
		t.Errorf("expected breach metric 'download', got %q", msg.Breaches[0].Metric)
	}
}

// TestNoBreachProducesNoAlert verifies that when no threshold is breached the
// Notifier is never called.
func TestNoBreachProducesNoAlert(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps.Enabled = true
	cfg.Thresholds.UploadMbps.Enabled = true

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	// Values that do NOT breach the thresholds.
	result := types.ProbeResult{
		Timestamp:    time.Now(),
		DownloadMbps: 100.0, // > 50 → no breach
		UploadMbps:   20.0,  // > 10 → no breach
		Status:       types.ProbeSuccess,
	}

	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 0 {
		t.Errorf("expected 0 Send calls when no threshold breached, got %d", sender.callCount())
	}
}

// TestMultipleBreachesProduceSingleConsolidatedEmail verifies that when several
// thresholds are breached in one probe, the Notifier is called exactly once and
// the AlertMessage contains all breaches.
func TestMultipleBreachesProduceSingleConsolidatedEmail(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps.Enabled = true
	cfg.Thresholds.UploadMbps.Enabled = true
	cfg.Thresholds.LatencyMs.Enabled = true
	cfg.Thresholds.PacketLossPct.Enabled = true

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	result := probeAt(time.Now()) // all four metrics breach
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 1 {
		t.Fatalf("expected exactly 1 Send call for multiple breaches, got %d", sender.callCount())
	}

	msg := sender.lastCall()
	if len(msg.Breaches) != 4 {
		t.Errorf("expected 4 breaches in consolidated message, got %d", len(msg.Breaches))
	}
}

// TestCooldownPreventsDuplicateAlerts verifies that a second breach within the
// cooldown window does not trigger another alert.
func TestCooldownPreventsDuplicateAlerts(t *testing.T) {
	cfg := baseConfig()
	cfg.AlertCooldownMinutes = 60 // 60-minute cooldown
	cfg.Thresholds.DownloadMbps.Enabled = true

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	now := time.Now()

	// First probe — should trigger alert.
	result1 := probeAt(now)
	if err := engine.Evaluate(result1); err != nil {
		t.Fatalf("first Evaluate returned unexpected error: %v", err)
	}

	// Second probe 1 minute later — still within cooldown, should NOT alert.
	result2 := probeAt(now.Add(1 * time.Minute))
	if err := engine.Evaluate(result2); err != nil {
		t.Fatalf("second Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 1 {
		t.Errorf("expected 1 Send call (cooldown should suppress second), got %d", sender.callCount())
	}
}

// TestCooldownExpiryAllowsNewAlert verifies that once the cooldown period has
// elapsed a new breach does trigger a fresh alert.
func TestCooldownExpiryAllowsNewAlert(t *testing.T) {
	cfg := baseConfig()
	cfg.AlertCooldownMinutes = 60
	cfg.Thresholds.DownloadMbps.Enabled = true

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	now := time.Now()

	// Seed lastAlert directly to simulate a previous alert 61 minutes ago.
	engine.mu.Lock()
	engine.lastAlert["download"] = now.Add(-61 * time.Minute)
	engine.mu.Unlock()

	result := probeAt(now)
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	if sender.callCount() != 1 {
		t.Errorf("expected 1 Send call after cooldown expired, got %d", sender.callCount())
	}
}

// TestNotifierErrorPropagated verifies that an error from the Sender is
// returned by Evaluate.
func TestNotifierErrorPropagated(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps.Enabled = true

	sender := &mockSender{returnErr: errors.New("smtp: connection refused")}
	engine := NewAlertEngine(cfg, sender)

	result := probeAt(time.Now())
	err := engine.Evaluate(result)
	if err == nil {
		t.Fatal("expected error from Evaluate when Sender fails, got nil")
	}
}

// TestProbeTimestampIncludedInAlert verifies that the AlertMessage carries the
// probe's timestamp.
func TestProbeTimestampIncludedInAlert(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps.Enabled = true

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	ts := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	result := probeAt(ts)
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	msg := sender.lastCall()
	if !msg.ProbeTimestamp.Equal(ts) {
		t.Errorf("expected probe timestamp %v, got %v", ts, msg.ProbeTimestamp)
	}
}

// TestBreachValuesCorrectInMessage verifies that the measured and threshold
// values in the AlertMessage match the probe result and config.
func TestBreachValuesCorrectInMessage(t *testing.T) {
	cfg := baseConfig()
	cfg.Thresholds.DownloadMbps = config.ThresholdValue{Value: 50.0, Enabled: true}

	sender := &mockSender{}
	engine := NewAlertEngine(cfg, sender)

	result := types.ProbeResult{
		Timestamp:    time.Now(),
		DownloadMbps: 25.5,
		Status:       types.ProbeSuccess,
	}
	if err := engine.Evaluate(result); err != nil {
		t.Fatalf("Evaluate returned unexpected error: %v", err)
	}

	msg := sender.lastCall()
	if len(msg.Breaches) != 1 {
		t.Fatalf("expected 1 breach, got %d", len(msg.Breaches))
	}
	b := msg.Breaches[0]
	if b.Measured != 25.5 {
		t.Errorf("expected measured=25.5, got %v", b.Measured)
	}
	if b.Threshold != 50.0 {
		t.Errorf("expected threshold=50.0, got %v", b.Threshold)
	}
}
