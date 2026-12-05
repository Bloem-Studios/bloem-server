package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/librarykind"
	"github.com/Silo-Server/silo-server/internal/pathscope"
)

// ErrRootRejected marks a configured root Sync could not register: its
// library does not exist, is not a movie, TV or mixed library, or reads from
// a storage source, or its path is another library's or overlaps a library
// path. Sync registers the other roots, and registers a rejected one once
// the libraries allow it.
var ErrRootRejected = errors.New("fallback root rejected")

// errPathChanged means a library path row changed between Sync's read and
// its delete (a concurrent library edit); the transaction is retried.
var errPathChanged = errors.New("a library path changed during the sync")

// syncLockKey serializes Sync across nodes.
const syncLockKey = "bloem:fallback_roots:sync"

// Tracking row origins: a library path Sync added (it removes it when the
// root leaves the setting), or one an admin had added before the root was
// configured (Sync never removes it).
const (
	originAdded = "added"
	originAdmin = "admin"
)

// Lock order, shared with PrepareLibraryPaths so a library edit and a Sync
// cannot deadlock: the libraries' media_folders rows, then the tracking rows
// (by path), then media_folder_paths rows.

// RetiredRoot is a root that left the setting (or lost its library path)
// and stays fallback until its library has no files under it.
type RetiredRoot struct {
	Root
	Since time.Time
}

// SyncReport says what one Sync changed and which roots are fallback now.
type SyncReport struct {
	// Added and Removed are the library paths this Sync added and removed
	// (or found removed).
	Added   []Root
	Removed []Root
	// Accepted are the configured roots that are library paths of their
	// library now: Sync's own and ones an admin added. Rejected roots are
	// not among them.
	Accepted []Root
	// Tracked are the tracking rows after the Sync: current roots and
	// retired ones that may still have files in the catalog.
	Tracked []Root
	// Retired are the retired roots among Tracked.
	Retired []RetiredRoot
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
// library scan brings about, or until a library path covers it again; Sync
// never deletes catalog files. A configured root that is already an admin's
// path of the same library is tracked as the admin's: Sync never removes it.
// Rejected roots are reported with ErrRootRejected after the others are
// registered.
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
	var (
		report   SyncReport
		rejected []error
	)
	for attempt := range 3 {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			report, rejected = SyncReport{}, nil
			var err error
			rejected, err = syncTx(ctx, tx, roots, &report)
			return err
		})
		if !errors.Is(err, errPathChanged) || attempt == 2 {
			break
		}
	}
	if err != nil {
		return SyncReport{}, fmt.Errorf("sync fallback roots: %w", err)
	}
	return report, errors.Join(rejected...)
}

func syncTx(ctx context.Context, tx pgx.Tx, roots []Root, report *SyncReport) ([]error, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, syncLockKey); err != nil {
		return nil, fmt.Errorf("lock fallback roots: %w", err)
	}
	var fsRoots, nativeRoots []Root
	configured := make(map[string]int, len(roots))
	libraries := make([]int64, 0, len(roots))
	for _, r := range roots {
		libraries = append(libraries, int64(r.LibraryID))
		if r.IsNative() {
			nativeRoots = append(nativeRoots, r)
		} else {
			fsRoots = append(fsRoots, r)
			configured[r.Path] = r.LibraryID
		}
	}
	if _, err := tx.Exec(ctx, `
		SELECT id FROM media_folders
		WHERE id = ANY($1)
		   OR id IN (SELECT library_id FROM bloem_fallback_root_paths)
		   OR id IN (SELECT library_id FROM bloem_fallback_storage_locations)
		ORDER BY id FOR KEY SHARE`, libraries); err != nil {
		return nil, fmt.Errorf("lock libraries: %w", err)
	}
	tracked, err := readTracked(ctx, tx)
	if err != nil {
		return nil, err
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
			owned[t.root.key()] = true
			if *t.current != t.id {
				// A library edit re-created the row: it is still tracked.
				if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_root_paths SET media_folder_path_id = $2 WHERE media_folder_path_id = $1`, t.id, *t.current); err != nil {
					return nil, fmt.Errorf("follow fallback root %s: %w", t.root.Path, err)
				}
			}
		case t.current != nil && t.origin == originAdmin:
			// The admin's own path stays, as an ordinary library path.
			if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE media_folder_path_id = $1`, t.id); err != nil {
				return nil, fmt.Errorf("forget fallback root %s: %w", t.root.Path, err)
			}
		case t.current != nil:
			if err := retire(ctx, tx, t.id); err != nil {
				return nil, err
			}
			tag, err := tx.Exec(ctx, `DELETE FROM media_folder_paths WHERE id = $1 AND media_folder_id = $2 AND path = $3`,
				*t.current, t.root.LibraryID, t.root.Path)
			if err != nil {
				return nil, fmt.Errorf("remove fallback root %s: %w", t.root.Path, err)
			}
			if tag.RowsAffected() != 1 {
				return nil, fmt.Errorf("remove fallback root %s: %w", t.root.Path, errPathChanged)
			}
			report.Removed = append(report.Removed, t.root)
		default:
			// The path is gone (an admin removed it, or a library edit is
			// mid-way); its files may not be. A configured root is added
			// again below.
			if err := retire(ctx, tx, t.id); err != nil {
				return nil, err
			}
			gone = append(gone, t.root)
		}
	}
	var rejected []error
	for _, root := range fsRoots {
		if owned[root.key()] {
			report.Accepted = append(report.Accepted, root)
			continue
		}
		added, reason, err := addRoot(ctx, tx, root)
		if err != nil {
			return nil, err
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
		// gone holds tracked rows (library and path); Added holds configured
		// roots, which may carry a mirrors_prefix.
		if !slices.ContainsFunc(report.Added, func(added Root) bool { return added.key() == root.key() }) {
			report.Removed = append(report.Removed, root)
		}
	}
	nativeRejected, err := syncNativeRootsTx(ctx, tx, nativeRoots, report)
	if err != nil {
		return nil, err
	}
	rejected = append(rejected, nativeRejected...)
	if err := forgetSettledRetired(ctx, tx); err != nil {
		return nil, err
	}
	if err := forgetSettledRetiredNative(ctx, tx); err != nil {
		return nil, err
	}
	report.Tracked, report.Retired, err = readTrackedRoots(ctx, tx)
	return rejected, err
}

type trackedRow struct {
	id      int
	root    Root
	origin  string
	retired bool
	current *int // the library's path row for root, if any
}

// readTracked locks and reads every tracking row, in path order.
func readTracked(ctx context.Context, tx pgx.Tx) ([]trackedRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.media_folder_path_id, t.library_id, t.path, t.origin, t.retired_at IS NOT NULL, p.id
		FROM bloem_fallback_root_paths t
		LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id
		ORDER BY t.path
		FOR UPDATE OF t`)
	if err != nil {
		return nil, fmt.Errorf("read fallback root paths: %w", err)
	}
	defer rows.Close()
	var all []trackedRow
	for rows.Next() {
		var t trackedRow
		if err := rows.Scan(&t.id, &t.root.LibraryID, &t.root.Path, &t.origin, &t.retired, &t.current); err != nil {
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

// coveredSQL is true for a tracking row t whose own library holds that path, a
// descendant path, or an ancestor path: the library covers those files now, so
// what is under t is not hidden as a fallback copy and scans will not remove
// them. Scoped to t.library_id so another library cannot un-hide t's files.
const coveredSQL = `EXISTS (SELECT 1 FROM media_folder_paths cp
	WHERE cp.media_folder_id = t.library_id
	  AND (cp.path = t.path
	       OR (cp.path ~>=~ (t.path || '/') AND cp.path ~<~ (t.path || '0'))
	       OR (t.path ~>=~ (cp.path || '/') AND t.path ~<~ (cp.path || '0'))))`

// forgetSettledRetired deletes the retired roots whose library has no files
// under them any more, and those a library path covers again (an admin
// added it, or a path under it). Only retired rows are read.
func forgetSettledRetired(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT t.media_folder_path_id, t.library_id, t.path, `+coveredSQL+`
		FROM bloem_fallback_root_paths t WHERE t.retired_at IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("read retired fallback roots: %w", err)
	}
	type retired struct {
		id      int
		root    Root
		covered bool
	}
	var list []retired
	for rows.Next() {
		var r retired
		if err := rows.Scan(&r.id, &r.root.LibraryID, &r.root.Path, &r.covered); err != nil {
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
		held := false
		if !r.covered {
			lower, upper := pathscope.DescendantRange(r.root.Path)
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM media_files
					WHERE media_folder_id = $1 AND (file_path = $2 OR (file_path ~>=~ $3 AND file_path ~<~ $4)))`,
				r.root.LibraryID, r.root.Path, lower, upper).Scan(&held); err != nil {
				return fmt.Errorf("check files under retired fallback root %s: %w", r.root.Path, err)
			}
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

// addRoot registers root as a library path. It returns why the root was
// rejected, or added=false with no reason when the library already has the
// path as an admin added it (then tracked as the admin's).
func addRoot(ctx context.Context, tx pgx.Tx, root Root) (added bool, reason string, err error) {
	var (
		exists, sourced bool
		libraryType     string
	)
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM media_folders WHERE id = $1),
		       EXISTS (SELECT 1 FROM library_storage_locations l WHERE l.folder_id = $1 AND NOT EXISTS (SELECT 1 FROM bloem_fallback_storage_locations f WHERE f.location_id = l.id)),
		       COALESCE((SELECT type FROM media_folders WHERE id = $1), '')`,
		root.LibraryID).Scan(&exists, &sourced, &libraryType); err != nil {
		return false, "", fmt.Errorf("read library %d: %w", root.LibraryID, err)
	}
	if !exists {
		return false, "no such library", nil
	}
	if k := librarykind.Of(libraryType); !k.Movie && !k.TV && !k.Mixed {
		// Fallback copies are second copies of episodes and movies; the
		// hiding and the switch to stock Silo assume video items.
		return false, "the library is not a movie, TV or mixed library", nil
	}
	if sourced {
		return false, "the library reads from a storage source, not library paths", nil
	}

	var holder, holderID int
	err = tx.QueryRow(ctx, `SELECT media_folder_id, id FROM media_folder_paths WHERE path = $1`, root.Path).Scan(&holder, &holderID)
	switch {
	case err == nil && holder == root.LibraryID:
		return false, "", track(ctx, tx, holderID, root, originAdmin)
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
	return true, "", track(ctx, tx, pathID, root, originAdded)
}

// track records root's library path row. A retired row for the same path is
// taken over: the root is current again.
func track(ctx context.Context, tx pgx.Tx, pathID int, root Root, origin string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO bloem_fallback_root_paths (media_folder_path_id, library_id, path, origin) VALUES ($1, $2, $3, $4)
		ON CONFLICT (path) DO UPDATE SET media_folder_path_id = EXCLUDED.media_folder_path_id,
			library_id = EXCLUDED.library_id, origin = EXCLUDED.origin, added_at = now(), retired_at = NULL`,
		pathID, root.LibraryID, root.Path, origin); err != nil {
		return fmt.Errorf("record fallback root %s: %w", root.Path, err)
	}
	return nil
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
