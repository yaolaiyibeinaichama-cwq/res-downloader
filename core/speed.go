package core

import (
	"math"
	"time"
)

// The progress consumer serializes all parts of a single download.
type speedMeter struct {
	at       time.Time
	baseline float64
	previous float64
	bps      float64
}

func (m *speedMeter) sample(now time.Time, downloaded float64) (float64, bool) {
	// Check rollback even between UI updates: a fallback restarts from zero.
	if m.at.IsZero() || downloaded < m.previous {
		*m = speedMeter{at: now, baseline: downloaded, previous: downloaded}
		return 0, true
	}
	m.previous = downloaded
	elapsed := now.Sub(m.at)
	if elapsed < 150*time.Millisecond {
		return m.bps, false
	}
	rate := (downloaded - m.baseline) / elapsed.Seconds()
	if m.bps == 0 {
		m.bps = rate
	} else {
		// Time-weighted smoothing with a one-second time constant.
		m.bps += (rate - m.bps) * (1 - math.Exp(-elapsed.Seconds()))
	}
	m.at, m.baseline = now, downloaded
	return m.bps, true
}

func remainingSeconds(downloaded, total, bps float64) float64 {
	if total <= 0 {
		return -1
	}
	if downloaded >= total {
		return 0
	}
	if bps <= 0 {
		return -1
	}
	return math.Ceil((total - downloaded) / bps)
}
