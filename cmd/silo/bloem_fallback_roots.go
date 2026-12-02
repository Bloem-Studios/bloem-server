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

// bloemFallbackRootsTimeout bounds one read, sync and scan enqueue of the
// fallback roots, including the first one at startup.
const bloemFallbackRootsTimeout = 30 * time.Second

type bloemFallbackRootsSync func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.SyncReport, error)

// startBloemFallbackRoots installs the process-wide fallback root registry,
// registers the configured roots as library paths and queues a scan of each
// newly added one before it returns, then follows bloem.fallback_roots: on a
// settings-changed event for it, and every fallbackroots.RefreshInterval for
// an event this node missed. It runs until ctx ends.
func startBloemFallbackRoots(ctx context.Context, deps *api.Dependencies, pool *pgxpool.Pool) *fallbackroots.Registry {
	registry := fallbackroots.NewRegistry(nil)
	fallbackroots.SetDefault(registry)

	// Keep a nil queue out of the interface (the nil-interface rule).
	var scans bloemStorageScans
	if deps.LibraryScanQueue != nil {
		scans = deps.LibraryScanQueue
	}
	settings := serversettings.NewServerSettingsRepo(pool)
	sync := func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.SyncReport, error) {
		return fallbackroots.SyncResult(ctx, pool, roots)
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
	apply := bloemFallbackRootsApply(registry, sync, scans)
	watcher := fallbackroots.NewWatcher(fallbackroots.WatchOptions{
		Read: func(ctx context.Context) (string, error) {
			readCtx, cancel := context.WithTimeout(ctx, bloemFallbackRootsTimeout)
			defer cancel()
			return settings.Get(readCtx, fallbackroots.SettingKey)
		},
		Changed: changed,
		Tick:    ticker.C,
		Apply: func(ctx context.Context, roots []fallbackroots.Root) error {
			applyCtx, cancel := context.WithTimeout(ctx, bloemFallbackRootsTimeout)
			defer cancel()
			return apply(applyCtx, roots)
		},
		Logf: func(format string, args ...any) {
			slog.WarnContext(ctx, "fallback roots setting not applied", "component", "fallbackroots", "detail", fmt.Sprintf(format, args...))
		},
	})
	// The first refresh runs before the server serves, so fallback files are
	// hidden from the first request.
	watcher.Refresh(ctx)
	go func() {
		defer ticker.Stop()
		watcher.Run(ctx)
	}()
	return registry
}

// bloemFallbackRootsApply puts roots into the registry first, so their files
// are hidden before any scan catalogs them, then registers them as library
// paths. Each newly added root gets a subtree scan; a library that lost a
// root gets a library scan, which drops the files outside its paths. A root
// Sync rejects is logged and not retried until the setting changes; a failed
// Sync is returned, so the watcher retries it.
func bloemFallbackRootsApply(registry *fallbackroots.Registry, sync bloemFallbackRootsSync, scans bloemStorageScans) func(context.Context, []fallbackroots.Root) error {
	return func(ctx context.Context, roots []fallbackroots.Root) error {
		registry.Set(roots)
		report, err := sync(ctx, roots)
		if err != nil {
			if !errors.Is(err, fallbackroots.ErrRootRejected) {
				return err
			}
			slog.WarnContext(ctx, "fallback roots: some roots were not registered", "component", "fallbackroots", "error", err)
		}
		for _, root := range report.Added {
			slog.InfoContext(ctx, "fallback root registered", "component", "fallbackroots", "library_id", root.LibraryID, "root", root.Path)
			bloemEnqueueFallbackScan(ctx, scans, root.LibraryID, scanqueue.ModeSubtree, root.Path, "fallback_root_added")
		}
		rescanned := map[int]bool{}
		for _, root := range report.Removed {
			slog.InfoContext(ctx, "fallback root removed", "component", "fallbackroots", "library_id", root.LibraryID, "root", root.Path)
			if rescanned[root.LibraryID] {
				continue
			}
			rescanned[root.LibraryID] = true
			bloemEnqueueFallbackScan(ctx, scans, root.LibraryID, scanqueue.ModeLibrary, "", "fallback_root_removed")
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
