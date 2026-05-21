package dashboard

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// ── Fake store ────────────────────────────────────────────────────────────────

type fakeStore struct {
	results []types.ProbeResult
	err     error
}

func (f *fakeStore) Query(from, to time.Time) ([]types.ProbeResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.results, nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func newTestDashboard(store Querier) *Dashboard {
	cfg := &config.Config{DashboardPort: 8080}
	return NewDashboard(store, cfg)
}

func validTimeParams() string {
	from := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	return "?from=" + from + "&to=" + to
}

// ── /api/probes tests ─────────────────────────────────────────────────────────

func TestProbesEmptyTimeRange_Returns200WithEmptyArray(t *testing.T) {
	d := newTestDashboard(&fakeStore{results: []types.ProbeResult{}})

	req := httptest.NewRequest(http.MethodGet, "/api/probes"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var out []probeJSON
	if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected empty array, got %d elements", len(out))
	}
}

func TestProbesMissingFrom_Returns400(t *testing.T) {
	d := newTestDashboard(&fakeStore{})

	to := time.Now().UTC().Format(time.RFC3339)
	req := httptest.NewRequest(http.MethodGet, "/api/probes?to="+to, nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestProbesMissingTo_Returns400(t *testing.T) {
	d := newTestDashboard(&fakeStore{})

	from := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	req := httptest.NewRequest(http.MethodGet, "/api/probes?from="+from, nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestProbesInvalidFrom_Returns400(t *testing.T) {
	d := newTestDashboard(&fakeStore{})

	to := time.Now().UTC().Format(time.RFC3339)
	req := httptest.NewRequest(http.MethodGet, "/api/probes?from=not-a-date&to="+to, nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestProbesInvalidTo_Returns400(t *testing.T) {
	d := newTestDashboard(&fakeStore{})

	from := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	req := httptest.NewRequest(http.MethodGet, "/api/probes?from="+from+"&to=bad", nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestProbesStoreError_Returns500(t *testing.T) {
	d := newTestDashboard(&fakeStore{err: errors.New("db exploded")})

	req := httptest.NewRequest(http.MethodGet, "/api/probes"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
}

func TestProbesValidQuery_ReturnsAllFiveMetrics(t *testing.T) {
	now := time.Now().UTC()
	results := []types.ProbeResult{
		{
			ID:            1,
			Timestamp:     now,
			DownloadMbps:  100.5,
			UploadMbps:    50.25,
			LatencyMs:     12.3,
			JitterMs:      1.5,
			PacketLossPct: 0.1,
			Status:        types.ProbeSuccess,
		},
		{
			ID:            2,
			Timestamp:     now.Add(time.Minute),
			DownloadMbps:  80.0,
			UploadMbps:    40.0,
			LatencyMs:     20.0,
			JitterMs:      2.0,
			PacketLossPct: 0.5,
			Status:        types.ProbeSuccess,
		},
	}

	d := newTestDashboard(&fakeStore{results: results})

	req := httptest.NewRequest(http.MethodGet, "/api/probes"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleProbes(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var out []probeJSON
	if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 probes, got %d", len(out))
	}

	// Verify all 5 metrics are present and correct for the first probe.
	p := out[0]
	if p.DownloadMbps != 100.5 {
		t.Errorf("download_mbps: want 100.5, got %v", p.DownloadMbps)
	}
	if p.UploadMbps != 50.25 {
		t.Errorf("upload_mbps: want 50.25, got %v", p.UploadMbps)
	}
	if p.LatencyMs != 12.3 {
		t.Errorf("latency_ms: want 12.3, got %v", p.LatencyMs)
	}
	if p.JitterMs != 1.5 {
		t.Errorf("jitter_ms: want 1.5, got %v", p.JitterMs)
	}
	if p.PacketLossPct != 0.1 {
		t.Errorf("packet_loss_pct: want 0.1, got %v", p.PacketLossPct)
	}
	if p.Status != "success" {
		t.Errorf("status: want success, got %v", p.Status)
	}
}

// ── /api/stats tests ──────────────────────────────────────────────────────────

func TestStatsMissingParams_Returns400(t *testing.T) {
	d := newTestDashboard(&fakeStore{})

	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	w := httptest.NewRecorder()
	d.handleStats(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestStatsStoreError_Returns500(t *testing.T) {
	d := newTestDashboard(&fakeStore{err: errors.New("db error")})

	req := httptest.NewRequest(http.MethodGet, "/api/stats"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleStats(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
}

func TestStatsCorrectMinMaxAvg(t *testing.T) {
	now := time.Now().UTC()
	results := []types.ProbeResult{
		{Timestamp: now, DownloadMbps: 10, UploadMbps: 5, LatencyMs: 20, JitterMs: 1, PacketLossPct: 0, Status: types.ProbeSuccess},
		{Timestamp: now.Add(time.Minute), DownloadMbps: 30, UploadMbps: 15, LatencyMs: 40, JitterMs: 3, PacketLossPct: 2, Status: types.ProbeSuccess},
		{Timestamp: now.Add(2 * time.Minute), DownloadMbps: 20, UploadMbps: 10, LatencyMs: 30, JitterMs: 2, PacketLossPct: 1, Status: types.ProbeFailed},
	}

	d := newTestDashboard(&fakeStore{results: results})

	req := httptest.NewRequest(http.MethodGet, "/api/stats"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleStats(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var stats types.ProbeStats
	if err := json.NewDecoder(w.Body).Decode(&stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}

	// Download: min=10, max=30, avg=20
	if stats.Download.Min != 10 {
		t.Errorf("Download.Min: want 10, got %v", stats.Download.Min)
	}
	if stats.Download.Max != 30 {
		t.Errorf("Download.Max: want 30, got %v", stats.Download.Max)
	}
	if stats.Download.Avg != 20 {
		t.Errorf("Download.Avg: want 20, got %v", stats.Download.Avg)
	}

	// Upload: min=5, max=15, avg=10
	if stats.Upload.Min != 5 {
		t.Errorf("Upload.Min: want 5, got %v", stats.Upload.Min)
	}
	if stats.Upload.Max != 15 {
		t.Errorf("Upload.Max: want 15, got %v", stats.Upload.Max)
	}
	if stats.Upload.Avg != 10 {
		t.Errorf("Upload.Avg: want 10, got %v", stats.Upload.Avg)
	}

	// Counts
	if stats.TotalCount != 3 {
		t.Errorf("TotalCount: want 3, got %v", stats.TotalCount)
	}
	if stats.FailCount != 1 {
		t.Errorf("FailCount: want 1, got %v", stats.FailCount)
	}
}

func TestStatsEmptyResults_ReturnsZeroStats(t *testing.T) {
	d := newTestDashboard(&fakeStore{results: []types.ProbeResult{}})

	req := httptest.NewRequest(http.MethodGet, "/api/stats"+validTimeParams(), nil)
	w := httptest.NewRecorder()
	d.handleStats(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var stats types.ProbeStats
	if err := json.NewDecoder(w.Body).Decode(&stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.TotalCount != 0 {
		t.Errorf("TotalCount: want 0, got %v", stats.TotalCount)
	}
}

// ── ComputeStats unit tests ───────────────────────────────────────────────────

func TestComputeStats_Empty(t *testing.T) {
	s := ComputeStats(nil)
	if s.TotalCount != 0 || s.FailCount != 0 {
		t.Errorf("expected zero stats for empty input, got %+v", s)
	}
}

func TestComputeStats_SingleResult(t *testing.T) {
	r := types.ProbeResult{
		DownloadMbps:  50, UploadMbps: 25, LatencyMs: 10,
		JitterMs: 1, PacketLossPct: 0.5, Status: types.ProbeSuccess,
	}
	s := ComputeStats([]types.ProbeResult{r})

	if s.TotalCount != 1 {
		t.Errorf("TotalCount: want 1, got %d", s.TotalCount)
	}
	if s.FailCount != 0 {
		t.Errorf("FailCount: want 0, got %d", s.FailCount)
	}
	if s.Download.Min != 50 || s.Download.Max != 50 || s.Download.Avg != 50 {
		t.Errorf("Download stats wrong: %+v", s.Download)
	}
}

func TestComputeStats_FailedProbesCounted(t *testing.T) {
	results := []types.ProbeResult{
		{Status: types.ProbeSuccess, DownloadMbps: 10, UploadMbps: 5, LatencyMs: 10, JitterMs: 1, PacketLossPct: 0},
		{Status: types.ProbeFailed, DownloadMbps: 0, UploadMbps: 0, LatencyMs: 0, JitterMs: 0, PacketLossPct: 0},
		{Status: types.ProbeFailed, DownloadMbps: 0, UploadMbps: 0, LatencyMs: 0, JitterMs: 0, PacketLossPct: 0},
	}
	s := ComputeStats(results)

	if s.TotalCount != 3 {
		t.Errorf("TotalCount: want 3, got %d", s.TotalCount)
	}
	if s.FailCount != 2 {
		t.Errorf("FailCount: want 2, got %d", s.FailCount)
	}
}

func TestComputeStats_MinLeAvgLeMax(t *testing.T) {
	results := []types.ProbeResult{
		{DownloadMbps: 10, UploadMbps: 1, LatencyMs: 5, JitterMs: 0.5, PacketLossPct: 0, Status: types.ProbeSuccess},
		{DownloadMbps: 50, UploadMbps: 5, LatencyMs: 50, JitterMs: 5, PacketLossPct: 5, Status: types.ProbeSuccess},
		{DownloadMbps: 30, UploadMbps: 3, LatencyMs: 25, JitterMs: 2.5, PacketLossPct: 2.5, Status: types.ProbeSuccess},
	}
	s := ComputeStats(results)

	check := func(name string, ms types.MetricStats) {
		t.Helper()
		if ms.Min > ms.Avg {
			t.Errorf("%s: Min (%v) > Avg (%v)", name, ms.Min, ms.Avg)
		}
		if ms.Avg > ms.Max {
			t.Errorf("%s: Avg (%v) > Max (%v)", name, ms.Avg, ms.Max)
		}
	}

	check("Download", s.Download)
	check("Upload", s.Upload)
	check("Latency", s.Latency)
	check("Jitter", s.Jitter)
	check("PacketLoss", s.PacketLoss)
}
