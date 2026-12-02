package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
)

type recordingScans struct {
	calls []scanCall
	// before, when set, runs at each enqueue (to check the registry then).
	before func()
}

func (s *recordingScans) EnqueueScan(_ context.Context, folderID int, mode, path, trigger string) (bool, error) {
	if s.before != nil {
		s.before()
	}
	s.calls = append(s.calls, scanCall{folderID, mode, path, trigger})
	return true, nil
}

func TestBloemFallbackRootsApplyRegistersOnlyAcceptedAndTrackedRoots(t *testing.T) {
	registry := fallbackroots.NewRegistry(nil)
	scans := &recordingScans{}
	scans.before = func() {
		if !registry.IsFallback("/fb/movies/a.mkv") {
			t.Error("the registry must hold the new roots before their scans are queued")
		}
	}
	movies := fallbackroots.Root{LibraryID: 3, Path: "/fb/movies"}
	containing := fallbackroots.Root{LibraryID: 2, Path: "/mnt/sharedrives"}
	retired := fallbackroots.Root{LibraryID: 5, Path: "/fb/old"}
	roots := []fallbackroots.Root{movies, containing}
	var synced []fallbackroots.Root
	sync := func(_ context.Context, got []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		synced = got
		if registry.IsFallback("/fb/movies/a.mkv") {
			t.Error("the registry must not change before Sync commits")
		}
		return fallbackroots.SyncReport{
			Added:    []fallbackroots.Root{movies},
			Removed:  []fallbackroots.Root{retired, {LibraryID: 5, Path: "/fb/older"}},
			Accepted: []fallbackroots.Root{movies},
			Tracked:  []fallbackroots.Root{retired, movies},
		}, fmt.Errorf("%w: library 2 path /mnt/sharedrives: it overlaps library path /mnt/sharedrives/films",
			fallbackroots.ErrRootRejected)
	}
	apply := bloemFallbackRootsApply(registry, sync, scans, time.Now)
	if err := apply(context.Background(), roots); err != nil {
		t.Fatalf("a rejected root must not fail the apply: %v", err)
	}
	if !slices.Equal(synced, roots) {
		t.Fatalf("synced %v", synced)
	}
	// The rejected containing root never reaches the registry, so the
	// library's primaries under it stay ordinary versions.
	if registry.IsFallback("/mnt/sharedrives/films/Heat.mkv") {
		t.Fatal("a rejected root must not be fallback")
	}
	if !registry.IsFallback("/fb/old/b.mkv") {
		t.Fatal("a retired root stays fallback until its files are gone")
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
	registry := fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: "/fb/kept"}})
	scans := &recordingScans{}
	sync := func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		return fallbackroots.SyncReport{}, errors.New("database down")
	}
	apply := bloemFallbackRootsApply(registry, sync, scans, time.Now)
	if err := apply(context.Background(), []fallbackroots.Root{{LibraryID: 1, Path: "/fb"}}); err == nil {
		t.Fatal("a failed sync must fail the apply so it is retried")
	}
	if len(scans.calls) != 0 || !registry.IsFallback("/fb/kept/a.mkv") {
		t.Fatalf("a failed sync must change nothing: scans %+v, registry %v", scans.calls, registry.Roots())
	}
	// Without a scan queue the roots still register.
	apply = bloemFallbackRootsApply(registry, func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		root := fallbackroots.Root{LibraryID: 1, Path: "/fb"}
		return fallbackroots.SyncReport{Added: []fallbackroots.Root{root}, Accepted: []fallbackroots.Root{root}}, nil
	}, nil, time.Now)
	if err := apply(context.Background(), []fallbackroots.Root{{LibraryID: 1, Path: "/fb"}}); err != nil {
		t.Fatal(err)
	}
	if !registry.IsFallback("/fb/a.mkv") {
		t.Fatal("the accepted root must register")
	}
}

// With an unreadable or invalid setting at startup, the roots Sync tracks
// are still fallback before the server serves.
func TestBloemFallbackRootsBootKeepsTrackedRootsWithoutAValidSetting(t *testing.T) {
	tracked := []fallbackroots.Root{{LibraryID: 1, Path: "/fb/tracked"}}
	for name, read := range map[string]func(context.Context) (string, error){
		"invalid":    func(context.Context) (string, error) { return `[{"library_id":1,"path":"relative"}]`, nil },
		"unreadable": func(context.Context) (string, error) { return "", errors.New("database down") },
	} {
		t.Run(name, func(t *testing.T) {
			registry := fallbackroots.NewRegistry(nil)
			store := bloemFallbackRootsStore{
				read: read,
				sync: func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
					t.Error("an invalid setting must not be synced")
					return fallbackroots.SyncReport{}, nil
				},
				tracked: func(context.Context) ([]fallbackroots.Root, error) { return tracked, nil },
				check: func(context.Context, []fallbackroots.Root) (fallbackroots.State, error) {
					return fallbackroots.State{}, nil
				},
			}
			bootBloemFallbackRoots(context.Background(), registry, store, nil, nil, nil)
			if !registry.IsFallback("/fb/tracked/a.mkv") {
				t.Fatalf("registry = %v, want the tracked roots", registry.Roots())
			}
		})
	}

	// A valid setting replaces them with what Sync reports.
	registry := fallbackroots.NewRegistry(nil)
	accepted := fallbackroots.Root{LibraryID: 2, Path: "/fb/new"}
	store := bloemFallbackRootsStore{
		read: func(context.Context) (string, error) { return `[{"library_id":2,"path":"/fb/new"}]`, nil },
		sync: func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
			return fallbackroots.SyncReport{Accepted: []fallbackroots.Root{accepted}, Tracked: []fallbackroots.Root{accepted}}, nil
		},
		tracked: func(context.Context) ([]fallbackroots.Root, error) { return tracked, nil },
		check: func(context.Context, []fallbackroots.Root) (fallbackroots.State, error) {
			return fallbackroots.State{}, nil
		},
	}
	bootBloemFallbackRoots(context.Background(), registry, store, nil, nil, nil)
	if registry.IsFallback("/fb/tracked/a.mkv") || !registry.IsFallback("/fb/new/a.mkv") {
		t.Fatalf("registry = %v", registry.Roots())
	}
}

// A retired root still waiting for its files to go gets its library scan
// queued again once it is older than bloemFallbackRescanAfter (the first
// enqueue may have failed); a recent one does not.
func TestBloemFallbackRootsApplyRequeuesTheScanOfAnOldRetiredRoot(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	registry := fallbackroots.NewRegistry(nil)
	scans := &recordingScans{}
	old := fallbackroots.Root{LibraryID: 7, Path: "/fb/old"}
	recent := fallbackroots.Root{LibraryID: 8, Path: "/fb/recent"}
	sync := func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		return fallbackroots.SyncReport{
			Tracked: []fallbackroots.Root{old, recent},
			Retired: []fallbackroots.RetiredRoot{
				{Root: old, Since: now.Add(-bloemFallbackRescanAfter)},
				{Root: recent, Since: now.Add(-time.Minute)},
			},
		}, nil
	}
	apply := bloemFallbackRootsApply(registry, sync, scans, func() time.Time { return now })
	if err := apply(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	want := []scanCall{{7, scanqueue.ModeLibrary, "", "fallback_root_removed"}}
	if !slices.Equal(scans.calls, want) {
		t.Fatalf("scans = %+v, want %+v", scans.calls, want)
	}
	if !registry.IsFallback("/fb/old/a.mkv") || !registry.IsFallback("/fb/recent/a.mkv") {
		t.Fatalf("registry = %v", registry.Roots())
	}
}

// Each tick adopts the database's fallback roots, so a node follows a Sync
// another node ran even when it has nothing to sync itself.
func TestBloemFallbackRootsTickAdoptsTheDatabaseState(t *testing.T) {
	registry := fallbackroots.NewRegistry(nil)
	healed := fallbackroots.Root{LibraryID: 2, Path: "/fb/healed"}
	syncs := 0
	store := bloemFallbackRootsStore{
		read: func(context.Context) (string, error) { return `[{"library_id":2,"path":"/fb/healed"}]`, nil },
		sync: func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error) {
			syncs++
			return fallbackroots.SyncReport{}, fmt.Errorf("%w: not yet", fallbackroots.ErrRootRejected)
		},
		tracked: func(context.Context) ([]fallbackroots.Root, error) { return nil, nil },
		check: func(context.Context, []fallbackroots.Root) (fallbackroots.State, error) {
			return fallbackroots.State{Fallback: []fallbackroots.Root{healed}}, nil
		},
	}
	watcher := bootBloemFallbackRoots(context.Background(), registry, store, nil, nil, nil)
	if registry.IsFallback("/fb/healed/a.mkv") || syncs != 1 {
		t.Fatalf("boot: registry %v, syncs %d", registry.Roots(), syncs)
	}
	watcher.Refresh(context.Background())
	if !registry.IsFallback("/fb/healed/a.mkv") || syncs != 1 {
		t.Fatalf("tick: registry %v, syncs %d", registry.Roots(), syncs)
	}
}
