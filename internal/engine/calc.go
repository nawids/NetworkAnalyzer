// Package engine implements the measurement engine for the network quality monitor.
package engine

import (
	"math"
	"time"
)

// computeSpeedMbps converts a byte count and elapsed duration into a speed in
// Mbps, rounded to 2 decimal places.
//
// Formula: (bytes * 8) / (elapsed.Seconds() * 1_000_000)
//
// Returns 0 if elapsed is <= 0.
func computeSpeedMbps(bytes int64, elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}
	mbps := float64(bytes*8) / (elapsed.Seconds() * 1_000_000)
	return math.Round(mbps*100) / 100
}

// computeJitter calculates jitter as the mean absolute deviation (MAD) of the
// provided latency samples (in milliseconds).
//
// Formula: mean(|sample_i - mean(samples)|)
//
// Returns 0 if samples is empty.
func computeJitter(samples []float64) float64 {
	if len(samples) == 0 {
		return 0
	}

	// Compute mean.
	var sum float64
	for _, s := range samples {
		sum += s
	}
	mean := sum / float64(len(samples))

	// Compute mean absolute deviation.
	var madSum float64
	for _, s := range samples {
		madSum += math.Abs(s - mean)
	}
	return madSum / float64(len(samples))
}

// computePacketLoss calculates the packet loss percentage given the number of
// packets sent and the number lost.
//
// Formula: (lost / sent) * 100, clamped to [0.0, 100.0].
//
// Returns 0 if sent <= 0.
func computePacketLoss(sent, lost int) float64 {
	if sent <= 0 {
		return 0
	}
	pct := (float64(lost) / float64(sent)) * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}
