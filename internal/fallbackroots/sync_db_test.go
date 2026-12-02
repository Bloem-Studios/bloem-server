package fallbackroots_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/bloemtestdb"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// TestMain runs the package's database tests on their own prepared database:
// Sync owns every bloem_fallback_root_paths row, so it must not share them
// with another package's run. Without SILO_TEST_DATABASE_URL they skip.
func TestMain(m *testing.M) {
	os.Exit(bloemtestdb.RunIsolatedSuite(m.Run))
}

func syncTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("SILO_REQUIRE_TEST_DATABASE") == "1" {
			t.Fatal("SILO_TEST_DATABASE_URL is required")
		}
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// seedLibrary creates a library with the given admin-configured paths and
// a unique name, and deletes it when the test ends.
func seedLibrary(t *testing.T, pool *pgxpool.Pool, paths ...string) int {
	t.Helper()
	ctx := context.Background()
	var id int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`,
		"Fallback Roots "+uuid.NewString()).Scan(&id); err != nil {
		t.Fatalf("seed library: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_folders WHERE id = $1`, id)
	})
	for _, p := range paths {
		if _, err := pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, id, p); err != nil {
			t.Fatalf("seed library path: %v", err)
		}
	}
	return id
}

func libraryPaths(t *testing.T, pool *pgxpool.Pool, id int) []string {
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

func trackedPaths(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT t.path FROM bloem_fallback_root_paths t
		JOIN media_folder_paths p ON p.id = t.media_folder_path_id AND p.path = t.path AND p.media_folder_id = t.library_id
		ORDER BY t.path`)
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

func TestSyncAddsAndRemovesOnlyOwnRows(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	primary := base + "/movies"
	adminFallback := base + "/admin-fallback"
	lib := seedLibrary(t, pool, primary, adminFallback)
	fbA := base + "/fb-a"
	fbB := base + "/fb-b"

	// Adding: the configured roots become library paths, once.
	result, err := fallbackroots.SyncResult(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: fbA}, {LibraryID: lib, Path: fbB}, {LibraryID: lib, Path: adminFallback}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Added, []fallbackroots.Root{{LibraryID: lib, Path: fbA}, {LibraryID: lib, Path: fbB}}) || len(result.Removed) != 0 {
		t.Fatalf("first sync = %+v", result)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, fbA, fbB, primary}) {
		t.Fatalf("library paths = %v", got)
	}
	// The admin's own path is configured too but is never taken over.
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{fbA, fbB}) {
		t.Fatalf("tracked = %v", got)
	}
	result, err = fallbackroots.SyncResult(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: fbA}, {LibraryID: lib, Path: fbB}, {LibraryID: lib, Path: adminFallback}})
	if err != nil || len(result.Added) != 0 || len(result.Removed) != 0 {
		t.Fatalf("repeat sync = %+v, %v", result, err)
	}

	// A library edit replaces every path row (new ids); the feature's roots
	// stay its own.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM media_folder_paths WHERE media_folder_id = $1`, lib); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{primary, adminFallback, fbA, fbB} {
		if _, err := tx.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, lib, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Removing: only the feature's rows go; the admin's paths stay even
	// though the admin fallback path is no longer configured.
	if err := fallbackroots.Sync(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: fbB}}); err != nil {
		t.Fatal(err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, fbB, primary}) {
		t.Fatalf("library paths after removal = %v", got)
	}
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{fbB}) {
		t.Fatalf("tracked after removal = %v", got)
	}

	// An empty setting removes the rest of the feature's rows and nothing else.
	result, err = fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || !slices.Equal(result.Removed, []fallbackroots.Root{{LibraryID: lib, Path: fbB}}) {
		t.Fatalf("empty sync = %+v, %v", result, err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, primary}) {
		t.Fatalf("library paths after empty sync = %v", got)
	}
	if got := trackedPaths(t, pool); len(got) != 0 {
		t.Fatalf("tracked after empty sync = %v", got)
	}

	// A tracked root the admin removed from the library is forgotten, not
	// recreated by the forgetting sync, and re-added only while configured.
	if err := fallbackroots.Sync(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: fbA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_folder_paths WHERE path = $1`, fbA); err != nil {
		t.Fatal(err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	var stale int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM bloem_fallback_root_paths`).Scan(&stale); err != nil || stale != 0 {
		t.Fatalf("stale tracking rows = %d, %v", stale, err)
	}
}

func TestSyncRejectsBadRootsAndKeepsTheRest(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies")
	other := seedLibrary(t, pool, base+"/other")
	var missing int
	if err := pool.QueryRow(ctx, `SELECT COALESCE(max(id), 0) + 1000 FROM media_folders`).Scan(&missing); err != nil {
		t.Fatal(err)
	}

	result, err := fallbackroots.SyncResult(ctx, pool, []fallbackroots.Root{
		{LibraryID: missing, Path: base + "/fb-missing"},  // no such library
		{LibraryID: lib, Path: base + "/other"},           // another library's path
		{LibraryID: lib, Path: base + "/movies/fallback"}, // inside a library path
		{LibraryID: lib, Path: base + "-fb"},              // fine
	})
	if !errors.Is(err, fallbackroots.ErrRootRejected) {
		t.Fatalf("Sync error = %v, want rejected roots", err)
	}
	if !slices.Equal(result.Added, []fallbackroots.Root{{LibraryID: lib, Path: base + "-fb"}}) {
		t.Fatalf("added = %v", result.Added)
	}
	if got := libraryPaths(t, pool, other); !slices.Equal(got, []string{base + "/other"}) {
		t.Fatalf("other library paths = %v", got)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{base + "-fb", base + "/movies"}) {
		t.Fatalf("library paths = %v", got)
	}

	// A root that contains library paths is rejected; the rest stay.
	result, err = fallbackroots.SyncResult(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: base}, {LibraryID: lib, Path: base + "-fb"}})
	if !errors.Is(err, fallbackroots.ErrRootRejected) || len(result.Added) != 0 || len(result.Removed) != 0 {
		t.Fatalf("containing root: %+v, %v", result, err)
	}
	// Sync checks roots as Parse does.
	if err := fallbackroots.Sync(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: "relative"}}); err == nil || errors.Is(err, fallbackroots.ErrRootRejected) {
		t.Fatalf("relative root: %v", err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
}
