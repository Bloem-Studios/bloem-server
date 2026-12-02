package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
)

type recordingScans struct{ calls []scanCall }

func (s *recordingScans) EnqueueScan(_ context.Context, folderID int, mode, path, trigger string) (bool, error) {
	s.calls = append(s.calls, scanCall{folderID, mode, path, trigger})
	return true, nil
}

func TestBloemFallbackRootsApplyRegistersSyncsAndScans(t *testing.T) {
	registry := fallbackroots.NewRegistry(nil)
	scans := &recordingScans{}
	roots := []fallbackroots.Root{{LibraryID: 3, Path: "/fb/movies"}, {LibraryID: 4, Path: "/fb/shows"}}
	var synced []fallbackroots.Root
	sync := func(_ context.Context, got []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		synced = got
		if !registry.IsFallback("/fb/movies/a.mkv") {
			t.Error("the registry must hide fallback files before their roots are scanned")
		}
		return fallbackroots.SyncReport{
			Added:   []fallbackroots.Root{{LibraryID: 3, Path: "/fb/movies"}},
			Removed: []fallbackroots.Root{{LibraryID: 5, Path: "/fb/old"}, {LibraryID: 5, Path: "/fb/older"}},
		}, fmt.Errorf("%w: library 9 path /x: no such library", fallbackroots.ErrRootRejected)
	}
	apply := bloemFallbackRootsApply(registry, sync, scans)
	if err := apply(context.Background(), roots); err != nil {
		t.Fatalf("a rejected root must not fail the apply: %v", err)
	}
	if !slices.Equal(synced, roots) || !slices.Equal(registry.Roots(), roots) {
		t.Fatalf("synced %v, registry %v", synced, registry.Roots())
	}
	want := []scanCall{
		{3, scanqueue.ModeSubtree, "/fb/movies", "fallback_root_added"},
		{5, scanqueue.ModeLibrary, "", "fallback_root_removed"},
	}
	if !slices.Equal(scans.calls, want) {
		t.Fatalf("scans = %+v, want %+v", scans.calls, want)
	}
}

func TestBloemFallbackRootsApplyRetriesFailedSync(t *testing.T) {
	registry := fallbackroots.NewRegistry(nil)
	scans := &recordingScans{}
	sync := func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		return fallbackroots.SyncReport{}, errors.New("database down")
	}
	apply := bloemFallbackRootsApply(registry, sync, scans)
	if err := apply(context.Background(), []fallbackroots.Root{{LibraryID: 1, Path: "/fb"}}); err == nil {
		t.Fatal("a failed sync must fail the apply so it is retried")
	}
	if len(scans.calls) != 0 {
		t.Fatalf("scans = %+v", scans.calls)
	}
	// Without a scan queue the roots still register.
	apply = bloemFallbackRootsApply(registry, func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		return fallbackroots.SyncReport{Added: []fallbackroots.Root{{LibraryID: 1, Path: "/fb"}}}, nil
	}, nil)
	if err := apply(context.Background(), []fallbackroots.Root{{LibraryID: 1, Path: "/fb"}}); err != nil {
		t.Fatal(err)
	}
}
