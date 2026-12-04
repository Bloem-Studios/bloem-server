package scanner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// installFallbackRoot registers root as library libraryID's fallback root,
// with a fresh availability cache, for the test.
func installFallbackRoot(t *testing.T, libraryID int, root string) {
	t.Helper()
	t.Cleanup(func() {
		fallbackroots.SetDefault(nil)
		fallbackroots.SetDefaultAvailability(nil)
	})
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: libraryID, Path: root}}))
	fallbackroots.SetDefaultAvailability(nil)
}

// hangFallbackLinks makes every link lookup a fallback walk makes block
// until the test ends, as a lookup through a link into a WebDAV mount whose
// server is gone does, and counts the lookups.
func hangFallbackLinks(t *testing.T) *atomic.Int32 {
	t.Helper()
	release := make(chan struct{})
	var calls atomic.Int32
	t.Cleanup(func() {
		close(release)
		bloemFallbackEvalSymlinks = defaultFallbackEvalSymlinks
	})
	bloemFallbackEvalSymlinks = func(string) (string, error) {
		calls.Add(1)
		<-release
		return "", errors.New("released")
	}
	return &calls
}

// linkFarm makes root a folder of links into backend, the layout of a
// fallback root whose files are links into a mount: name -> backend/id.
func linkFarm(t *testing.T, root, backend string, links map[string]string) {
	t.Helper()
	seed := byte(1)
	for name, id := range links {
		target := filepath.Join(backend, id)
		writeRelinkTestMedia(t, target, seed)
		seed++
		link := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
}

// A walk of a fallback root whose links stop answering gives up at the
// first lookup that hangs: the root becomes one walk failure, none of its
// files are listed, and the next walk skips it without a lookup.
func TestFallbackWalkStopsAtTheFirstHungLink(t *testing.T) {
	ceph, fallback, backend := t.TempDir(), t.TempDir(), t.TempDir()
	writeRelinkTestMedia(t, filepath.Join(ceph, "Kept (2001)", "Kept (2001).mkv"), 9)
	links := map[string]string{}
	for i := range 20 {
		links[fmt.Sprintf("Title %02d (2001)/Title %02d (2001).mkv", i, i)] = fmt.Sprintf("ids/%02d", i)
	}
	linkFarm(t, fallback, backend, links)
	installFallbackRoot(t, 7, fallback)
	calls := hangFallbackLinks(t)

	for pass := range 2 {
		start := time.Now()
		files, failures, err := collectLogicalFilePaths(t.Context(), []string{ceph, fallback}, "movies", []string{ceph, fallback})
		if err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		if waited := time.Since(start); waited > fallbackroots.LookupTimeout+3*time.Second {
			t.Fatalf("pass %d took %v", pass, waited)
		}
		if len(files) != 1 || filepath.Dir(files[0]) != filepath.Join(ceph, "Kept (2001)") {
			t.Fatalf("pass %d: files = %v, want only the Ceph root's", pass, files)
		}
		if !slices.Equal(failures, []string{fallback}) {
			t.Fatalf("pass %d: walk failures = %v, want the fallback root once", pass, failures)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d link lookups; the walk must stop at the first hung one and the next must not look", n)
	}
}

// A file stat under a fallback root is bounded too: the scan's per-file stat
// of a file the walk listed cannot hang once the storage behind it stops
// answering.
func TestFallbackFileStatIsBounded(t *testing.T) {
	fallback := t.TempDir()
	installFallbackRoot(t, 7, fallback)
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		bloemFallbackStat = defaultFallbackStat
	})
	bloemFallbackStat = func(string) (os.FileInfo, error) {
		<-release
		return nil, errors.New("released")
	}
	start := time.Now()
	if _, err := bloemScanStat(t.Context(), filepath.Join(fallback, "a.mkv")); !errors.Is(err, fallbackroots.ErrUnreachable) {
		t.Fatalf("stat error = %v, want ErrUnreachable", err)
	}
	if waited := time.Since(start); waited > fallbackroots.LookupTimeout+time.Second {
		t.Fatalf("the stat waited %v", waited)
	}
	other := t.TempDir()
	if _, err := bloemScanStat(t.Context(), other); err != nil {
		t.Fatalf("a stat outside the fallback root: %v", err)
	}
}

func fileMissing(t *testing.T, pool *pgxpool.Pool, path string) (missing, cataloged bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `SELECT missing_since IS NOT NULL FROM media_files WHERE file_path = $1`, path).Scan(&missing)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return missing, true
}

// A library scan with a fallback root whose storage hangs on stat finishes
// in seconds: the root is reported unreachable and not walked, nothing under
// it changes, and the Ceph root scans as before.
func TestUnreachableFallbackRootIsSkippedFast(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	ceph, fallback := t.TempDir(), t.TempDir()
	folderID := seedDeadRootTestFolder(t, pool, "movies", fmt.Sprintf("fallback-hang-%d", time.Now().UnixNano()))
	folder := &models.MediaFolder{ID: folderID, Type: "movies", Paths: []string{ceph, fallback}}
	s := NewScanner(NewFileRepository(pool), "", nil, 2, false, time.Hour)
	installFallbackRoot(t, folderID, fallback)

	cephKept := filepath.Join(ceph, "Kept (2001)", "Kept (2001).mkv")
	cephGone := filepath.Join(ceph, "Gone (2002)", "Gone (2002).mkv")
	cephNew := filepath.Join(ceph, "New (2003)", "New (2003).mkv")
	copyKept := filepath.Join(fallback, "Kept (2001)", "Kept (2001).mkv")
	copyNew := filepath.Join(fallback, "Gone (2002)", "Gone (2002).mkv")
	writeRelinkTestMedia(t, cephKept, 1)
	writeRelinkTestMedia(t, cephGone, 2)
	writeRelinkTestMedia(t, copyKept, 3)
	if _, err := s.ScanFolder(ctx, folder); err != nil {
		t.Fatalf("first scan: %v", err)
	}

	if err := os.RemoveAll(filepath.Dir(cephGone)); err != nil {
		t.Fatal(err)
	}
	writeRelinkTestMedia(t, cephNew, 4)
	if err := os.RemoveAll(filepath.Dir(copyKept)); err != nil {
		t.Fatal(err)
	}
	writeRelinkTestMedia(t, copyNew, 5)
	// The fallback storage stops answering: a stat of its root blocks.
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fallbackroots.SetDefaultAvailability(fallbackroots.NewAvailability(func(string) error {
		<-release
		return nil
	}))

	start := time.Now()
	result, err := s.ScanFolder(ctx, folder)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the scan took %v with the fallback root hung", took)
	}
	if !slices.Contains(result.UnreachableRoots, fallback) {
		t.Fatalf("UnreachableRoots = %v, want the fallback root", result.UnreachableRoots)
	}
	for _, tc := range []struct {
		name                     string
		path                     string
		wantMissing, wantPresent bool
	}{
		{"Ceph file kept", cephKept, false, true},
		{"Ceph file removed", cephGone, true, true},
		{"Ceph file added", cephNew, false, true},
		{"fallback copy gone from the hung root", copyKept, false, true},
		{"fallback copy added under the hung root", copyNew, false, false},
	} {
		missing, cataloged := fileMissing(t, pool, tc.path)
		if missing != tc.wantMissing || cataloged != tc.wantPresent {
			t.Errorf("%s: missing %v, cataloged %v; want %v, %v", tc.name, missing, cataloged, tc.wantMissing, tc.wantPresent)
		}
	}
}

// A fallback root that is a folder of links into a mount stats fine while
// the storage behind the links hangs. A library scan, and a scan of a
// folder under that root, give up at the first hung link and mark nothing
// under the root missing, not even a link removed meanwhile.
func TestSkippedRootMarksNothingMissingDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	ceph, fallback, backend := t.TempDir(), t.TempDir(), t.TempDir()
	folderID := seedDeadRootTestFolder(t, pool, "movies", fmt.Sprintf("fallback-links-%d", time.Now().UnixNano()))
	folder := &models.MediaFolder{ID: folderID, Type: "movies", Paths: []string{ceph, fallback}}
	s := NewScanner(NewFileRepository(pool), "", nil, 2, false, time.Hour)
	installFallbackRoot(t, folderID, fallback)

	cephFile := filepath.Join(ceph, "Alpha (2001)", "Alpha (2001).mkv")
	writeRelinkTestMedia(t, cephFile, 9)
	linkFarm(t, fallback, backend, map[string]string{
		"Alpha (2001)/Alpha (2001).mkv": "ids/a",
		"Beta (2002)/Beta (2002).mkv":   "ids/b",
		"Gamma (2003)/Gamma (2003).mkv": "ids/c",
	})
	copies := []string{
		filepath.Join(fallback, "Alpha (2001)", "Alpha (2001).mkv"),
		filepath.Join(fallback, "Beta (2002)", "Beta (2002).mkv"),
		filepath.Join(fallback, "Gamma (2003)", "Gamma (2003).mkv"),
	}
	if _, err := s.ScanFolder(ctx, folder); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	for _, p := range copies {
		if missing, cataloged := fileMissing(t, pool, p); missing || !cataloged {
			t.Fatalf("the healthy first scan did not catalog %s", p)
		}
	}

	if err := os.Remove(copies[1]); err != nil {
		t.Fatal(err)
	}
	calls := hangFallbackLinks(t)

	start := time.Now()
	result, err := s.ScanFolder(ctx, folder)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the scan took %v with the links hung", took)
	}
	if !slices.Contains(result.UnreachableRoots, fallback) {
		t.Fatalf("UnreachableRoots = %v, want the fallback root", result.UnreachableRoots)
	}
	start = time.Now()
	if _, err := s.ScanSubtree(ctx, folder, filepath.Join(fallback, "Gamma (2003)")); err != nil {
		t.Fatalf("subtree scan: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the subtree scan took %v", took)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d hung link lookups; want the first only", n)
	}
	for _, p := range copies {
		if missing, cataloged := fileMissing(t, pool, p); missing || !cataloged {
			t.Errorf("%s: missing %v, cataloged %v; a skipped root marks nothing missing", p, missing, cataloged)
		}
	}
	if missing, _ := fileMissing(t, pool, cephFile); missing {
		t.Error("the Ceph file was marked missing")
	}
}
