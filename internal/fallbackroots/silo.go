package fallbackroots

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/database/readtx"
)

// Handing a switchable database to stock Silo (docs/architecture/
// silo-backend-switching.md). Stock Silo knows nothing of fallback roots: it
// would scan a fallback root that is a library path, and list every file
// under it as an ordinary version anyone can pick. So before Silo serves,
// WithdrawForSilo removes the library paths Sync added and FilesToWithdraw
// names the files to drop from the catalog. The tracking rows stay: a
// current root whose library path is gone is the mark that Bloem's next Sync
// adds it back (SiloStatus.Withdrawn).

// RunningNodesWindow is how recent a node heartbeat must be to count the
// node as running. Nodes beat every 15 s and remove their heartbeat when
// they stop cleanly; a crashed node's ages out after this window.
const RunningNodesWindow = 2 * time.Minute

// SiloStatus counts the fallback roots as stock Silo would meet them.
type SiloStatus struct {
	// Registered are the roots Sync added that are library paths now:
	// stock Silo would scan them. WithdrawForSilo removes them.
	Registered int
	// Withdrawn are roots Sync added whose library path is gone (withdrawn
	// for stock Silo, or removed by an admin): Bloem's next Sync adds them
	// back if they are still configured.
	Withdrawn int
	// Admin are roots an admin had made library paths of their library
	// before they were configured. They stay library paths, and stock Silo
	// lists their files as ordinary versions.
	Admin int
	// Files are the catalog's files that prepare deletes (FilesToWithdraw):
	// stock Silo would list them as ordinary versions.
	Files int
	// FallbackOnly are the movies and episodes whose only present file in
	// their library is among Files (FallbackOnlyItems).
	FallbackOnly int
	// RunningNodes are the nodes with a heartbeat within RunningNodesWindow.
	RunningNodes int
}

// Pending reports whether prepare has fallback work left: a root stock Silo
// would scan, or files it would list.
func (s SiloStatus) Pending() bool { return s.Registered > 0 || s.Files > 0 }

// ReadSiloStatus reads the SiloStatus. Its counts read every fallback copy
// (filesToWithdrawSQL), so it serves status and prepare, not Bloem's start
// (WithdrawnRoots).
func ReadSiloStatus(ctx context.Context, pool *pgxpool.Pool) (SiloStatus, error) {
	var s SiloStatus
	err := readtx.Query(ctx, pool, `
		WITH tracked AS (
			SELECT t.retired_at, t.origin, p.id IS NOT NULL AS present
			FROM bloem_fallback_root_paths t
			LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id
			UNION ALL
			SELECT t.retired_at, t.origin, l.id IS NOT NULL AS present
			FROM bloem_fallback_storage_locations t
			LEFT JOIN library_storage_locations l ON l.id = t.location_id AND l.folder_id = t.library_id
		)
		SELECT count(*) FILTER (WHERE retired_at IS NULL AND origin = $1 AND present),
		       count(*) FILTER (WHERE retired_at IS NULL AND origin = $1 AND NOT present),
		       count(*) FILTER (WHERE retired_at IS NULL AND origin = $2 AND present),
		       (SELECT count(*) FROM (`+filesToWithdrawSQL+`) f),
		       (SELECT count(*) FROM (`+fallbackOnlySQL+`) o),
		       (SELECT count(*) FROM node_heartbeats WHERE updated_at > now() - $3::interval)
		FROM tracked`,
		[]any{originAdded, originAdmin, RunningNodesWindow.String()},
		func(rows pgx.Rows) error {
			if !rows.Next() {
				return rows.Err()
			}
			return rows.Scan(&s.Registered, &s.Withdrawn, &s.Admin, &s.Files, &s.FallbackOnly, &s.RunningNodes)
		}, readtx.NoJIT)
	if err != nil {
		return SiloStatus{}, fmt.Errorf("read fallback roots for Silo: %w", err)
	}
	return s, nil
}

// WithdrawnRoots counts the current roots Sync added whose library path or
// storage location is gone (SiloStatus.Withdrawn), reading only the tracking
// and path/location rows: Bloem runs it at every start.
func WithdrawnRoots(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `
		SELECT (
			SELECT count(*) FROM bloem_fallback_root_paths t
			WHERE t.retired_at IS NULL AND t.origin = $1
			  AND NOT EXISTS (SELECT 1 FROM media_folder_paths p WHERE p.path = t.path AND p.media_folder_id = t.library_id)
		) + (
			SELECT count(*) FROM bloem_fallback_storage_locations t
			WHERE t.retired_at IS NULL AND t.origin = $1
			  AND NOT EXISTS (SELECT 1 FROM library_storage_locations l WHERE l.id = t.location_id AND l.folder_id = t.library_id)
		)`,
		originAdded).Scan(&n); err != nil {
		return 0, fmt.Errorf("count withdrawn fallback roots: %w", err)
	}
	return n, nil
}

// WithdrawForSilo removes the library path (or native storage location) of
// every current root Sync added, and returns those roots. Their tracking rows
// stay, so Bloem's next Sync adds the roots back. An admin's own path stays a
// library path. It runs under Sync's lock, in Sync's lock order; running it
// again is safe.
func WithdrawForSilo(ctx context.Context, pool *pgxpool.Pool) ([]Root, error) {
	var withdrawn []Root
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		withdrawn = nil
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, syncLockKey); err != nil {
			return fmt.Errorf("lock fallback roots: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			SELECT id FROM media_folders
			WHERE id IN (SELECT library_id FROM bloem_fallback_root_paths)
			   OR id IN (SELECT library_id FROM bloem_fallback_storage_locations)
			ORDER BY id FOR KEY SHARE`); err != nil {
			return fmt.Errorf("lock libraries: %w", err)
		}
		tracked, err := readTracked(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range tracked {
			if t.retired || t.origin != originAdded || t.current == nil {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM media_folder_paths WHERE id = $1`, *t.current); err != nil {
				return fmt.Errorf("withdraw fallback root %s: %w", t.root.Path, err)
			}
			withdrawn = append(withdrawn, t.root)
		}
		nativeTracked, err := readTrackedNative(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range nativeTracked {
			if t.retired || t.origin != originAdded || !t.exists {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM library_storage_locations WHERE id = $1 AND folder_id = $2`, t.locationID, t.libraryID); err != nil {
				return fmt.Errorf("withdraw fallback storage location %s: %w", t.path, err)
			}
			withdrawn = append(withdrawn, Root{
				LibraryID:   t.libraryID,
				Path:        t.path,
				SourceKey:   t.sourceKey.String(),
				DirectoryID: t.directoryID,
				LogicalPath: t.logicalPath,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("withdraw fallback roots for Silo: %w", err)
	}
	return withdrawn, nil
}

// filesToWithdrawSQL selects the files that prepare deletes: under a
// tracked root (current or retired) of their library, and outside every
// path of their library that stays after WithdrawForSilo (all but the
// current roots Sync added). That is what the scanner's ListIDsOutsideRoots
// finds once the roots are withdrawn: a path covers a file at or under it,
// so a library path that is an ancestor of a root keeps its files, and
// another library's path keeps none. Before and after the withdrawal it
// selects the same files. It selects only the columns the queries here use,
// and reaches the files from the (few) tracking rows by an index range scan
// per root (idx_media_files_folder_file_path_pattern), never by reading
// every file: OFFSET 0 keeps the lateral subquery from being flattened into
// a join the planner may run over the whole table.
const filesToWithdrawSQL = `
	SELECT DISTINCT mf.id, mf.media_folder_id, mf.content_id, mf.episode_id, mf.extra_id, mf.missing_since,
	       mf.season_number, mf.episode_number
	FROM (
		SELECT library_id, path FROM bloem_fallback_root_paths
		UNION ALL
		SELECT library_id, path FROM bloem_fallback_storage_locations
	) t
	CROSS JOIN LATERAL (
		SELECT f.id, f.media_folder_id, f.file_path, f.content_id, f.episode_id, f.extra_id, f.missing_since,
		       f.season_number, f.episode_number
		FROM media_files f
		WHERE f.media_folder_id = t.library_id
		  AND (f.file_path = t.path OR (f.file_path ~>=~ (t.path || '/') AND f.file_path ~<~ (t.path || '0')))
		OFFSET 0) mf
	WHERE ` + staysUncoveredSQL + `
`

// staysUncoveredSQL is true for a file mf that no path of its library
// covers once WithdrawForSilo has removed the current roots Sync added.
const staysUncoveredSQL = `NOT EXISTS (SELECT 1 FROM media_folder_paths p
		WHERE p.media_folder_id = mf.media_folder_id
		  AND (mf.file_path = p.path
		       OR (mf.file_path ~>=~ (rtrim(p.path, '/') || '/') AND mf.file_path ~<~ (rtrim(p.path, '/') || '0')))
		  AND NOT EXISTS (SELECT 1 FROM bloem_fallback_root_paths w
			WHERE w.retired_at IS NULL AND w.origin = '` + originAdded + `'
			  AND w.library_id = p.media_folder_id AND w.path = p.path))`

// FilesToWithdraw returns, per library, the ids of the files prepare
// deletes (filesToWithdrawSQL). The caller deletes them through the
// scanner's delete path, so the rows that hang off a file go with it.
func FilesToWithdraw(ctx context.Context, pool *pgxpool.Pool) (map[int][]int, error) {
	out := map[int][]int{}
	err := readtx.Query(ctx, pool, `SELECT w.id, w.media_folder_id FROM (`+filesToWithdrawSQL+`) w ORDER BY w.id`, nil,
		func(rows pgx.Rows) error {
			for rows.Next() {
				var id, library int
				if err := rows.Scan(&id, &library); err != nil {
					return err
				}
				out[library] = append(out[library], id)
			}
			return rows.Err()
		}, readtx.NoJIT)
	if err != nil {
		return nil, fmt.Errorf("list fallback files to withdraw: %w", err)
	}
	return out, nil
}

// fallbackOnlySQL selects one row (library, key, title) per movie or episode
// whose present files in its library are all among the files prepare
// deletes: an episode by episode_id, anything else by content_id. Stock
// Silo's scan removes the library membership of an item with no present
// file, and deletes the item when no library holds it.
//
// It runs at every status and prepare, over every fallback copy, so each
// copy is checked with one probe of the partial indexes on present files
// (idx_media_files_active_episode_folder, idx_media_files_active_content_folder),
// and "not deleted too" with a hashed lookup in the materialized candidates.
// The redundant o.id <> w.id keeps the probe correlated, so the planner does
// not hash every present file of every library instead. The queries run
// with JIT off (readtx.NoJIT): their cost estimate crosses jit_above_cost,
// and compiling took ten times as long as running them (20,000 copies:
// about 1.2 s of JIT against about 0.1 s of work).
const fallbackOnlySQL = `
	WITH w AS MATERIALIZED (` + filesToWithdrawSQL + `)
	SELECT DISTINCT w.media_folder_id,
	       COALESCE(w.episode_id, w.content_id) AS key,
	       COALESCE(NULLIF(mi.title, ''), w.content_id) ||
	         CASE WHEN w.episode_id IS NULL THEN ''
	              ELSE ' S' || lpad(COALESCE(w.season_number, 0)::text, 2, '0') ||
	                   'E' || lpad(COALESCE(w.episode_number, 0)::text, 2, '0') END AS title
	FROM w
	LEFT JOIN media_items mi ON mi.content_id = w.content_id
	WHERE w.missing_since IS NULL AND w.extra_id IS NULL AND COALESCE(w.episode_id, w.content_id, '') <> ''
	  AND (w.episode_id IS NULL OR NOT EXISTS (SELECT 1 FROM media_files o
		WHERE o.episode_id = w.episode_id AND o.media_folder_id = w.media_folder_id AND o.missing_since IS NULL
		  AND o.id <> w.id AND o.id NOT IN (SELECT x.id FROM w x)))
	  AND (w.episode_id IS NOT NULL OR NOT EXISTS (SELECT 1 FROM media_files o
		WHERE o.content_id = w.content_id AND o.media_folder_id = w.media_folder_id AND o.missing_since IS NULL
		  AND o.id <> w.id AND o.id NOT IN (SELECT x.id FROM w x)))`

// FallbackOnlyItem is a movie or episode whose only present file in its
// library is a fallback copy prepare deletes.
type FallbackOnlyItem struct {
	LibraryID int
	Key       string // the episode_id or content_id
	Title     string
}

// FallbackOnlyItems lists the movies and episodes that lose their last
// present file in their library when prepare deletes the fallback copies,
// by title. Stock Silo's first library scan then removes their membership,
// and deletes an item no library holds, with what cascades from it.
func FallbackOnlyItems(ctx context.Context, pool *pgxpool.Pool) ([]FallbackOnlyItem, error) {
	var items []FallbackOnlyItem
	err := readtx.Query(ctx, pool, `SELECT f.media_folder_id, f.key, f.title FROM (`+fallbackOnlySQL+`) f ORDER BY f.title, f.key`, nil,
		func(rows pgx.Rows) error {
			var err error
			items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (FallbackOnlyItem, error) {
				var it FallbackOnlyItem
				return it, row.Scan(&it.LibraryID, &it.Key, &it.Title)
			})
			return err
		}, readtx.NoJIT)
	if err != nil {
		return nil, fmt.Errorf("list fallback-only items: %w", err)
	}
	return items, nil
}
