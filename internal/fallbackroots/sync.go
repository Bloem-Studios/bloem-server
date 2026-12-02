package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// ErrRootRejected marks a configured root Sync could not register: its
// library does not exist or reads from a storage source, or its path is
// another library's or overlaps a library path. Sync registers the other
// roots; retrying does not help until the setting or the libraries change.
var ErrRootRejected = errors.New("fallback root rejected")

// syncLockKey serializes Sync across nodes.
const syncLockKey = "bloem:fallback_roots:sync"

// SyncReport lists the library paths one Sync added and removed.
type SyncReport struct {
	Added   []Root
	Removed []Root
}

// Sync makes the configured roots library paths, and removes the library
// paths it added earlier for roots no longer configured. A library path an
// admin added is never removed or taken over, even when it is also listed
// as a fallback root. Rejected roots are reported with ErrRootRejected after
// the others are registered.
func Sync(ctx context.Context, pool *pgxpool.Pool, roots []Root) error {
	_, err := SyncResult(ctx, pool, roots)
	return err
}

// SyncResult is Sync, and also reports what it changed.
func SyncResult(ctx context.Context, pool *pgxpool.Pool, roots []Root) (SyncReport, error) {
	var report SyncReport
	// Sync takes roots as Parse returns them; check them the same way.
	roots, err := Parse(encode(roots))
	if err != nil {
		return report, err
	}
	configured := make(map[string]int, len(roots))
	for _, r := range roots {
		configured[r.Path] = r.LibraryID
	}

	var rejected []error
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		report, rejected = SyncReport{}, nil
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, syncLockKey); err != nil {
			return fmt.Errorf("lock fallback roots: %w", err)
		}
		owned, err := reconcileOwned(ctx, tx)
		if err != nil {
			return err
		}
		for _, o := range owned {
			if lib, ok := configured[o.root.Path]; ok && lib == o.root.LibraryID {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM media_folder_paths WHERE id = $1`, o.pathID); err != nil {
				return fmt.Errorf("remove fallback root %s: %w", o.root.Path, err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE media_folder_path_id = $1`, o.pathID); err != nil {
				return fmt.Errorf("forget fallback root %s: %w", o.root.Path, err)
			}
			report.Removed = append(report.Removed, o.root)
		}
		ownedNow := make(map[Root]bool, len(owned))
		for _, o := range owned {
			ownedNow[o.root] = true
		}
		for _, root := range roots {
			if ownedNow[root] {
				continue
			}
			added, reason, err := addRoot(ctx, tx, root)
			if err != nil {
				return err
			}
			if reason != "" {
				rejected = append(rejected, fmt.Errorf("%w: library %d path %s: %s", ErrRootRejected, root.LibraryID, root.Path, reason))
			}
			if added {
				report.Added = append(report.Added, root)
			}
		}
		return nil
	})
	if err != nil {
		return SyncReport{}, fmt.Errorf("sync fallback roots: %w", err)
	}
	return report, errors.Join(rejected...)
}

type ownedPath struct {
	pathID int
	root   Root
}

// reconcileOwned returns the library paths Sync added that still exist.
// A library edit replaces a library's path rows, so a tracked root found
// again under a new id keeps being Sync's; one whose path is gone (an admin
// removed it, or its library was deleted) is forgotten.
func reconcileOwned(ctx context.Context, tx pgx.Tx) ([]ownedPath, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.media_folder_path_id, t.library_id, t.path, p.id
		FROM bloem_fallback_root_paths t
		LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id
		ORDER BY t.path`)
	if err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	type tracked struct {
		id      int
		root    Root
		current *int
	}
	var all []tracked
	for rows.Next() {
		var t tracked
		if err := rows.Scan(&t.id, &t.root.LibraryID, &t.root.Path, &t.current); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read fallback root paths: %w", err)
		}
		all = append(all, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}

	owned := make([]ownedPath, 0, len(all))
	for _, t := range all {
		switch {
		case t.current == nil:
			if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE media_folder_path_id = $1`, t.id); err != nil {
				return nil, fmt.Errorf("forget fallback root %s: %w", t.root.Path, err)
			}
			continue
		case *t.current != t.id:
			if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_root_paths SET media_folder_path_id = $2 WHERE media_folder_path_id = $1`, t.id, *t.current); err != nil {
				return nil, fmt.Errorf("follow fallback root %s: %w", t.root.Path, err)
			}
		}
		owned = append(owned, ownedPath{pathID: *t.current, root: t.root})
	}
	return owned, nil
}

// addRoot registers root as a library path Sync owns. It returns why the
// root was rejected, or added=false with no reason when the library already
// has the path as an admin added it.
func addRoot(ctx context.Context, tx pgx.Tx, root Root) (added bool, reason string, err error) {
	var exists, sourced bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM media_folders WHERE id = $1),
		       EXISTS (SELECT 1 FROM library_storage_locations WHERE folder_id = $1)`,
		root.LibraryID).Scan(&exists, &sourced); err != nil {
		return false, "", fmt.Errorf("read library %d: %w", root.LibraryID, err)
	}
	if !exists {
		return false, "no such library", nil
	}
	if sourced {
		return false, "the library reads from a storage source, not library paths", nil
	}

	var holder int
	err = tx.QueryRow(ctx, `SELECT media_folder_id FROM media_folder_paths WHERE path = $1`, root.Path).Scan(&holder)
	switch {
	case err == nil && holder == root.LibraryID:
		return false, "", nil
	case err == nil:
		return false, fmt.Sprintf("the path belongs to library %d", holder), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, "", fmt.Errorf("read library path %s: %w", root.Path, err)
	}

	lower, upper := pathscope.DescendantRange(root.Path)
	var overlap string
	err = tx.QueryRow(ctx, `
		SELECT path FROM media_folder_paths
		WHERE (path ~>=~ $1 AND path ~<~ $2) OR path = ANY($3)
		ORDER BY path LIMIT 1`, lower, upper, ancestors(root.Path)).Scan(&overlap)
	switch {
	case err == nil:
		return false, "it overlaps library path " + overlap, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, "", fmt.Errorf("check library paths around %s: %w", root.Path, err)
	}

	var pathID int
	if err := tx.QueryRow(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2) RETURNING id`,
		root.LibraryID, root.Path).Scan(&pathID); err != nil {
		return false, "", fmt.Errorf("add library path %s: %w", root.Path, err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO bloem_fallback_root_paths (media_folder_path_id, library_id, path) VALUES ($1, $2, $3)
		ON CONFLICT (path) DO UPDATE SET media_folder_path_id = EXCLUDED.media_folder_path_id,
			library_id = EXCLUDED.library_id, added_at = now()`,
		pathID, root.LibraryID, root.Path); err != nil {
		return false, "", fmt.Errorf("record fallback root %s: %w", root.Path, err)
	}
	return true, "", nil
}

// ancestors lists the folders above a cleaned absolute path, up to and
// including the filesystem root.
func ancestors(p string) []string {
	var out []string
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		out = append(out, dir)
		if dir == filepath.Dir(dir) {
			return out
		}
	}
}
