package engine

import (
	"math"
	"testing"
	"time"
)

// ---- computeSpeedMbps tests ----

func TestComputeSpeedMbps_Basic(t *testing.T) {
	tests := []struct {
		name    string
		bytes   int64
		elapsed time.Duration
		want    float64
	}{
		{
			// 10 MB in 1 second = 80 Mbps
			name:    "10MB in 1s",
			bytes:   10_000_000,
			elapsed: time.Second,
			want:    80.00,
		},
		{
			// 1 MB in 1 second = 8 Mbps
			name:    "1MB in 1s",
			bytes:   1_000_000,
			elapsed: time.Second,
			want:    8.00,
		},
		{
			// 5 MB in 500ms = 80 Mbps
			name:    "5MB in 500ms",
			bytes:   5_000_000,
			elapsed: 500 * time.Millisecond,
			want:    80.00,
		},
		{
			// 1 MB in 2s = 4 Mbps
			name:    "1MB in 2s",
			bytes:   1_000_000,
			elapsed: 2 * time.Second,
			want:    4.00,
		},
		{
			// 1234567 bytes in 1s → (1234567*8)/1e6 = 9.876536 → rounds to 9.88
			name:    "rounding to 2dp",
			bytes:   1_234_567,
			elapsed: time.Second,
			want:    9.88,
		},
		{
			// 100 MB in 10s = 80 Mbps
			name:    "100MB in 10s",
			bytes:   100_000_000,
			elapsed: 10 * time.Second,
			want:    80.00,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeSpeedMbps(tc.bytes, tc.elapsed)
			if got != tc.want {
				t.Errorf("computeSpeedMbps(%d, %v) = %v, want %v", tc.bytes, tc.elapsed, got, tc.want)
			}
		})
	}
}

func TestComputeSpeedMbps_EdgeCases(t *testing.T) {
	t.Run("zero elapsed returns 0", func(t *testing.T) {
		got := computeSpeedMbps(1_000_000, 0)
		if got != 0 {
			t.Errorf("expected 0 for zero elapsed, got %v", got)
		}
	})

	t.Run("negative elapsed returns 0", func(t *testing.T) {
		got := computeSpeedMbps(1_000_000, -time.Second)
		if got != 0 {
			t.Errorf("expected 0 for negative elapsed, got %v", got)
		}
	})

	t.Run("zero bytes returns 0", func(t *testing.T) {
		got := computeSpeedMbps(0, time.Second)
		if got != 0 {
			t.Errorf("expected 0 for zero bytes, got %v", got)
		}
	})
}

// ---- computeJitter tests ----

func TestComputeJitter_Basic(t *testing.T) {
	tests := []struct {
		name    string
		samples []float64
		want    float64
	}{
		{
			// All identical samples → MAD = 0
			name:    "identical samples",
			samples: []float64{10, 10, 10, 10},
			want:    0,
		},
		{
			// [10, 20] → mean=15, deviations=[5,5], MAD=5
			name:    "two samples",
			samples: []float64{10, 20},
			want:    5,
		},
		{
			// [10, 20, 30] → mean=20, deviations=[10,0,10], MAD=20/3 ≈ 6.666...
			name:    "three samples",
			samples: []float64{10, 20, 30},
			want:    20.0 / 3.0,
		},
		{
			// [0, 100] → mean=50, deviations=[50,50], MAD=50
			name:    "zero and hundred",
			samples: []float64{0, 100},
			want:    50,
		},
		{
			// Single sample → MAD = 0
			name:    "single sample",
			samples: []float64{42},
			want:    0,
		},
		{
			// [1, 2, 3, 4, 5] → mean=3, deviations=[2,1,0,1,2], MAD=6/5=1.2
			name:    "sequential samples",
			samples: []float64{1, 2, 3, 4, 5},
			want:    1.2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeJitter(tc.samples)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("computeJitter(%v) = %v, want %v", tc.samples, got, tc.want)
			}
		})
	}
}

func TestComputeJitter_EdgeCases(t *testing.T) {
	t.Run("empty samples returns 0", func(t *testing.T) {
		got := computeJitter([]float64{})
		if got != 0 {
			t.Errorf("expected 0 for empty samples, got %v", got)
		}
	})

	t.Run("nil samples returns 0", func(t *testing.T) {
		got := computeJitter(nil)
		if got != 0 {
			t.Errorf("expected 0 for nil samples, got %v", got)
		}
	})
}

// ---- computePacketLoss tests ----

func TestComputePacketLoss_Basic(t *testing.T) {
	tests := []struct {
		name string
		sent int
		lost int
		want float64
	}{
		{
			name: "no loss",
			sent: 100,
			lost: 0,
			want: 0,
		},
		{
			name: "50% loss",
			sent: 100,
			lost: 50,
			want: 50,
		},
		{
			name: "100% loss",
			sent: 100,
			lost: 100,
			want: 100,
		},
		{
			name: "10 packets 1 lost = 10%",
			sent: 10,
			lost: 1,
			want: 10,
		},
		{
			name: "1000 packets 3 lost = 0.3%",
			sent: 1000,
			lost: 3,
			want: 0.3,
		},
		{
			name: "1 sent 1 lost = 100%",
			sent: 1,
			lost: 1,
			want: 100,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computePacketLoss(tc.sent, tc.lost)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("computePacketLoss(%d, %d) = %v, want %v", tc.sent, tc.lost, got, tc.want)
			}
		})
	}
}

func TestComputePacketLoss_EdgeCases(t *testing.T) {
	t.Run("zero sent returns 0", func(t *testing.T) {
		got := computePacketLoss(0, 5)
		if got != 0 {
			t.Errorf("expected 0 for zero sent, got %v", got)
		}
	})

	t.Run("negative sent returns 0", func(t *testing.T) {
		got := computePacketLoss(-1, 0)
		if got != 0 {
			t.Errorf("expected 0 for negative sent, got %v", got)
		}
	})

	t.Run("lost greater than sent clamps to 100", func(t *testing.T) {
		got := computePacketLoss(10, 20)
		if got != 100 {
			t.Errorf("expected 100 when lost > sent, got %v", got)
		}
	})

	t.Run("lost equals sent is exactly 100", func(t *testing.T) {
		got := computePacketLoss(5, 5)
		if got != 100 {
			t.Errorf("expected 100 when all packets lost, got %v", got)
		}
	})
}
