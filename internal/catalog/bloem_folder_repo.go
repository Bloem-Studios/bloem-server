package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/models"
)

// bloemMarkFolderDeletion marks the library as being deleted, in one short
// transaction, before Silo's batches start. The bundle-reference fence
// (migration 20261128224752) takes the same advisory lock as this transaction,
// so a writer adding the library to a bundle finishes first; after the commit
// such a writer is refused at once, as the foreign key refuses a reference to
// a deleted root. Nothing is held while the batches run, so no transaction
// stays open for as long as a large library takes to delete. The mark is
// removed with the library's row.
func (r *FolderRepository) bloemMarkFolderDeletion(ctx context.Context, id int) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin library deletion mark: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `SELECT public.bloem_lock_media_folder_bundle_reference($1)`, int64(id)); err != nil {
		return fmt.Errorf("fence folder bundle references: %w", err)
	}
	var existing int64
	if err := tx.QueryRow(ctx, `SELECT id FROM media_folders WHERE id=$1 FOR NO KEY UPDATE`, id).Scan(&existing); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrFolderNotFound
		}
		return fmt.Errorf("lock folder before delete: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bloem_library_deletion_marks (media_folder_id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
		return fmt.Errorf("mark library deletion: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit library deletion mark: %w", err)
	}
	return nil
}

// bloemUnmarkFolderDeletion lifts the mark when a deletion stops before
// removing the library, as rolling back the old held fence did, so the
// library can be added to bundles again. After a finished deletion the mark is
// already gone with the row. A process that dies mid-deletion leaves the mark;
// the next deletion attempt carries on under it.
func (r *FolderRepository) bloemUnmarkFolderDeletion(ctx context.Context, id int) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := r.pool.Exec(cleanupCtx, `DELETE FROM bloem_library_deletion_marks WHERE media_folder_id=$1`, id); err != nil {
		slog.WarnContext(cleanupCtx, "lifting library deletion mark failed", "component", "catalog", "folder_id", id, "error", err)
	}
}

// bloemReleaseFolderGrants removes the organizations' grants to the library
// inside Silo's final delete transaction, so they go with the library's row.
// Their foreign key refuses a library delete that leaves them; records of past
// grant changes (entitlement_audit_events) are kept.
func bloemReleaseFolderGrants(ctx context.Context, tx pgx.Tx, id int) error {
	if _, err := tx.Exec(ctx, `DELETE FROM organization_entitlements WHERE media_folder_id=$1`, id); err != nil {
		return fmt.Errorf("releasing folder entitlements: %w", err)
	}
	return nil
}

// loadStorageSourceKeys gives each pathless folder backed by exactly one
// native storage location that location's source key. loadPaths calls it
// after the folder paths are loaded.
func (r *FolderRepository) loadStorageSourceKeys(ctx context.Context, ids []int, folderByID map[int]*models.MediaFolder) error {
	pathlessIDs := make([]int, 0, len(ids))
	for _, id := range ids {
		if f, ok := folderByID[id]; ok && len(f.Paths) == 0 {
			pathlessIDs = append(pathlessIDs, id)
		}
	}
	if len(pathlessIDs) == 0 {
		return nil
	}
	locations, err := r.pool.Query(ctx,
		`SELECT folder_id, (array_agg(source_key ORDER BY source_key))[1]
         FROM library_storage_locations WHERE folder_id = ANY($1)
         GROUP BY folder_id HAVING count(*) = 1`,
		pathlessIDs,
	)
	if err != nil {
		return fmt.Errorf("loading folder storage locations: %w", err)
	}
	defer locations.Close()
	for locations.Next() {
		var folderID int
		var source uuid.UUID
		if err := locations.Scan(&folderID, &source); err != nil {
			return fmt.Errorf("scanning folder storage location row: %w", err)
		}
		if f, ok := folderByID[folderID]; ok && len(f.Paths) == 0 {
			f.StorageSourceKey = &source
		}
	}
	return locations.Err()
}
