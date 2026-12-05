package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/cache"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/serversettings"
)

// bloemFallbackRootsTimeout bounds each database step of following the
// fallback roots (a read, a sync, a check), including the first at startup.
const bloemFallbackRootsTimeout = 30 * time.Second

// bloemFallbackRescanAfter is how long a retired root may wait for the
// library scan that drops its files before a Sync queues that scan again
// (the first may have failed to queue, or had no queue). Syncs of unchanged
// roots back off, so this re-queues at most once per back-off period.
const bloemFallbackRescanAfter = 10 * time.Minute

// bloemFallbackRootsStore is what following the fallback roots reads and
// writes: the setting, Sync, and the roots Sync tracks.
type bloemFallbackRootsStore struct {
	read    func(ctx context.Context) (string, error)
	sync    func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.SyncReport, error)
	tracked func(ctx context.Context) ([]fallbackroots.Root, error)
	check   func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.State, error)
}

func bloemFallbackRootsPoolStore(pool *pgxpool.Pool) bloemFallbackRootsStore {
	settings := serversettings.NewServerSettingsRepo(pool)
	return bloemFallbackRootsStore{
		read: func(ctx context.Context) (string, error) { return settings.Get(ctx, fallbackroots.SettingKey) },
		sync: func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.SyncReport, error) {
			return fallbackroots.SyncResult(ctx, pool, roots)
		},
		tracked: func(ctx context.Context) ([]fallbackroots.Root, error) { return fallbackroots.Tracked(ctx, pool) },
		check: func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.State, error) {
			return fallbackroots.CheckState(ctx, pool, roots)
		},
	}
}

// seedBloemFallbackRoots installs and populates the process-wide fallback root
// registry early at startup — before ResumeAfterSilo, chapter thumbnails,
// scan queue, or library monitor start — so no early worker ever sees a nil
// registry. startBloemFallbackRoots later reuses this registry and starts the
// background watcher.
func seedBloemFallbackRoots(ctx context.Context, pool *pgxpool.Pool) *fallbackroots.Registry {
	registry := fallbackroots.NewRegistry(nil)
	fallbackroots.SetDefault(registry)
	if pool == nil {
		return registry
	}
	store := bloemFallbackRootsPoolStore(pool)
	bounded := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(ctx, bloemFallbackRootsTimeout)
	}
	trackedCtx, cancel := bounded()
	tracked, err := store.tracked(trackedCtx)
	cancel()
	if err != nil {
		slog.WarnContext(ctx, "fallback roots: could not seed tracked roots at startup", "component", "fallbackroots", "error", err)
	} else if len(tracked) > 0 {
		registry.Set(tracked)
	}
	readCtx, cancel := bounded()
	raw, err := store.read(readCtx)
	cancel()
	if err != nil {
		return registry
	}
	configured, err := fallbackroots.Parse(raw)
	if err != nil {
		return registry
	}
	checkCtx, cancel := bounded()
	state, err := store.check(checkCtx, configured)
	cancel()
	if err == nil {
		registry.Set(state.Fallback)
	}
	return registry
}

// startBloemFallbackRoots installs (or reuses the seeded) process-wide fallback
// root registry and, before it returns, fills it and registers the configured
// roots as library paths (queueing a scan of each newly added one). Then it
// follows bloem.fallback_roots on a settings-changed event for it, and every
// fallbackroots.RefreshInterval it reads the database's State: its registry
// follows another node's Sync, and outstanding work (a rejected root, a
// library path that went missing, a retired root whose files may be gone)
// is synced again, backing off while it stays. It runs until ctx ends.
func startBloemFallbackRoots(ctx context.Context, deps *api.Dependencies, pool *pgxpool.Pool) *fallbackroots.Registry {
	registry := fallbackroots.Default()
	if registry == nil {
		registry = fallbackroots.NewRegistry(nil)
		fallbackroots.SetDefault(registry)
	}

	// Keep a nil queue out of the interface (the nil-interface rule).
	var scans bloemStorageScans
	if deps.LibraryScanQueue != nil {
		scans = deps.LibraryScanQueue
	}

	changed := make(chan struct{}, 1)
	if deps.EventBus != nil {
		if err := deps.EventBus.Subscribe(ctx, cache.ChannelAdmin, func(event cache.Event) {
			if event.Type != cache.EventSettingsChanged || event.Payload != fallbackroots.SettingKey {
				return
			}
			select {
			case changed <- struct{}{}:
			default: // Already pending: coalesce.
			}
		}); err != nil {
			slog.WarnContext(ctx, "fallback roots: settings events unavailable; re-reading on a timer only",
				"component", "fallbackroots", "error", err)
		}
	}

	ticker := time.NewTicker(fallbackroots.RefreshInterval)
	watcher := bootBloemFallbackRoots(ctx, registry, bloemFallbackRootsPoolStore(pool), scans, changed, ticker.C)
	go func() {
		defer ticker.Stop()
		watcher.Run(ctx)
	}()
	return registry
}

// bootBloemFallbackRoots fills the registry before the server serves, so
// fallback files are hidden from the first request: first with the roots
// Sync tracks (which hold even when the setting cannot be read or parsed),
// then with the first refresh of the setting. It returns the watcher to run.
func bootBloemFallbackRoots(
	ctx context.Context,
	registry *fallbackroots.Registry,
	store bloemFallbackRootsStore,
	scans bloemStorageScans,
	changed <-chan struct{},
	tick <-chan time.Time,
) *fallbackroots.Watcher {
	bounded := func(ctx context.Context) (context.Context, context.CancelFunc) {
		return context.WithTimeout(ctx, bloemFallbackRootsTimeout)
	}
	trackedCtx, cancel := bounded(ctx)
	tracked, err := store.tracked(trackedCtx)
	cancel()
	if err != nil {
		slog.WarnContext(ctx, "fallback roots: could not read the tracked roots", "component", "fallbackroots", "error", err)
	} else {
		registry.Set(tracked)
	}

	apply := bloemFallbackRootsApply(registry, store.sync, scans, time.Now)
	watcher := fallbackroots.NewWatcher(fallbackroots.WatchOptions{
		Read: func(ctx context.Context) (string, error) {
			ctx, cancel := bounded(ctx)
			defer cancel()
			return store.read(ctx)
		},
		Changed: changed,
		Tick:    tick,
		Apply: func(ctx context.Context, roots []fallbackroots.Root) error {
			ctx, cancel := bounded(ctx)
			defer cancel()
			return apply(ctx, roots)
		},
		Check: func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.State, error) {
			ctx, cancel := bounded(ctx)
			defer cancel()
			return store.check(ctx, roots)
		},
		Adopt: func(fallback []fallbackroots.Root) { registry.Set(fallback) },
		Logf: func(format string, args ...any) {
			slog.WarnContext(ctx, "fallback roots setting not applied", "component", "fallbackroots", "detail", fmt.Sprintf(format, args...))
		},
	})
	watcher.Refresh(ctx)
	return watcher
}

// bloemFallbackRootsApply registers roots as library paths, then sets the
// registry to what Sync accepted plus the roots it tracks (retired ones
// stay until their files are gone), and only then queues scans: a subtree
// scan of each newly added root, and a library scan of each library that
// lost a root, which drops the files outside its paths (again for a root
// retired longer than bloemFallbackRescanAfter). A rejected root is never in
// the registry; it is logged when the rejections change. A failed Sync is
// returned, and the registry is left as it was, so the watcher retries it.
func bloemFallbackRootsApply(
	registry *fallbackroots.Registry,
	sync func(context.Context, []fallbackroots.Root) (fallbackroots.SyncReport, error),
	scans bloemStorageScans,
	now func() time.Time,
) func(context.Context, []fallbackroots.Root) error {
	var lastRejected string // the watcher calls apply from one goroutine at a time
	return func(ctx context.Context, roots []fallbackroots.Root) error {
		report, err := sync(ctx, roots)
		if err != nil && !errors.Is(err, fallbackroots.ErrRootRejected) {
			return err
		}
		registry.Set(report.Fallback())
		rejected := ""
		if err != nil {
			rejected = err.Error()
		}
		if rejected != lastRejected && rejected != "" {
			slog.WarnContext(ctx, "fallback roots: some roots were not registered", "component", "fallbackroots", "error", err)
		}
		lastRejected = rejected
		for _, root := range report.Added {
			slog.InfoContext(ctx, "fallback root registered", "component", "fallbackroots", "library_id", root.LibraryID, "root", root.Path)
			if root.IsNative() {
				bloemEnqueueFallbackScan(ctx, scans, root.LibraryID, scanqueue.ModeLibrary, "", "fallback_root_added")
			} else {
				bloemEnqueueFallbackScan(ctx, scans, root.LibraryID, scanqueue.ModeSubtree, root.Path, "fallback_root_added")
			}
		}
		rescanned := map[int]bool{}
		rescan := func(libraryID int) {
			if !rescanned[libraryID] {
				rescanned[libraryID] = true
				bloemEnqueueFallbackScan(ctx, scans, libraryID, scanqueue.ModeLibrary, "", "fallback_root_removed")
			}
		}
		for _, root := range report.Removed {
			slog.InfoContext(ctx, "fallback root removed; its files stay hidden until a library scan drops them",
				"component", "fallbackroots", "library_id", root.LibraryID, "root", root.Path)
			rescan(root.LibraryID)
		}
		for _, retired := range report.Retired {
			if now().Sub(retired.Since) >= bloemFallbackRescanAfter {
				rescan(retired.LibraryID)
			}
		}
		return nil
	}
}

// bloemEnqueueFallbackScan queues a scan, or logs why it could not; the
// library's next scan covers what this one would have.
func bloemEnqueueFallbackScan(ctx context.Context, scans bloemStorageScans, libraryID int, mode, path, trigger string) {
	if scans == nil {
		return
	}
	if _, err := scans.EnqueueScan(ctx, libraryID, mode, path, trigger); err != nil {
		slog.WarnContext(ctx, "fallback roots: could not queue a scan", "component", "fallbackroots",
			"library_id", libraryID, "mode", mode, "root", path, "error", err)
	}
}
