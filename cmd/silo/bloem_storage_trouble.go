package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/scanqueue"
	"github.com/Silo-Server/silo-server/internal/scantrigger"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// bloemStorageRecoveryEnqueueTimeout bounds queueing the rescan of a folder
// that recovered.
const bloemStorageRecoveryEnqueueTimeout = 30 * time.Second

// bloemStorageMissingMargin widens the trouble window backwards: a file's
// missing mark lands just before the folder check that marks its folder.
const bloemStorageMissingMargin = time.Minute

// bloemStorageMissingMarked reports whether a file of the library under root
// was marked missing at or after since. A nil one asks for a rescan always.
type bloemStorageMissingMarked func(ctx context.Context, libraryID int, root string, since time.Time) (bool, error)

func bloemStorageMissingMarkedInDB(pool *pgxpool.Pool) bloemStorageMissingMarked {
	return func(ctx context.Context, libraryID int, root string, since time.Time) (bool, error) {
		var found bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM media_files
			WHERE media_folder_id = $1 AND missing_since >= $3
			  AND starts_with(file_path, $2))`,
			libraryID, strings.TrimRight(root, "/")+"/", since.Add(-bloemStorageMissingMargin)).Scan(&found)
		return found, err
	}
}

type bloemStorageFolders interface {
	GetByID(ctx context.Context, id int) (*models.MediaFolder, error)
}

type bloemStorageScans interface {
	EnqueueScan(ctx context.Context, folderID int, mode, path, trigger string) (bool, error)
}

// startBloemStorageTrouble installs the process-wide storage trouble tracker
// the playback preflight learns from, and the resolver that maps a failing
// file to its library root off the request path. Only troubled folders are
// re-probed; one that recovers gets a subtree rescan when its files may have
// been marked missing. It runs until ctx ends.
func startBloemStorageTrouble(ctx context.Context, deps *api.Dependencies) *storagetrouble.Tracker {
	// Keep nil repositories out of the interfaces (the nil-interface rule).
	var scans bloemStorageScans
	if deps.LibraryScanQueue != nil {
		scans = deps.LibraryScanQueue
	}
	var missing bloemStorageMissingMarked
	if deps.DB != nil {
		missing = bloemStorageMissingMarkedInDB(deps.DB)
	}
	tracker := storagetrouble.New(bloemStorageTroubleOptions(ctx, scans, missing))
	storagetrouble.SetDefault(tracker)
	// The storage status as gauges on the operator metrics listener
	// (SILO_METRICS_LISTEN serves the default registry), for monitoring
	// that holds no administrative token.
	if err := handlers.RegisterBloemStorageMetrics(prometheus.DefaultRegisterer); err != nil {
		slog.WarnContext(ctx, "register the storage status metrics", "component", "storagetrouble", "error", err)
	}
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
// recovered folder that may have lost files: one whose reason was an empty or
// missing root, or with files marked missing during the trouble. A blip that
// marked nothing is only cleared, so healthy storage is not walked.
// OnRecovered hands the enqueue to a goroutine, so a slow
// database never stalls the tracker's probe round.
func bloemStorageTroubleOptions(ctx context.Context, scans bloemStorageScans, missing bloemStorageMissingMarked) storagetrouble.Options {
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
		OnRecovered: func(e storagetrouble.Entry) {
			if scans == nil {
				return
			}
			f := storagetrouble.Folder{LibraryID: e.LibraryID, Root: e.Root}
			go func() {
				if ctx.Err() != nil {
					return
				}
				enqueueCtx, cancel := context.WithTimeout(ctx, bloemStorageRecoveryEnqueueTimeout)
				defer cancel()
				if !bloemStorageNeedsRescan(enqueueCtx, e, missing) {
					return
				}
				if _, err := scans.EnqueueScan(enqueueCtx, f.LibraryID, scanqueue.ModeSubtree, f.Root, "storage_recovered"); err != nil {
					slog.WarnContext(ctx, "could not queue the rescan of recovered library storage",
						"component", "storagetrouble", "root", f.Root, "library_id", f.LibraryID, "error", err)
				}
			}()
		},
	}
}

// bloemStorageNeedsRescan reports whether a recovered folder may have lost
// files. When it cannot tell, it says yes.
func bloemStorageNeedsRescan(ctx context.Context, e storagetrouble.Entry, missing bloemStorageMissingMarked) bool {
	if e.Reason == "empty_root" || e.Reason == rootcheck.ErrCodeNotFound || missing == nil {
		return true
	}
	marked, err := missing(ctx, e.LibraryID, e.Root, e.Since)
	if err != nil {
		slog.WarnContext(ctx, "could not tell whether recovered storage lost files; rescanning it",
			"component", "storagetrouble", "root", e.Root, "library_id", e.LibraryID, "error", err)
		return true
	}
	return marked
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
