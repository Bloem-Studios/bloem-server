package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// ErrRootRejected marks a configured root Sync could not register: its
// library does not exist or reads from a storage source, or its path is
// another library's or overlaps a library path. Sync registers the other
// roots, and registers a rejected one once the libraries allow it.
var ErrRootRejected = errors.New("fallback root rejected")

// errPathChanged means a library path row changed between Sync's read and
// its delete (a concurrent library edit); the transaction is retried.
var errPathChanged = errors.New("a library path changed during the sync")

// syncLockKey serializes Sync across nodes.
const syncLockKey = "bloem:fallback_roots:sync"

// SyncReport says what one Sync changed and which roots are fallback now.
type SyncReport struct {
	// Added and Removed are the library paths this Sync added and removed.
	Added   []Root
	Removed []Root
	// Accepted are the configured roots that are library paths of their
	// library now: Sync's own and ones an admin added. Rejected roots are
	// not among them.
	Accepted []Root
	// Tracked are the roots Sync added that still hold, or may still hold,
	// catalog files: its current roots and retired ones whose library still
	// has files under them.
	Tracked []Root
}

// Fallback is the roots to treat as fallback: Accepted and Tracked, one
// entry per path.
func (r SyncReport) Fallback() []Root {
	return mergeRoots(r.Accepted, r.Tracked)
}

func mergeRoots(lists ...[]Root) []Root {
	var out []Root
	seen := map[string]bool{}
	for _, list := range lists {
		for _, root := range list {
			if !seen[root.Path] {
				seen[root.Path] = true
				out = append(out, root)
			}
		}
	}
	return out
}

// Sync makes the configured roots library paths. A root Sync added earlier
// that is no longer configured loses its library path and is retired: it
// stays fallback (Tracked) until its library has no files under it, which a
// library scan brings about; Sync never deletes catalog files. A library
// path an admin added is never removed or taken over, even when it is also
// listed as a fallback root. Rejected roots are reported with
// ErrRootRejected after the others are registered.
func Sync(ctx context.Context, pool *pgxpool.Pool, roots []Root) error {
	_, err := SyncResult(ctx, pool, roots)
	return err
}

// SyncResult is Sync, and also reports what it changed.
func SyncResult(ctx context.Context, pool *pgxpool.Pool, roots []Root) (SyncReport, error) {
	// Sync takes roots as Parse returns them; check them the same way.
	roots, err := Parse(encode(roots))
	if err != nil {
		return SyncReport{}, err
	}
	configured := make(map[string]int, len(roots))
	for _, r := range roots {
		configured[r.Path] = r.LibraryID
	}

	var (
		report   SyncReport
		rejected []error
	)
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		report, rejected = SyncReport{}, nil
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, syncLockKey); err != nil {
			return fmt.Errorf("lock fallback roots: %w", err)
		}
		tracked, err := readTracked(ctx, tx)
		if err != nil {
			return err
		}
		owned := map[Root]bool{}
		var gone []Root
		for _, t := range tracked {
			if t.retired {
				continue
			}
			keep := configured[t.root.Path] == t.root.LibraryID
			switch {
			case t.current != nil && keep:
				owned[t.root] = true
				if *t.current != t.id {
					// A library edit re-created the row: it is still Sync's.
					if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_root_paths SET media_folder_path_id = $2 WHERE media_folder_path_id = $1`, t.id, *t.current); err != nil {
						return fmt.Errorf("follow fallback root %s: %w", t.root.Path, err)
					}
				}
			case t.current != nil:
				tag, err := tx.Exec(ctx, `DELETE FROM media_folder_paths WHERE id = $1 AND media_folder_id = $2 AND path = $3`,
					*t.current, t.root.LibraryID, t.root.Path)
				if err != nil {
					return fmt.Errorf("remove fallback root %s: %w", t.root.Path, err)
				}
				if tag.RowsAffected() != 1 {
					return fmt.Errorf("remove fallback root %s: %w", t.root.Path, errPathChanged)
				}
				if err := retire(ctx, tx, t.id); err != nil {
					return err
				}
				report.Removed = append(report.Removed, t.root)
			default:
				// The path is gone (an admin removed it, or a library
				// edit is mid-way); its files may not be. A configured root
				// is added again below.
				if err := retire(ctx, tx, t.id); err != nil {
					return err
				}
				gone = append(gone, t.root)
			}
		}
		for _, root := range roots {
			if owned[root] {
				report.Accepted = append(report.Accepted, root)
				continue
			}
			added, reason, err := addRoot(ctx, tx, root)
			if err != nil {
				return err
			}
			if reason != "" {
				rejected = append(rejected, fmt.Errorf("%w: library %d path %s: %s", ErrRootRejected, root.LibraryID, root.Path, reason))
				continue
			}
			report.Accepted = append(report.Accepted, root)
			if added {
				report.Added = append(report.Added, root)
			}
		}
		for _, root := range gone {
			if !slices.Contains(report.Added, root) {
				report.Removed = append(report.Removed, root)
			}
		}
		if err := forgetEmptyRetired(ctx, tx); err != nil {
			return err
		}
		report.Tracked, err = trackedRoots(ctx, tx)
		return err
	})
	if err != nil {
		return SyncReport{}, fmt.Errorf("sync fallback roots: %w", err)
	}
	return report, errors.Join(rejected...)
}

// Tracked returns the roots Sync added that are, or may still be, in the
// catalog: current and retired ones. It lets a node treat them as fallback
// when the setting cannot be read or parsed.
func Tracked(ctx context.Context, pool *pgxpool.Pool) ([]Root, error) {
	var roots []Root
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		roots, err = trackedRoots(ctx, tx)
		return err
	})
	return roots, err
}

// NeedsSync reports whether a Sync of the unchanged roots would do work: a
// retired root waits for its files to go, or a configured root is not a
// library path of its library (it was rejected, or an admin removed it).
// It is one read; with every root registered and nothing retired, Sync is
// not needed.
func NeedsSync(ctx context.Context, pool *pgxpool.Pool, roots []Root) (bool, error) {
	libraries := make([]int64, len(roots))
	paths := make([]string, len(roots))
	for i, r := range roots {
		libraries[i], paths[i] = int64(r.LibraryID), r.Path
	}
	var needed bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM bloem_fallback_root_paths WHERE retired_at IS NOT NULL)
		    OR EXISTS (
			SELECT 1 FROM unnest($1::bigint[], $2::text[]) AS c(library_id, path)
			WHERE NOT EXISTS (
				SELECT 1 FROM media_folder_paths p WHERE p.path = c.path AND p.media_folder_id = c.library_id))`,
		libraries, paths).Scan(&needed)
	if err != nil {
		return false, fmt.Errorf("check fallback roots: %w", err)
	}
	return needed, nil
}

type trackedRow struct {
	id      int
	root    Root
	retired bool
	current *int // the library's path row for root, if any
}

func readTracked(ctx context.Context, tx pgx.Tx) ([]trackedRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.media_folder_path_id, t.library_id, t.path, t.retired_at IS NOT NULL, p.id
		FROM bloem_fallback_root_paths t
		LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id
		ORDER BY t.path`)
	if err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	defer rows.Close()
	var all []trackedRow
	for rows.Next() {
		var t trackedRow
		if err := rows.Scan(&t.id, &t.root.LibraryID, &t.root.Path, &t.retired, &t.current); err != nil {
			return nil, fmt.Errorf("read fallback root paths: %w", err)
		}
		all = append(all, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	return all, nil
}

func retire(ctx context.Context, tx pgx.Tx, id int) error {
	if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_root_paths SET retired_at = now() WHERE media_folder_path_id = $1 AND retired_at IS NULL`, id); err != nil {
		return fmt.Errorf("retire fallback root: %w", err)
	}
	return nil
}

// forgetEmptyRetired deletes the retired roots whose library has no files
// under them any more, and those whose path is a library path again (an
// admin added it back; the root is not configured, so it is ordinary). Only
// retired rows are checked.
func forgetEmptyRetired(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT media_folder_path_id, library_id, path FROM bloem_fallback_root_paths WHERE retired_at IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("read retired fallback roots: %w", err)
	}
	type retired struct {
		id   int
		root Root
	}
	var list []retired
	for rows.Next() {
		var r retired
		if err := rows.Scan(&r.id, &r.root.LibraryID, &r.root.Path); err != nil {
			rows.Close()
			return fmt.Errorf("read retired fallback roots: %w", err)
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read retired fallback roots: %w", err)
	}
	for _, r := range list {
		lower, upper := pathscope.DescendantRange(r.root.Path)
		var held bool
		if err := tx.QueryRow(ctx, `
			SELECT NOT EXISTS (SELECT 1 FROM media_folder_paths WHERE path = $2)
			   AND EXISTS (SELECT 1 FROM media_files
				WHERE media_folder_id = $1 AND (file_path = $2 OR (file_path ~>=~ $3 AND file_path ~<~ $4)))`,
			r.root.LibraryID, r.root.Path, lower, upper).Scan(&held); err != nil {
			return fmt.Errorf("check files under retired fallback root %s: %w", r.root.Path, err)
		}
		if held {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE media_folder_path_id = $1 AND retired_at IS NOT NULL`, r.id); err != nil {
			return fmt.Errorf("forget retired fallback root %s: %w", r.root.Path, err)
		}
	}
	return nil
}

func trackedRoots(ctx context.Context, tx pgx.Tx) ([]Root, error) {
	rows, err := tx.Query(ctx, `SELECT library_id, path FROM bloem_fallback_root_paths ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	defer rows.Close()
	var out []Root
	for rows.Next() {
		var r Root
		if err := rows.Scan(&r.LibraryID, &r.Path); err != nil {
			return nil, fmt.Errorf("read fallback root paths: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	slices.SortFunc(out, func(a, b Root) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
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
	// A retired row for the same path is taken over: the root is current
	// again, under its new library path.
	if _, err := tx.Exec(ctx, `
		INSERT INTO bloem_fallback_root_paths (media_folder_path_id, library_id, path) VALUES ($1, $2, $3)
		ON CONFLICT (path) DO UPDATE SET media_folder_path_id = EXCLUDED.media_folder_path_id,
			library_id = EXCLUDED.library_id, added_at = now(), retired_at = NULL`,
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
