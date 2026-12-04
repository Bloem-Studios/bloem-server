package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/jackc/pgx/v5"
)

// ErrRetiredRootPath refuses a library edit that would make a removed
// fallback root, whose files are still in the catalog, an ordinary library
// path again: they would show as versions anyone can pick.
var ErrRetiredRootPath = errors.New("the path is a removed fallback root whose files are not yet gone")

// PrepareLibraryPaths adjusts the paths a library edit is about to write
// for libraryID, inside the edit's transaction and before it replaces the
// library's path rows. A path that is a retired fallback root is refused
// (ErrRetiredRootPath). A current fallback root Sync added to this library
// is kept even when the edit leaves it out: the setting decides it, not the
// library form. It locks the tracking rows it reads, in Sync's lock order,
// so a concurrent Sync either finishes first or waits for the edit.
func PrepareLibraryPaths(ctx context.Context, tx pgx.Tx, libraryID int, paths []string) ([]string, error) {
	submitted := make(map[string]bool, len(paths))
	cleaned := make([]string, 0, len(paths))
	for _, p := range paths {
		submitted[p] = true
		if filepath.IsAbs(p) {
			c := filepath.Clean(p)
			submitted[c] = true
			cleaned = append(cleaned, c)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT library_id, path, origin, retired_at IS NOT NULL FROM bloem_fallback_root_paths
		WHERE library_id = $1 OR path = ANY($2) OR path = ANY($3)
		ORDER BY path FOR UPDATE`, libraryID, paths, cleaned)
	if err != nil {
		return nil, fmt.Errorf("read fallback roots: %w", err)
	}
	defer rows.Close()
	out := slices.Clone(paths)
	for rows.Next() {
		var (
			r       Root
			origin  string
			retired bool
		)
		if err := rows.Scan(&r.LibraryID, &r.Path, &origin, &retired); err != nil {
			return nil, fmt.Errorf("read fallback roots: %w", err)
		}
		switch {
		case retired && submitted[r.Path]:
			return nil, fmt.Errorf("%w: %s", ErrRetiredRootPath, r.Path)
		case !retired && origin == originAdded && r.LibraryID == libraryID && !submitted[r.Path]:
			for _, c := range cleaned {
				if under(c, r.Path) || under(r.Path, c) {
					return nil, fmt.Errorf("library path %s overlaps active fallback root %s", c, r.Path)
				}
			}
			out = append(out, r.Path)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read fallback roots: %w", err)
	}
	return out, nil
}
