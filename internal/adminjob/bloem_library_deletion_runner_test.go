package adminjob

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// bloemContendedDeleteExecutor runs contend once, when the real executor
// starts deleting the catalog.
type bloemContendedDeleteExecutor struct {
	executor *LibraryDeleteExecutor
	contend  func(context.Context)
}

func (e bloemContendedDeleteExecutor) Execute(ctx context.Context, req DeleteLibraryRequest, progress func(int, int, string)) (*DeleteLibraryResult, error) {
	started := false
	return e.executor.Execute(ctx, req, func(current, total int, message string) {
		if !started && message == "Deleting orphaned items" {
			started = true
			e.contend(ctx)
		}
		progress(current, total, message)
	})
}

// The deletion job runs on Silo's shared pool, with its heartbeat and progress
// there too: the library's deletion mark holds nothing while the batches run,
// so a writer adding the library to the starting set is refused at once
// instead of waiting on a connection the deletion needs.
func TestBloemLibraryDeletionRunnerCompletesOnASingleConnectionPool(t *testing.T) {
	control := newBloemLifecycleFixture(t)
	cfg := control.pool.Config()
	cfg.MaxConns = 1
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	repo := NewRepository(pool)
	var folder int
	if err := pool.QueryRow(t.Context(), `INSERT INTO media_folders(type,name) VALUES('movies','Runner contention') RETURNING id`).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	job, err := repo.CreateLibraryDeletion(t.Context(), bloemLifecycleActor(t, control), DeleteLibraryRequest{LibraryID: folder})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimNextQueued(t.Context(), JobTypeDeleteLibrary)
	if err != nil || claimed == nil {
		t.Fatalf("claim deletion: %v", err)
	}
	var contenderErr error
	executor := bloemContendedDeleteExecutor{
		executor: NewLibraryDeleteExecutor(catalog.NewFolderRepository(pool), nil, nil, nil),
		contend: func(ctx context.Context) {
			writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			_, contenderErr = control.pool.Exec(writeCtx, `INSERT INTO entitlement_bundle_members(bundle_id,bundle_revision,entitlement_kind,root_kind,root_owner_id,media_folder_id)
			 SELECT b.id,b.active_revision,'library_access','media_folder',f.owner_id,f.id
			 FROM entitlement_bundles b CROSS JOIN media_folders f WHERE b.is_organization_creation_default AND f.id=$1`, folder)
		},
	}
	runner := NewRunner(repo.withClaim(claimed), nil, nil, nil, nil, executor, nil, nil, nil)
	runner.heartbeatInterval = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	runner.workCtx = ctx
	runner.executeDeleteLibrary(claimed)

	var pgErr *pgconn.PgError
	if !errors.As(contenderErr, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("starting-set writer during deletion = %v, want an immediate foreign-key refusal", contenderErr)
	}
	terminal, err := control.GetByID(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if terminal.Status != StatusCompleted || terminal.ProgressCurrent != 5 || terminal.ProgressTotal != 5 || terminal.ClaimGeneration != claimed.ClaimGeneration {
		t.Fatalf("deletion did not complete: status=%s progress=%d/%d claim=%d error=%s", terminal.Status, terminal.ProgressCurrent, terminal.ProgressTotal, terminal.ClaimGeneration, terminal.ErrorMessage)
	}
	var roots, grants, marks int
	if err := control.pool.QueryRow(t.Context(), `SELECT
	 (SELECT count(*) FROM media_folders WHERE id=$1),
	 (SELECT count(*) FROM organization_entitlements WHERE media_folder_id=$1),
	 (SELECT count(*) FROM bloem_library_deletion_marks WHERE media_folder_id=$1)`, folder).Scan(&roots, &grants, &marks); err != nil {
		t.Fatal(err)
	}
	if roots != 0 || grants != 0 || marks != 0 {
		t.Fatalf("completed deletion left root/grants/mark: %d/%d/%d", roots, grants, marks)
	}
}
