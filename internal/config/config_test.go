package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTemp writes content to a temporary YAML file and returns its path.
// The file is automatically removed when the test ends.
func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writeTemp: %v", err)
	}
	return path
}

// validYAML is a minimal, fully-valid configuration used as a baseline.
const validYAML = `
probe_interval_minutes: 5
latency_target_host: "8.8.8.8"
retention_days: 90
dashboard_port: 8080
endpoints:
  - url: "https://example.com/file"
    method: download
  - url: "https://example.com/upload"
    method: upload
thresholds:
  download_mbps:
    value: 50.0
    enabled: true
  upload_mbps:
    value: 10.0
    enabled: true
  latency_ms:
    value: 100.0
    enabled: false
  packet_loss_pct:
    value: 1.0
    enabled: false
smtp:
  host: "smtp.example.com"
  port: 587
  sender: "monitor@example.com"
  recipient: "admin@example.com"
`

// TestLoadConfig_ValidConfig verifies that a well-formed config file is accepted
// and all fields are parsed correctly.
func TestLoadConfig_ValidConfig(t *testing.T) {
	path := writeTemp(t, validYAML)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if cfg.ProbeIntervalMinutes != 5 {
		t.Errorf("ProbeIntervalMinutes: want 5, got %d", cfg.ProbeIntervalMinutes)
	}
	if cfg.LatencyTargetHost != "8.8.8.8" {
		t.Errorf("LatencyTargetHost: want 8.8.8.8, got %q", cfg.LatencyTargetHost)
	}
	if cfg.RetentionDays != 90 {
		t.Errorf("RetentionDays: want 90, got %d", cfg.RetentionDays)
	}
	if cfg.DashboardPort != 8080 {
		t.Errorf("DashboardPort: want 8080, got %d", cfg.DashboardPort)
	}
	if len(cfg.Endpoints) != 2 {
		t.Errorf("Endpoints: want 2, got %d", len(cfg.Endpoints))
	}
	if cfg.SMTP.Host != "smtp.example.com" {
		t.Errorf("SMTP.Host: want smtp.example.com, got %q", cfg.SMTP.Host)
	}
}

// TestLoadConfig_Defaults verifies that optional fields default correctly when
// omitted from the config file.
func TestLoadConfig_Defaults(t *testing.T) {
	yaml := `
probe_interval_minutes: 10
latency_target_host: "1.1.1.1"
endpoints:
  - url: "https://example.com/file"
    method: download
thresholds:
  download_mbps:
    value: 0
    enabled: false
  upload_mbps:
    value: 0
    enabled: false
  latency_ms:
    value: 0
    enabled: false
  packet_loss_pct:
    value: 0
    enabled: false
`
	path := writeTemp(t, yaml)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if cfg.RetentionDays != 90 {
		t.Errorf("default RetentionDays: want 90, got %d", cfg.RetentionDays)
	}
	if cfg.DashboardPort != 8080 {
		t.Errorf("default DashboardPort: want 8080, got %d", cfg.DashboardPort)
	}
}

// TestLoadConfig_MissingFile verifies that a missing config file returns an error.
func TestLoadConfig_MissingFile(t *testing.T) {
	_, err := LoadConfig("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
	if !strings.Contains(err.Error(), "cannot read file") {
		t.Errorf("error should mention 'cannot read file', got: %v", err)
	}
}

// TestLoadConfig_UnparseableYAML verifies that malformed YAML returns an error.
func TestLoadConfig_UnparseableYAML(t *testing.T) {
	// A mapping key that appears twice causes a strict YAML decode error.
	// Using yaml.v3 with KnownFields or a deliberately broken structure.
	// A tab character at the start of a line is illegal in YAML.
	badYAML := "probe_interval_minutes: 5\n\t bad_indent: true\n"
	path := writeTemp(t, badYAML)
	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("expected error for unparseable YAML, got nil")
	}
	if !strings.Contains(err.Error(), "cannot parse YAML") {
		t.Errorf("error should mention 'cannot parse YAML', got: %v", err)
	}
}

// TestValidate_IntervalTooLow verifies that an interval below 1 is rejected.
func TestValidate_IntervalTooLow(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.ProbeIntervalMinutes = 0
	assertValidationError(t, cfg, "probe_interval_minutes")
}

// TestValidate_IntervalTooHigh verifies that an interval above 1440 is rejected.
func TestValidate_IntervalTooHigh(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.ProbeIntervalMinutes = 1441
	assertValidationError(t, cfg, "probe_interval_minutes")
}

// TestValidate_IntervalBoundaryLow verifies that interval=1 is accepted.
func TestValidate_IntervalBoundaryLow(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.ProbeIntervalMinutes = 1
	if err := cfg.Validate(); err != nil {
		t.Errorf("interval=1 should be valid, got: %v", err)
	}
}

// TestValidate_IntervalBoundaryHigh verifies that interval=1440 is accepted.
func TestValidate_IntervalBoundaryHigh(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.ProbeIntervalMinutes = 1440
	if err := cfg.Validate(); err != nil {
		t.Errorf("interval=1440 should be valid, got: %v", err)
	}
}

// TestValidate_EmptyEndpoints verifies that an empty endpoints list is rejected.
func TestValidate_EmptyEndpoints(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Endpoints = nil
	assertValidationError(t, cfg, "endpoints")
}

// TestValidate_EndpointEmptyURL verifies that an endpoint with an empty URL is rejected.
func TestValidate_EndpointEmptyURL(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Endpoints = []EndpointConfig{{URL: "", Method: "download"}}
	assertValidationError(t, cfg, "url")
}

// TestValidate_EndpointInvalidMethod verifies that an endpoint with an invalid method is rejected.
func TestValidate_EndpointInvalidMethod(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Endpoints = []EndpointConfig{{URL: "https://example.com", Method: "ftp"}}
	assertValidationError(t, cfg, "method")
}

// TestValidate_EmptyLatencyTargetHost verifies that an empty latency target host is rejected.
func TestValidate_EmptyLatencyTargetHost(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.LatencyTargetHost = ""
	assertValidationError(t, cfg, "latency_target_host")
}

// TestValidate_NegativeRetentionDays verifies that retention_days <= 0 is rejected.
func TestValidate_NegativeRetentionDays(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.RetentionDays = -1
	assertValidationError(t, cfg, "retention_days")
}

// TestValidate_ZeroRetentionDays verifies that retention_days=0 is rejected.
func TestValidate_ZeroRetentionDays(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.RetentionDays = 0
	assertValidationError(t, cfg, "retention_days")
}

// TestValidate_NegativeDashboardPort verifies that dashboard_port <= 0 is rejected.
func TestValidate_NegativeDashboardPort(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.DashboardPort = 0
	assertValidationError(t, cfg, "dashboard_port")
}

// TestValidate_NegativeDownloadThreshold verifies that a negative download threshold is rejected.
func TestValidate_NegativeDownloadThreshold(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: -1.0, Enabled: false}
	assertValidationError(t, cfg, "download_mbps")
}

// TestValidate_NegativeUploadThreshold verifies that a negative upload threshold is rejected.
func TestValidate_NegativeUploadThreshold(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.UploadMbps = ThresholdValue{Value: -0.5, Enabled: false}
	assertValidationError(t, cfg, "upload_mbps")
}

// TestValidate_NegativeLatencyThreshold verifies that a negative latency threshold is rejected.
func TestValidate_NegativeLatencyThreshold(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.LatencyMs = ThresholdValue{Value: -10.0, Enabled: false}
	assertValidationError(t, cfg, "latency_ms")
}

// TestValidate_NegativePacketLossThreshold verifies that a negative packet loss threshold is rejected.
func TestValidate_NegativePacketLossThreshold(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.PacketLossPct = ThresholdValue{Value: -5.0, Enabled: false}
	assertValidationError(t, cfg, "packet_loss_pct")
}

// TestValidate_ZeroThresholdAllowed verifies that a threshold value of 0 is accepted.
func TestValidate_ZeroThresholdAllowed(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: 0, Enabled: false}
	if err := cfg.Validate(); err != nil {
		t.Errorf("threshold value=0 should be valid, got: %v", err)
	}
}

// TestValidate_AlertingEnabledRequiresSMTP verifies that enabling a threshold
// requires SMTP to be configured.
func TestValidate_AlertingEnabledRequiresSMTP(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: 50.0, Enabled: true}
	cfg.SMTP = SMTPConfig{} // clear SMTP
	assertValidationError(t, cfg, "smtp")
}

// TestValidate_AlertingEnabledMissingSMTPPort verifies that a missing SMTP port
// is caught when alerting is enabled.
func TestValidate_AlertingEnabledMissingSMTPPort(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: 50.0, Enabled: true}
	cfg.SMTP = SMTPConfig{
		Host:      "smtp.example.com",
		Port:      0, // missing
		Sender:    "a@example.com",
		Recipient: "b@example.com",
	}
	assertValidationError(t, cfg, "smtp.port")
}

// TestValidate_AlertingEnabledMissingSMTPSender verifies that a missing SMTP sender
// is caught when alerting is enabled.
func TestValidate_AlertingEnabledMissingSMTPSender(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: 50.0, Enabled: true}
	cfg.SMTP = SMTPConfig{
		Host:      "smtp.example.com",
		Port:      587,
		Sender:    "", // missing
		Recipient: "b@example.com",
	}
	assertValidationError(t, cfg, "smtp.sender")
}

// TestValidate_AlertingEnabledMissingSMTPRecipient verifies that a missing SMTP
// recipient is caught when alerting is enabled.
func TestValidate_AlertingEnabledMissingSMTPRecipient(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.Thresholds.DownloadMbps = ThresholdValue{Value: 50.0, Enabled: true}
	cfg.SMTP = SMTPConfig{
		Host:      "smtp.example.com",
		Port:      587,
		Sender:    "a@example.com",
		Recipient: "", // missing
	}
	assertValidationError(t, cfg, "smtp.recipient")
}

// TestValidate_AllThresholdsDisabledNoSMTPRequired verifies that SMTP is not
// required when all thresholds are disabled.
func TestValidate_AllThresholdsDisabledNoSMTPRequired(t *testing.T) {
	cfg := minimalValidConfig()
	cfg.SMTP = SMTPConfig{} // no SMTP configured
	// All thresholds are disabled in minimalValidConfig, so this should pass.
	if err := cfg.Validate(); err != nil {
		t.Errorf("no SMTP required when all thresholds disabled, got: %v", err)
	}
}

// minimalValidConfig returns a Config with all required fields set to valid values
// and all thresholds disabled (so SMTP is not required).
func minimalValidConfig() *Config {
	return &Config{
		ProbeIntervalMinutes: 5,
		Endpoints: []EndpointConfig{
			{URL: "https://example.com/file", Method: "download"},
		},
		LatencyTargetHost: "8.8.8.8",
		RetentionDays:     90,
		DashboardPort:     8080,
		Thresholds: ThresholdConfig{
			DownloadMbps:  ThresholdValue{Value: 0, Enabled: false},
			UploadMbps:    ThresholdValue{Value: 0, Enabled: false},
			LatencyMs:     ThresholdValue{Value: 0, Enabled: false},
			PacketLossPct: ThresholdValue{Value: 0, Enabled: false},
		},
	}
}

// assertValidationError calls Validate on cfg and fails the test if no error is
// returned or if the error message does not contain wantSubstr.
func assertValidationError(t *testing.T, cfg *Config, wantSubstr string) {
	t.Helper()
	err := cfg.Validate()
	if err == nil {
		t.Fatalf("expected validation error containing %q, got nil", wantSubstr)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Errorf("expected error to contain %q, got: %v", wantSubstr, err)
	}
}
