// Package dashboard provides the HTTP server and supporting logic for the
// network quality monitor web dashboard.
package dashboard

import (
	"math"

	"github.com/network-quality-monitor/internal/types"
)

// ComputeStats calculates aggregate statistics across a slice of ProbeResults.
// If results is empty, a zero-value ProbeStats is returned.
func ComputeStats(results []types.ProbeResult) types.ProbeStats {
	if len(results) == 0 {
		return types.ProbeStats{}
	}

	var stats types.ProbeStats
	stats.TotalCount = len(results)

	// Initialise min values to +Inf so the first real value always wins.
	stats.Download.Min = math.Inf(1)
	stats.Upload.Min = math.Inf(1)
	stats.Latency.Min = math.Inf(1)
	stats.Jitter.Min = math.Inf(1)
	stats.PacketLoss.Min = math.Inf(1)

	// Initialise max values to -Inf.
	stats.Download.Max = math.Inf(-1)
	stats.Upload.Max = math.Inf(-1)
	stats.Latency.Max = math.Inf(-1)
	stats.Jitter.Max = math.Inf(-1)
	stats.PacketLoss.Max = math.Inf(-1)

	var sumDownload, sumUpload, sumLatency, sumJitter, sumPacketLoss float64

	for _, r := range results {
		if r.Status == types.ProbeFailed {
			stats.FailCount++
		}

		// Download
		if r.DownloadMbps < stats.Download.Min {
			stats.Download.Min = r.DownloadMbps
		}
		if r.DownloadMbps > stats.Download.Max {
			stats.Download.Max = r.DownloadMbps
		}
		sumDownload += r.DownloadMbps

		// Upload
		if r.UploadMbps < stats.Upload.Min {
			stats.Upload.Min = r.UploadMbps
		}
		if r.UploadMbps > stats.Upload.Max {
			stats.Upload.Max = r.UploadMbps
		}
		sumUpload += r.UploadMbps

		// Latency
		if r.LatencyMs < stats.Latency.Min {
			stats.Latency.Min = r.LatencyMs
		}
		if r.LatencyMs > stats.Latency.Max {
			stats.Latency.Max = r.LatencyMs
		}
		sumLatency += r.LatencyMs

		// Jitter
		if r.JitterMs < stats.Jitter.Min {
			stats.Jitter.Min = r.JitterMs
		}
		if r.JitterMs > stats.Jitter.Max {
			stats.Jitter.Max = r.JitterMs
		}
		sumJitter += r.JitterMs

		// PacketLoss
		if r.PacketLossPct < stats.PacketLoss.Min {
			stats.PacketLoss.Min = r.PacketLossPct
		}
		if r.PacketLossPct > stats.PacketLoss.Max {
			stats.PacketLoss.Max = r.PacketLossPct
		}
		sumPacketLoss += r.PacketLossPct
	}

	n := float64(len(results))
	stats.Download.Avg = sumDownload / n
	stats.Upload.Avg = sumUpload / n
	stats.Latency.Avg = sumLatency / n
	stats.Jitter.Avg = sumJitter / n
	stats.PacketLoss.Avg = sumPacketLoss / n

	return stats
}
