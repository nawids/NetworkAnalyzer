package store_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/network-quality-monitor/internal/store"
	"github.com/network-quality-monitor/internal/types"
)

// newTestStore creates a Store backed by a temporary SQLite file and registers
// a cleanup function that removes the file when the test finishes.
func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	s, err := store.NewStore(path)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() {
		s.Close()
		os.Remove(path)
	})
	return s
}

// makeResult returns a ProbeResult with the given timestamp and sensible
// default values for all other fields.
func makeResult(ts time.Time) types.ProbeResult {
	return types.ProbeResult{
		Timestamp:     ts.UTC(),
		DownloadMbps:  100.50,
		UploadMbps:    20.25,
		LatencyMs:     12.3,
		JitterMs:      1.5,
		PacketLossPct: 0.0,
		Status:        types.ProbeSuccess,
		FailureReason: "",
	}
}

// TestQueryNoData verifies that querying an empty store returns an empty slice
// (not nil, not an error).
func TestQueryNoData(t *testing.T) {
	s := newTestStore(t)

	from := time.Now().Add(-1 * time.Hour)
	to := time.Now()

	results, err := s.Query(from, to)
	if err != nil {
		t.Fatalf("Query on empty store returned error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

// TestQueryEmptyTimeRange verifies that a zero-width time range returns an
// empty slice.
func TestQueryEmptyTimeRange(t *testing.T) {
	s := newTestStore(t)

	now := time.Now().UTC()
	// Write a result right at 'now'.
	if err := s.Write(makeResult(now)); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Query a range where from == to (zero-width).
	past := now.Add(-1 * time.Hour)
	results, err := s.Query(past, past)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results for zero-width range, got %d", len(results))
	}
}

// TestWriteAndReadBack verifies that a written result can be read back with
// all fields intact.
func TestWriteAndReadBack(t *testing.T) {
	s := newTestStore(t)

	// Use a fixed, truncated timestamp so RFC3339 round-trip is lossless.
	ts := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	want := types.ProbeResult{
		Timestamp:     ts,
		DownloadMbps:  123.45,
		UploadMbps:    67.89,
		LatencyMs:     15.0,
		JitterMs:      2.5,
		PacketLossPct: 0.5,
		Status:        types.ProbeSuccess,
		FailureReason: "",
	}

	if err := s.Write(want); err != nil {
		t.Fatalf("Write: %v", err)
	}

	results, err := s.Query(ts.Add(-time.Second), ts.Add(time.Second))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	got := results[0]
	if !got.Timestamp.Equal(want.Timestamp) {
		t.Errorf("Timestamp: got %v, want %v", got.Timestamp, want.Timestamp)
	}
	if got.DownloadMbps != want.DownloadMbps {
		t.Errorf("DownloadMbps: got %v, want %v", got.DownloadMbps, want.DownloadMbps)
	}
	if got.UploadMbps != want.UploadMbps {
		t.Errorf("UploadMbps: got %v, want %v", got.UploadMbps, want.UploadMbps)
	}
	if got.LatencyMs != want.LatencyMs {
		t.Errorf("LatencyMs: got %v, want %v", got.LatencyMs, want.LatencyMs)
	}
	if got.JitterMs != want.JitterMs {
		t.Errorf("JitterMs: got %v, want %v", got.JitterMs, want.JitterMs)
	}
	if got.PacketLossPct != want.PacketLossPct {
		t.Errorf("PacketLossPct: got %v, want %v", got.PacketLossPct, want.PacketLossPct)
	}
	if got.Status != want.Status {
		t.Errorf("Status: got %v, want %v", got.Status, want.Status)
	}
	if got.FailureReason != want.FailureReason {
		t.Errorf("FailureReason: got %q, want %q", got.FailureReason, want.FailureReason)
	}
}

// TestWriteFailedProbe verifies that a failed probe (with a failure reason) is
// stored and retrieved correctly.
func TestWriteFailedProbe(t *testing.T) {
	s := newTestStore(t)

	ts := time.Date(2024, 6, 15, 13, 0, 0, 0, time.UTC)
	want := types.ProbeResult{
		Timestamp:     ts,
		Status:        types.ProbeFailed,
		FailureReason: "all endpoints unreachable",
	}

	if err := s.Write(want); err != nil {
		t.Fatalf("Write: %v", err)
	}

	results, err := s.Query(ts.Add(-time.Second), ts.Add(time.Second))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Status != types.ProbeFailed {
		t.Errorf("Status: got %v, want %v", results[0].Status, types.ProbeFailed)
	}
	if results[0].FailureReason != want.FailureReason {
		t.Errorf("FailureReason: got %q, want %q", results[0].FailureReason, want.FailureReason)
	}
}

// TestQueryAscendingOrder verifies that Query returns results in ascending
// timestamp order regardless of insertion order.
func TestQueryAscendingOrder(t *testing.T) {
	s := newTestStore(t)

	base := time.Date(2024, 6, 15, 10, 0, 0, 0, time.UTC)
	// Insert in reverse order.
	for i := 4; i >= 0; i-- {
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := s.Write(makeResult(ts)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}

	results, err := s.Query(base.Add(-time.Second), base.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 5 {
		t.Fatalf("expected 5 results, got %d", len(results))
	}

	for i := 1; i < len(results); i++ {
		if !results[i].Timestamp.After(results[i-1].Timestamp) {
			t.Errorf("results not in ascending order: results[%d]=%v, results[%d]=%v",
				i-1, results[i-1].Timestamp, i, results[i].Timestamp)
		}
	}
}

// TestQueryBounds verifies that results outside the requested time range are
// not returned.
func TestQueryBounds(t *testing.T) {
	s := newTestStore(t)

	base := time.Date(2024, 6, 15, 10, 0, 0, 0, time.UTC)

	// Write 5 results at 1-minute intervals.
	for i := 0; i < 5; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := s.Write(makeResult(ts)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}

	// Query only the middle three (minutes 1, 2, 3).
	from := base.Add(1 * time.Minute)
	to := base.Add(3 * time.Minute)
	results, err := s.Query(from, to)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	for _, r := range results {
		if r.Timestamp.Before(from) || r.Timestamp.After(to) {
			t.Errorf("result timestamp %v is outside [%v, %v]", r.Timestamp, from, to)
		}
	}
}

// TestCleanupRemovesExpiredRecords verifies that Cleanup deletes only records
// older than the retention window and leaves recent records intact.
func TestCleanupRemovesExpiredRecords(t *testing.T) {
	s := newTestStore(t)

	now := time.Now().UTC()
	retentionDays := 7

	// Write an old result (outside retention window).
	oldTS := now.AddDate(0, 0, -(retentionDays + 1))
	if err := s.Write(makeResult(oldTS)); err != nil {
		t.Fatalf("Write old: %v", err)
	}

	// Write a recent result (inside retention window).
	recentTS := now.AddDate(0, 0, -(retentionDays - 1))
	if err := s.Write(makeResult(recentTS)); err != nil {
		t.Fatalf("Write recent: %v", err)
	}

	if err := s.Cleanup(retentionDays); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	// The old result should be gone.
	oldResults, err := s.Query(oldTS.Add(-time.Second), oldTS.Add(time.Second))
	if err != nil {
		t.Fatalf("Query old: %v", err)
	}
	if len(oldResults) != 0 {
		t.Errorf("expected old result to be deleted, got %d results", len(oldResults))
	}

	// The recent result should still be present.
	recentResults, err := s.Query(recentTS.Add(-time.Second), recentTS.Add(time.Second))
	if err != nil {
		t.Fatalf("Query recent: %v", err)
	}
	if len(recentResults) != 1 {
		t.Errorf("expected recent result to be retained, got %d results", len(recentResults))
	}
}

// TestCleanupKeepsAllWhenNoneExpired verifies that Cleanup with a large
// retention window leaves all records intact.
func TestCleanupKeepsAllWhenNoneExpired(t *testing.T) {
	s := newTestStore(t)

	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		ts := now.Add(-time.Duration(i) * time.Hour)
		if err := s.Write(makeResult(ts)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}

	// Cleanup with a very large retention window — nothing should be deleted.
	if err := s.Cleanup(365); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	results, err := s.Query(now.Add(-4*time.Hour), now.Add(time.Second))
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(results) != 3 {
		t.Errorf("expected 3 results after no-op cleanup, got %d", len(results))
	}
}
