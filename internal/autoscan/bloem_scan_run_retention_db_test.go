package autoscan

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Old finished scan runs go, except a library's newest run, a run a file still
// names as where it was first seen, and a run still in progress.
func TestBloemPruneScanRunsKeepsNewestReferencedAndActiveDB(t *testing.T) {
	ctx, pool, repo, _, folderID := newPruneEventsDBTest(t)

	// The prune is table-wide, so the cutoff is far in the past: rows other
	// tests write at the same time are all newer than it.
	cutoff := time.Date(2001, time.June, 1, 0, 0, 0, 0, time.UTC)
	old := cutoff.AddDate(0, 0, -60)
	suffix := fmt.Sprintf("%06d", folderID%1000000)
	contentID := "movie-bloem-prune-" + suffix
	run := func(name, path, status string, at time.Time) string {
		t.Helper()
		id := fmt.Sprintf("01BLOEMPRUNE%-8s%06d", name, folderID%1000000)
		if _, err := pool.Exec(ctx, `
			INSERT INTO scan_runs (id, media_folder_id, mode, path, trigger, status, requested_at, completed_at)
			VALUES ($1, $2, 'subtree', $3, 'manual', $4, $5, CASE WHEN $4 IN ('accepted','running') THEN NULL ELSE $5::timestamptz END)`,
			id, folderID, path, status, at); err != nil {
			t.Fatalf("seed scan run %s: %v", name, err)
		}
		return id
	}
	gone := run("GONE", "/movies/A", "completed", old)
	referenced := run("REF", "/movies/B", "completed", old.Add(time.Hour))
	active := run("ACTIVE", "/movies/C", "running", old.Add(2*time.Hour))
	newest := run("NEWEST", "/movies/D", "failed", old.Add(3*time.Hour))
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_files WHERE content_id = $1`, contentID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_items WHERE content_id = $1`, contentID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM scan_runs WHERE media_folder_id = $1`, folderID)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO media_items (content_id, type, title) VALUES ($1, 'movie', 'Prune')`, contentID); err != nil {
		t.Fatalf("seed media item: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO media_files (content_id, media_folder_id, file_path, first_seen_scan_run_id) VALUES ($1, $2, '/movies/B/b.mkv', $3)`,
		contentID, folderID, referenced); err != nil {
		t.Fatalf("seed media file: %v", err)
	}

	if _, err := repo.BloemPruneScanRuns(ctx, cutoff, 1000, 10); err != nil {
		t.Fatalf("prune: %v", err)
	}
	for id, want := range map[string]bool{gone: false, referenced: true, active: true, newest: true} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM scan_runs WHERE id = $1)`, id).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists != want {
			t.Errorf("scan run %s exists = %v, want %v", id, exists, want)
		}
	}
}
