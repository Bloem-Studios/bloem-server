package silohandover_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	handover := silohandover.New(f.pool, silohandover.Options{})

	before, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := (fallbackroots.SiloStatus{Registered: 1, Admin: 1, Files: 2}); before != want {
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
	handover := silohandover.New(f.pool, silohandover.Options{})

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
	handover := silohandover.New(f.pool, silohandover.Options{})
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

// addCopyOnlyMovie adds a movie whose only file is a fallback copy, as when
// it arrived during an outage.
func addCopyOnlyMovie(t *testing.T, f fixture) (content string, file int) {
	t.Helper()
	ctx := context.Background()
	content = "silo-handover-copy-only-" + uuid.NewString()
	if _, err := f.pool.Exec(ctx, `INSERT INTO media_items (content_id, type, title) VALUES ($1, 'movie', 'Collateral')`, content); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM media_items WHERE content_id = $1`, content)
	})
	if _, err := f.pool.Exec(ctx, `INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ($1, $2)`, content, f.lib); err != nil {
		t.Fatal(err)
	}
	return content, seedFile(t, f.pool, f.lib, content, f.fallback+"/Collateral (2004)/Collateral.mkv")
}

// A movie whose only present file is a fallback copy would be removed by
// stock Silo's first scan. prepare lists it and refuses, changing nothing,
// until the operator accepts that; status counts it.
func TestPrepareForSiloRefusesFallbackOnlyItems(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	content, copyOnly := addCopyOnlyMovie(t, f)

	status, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	if status.FallbackOnly != 1 || status.Files != 3 {
		t.Fatalf("status = %+v; want one fallback-only item and three files to remove", status)
	}
	var printed []string
	logf := func(format string, args ...any) { printed = append(printed, fmt.Sprintf(format, args...)) }
	refusing := silohandover.New(f.pool, silohandover.Options{Logf: logf})
	_, err = tenancy.PrepareForSilo(ctx, f.pool, refusing)
	if err == nil || !strings.Contains(err.Error(), "-accept-fallback-only-items") {
		t.Fatalf("prepare = %v; want a refusal naming -accept-fallback-only-items", err)
	}
	if !strings.Contains(strings.Join(printed, "\n"), "Collateral (library ") {
		t.Fatalf("printed %q; want the item's title", printed)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.fallback, f.primary}) {
		t.Fatalf("library paths after a refused prepare = %v", got)
	}
	if got := fileIDs(t, f.pool, f.lib); len(got) != 5 {
		t.Fatalf("files after a refused prepare = %v", got)
	}

	accepting := silohandover.New(f.pool, silohandover.Options{AcceptFallbackOnlyItems: true})
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, accepting); err != nil {
		t.Fatalf("prepare with the items accepted: %v", err)
	}
	if got := fileIDs(t, f.pool, f.lib); slices.Contains(got, copyOnly) || len(got) != 2 {
		t.Fatalf("files after prepare = %v; want the copy-only movie's file gone", got)
	}
	if n := count(t, f.pool, `SELECT count(*) FROM media_items WHERE content_id = $1`, content); n != 1 {
		t.Fatal("prepare deleted the item itself; stock Silo's scan decides that")
	}
}

// A running node would add the withdrawn roots back within seconds: prepare
// refuses while a heartbeat is recent, unless told to go ahead. A stale
// heartbeat, or nothing left to withdraw, does not stop it.
func TestPrepareForSiloRefusesWhileANodeRuns(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	node := "silo-handover-test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM node_heartbeats WHERE node_id = $1`, node)
	})
	beat := func(age string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `
			INSERT INTO node_heartbeats (node_id, node_type, updated_at) VALUES ($1, 'all', now() - $2::interval)
			ON CONFLICT (node_id) DO UPDATE SET updated_at = EXCLUDED.updated_at`, node, age); err != nil {
			t.Fatal(err)
		}
	}

	beat("10 seconds")
	_, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{}))
	if err == nil || !strings.Contains(err.Error(), "-allow-running-nodes") {
		t.Fatalf("prepare with a running node = %v; want a refusal naming -allow-running-nodes", err)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.fallback, f.primary}) {
		t.Fatalf("library paths after a refused prepare = %v", got)
	}

	beat("5 minutes")
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{})); err != nil {
		t.Fatalf("prepare with a stale heartbeat: %v", err)
	}
	// Nothing is left to withdraw: a running node no longer matters.
	beat("10 seconds")
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{})); err != nil {
		t.Fatalf("prepare again with a running node and nothing to withdraw: %v", err)
	}
}

func TestPrepareForSiloWithARunningNodeAllowed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	node := "silo-handover-test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM node_heartbeats WHERE node_id = $1`, node)
	})
	if _, err := f.pool.Exec(ctx, `INSERT INTO node_heartbeats (node_id, node_type) VALUES ($1, 'all')`, node); err != nil {
		t.Fatal(err)
	}
	if _, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{AllowRunningNodes: true})); err != nil {
		t.Fatalf("prepare with running nodes allowed: %v", err)
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.primary}) {
		t.Fatalf("library paths = %v", got)
	}
}

// The files prepare removes are those outside every path of their own
// library that stays: a library path that is an ancestor of a root keeps
// its files (and status does not keep asking for prepare), and another
// library's path equal to a retired root keeps none of this library's.
func TestPrepareForSiloKeepsFilesALibraryPathCovers(t *testing.T) {
	t.Run("ancestor path", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		ancestor := f.primary[:strings.LastIndex(f.primary, "/")]
		if _, err := f.pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, f.lib, ancestor); err != nil {
			t.Fatal(err)
		}
		status, err := fallbackroots.ReadSiloStatus(ctx, f.pool)
		if err != nil {
			t.Fatal(err)
		}
		if status.Files != 0 {
			t.Fatalf("files to remove under a covering ancestor = %d, want 0", status.Files)
		}
		if _, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{})); err != nil {
			t.Fatal(err)
		}
		if got := fileIDs(t, f.pool, f.lib); len(got) != 4 {
			t.Fatalf("files after prepare = %v; want all four kept", got)
		}
		status, err = fallbackroots.ReadSiloStatus(ctx, f.pool)
		if err != nil {
			t.Fatal(err)
		}
		if status.Pending() {
			t.Fatalf("status after prepare = %+v; want nothing pending", status)
		}
	})
	t.Run("another library's path", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		var other int
		if err := f.pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('movies', $1, true) RETURNING id`,
			"Silo Handover Other "+uuid.NewString()).Scan(&other); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = f.pool.Exec(context.Background(), `DELETE FROM media_files WHERE media_folder_id = $1`, other)
			_, _ = f.pool.Exec(context.Background(), `DELETE FROM media_folders WHERE id = $1`, other)
		})
		if _, err := f.pool.Exec(ctx, `INSERT INTO media_folder_paths (media_folder_id, path) VALUES ($1, $2)`, other, f.retired); err != nil {
			t.Fatal(err)
		}
		otherFile := seedFile(t, f.pool, other, f.content, f.retired+"/Thief (1981)/Thief.mkv")
		if _, err := tenancy.PrepareForSilo(ctx, f.pool, silohandover.New(f.pool, silohandover.Options{})); err != nil {
			t.Fatal(err)
		}
		if got := fileIDs(t, f.pool, f.lib); slices.Contains(got, f.retiredFile) {
			t.Fatalf("files after prepare = %v; the retired root's file survived another library's path", got)
		}
		if got := fileIDs(t, f.pool, other); !slices.Equal(got, []int{otherFile}) {
			t.Fatalf("the other library's files = %v", got)
		}
	})
}

// sqlRecorder records the SQL of every statement a pool runs.
type sqlRecorder struct {
	mu  sync.Mutex
	sql []string
}

func (r *sqlRecorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sql = append(r.sql, data.SQL)
	return ctx
}

func (r *sqlRecorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *sqlRecorder) statements() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sql)
}

// Bloem resumes at every start. With nothing withdrawn, resume reads only
// the tracking and path rows: no query over the catalog's files, which on a
// large library (every fallback copy) would delay each start.
func TestResumeAfterSiloReadsNoFilesWhenNothingWasWithdrawn(t *testing.T) {
	f := newFixture(t)
	config, err := pgxpool.ParseConfig(os.Getenv("SILO_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	recorder := &sqlRecorder{}
	config.ConnConfig.Tracer = recorder
	traced, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)

	if err := silohandover.New(traced, silohandover.Options{}).ResumeAfterSilo(context.Background()); err != nil {
		t.Fatalf("resume: %v", err)
	}
	statements := recorder.statements()
	if len(statements) == 0 {
		t.Fatal("the tracer saw no statement")
	}
	for _, sql := range statements {
		if strings.Contains(sql, "media_files") {
			t.Fatalf("resume with nothing withdrawn read the catalog's files:\n%s", sql)
		}
	}
	if got := libraryPaths(t, f.pool, f.lib); !slices.Equal(got, []string{f.adminRoot, f.fallback, f.primary}) {
		t.Fatalf("library paths = %v", got)
	}
}
