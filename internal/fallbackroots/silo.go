package fallbackroots

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// ReadSiloStatus reads the SiloStatus.
func ReadSiloStatus(ctx context.Context, pool *pgxpool.Pool) (SiloStatus, error) {
	var s SiloStatus
	err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $1 AND p.id IS NOT NULL),
		       count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $1 AND p.id IS NULL),
		       count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $2 AND p.id IS NOT NULL),
		       (SELECT count(*) FROM (`+filesToWithdrawSQL+`) f),
		       (SELECT count(*) FROM (`+fallbackOnlySQL+`) o),
		       (SELECT count(*) FROM node_heartbeats WHERE updated_at > now() - $3::interval)
		FROM bloem_fallback_root_paths t
		LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id`,
		originAdded, originAdmin, RunningNodesWindow.String()).
		Scan(&s.Registered, &s.Withdrawn, &s.Admin, &s.Files, &s.FallbackOnly, &s.RunningNodes)
	if err != nil {
		return SiloStatus{}, fmt.Errorf("read fallback roots for Silo: %w", err)
	}
	return s, nil
}

// WithdrawForSilo removes the library path of every current root Sync added,
// and returns those roots. Their tracking rows stay, so Bloem's next Sync
// adds the roots back. An admin's own path stays a library path. It runs
// under Sync's lock, in Sync's lock order; running it again is safe.
func WithdrawForSilo(ctx context.Context, pool *pgxpool.Pool) ([]Root, error) {
	var withdrawn []Root
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		withdrawn = nil
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, syncLockKey); err != nil {
			return fmt.Errorf("lock fallback roots: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			SELECT id FROM media_folders WHERE id IN (SELECT library_id FROM bloem_fallback_root_paths)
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
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("withdraw fallback roots for Silo: %w", err)
	}
	return withdrawn, nil
}

// filesToWithdrawSQL selects the files (mf.*) that prepare deletes: under a
// tracked root (current or retired) of their library, and outside every
// path of their library that stays after WithdrawForSilo (all but the
// current roots Sync added). That is what the scanner's ListIDsOutsideRoots
// finds once the roots are withdrawn: a path covers a file at or under it,
// so a library path that is an ancestor of a root keeps its files, and
// another library's path keeps none. Before and after the withdrawal it
// selects the same files.
const filesToWithdrawSQL = `
	SELECT mf.* FROM media_files mf
	WHERE EXISTS (SELECT 1 FROM bloem_fallback_root_paths t
		WHERE t.library_id = mf.media_folder_id
		  AND (mf.file_path = t.path OR (mf.file_path ~>=~ (t.path || '/') AND mf.file_path ~<~ (t.path || '0'))))
	  AND NOT EXISTS (SELECT 1 FROM media_folder_paths p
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
	rows, err := pool.Query(ctx, `SELECT w.id, w.media_folder_id FROM (`+filesToWithdrawSQL+`) w ORDER BY w.id`)
	if err != nil {
		return nil, fmt.Errorf("list fallback files to withdraw: %w", err)
	}
	defer rows.Close()
	out := map[int][]int{}
	for rows.Next() {
		var id, library int
		if err := rows.Scan(&id, &library); err != nil {
			return nil, fmt.Errorf("list fallback files to withdraw: %w", err)
		}
		out[library] = append(out[library], id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list fallback files to withdraw: %w", err)
	}
	return out, nil
}

// fallbackOnlySQL selects one row (library, key, title) per movie or episode
// whose present files in its library are all among the files prepare
// deletes: an episode by episode_id, anything else by content_id. Stock
// Silo's scan removes the library membership of an item with no present
// file, and deletes the item when no library holds it.
const fallbackOnlySQL = `
	SELECT DISTINCT w.media_folder_id,
	       COALESCE(w.episode_id, w.content_id) AS key,
	       COALESCE(NULLIF(mi.title, ''), w.content_id) ||
	         CASE WHEN w.episode_id IS NULL THEN ''
	              ELSE ' S' || lpad(COALESCE(w.season_number, 0)::text, 2, '0') ||
	                   'E' || lpad(COALESCE(w.episode_number, 0)::text, 2, '0') END AS title
	FROM (` + filesToWithdrawSQL + `) w
	LEFT JOIN media_items mi ON mi.content_id = w.content_id
	WHERE w.missing_since IS NULL AND w.extra_id IS NULL AND COALESCE(w.episode_id, w.content_id, '') <> ''
	  AND NOT EXISTS (SELECT 1 FROM media_files o
		WHERE o.media_folder_id = w.media_folder_id AND o.missing_since IS NULL
		  AND (CASE WHEN w.episode_id IS NOT NULL THEN o.episode_id = w.episode_id ELSE o.content_id = w.content_id END)
		  AND o.id NOT IN (SELECT x.id FROM (` + filesToWithdrawSQL + `) x))`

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
	rows, err := pool.Query(ctx, `SELECT f.media_folder_id, f.key, f.title FROM (`+fallbackOnlySQL+`) f ORDER BY f.title, f.key`)
	if err != nil {
		return nil, fmt.Errorf("list fallback-only items: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (FallbackOnlyItem, error) {
		var it FallbackOnlyItem
		return it, row.Scan(&it.LibraryID, &it.Key, &it.Title)
	})
	if err != nil {
		return nil, fmt.Errorf("list fallback-only items: %w", err)
	}
	return items, nil
}
