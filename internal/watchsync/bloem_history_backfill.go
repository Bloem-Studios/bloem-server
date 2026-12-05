package watchsync

// Bloem-owned. Periodic and manual backfill for watched-history exports that
// previously ended in `not_found` or exhausted `failed` retries (attempt_count >= 5).
// Titles or episodes that were unlisted on the watch provider when first watched
// become matchable later; re-queuing them on a bounded 24-hour cooldown (or
// immediately on a manual sync) backfills missed plays without hammering the
// provider with permanent misses on every scheduled pass.

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const (
	// scheduledHistoryBackfillCooldown bounds how often a previously dropped
	// (not_found or exhausted failed) play is retried by scheduled sync.
	scheduledHistoryBackfillCooldown = 24 * time.Hour

	// scheduledHistoryBackfillLimit bounds how many dropped plays one scheduled
	// sync pass re-queues per connection, oldest attempt first.
	scheduledHistoryBackfillLimit = 100

	// manualHistoryBackfillLimit bounds how many dropped plays a manual sync
	// re-queues immediately per connection.
	manualHistoryBackfillLimit = 500
)

type historyBackfillRequeuer interface {
	RequeueStaleHistoryExports(ctx context.Context, connectionID string, cutoff time.Time, limit int) (int64, error)
}

// RequeueStaleHistoryExports moves previously dropped (`not_found`) or
// retry-exhausted (`failed` with attempt_count >= 5) exports whose last attempt
// is at or before cutoff back to `pending` so the export pass can backfill them.
func (r *PostgresRepository) RequeueStaleHistoryExports(
	ctx context.Context,
	connectionID string,
	cutoff time.Time,
	limit int,
) (int64, error) {
	if r == nil || r.pool == nil || connectionID == "" || limit <= 0 {
		return 0, nil
	}
	tag, err := r.pool.Exec(ctx, `
		WITH eligible AS (
			SELECT id
			FROM watch_provider_history_exports
			WHERE connection_id = $1::uuid
			  AND (
				  status = 'not_found'
				  OR (status = 'failed' AND attempt_count >= 5)
			  )
			  AND COALESCE(last_attempt_at, updated_at) <= $2
			ORDER BY COALESCE(last_attempt_at, updated_at) ASC, watched_at ASC, id ASC
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		)
		UPDATE watch_provider_history_exports e
		SET status = 'pending',
			attempt_count = 0,
			last_error = '',
			updated_at = now()
		FROM eligible
		WHERE e.id = eligible.id
	`, connectionID, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf("requeue stale history exports: %w", err)
	}
	return tag.RowsAffected(), nil
}

// requeueBackfillExports prepares eligible previously dropped history exports
// for retry before ExportWatched runs. Failures are logged and never block the
// main export pass.
func (s *Service) requeueBackfillExports(ctx context.Context, conn Connection, trigger string) {
	requeuer, ok := s.repo.(historyBackfillRequeuer)
	if !ok || conn.ID == "" {
		return
	}
	now := s.now()
	cutoff := now.Add(-scheduledHistoryBackfillCooldown)
	limit := scheduledHistoryBackfillLimit
	if trigger == "manual" {
		cutoff = now
		limit = manualHistoryBackfillLimit
	}
	requeued, err := requeuer.RequeueStaleHistoryExports(ctx, conn.ID, cutoff, limit)
	if err != nil {
		slog.WarnContext(ctx, "failed to requeue watch provider history backfill",
			"component", "watchsync",
			"provider", conn.Provider,
			"user_id", conn.UserID,
			"profile_id", conn.ProfileID,
			"trigger", trigger,
			"error", err,
		)
		return
	}
	if requeued > 0 {
		slog.InfoContext(ctx, "requeued watch provider history exports for backfill",
			"component", "watchsync",
			"provider", conn.Provider,
			"user_id", conn.UserID,
			"profile_id", conn.ProfileID,
			"trigger", trigger,
			"count", requeued,
		)
	}
}
