package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// storagePreflightFixture installs a tracker, a folder resolver and a stat
// stub for one test, and restores the package state after it.
type storagePreflightFixture struct {
	tracker   *storagetrouble.Tracker
	changes   chan storagetrouble.Entry
	statCalls atomic.Int32
	statErr   error
	resolved  atomic.Int32
	root      string
}

func newStoragePreflightFixture(t *testing.T) *storagePreflightFixture {
	t.Helper()
	fx := &storagePreflightFixture{
		changes: make(chan storagetrouble.Entry, 16),
		root:    t.TempDir(),
	}
	fx.tracker = storagetrouble.New(storagetrouble.Options{
		Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: true} },
		OnChange: func(e storagetrouble.Entry, inTrouble bool) {
			if inTrouble {
				fx.changes <- e
			}
		},
	})
	previousStat := playbackPreflightStat
	playbackPreflightStat = func(ctx context.Context, name string) (os.FileInfo, error) {
		fx.statCalls.Add(1)
		if fx.statErr != nil {
			return nil, fx.statErr
		}
		return os.Stat(name)
	}
	storagetrouble.SetDefault(fx.tracker)
	SetStorageFolderResolver(storageFolderResolverFunc(func(_ context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
		fx.resolved.Add(1)
		out := make([]storagetrouble.Folder, len(paths))
		for i, p := range paths {
			if p == fx.root || filepath.Dir(p) == fx.root {
				out[i] = storagetrouble.Folder{LibraryID: libraryID, Root: fx.root}
			}
		}
		return out, nil
	}))
	t.Cleanup(func() {
		bloemStorageTrouble.wait()
		SetStorageFolderResolver(nil)
		storagetrouble.SetDefault(nil)
		playbackPreflightStat = previousStat
	})
	return fx
}

func (fx *storagePreflightFixture) file() *models.MediaFile {
	return &models.MediaFile{ID: 41, MediaFolderID: 7, FilePath: filepath.Join(fx.root, "movie.mkv")}
}

func (fx *storagePreflightFixture) waitMarked(t *testing.T) storagetrouble.Entry {
	t.Helper()
	select {
	case e := <-fx.changes:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("folder was never marked in trouble")
		return storagetrouble.Entry{}
	}
}

type storageFolderResolverFunc func(ctx context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error)

func (f storageFolderResolverFunc) ResolveStorageFolders(ctx context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
	return f(ctx, libraryID, paths)
}

type countingMissingMarker struct {
	mu  sync.Mutex
	ids []int
}

func (m *countingMissingMarker) MarkMissing(_ context.Context, id int, _ string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ids = append(m.ids, id)
	return nil
}

func (m *countingMissingMarker) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.ids)
}

func TestPreflightInTroubleSkipsStat(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 7, Root: fx.root}, "eio")
	<-fx.changes

	marker := &countingMissingMarker{}
	err := preflightPlaybackFile(context.Background(), fx.file(), marker, nil)
	if !isPlaybackFileUnavailable(err) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	if got := fx.statCalls.Load(); got != 0 {
		t.Fatalf("stat calls = %d, want 0", got)
	}
	if marker.count() != 0 {
		t.Fatal("an unavailable file was marked missing")
	}
}

func TestPreflightStatTimeoutMarksFolderAndIsUnavailable(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	var deadline time.Duration
	playbackPreflightStat = func(ctx context.Context, _ string) (os.FileInfo, error) {
		fx.statCalls.Add(1)
		if d, ok := ctx.Deadline(); ok {
			deadline = time.Until(d)
		}
		// The stat outlived its deadline; the parent request is still alive.
		return nil, context.DeadlineExceeded
	}

	marker := &countingMissingMarker{}
	err := preflightPlaybackFile(context.Background(), fx.file(), marker, nil)
	if !isPlaybackFileUnavailable(err) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	if deadline <= 0 || deadline > playbackPreflightStatTimeout {
		t.Fatalf("stat deadline = %v, want within %v", deadline, playbackPreflightStatTimeout)
	}
	if playbackPreflightStatTimeout != 3*time.Second {
		t.Fatalf("stat timeout = %v, want 3s", playbackPreflightStatTimeout)
	}
	e := fx.waitMarked(t)
	if e.Root != fx.root || e.LibraryID != 7 || e.Reason != "stat_timeout" {
		t.Fatalf("marked %+v, want root %s library 7 reason stat_timeout", e, fx.root)
	}
	if marker.count() != 0 {
		t.Fatal("a timed-out file was marked missing")
	}
	if !storagetrouble.InTrouble(99, filepath.Join(fx.root, "other.mkv")) {
		t.Fatal("sibling file is not in trouble after the folder was marked")
	}
}

func TestPreflightEIOMarksFolder(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EIO, syscall.ENOTCONN, syscall.ESTALE, syscall.ETIMEDOUT, syscall.EHOSTDOWN} {
		t.Run(errno.Error(), func(t *testing.T) {
			fx := newStoragePreflightFixture(t)
			fx.statErr = &os.PathError{Op: "stat", Path: fx.file().FilePath, Err: errno}
			marker := &countingMissingMarker{}
			err := preflightPlaybackFile(context.Background(), fx.file(), marker, nil)
			if !isPlaybackFileUnavailable(err) {
				t.Fatalf("err = %v, want unavailable", err)
			}
			e := fx.waitMarked(t)
			if e.Root != fx.root || e.LibraryID != 7 || e.Reason == "" {
				t.Fatalf("marked %+v, want root %s library 7 with a reason", e, fx.root)
			}
			if marker.count() != 0 {
				t.Fatal("a storage error marked the file missing")
			}
		})
	}
}

func TestPreflightENOENTStillMarksMissing(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	// The root is reachable and not empty, so only the file is gone.
	if err := os.WriteFile(filepath.Join(fx.root, "other.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := &countingMissingMarker{}
	file := fx.file()
	err := preflightPlaybackFile(context.Background(), file, marker, nil)
	if !isPlaybackFileMissing(err) {
		t.Fatalf("err = %v, want missing", err)
	}
	if isPlaybackFileUnavailable(err) {
		t.Fatal("a missing file reported unavailable")
	}
	if marker.count() != 1 || file.MissingSince == nil {
		t.Fatalf("marker calls = %d, missing since = %v; want the file marked missing", marker.count(), file.MissingSince)
	}
	bloemStorageTrouble.wait()
	if fx.resolved.Load() == 0 {
		t.Fatal("the missing file did not check its folder")
	}
	if len(fx.tracker.Snapshot()) != 0 {
		t.Fatalf("a healthy root was marked in trouble: %+v", fx.tracker.Snapshot())
	}
}

func TestPreflightENOENTOnEmptyRootMarksFolderAsync(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	marker := &countingMissingMarker{}
	err := preflightPlaybackFile(context.Background(), fx.file(), marker, nil)
	if !isPlaybackFileMissing(err) {
		t.Fatalf("err = %v, want missing (Silo's behavior)", err)
	}
	if marker.count() != 1 {
		t.Fatalf("marker calls = %d, want 1", marker.count())
	}
	e := fx.waitMarked(t)
	if e.Root != fx.root || e.Reason != "empty_root" {
		t.Fatalf("marked %+v, want root %s reason empty_root", e, fx.root)
	}
	statsBefore := fx.statCalls.Load()
	next := &models.MediaFile{ID: 42, MediaFolderID: 7, FilePath: filepath.Join(fx.root, "next.mkv")}
	if err := preflightPlaybackFile(context.Background(), next, marker, nil); !isPlaybackFileUnavailable(err) {
		t.Fatalf("later request err = %v, want unavailable", err)
	}
	if fx.statCalls.Load() != statsBefore {
		t.Fatal("a later request under the troubled root still stat'ed")
	}
}

func TestPreflightParentCtxEndedMarksNothing(t *testing.T) {
	fx := newStoragePreflightFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	playbackPreflightStat = func(statCtx context.Context, _ string) (os.FileInfo, error) {
		fx.statCalls.Add(1)
		cancel()
		<-statCtx.Done()
		return nil, statCtx.Err()
	}
	marker := &countingMissingMarker{}
	file := fx.file()
	err := preflightPlaybackFile(ctx, file, marker, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the request's context error", err)
	}
	if isPlaybackFileMissing(err) || isPlaybackFileUnavailable(err) {
		t.Fatalf("err = %v, want neither missing nor unavailable", err)
	}
	bloemStorageTrouble.wait()
	if marker.count() != 0 || file.MissingSince != nil {
		t.Fatal("an ended request marked the file missing")
	}
	if fx.resolved.Load() != 0 || len(fx.tracker.Snapshot()) != 0 {
		t.Fatal("an ended request marked storage trouble")
	}
}

func TestPreflightWithoutTrackerKeepsSiloBehavior(t *testing.T) {
	storagetrouble.SetDefault(nil)
	called := false
	previous := playbackPreflightStat
	playbackPreflightStat = func(context.Context, string) (os.FileInfo, error) {
		called = true
		return nil, errors.New("unexpected")
	}
	t.Cleanup(func() { playbackPreflightStat = previous })
	root := t.TempDir()
	marker := &countingMissingMarker{}
	file := &models.MediaFile{ID: 1, MediaFolderID: 1, FilePath: filepath.Join(root, "gone.mkv")}
	if err := preflightPlaybackFile(context.Background(), file, marker, nil); !isPlaybackFileMissing(err) {
		t.Fatalf("err = %v, want missing", err)
	}
	if called {
		t.Fatal("without a tracker the Bloem preflight ran")
	}
}

func TestUnavailableDoesNotWrapNotExist(t *testing.T) {
	err := newPlaybackSourceUnavailableError()
	if errors.Is(err, os.ErrNotExist) || os.IsNotExist(err) {
		t.Fatal("unavailable wraps not-exist; the stream handler would end the session")
	}
	if isPlaybackFileMissing(err) {
		t.Fatal("unavailable reads as missing")
	}
	if !isPlaybackFileUnavailable(err) || !errors.Is(err, errPlaybackSourceUnavailable) {
		t.Fatal("unavailable is not recognized")
	}
	if isPlaybackFileUnavailable(&playbackFilePreflightError{err: errors.New("boom")}) {
		t.Fatal("an ordinary failure reads as unavailable")
	}
}

func TestWriterUnavailableIs503(t *testing.T) {
	err := newPlaybackSourceUnavailableError()

	rec := httptest.NewRecorder()
	writePlaybackFilePreflightError(rec, err)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("v1 status = %d, want 503", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("v1 Retry-After = %q, want 5", got)
	}
	body := rec.Body.String()
	for _, want := range []string{`"source_unavailable"`, `"Source media is temporarily unavailable"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("v1 body %s lacks %s", body, want)
		}
	}

	var op *PlaybackOperationError
	if !errors.As(bloemPreflightOperationError(err), &op) {
		t.Fatal("v2 error is not a PlaybackOperationError")
	}
	if op.Status != http.StatusServiceUnavailable || op.Code != "source_unavailable" ||
		op.Message != "Source media is temporarily unavailable" || op.RetryAfter != 5 {
		t.Fatalf("v2 error = %+v, want 503 source_unavailable Retry-After 5", op)
	}

	// Missing and other failures keep Silo's answers.
	rec = httptest.NewRecorder()
	writePlaybackFilePreflightError(rec, &playbackFilePreflightError{err: errors.New("boom")})
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Retry-After") != "" {
		t.Fatalf("other failure = %d (Retry-After %q), want 500 without Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
}

// A library whose root is the filesystem root resolves every failing file to
// "/": the preflight never marks it, which would put every path in trouble.
func TestPreflightNeverMarksFilesystemRoot(t *testing.T) {
	if markableStorageFolder(storagetrouble.Folder{LibraryID: 7, Root: "/"}) {
		t.Fatal(`markableStorageFolder accepts "/"`)
	}
	for _, root := range []string{"/media", "/media/tv"} {
		if !markableStorageFolder(storagetrouble.Folder{LibraryID: 7, Root: root}) {
			t.Fatalf("markableStorageFolder refuses %q", root)
		}
	}
}
