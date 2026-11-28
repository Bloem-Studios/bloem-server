package catalog_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use production migrations in a private database, without fixture deletion
// triggers. Those triggers would conceal entitlement foreign-key failures.
func bloemFolderDeletionPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("SILO_REQUIRE_TEST_DATABASE") == "1" {
			t.Fatal("SILO_TEST_DATABASE_URL is required")
		}
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	cfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("connect test database administrator")
	}
	name := "bloem_folder_delete_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg = cfg.Copy()
	cfg.ConnConfig.Database = name
	cfg.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("connect private test database")
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(t.Context(), pool, migrations.BloemFS, "sql"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestBloemFolderDeletionDoesNotConsumeCatalogPool(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	cfg := pool.Config()
	cfg.MaxConns = 1
	small, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer small.Close()
	var folder int
	if err := small.QueryRow(t.Context(), `INSERT INTO media_folders(type,name) VALUES('movies','Single-connection deletion') RETURNING id`).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := catalog.NewFolderRepository(small).DeleteWithStats(ctx, folder, nil); err != nil {
		t.Fatalf("single-connection catalog could not delete library: %v", err)
	}
	var roots, grants int
	if err := small.QueryRow(t.Context(), `SELECT
	 (SELECT count(*) FROM media_folders WHERE id=$1),
	 (SELECT count(*) FROM organization_entitlements WHERE media_folder_id=$1)`, folder).Scan(&roots, &grants); err != nil {
		t.Fatal(err)
	}
	if roots != 0 || grants != 0 {
		t.Fatalf("root/grants survived deletion: roots=%d grants=%d", roots, grants)
	}
}

// bloemBundleInsert adds a library to the starting set again.
const bloemBundleInsert = `INSERT INTO entitlement_bundle_members(bundle_id,bundle_revision,entitlement_kind,root_kind,root_owner_id,media_folder_id)
	 SELECT b.id,b.active_revision,'library_access','media_folder',f.owner_id,f.id
	 FROM entitlement_bundles b CROSS JOIN media_folders f WHERE b.is_organization_creation_default AND f.id=$1`

// bloemRefusedAtOnce reports whether a starting-set write was refused with a
// foreign-key violation rather than left waiting.
func bloemRefusedAtOnce(t *testing.T, err error, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("%s during deletion = %v, want an immediate foreign-key refusal", what, err)
	}
}

func TestBloemFolderDeletionFencesConcurrentBundleReferences(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var folder int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type,name) VALUES('movies','Deletion race') RETURNING id`).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	var contenderErr error
	started := false
	_, err := catalog.NewFolderRepository(pool).DeleteWithStats(ctx, folder, func(int, int, string) {
		if started {
			return
		}
		started = true
		writeCtx, cancelWrite := context.WithTimeout(ctx, time.Second)
		defer cancelWrite()
		_, contenderErr = pool.Exec(writeCtx, bloemBundleInsert, folder)
	})
	if err != nil {
		t.Fatalf("deletion with competing reference: %v", err)
	}
	bloemRefusedAtOnce(t, contenderErr, "bundle insertion")
}

func TestBloemFolderDeletionDoesNotBlockScannerForeignKeys(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	ctx := t.Context()
	var folder int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type,name) VALUES('audiobooks','In-flight scanner') RETURNING id`).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO media_items(content_id,type,title) VALUES('scanner-held-item','audiobook','Scanner item')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES('scanner-held-item',$1)`, folder); err != nil {
		t.Fatal(err)
	}
	scanner, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = scanner.Close(context.Background()) }()
	scanTx, err := scanner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = scanTx.Rollback(context.Background()) }()
	// The scanner's atomic item/file write owns the item before checking a
	// new file's folder FK. Deletion must let it finish instead of owning the
	// folder while a separate batch connection waits for this item.
	if _, err := scanTx.Exec(ctx, `UPDATE media_items SET title=title WHERE content_id='scanner-held-item'`); err != nil {
		t.Fatal(err)
	}
	deleteCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var scannerErr error
	started := false
	_, deleteErr := catalog.NewFolderRepository(pool).DeleteWithStats(deleteCtx, folder, func(int, int, string) {
		if started {
			return
		}
		started = true
		scanCtx, cancelScan := context.WithTimeout(ctx, 2*time.Second)
		defer cancelScan()
		_, scannerErr = scanTx.Exec(scanCtx, `INSERT INTO media_files(content_id,media_folder_id,file_path)
		 VALUES('scanner-held-item',$1,'/synthetic/in-flight.m4b')`, folder)
		if scannerErr == nil {
			scannerErr = scanTx.Commit(scanCtx)
		}
		if scannerErr != nil {
			cancel()
		}
	})
	if scannerErr != nil {
		t.Fatalf("deletion guard blocked scanner FK after it locked an item: %v", scannerErr)
	}
	if deleteErr != nil {
		t.Fatalf("deletion did not finish after the scanner committed: %v", deleteErr)
	}
}

func TestBloemFolderDeletionFencesBundleMoves(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var source, target int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type,name) VALUES('movies','Move source') RETURNING id`).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type,name) VALUES('movies','Move target') RETURNING id`).Scan(&target); err != nil {
		t.Fatal(err)
	}
	// Both libraries joined the starting set when they were created. The
	// contender moves the source's membership onto the library being deleted,
	// whose own membership cascades with it.
	var contenderErr error
	started := false
	_, err := catalog.NewFolderRepository(pool).DeleteWithStats(ctx, target, func(int, int, string) {
		if started {
			return
		}
		started = true
		writeCtx, cancelWrite := context.WithTimeout(ctx, time.Second)
		defer cancelWrite()
		_, contenderErr = pool.Exec(writeCtx, `UPDATE entitlement_bundle_members SET media_folder_id=$2 WHERE media_folder_id=$1`, source, target)
	})
	if err != nil {
		t.Fatalf("deletion with competing bundle move: %v", err)
	}
	bloemRefusedAtOnce(t, contenderErr, "bundle move")
	var preserved int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entitlement_bundle_members WHERE media_folder_id=$1`, source).Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatal("rejected bundle move changed its prior reference")
	}
}

// Between batches the deletion holds neither the bundle-reference lock nor
// the library's row: nothing stays open for as long as the deletion takes.
func TestBloemFolderDeletionHoldsNothingBetweenBatches(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	folder, _ := bloemDeletionCatalogFixture(t, pool)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var probeErr error
	probed := false
	_, err := catalog.NewFolderRepository(pool).DeleteWithStats(ctx, folder, func(int, int, string) {
		if probed {
			return
		}
		probed = true
		probeErr = func() error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			var locked bool
			if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('bloem:media-folder-bundle-reference:' || $1::bigint::text, 0))`, folder).Scan(&locked); err != nil {
				return err
			}
			if !locked {
				return errors.New("bundle-reference lock held between batches")
			}
			_, err = tx.Exec(ctx, `SELECT id FROM media_folders WHERE id=$1 FOR UPDATE NOWAIT`, folder)
			return err
		}()
	})
	if err != nil {
		t.Fatalf("deletion: %v", err)
	}
	if !probed || probeErr != nil {
		t.Fatalf("probe between batches ran=%v error=%v", probed, probeErr)
	}
}

func TestBloemFolderDeletionFenceSupportsBigintRoots(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	// The upstream catalog children intentionally still use int4 folder IDs.
	// Verify the bigint database fence without that unrelated
	// workflow encoding limit on DeleteWithStats's child-table queries.
	for i, operation := range []string{"insert", "move"} {
		t.Run(operation, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			source, target := (int64(1)<<40)+int64(i*2), (int64(1)<<40)+int64(i*2+1)
			if _, err := pool.Exec(ctx, `INSERT INTO media_folders(id,type,name) VALUES($1,'movies','Bigint source'),($2,'movies','Bigint target')`, source, target); err != nil {
				t.Fatal(err)
			}
			// Both roots joined the starting set when they were created. Mark
			// the target as a deletion does; the contender adds it again, or
			// moves the source's reference to it.
			if _, err := pool.Exec(ctx, `INSERT INTO bloem_library_deletion_marks(media_folder_id) VALUES($1)`, target); err != nil {
				t.Fatal(err)
			}
			query, args := bloemBundleInsert, []any{target}
			if operation == "move" {
				query, args = `UPDATE entitlement_bundle_members SET media_folder_id=$2 WHERE media_folder_id=$1`, []any{source, target}
			}
			_, err := pool.Exec(ctx, query, args...)
			bloemRefusedAtOnce(t, err, "bigint bundle "+operation)
		})
	}
}

// A deletion that stops before removing the library lifts its mark, so the
// library can be added to bundles again, and a later attempt deletes it.
func TestBloemFolderDeletionCancellationLiftsTheMark(t *testing.T) {
	pool := bloemFolderDeletionPool(t)
	folder, contentID := bloemDeletionCatalogFixture(t, pool)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := catalog.NewFolderRepository(pool).DeleteWithStats(ctx, folder, func(int, int, string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled deletion = %v, want context cancellation", err)
	}
	bloemAssertDeletionCatalogPresent(t, pool, folder, contentID)
	var marks int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM bloem_library_deletion_marks WHERE media_folder_id=$1`, folder).Scan(&marks); err != nil || marks != 0 {
		t.Fatalf("marks after a cancelled deletion: %d (%v), want 0", marks, err)
	}
	retryCtx, cancelRetry := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelRetry()
	if _, err := catalog.NewFolderRepository(pool).DeleteWithStats(retryCtx, folder, nil); err != nil {
		t.Fatalf("retry after a cancelled deletion: %v", err)
	}
}

func bloemDeletionCatalogFixture(t *testing.T, pool *pgxpool.Pool) (int, string) {
	t.Helper()
	var folder int
	if err := pool.QueryRow(t.Context(), `INSERT INTO media_folders(type,name) VALUES('movies','Connection cleanup') RETURNING id`).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	contentID := "connection-cleanup-" + uuid.NewString()
	for _, query := range []string{
		`INSERT INTO media_items(content_id,type,title) VALUES($1,'movie','Connection cleanup item')`,
		`INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES($1,$2)`,
		`INSERT INTO media_files(content_id,media_folder_id,file_path) VALUES($1,$2,'/synthetic/connection-cleanup.mkv')`,
	} {
		args := []any{contentID, folder}
		if !strings.Contains(query, "$2") {
			args = args[:1]
		}
		if _, err := pool.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	return folder, contentID
}

func bloemAssertDeletionCatalogPresent(t *testing.T, pool *pgxpool.Pool, folder int, contentID string) {
	t.Helper()
	var roots, items, files, links, grants int
	if err := pool.QueryRow(t.Context(), `SELECT
	 (SELECT count(*) FROM media_folders WHERE id=$1),
	 (SELECT count(*) FROM media_items WHERE content_id=$2),
	 (SELECT count(*) FROM media_files WHERE media_folder_id=$1),
	 (SELECT count(*) FROM media_item_libraries WHERE media_folder_id=$1),
	 (SELECT count(*) FROM organization_entitlements WHERE media_folder_id=$1)`, folder, contentID).Scan(&roots, &items, &files, &links, &grants); err != nil {
		t.Fatal(err)
	}
	if roots != 1 || items != 1 || files != 1 || links != 1 || grants != 1 {
		t.Fatalf("failed deletion damaged catalog: roots=%d items=%d files=%d links=%d grants=%d", roots, items, files, links, grants)
	}
}
