// Package config handles loading and validating the application configuration
// from a YAML file.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config holds all application settings loaded from the YAML config file.
type Config struct {
	ProbeIntervalMinutes int              `yaml:"probe_interval_minutes"`
	Endpoints            []EndpointConfig `yaml:"endpoints"`
	LatencyTargetHost    string           `yaml:"latency_target_host"`
	RetentionDays        int              `yaml:"retention_days"`
	DashboardPort        int              `yaml:"dashboard_port"`
	AlertCooldownMinutes int              `yaml:"alert_cooldown_minutes"`
	Thresholds           ThresholdConfig  `yaml:"thresholds"`
	SMTP                 SMTPConfig       `yaml:"smtp"`
}

// EndpointConfig describes a single measurement endpoint.
type EndpointConfig struct {
	URL    string `yaml:"url"`
	Method string `yaml:"method"` // "download" | "upload"
}

// ThresholdConfig holds per-metric threshold settings.
type ThresholdConfig struct {
	DownloadMbps  ThresholdValue `yaml:"download_mbps"`
	UploadMbps    ThresholdValue `yaml:"upload_mbps"`
	LatencyMs     ThresholdValue `yaml:"latency_ms"`
	PacketLossPct ThresholdValue `yaml:"packet_loss_pct"`
}

// ThresholdValue pairs a numeric threshold with an enabled flag so each
// threshold can be toggled independently without losing the configured value.
type ThresholdValue struct {
	Value   float64 `yaml:"value"`
	Enabled bool    `yaml:"enabled"`
}

// SMTPConfig holds the settings required to send alert emails.
type SMTPConfig struct {
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	Sender    string `yaml:"sender"`
	Recipient string `yaml:"recipient"`
	Username  string `yaml:"username"` // optional
	Password  string `yaml:"password"` // optional
}

// LoadConfig reads the YAML file at path, parses it into a Config, applies
// defaults for optional fields, and validates all values.
// Returns a descriptive error if the file is missing, unparseable, or invalid.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: cannot read file %q: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config: cannot parse YAML in %q: %w", path, err)
	}

	// Apply defaults for optional fields.
	if cfg.RetentionDays == 0 {
		cfg.RetentionDays = 90
	}
	if cfg.DashboardPort == 0 {
		cfg.DashboardPort = 8080
	}
	if cfg.AlertCooldownMinutes == 0 {
		cfg.AlertCooldownMinutes = 60
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Validate checks all Config fields for correctness.
// Returns a descriptive error identifying the invalid field and value.
func (c *Config) Validate() error {
	// Probe interval must be in [1, 1440].
	if c.ProbeIntervalMinutes < 1 || c.ProbeIntervalMinutes > 1440 {
		return fmt.Errorf(
			"config: probe_interval_minutes must be between 1 and 1440, got %d",
			c.ProbeIntervalMinutes,
		)
	}

	// At least one endpoint is required.
	if len(c.Endpoints) == 0 {
		return fmt.Errorf("config: endpoints must not be empty")
	}

	// Each endpoint must have a non-empty URL and a valid method.
	for i, ep := range c.Endpoints {
		if ep.URL == "" {
			return fmt.Errorf("config: endpoints[%d].url must not be empty", i)
		}
		if ep.Method != "download" && ep.Method != "upload" {
			return fmt.Errorf(
				`config: endpoints[%d].method must be "download" or "upload", got %q`,
				i, ep.Method,
			)
		}
	}

	// LatencyTargetHost must be non-empty.
	if c.LatencyTargetHost == "" {
		return fmt.Errorf("config: latency_target_host must not be empty")
	}

	// RetentionDays must be positive.
	if c.RetentionDays <= 0 {
		return fmt.Errorf(
			"config: retention_days must be greater than 0, got %d",
			c.RetentionDays,
		)
	}

	// DashboardPort must be positive.
	if c.DashboardPort <= 0 {
		return fmt.Errorf(
			"config: dashboard_port must be greater than 0, got %d",
			c.DashboardPort,
		)
	}

	// All threshold values must be non-negative.
	if err := validateThreshold("thresholds.download_mbps", c.Thresholds.DownloadMbps); err != nil {
		return err
	}
	if err := validateThreshold("thresholds.upload_mbps", c.Thresholds.UploadMbps); err != nil {
		return err
	}
	if err := validateThreshold("thresholds.latency_ms", c.Thresholds.LatencyMs); err != nil {
		return err
	}
	if err := validateThreshold("thresholds.packet_loss_pct", c.Thresholds.PacketLossPct); err != nil {
		return err
	}

	// If any threshold is enabled, SMTP must be fully configured.
	if c.anyThresholdEnabled() {
		if err := c.validateSMTP(); err != nil {
			return err
		}
	}

	return nil
}

// anyThresholdEnabled reports whether at least one threshold is enabled.
func (c *Config) anyThresholdEnabled() bool {
	return c.Thresholds.DownloadMbps.Enabled ||
		c.Thresholds.UploadMbps.Enabled ||
		c.Thresholds.LatencyMs.Enabled ||
		c.Thresholds.PacketLossPct.Enabled
}

// validateThreshold checks that a single threshold value is non-negative.
func validateThreshold(field string, tv ThresholdValue) error {
	if tv.Value < 0 {
		return fmt.Errorf(
			"config: %s.value must be >= 0, got %g",
			field, tv.Value,
		)
	}
	return nil
}

// validateSMTP checks that all required SMTP fields are present.
func (c *Config) validateSMTP() error {
	if c.SMTP.Host == "" {
		return fmt.Errorf("config: smtp.host must not be empty when alerting is enabled")
	}
	if c.SMTP.Port <= 0 {
		return fmt.Errorf(
			"config: smtp.port must be greater than 0 when alerting is enabled, got %d",
			c.SMTP.Port,
		)
	}
	if c.SMTP.Sender == "" {
		return fmt.Errorf("config: smtp.sender must not be empty when alerting is enabled")
	}
	if c.SMTP.Recipient == "" {
		return fmt.Errorf("config: smtp.recipient must not be empty when alerting is enabled")
	}
	return nil
}
