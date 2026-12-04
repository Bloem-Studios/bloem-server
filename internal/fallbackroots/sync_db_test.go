package fallbackroots_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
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
		WHERE t.retired_at IS NULL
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

func retiredPaths(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT path FROM bloem_fallback_root_paths WHERE retired_at IS NOT NULL ORDER BY path`)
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

func seedFile(t *testing.T, pool *pgxpool.Pool, library int, path string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO media_files (media_folder_id, file_path, file_size) VALUES ($1, $2, 1)`, library, path); err != nil {
		t.Fatalf("seed file: %v", err)
	}
}

func registryOf(report fallbackroots.SyncReport) *fallbackroots.Registry {
	return fallbackroots.NewRegistry(report.Fallback())
}

func needsSync(t *testing.T, pool *pgxpool.Pool, roots []fallbackroots.Root) bool {
	t.Helper()
	state, err := fallbackroots.CheckState(context.Background(), pool, roots)
	if err != nil {
		t.Fatal(err)
	}
	return state.Dirty != ""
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
	all := []fallbackroots.Root{{LibraryID: lib, Path: fbA}, {LibraryID: lib, Path: fbB}, {LibraryID: lib, Path: adminFallback}}

	// Adding: the configured roots become library paths, once.
	result, err := fallbackroots.SyncResult(ctx, pool, all)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Added, []fallbackroots.Root{{LibraryID: lib, Path: fbA}, {LibraryID: lib, Path: fbB}}) || len(result.Removed) != 0 {
		t.Fatalf("first sync = %+v", result)
	}
	// The admin's own path is accepted as a fallback root but never taken over.
	if !slices.Equal(result.Accepted, all) {
		t.Fatalf("accepted = %v", result.Accepted)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, fbA, fbB, primary}) {
		t.Fatalf("library paths = %v", got)
	}
	// The admin's path is tracked as the admin's, so it stays fallback when
	// the setting cannot be read.
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{adminFallback, fbA, fbB}) {
		t.Fatalf("tracked = %v", got)
	}
	if needsSync(t, pool, all) {
		t.Fatal("a settled sync must not need another")
	}
	result, err = fallbackroots.SyncResult(ctx, pool, all)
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
	result, err = fallbackroots.SyncResult(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: fbB}})
	if err != nil || !slices.Equal(result.Removed, []fallbackroots.Root{{LibraryID: lib, Path: fbA}}) {
		t.Fatalf("removal sync = %+v, %v", result, err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, fbB, primary}) {
		t.Fatalf("library paths after removal = %v", got)
	}
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{fbB}) {
		t.Fatalf("tracked after removal = %v", got)
	}
	// fb-a had no files, so it is not kept as retired.
	if got := retiredPaths(t, pool); len(got) != 0 {
		t.Fatalf("retired after removal = %v", got)
	}
	if r := registryOf(result); r.IsFallback(fbA+"/x.mkv") || r.IsFallback(adminFallback+"/x.mkv") || !r.IsFallback(fbB+"/x.mkv") {
		t.Fatalf("registry roots = %v", r.Roots())
	}

	// An empty setting removes the rest of the feature's rows and nothing else.
	result, err = fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || !slices.Equal(result.Removed, []fallbackroots.Root{{LibraryID: lib, Path: fbB}}) {
		t.Fatalf("empty sync = %+v, %v", result, err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{adminFallback, primary}) {
		t.Fatalf("library paths after empty sync = %v", got)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM bloem_fallback_root_paths`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("tracking rows = %d, %v", rows, err)
	}
}

// A removed root stays fallback while its library still has files under it,
// and is forgotten once a scan has dropped them.
func TestSyncKeepsRemovedRootFallbackUntilItsFilesAreGone(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies")
	fb := base + "/fb"
	roots := []fallbackroots.Root{{LibraryID: lib, Path: fb}}
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	seedFile(t, pool, lib, fb+"/Heat (1995)/Heat.mkv")
	seedFile(t, pool, lib, base+"/fb2/other.mkv") // a sibling, not under fb

	result, err := fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || !slices.Equal(result.Removed, roots) {
		t.Fatalf("removal = %+v, %v", result, err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{base + "/movies"}) {
		t.Fatalf("library paths = %v", got)
	}
	if got := retiredPaths(t, pool); !slices.Equal(got, []string{fb}) {
		t.Fatalf("retired = %v", got)
	}
	if !registryOf(result).IsFallback(fb + "/Heat (1995)/Heat.mkv") {
		t.Fatal("a removed root's files must stay fallback until they are gone")
	}
	if tracked, err := fallbackroots.Tracked(ctx, pool); err != nil || !slices.Equal(tracked, roots) {
		t.Fatalf("Tracked = %v, %v", tracked, err)
	}
	if !needsSync(t, pool, nil) {
		t.Fatal("a retired root must ask for a sync")
	}
	// Still held: a repeat sync keeps it, and reports nothing new.
	result, err = fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || len(result.Removed) != 0 || !registryOf(result).IsFallback(fb+"/Heat (1995)/Heat.mkv") {
		t.Fatalf("repeat = %+v, %v", result, err)
	}

	// The library scan drops the file; the next sync forgets the root.
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1 AND file_path LIKE $2`, lib, fb+"/%"); err != nil {
		t.Fatal(err)
	}
	result, err = fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || len(result.Tracked) != 0 || registryOf(result).IsFallback(fb+"/Heat (1995)/Heat.mkv") {
		t.Fatalf("after the scan = %+v, %v", result, err)
	}
	if got := retiredPaths(t, pool); len(got) != 0 {
		t.Fatalf("retired = %v", got)
	}
	if needsSync(t, pool, nil) {
		t.Fatal("nothing left to sync")
	}

	// Configuring a retired root again makes it current again.
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	seedFile(t, pool, lib, fb+"/b.mkv")
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	result, err = fallbackroots.SyncResult(ctx, pool, roots)
	if err != nil || !slices.Equal(result.Added, roots) {
		t.Fatalf("re-add = %+v, %v", result, err)
	}
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{fb}) {
		t.Fatalf("tracked = %v", got)
	}
	if got := retiredPaths(t, pool); len(got) != 0 {
		t.Fatalf("retired = %v", got)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, lib); err != nil {
		t.Fatal(err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
}

// A configured root whose library path an admin removed is added again on
// the next sync, and CheckState reports the work.
func TestSyncRestoresAMissingConfiguredRoot(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies")
	roots := []fallbackroots.Root{{LibraryID: lib, Path: base + "/fb"}}
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_folder_paths WHERE path = $1`, base+"/fb"); err != nil {
		t.Fatal(err)
	}
	if !needsSync(t, pool, roots) {
		t.Fatal("a missing configured root must ask for a sync")
	}
	result, err := fallbackroots.SyncResult(ctx, pool, roots)
	if err != nil || !slices.Equal(result.Added, roots) || len(result.Removed) != 0 {
		t.Fatalf("restore = %+v, %v", result, err)
	}
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{base + "/fb"}) {
		t.Fatalf("tracked = %v", got)
	}
	if needsSync(t, pool, roots) {
		t.Fatal("restored")
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
}

// If the library path Sync is removing changes under it (a library edit
// commits between the read and the delete), Sync fails and changes nothing,
// rather than forgetting a path that stays in the library.
func TestSyncFailsWhenThePathItRemovesChanged(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies")
	fb := base + "/fb"
	roots := []fallbackroots.Root{{LibraryID: lib, Path: fb}}
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	// A trigger that skips the delete stands in for the concurrent edit:
	// either way the delete reaches no row.
	if _, err := pool.Exec(ctx, `
		CREATE FUNCTION fallback_roots_test_skip_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RETURN NULL; END $$;
		CREATE TRIGGER skip_fb_delete BEFORE DELETE ON media_folder_paths
			FOR EACH ROW WHEN (OLD.path = '`+fb+`') EXECUTE FUNCTION fallback_roots_test_skip_delete();`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS skip_fb_delete ON media_folder_paths; DROP FUNCTION IF EXISTS fallback_roots_test_skip_delete()`)
	})
	if err := fallbackroots.Sync(ctx, pool, nil); err == nil || errors.Is(err, fallbackroots.ErrRootRejected) {
		t.Fatalf("Sync = %v, want a failure", err)
	}
	if got := trackedPaths(t, pool); !slices.Equal(got, []string{fb}) {
		t.Fatalf("tracked = %v; the failed sync must change nothing", got)
	}
	if _, err := pool.Exec(ctx, `DROP TRIGGER skip_fb_delete ON media_folder_paths; DROP FUNCTION fallback_roots_test_skip_delete()`); err != nil {
		t.Fatal(err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{base + "/movies"}) {
		t.Fatalf("library paths = %v", got)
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
	ok := []fallbackroots.Root{{LibraryID: lib, Path: base + "-fb"}}
	if !slices.Equal(result.Added, ok) || !slices.Equal(result.Accepted, ok) {
		t.Fatalf("added = %v, accepted = %v", result.Added, result.Accepted)
	}
	if r := registryOf(result); r.IsFallback(base+"/other/a.mkv") || r.IsFallback(base+"/movies/fallback/a.mkv") {
		t.Fatalf("a rejected root must not be fallback: %v", r.Roots())
	}
	if got := libraryPaths(t, pool, other); !slices.Equal(got, []string{base + "/other"}) {
		t.Fatalf("other library paths = %v", got)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{base + "-fb", base + "/movies"}) {
		t.Fatalf("library paths = %v", got)
	}

	// A root that contains library paths is rejected and never fallback, so
	// the library's primaries stay ordinary; the rest stay.
	containing := []fallbackroots.Root{{LibraryID: lib, Path: base}, {LibraryID: lib, Path: base + "-fb"}}
	result, err = fallbackroots.SyncResult(ctx, pool, containing)
	if !errors.Is(err, fallbackroots.ErrRootRejected) || len(result.Added) != 0 || len(result.Removed) != 0 {
		t.Fatalf("containing root: %+v, %v", result, err)
	}
	if r := registryOf(result); r.IsFallback(base+"/movies/Heat.mkv") || !r.IsFallback(base+"-fb/Heat.mkv") {
		t.Fatalf("registry roots = %v", r.Roots())
	}
	// A rejected root keeps asking for a sync, and registers once allowed.
	if !needsSync(t, pool, containing) {
		t.Fatal("a rejected root must ask for a sync")
	}
	if !needsSync(t, pool, []fallbackroots.Root{{LibraryID: missing, Path: base + "/fb-missing"}}) {
		t.Fatal("a root of a missing library must ask for a sync")
	}
	// Sync checks roots as Parse does.
	if err := fallbackroots.Sync(ctx, pool, []fallbackroots.Root{{LibraryID: lib, Path: "relative"}}); err == nil || errors.Is(err, fallbackroots.ErrRootRejected) {
		t.Fatalf("relative root: %v", err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
}

// node is one server's view: its own registry and watcher on the shared
// database, as the wiring builds them.
type node struct {
	registry *fallbackroots.Registry
	watcher  *fallbackroots.Watcher
}

func newNode(pool *pgxpool.Pool, value *string) *node {
	n := &node{registry: fallbackroots.NewRegistry(nil)}
	n.watcher = fallbackroots.NewWatcher(fallbackroots.WatchOptions{
		Read: func(context.Context) (string, error) { return *value, nil },
		Apply: func(ctx context.Context, roots []fallbackroots.Root) error {
			report, err := fallbackroots.SyncResult(ctx, pool, roots)
			if err != nil && !errors.Is(err, fallbackroots.ErrRootRejected) {
				return err
			}
			n.registry.Set(report.Fallback())
			return nil
		},
		Check: func(ctx context.Context, roots []fallbackroots.Root) (fallbackroots.State, error) {
			return fallbackroots.CheckState(ctx, pool, roots)
		},
		Adopt: func(fallback []fallbackroots.Root) { n.registry.Set(fallback) },
	})
	return n
}

func (n *node) tick() { n.watcher.Refresh(context.Background()) }

// Two nodes share one database: when one heals a rejected root or forgets
// a retired one, the other's registry follows on its next tick without a
// setting change.
func TestTwoNodesConvergeOnTheDatabase(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies", base+"/fb/inner")
	fb := base + "/fb"
	value := fmt.Sprintf(`[{"library_id":%d,"path":%q}]`, lib, fb)
	a, b := newNode(pool, &value), newNode(pool, &value)

	// Both apply the setting; the root is rejected (a library path is
	// under it), so neither treats it as fallback.
	a.tick()
	b.tick()
	if a.registry.IsFallback(fb+"/inner/x.mkv") || b.registry.IsFallback(fb+"/inner/x.mkv") {
		t.Fatal("a rejected root must not be fallback")
	}

	// The admin removes the inner path; node A's tick heals the root.
	if _, err := pool.Exec(ctx, `DELETE FROM media_folder_paths WHERE path = $1`, fb+"/inner"); err != nil {
		t.Fatal(err)
	}
	a.tick()
	if !a.registry.IsFallback(fb + "/x.mkv") {
		t.Fatal("node A must register the healed root")
	}
	// Node B finds nothing to sync, but follows A's work.
	b.tick()
	if !b.registry.IsFallback(fb + "/x.mkv") {
		t.Fatalf("node B did not follow: %v", b.registry.Roots())
	}

	// The root leaves the setting while its files remain; both keep it.
	seedFile(t, pool, lib, fb+"/x.mkv")
	value = `[]`
	a.tick()
	b.tick()
	if !a.registry.IsFallback(fb+"/x.mkv") || !b.registry.IsFallback(fb+"/x.mkv") {
		t.Fatal("a retired root with files must stay fallback on both nodes")
	}
	// The library scan drops the files; A forgets the root, B follows.
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, lib); err != nil {
		t.Fatal(err)
	}
	a.tick()
	if a.registry.IsFallback(fb + "/x.mkv") {
		t.Fatal("node A must forget the root once its files are gone")
	}
	b.tick()
	if b.registry.IsFallback(fb + "/x.mkv") {
		t.Fatalf("node B did not follow: %v", b.registry.Roots())
	}
}

// A primary path an admin adds inside a retired root wins: the retired
// root stops being fallback at once and the next Sync forgets it.
func TestRetiredRootYieldsToALibraryPathInsideIt(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/movies")
	fb := base + "/fb"
	roots := []fallbackroots.Root{{LibraryID: lib, Path: fb}}
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	seedFile(t, pool, lib, fb+"/old.mkv")
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	if got := retiredPaths(t, pool); !slices.Equal(got, []string{fb}) {
		t.Fatalf("retired = %v", got)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, lib, fb+"/new"); err != nil {
		t.Fatal(err)
	}
	state, err := fallbackroots.CheckState(ctx, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fallbackroots.NewRegistry(state.Fallback).IsFallback(fb+"/new/primary.mkv") || state.Dirty == "" {
		t.Fatalf("state = %+v", state)
	}
	if tracked, err := fallbackroots.Tracked(ctx, pool); err != nil || len(tracked) != 0 {
		t.Fatalf("Tracked = %v, %v", tracked, err)
	}
	result, err := fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || len(result.Tracked) != 0 {
		t.Fatalf("sync = %+v, %v", result, err)
	}
	if got := retiredPaths(t, pool); len(got) != 0 {
		t.Fatalf("retired = %v", got)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, lib); err != nil {
		t.Fatal(err)
	}
}

// A configured root that is already the admin's path of its library is
// tracked as the admin's: fallback at startup without the setting, and its
// library path stays when the root leaves the setting.
func TestAdminHeldRootIsTrackedButNeverRemoved(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	held := base + "/held"
	lib := seedLibrary(t, pool, base+"/movies", held)
	roots := []fallbackroots.Root{{LibraryID: lib, Path: held}}

	result, err := fallbackroots.SyncResult(ctx, pool, roots)
	if err != nil || len(result.Added) != 0 || !slices.Equal(result.Accepted, roots) || !slices.Equal(result.Tracked, roots) {
		t.Fatalf("sync = %+v, %v", result, err)
	}
	tracked, err := fallbackroots.Tracked(ctx, pool)
	if err != nil || !fallbackroots.NewRegistry(tracked).IsFallback(held+"/a.mkv") {
		t.Fatalf("Tracked = %v, %v", tracked, err)
	}
	if needsSync(t, pool, roots) {
		t.Fatal("settled")
	}

	seedFile(t, pool, lib, held+"/a.mkv")
	result, err = fallbackroots.SyncResult(ctx, pool, nil)
	if err != nil || len(result.Removed) != 0 || len(result.Tracked) != 0 {
		t.Fatalf("removal = %+v, %v", result, err)
	}
	if got := libraryPaths(t, pool, lib); !slices.Equal(got, []string{held, base + "/movies"}) {
		t.Fatalf("library paths = %v", got)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, lib); err != nil {
		t.Fatal(err)
	}
}

// Fallback copies are second copies of movies and episodes: a root of any
// other kind of library is rejected, and a movie, TV or mixed one is not.
func TestSyncRejectsRootsOfNonVideoLibraries(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	var roots []fallbackroots.Root
	want := map[string]bool{}
	for _, kind := range []string{"movies", "tv", "mixed", "music", "audiobooks", "ebooks", "podcasts", "manga"} {
		lib := seedLibrary(t, pool)
		if _, err := pool.Exec(ctx, `UPDATE media_folders SET type = $2 WHERE id = $1`, lib, kind); err != nil {
			t.Fatal(err)
		}
		root := fallbackroots.Root{LibraryID: lib, Path: base + "/" + kind}
		roots = append(roots, root)
		want[root.Path] = kind == "movies" || kind == "tv" || kind == "mixed"
	}
	result, err := fallbackroots.SyncResult(ctx, pool, roots)
	if !errors.Is(err, fallbackroots.ErrRootRejected) {
		t.Fatalf("Sync error = %v, want the non-video roots rejected", err)
	}
	for _, root := range roots {
		if got := slices.Contains(result.Added, root); got != want[root.Path] {
			t.Errorf("root of %s: added = %v, want %v (%v)", root.Path, got, want[root.Path], err)
		}
	}
	if !strings.Contains(err.Error(), "not a movie, TV or mixed library") {
		t.Fatalf("rejection = %v", err)
	}
	t.Cleanup(func() {
		_ = fallbackroots.Sync(context.Background(), pool, nil)
	})
}

// A root's mirrors_prefix lives only in the setting. A node keeps it when it
// follows the database (State.Fallback), as when it applies the setting.
func TestNodesKeepTheMirrorsPrefix(t *testing.T) {
	pool := syncTestPool(t)
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/ceph")
	fb := base + "/fb/harvest"
	value := fmt.Sprintf(`[{"library_id":%d,"path":%q,"mirrors_prefix":%q}]`, lib, fb, base+"/ceph")
	a, b := newNode(pool, &value), newNode(pool, &value)

	// A second Sync of the same setting owns the root it added: it neither
	// adds it again nor takes it for an admin's own path.
	roots, err := fallbackroots.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		report, err := fallbackroots.SyncResult(context.Background(), pool, roots)
		if err != nil {
			t.Fatalf("sync %d: %v", i, err)
		}
		if len(report.Added) != 1-i || len(report.Accepted) != 1 || report.Accepted[0].MirrorsPrefix != base+"/ceph" {
			t.Fatalf("sync %d: added %v, accepted %v", i, report.Added, report.Accepted)
		}
		var origin string
		if err := pool.QueryRow(context.Background(), `SELECT origin FROM bloem_fallback_root_paths WHERE path = $1`, fb).Scan(&origin); err != nil {
			t.Fatal(err)
		}
		if origin != "added" {
			t.Fatalf("sync %d: the root's origin is %q, want added", i, origin)
		}
	}
	for i := range 3 {
		a.tick()
		b.tick()
		for name, n := range map[string]*node{"A": a, "B": b} {
			if got, ok := n.registry.MirrorOf(fb + "/Show/a.mkv"); !ok || got != base+"/ceph/Show/a.mkv" {
				t.Fatalf("tick %d: node %s MirrorOf = %q, %v; roots %v", i, name, got, ok, n.registry.Roots())
			}
		}
	}
}

// A mirrored root whose library path disappears (an admin removes it in a
// library edit) is added back by the next Sync, and reported added only, not
// removed too: removed would queue a library scan for a root that stayed.
func TestSyncRestoresAMissingMirroredRootAsAddedOnly(t *testing.T) {
	pool := syncTestPool(t)
	ctx := context.Background()
	base := "/fallback-roots-test/" + uuid.NewString()
	lib := seedLibrary(t, pool, base+"/ceph")
	roots := []fallbackroots.Root{{LibraryID: lib, Path: base + "/fb/harvest", MirrorsPrefix: base + "/ceph"}}
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_folder_paths WHERE path = $1`, base+"/fb/harvest"); err != nil {
		t.Fatal(err)
	}
	result, err := fallbackroots.SyncResult(ctx, pool, roots)
	if err != nil || !slices.Equal(result.Added, roots) || len(result.Removed) != 0 {
		t.Fatalf("restore = added %v, removed %v, %v; want the root added and nothing removed", result.Added, result.Removed, err)
	}
	if err := fallbackroots.Sync(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
}
