package query

import (
	"fmt"
	"time"
)

// TargetBuckets is roughly how many histogram bars to aim for.
const TargetBuckets = 60

// SparkBuckets is roughly how many points a board sparkline aims for: few
// enough that a quiet Endpoint still draws a line, not a row of spikes.
const SparkBuckets = 24

var niceBins = []time.Duration{
	time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second,
	time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute,
	time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// BinFor picks the smallest "nice" bin giving at most TargetBuckets bars.
func BinFor(span time.Duration) time.Duration {
	return BinForBuckets(span, TargetBuckets)
}

// BinForBuckets picks the smallest "nice" bin giving at most n buckets.
func BinForBuckets(span time.Duration, n int64) time.Duration {
	for _, b := range niceBins {
		if int64(span/b) <= n {
			return b
		}
	}
	return niceBins[len(niceBins)-1]
}

// FormatBin renders a bin in Insights units (s, m, h).
func FormatBin(b time.Duration) string {
	switch {
	case b%time.Hour == 0:
		return fmt.Sprintf("%dh", b/time.Hour)
	case b%time.Minute == 0:
		return fmt.Sprintf("%dm", b/time.Minute)
	default:
		return fmt.Sprintf("%ds", b/time.Second)
	}
}
