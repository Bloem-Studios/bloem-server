package plugins

import (
	"context"
	"errors"
	"strings"

	publicv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Silo-Server/silo-server/internal/storageplugin"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// NativeStorageRequestSource describes an enabled native storage source whose
// installed manifest declares a request_router.v1 capability and whose runtime
// connection settings match that capability.
type NativeStorageRequestSource struct {
	SourceKey       uuid.UUID
	OwnerID         uuid.UUID
	InstallationID  int
	PluginID        string
	CapabilityID    string
	Content         string
	PreferredFormat string
	SourceName      string
}

// NativeStorageRequestConnection holds host-internal connection attributes read
// from a native storage installation's decrypted "connection" config. Callers
// must never serialize APIKey.
type NativeStorageRequestConnection struct {
	Content         string
	PreferredFormat string
	APIKey          string
	SourceName      string
}

// RequestRouterSourceByInstallation resolves an enabled native storage source
// belonging to installationID so the native storage host can authorize and
// borrow the resident runtime for request_router.v1 RPCs.
func (r *NativeStorageRegistry) RequestRouterSourceByInstallation(ctx context.Context, installationID int) (uuid.UUID, uuid.UUID, error) {
	if r == nil || r.pool == nil || installationID <= 0 {
		return uuid.Nil, uuid.Nil, storagesource.ErrSourceUnavailable
	}
	var key, owner uuid.UUID
	err := r.pool.QueryRow(ctx, `
SELECT s.key, s.owner_id
FROM bloem_storage_sources s
JOIN bloem_storage_installations i ON i.installation_id = s.installation_id
WHERE s.installation_id = $1 AND s.enabled AND i.enabled AND i.protocol_version = 1
ORDER BY s.key
LIMIT 1`, installationID).Scan(&key, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, uuid.Nil, storagesource.ErrSourceUnavailable
	}
	return key, owner, err
}

// RequestRouterConnection reads host-internal Bookwarehouse connection fields
// (content feed, preferred_format, source_name, and api_key for redaction) from
// a native storage installation's decrypted configuration.
func (r *NativeStorageRegistry) RequestRouterConnection(ctx context.Context, installationID int) (NativeStorageRequestConnection, error) {
	conn, err := r.ConnectionConfig(ctx, installationID)
	if err != nil {
		return NativeStorageRequestConnection{}, err
	}
	return parseNativeStorageRequestConnection(conn), nil
}

func parseNativeStorageRequestConnection(conn map[string]any) NativeStorageRequestConnection {
	if conn == nil {
		return NativeStorageRequestConnection{}
	}
	str := func(key string) string {
		v, _ := conn[key].(string)
		return strings.TrimSpace(v)
	}
	content := str("content")
	if content == "" {
		content = "ebooks"
	}
	return NativeStorageRequestConnection{
		Content:         content,
		PreferredFormat: str("preferred_format"),
		APIKey:          str("api_key"),
		SourceName:      str("source_name"),
	}
}

// ListRequestRouterSources lists enabled native storage sources of pluginID
// visible to organizationID whose installed manifest declares request_router.v1
// with capabilityID and whose decrypted connection.content matches capabilityID.
func (r *NativeStorageRegistry) ListRequestRouterSources(ctx context.Context, organizationID uuid.UUID, pluginID, capabilityID string) ([]NativeStorageRequestSource, error) {
	if r == nil || r.pool == nil || organizationID == uuid.Nil || pluginID == "" || capabilityID == "" {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `
SELECT s.key, s.owner_id, i.installation_id, s.plugin_id, a.manifest_json
FROM bloem_storage_sources s
JOIN bloem_storage_installations i ON i.installation_id = s.installation_id AND i.enabled AND i.protocol_version = 1
JOIN bloem_storage_installation_archives a ON a.installation_id = i.installation_id
JOIN resource_owners ro ON ro.id = s.owner_id
JOIN organizations o ON o.id = $1 AND (o.status = 'active' OR (o.is_default AND o.status = 'initializing'))
WHERE s.enabled AND s.plugin_id = $2
  AND ((ro.kind = 'organization' AND ro.organization_id = o.id) OR (ro.kind = 'platform' AND o.is_default))
ORDER BY i.installation_id, s.key`, organizationID, pluginID)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		sourceKey      uuid.UUID
		ownerID        uuid.UUID
		installationID int
		pluginID       string
		manifestJSON   []byte
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.sourceKey, &c.ownerID, &c.installationID, &c.pluginID, &c.manifestJSON); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := make([]NativeStorageRequestSource, 0, len(candidates))
	for _, c := range candidates {
		var manifest publicv1.PluginManifest
		if protojson.Unmarshal(c.manifestJSON, &manifest) != nil {
			continue
		}
		if !storageplugin.ManifestHasRequestRouter(&manifest, capabilityID) {
			continue
		}
		conn, err := r.RequestRouterConnection(ctx, c.installationID)
		if err != nil {
			continue
		}
		if conn.Content != capabilityID {
			continue
		}
		out = append(out, NativeStorageRequestSource{
			SourceKey:       c.sourceKey,
			OwnerID:         c.ownerID,
			InstallationID:  c.installationID,
			PluginID:        c.pluginID,
			CapabilityID:    capabilityID,
			Content:         conn.Content,
			PreferredFormat: conn.PreferredFormat,
			SourceName:      conn.SourceName,
		})
	}
	return out, nil
}
