package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/librarykind"
	"github.com/Silo-Server/silo-server/internal/pathscope"
)

type trackedNativeRow struct {
	locationID  uuid.UUID
	libraryID   int
	sourceKey   uuid.UUID
	directoryID string
	logicalPath string
	path        string
	origin      string
	retired     bool
	exists      bool // library_storage_locations row still present
}

func readTrackedNative(ctx context.Context, tx pgx.Tx) ([]trackedNativeRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.location_id, t.library_id, t.source_key, t.directory_id, t.logical_path, t.path, t.origin, t.retired_at IS NOT NULL, l.id IS NOT NULL
		FROM bloem_fallback_storage_locations t
		LEFT JOIN library_storage_locations l ON l.id = t.location_id AND l.folder_id = t.library_id
		ORDER BY t.path
		FOR UPDATE OF t`)
	if err != nil {
		return nil, fmt.Errorf("read fallback storage locations: %w", err)
	}
	defer rows.Close()
	var all []trackedNativeRow
	for rows.Next() {
		var r trackedNativeRow
		if err := rows.Scan(&r.locationID, &r.libraryID, &r.sourceKey, &r.directoryID, &r.logicalPath, &r.path, &r.origin, &r.retired, &r.exists); err != nil {
			return nil, fmt.Errorf("read fallback storage locations: %w", err)
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read fallback storage locations: %w", err)
	}
	return all, nil
}

func syncNativeRootsTx(ctx context.Context, tx pgx.Tx, roots []Root, report *SyncReport) ([]error, error) {
	tracked, err := readTrackedNative(ctx, tx)
	if err != nil {
		return nil, err
	}
	configured := make(map[Root]Root, len(roots))
	for _, r := range roots {
		configured[r.key()] = r
	}
	owned := map[Root]bool{}
	var gone []Root
	var rejected []error
	for _, t := range tracked {
		if t.retired {
			continue
		}
		tRoot := Root{
			LibraryID:   t.libraryID,
			Path:        t.path,
			SourceKey:   t.sourceKey.String(),
			DirectoryID: t.directoryID,
			LogicalPath: t.logicalPath,
		}
		cfg, keep := configured[tRoot.key()]
		switch {
		case t.exists && keep:
			if t.directoryID != cfg.DirectoryID || t.logicalPath != cfg.LogicalPath {
				reason, err := updateNativeRootSelectionTx(ctx, tx, t, cfg)
				if err != nil {
					return nil, err
				}
				if reason != "" {
					rejected = append(rejected, fmt.Errorf("%w: library %d source %s: %s", ErrRootRejected, cfg.LibraryID, cfg.SourceKey, reason))
					continue
				}
			}
			owned[tRoot.key()] = true
			accepted := cfg
			accepted.Path = t.path
			report.Accepted = append(report.Accepted, accepted)
		case t.exists && t.origin == originAdmin:
			if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_storage_locations WHERE location_id = $1`, t.locationID); err != nil {
				return nil, fmt.Errorf("forget fallback storage location %s: %w", t.path, err)
			}
		case t.exists:
			if err := retireNative(ctx, tx, t.locationID); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM library_storage_locations WHERE id = $1 AND folder_id = $2`, t.locationID, t.libraryID); err != nil {
				return nil, fmt.Errorf("remove fallback storage location %s: %w", t.path, err)
			}
			report.Removed = append(report.Removed, tRoot)
		default:
			if err := retireNative(ctx, tx, t.locationID); err != nil {
				return nil, err
			}
			gone = append(gone, tRoot)
		}
	}
	for _, root := range roots {
		if owned[root.key()] {
			continue
		}
		locPath, reason, err := addNativeRootTx(ctx, tx, root)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			rejected = append(rejected, fmt.Errorf("%w: library %d source %s: %s", ErrRootRejected, root.LibraryID, root.SourceKey, reason))
			continue
		}
		resolved := root
		resolved.Path = locPath
		report.Accepted = append(report.Accepted, resolved)
		report.Added = append(report.Added, resolved)
	}
	for _, root := range gone {
		if !slices.ContainsFunc(report.Added, func(added Root) bool { return added.key() == root.key() }) {
			report.Removed = append(report.Removed, root)
		}
	}
	return rejected, nil
}

func retireNative(ctx context.Context, tx pgx.Tx, locationID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_storage_locations SET retired_at = now() WHERE location_id = $1 AND retired_at IS NULL`, locationID); err != nil {
		return fmt.Errorf("retire fallback storage location: %w", err)
	}
	return nil
}

func resolveNativeSourceRootTx(ctx context.Context, tx pgx.Tx, sourceKey uuid.UUID) (rootEntryID string, found bool, err error) {
	err = tx.QueryRow(ctx, `SELECT root_entry_id FROM bloem_storage_sources WHERE key = $1`, sourceKey).Scan(&rootEntryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read storage source %s: %w", sourceKey, err)
	}
	return rootEntryID, true, nil
}

func updateNativeRootSelectionTx(ctx context.Context, tx pgx.Tx, t trackedNativeRow, cfg Root) (string, error) {
	sourceRootID, found, err := resolveNativeSourceRootTx(ctx, tx, t.sourceKey)
	if err != nil {
		return "", err
	}
	if !found {
		return "no such storage source", nil
	}
	effectiveDir := cfg.DirectoryID
	if effectiveDir == "" {
		effectiveDir = sourceRootID
	}
	if overlap, err := nativeRootOverlapsOtherLibraryTx(ctx, tx, t.sourceKey, cfg.LibraryID, effectiveDir, cfg.LogicalPath); err != nil {
		return "", err
	} else if overlap {
		return "the selected folder overlaps another library on this storage source", nil
	}
	rootName := ""
	if cfg.LogicalPath != "" {
		rootName = path.Base(cfg.LogicalPath)
	}
	if _, err := tx.Exec(ctx, `UPDATE bloem_storage_selected_roots SET enabled = false WHERE location_id = $1 AND directory_id <> $2`, t.locationID, effectiveDir); err != nil {
		return "", fmt.Errorf("disable old fallback storage root %s: %w", t.path, err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO bloem_storage_selected_roots (id, location_id, directory_id, name, logical_path, enabled)
		VALUES ($1, $2, $3, $4, $5, true)
		ON CONFLICT (location_id, directory_id) DO UPDATE
		SET name = EXCLUDED.name, logical_path = EXCLUDED.logical_path, enabled = true`,
		uuid.New(), t.locationID, effectiveDir, rootName, cfg.LogicalPath); err != nil {
		return "", fmt.Errorf("update fallback storage root %s: %w", t.path, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE library_storage_locations SET selection_revision = selection_revision + 1 WHERE id = $1`, t.locationID); err != nil {
		return "", fmt.Errorf("bump fallback storage location revision %s: %w", t.path, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE bloem_fallback_storage_locations SET directory_id = $2, logical_path = $3 WHERE location_id = $1`, t.locationID, cfg.DirectoryID, cfg.LogicalPath); err != nil {
		return "", fmt.Errorf("update fallback storage tracking %s: %w", t.path, err)
	}
	return "", nil
}

func addNativeRootTx(ctx context.Context, tx pgx.Tx, root Root) (locPath, reason string, err error) {
	sourceKey, parseErr := uuid.Parse(root.SourceKey)
	if parseErr != nil || sourceKey == uuid.Nil {
		return "", "invalid source_key", nil
	}
	var (
		exists      bool
		libraryType string
	)
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM media_folders WHERE id = $1),
		       COALESCE((SELECT type FROM media_folders WHERE id = $1), '')`,
		root.LibraryID).Scan(&exists, &libraryType); err != nil {
		return "", "", fmt.Errorf("read library %d: %w", root.LibraryID, err)
	}
	if !exists {
		return "", "no such library", nil
	}
	if k := librarykind.Of(libraryType); !k.Movie && !k.TV && !k.Mixed {
		return "", "the library is not a movie, TV or mixed library", nil
	}
	sourceRootID, found, err := resolveNativeSourceRootTx(ctx, tx, sourceKey)
	if err != nil {
		return "", "", err
	}
	if !found {
		return "", "no such storage source", nil
	}
	var existingLoc uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM library_storage_locations WHERE folder_id = $1 AND source_key = $2`, root.LibraryID, sourceKey).Scan(&existingLoc)
	if err == nil {
		return "", "the library already reads from this storage source", nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("check library storage location: %w", err)
	}

	effectiveDir := root.DirectoryID
	if effectiveDir == "" {
		effectiveDir = sourceRootID
	}
	if overlap, err := nativeRootOverlapsOtherLibraryTx(ctx, tx, sourceKey, root.LibraryID, effectiveDir, root.LogicalPath); err != nil {
		return "", "", err
	} else if overlap {
		return "", "the selected folder overlaps another library on this storage source", nil
	}

	locationID := uuid.New()
	locPath = "bloem-storage:" + locationID.String()
	rootName := ""
	if root.LogicalPath != "" {
		rootName = path.Base(root.LogicalPath)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO library_storage_locations (id, source_key, folder_id) VALUES ($1, $2, $3)`,
		locationID, sourceKey, root.LibraryID); err != nil {
		return "", "", fmt.Errorf("add fallback storage location: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bloem_storage_selected_roots (id, location_id, directory_id, name, logical_path, enabled) VALUES ($1, $2, $3, $4, $5, true)`,
		uuid.New(), locationID, effectiveDir, rootName, root.LogicalPath); err != nil {
		return "", "", fmt.Errorf("add fallback storage selected root: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bloem_library_location_state (folder_id) VALUES ($1) ON CONFLICT (folder_id) DO NOTHING`, root.LibraryID); err != nil {
		return "", "", fmt.Errorf("init library location state: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO bloem_fallback_storage_locations (location_id, library_id, source_key, directory_id, logical_path, path, origin)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		locationID, root.LibraryID, sourceKey, root.DirectoryID, root.LogicalPath, locPath, originAdded); err != nil {
		return "", "", fmt.Errorf("record fallback storage location: %w", err)
	}
	return locPath, "", nil
}

func forgetSettledRetiredNative(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT location_id, library_id, path FROM bloem_fallback_storage_locations WHERE retired_at IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("read retired fallback storage locations: %w", err)
	}
	type retired struct {
		locationID uuid.UUID
		libraryID  int
		path       string
	}
	var list []retired
	for rows.Next() {
		var r retired
		if err := rows.Scan(&r.locationID, &r.libraryID, &r.path); err != nil {
			rows.Close()
			return fmt.Errorf("read retired fallback storage locations: %w", err)
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read retired fallback storage locations: %w", err)
	}
	for _, r := range list {
		var held bool
		lower, upper := pathscope.DescendantRange(r.path)
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM media_files
				WHERE media_folder_id = $1 AND (file_path = $2 OR (file_path ~>=~ $3 AND file_path ~<~ $4)))`,
			r.libraryID, r.path, lower, upper).Scan(&held); err != nil {
			return fmt.Errorf("check files under retired fallback storage location %s: %w", r.path, err)
		}
		if held {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM bloem_fallback_storage_locations WHERE location_id = $1 AND retired_at IS NOT NULL`, r.locationID); err != nil {
			return fmt.Errorf("forget retired fallback storage location %s: %w", r.path, err)
		}
	}
	return nil
}

// nativeRootOverlapsOtherLibraryTx enforces the same per-source selection
// overlap rule as storagesource.RequireNoOverlapTx without creating a package
// cycle back to internal/storagesource.
func nativeRootOverlapsOtherLibraryTx(ctx context.Context, tx pgx.Tx, sourceKey uuid.UUID, folderID int, directoryID, logicalPath string) (bool, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('bloem_storage_selection:' || $1::text, 0))`, sourceKey); err != nil {
		return false, err
	}
	var overlap bool
	err := tx.QueryRow(ctx, `WITH requested AS (
		SELECT CASE WHEN $3 = s.root_entry_id THEN '' ELSE btrim($4, '/') END AS path, s.root_entry_id
		FROM bloem_storage_sources s WHERE s.key = $1)
	SELECT EXISTS(
		SELECT 1 FROM requested q, bloem_storage_selected_roots r
		JOIN library_storage_locations l ON l.id = r.location_id
		CROSS JOIN LATERAL (SELECT btrim(r.logical_path, '/') AS path) other
		WHERE l.source_key = $1 AND l.folder_id <> $2 AND r.enabled
		  AND (q.path = '' OR other.path = '' OR r.directory_id = q.root_entry_id OR r.directory_id = $3
		       OR other.path = q.path OR starts_with(other.path, q.path || '/') OR starts_with(q.path, other.path || '/')))`,
		sourceKey, folderID, directoryID, logicalPath).Scan(&overlap)
	return overlap, err
}
