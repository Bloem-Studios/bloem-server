package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

type fakeStorageFolders struct {
	folder *models.MediaFolder
	err    error
}

func (f fakeStorageFolders) GetByID(context.Context, int) (*models.MediaFolder, error) {
	return f.folder, f.err
}

type scanCall struct {
	libraryID     int
	mode, path, t string
}

type blockingStorageScans struct {
	calls   chan scanCall
	release chan struct{}
}

func (s *blockingStorageScans) EnqueueScan(_ context.Context, folderID int, mode, path, trigger string) (bool, error) {
	s.calls <- scanCall{folderID, mode, path, trigger}
	<-s.release
	return true, nil
}

func TestBloemStorageFolderResolverUsesLongestRoot(t *testing.T) {
	r := bloemStorageFolderResolver{folders: fakeStorageFolders{folder: &models.MediaFolder{
		ID:    7,
		Paths: []string{"/media", "/media/films", "relative/root"},
	}}}
	got, err := r.ResolveStorageFolders(context.Background(), 7, []string{
		"/media/films/a.mkv",
		"/media/tv/b.mkv",
		"/elsewhere/c.mkv",
		"relative/root/d.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []storagetrouble.Folder{
		{LibraryID: 7, Root: "/media/films"},
		{LibraryID: 7, Root: "/media"},
		{},
		{},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d folders, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("folder %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestBloemStorageFolderResolverReportsLookupError(t *testing.T) {
	r := bloemStorageFolderResolver{folders: fakeStorageFolders{err: errors.New("db down")}}
	if _, err := r.ResolveStorageFolders(context.Background(), 7, []string{"/media/a.mkv"}); err == nil {
		t.Fatal("want the lookup error")
	}
}

func TestBloemStorageTroubleRecoveryEnqueuesSubtreeScanWithoutBlocking(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scans := &blockingStorageScans{calls: make(chan scanCall, 1), release: make(chan struct{})}
	defer close(scans.release)
	opts := bloemStorageTroubleOptions(ctx, scans, nil)

	returned := make(chan struct{})
	go func() {
		opts.OnRecovered(storagetrouble.Entry{LibraryID: 7, Root: "/media/films", Reason: "eio"})
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("OnRecovered blocked on the scan queue")
	}
	select {
	case call := <-scans.calls:
		want := scanCall{7, scanqueue.ModeSubtree, "/media/films", "storage_recovered"}
		if call != want {
			t.Fatalf("enqueued %+v, want %+v", call, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no scan was enqueued")
	}
}

func TestBloemStorageTroubleWithoutScanQueueDoesNotPanic(t *testing.T) {
	opts := bloemStorageTroubleOptions(context.Background(), nil, nil)
	opts.OnRecovered(storagetrouble.Entry{LibraryID: 7, Root: "/media"})
	opts.OnChange(storagetrouble.Entry{Root: "/media", LibraryID: 7, Reason: "eio"}, true)
	opts.OnChange(storagetrouble.Entry{Root: "/media", LibraryID: 7}, false)
}

type recordingStorageScans struct{ calls chan scanCall }

func (s recordingStorageScans) EnqueueScan(_ context.Context, folderID int, mode, path, trigger string) (bool, error) {
	s.calls <- scanCall{folderID, mode, path, trigger}
	return true, nil
}

func TestBloemStorageRecoveryRescansOnlyWhenFilesMayBeLost(t *testing.T) {
	since := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		reason  string
		missing func(context.Context, int, string, time.Time) (bool, error)
		rescan  bool
	}{
		{"blip marked nothing", "stat_timeout", func(context.Context, int, string, time.Time) (bool, error) { return false, nil }, false},
		{"files marked missing", "eio", func(context.Context, int, string, time.Time) (bool, error) { return true, nil }, true},
		{"empty root", "empty_root", func(context.Context, int, string, time.Time) (bool, error) { return false, nil }, true},
		{"root not found", "not_found", func(context.Context, int, string, time.Time) (bool, error) { return false, nil }, true},
		{"cannot tell", "eio", func(context.Context, int, string, time.Time) (bool, error) { return false, errors.New("db down") }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scans := recordingStorageScans{calls: make(chan scanCall, 1)}
			done := make(chan struct{})
			opts := bloemStorageTroubleOptions(t.Context(), scans, func(ctx context.Context, id int, root string, s time.Time) (bool, error) {
				defer close(done)
				if id != 7 || root != "/media/films" || !s.Equal(since) {
					t.Errorf("asked about %d %s %v", id, root, s)
				}
				return tc.missing(ctx, id, root, s)
			})
			opts.OnRecovered(storagetrouble.Entry{LibraryID: 7, Root: "/media/films", Reason: tc.reason, Since: since})
			if tc.reason == "stat_timeout" || tc.reason == "eio" {
				<-done // the decision is made after the database answered
			}
			if tc.rescan {
				select {
				case <-scans.calls:
				case <-time.After(5 * time.Second):
					t.Fatal("no rescan was queued")
				}
				return
			}
			// The decision goroutine has finished once done closed; a rescan would already be queued.
			select {
			case c := <-scans.calls:
				t.Fatalf("rescanned healthy storage: %+v", c)
			default:
			}
		})
	}
}
