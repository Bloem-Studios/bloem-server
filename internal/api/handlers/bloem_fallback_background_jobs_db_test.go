package handlers

import (
	"context"
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/trickplay"
)

// A scan of a library with a fallback root catalogs the copies, and the
// seek preview reconcile that follows queues sheets for the primary files
// only: no media_file_trickplay row is ever made for a file under the root,
// so no worker reads it end to end (fallbackroots.SkipsBackgroundReadsSQL in
// the reconcile's add step). The scenario is the storage fallback's own: a
// real scan of a TV library whose fallback root holds symlinks.
func TestScanOfFallbackFileEnqueuesNoMediaJobsDB(t *testing.T) {
	sc := newStorageScenario(t)
	ctx := context.Background()
	sc.exec(t, `UPDATE media_folders SET trickplay_enabled = true WHERE id = $1`, sc.library)
	for range 2 {
		if _, err := sc.scans.EnqueueLibraryScan(ctx, sc.library, "scenario"); err != nil {
			t.Fatal(err)
		}
		sc.runQueuedScans(t)
		sc.matchSeries(t)
	}
	primaries := []int{sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.primaryRoot, 2)}
	copies := []int{sc.fileID(t, sc.fallbackRoot, 1), sc.fileID(t, sc.fallbackRoot, 2)}

	stats, err := trickplay.NewRepository(sc.pool).Reconcile(ctx, trickplay.NewRecipe(320, 10), "scenario-store", 5000)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sc.pool.Query(ctx, `SELECT media_file_id FROM media_file_trickplay ORDER BY media_file_id`)
	if err != nil {
		t.Fatal(err)
	}
	var queued []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		queued = append(queued, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, id := range primaries {
		if !slices.Contains(queued, id) {
			t.Errorf("primary file %d has no seek preview job; queued %v", id, queued)
		}
	}
	for _, id := range copies {
		if slices.Contains(queued, id) {
			t.Errorf("fallback copy %d has a seek preview job; queued %v", id, queued)
		}
	}
	if stats.Added != len(primaries) {
		t.Errorf("reconcile added %d jobs, want %d (the primaries)", stats.Added, len(primaries))
	}
}
