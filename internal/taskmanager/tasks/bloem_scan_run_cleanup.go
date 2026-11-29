package tasks

import (
	"context"
	"log/slog"
	"time"
)

// bloemScanRunPruner is the scan run retention step (autoscan.Repository's
// BloemPruneScanRuns) that rides on the autoscan event cleanup task.
type bloemScanRunPruner interface {
	BloemPruneScanRuns(ctx context.Context, cutoff time.Time, batchSize, maxBatches int) (int64, error)
}

// bloemPruneScanRuns deletes old finished scan runs with the same cutoff as
// the autoscan events. A failure is logged and never fails the event cleanup.
func bloemPruneScanRuns(ctx context.Context, pruner autoscanEventPruner, cutoff time.Time) {
	p, ok := pruner.(bloemScanRunPruner)
	if !ok {
		return
	}
	deleted, err := p.BloemPruneScanRuns(ctx, cutoff, autoscanEventCleanupBatchSize, autoscanEventCleanupMaxBatches)
	if err != nil {
		slog.WarnContext(ctx, "scan run cleanup failed", "component", "taskmanager", "deleted", deleted, "error", err)
		return
	}
	if deleted > 0 {
		slog.InfoContext(ctx, "scan run cleanup completed", "component", "taskmanager", "deleted", deleted)
	}
}
