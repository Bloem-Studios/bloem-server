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
	opts := bloemStorageTroubleOptions(ctx, scans)

	returned := make(chan struct{})
	go func() {
		opts.OnRecovered(storagetrouble.Folder{LibraryID: 7, Root: "/media/films"})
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
	opts := bloemStorageTroubleOptions(context.Background(), nil)
	opts.OnRecovered(storagetrouble.Folder{LibraryID: 7, Root: "/media"})
	opts.OnChange(storagetrouble.Entry{Root: "/media", LibraryID: 7, Reason: "eio"}, true)
	opts.OnChange(storagetrouble.Entry{Root: "/media", LibraryID: 7}, false)
}
