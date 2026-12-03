package fallbackroots

import (
	"context"
	"fmt"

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
	// Files are the catalog's files under a tracked root that no library
	// path covers: stock Silo would list them until its scan drops them.
	// WithdrawForSilo's caller deletes them (FilesToWithdraw).
	Files int
}

// ReadSiloStatus reads the SiloStatus.
func ReadSiloStatus(ctx context.Context, pool *pgxpool.Pool) (SiloStatus, error) {
	var s SiloStatus
	err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $1 AND p.id IS NOT NULL),
		       count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $1 AND p.id IS NULL),
		       count(*) FILTER (WHERE t.retired_at IS NULL AND t.origin = $2 AND p.id IS NOT NULL),
		       (SELECT count(*) FROM (`+filesToWithdrawSQL+`) f)
		FROM bloem_fallback_root_paths t
		LEFT JOIN media_folder_paths p ON p.path = t.path AND p.media_folder_id = t.library_id`,
		originAdded, originAdmin).Scan(&s.Registered, &s.Withdrawn, &s.Admin, &s.Files)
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

// filesToWithdrawSQL selects the files (id, library) under a tracked root,
// current or retired, that no library path covers: with the root's library
// path withdrawn, or the root retired, nothing but Bloem knows them for
// fallback copies. An admin's root stays covered by its own path.
const filesToWithdrawSQL = `
	SELECT mf.id, mf.media_folder_id FROM bloem_fallback_root_paths t
	JOIN media_files mf ON mf.media_folder_id = t.library_id
		AND (mf.file_path = t.path OR (mf.file_path ~>=~ (t.path || '/') AND mf.file_path ~<~ (t.path || '0')))
	WHERE NOT ` + coveredSQL

// FilesToWithdraw returns, per library, the ids of the catalog's files under
// a tracked root that no library path covers. The caller deletes them through
// the scanner's delete path, so the rows that hang off a file go with it.
func FilesToWithdraw(ctx context.Context, pool *pgxpool.Pool) (map[int][]int, error) {
	rows, err := pool.Query(ctx, filesToWithdrawSQL+` ORDER BY mf.id`)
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
