package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/scantrigger"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// bloemStorageRecoveryEnqueueTimeout bounds queueing the rescan of a folder
// that recovered.
const bloemStorageRecoveryEnqueueTimeout = 30 * time.Second

type bloemStorageFolders interface {
	GetByID(ctx context.Context, id int) (*models.MediaFolder, error)
}

type bloemStorageScans interface {
	EnqueueScan(ctx context.Context, folderID int, mode, path, trigger string) (bool, error)
}

// startBloemStorageTrouble installs the process-wide storage trouble tracker
// the playback preflight learns from, and the resolver that maps a failing
// file to its library root off the request path. Only troubled folders are
// re-probed; one that recovers gets a subtree rescan. It runs until ctx ends.
func startBloemStorageTrouble(ctx context.Context, deps *api.Dependencies) *storagetrouble.Tracker {
	// Keep nil repositories out of the interfaces (the nil-interface rule).
	var scans bloemStorageScans
	if deps.LibraryScanQueue != nil {
		scans = deps.LibraryScanQueue
	}
	tracker := storagetrouble.New(bloemStorageTroubleOptions(ctx, scans))
	storagetrouble.SetDefault(tracker)
	if deps.FolderRepo != nil {
		handlers.SetStorageFolderResolver(bloemStorageFolderResolver{folders: deps.FolderRepo})
	}
	if deps.FileRepo != nil {
		handlers.SetPlaybackFileLookup(deps.FileRepo)
	}
	go tracker.Run(ctx)
	return tracker
}

// bloemStorageTroubleOptions logs trouble changes and queues a rescan of a
// recovered folder. OnRecovered hands the enqueue to a goroutine, so a slow
// database never stalls the tracker's probe round.
func bloemStorageTroubleOptions(ctx context.Context, scans bloemStorageScans) storagetrouble.Options {
	return storagetrouble.Options{
		OnChange: func(e storagetrouble.Entry, inTrouble bool) {
			if inTrouble {
				slog.WarnContext(ctx, "library storage is in trouble; playback under it answers 503 until it recovers",
					"component", "storagetrouble", "root", e.Root, "library_id", e.LibraryID, "reason", e.Reason)
				return
			}
			slog.InfoContext(ctx, "library storage recovered",
				"component", "storagetrouble", "root", e.Root, "library_id", e.LibraryID, "reason", e.Reason)
		},
		OnRecovered: func(f storagetrouble.Folder) {
			if scans == nil {
				return
			}
			go func() {
				if ctx.Err() != nil {
					return
				}
				enqueueCtx, cancel := context.WithTimeout(ctx, bloemStorageRecoveryEnqueueTimeout)
				defer cancel()
				if _, err := scans.EnqueueScan(enqueueCtx, f.LibraryID, scanqueue.ModeSubtree, f.Root, "storage_recovered"); err != nil {
					slog.WarnContext(ctx, "could not queue the rescan of recovered library storage",
						"component", "storagetrouble", "root", f.Root, "library_id", f.LibraryID, "error", err)
				}
			}()
		},
	}
}

// bloemStorageFolderResolver maps file paths to the library root holding
// them: the library's paths from the database, then the longest root that
// contains each file. It never yields an empty or relative root.
type bloemStorageFolderResolver struct {
	folders bloemStorageFolders
}

func (r bloemStorageFolderResolver) ResolveStorageFolders(ctx context.Context, libraryID int, paths []string) ([]storagetrouble.Folder, error) {
	folder, err := r.folders.GetByID(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	out := make([]storagetrouble.Folder, len(paths))
	if folder == nil {
		return out, nil
	}
	roots := make([]string, 0, len(folder.Paths))
	for _, root := range folder.Paths {
		if root != "" && filepath.IsAbs(root) {
			roots = append(roots, root)
		}
	}
	for i, p := range paths {
		root, err := scantrigger.LongestMatchingRoot(p, roots)
		if err != nil || root == "" || !filepath.IsAbs(root) {
			continue
		}
		out[i] = storagetrouble.Folder{LibraryID: libraryID, Root: root}
	}
	return out, nil
}
