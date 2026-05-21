// Package engine implements the measurement engine for the network quality monitor.
package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/network-quality-monitor/internal/config"
	"github.com/network-quality-monitor/internal/types"
)

const (
	// httpClientTimeout is the per-request timeout for download/upload operations.
	httpClientTimeout = 30 * time.Second

	// tcpDialTimeout is the per-attempt timeout for latency TCP dials.
	tcpDialTimeout = 5 * time.Second

	// latencyProbeCount is the number of TCP dial attempts per latency measurement.
	latencyProbeCount = 10

	// uploadPayloadSize is the size of the random payload used for upload tests (1 MB).
	uploadPayloadSize = 1 * 1024 * 1024
)

// MeasurementEngine executes network quality probes.
type MeasurementEngine struct {
	config      *config.Config
	client      *http.Client
	dlCounter   atomic.Uint64 // round-robin index for download endpoints
	ulCounter   atomic.Uint64 // round-robin index for upload endpoints
}

// NewMeasurementEngine creates a MeasurementEngine with the given config.
// The HTTP client is configured with a 30-second timeout.
func NewMeasurementEngine(cfg *config.Config) *MeasurementEngine {
	return &MeasurementEngine{
		config: cfg,
		client: &http.Client{
			Timeout: httpClientTimeout,
		},
	}
}

// measureDownload performs an HTTP GET to url, reads the entire response body,
// and returns the transfer speed in Mbps.
func (e *MeasurementEngine) measureDownload(ctx context.Context, url string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("measureDownload: create request: %w", err)
	}

	start := time.Now()
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("measureDownload: GET %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("measureDownload: GET %s returned status %d", url, resp.StatusCode)
	}

	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		return 0, fmt.Errorf("measureDownload: reading body from %s: %w", url, err)
	}
	elapsed := time.Since(start)

	return computeSpeedMbps(n, elapsed), nil
}

// measureUpload performs an HTTP POST with a random 1 MB payload to url and
// returns the transfer speed in Mbps.
func (e *MeasurementEngine) measureUpload(ctx context.Context, url string) (float64, error) {
	payload := make([]byte, uploadPayloadSize)
	if _, err := rand.Read(payload); err != nil {
		return 0, fmt.Errorf("measureUpload: generate payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("measureUpload: create request: %w", err)
	}
	req.ContentLength = int64(len(payload))
	req.Header.Set("Content-Type", "application/octet-stream")

	start := time.Now()
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("measureUpload: POST %s: %w", url, err)
	}
	defer resp.Body.Close()
	// Drain the response body to allow connection reuse.
	_, _ = io.Copy(io.Discard, resp.Body)
	elapsed := time.Since(start)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("measureUpload: POST %s returned status %d", url, resp.StatusCode)
	}

	return computeSpeedMbps(int64(len(payload)), elapsed), nil
}

// measureLatency dials host:80 n times via TCP and returns mean latency (ms),
// jitter (ms, as MAD), and packet loss percentage.
// If n < 10, it is raised to 10 to satisfy the ≥10 packets requirement.
func (e *MeasurementEngine) measureLatency(ctx context.Context, host string, n int) (latencyMs, jitterMs, packetLossPct float64, err error) {
	if n < latencyProbeCount {
		n = latencyProbeCount
	}

	addr := net.JoinHostPort(host, "80")
	dialer := &net.Dialer{Timeout: tcpDialTimeout}

	var samples []float64
	lost := 0

	for i := 0; i < n; i++ {
		start := time.Now()
		conn, dialErr := dialer.DialContext(ctx, "tcp", addr)
		elapsed := time.Since(start)

		if dialErr != nil {
			lost++
			continue
		}
		conn.Close()
		samples = append(samples, float64(elapsed.Milliseconds()))
	}

	// If all probes failed, the host is unreachable.
	if len(samples) == 0 {
		return 0, 0, 100, fmt.Errorf("measureLatency: host %s unreachable (all %d probes failed)", host, n)
	}

	// Compute mean latency.
	var sum float64
	for _, s := range samples {
		sum += s
	}
	latencyMs = sum / float64(len(samples))

	jitterMs = computeJitter(samples)
	packetLossPct = computePacketLoss(n, lost)

	return latencyMs, jitterMs, packetLossPct, nil
}

// RunProbe executes a full probe using one download and one upload endpoint
// selected via round-robin rotation, then measures latency.
//
// Logic:
//   - Pick the next download endpoint in rotation; try it, fall back to the
//     next one if it fails (up to len(downloadURLs) attempts).
//   - Same for upload endpoints.
//   - If no endpoint succeeds in either group → status "failed".
//   - Measure latency; if unreachable → set latency fields to 0 but keep speed.
func (e *MeasurementEngine) RunProbe(ctx context.Context) types.ProbeResult {
	result := types.ProbeResult{
		Timestamp: time.Now().UTC(),
	}

	// Partition endpoints.
	var downloadURLs, uploadURLs []string
	for _, ep := range e.config.Endpoints {
		switch ep.Method {
		case "download":
			downloadURLs = append(downloadURLs, ep.URL)
		case "upload":
			uploadURLs = append(uploadURLs, ep.URL)
		}
	}

	// --- Download: pick one endpoint via round-robin, fall back on error ---
	if len(downloadURLs) > 0 {
		speed, url, err := e.tryRotating(ctx, downloadURLs, &e.dlCounter, e.measureDownload)
		if err != nil {
			result.Status = types.ProbeFailed
			result.FailureReason = fmt.Sprintf("all download endpoints failed (last tried: %s): %v", url, err)
			return result
		}
		result.DownloadMbps = speed
		result.EndpointURL = url
	}

	// --- Upload: pick one endpoint via round-robin, fall back on error ---
	if len(uploadURLs) > 0 {
		speed, url, err := e.tryRotating(ctx, uploadURLs, &e.ulCounter, e.measureUpload)
		if err != nil {
			result.Status = types.ProbeFailed
			result.FailureReason = fmt.Sprintf("all upload endpoints failed (last tried: %s): %v", url, err)
			return result
		}
		result.UploadMbps = speed
		if result.EndpointURL == "" {
			result.EndpointURL = url
		}
	}

	// --- Latency measurement ---
	latencyMs, jitterMs, packetLossPct, latErr := e.measureLatency(ctx, e.config.LatencyTargetHost, latencyProbeCount)
	if latErr != nil {
		result.LatencyMs = 0
		result.JitterMs = 0
		result.PacketLossPct = 0
	} else {
		result.LatencyMs = latencyMs
		result.JitterMs = jitterMs
		result.PacketLossPct = packetLossPct
	}

	result.Status = types.ProbeSuccess
	return result
}

// tryRotating picks the next URL from urls using counter, tries it, and on
// failure advances through the remaining URLs until one succeeds or all fail.
// The counter always advances past the starting position so that permanently
// failing endpoints don't stall the rotation.
func (e *MeasurementEngine) tryRotating(
	ctx context.Context,
	urls []string,
	counter *atomic.Uint64,
	measure func(context.Context, string) (float64, error),
) (speed float64, usedURL string, err error) {
	n := uint64(len(urls))
	start := counter.Load()

	// Always advance the counter before attempting so the next probe starts
	// from the following slot regardless of whether this one succeeds or fails.
	counter.Store((start + 1) % n)

	for i := uint64(0); i < n; i++ {
		idx := (start + i) % n
		u := urls[idx]
		speed, err = measure(ctx, u)
		if err == nil {
			return speed, u, nil
		}
		log.Printf("engine: endpoint %s failed (%v), trying next", u, err)
	}
	return 0, urls[start], err
}


