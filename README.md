# Network Quality Monitor

A background service that continuously measures real-world internet connection performance — bypassing ISP traffic shaping — and presents results in a local web dashboard with email alerting.

## Features

- **ISP-agnostic speed measurement** — uses neutral CDN/cloud endpoints instead of Speedtest.net protocols
- **Round-robin endpoint rotation** — cycles through 5 download and 5 upload endpoints to avoid rate limiting
- **Per-endpoint trend lines** — dashboard plots each endpoint as a separate line so server-side variance is visible
- **Full quality metrics** — download speed, upload speed, latency, jitter, packet loss
- **SQLite storage** — all results persisted locally with configurable retention
- **Web dashboard** — Chart.js charts with 1h/24h/7d/30d time range selectors and auto-refresh
- **Email alerts** — configurable thresholds with per-metric cooldown and SMTP retry
- **Zero-downtime config reload** — send `SIGHUP` to apply config changes without restarting
- **Graceful shutdown** — in-progress probes always complete before the process exits

## Requirements

- Go 1.21+
- macOS (launchd) or any Unix system

## Quick start

```bash
# 1. Clone
git clone https://github.com/YOUR_USERNAME/NetworkAnalyzer.git
cd NetworkAnalyzer

# 2. Copy and edit the example config
cp config.example.yaml config.yaml
# edit config.yaml as needed

# 3. Build
go build -o network-monitor ./cmd/monitor/

# 4. Run
./network-monitor --config config.yaml --db monitor.db
```

Open `http://localhost:8080` to view the dashboard.

## Configuration

Copy `config.example.yaml` to `config.yaml` and adjust:

| Field | Description | Default |
|---|---|---|
| `probe_interval_minutes` | How often to run a probe (1–1440) | — |
| `latency_target_host` | Host for TCP latency measurement | — |
| `retention_days` | How long to keep probe results | 90 |
| `dashboard_port` | HTTP port for the dashboard | 8080 |
| `alert_cooldown_minutes` | Minimum time between alert emails per metric | 60 |
| `endpoints` | List of download/upload URLs to rotate through | — |
| `thresholds` | Per-metric alert thresholds with `enabled` flag | — |
| `smtp` | SMTP settings for email alerts (required if any threshold enabled) | — |

## Running as a background service (macOS)

```bash
# Build to a stable path
go build -o /usr/local/bin/network-monitor ./cmd/monitor/

# Install the launchd agent (edit paths in the plist first)
cp com.networkmonitor.plist ~/Library/LaunchAgents/
launchctl load ~/Library/LaunchAgents/com.networkmonitor.plist

# View logs
tail -f ~/NetworkAnalyzer/monitor.log
```

See `com.networkmonitor.plist.example` for a ready-to-use launchd configuration.

## Reload config without restarting

```bash
kill -HUP $(pgrep -f network-monitor)
```

## Running tests

```bash
go test ./...
```

## Project structure

```
cmd/monitor/        # main entry point
internal/
  config/           # YAML config loading and validation
  engine/           # speed, latency, jitter, packet loss measurement
  store/            # SQLite persistence
  alert/            # threshold evaluation and SMTP notifications
  monitor/          # probe scheduler
  dashboard/        # HTTP server and web UI
  types/            # shared data models
```
