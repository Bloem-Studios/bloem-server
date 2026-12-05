package bookrequests

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// StorageRequestIntegration is one row in bloem_storage_request_integrations
// joined with its live native storage installation. It carries no credentials;
// the native storage plugin reads its own Bookwarehouse URL and API key from
// bloem_storage_installation_configs.
type StorageRequestIntegration struct {
	ID               string
	OrganizationID   uuid.UUID
	StorageSourceKey uuid.UUID
	InstallationID   int
	CapabilityID     string
	Name             string
	Enabled          bool
	LibraryID        int
	PluginConfig     map[string]any
	Revision         int64
	BindingRevision  int64
}

// GetStorageRequestIntegration loads one storage-backed request integration
// joined with its live native storage installation.
func (s *Service) GetStorageRequestIntegration(ctx context.Context, id string) (*StorageRequestIntegration, error) {
	if s == nil || s.pool == nil || id == "" {
		return nil, ErrNotFound
	}
	var out StorageRequestIntegration
	var folderID *int
	var rawConfig []byte
	err := s.pool.QueryRow(ctx, `
SELECT bsr.id, bsr.organization_id, bsr.storage_source_key, i.installation_id,
       bsr.capability_id, bsr.name, bsr.enabled, bsr.media_folder_id,
       bsr.plugin_config, bsr.revision, bsr.binding_revision
FROM bloem_storage_request_integrations bsr
JOIN bloem_storage_sources s ON s.key = bsr.storage_source_key AND s.enabled AND s.plugin_id = $2
JOIN bloem_storage_installations i ON i.installation_id = s.installation_id AND i.enabled AND i.protocol_version = 1
WHERE bsr.id = $1`, id, StorageRequestPluginID).Scan(
		&out.ID, &out.OrganizationID, &out.StorageSourceKey, &out.InstallationID,
		&out.CapabilityID, &out.Name, &out.Enabled, &folderID,
		&rawConfig, &out.Revision, &out.BindingRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if folderID != nil {
		out.LibraryID = *folderID
	}
	out.PluginConfig = map[string]any{}
	if len(rawConfig) > 0 {
		if err = json.Unmarshal(rawConfig, &out.PluginConfig); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// CreateStorageRequestIntegration creates a storage-backed request integration
// for (orgID, storageSourceKey, capabilityID). If the source already backs
// exactly one eligible enabled library visible to orgID, that library is
// auto-bound on creation.
func (s *Service) CreateStorageRequestIntegration(ctx context.Context, orgID, sourceKey uuid.UUID, capabilityID, name string, pluginConfig map[string]any) (*StorageRequestIntegration, error) {
	if s == nil || s.pool == nil || orgID == uuid.Nil || sourceKey == uuid.Nil {
		return nil, ErrInvalid
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 500 || !utf8.ValidString(name) {
		return nil, ErrInvalid
	}
	if capabilityID != EbookStorageCapabilityID && capabilityID != AudiobookBookwarehouseCapabilityID {
		return nil, ErrInvalid
	}
	cfg := map[string]any{}
	if pluginConfig != nil {
		cfg = maps.Clone(pluginConfig)
	}
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		return nil, ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var installationID int
	err = tx.QueryRow(ctx, `
SELECT i.installation_id
FROM bloem_storage_sources s
JOIN bloem_storage_installations i ON i.installation_id = s.installation_id AND i.enabled AND i.protocol_version = 1
JOIN resource_owners ro ON ro.id = s.owner_id
JOIN organizations o ON o.id = $1 AND (o.status = 'active' OR (o.is_default AND o.status = 'initializing'))
WHERE s.key = $2 AND s.enabled AND s.plugin_id = $3
  AND ((ro.kind = 'organization' AND ro.organization_id = o.id) OR (ro.kind = 'platform' AND o.is_default))
FOR SHARE OF s, i, ro, o`, orgID, sourceKey, StorageRequestPluginID).Scan(&installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}

	autoFolderID, err := s.autoBindStorageFolder(ctx, tx, orgID, sourceKey, capabilityID)
	if err != nil {
		return nil, err
	}

	id := "bsr_" + uuid.NewString()
	_, err = tx.Exec(ctx, `
INSERT INTO bloem_storage_request_integrations(id, organization_id, storage_source_key, capability_id, name, enabled, media_folder_id, plugin_config)
VALUES($1, $2, $3, $4, $5, true, $6, $7)`,
		id, orgID, sourceKey, capabilityID, name, autoFolderID, rawCfg)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrConflict
		}
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	out := &StorageRequestIntegration{
		ID:               id,
		OrganizationID:   orgID,
		StorageSourceKey: sourceKey,
		InstallationID:   installationID,
		CapabilityID:     capabilityID,
		Name:             name,
		Enabled:          true,
		PluginConfig:     cfg,
		Revision:         1,
		BindingRevision:  1,
	}
	if autoFolderID != nil {
		out.LibraryID = *autoFolderID
	}
	return out, nil
}

// autoBindStorageFolder returns the single eligible enabled library folder ID
// backed by sourceKey when unambiguous, or nil otherwise.
func (s *Service) autoBindStorageFolder(ctx context.Context, tx pgx.Tx, orgID, sourceKey uuid.UUID, capabilityID string) (*int, error) {
	folderTypes := []string{"book", "books", "ebook", "ebooks"}
	if capabilityID == AudiobookBookwarehouseCapabilityID {
		folderTypes = []string{"audiobook", "audiobooks"}
	}
	rows, err := tx.Query(ctx, `
SELECT f.id
FROM media_folders f
JOIN library_storage_locations l ON l.folder_id = f.id AND l.source_key = $2
JOIN resource_owners ro ON ro.id = f.owner_id
WHERE f.enabled AND lower(btrim(f.type)) = ANY($3)
  AND `+audiobookLibraryOwnership+`
ORDER BY f.id
LIMIT 2`, orgID, sourceKey, folderTypes)
	if err != nil {
		return nil, err
	}
	var matchedFolders []int
	for rows.Next() {
		var fid int
		if err = rows.Scan(&fid); err != nil {
			rows.Close()
			return nil, err
		}
		matchedFolders = append(matchedFolders, fid)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(matchedFolders) != 1 {
		return nil, nil
	}
	fid := matchedFolders[0]
	if capabilityID == EbookStorageCapabilityID {
		if _, _, lerr := s.loadEbookLibrary(ctx, tx, orgID, fid); lerr == nil {
			return &fid, nil
		}
		return nil, nil
	}
	if _, lerr := loadAudiobookLibrary(ctx, tx, orgID, fid); lerr == nil {
		return &fid, nil
	}
	return nil, nil
}

// UpdateStorageRequestIntegration updates the name and/or secret-free
// plugin_config of a storage-backed request integration using optimistic
// concurrency on revision.
func (s *Service) UpdateStorageRequestIntegration(ctx context.Context, orgID uuid.UUID, id, name string, pluginConfig map[string]any, expectedRevision int64) (*StorageRequestIntegration, error) {
	if s == nil || s.pool == nil || orgID == uuid.Nil || id == "" || expectedRevision <= 0 {
		return nil, ErrInvalid
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 500 || !utf8.ValidString(name) {
		return nil, ErrInvalid
	}
	cfg := map[string]any{}
	if pluginConfig != nil {
		cfg = maps.Clone(pluginConfig)
	}
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		return nil, ErrInvalid
	}
	var updated int64
	err = s.pool.QueryRow(ctx, `
UPDATE bloem_storage_request_integrations
SET name = $3, plugin_config = $4, revision = revision + 1, updated_at = now()
WHERE id = $1 AND organization_id = $2 AND revision = $5
RETURNING revision`, id, orgID, name, rawCfg, expectedRevision).Scan(&updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return s.GetStorageRequestIntegration(ctx, id)
}
