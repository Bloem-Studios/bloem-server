package autoscan

import (
	"context"
	"fmt"
	"time"
)

// Bloem: scan run retention. Silo keeps every scan_runs row forever (about a
// million rows and 2 GB on production by 2026-11, roughly 2,600 a day). The
// autoscan event cleanup task now also deletes finished scan runs older than
// the autoscan events retention window. A run is kept while any file or
// episode library still names it as where it was first seen (that provenance
// feeds Recently Added and release events), and each library keeps its newest
// run, so its last-scan state still shows.
const bloemPrunableScanRunsSQL = `
	SELECT sr.id
	FROM scan_runs sr
	WHERE sr.status NOT IN ('accepted', 'running')
	  AND COALESCE(sr.completed_at, sr.requested_at) < $1
	  AND sr.id <> (
		SELECT l.id FROM scan_runs l
		WHERE l.media_folder_id = sr.media_folder_id
		ORDER BY l.requested_at DESC, l.id DESC
		LIMIT 1
	  )
	  AND NOT EXISTS (SELECT 1 FROM media_files mf WHERE mf.first_seen_scan_run_id = sr.id)
	  AND NOT EXISTS (SELECT 1 FROM media_files mf WHERE mf.held_episode_first_seen_scan_run_id = sr.id)
	  AND NOT EXISTS (SELECT 1 FROM episode_libraries el WHERE el.first_seen_scan_run_id = sr.id)`

// BloemPruneScanRuns deletes finished, unreferenced scan runs completed before
// cutoff, at most batchSize rows per statement and maxBatches statements per
// call, so a backlog never holds one long transaction.
func (r *Repository) BloemPruneScanRuns(ctx context.Context, cutoff time.Time, batchSize, maxBatches int) (int64, error) {
	var deleted int64
	for batch := 0; batch < maxBatches; batch++ {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		tag, err := r.pool.Exec(ctx, `DELETE FROM scan_runs WHERE id IN (`+bloemPrunableScanRunsSQL+` LIMIT $2)`, cutoff, batchSize)
		if err != nil {
			return deleted, fmt.Errorf("prune scan runs: %w", err)
		}
		deleted += tag.RowsAffected()
		if tag.RowsAffected() < int64(batchSize) {
			break
		}
	}
	return deleted, nil
}
