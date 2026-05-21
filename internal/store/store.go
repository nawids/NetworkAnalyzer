// Package store provides SQLite-backed persistence for probe results.
package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/network-quality-monitor/internal/types"

	// Register the modernc SQLite driver under the name "sqlite".
	_ "modernc.org/sqlite"
)

const driverName = "sqlite"

// schema defines the DDL statements run on every open to ensure the database
// is up to date.
const schema = `
CREATE TABLE IF NOT EXISTS probes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp       TEXT    NOT NULL,
    download_mbps   REAL,
    upload_mbps     REAL,
    latency_ms      REAL,
    jitter_ms       REAL,
    packet_loss_pct REAL,
    status          TEXT    NOT NULL,
    failure_reason  TEXT,
    endpoint_url    TEXT
);

CREATE INDEX IF NOT EXISTS idx_probes_timestamp ON probes(timestamp);
`

// migrationAddEndpointURL adds the endpoint_url column to existing databases
// that were created before this column existed. It is a no-op if the column
// already exists (SQLite returns an error we intentionally ignore).
const migrationAddEndpointURL = `ALTER TABLE probes ADD COLUMN endpoint_url TEXT`

// Store wraps a SQLite database and provides write/query/cleanup operations
// for probe results.
type Store struct {
	db *sql.DB
}

// NewStore opens (or creates) the SQLite database at dbPath and runs the
// schema migration. The caller must call Close when done.
func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open(driverName, dbPath)
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}

	// Verify the connection is usable.
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: ping database: %w", err)
	}

	// Run schema migration.
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: run schema migration: %w", err)
	}

	// Add endpoint_url column if it doesn't exist yet (safe to ignore error).
	_, _ = db.Exec(migrationAddEndpointURL)

	return &Store{db: db}, nil
}

// Write persists a single ProbeResult to the database.
// The result's ID field is ignored on input; the database assigns a new ID.
func (s *Store) Write(result types.ProbeResult) error {
	const q = `
INSERT INTO probes
    (timestamp, download_mbps, upload_mbps, latency_ms, jitter_ms,
     packet_loss_pct, status, failure_reason, endpoint_url)
VALUES
    (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	ts := result.Timestamp.UTC().Format(time.RFC3339)

	_, err := s.db.Exec(q,
		ts,
		result.DownloadMbps,
		result.UploadMbps,
		result.LatencyMs,
		result.JitterMs,
		result.PacketLossPct,
		string(result.Status),
		result.FailureReason,
		result.EndpointURL,
	)
	if err != nil {
		return fmt.Errorf("store: write probe result: %w", err)
	}
	return nil
}

// Query returns all probe results whose timestamps fall within [from, to],
// ordered by timestamp ascending.
func (s *Store) Query(from, to time.Time) ([]types.ProbeResult, error) {
	const q = `
SELECT id, timestamp, download_mbps, upload_mbps, latency_ms, jitter_ms,
       packet_loss_pct, status, failure_reason,
       COALESCE(endpoint_url, '') AS endpoint_url
FROM   probes
WHERE  timestamp >= ? AND timestamp <= ?
ORDER  BY timestamp ASC`

	fromStr := from.UTC().Format(time.RFC3339)
	toStr := to.UTC().Format(time.RFC3339)

	rows, err := s.db.Query(q, fromStr, toStr)
	if err != nil {
		return nil, fmt.Errorf("store: query probes: %w", err)
	}
	defer rows.Close()

	var results []types.ProbeResult
	for rows.Next() {
		var r types.ProbeResult
		var tsStr string
		var status string

		if err := rows.Scan(
			&r.ID,
			&tsStr,
			&r.DownloadMbps,
			&r.UploadMbps,
			&r.LatencyMs,
			&r.JitterMs,
			&r.PacketLossPct,
			&status,
			&r.FailureReason,
			&r.EndpointURL,
		); err != nil {
			return nil, fmt.Errorf("store: scan probe row: %w", err)
		}

		t, err := time.Parse(time.RFC3339, tsStr)
		if err != nil {
			return nil, fmt.Errorf("store: parse timestamp %q: %w", tsStr, err)
		}
		r.Timestamp = t.UTC()
		r.Status = types.ProbeStatus(status)

		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate probe rows: %w", err)
	}

	// Return an empty (non-nil) slice when there are no results.
	if results == nil {
		results = []types.ProbeResult{}
	}
	return results, nil
}

// Cleanup deletes all probe results older than retentionDays days.
func (s *Store) Cleanup(retentionDays int) error {
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format(time.RFC3339)

	const q = `DELETE FROM probes WHERE timestamp < ?`
	if _, err := s.db.Exec(q, cutoff); err != nil {
		return fmt.Errorf("store: cleanup probes: %w", err)
	}
	return nil
}

// Close releases the underlying database connection.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("store: close database: %w", err)
	}
	return nil
}
