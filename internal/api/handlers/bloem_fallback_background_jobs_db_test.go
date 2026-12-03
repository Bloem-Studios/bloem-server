package handlers

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/blobstore"
	"github.com/Silo-Server/silo-server/internal/chapterthumbs"
	"github.com/Silo-Server/silo-server/internal/intromarkers"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/scanner"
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

// A copy whose header gives no duration is probed once, by the scan that
// finds it: the probe skips the whole-file packet scan, and later scans do
// not probe the copy again only to skip it again. An ffprobe wrapper drops
// the duration from the copies' headers and logs every file it reads.
func TestScanProbesACopyWithNoDurationOnceDB(t *testing.T) {
	sc := newStorageScenario(t)
	ctx := context.Background()
	dir := t.TempDir()
	probes := filepath.Join(dir, "probes.log")
	wrapper := filepath.Join(dir, "ffprobe")
	script := fmt.Sprintf(`#!/bin/sh
for arg; do last="$arg"; done
printf '%%s\n' "$last" >> %q
case "$last" in
  %s/*) %q "$@" | grep -v '"duration":' ;;
  *) exec %q "$@" ;;
esac
`, probes, sc.fallbackRoot, requireScenarioFFprobe(t), requireScenarioFFprobe(t))
	syscall.ForkLock.Lock()
	err := os.WriteFile(wrapper, []byte(script), 0o755)
	syscall.ForkLock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	sc.scanner = scanner.NewScanner(sc.files, wrapper, nil, 1, false, 0)
	copyPath := episodePath(sc.fallbackRoot, 1)
	probesOfCopy := func() int {
		data, err := os.ReadFile(probes)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Count(string(data), copyPath+"\n")
	}
	scan := func() {
		if _, err := sc.scans.EnqueueLibraryScan(ctx, sc.library, "scenario"); err != nil {
			t.Fatal(err)
		}
		sc.runQueuedScans(t)
		sc.matchSeries(t)
	}

	scan()
	first := probesOfCopy()
	var copyDuration, primaryDuration int
	if err := sc.pool.QueryRow(ctx, `SELECT COALESCE(duration, 0) FROM media_files WHERE file_path = $1`, copyPath).Scan(&copyDuration); err != nil {
		t.Fatal(err)
	}
	if err := sc.pool.QueryRow(ctx, `SELECT COALESCE(duration, 0) FROM media_files WHERE file_path = $1`, episodePath(sc.primaryRoot, 1)).Scan(&primaryDuration); err != nil {
		t.Fatal(err)
	}
	if first == 0 || copyDuration != 0 || primaryDuration == 0 {
		t.Fatalf("first scan: %d probes of the copy, copy duration %d, primary duration %d; want a probe, no copy duration and a primary one",
			first, copyDuration, primaryDuration)
	}
	scan()
	scan()
	if again := probesOfCopy(); again != first {
		t.Fatalf("later scans read the copy %d more times", again-first)
	}
}

// After a real scan, the other background jobs that read whole files leave
// the copies out too: the intro and credits candidate lists the analyzer
// reads (intromarkers.WithoutFallbackCopies, as SkipFallbackCopies wires it)
// hold the primaries only, and the chapter thumbnail backfill extracts
// frames from the primaries while it defers the copies unread.
func TestBackgroundJobListsLeaveOutFallbackCopiesDB(t *testing.T) {
	sc := newStorageScenario(t)
	ctx := context.Background()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	for range 2 {
		if _, err := sc.scans.EnqueueLibraryScan(ctx, sc.library, "scenario"); err != nil {
			t.Fatal(err)
		}
		sc.runQueuedScans(t)
		sc.matchSeries(t)
	}
	primaries := []int{sc.fileID(t, sc.primaryRoot, 1), sc.fileID(t, sc.primaryRoot, 2)}
	copies := []int{sc.fileID(t, sc.fallbackRoot, 1), sc.fileID(t, sc.fallbackRoot, 2)}
	// The fixture episodes are a second long; detection takes files of five
	// minutes or more. The chapter starts at the first frame.
	sc.exec(t, `UPDATE media_folders SET intro_detection_enabled = true, chapter_thumbnails_enabled = true WHERE id = $1`, sc.library)
	sc.exec(t, `UPDATE media_files SET duration = 1200,
		chapters = '[{"index":0,"title":"Start","start_seconds":0,"end_seconds":1,"source":"embedded"}]'::jsonb
		WHERE media_folder_id = $1`, sc.library)
	requireOnly := func(what string, got []int) {
		t.Helper()
		for _, id := range primaries {
			if !slices.Contains(got, id) {
				t.Errorf("%s: primary %d missing from %v", what, id, got)
			}
		}
		for _, id := range copies {
			if slices.Contains(got, id) {
				t.Errorf("%s: fallback copy %d listed in %v", what, id, got)
			}
		}
	}
	candidateIDs := func(candidates []intromarkers.Candidate, err error) []int {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]int, 0, len(candidates))
		for _, c := range candidates {
			ids = append(ids, c.FileID)
		}
		return ids
	}

	plain := intromarkers.NewRepository(sc.pool)
	page, _, err := plain.ListEligibleCandidatePage(ctx, nil, 100)
	if all := candidateIDs(page, err); !slices.Contains(all, copies[0]) {
		t.Fatalf("the repository's own episode page %v holds no copy; the fixture tests nothing", all)
	}
	wrapped := intromarkers.WithoutFallbackCopies(plain)
	page, _, err = wrapped.ListEligibleCandidatePage(ctx, nil, 100)
	requireOnly("episode candidate page", candidateIDs(page, err))
	if got := candidateIDs(wrapped.ListCandidatesForEpisode(ctx, sc.episodes[0])); !slices.Equal(got, primaries[:1]) {
		t.Errorf("episode 1 candidates %v, want its primary %d only", got, primaries[0])
	}

	store, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	thumbs := chapterthumbs.NewService(sc.files, sc.folders, nil, nil, store, nil, nil, ffmpeg, "", "", 1)
	if _, err := thumbs.BackfillMissing(ctx, 100); err != nil {
		t.Fatal(err)
	}
	var made []int
	for _, id := range append(slices.Clone(primaries), copies...) {
		var lastError string
		var retryAfter *time.Time
		var chapters []models.MediaChapter
		if err := sc.pool.QueryRow(ctx, `SELECT COALESCE(chapter_thumbnail_last_error, ''), chapter_thumbnail_retry_after, chapters
			FROM media_files WHERE id = $1`, id).Scan(&lastError, &retryAfter, &chapters); err != nil {
			t.Fatal(err)
		}
		deferred := strings.Contains(lastError, "fallback copy") && retryAfter != nil && retryAfter.After(time.Now().Add(29*24*time.Hour))
		if len(chapters) == 1 && chapters[0].ThumbnailPath != "" {
			made = append(made, id)
		}
		if slices.Contains(copies, id) != deferred {
			t.Errorf("file %d: deferred as a fallback copy = %v (%q, %v)", id, deferred, lastError, retryAfter)
		}
	}
	requireOnly("chapter thumbnails made", made)
}
