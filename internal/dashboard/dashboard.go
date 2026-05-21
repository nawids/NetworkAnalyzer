package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// Querier is the subset of the Store interface required by the Dashboard.
type Querier interface {
	Query(from, to time.Time) ([]types.ProbeResult, error)
}

// Dashboard serves the web UI and JSON API for probe data.
type Dashboard struct {
	store  Querier
	config *config.Config
}

// NewDashboard creates a Dashboard backed by the given store and config.
func NewDashboard(store Querier, cfg *config.Config) *Dashboard {
	return &Dashboard{store: store, config: cfg}
}

// Start begins serving HTTP on the configured port (default 8080).
// It blocks until ctx is cancelled, then shuts down gracefully.
func (d *Dashboard) Start(ctx context.Context) error {
	port := d.config.DashboardPort
	if port == 0 {
		port = 8080
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", d.handleIndex)
	mux.HandleFunc("/api/probes", d.handleProbes)
	mux.HandleFunc("/api/stats", d.handleStats)

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: mux,
	}

	// Shut down when ctx is cancelled.
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Printf("dashboard: shutdown error: %v", err)
		}
	}()

	log.Printf("dashboard: listening on :%d", port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("dashboard: listen: %w", err)
	}
	return nil
}

// parseTimeRange extracts and validates the "from" and "to" RFC3339 query
// parameters. Returns 400 if either is missing or unparseable.
func parseTimeRange(w http.ResponseWriter, r *http.Request) (from, to time.Time, ok bool) {
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")

	if fromStr == "" || toStr == "" {
		http.Error(w, `{"error":"missing required query params: from, to (RFC3339)"}`, http.StatusBadRequest)
		return
	}

	var err error
	from, err = time.Parse(time.RFC3339, fromStr)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid 'from' param: %s"}`, err.Error()), http.StatusBadRequest)
		return
	}

	to, err = time.Parse(time.RFC3339, toStr)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid 'to' param: %s"}`, err.Error()), http.StatusBadRequest)
		return
	}

	ok = true
	return
}

// probeJSON is the JSON representation of a ProbeResult returned by /api/probes.
type probeJSON struct {
	ID            int64   `json:"id"`
	Timestamp     string  `json:"timestamp"`
	DownloadMbps  float64 `json:"download_mbps"`
	UploadMbps    float64 `json:"upload_mbps"`
	LatencyMs     float64 `json:"latency_ms"`
	JitterMs      float64 `json:"jitter_ms"`
	PacketLossPct float64 `json:"packet_loss_pct"`
	Status        string  `json:"status"`
	FailureReason string  `json:"failure_reason,omitempty"`
	EndpointURL   string  `json:"endpoint_url,omitempty"`
}

// handleProbes serves GET /api/probes?from=<RFC3339>&to=<RFC3339>.
func (d *Dashboard) handleProbes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	from, to, ok := parseTimeRange(w, r)
	if !ok {
		return
	}

	results, err := d.store.Query(from, to)
	if err != nil {
		log.Printf("dashboard: store query error: %v", err)
		http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
		return
	}

	// Build JSON-friendly slice; always return an array (never null).
	out := make([]probeJSON, 0, len(results))
	for _, r := range results {
		out = append(out, probeJSON{
			ID:            r.ID,
			Timestamp:     r.Timestamp.UTC().Format(time.RFC3339),
			DownloadMbps:  r.DownloadMbps,
			UploadMbps:    r.UploadMbps,
			LatencyMs:     r.LatencyMs,
			JitterMs:      r.JitterMs,
			PacketLossPct: r.PacketLossPct,
			Status:        string(r.Status),
			FailureReason: r.FailureReason,
			EndpointURL:   r.EndpointURL,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		log.Printf("dashboard: encode probes response: %v", err)
	}
}

// handleStats serves GET /api/stats?from=<RFC3339>&to=<RFC3339>.
func (d *Dashboard) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	from, to, ok := parseTimeRange(w, r)
	if !ok {
		return
	}

	results, err := d.store.Query(from, to)
	if err != nil {
		log.Printf("dashboard: store query error: %v", err)
		http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
		return
	}

	stats := ComputeStats(results)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		log.Printf("dashboard: encode stats response: %v", err)
	}
}

// handleIndex serves the HTML dashboard page.
func (d *Dashboard) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, dashboardHTML)
}

// dashboardHTML is the complete single-page dashboard.
const dashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Network Quality Monitor</title>
  <script src="https://cdn.jsdelivr.net/npm/chart.js@4/dist/chart.umd.min.js"></script>
  <style>
    *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
    body { font-family: system-ui, sans-serif; background: #f5f7fa; color: #1a1a2e; }
    header { background: #16213e; color: #fff; padding: 1rem 2rem; display: flex; align-items: center; gap: 1rem; }
    header h1 { font-size: 1.25rem; font-weight: 600; }
    #last-updated { margin-left: auto; font-size: 0.8rem; opacity: 0.7; }
    .controls { display: flex; flex-wrap: wrap; gap: 0.5rem; padding: 1rem 2rem; background: #fff; border-bottom: 1px solid #e2e8f0; align-items: center; }
    .range-btn { padding: 0.4rem 0.9rem; border: 1px solid #cbd5e1; border-radius: 6px; background: #fff; cursor: pointer; font-size: 0.875rem; transition: background 0.15s; }
    .range-btn:hover, .range-btn.active { background: #3b82f6; color: #fff; border-color: #3b82f6; }
    .custom-range { display: flex; gap: 0.5rem; align-items: center; flex-wrap: wrap; }
    .custom-range label { font-size: 0.875rem; }
    .custom-range input[type="datetime-local"] { padding: 0.35rem 0.6rem; border: 1px solid #cbd5e1; border-radius: 6px; font-size: 0.875rem; }
    .custom-range button { padding: 0.4rem 0.9rem; border: 1px solid #3b82f6; border-radius: 6px; background: #3b82f6; color: #fff; cursor: pointer; font-size: 0.875rem; }
    main { padding: 1.5rem 2rem; display: grid; gap: 1.5rem; }
    .stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 1rem; }
    .stat-card { background: #fff; border-radius: 10px; padding: 1rem; box-shadow: 0 1px 3px rgba(0,0,0,.08); }
    .stat-card h3 { font-size: 0.75rem; text-transform: uppercase; letter-spacing: .05em; color: #64748b; margin-bottom: 0.5rem; }
    .stat-row { display: flex; justify-content: space-between; font-size: 0.85rem; margin-bottom: 0.2rem; }
    .stat-row span:first-child { color: #64748b; }
    .stat-row span:last-child { font-weight: 600; }
    .charts-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(480px, 1fr)); gap: 1.5rem; }
    .chart-card { background: #fff; border-radius: 10px; padding: 1.25rem; box-shadow: 0 1px 3px rgba(0,0,0,.08); }
    .chart-card h3 { font-size: 0.9rem; font-weight: 600; margin-bottom: 1rem; color: #334155; }
    .chart-wrap { position: relative; height: 220px; }
    #empty-state { text-align: center; padding: 3rem; color: #94a3b8; font-size: 1rem; display: none; }
    #empty-state svg { display: block; margin: 0 auto 1rem; }
  </style>
</head>
<body>
<header>
  <h1>&#127760; Network Quality Monitor</h1>
  <span id="last-updated"></span>
</header>

<div class="controls">
  <button class="range-btn active" data-range="1h">Last 1h</button>
  <button class="range-btn" data-range="24h">Last 24h</button>
  <button class="range-btn" data-range="7d">Last 7d</button>
  <button class="range-btn" data-range="30d">Last 30d</button>
  <div class="custom-range">
    <label>From <input type="datetime-local" id="custom-from" /></label>
    <label>To <input type="datetime-local" id="custom-to" /></label>
    <button id="custom-apply">Apply</button>
  </div>
</div>

<main>
  <div class="stats-grid" id="stats-grid">
    <!-- populated by JS -->
  </div>

  <div id="empty-state">
    <svg width="48" height="48" fill="none" viewBox="0 0 24 24" stroke="#cbd5e1" stroke-width="1.5">
      <path stroke-linecap="round" stroke-linejoin="round" d="M3 13.5a9 9 0 1 1 18 0M12 8v4m0 4h.01"/>
    </svg>
    No probe data for the selected time range.
  </div>

  <div class="charts-grid" id="charts-grid">
    <div class="chart-card"><h3>Download Speed (Mbps)</h3><div class="chart-wrap"><canvas id="chart-download"></canvas></div></div>
    <div class="chart-card"><h3>Upload Speed (Mbps)</h3><div class="chart-wrap"><canvas id="chart-upload"></canvas></div></div>
    <div class="chart-card"><h3>Latency (ms)</h3><div class="chart-wrap"><canvas id="chart-latency"></canvas></div></div>
    <div class="chart-card"><h3>Jitter (ms)</h3><div class="chart-wrap"><canvas id="chart-jitter"></canvas></div></div>
    <div class="chart-card"><h3>Packet Loss (%)</h3><div class="chart-wrap"><canvas id="chart-packetloss"></canvas></div></div>
  </div>
</main>

<script>
(function () {
  'use strict';

  // ── State ──────────────────────────────────────────────────────────────────
  let currentFrom  = null;
  let currentTo    = null;
  let currentRange = null; // preset key ('1h','24h','7d','30d') or null for custom
  let refreshTimer = null;

  // 1h → refresh every 60s so new probes appear promptly; others every 30s.
  const REFRESH_MS = { '1h': 60_000, '24h': 30_000, '7d': 30_000, '30d': 30_000 };
  function refreshInterval() { return REFRESH_MS[currentRange] ?? 30_000; }

  // ── Colour palette for per-endpoint lines ─────────────────────────────────
  const PALETTE = [
    '#3b82f6', '#10b981', '#f59e0b', '#8b5cf6', '#ef4444',
    '#06b6d4', '#f97316', '#84cc16', '#ec4899', '#6366f1',
  ];
  function colorFor(idx) { return PALETTE[idx % PALETTE.length]; }

  // ── Chart instances ────────────────────────────────────────────────────────
  // Speed charts (download / upload) use dynamic per-endpoint datasets.
  // Metric charts (latency / jitter / packet loss) use a single dataset.
  const speedChartIds  = { download: 'chart-download', upload: 'chart-upload' };
  const metricChartDefs = [
    { id: 'chart-latency',    field: 'latency_ms',      color: '#f59e0b' },
    { id: 'chart-jitter',     field: 'jitter_ms',       color: '#8b5cf6' },
    { id: 'chart-packetloss', field: 'packet_loss_pct', color: '#ef4444' },
  ];

  const charts = {};

  function makeEmptyChart(canvasId, showLegend) {
    const ctx = document.getElementById(canvasId).getContext('2d');
    return new Chart(ctx, {
      type: 'line',
      data: { labels: [], datasets: [] },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        plugins: { legend: { display: showLegend, position: 'bottom', labels: { font: { size: 11 }, boxWidth: 12 } } },
        scales: {
          x: { ticks: { maxTicksLimit: 8, font: { size: 11 } } },
          y: { beginAtZero: true, ticks: { font: { size: 11 } } },
        },
      },
    });
  }

  charts.download = makeEmptyChart(speedChartIds.download, true);
  charts.upload   = makeEmptyChart(speedChartIds.upload,   true);
  metricChartDefs.forEach(def => {
    charts[def.field] = makeEmptyChart(def.id, false);
  });

  // ── Helpers ────────────────────────────────────────────────────────────────
  function hostLabel(url) {
    try { return new URL(url).hostname; } catch { return url; }
  }

  function rangeFor(key) {
    const now = new Date();
    const offsets = { '1h': 3600, '24h': 86400, '7d': 604800, '30d': 2592000 };
    return { from: new Date(now - offsets[key] * 1000), to: now };
  }

  function toRFC3339(d) { return d.toISOString().replace(/\.\d{3}Z$/, 'Z'); }
  function fmt(v)        { return (v == null || isNaN(v)) ? '—' : v.toFixed(2); }

  function timeLabel(ts) {
    const d = new Date(ts);
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }

  // ── Data loading ───────────────────────────────────────────────────────────
  async function loadData(from, to) {
    currentFrom = from;
    currentTo   = to;

    const f = toRFC3339(from);
    const t = toRFC3339(to);

    const [probesRes, statsRes] = await Promise.all([
      fetch('/api/probes?from=' + encodeURIComponent(f) + '&to=' + encodeURIComponent(t)),
      fetch('/api/stats?from='  + encodeURIComponent(f) + '&to=' + encodeURIComponent(t)),
    ]);

    if (!probesRes.ok || !statsRes.ok) {
      console.error('API error', probesRes.status, statsRes.status);
      return;
    }

    const probes = await probesRes.json();
    const stats  = await statsRes.json();

    renderCharts(probes);
    renderStats(stats, probes.length);
    document.getElementById('last-updated').textContent = 'Updated ' + new Date().toLocaleTimeString();
  }

  // ── Chart rendering ────────────────────────────────────────────────────────
  function renderCharts(probes) {
    const empty = !probes || probes.length === 0;
    document.getElementById('empty-state').style.display  = empty ? 'block' : 'none';
    document.getElementById('charts-grid').style.display  = empty ? 'none'  : '';
    document.getElementById('stats-grid').style.display   = empty ? 'none'  : '';
    if (empty) return;

    renderSpeedChart(charts.download, probes, 'download_mbps');
    renderSpeedChart(charts.upload,   probes, 'upload_mbps');
    renderMetricCharts(probes);
  }

  // Build one dataset per unique endpoint_url, sharing a common time axis.
  function renderSpeedChart(chart, probes, field) {
    // Collect all unique timestamps (sorted) as the shared x-axis.
    const allTimestamps = [...new Set(probes.map(p => p.timestamp))].sort();
    chart.data.labels = allTimestamps.map(timeLabel);

    // Group probes by endpoint URL.
    const byUrl = new Map();
    probes.forEach(p => {
      const key = p.endpoint_url || 'unknown';
      if (!byUrl.has(key)) byUrl.set(key, new Map());
      byUrl.get(key).set(p.timestamp, p);
    });

    const urls = [...byUrl.keys()];
    chart.data.datasets = urls.map((url, i) => {
      const color   = colorFor(i);
      const byTs    = byUrl.get(url);
      const data    = allTimestamps.map(ts => {
        const p = byTs.get(ts);
        return p ? p[field] : null;
      });
      const pointBg = allTimestamps.map(ts => {
        const p = byTs.get(ts);
        return (p && p.status === 'failed') ? '#ef4444' : color;
      });
      // Only draw a visible dot where this endpoint actually has a measurement.
      const pointR = allTimestamps.map(ts => byTs.has(ts) ? 4 : 0);
      return {
        label:                hostLabel(url),
        data,
        borderColor:          color,
        backgroundColor:      color + '22',
        borderWidth:          2,
        pointRadius:          pointR,
        pointHoverRadius:     6,
        pointBackgroundColor: pointBg,
        tension:              0.3,
        spanGaps:             true, // draw a continuous trend line between this endpoint's points
      };
    });

    chart.update();
  }

  // Single-line charts for latency, jitter, packet loss.
  function renderMetricCharts(probes) {
    const labels = probes.map(p => timeLabel(p.timestamp));
    metricChartDefs.forEach(def => {
      const chart = charts[def.field];
      chart.data.labels = labels;
      if (chart.data.datasets.length === 0) {
        chart.data.datasets.push({
          label: def.field, data: [], borderColor: def.color,
          backgroundColor: def.color + '22', borderWidth: 2,
          pointRadius: 3, pointHoverRadius: 5, tension: 0.3,
        });
      }
      chart.data.datasets[0].data = probes.map(p => p[def.field]);
      chart.data.datasets[0].pointBackgroundColor = probes.map(p =>
        p.status === 'failed' ? '#ef4444' : def.color
      );
      chart.data.datasets[0].pointRadius = probes.map(p =>
        p.status === 'failed' ? 6 : 3
      );
      chart.update();
    });
  }

  // ── Stats rendering ────────────────────────────────────────────────────────
  function renderStats(stats, count) {
    const grid = document.getElementById('stats-grid');
    if (count === 0) { grid.innerHTML = ''; return; }

    const metrics = [
      { label: 'Download',    s: stats.Download,   unit: 'Mbps' },
      { label: 'Upload',      s: stats.Upload,     unit: 'Mbps' },
      { label: 'Latency',     s: stats.Latency,    unit: 'ms'   },
      { label: 'Jitter',      s: stats.Jitter,     unit: 'ms'   },
      { label: 'Packet Loss', s: stats.PacketLoss, unit: '%'    },
    ];

    grid.innerHTML = metrics.map(m => ` + "`" + `
      <div class="stat-card">
        <h3>${m.label}</h3>
        <div class="stat-row"><span>Min</span><span>${fmt(m.s.Min)} ${m.unit}</span></div>
        <div class="stat-row"><span>Avg</span><span>${fmt(m.s.Avg)} ${m.unit}</span></div>
        <div class="stat-row"><span>Max</span><span>${fmt(m.s.Max)} ${m.unit}</span></div>
      </div>` + "`" + `).join('') + ` + "`" + `
      <div class="stat-card">
        <h3>Probes</h3>
        <div class="stat-row"><span>Total</span><span>${stats.TotalCount}</span></div>
        <div class="stat-row"><span>Failed</span><span style="color:#ef4444">${stats.FailCount}</span></div>
        <div class="stat-row"><span>Success</span><span style="color:#10b981">${stats.TotalCount - stats.FailCount}</span></div>
      </div>` + "`" + `;
  }

  // ── Auto-refresh ───────────────────────────────────────────────────────────
  function scheduleRefresh() {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(async () => {
      const { from, to } = currentRange ? rangeFor(currentRange) : { from: currentFrom, to: currentTo };
      await loadData(from, to);
      scheduleRefresh();
    }, refreshInterval());
  }

  // ── Event wiring ───────────────────────────────────────────────────────────
  document.querySelectorAll('.range-btn[data-range]').forEach(btn => {
    btn.addEventListener('click', () => {
      document.querySelectorAll('.range-btn').forEach(b => b.classList.remove('active'));
      btn.classList.add('active');
      currentRange = btn.dataset.range;
      const { from, to } = rangeFor(currentRange);
      loadData(from, to).then(scheduleRefresh);
    });
  });

  document.getElementById('custom-apply').addEventListener('click', () => {
    const fromVal = document.getElementById('custom-from').value;
    const toVal   = document.getElementById('custom-to').value;
    if (!fromVal || !toVal) { alert('Please select both From and To dates.'); return; }
    document.querySelectorAll('.range-btn').forEach(b => b.classList.remove('active'));
    currentRange = null;
    loadData(new Date(fromVal), new Date(toVal)).then(scheduleRefresh);
  });

  // ── Initial load ───────────────────────────────────────────────────────────
  currentRange = '1h';
  const init = rangeFor(currentRange);
  loadData(init.from, init.to).then(scheduleRefresh);
})();
</script>
</body>
</html>
`
