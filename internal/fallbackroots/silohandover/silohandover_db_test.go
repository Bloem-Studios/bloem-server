package silohandover_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/bloemtestdb"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/fallbackroots/silohandover"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// TestMain runs the handover's database tests on their own prepared
// database: they switch the database to Silo, and the handover owns every
// bloem_fallback_root_paths row. Without SILO_TEST_DATABASE_URL they skip.
func TestMain(m *testing.M) {
	os.Exit(bloemtestdb.RunIsolatedSuite(m.Run))
}

func testPool(t *testing.T) *pgxpool.Pool {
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
	if _, err := tenancy.EnableSiloSwitching(context.Background(), pool); err != nil {
		t.Fatalf("enable silo switching: %v", err)
	}
	return pool
}

// fixture is a library with a primary path and an admin's path that is
// also a fallback root, a fallback root Sync added, and one Sync retired
// that still has a file in the catalog. The movie has a primary file and a
// fallback copy.
type fixture struct {
	pool                                  *pgxpool.Pool
	lib                                   int
	primary, adminRoot, fallback, retired string
	content                               string
	primaryFile, adminFile                int
	fallbackFile, retiredFile             int
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	base := "/silo-handover-test/" + uuid.NewString()
	f := fixture{pool: pool, primary: base + "/movies", adminRoot: base + "/admin-fb", fallback: base + "/fb", retired: base + "/old-fb"}
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`,
		"Silo Handover "+uuid.NewString()).Scan(&f.lib); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM bloem_fallback_root_paths WHERE library_id = $1`, f.lib)
		_, _ = pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, f.lib)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = $1`, f.content)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, f.lib)
		_, _ = pool.Exec(ctx, `DELETE FROM server_settings WHERE key = $1`, fallbackroots.SettingKey)
	})
	for _, p := range []string{f.primary, f.adminRoot} {
		if _, err := pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, f.lib, p); err != nil {
			t.Fatal(err)
		}
	}
	// The retired root was configured, held a file, and left the setting.
	setRoots(t, pool, fallbackroots.Root{LibraryID: f.lib, Path: f.retired})
	if err := fallbackroots.Sync(ctx, pool, []fallbackroots.Root{{LibraryID: f.lib, Path: f.retired}}); err != nil {
		t.Fatal(err)
	}
	f.content = "silo-handover-" + uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO media_items (content_id, type, title) VALUES ($1, 'movie', 'Heat')`, f.content); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ($1, $2)`, f.content, f.lib); err != nil {
		t.Fatal(err)
	}
	f.retiredFile = seedFile(t, pool, f.lib, f.content, f.retired+"/Heat (1995)/Heat.mkv")
	roots := []fallbackroots.Root{{LibraryID: f.lib, Path: f.adminRoot}, {LibraryID: f.lib, Path: f.fallback}}
	setRoots(t, pool, roots...)
	if err := fallbackroots.Sync(ctx, pool, roots); err != nil {
		t.Fatal(err)
	}
	f.primaryFile = seedFile(t, pool, f.lib, f.content, f.primary+"/Heat (1995)/Heat.mkv")
	f.adminFile = seedFile(t, pool, f.lib, f.content, f.adminRoot+"/Heat (1995)/Heat.mkv")
	f.fallbackFile = seedFile(t, pool, f.lib, f.content, f.fallback+"/Heat (1995)/Heat.mkv")
	if _, err := pool.Exec(ctx, `INSERT INTO media_file_trickplay (media_file_id, recipe_version) VALUES ($1, 1)`, f.fallbackFile); err != nil {
		t.Fatal(err)
	}
	if got := libraryPaths(t, pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.fallback, f.primary}) {
		t.Fatalf("library paths before the handover = %v", got)
	}
	return f
}

func setRoots(t *testing.T, pool *pgxpool.Pool, roots ...fallbackroots.Root) {
	t.Helper()
	raw, err := json.Marshal(roots)
	if err != nil {
		t.Fatal(err)
	}
	value, err := fallbackroots.Normalize(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := serversettings.NewServerSettingsRepo(pool).Set(context.Background(), fallbackroots.SettingKey, value); err != nil {
		t.Fatal(err)
	}
}

func seedFile(t *testing.T, pool *pgxpool.Pool, lib int, content, path string) int {
	t.Helper()
	var id int
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO media_files (media_folder_id, content_id, file_path, file_size) VALUES ($1, $2, $3, 1) RETURNING id`,
		lib, content, path).Scan(&id); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	return id
}

func libraryPaths(t *testing.T, pool *pgxpool.Pool, lib int) []string {
	t.Helper()
	var out []string
	if err := pool.QueryRow(context.Background(), `
		SELECT COALESCE(array_agg(path ORDER BY path), '{}') FROM media_folder_paths WHERE media_folder_id = $1`, lib).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func fileIDs(t *testing.T, pool *pgxpool.Pool, lib int) []int {
	t.Helper()
	var out []int
	if err := pool.QueryRow(context.Background(), `
		SELECT COALESCE(array_agg(id ORDER BY id), '{}') FROM media_files WHERE media_folder_id = $1`, lib).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Before stock Silo serves, the fallback roots Sync added stop being library
// paths and their files, and a retired root's, leave the catalog through
// the scanner's delete. The primary path and an admin's path stay, with
// their files; the item, its membership and the tracking rows stay.
func TestPrepareForSiloRemovesFallbackPathsAndFiles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	handover := silohandover.New(f.pool, nil)

	before, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := (fallbackroots.SiloStatus{Registered: 1, Admin: 1, Files: 1}); before != want {
		t.Fatalf("status before prepare = %+v, want %+v", before, want)
	}

	if _, err := tenancy.PrepareForSilo(ctx, f.pool, handover); err != nil {
		t.Fatalf("prepare for Silo: %v", err)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.primary}) {
		t.Fatalf("library paths after prepare = %v; want the primary and the admin's path", got)
	}
	if got := fileIDs(t, f.pool, f.lib); !slices.Equal(got, []int{f.primaryFile, f.adminFile}) {
		t.Fatalf("files after prepare = %v; want primary %d and admin %d", got, f.primaryFile, f.adminFile)
	}
	if n := count(t, f.pool, `SELECT count(*) FROM media_file_trickplay WHERE media_file_id = $1`, f.fallbackFile); n != 0 {
		t.Fatalf("the fallback copy's trickplay row survived")
	}
	if n := count(t, f.pool, `SELECT count(*) FROM media_item_libraries WHERE content_id = $1 AND media_folder_id = $2`, f.content, f.lib); n != 1 {
		t.Fatalf("the item's membership is gone")
	}
	if n := count(t, f.pool, `SELECT count(*) FROM bloem_fallback_root_paths WHERE path = $1 AND retired_at IS NULL`, f.fallback); n != 1 {
		t.Fatalf("the withdrawn root's tracking row is gone: Bloem could not add it back")
	}
	after, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := (fallbackroots.SiloStatus{Withdrawn: 1, Admin: 1}); after != want {
		t.Fatalf("status after prepare = %+v, want %+v", after, want)
	}

	// Running it again changes nothing.
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, handover); err != nil {
		t.Fatalf("prepare again: %v", err)
	}
	if got := fileIDs(t, f.pool, f.lib); !slices.Equal(got, []int{f.primaryFile, f.adminFile}) {
		t.Fatalf("files after a second prepare = %v", got)
	}
}

// When Bloem serves again, the withdrawn roots are library paths again and a
// scan of each is queued, so their files come back as hidden copies.
func TestResumeAfterSiloRestoresFallbackRoots(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	handover := silohandover.New(f.pool, nil)

	// Nothing withdrawn: resume leaves the roots and the scan queue alone.
	if _, err := tenancy.ResumeAfterSilo(ctx, f.pool, handover); err != nil {
		t.Fatalf("resume before any prepare: %v", err)
	}
	queued := func() []string {
		var out []string
		if err := f.pool.QueryRow(ctx, `
			SELECT COALESCE(array_agg(mode || ' ' || path ORDER BY mode, path), '{}') FROM scan_runs
			WHERE media_folder_id = $1 AND status = 'accepted'`, f.lib).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := queued(); len(got) != 0 {
		t.Fatalf("scans queued with nothing withdrawn: %v", got)
	}

	if _, err := tenancy.PrepareForSilo(ctx, f.pool, handover); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.ResumeAfterSilo(ctx, f.pool, handover); err != nil {
		t.Fatalf("resume after Silo: %v", err)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.fallback, f.primary}) {
		t.Fatalf("library paths after resume = %v", got)
	}
	if got := queued(); !slices.Equal(got, []string{"subtree " + f.fallback}) {
		t.Fatalf("queued scans after resume = %v; want a scan of the restored root", got)
	}
	status, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := (fallbackroots.SiloStatus{Registered: 1, Admin: 1}); status != want {
		t.Fatalf("status after resume = %+v, want %+v", status, want)
	}
	tracked, err := fallbackroots.Tracked(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := []fallbackroots.Root{{LibraryID: f.lib, Path: f.adminRoot}, {LibraryID: f.lib, Path: f.fallback}}; !slices.Equal(tracked, want) {
		t.Fatalf("tracked after resume = %v, want %v (the retired root is forgotten: its file is gone)", tracked, want)
	}

	// Resuming again queues nothing more.
	if _, err := f.pool.Exec(ctx, `DELETE FROM scan_runs WHERE media_folder_id = $1`, f.lib); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.ResumeAfterSilo(ctx, f.pool, handover); err != nil {
		t.Fatal(err)
	}
	if got := queued(); len(got) != 0 {
		t.Fatalf("a second resume queued %v", got)
	}
}

// A root that left the setting while stock Silo served is not added back.
func TestResumeAfterSiloForgetsARootNoLongerConfigured(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	handover := silohandover.New(f.pool, nil)
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, handover); err != nil {
		t.Fatal(err)
	}
	setRoots(t, f.pool, fallbackroots.Root{LibraryID: f.lib, Path: f.adminRoot})
	if _, err := tenancy.ResumeAfterSilo(ctx, f.pool, handover); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.primary}) {
		t.Fatalf("library paths after resume = %v", got)
	}
	if n := count(t, f.pool, `SELECT count(*) FROM bloem_fallback_root_paths WHERE path = $1`, f.fallback); n != 0 {
		t.Fatal("a root no longer configured is still tracked")
	}
}
