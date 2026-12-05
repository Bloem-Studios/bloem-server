package fallbackroots

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// State is what the database says about the fallback roots, read in one
// query: which roots are fallback, and whether a Sync has work to do.
type State struct {
	// Fallback is what SyncReport.Fallback would be: the tracked roots
	// (current, and retired ones no library path covers) and the
	// configured roots that are library paths of their library.
	Fallback []Root
	// Dirty describes the work a Sync would do, the same text while the
	// same work is outstanding; "" when there is none. Work is a retired
	// root, a tracked root that is not configured, a configured root that
	// is not a library path of its library (rejected, or removed by an
	// admin), or one that is not tracked yet.
	Dirty string
}

// CheckState reads the State for the configured roots. Every node calls it
// on its timer so that its registry follows a Sync another node ran.
func CheckState(ctx context.Context, pool *pgxpool.Pool, roots []Root) (State, error) {
	var fsLibraries, nativeLibraries []int64
	var fsPaths, nativeSourceKeys, nativeDirIDs, nativeLogicalPaths []string
	for _, r := range roots {
		if r.IsNative() {
			nativeLibraries = append(nativeLibraries, int64(r.LibraryID))
			nativeSourceKeys = append(nativeSourceKeys, r.SourceKey)
			nativeDirIDs = append(nativeDirIDs, r.DirectoryID)
			nativeLogicalPaths = append(nativeLogicalPaths, r.LogicalPath)
		} else {
			fsLibraries = append(fsLibraries, int64(r.LibraryID))
			fsPaths = append(fsPaths, r.Path)
		}
	}
	rows, err := pool.Query(ctx, `
		WITH c AS (SELECT * FROM unnest($1::bigint[], $2::text[]) AS c(library_id, path)),
		     nc AS (SELECT * FROM unnest($3::bigint[], $4::uuid[], $5::text[], $6::text[]) AS nc(library_id, source_key, directory_id, logical_path))
		SELECT t.library_id, t.path, '', '', '', CASE
			WHEN t.retired_at IS NOT NULL AND `+coveredSQL+` THEN 'covered'
			WHEN t.retired_at IS NOT NULL THEN 'retired'
			WHEN NOT EXISTS (SELECT 1 FROM c WHERE c.path = t.path AND c.library_id = t.library_id) THEN 'unconfigured'
			ELSE 'tracked' END
		FROM bloem_fallback_root_paths t
		UNION ALL
		SELECT c.library_id, c.path, '', '', '', CASE
			WHEN NOT EXISTS (SELECT 1 FROM media_folder_paths p WHERE p.path = c.path AND p.media_folder_id = c.library_id) THEN 'unregistered'
			WHEN NOT EXISTS (SELECT 1 FROM bloem_fallback_root_paths t
				WHERE t.path = c.path AND t.library_id = c.library_id AND t.retired_at IS NULL) THEN 'untracked'
			ELSE 'configured' END
		FROM c
		UNION ALL
		SELECT t.library_id, t.path, t.source_key::text, t.directory_id, t.logical_path, CASE
			WHEN t.retired_at IS NOT NULL THEN 'retired'
			WHEN NOT EXISTS (SELECT 1 FROM nc WHERE nc.library_id = t.library_id AND nc.source_key = t.source_key) THEN 'unconfigured'
			ELSE 'tracked' END
		FROM bloem_fallback_storage_locations t
		UNION ALL
		SELECT nc.library_id, COALESCE(t.path, ''), nc.source_key::text, nc.directory_id, nc.logical_path, CASE
			WHEN t.location_id IS NULL OR l.id IS NULL THEN 'unregistered'
			WHEN t.directory_id <> nc.directory_id OR t.logical_path <> nc.logical_path THEN 'changed'
			ELSE 'configured' END
		FROM nc
		LEFT JOIN bloem_fallback_storage_locations t
			ON t.library_id = nc.library_id AND t.source_key = nc.source_key AND t.retired_at IS NULL
		LEFT JOIN library_storage_locations l
			ON l.id = t.location_id AND l.folder_id = nc.library_id`,
		fsLibraries, fsPaths, nativeLibraries, nativeSourceKeys, nativeDirIDs, nativeLogicalPaths)
	if err != nil {
		return State{}, fmt.Errorf("check fallback roots: %w", err)
	}
	defer rows.Close()
	var (
		trackedFallback    []Root
		configuredFallback []Root
		dirty              []string
	)
	for rows.Next() {
		var (
			r    Root
			kind string
		)
		if err := rows.Scan(&r.LibraryID, &r.Path, &r.SourceKey, &r.DirectoryID, &r.LogicalPath, &kind); err != nil {
			return State{}, fmt.Errorf("check fallback roots: %w", err)
		}
		switch kind {
		case "covered", "unregistered":
			// Not fallback: a library path covers it, or it is no library
			// path/location of its library.
		case "configured", "untracked", "changed":
			if r.Path != "" {
				configuredFallback = append(configuredFallback, r)
			}
		default:
			if r.Path != "" {
				trackedFallback = append(trackedFallback, r)
			}
		}
		switch kind {
		case "tracked", "configured":
		default:
			dirty = append(dirty, fmt.Sprintf("%s %d %s", kind, r.LibraryID, r.describe()))
		}
	}
	if err := rows.Err(); err != nil {
		return State{}, fmt.Errorf("check fallback roots: %w", err)
	}
	slices.Sort(dirty)
	// The database tracks a root by library and path (or source_key); its
	// mirrors_prefix comes from the setting, as in SyncReport.Accepted.
	// Configured roots take precedence over tracked/retired rows for the same
	// path, matching SyncReport.Fallback() = mergeRoots(Accepted, Tracked).
	configured := make(map[Root]Root, len(roots))
	for _, r := range roots {
		configured[r.key()] = r
	}
	applyConfig := func(list []Root) {
		for i, r := range list {
			if c, ok := configured[r.key()]; ok {
				c.Path = r.Path
				list[i] = c
			}
		}
	}
	applyConfig(configuredFallback)
	applyConfig(trackedFallback)
	return State{Fallback: mergeRoots(configuredFallback, trackedFallback), Dirty: strings.Join(dirty, "; ")}, nil
}

// Tracked returns the tracked roots that are fallback whatever the setting
// says: current ones and retired ones no library path covers. A node uses
// them when the setting cannot be read or parsed.
func Tracked(ctx context.Context, pool *pgxpool.Pool) ([]Root, error) {
	var roots []Root
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		roots, _, err = readTrackedRoots(ctx, tx)
		return err
	})
	return roots, err
}

// readTrackedRoots returns the tracking rows no library path covers again
// (after Sync, none is), sorted by path, and the retired ones among them.
func readTrackedRoots(ctx context.Context, tx pgx.Tx) ([]Root, []RetiredRoot, error) {
	rows, err := tx.Query(ctx, `
		SELECT library_id, path, source_key, directory_id, logical_path, retired_at FROM (
			SELECT t.library_id, t.path, '' AS source_key, '' AS directory_id, '' AS logical_path, t.retired_at
			FROM bloem_fallback_root_paths t
			WHERE t.retired_at IS NULL OR NOT `+coveredSQL+`
			UNION ALL
			SELECT t.library_id, t.path, t.source_key::text, t.directory_id, t.logical_path, t.retired_at
			FROM bloem_fallback_storage_locations t
		) all_roots
		ORDER BY path`)
	if err != nil {
		return nil, nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	defer rows.Close()
	var (
		roots   []Root
		retired []RetiredRoot
	)
	for rows.Next() {
		var (
			r     Root
			since *time.Time
		)
		if err := rows.Scan(&r.LibraryID, &r.Path, &r.SourceKey, &r.DirectoryID, &r.LogicalPath, &since); err != nil {
			return nil, nil, fmt.Errorf("read fallback root paths: %w", err)
		}
		roots = append(roots, r)
		if since != nil {
			retired = append(retired, RetiredRoot{Root: r, Since: *since})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	return roots, retired, nil
}
