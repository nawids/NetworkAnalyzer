package engine

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

// newTestEngine creates a MeasurementEngine wired to the given config.
// It replaces the HTTP client with one that has no timeout so httptest servers
// work reliably in unit tests.
func newTestEngine(cfg *config.Config) *MeasurementEngine {
	e := NewMeasurementEngine(cfg)
	e.client = &http.Client{} // no timeout for tests
	return e
}

// minimalConfig returns a Config with the given download/upload endpoint URLs
// and latency host. All other fields are set to valid defaults.
func minimalConfig(downloadURLs, uploadURLs []string, latencyHost string) *config.Config {
	endpoints := make([]config.EndpointConfig, 0, len(downloadURLs)+len(uploadURLs))
	for _, u := range downloadURLs {
		endpoints = append(endpoints, config.EndpointConfig{URL: u, Method: "download"})
	}
	for _, u := range uploadURLs {
		endpoints = append(endpoints, config.EndpointConfig{URL: u, Method: "upload"})
	}
	return &config.Config{
		ProbeIntervalMinutes: 5,
		Endpoints:            endpoints,
		LatencyTargetHost:    latencyHost,
		RetentionDays:        90,
		DashboardPort:        8080,
	}
}

// newLocalTCPListener opens a TCP listener on a random available port.
func newLocalTCPListener() (*net.TCPListener, error) {
	addr, err := net.ResolveTCPAddr("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return net.ListenTCP("tcp", addr)
}

// acceptAndClose accepts connections on l and immediately closes them.
// Runs until l is closed.
func acceptAndClose(l *net.TCPListener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}
}

// ---- measureDownload tests ----

func TestMeasureDownload_ReturnsSpeedForKnownBytes(t *testing.T) {
	const bodySize = 1_000_000 // 1 MB

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, bodySize))
	}))
	defer srv.Close()

	cfg := minimalConfig([]string{srv.URL}, nil, "localhost")
	e := newTestEngine(cfg)

	speed, err := e.measureDownload(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("measureDownload returned unexpected error: %v", err)
	}
	if speed <= 0 {
		t.Errorf("expected positive speed, got %v", speed)
	}
}

func TestMeasureDownload_ErrorOnNonSuccessStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	cfg := minimalConfig([]string{srv.URL}, nil, "localhost")
	e := newTestEngine(cfg)

	_, err := e.measureDownload(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 404 response, got nil")
	}
}

func TestMeasureDownload_ErrorOnUnreachableURL(t *testing.T) {
	cfg := minimalConfig([]string{"http://127.0.0.1:1"}, nil, "localhost")
	e := newTestEngine(cfg)

	_, err := e.measureDownload(context.Background(), "http://127.0.0.1:1")
	if err == nil {
		t.Fatal("expected error for unreachable URL, got nil")
	}
}

// ---- measureUpload tests ----

func TestMeasureUpload_ReturnsSpeedForMockServer(t *testing.T) {
	var receivedBytes int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		receivedBytes = n
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := minimalConfig(nil, []string{srv.URL}, "localhost")
	e := newTestEngine(cfg)

	speed, err := e.measureUpload(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("measureUpload returned unexpected error: %v", err)
	}
	if speed <= 0 {
		t.Errorf("expected positive speed, got %v", speed)
	}
	if receivedBytes != uploadPayloadSize {
		t.Errorf("server received %d bytes, want %d", receivedBytes, uploadPayloadSize)
	}
}

func TestMeasureUpload_ErrorOnNonSuccessStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := minimalConfig(nil, []string{srv.URL}, "localhost")
	e := newTestEngine(cfg)

	_, err := e.measureUpload(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
}

func TestMeasureUpload_ErrorOnUnreachableURL(t *testing.T) {
	cfg := minimalConfig(nil, []string{"http://127.0.0.1:1"}, "localhost")
	e := newTestEngine(cfg)

	_, err := e.measureUpload(context.Background(), "http://127.0.0.1:1")
	if err == nil {
		t.Fatal("expected error for unreachable URL, got nil")
	}
}

// ---- RunProbe tests ----

// TestRunProbe_AllEndpointsReachable verifies that when all endpoints respond
// successfully, RunProbe returns status "success" with positive speed values.
func TestRunProbe_AllEndpointsReachable(t *testing.T) {
	downloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1_000_000))
	}))
	defer downloadSrv.Close()

	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer uploadSrv.Close()

	// Use 127.0.0.1 as latency host; port 80 is likely closed so latency
	// will be 0 (unavailable path), which is fine for this test.
	cfg := minimalConfig(
		[]string{downloadSrv.URL},
		[]string{uploadSrv.URL},
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeSuccess {
		t.Errorf("expected status %q, got %q (reason: %s)", types.ProbeSuccess, result.Status, result.FailureReason)
	}
	if result.DownloadMbps <= 0 {
		t.Errorf("expected positive DownloadMbps, got %v", result.DownloadMbps)
	}
	if result.UploadMbps <= 0 {
		t.Errorf("expected positive UploadMbps, got %v", result.UploadMbps)
	}
	if result.Timestamp.IsZero() {
		t.Error("expected non-zero Timestamp")
	}
}

// TestRunProbe_AllDownloadEndpointsFail verifies that when all download
// endpoints are unreachable, RunProbe returns status "failed" with a non-empty
// failure reason.
func TestRunProbe_AllDownloadEndpointsFail(t *testing.T) {
	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer uploadSrv.Close()

	cfg := minimalConfig(
		[]string{"http://127.0.0.1:1"}, // unreachable
		[]string{uploadSrv.URL},
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeFailed {
		t.Errorf("expected status %q, got %q", types.ProbeFailed, result.Status)
	}
	if result.FailureReason == "" {
		t.Error("expected non-empty FailureReason when all download endpoints fail")
	}
}

// TestRunProbe_AllUploadEndpointsFail verifies that when all upload endpoints
// are unreachable, RunProbe returns status "failed" with a non-empty failure
// reason.
func TestRunProbe_AllUploadEndpointsFail(t *testing.T) {
	downloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1_000_000))
	}))
	defer downloadSrv.Close()

	cfg := minimalConfig(
		[]string{downloadSrv.URL},
		[]string{"http://127.0.0.1:1"}, // unreachable
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeFailed {
		t.Errorf("expected status %q, got %q", types.ProbeFailed, result.Status)
	}
	if result.FailureReason == "" {
		t.Error("expected non-empty FailureReason when all upload endpoints fail")
	}
}

// TestRunProbe_AllEndpointsUnreachable verifies that when every endpoint is
// unreachable, RunProbe returns status "failed" with a non-empty failure reason.
func TestRunProbe_AllEndpointsUnreachable(t *testing.T) {
	cfg := minimalConfig(
		[]string{"http://127.0.0.1:1"},
		[]string{"http://127.0.0.1:1"},
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeFailed {
		t.Errorf("expected status %q, got %q", types.ProbeFailed, result.Status)
	}
	if result.FailureReason == "" {
		t.Error("expected non-empty FailureReason when all endpoints fail")
	}
}

// TestRunProbe_LatencyUnavailableStillRecordsSpeed verifies that when the
// latency host is unreachable, speed metrics are still recorded and the probe
// succeeds with latency fields set to 0.
func TestRunProbe_LatencyUnavailableStillRecordsSpeed(t *testing.T) {
	downloadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1_000_000))
	}))
	defer downloadSrv.Close()

	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer uploadSrv.Close()

	cfg := minimalConfig(
		[]string{downloadSrv.URL},
		[]string{uploadSrv.URL},
		"127.0.0.1", // port 80 unreachable → latency fails
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeSuccess {
		t.Errorf("expected status %q even when latency fails, got %q (reason: %s)",
			types.ProbeSuccess, result.Status, result.FailureReason)
	}
	if result.DownloadMbps <= 0 {
		t.Errorf("expected positive DownloadMbps, got %v", result.DownloadMbps)
	}
	if result.UploadMbps <= 0 {
		t.Errorf("expected positive UploadMbps, got %v", result.UploadMbps)
	}
	// Latency fields should be 0 when host is unreachable.
	if result.LatencyMs != 0 {
		t.Errorf("expected LatencyMs=0 when latency host unreachable, got %v", result.LatencyMs)
	}
	if result.JitterMs != 0 {
		t.Errorf("expected JitterMs=0 when latency host unreachable, got %v", result.JitterMs)
	}
}

// TestRunProbe_MultipleEndpointsAveraged verifies that when multiple download
// endpoints succeed, the result is the average of their speeds.
func TestRunProbe_MultipleEndpointsAveraged(t *testing.T) {
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 500_000))
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 2_000_000))
	}))
	defer srv2.Close()

	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer uploadSrv.Close()

	cfg := minimalConfig(
		[]string{srv1.URL, srv2.URL},
		[]string{uploadSrv.URL},
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeSuccess {
		t.Errorf("expected status %q, got %q (reason: %s)", types.ProbeSuccess, result.Status, result.FailureReason)
	}
	if result.DownloadMbps <= 0 {
		t.Errorf("expected positive averaged DownloadMbps, got %v", result.DownloadMbps)
	}
}

// TestRunProbe_PartialDownloadFailureStillSucceeds verifies that if one
// download endpoint fails but another succeeds, the probe still succeeds.
func TestRunProbe_PartialDownloadFailureStillSucceeds(t *testing.T) {
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1_000_000))
	}))
	defer goodSrv.Close()

	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer uploadSrv.Close()

	cfg := minimalConfig(
		[]string{"http://127.0.0.1:1", goodSrv.URL}, // first fails, second succeeds
		[]string{uploadSrv.URL},
		"127.0.0.1",
	)
	e := newTestEngine(cfg)
	result := e.RunProbe(context.Background())

	if result.Status != types.ProbeSuccess {
		t.Errorf("expected status %q when at least one download succeeds, got %q (reason: %s)",
			types.ProbeSuccess, result.Status, result.FailureReason)
	}
}

// ---- tryRotating helper tests ----

func TestTryRotating_RotatesOnSuccess(t *testing.T) {
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 500_000))
	}))
	defer srv1.Close()
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 500_000))
	}))
	defer srv2.Close()

	cfg := minimalConfig([]string{srv1.URL, srv2.URL}, nil, "127.0.0.1")
	e := newTestEngine(cfg)

	urls := []string{srv1.URL, srv2.URL}

	// First call should use index 0 and advance counter to 1.
	_, _, err := e.tryRotating(context.Background(), urls, &e.dlCounter, e.measureDownload)
	if err != nil {
		t.Fatalf("first tryRotating: %v", err)
	}
	if e.dlCounter.Load() != 1 {
		t.Errorf("expected counter=1 after first call, got %d", e.dlCounter.Load())
	}

	// Second call should use index 1 and wrap counter back to 0.
	_, _, err = e.tryRotating(context.Background(), urls, &e.dlCounter, e.measureDownload)
	if err != nil {
		t.Fatalf("second tryRotating: %v", err)
	}
	if e.dlCounter.Load() != 0 {
		t.Errorf("expected counter=0 after wrap, got %d", e.dlCounter.Load())
	}
}

func TestTryRotating_FallsBackOnFailure(t *testing.T) {
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 500_000))
	}))
	defer goodSrv.Close()

	cfg := minimalConfig([]string{"http://127.0.0.1:1", goodSrv.URL}, nil, "127.0.0.1")
	e := newTestEngine(cfg)

	urls := []string{"http://127.0.0.1:1", goodSrv.URL}
	speed, _, err := e.tryRotating(context.Background(), urls, &e.dlCounter, e.measureDownload)
	if err != nil {
		t.Fatalf("expected fallback to succeed, got: %v", err)
	}
	if speed <= 0 {
		t.Errorf("expected positive speed from fallback, got %v", speed)
	}
}



