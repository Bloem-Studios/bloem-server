package nativestorage

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

func nativeDomainBegin(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	if pool == nil {
		return nil, nativeDomainError("native_storage_unavailable")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, nativeDomainMap(err)
	}
	if _, err = tx.Exec(ctx, "SET LOCAL lock_timeout='2s'; SET LOCAL statement_timeout='10s'"); err != nil {
		nativeDomainRollback(ctx, tx)
		return nil, nativeDomainMap(err)
	}
	return tx, nil
}
func nativeDomainRollback(ctx context.Context, tx pgx.Tx) {
	if tx == nil {
		return
	}
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(rollbackCtx)
}
func nativeDomainSourceTx(ctx context.Context, tx pgx.Tx, key uuid.UUID) (storagesource.SourceConfig, error) {
	var source storagesource.SourceConfig
	err := tx.QueryRow(ctx, `SELECT key,owner_id,installation_id,plugin_id,provider_source_id,root_entry_id,configuration_revision,enabled
 FROM bloem_storage_sources WHERE key=$1`, key).Scan(&source.Key, &source.OwnerID, &source.InstallationID, &source.PluginID, &source.ProviderSourceID, &source.RootEntryID, &source.ConfigurationRevision, &source.Enabled)
	return source, err
}
func nativeSourceRevision(actual, expected int64) error {
	if actual != expected {
		return &catalog.NativeOnboardingError{Code: "revision_conflict", CurrentSourceRevision: &actual}
	}
	return nil
}
func sourceView(source storagesource.SourceConfig, owner resourcetenancy.Owner, state string, configured bool, installedVersion string) SourceView {
	return SourceView{SourceKey: source.Key, OwnerKind: owner.Kind, OrganizationID: owner.OrganizationID, InstallationID: source.InstallationID,
		PluginID: source.PluginID, InstalledVersion: installedVersion, ProviderSourceID: source.ProviderSourceID, RootEntryID: source.RootEntryID, ConfigurationRevision: source.ConfigurationRevision,
		Enabled: source.Enabled, State: state, Configured: configured, ConnectionSummary: map[string]string{}, Libraries: []SourceLibrary{}}
}

// withConnectionSummary fills the allowlisted, non-secret connection summary of
// an attached source. The stored config is decrypted host-side only; a failed
// read leaves the empty summary rather than failing the whole view. The
// failure is logged with the installation id only: the error and the config
// can carry connection details, so neither is ever written to the log.
func (s *SourceManagement) withConnectionSummary(ctx context.Context, view SourceView) SourceView {
	if view.InstallationID == nil {
		return view
	}
	read := s.readConnectionConfig
	if read == nil {
		if s.registry == nil {
			return view
		}
		read = s.registry.ConnectionConfig
	}
	cfg, err := read(ctx, int(*view.InstallationID))
	if err != nil {
		slog.WarnContext(context.WithoutCancel(ctx), "native storage connection summary unavailable", "component", "nativestorage", "installation_id", *view.InstallationID)
		return view
	}
	view.ConnectionSummary = ConnectionSummary(view.PluginID, cfg)
	return view
}

// connectionSummaryFor attaches the connection summary only for a platform
// actor or a source the platform does not own. An organization administrator
// may read a platform source its organization is entitled to, but that
// source's bucket, prefix, endpoint, region and probe key stay with the
// platform, so the view keeps its empty summary. The proxy of an organization's
// own source is set only by a platform administrator and is not shown to the
// organization either.
func (s *SourceManagement) connectionSummaryFor(ctx context.Context, scope auth.AdminScope, view SourceView) SourceView {
	if scope != auth.AdminScopePlatform && view.OwnerKind == resourcetenancy.OwnerPlatform {
		return view
	}
	view = s.withConnectionSummary(ctx, view)
	if scope != auth.AdminScopePlatform {
		for _, key := range s3ProxySummaryKeys {
			delete(view.ConnectionSummary, key)
		}
	}
	return view
}
func (s *SourceManagement) GetSource(ctx context.Context, actor auth.AdminContextClaims, key uuid.UUID) (SourceView, error) {
	if key == uuid.Nil {
		return SourceView{}, nativeDomainError("invalid_request")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return SourceView{}, err
	}
	defer nativeDomainRollback(ctx, tx)
	view, err := s.sourceViewTx(ctx, tx, actor, key)
	if err != nil {
		return SourceView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	return view, nil
}
func (s *SourceManagement) sourceViewTx(ctx context.Context, tx pgx.Tx, actor auth.AdminContextClaims, key uuid.UUID) (SourceView, error) {
	source, err := nativeDomainSourceTx(ctx, tx, key)
	if err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	if err = resourcetenancy.NewStore(s.pool).RequireNativeManagementTx(ctx, tx, actor, key, nil, source.OwnerID, false); err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	source, err = nativeDomainSourceTx(ctx, tx, key)
	if err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	var owner resourcetenancy.Owner
	err = tx.QueryRow(ctx, "SELECT id,kind,organization_id,revision FROM resource_owners WHERE id=$1", source.OwnerID).Scan(&owner.ID, &owner.Kind, &owner.OrganizationID, &owner.Revision)
	if err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	state := "detached"
	configured := false
	installedVersion := ""
	if source.InstallationID != nil {
		var enabled bool
		err = tx.QueryRow(ctx, "SELECT enabled,version,EXISTS(SELECT 1 FROM bloem_storage_installation_configs WHERE installation_id=$1) FROM bloem_storage_installations WHERE installation_id=$1", *source.InstallationID).Scan(&enabled, &installedVersion, &configured)
		if err != nil {
			return SourceView{}, nativeDomainMap(err)
		}
		state = "attached"
		if !source.Enabled || !enabled {
			state = "disabled"
		}
	}
	view := sourceView(source, owner, state, configured, installedVersion)
	if view.InUse, view.Libraries, err = sourceLibrariesTx(ctx, tx, actor, key); err != nil {
		return SourceView{}, nativeDomainMap(err)
	}
	return s.connectionSummaryFor(ctx, actor.Scope, view), nil
}

// sourceLibrariesTx reports whether any library reads from the source and
// names the ones the actor may see: all of them in platform scope, only the
// actor's organization's own in organization scope.
func sourceLibrariesTx(ctx context.Context, tx pgx.Tx, actor auth.AdminContextClaims, key uuid.UUID) (bool, []SourceLibrary, error) {
	libraries := []SourceLibrary{}
	var inUse bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM library_storage_locations WHERE source_key=$1)", key).Scan(&inUse); err != nil || !inUse {
		return false, libraries, err
	}
	rows, err := tx.Query(ctx, `SELECT f.id, f.name FROM library_storage_locations l
 JOIN media_folders f ON f.id=l.folder_id LEFT JOIN resource_owners o ON o.id=f.owner_id
 WHERE l.source_key=$1 AND ($2::boolean OR (o.kind='organization' AND o.organization_id=$3))
 ORDER BY f.name, f.id LIMIT 100`, key, actor.Scope == auth.AdminScopePlatform, actor.OrganizationID)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var library SourceLibrary
		if err = rows.Scan(&library.ID, &library.Name); err != nil {
			return false, nil, err
		}
		libraries = append(libraries, library)
	}
	return true, libraries, rows.Err()
}

// This predicate is applied in SQL before the keyset LIMIT. Resource locks and
// retained actor checks still run for every projected row before it is returned.
const nativeVisibleSourceSQL = `($1::boolean OR (o.kind='organization' AND o.organization_id=$2) OR
 (o.kind='platform' AND s.installation_id IS NOT NULL AND EXISTS(SELECT 1 FROM organization_entitlements e
 WHERE e.organization_id=$2 AND e.root_owner_id=o.id AND e.root_kind='storage_installation'
 AND e.entitlement_kind='plugin_availability' AND e.storage_installation_id=s.installation_id AND e.status='active')))`

func (s *SourceManagement) ListSources(ctx context.Context, actor auth.AdminContextClaims, after *uuid.UUID, limit int) (SourcePage, error) {
	result := SourcePage{Sources: []SourceView{}}
	limit, err := nativePageLimit(limit)
	if err != nil {
		return result, err
	}
	if after != nil && *after == uuid.Nil {
		return result, nativeDomainError("invalid_request")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return result, err
	}
	defer nativeDomainRollback(ctx, tx)
	if _, err = resourcetenancy.NewStore(s.pool).RequireStorageOwnerTx(ctx, tx, actor, nil); err != nil {
		return result, nativeDomainMap(err)
	}
	rows, err := tx.Query(ctx, `SELECT s.key FROM bloem_storage_sources s JOIN resource_owners o ON o.id=s.owner_id
 WHERE `+nativeVisibleSourceSQL+` AND ($3::uuid IS NULL OR s.key>$3) ORDER BY s.key LIMIT $4`, actor.Scope == auth.AdminScopePlatform, actor.OrganizationID, after, limit+1)
	if err != nil {
		return result, nativeDomainMap(err)
	}
	keys := []uuid.UUID{}
	for rows.Next() {
		var key uuid.UUID
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return result, nativeDomainMap(err)
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, nativeDomainMap(err)
	}
	// Finish the candidate read before resource authorization, which may involve
	// organizations other than the actor's owner and their independent lock order.
	if err = tx.Commit(ctx); err != nil {
		return result, nativeDomainMap(err)
	}
	for i, key := range keys {
		if i == limit {
			previous := keys[i-1]
			result.NextAfter = &previous
			break
		}
		view, e := s.GetSource(ctx, actor, key)
		if e != nil {
			return SourcePage{}, e
		}
		result.Sources = append(result.Sources, view)
	}
	return result, nil
}
