package catalog

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// seedFallbackLibrary creates a library with an admin path and a fallback
// root Sync added (path row plus tracking row, as fallbackroots.Sync writes
// them), and a retired fallback root of the same library.
func seedFallbackLibrary(t *testing.T, pool *pgxpool.Pool) (id int, primary, current, retired string) {
	t.Helper()
	ctx := context.Background()
	base := "/fallback-edit-test/" + uuid.NewString()
	primary, current, retired = base+"/movies", base+"/fb", base+"/fb-old"
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`,
		"Fallback Edit "+uuid.NewString()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE library_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, id)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, id, primary); err != nil {
		t.Fatal(err)
	}
	var pathID int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2) RETURNING id`, id, current).Scan(&pathID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO bloem_fallback_root_paths (media_folder_path_id, library_id, path, origin) VALUES ($1, $2, $3, 'added');
	`, pathID, id, current); err != nil {
		t.Fatal(err)
	}
	// A retired root no longer has a path row; its id is the one it had.
	if _, err := pool.Exec(ctx, `
		INSERT INTO bloem_fallback_root_paths (media_folder_path_id, library_id, path, origin, retired_at)
		VALUES ((SELECT max(id) + 100000 FROM media_folder_paths), $1, $2, 'added', now())`, id, retired); err != nil {
		t.Fatal(err)
	}
	return id, primary, current, retired
}

func folderPaths(t *testing.T, pool *pgxpool.Pool, id int) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT path FROM media_folder_paths WHERE media_folder_id = $1 ORDER BY path`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A library edit keeps a current fallback root the form left out, and
// refuses to make a removed one (whose files are still in the catalog) an
// ordinary path, through Silo's Update and Bloem's UpdateTx alike.
func TestLibraryEditKeepsFallbackRootsAndRefusesRetiredOnes(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	repo := NewFolderRepository(pool)
	name := "Renamed " + uuid.NewString()

	for _, via := range []string{"Update", "UpdateTx"} {
		t.Run(via, func(t *testing.T) {
			id, primary, current, retired := seedFallbackLibrary(t, pool)
			update := func(input UpdateFolderInput) error {
				if via == "Update" {
					_, err := repo.Update(ctx, id, input)
					return err
				}
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(ctx) }()
				if err := repo.UpdateTx(ctx, tx, id, input); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}

			// The form shows only the primary path: the fallback root stays.
			paths := []string{primary}
			if err := update(UpdateFolderInput{Name: &name, Paths: &paths}); err != nil {
				t.Fatal(err)
			}
			if got := folderPaths(t, pool, id); !slices.Equal(got, []string{current, primary}) {
				t.Fatalf("paths = %v", got)
			}

			// A stale form that still lists the removed root is refused.
			stale := []string{primary, retired}
			err := update(UpdateFolderInput{Paths: &stale})
			if !errors.Is(err, ErrDuplicatePath) {
				t.Fatalf("Update with a retired root = %v, want ErrDuplicatePath", err)
			}
			if got := folderPaths(t, pool, id); !slices.Equal(got, []string{current, primary}) {
				t.Fatalf("paths after the refused edit = %v", got)
			}
		})
	}
}
