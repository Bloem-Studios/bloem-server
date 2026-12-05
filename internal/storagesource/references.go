package storagesource

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/Silo-Server/silo-server/internal/artworkkey"
	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
)

// FileRef associates a published catalog file with the storage entry it reads
// and, when the provider offers one, the cover entry for its book.
type FileRef struct {
	MediaFileID int
	PersistedRef
	CoverEntryID, CoverRevision string
	// EntrySHA256 digests the listed entry the file was published from, so a
	// re-listing of the same entry can skip republication. Nil when unused.
	EntrySHA256 []byte
}

// AttachFilesTx records the storage entries behind published catalog files in
// the caller's publication transaction. Each file must belong to its
// location's library and carry that entry's catalog location as its path. A
// file keeps its location and entry; only its revision and display path change.
func AttachFilesTx(ctx context.Context, tx pgx.Tx, configurationRevision int64, refs []FileRef) error {
	if len(refs) == 0 {
		return nil
	}
	fileIDs := make([]int, len(refs))
	locationIDs := make([]string, len(refs))
	catalogPaths := make([]string, len(refs))
	scopedCatalogPaths := make([]string, len(refs))
	entries := make([]string, len(refs))
	revisions := make([]string, len(refs))
	paths := make([]string, len(refs))
	coverEntries := make([]*string, len(refs))
	coverRevisions := make([]*string, len(refs))
	digests := make([][]byte, len(refs))
	for i, ref := range refs {
		catalogPath, err := CatalogLocation(ref.LocationID, ref.EntryID)
		scopedPath, scopedErr := ScopedCatalogLocation(ref.LocationID, ref.EntryID)
		if err != nil || scopedErr != nil || ref.MediaFileID <= 0 || !validText(ref.Revision, 4096, true) || !validText(ref.LogicalPath, 65536, false) ||
			(ref.CoverEntryID == "") != (ref.CoverRevision == "") || !validText(ref.CoverEntryID, 1024, false) || !validText(ref.CoverRevision, 4096, false) ||
			(ref.EntrySHA256 != nil && len(ref.EntrySHA256) != sha256.Size) {
			return ErrReferenceConflict
		}
		fileIDs[i], locationIDs[i], catalogPaths[i], scopedCatalogPaths[i] = ref.MediaFileID, ref.LocationID.String(), catalogPath, scopedPath
		entries[i], revisions[i], paths[i], digests[i] = ref.EntryID, ref.Revision, ref.LogicalPath, ref.EntrySHA256
		if ref.CoverEntryID != "" {
			coverEntries[i], coverRevisions[i] = &refs[i].CoverEntryID, &refs[i].CoverRevision
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO bloem_storage_file_refs(media_file_id,location_id,entry_id,revision,logical_path,configuration_revision,cover_entry_id,cover_revision,entry_sha256)
 SELECT t.f, l.id, t.e, t.r, t.p, $7, t.ce, t.cr, t.d
 FROM unnest($1::bigint[],$2::uuid[],$3::text[],$11::text[],$4::text[],$5::text[],$6::text[],$8::text[],$9::text[],$10::bytea[]) AS t(f,l,c,sc,e,r,p,ce,cr,d)
 JOIN media_files f ON f.id = t.f AND (f.file_path = t.c OR f.file_path = t.sc)
 JOIN library_storage_locations l ON l.id = t.l AND l.folder_id = f.media_folder_id
 ON CONFLICT(media_file_id) DO UPDATE SET revision=EXCLUDED.revision,logical_path=EXCLUDED.logical_path,configuration_revision=EXCLUDED.configuration_revision,
  cover_entry_id=EXCLUDED.cover_entry_id,cover_revision=EXCLUDED.cover_revision,entry_sha256=EXCLUDED.entry_sha256
 WHERE bloem_storage_file_refs.location_id=EXCLUDED.location_id AND bloem_storage_file_refs.entry_id=EXCLUDED.entry_id`,
		fileIDs, locationIDs, catalogPaths, entries, revisions, paths, configurationRevision, coverEntries, coverRevisions, digests, scopedCatalogPaths)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(refs) {
		return ErrReferenceConflict
	}
	// Preserve legacy full-source publication. Selected-subdirectory membership
	// is supplied by the scoped discovery publisher, never inferred from paths.
	_, err = tx.Exec(ctx, `INSERT INTO bloem_storage_file_roots(location_id,media_file_id,root_id)
	 SELECT x.location_id,x.media_file_id,r.id FROM bloem_storage_file_refs x
	 JOIN library_storage_locations l ON l.id=x.location_id
	 JOIN bloem_storage_sources s ON s.key=l.source_key
	 JOIN bloem_storage_selected_roots r ON r.location_id=l.id AND r.directory_id=s.root_entry_id AND r.enabled
	 WHERE x.media_file_id=ANY($1)
  AND NOT EXISTS(SELECT 1 FROM bloem_storage_scan_runs run WHERE run.location_id=x.location_id AND run.state='running' AND run.selection_revision=l.selection_revision)
  ON CONFLICT(location_id,media_file_id,root_id) DO NOTHING`, fileIDs)
	if err != nil {
		return err
	}
	return nil
}

// FileReference resolves a catalog file in an already authorized library to
// its storage source and entry. An unavailable source still returns the typed
// reference with ErrSourceUnavailable; callers must never open the catalog
// key as a local path.
func (r *Repository) FileReference(ctx context.Context, fileID, authorizedFolderID int) (SourceConfig, PersistedRef, error) {
	var source SourceConfig
	var ref PersistedRef
	var available bool
	var location string
	if fileID <= 0 || authorizedFolderID <= 0 {
		return source, ref, ErrReferenceConflict
	}
	err := r.pool.QueryRow(ctx, `SELECT s.key,s.owner_id,s.installation_id,s.plugin_id,s.provider_source_id,s.root_entry_id,s.configuration_revision,s.enabled,
 x.location_id,x.entry_id,x.revision,x.logical_path,f.file_path,
 COALESCE(s.enabled AND i.enabled AND i.plugin_id=s.plugin_id AND i.owner_id=s.owner_id,false)
 FROM media_files f
 JOIN bloem_storage_file_refs x ON x.media_file_id=f.id
 JOIN library_storage_locations l ON l.id=x.location_id AND l.folder_id=f.media_folder_id
 JOIN bloem_storage_sources s ON s.key=l.source_key
 JOIN media_folders folder ON folder.id=l.folder_id AND folder.enabled
 LEFT JOIN bloem_storage_installations i ON i.installation_id=s.installation_id
 WHERE f.id=$1 AND f.media_folder_id=$2 AND x.configuration_revision=s.configuration_revision
 AND EXISTS(SELECT 1 FROM bloem_storage_file_roots m
 JOIN bloem_storage_selected_roots root ON root.location_id=m.location_id AND root.id=m.root_id AND root.enabled
 WHERE m.location_id=l.id AND m.media_file_id=f.id AND m.enabled)`, fileID, authorizedFolderID).Scan(&source.Key, &source.OwnerID, &source.InstallationID, &source.PluginID, &source.ProviderSourceID, &source.RootEntryID, &source.ConfigurationRevision, &source.Enabled, &ref.LocationID, &ref.EntryID, &ref.Revision, &ref.LogicalPath, &location, &available)
	if errors.Is(err, pgx.ErrNoRows) {
		return source, ref, ErrReferenceConflict
	}
	if err != nil {
		return source, ref, err
	}
	if !MatchesCatalogLocation(ref.LocationID, ref.EntryID, location) {
		return SourceConfig{}, PersistedRef{}, ErrReferenceConflict
	}
	if !available {
		return source, ref, ErrSourceUnavailable
	}
	return source, ref, nil
}

// CoverReference is a published file of a book, with the cover its source
// offers for the book.
type CoverReference struct {
	MediaFileID, FolderID int
	ContentID, FilePath   string
	Location              Location
	Source                SourceConfig
	// Cover is the provider's cover entry, pinned to its revision.
	Cover PersistedRef
	// File and RootID pin the publication that authorized this cover. They are
	// addressing evidence, not viewer authority.
	File   PersistedRef
	RootID uuid.UUID
}

// CoverReference finds a file of book contentID whose cover has revision, as
// artworkkey.StorageCoverRevision names it. A cover that changed since its URL
// was issued is not found.
func (r *Repository) CoverReference(ctx context.Context, contentID, revision string) (CoverReference, error) {
	return r.coverReference(ctx, contentID, revision, 0, uuid.Nil)
}

// CoverReferences lists every current publication of book contentID whose
// cover has revision, in file/root order. A publication with a malformed
// catalog address or an unavailable source is left out rather than hiding the
// others. Issuers choose one the viewer may read and pin it with
// CoverReferenceForFile; this grants no viewer authority.
func (r *Repository) CoverReferences(ctx context.Context, contentID, revision string) ([]CoverReference, error) {
	var out []CoverReference
	var first error
	err := r.coverPublications(ctx, contentID, revision, 0, uuid.Nil, func(c CoverReference, err error) bool {
		if err == nil {
			out = append(out, c)
		} else if first == nil {
			first = err
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		if first == nil {
			first = ErrReferenceConflict
		}
		return nil, first
	}
	return out, nil
}

// CoverReferenceForFile redeems an exact published file/root, without switching
// to another file when that publication has been revoked.
func (r *Repository) CoverReferenceForFile(ctx context.Context, contentID, revision string, fileID int, rootID uuid.UUID) (CoverReference, error) {
	if fileID <= 0 || rootID == uuid.Nil {
		return CoverReference{}, ErrReferenceConflict
	}
	return r.coverReference(ctx, contentID, revision, fileID, rootID)
}

func (r *Repository) coverReference(ctx context.Context, contentID, revision string, fileID int, rootID uuid.UUID) (CoverReference, error) {
	found := false
	var result CoverReference
	var resultErr error
	err := r.coverPublications(ctx, contentID, revision, fileID, rootID, func(c CoverReference, err error) bool {
		found, result, resultErr = true, c, err
		return false
	})
	if err != nil {
		return CoverReference{}, err
	}
	if !found {
		return CoverReference{}, ErrReferenceConflict
	}
	return result, resultErr
}

// coverPublications visits current publications of contentID whose cover has
// revision, in file/root order, until visit returns false. A candidate whose
// catalog address is malformed or whose source is unavailable is visited as a
// zero reference with its error.
func (r *Repository) coverPublications(ctx context.Context, contentID, revision string, fileID int, rootID uuid.UUID, visit func(CoverReference, error) bool) error {
	rows, err := r.pool.Query(ctx, `SELECT f.id,f.media_folder_id,f.content_id,f.file_path,l.id,l.source_key,l.folder_id,l.selection_revision,
 s.key,s.owner_id,s.installation_id,s.plugin_id,s.provider_source_id,s.root_entry_id,s.configuration_revision,s.enabled,
 x.location_id,x.cover_entry_id,x.cover_revision,x.location_id,x.entry_id,x.revision,x.logical_path,m.root_id,
 COALESCE(s.enabled AND i.enabled AND i.plugin_id=s.plugin_id AND i.owner_id=s.owner_id,false)
 FROM media_files f
 JOIN bloem_storage_file_refs x ON x.media_file_id=f.id
 JOIN library_storage_locations l ON l.id=x.location_id AND l.folder_id=f.media_folder_id
 JOIN bloem_storage_sources s ON s.key=l.source_key
 JOIN media_folders folder ON folder.id=l.folder_id AND folder.enabled
 JOIN bloem_storage_file_roots m ON m.location_id=l.id AND m.media_file_id=f.id AND m.enabled
 JOIN bloem_storage_selected_roots root ON root.location_id=m.location_id AND root.id=m.root_id AND root.enabled
 LEFT JOIN bloem_storage_installations i ON i.installation_id=s.installation_id
 WHERE f.content_id=$1 AND x.cover_entry_id IS NOT NULL AND x.configuration_revision=s.configuration_revision
 AND ($2::bigint=0 OR f.id=$2) AND ($3::uuid='00000000-0000-0000-0000-000000000000' OR m.root_id=$3)
 ORDER BY f.id,m.root_id`, contentID, fileID, rootID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c CoverReference
		var available bool
		if err := rows.Scan(&c.MediaFileID, &c.FolderID, &c.ContentID, &c.FilePath, &c.Location.ID, &c.Location.SourceKey, &c.Location.FolderID, &c.Location.SelectionRevision,
			&c.Source.Key, &c.Source.OwnerID, &c.Source.InstallationID, &c.Source.PluginID, &c.Source.ProviderSourceID, &c.Source.RootEntryID, &c.Source.ConfigurationRevision, &c.Source.Enabled,
			&c.Cover.LocationID, &c.Cover.EntryID, &c.Cover.Revision, &c.File.LocationID, &c.File.EntryID, &c.File.Revision, &c.File.LogicalPath, &c.RootID, &available); err != nil {
			return err
		}
		if artworkkey.StorageCoverRevision(c.Cover.EntryID, c.Cover.Revision) != revision {
			continue
		}
		var candidateErr error
		if !MatchesCatalogLocation(c.File.LocationID, c.File.EntryID, c.FilePath) {
			c, candidateErr = CoverReference{}, ErrReferenceConflict
		} else if !available {
			c, candidateErr = CoverReference{}, ErrSourceUnavailable
		}
		if !visit(c, candidateErr) {
			return nil
		}
	}
	return rows.Err()
}
