package tasks

import (
	"sync/atomic"
	"time"

	"github.com/Silo-Server/silo-server/internal/metadata"
)

// bloemLadderIdleBackoff is how long the artwork ladder sweep rests after a
// pass that found nothing it could enqueue. Silo paces the sweep at
// ladderBackfillScanInterval (15 min) because artwork that can never be
// regenerated keeps it from finishing. On production each such pass scanned the
// whole catalog twice for about 30 s each, around the clock, to find nothing.
// A pass that still regenerates artwork keeps Silo's 15-minute pace.
const bloemLadderIdleBackoff = 6 * time.Hour

// bloemLadderIdleGate remembers, on this server, until when the sweep rests.
type bloemLadderIdleGate struct{ until atomic.Int64 }

// resting reports whether the sweep should be skipped now.
func (g *bloemLadderIdleGate) resting() bool {
	return time.Now().UnixNano() < g.until.Load()
}

// observe records an incomplete pass: one that enqueued nothing rests.
func (g *bloemLadderIdleGate) observe(stats metadata.ImageCacheRunStats) {
	if stats.EnqueuedExisting == 0 && !stats.RuntimeLimited {
		g.until.Store(time.Now().Add(bloemLadderIdleBackoff).UnixNano())
	}
}
