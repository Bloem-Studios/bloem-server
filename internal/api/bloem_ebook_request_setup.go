package api

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/plugins"
	"github.com/Silo-Server/silo-server/internal/requests"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type bloemEbookSetup struct {
	pool     *pgxpool.Pool
	books    *bookrequests.Service
	requests *requests.Service
	platform auth.PlatformAdminAuthorizer
	// store reads saved connections with decrypted credentials; router runs
	// plugin connection tests. Both stay inside the host.
	store  ebookIntegrationReader
	router requests.RequestRouterProvider
	native *nativestorage.Host
}

func storageInstallationLabel(src plugins.NativeStorageRequestSource) string {
	if name := strings.TrimSpace(src.SourceName); name != "" {
		return name + " (storage)"
	}
	return "Bookwarehouse (storage)"
}

func (s bloemEbookSetup) nativeSources(ctx context.Context, v bookrequests.Viewer) ([]plugins.NativeStorageRequestSource, error) {
	if s.native == nil || s.native.Registry == nil {
		return nil, nil
	}
	return s.native.Registry.ListRequestRouterSources(ctx, v.OrganizationID, bookrequests.StorageRequestPluginID, bookrequests.EbookStorageCapabilityID)
}

func (s bloemEbookSetup) installations(ctx context.Context, v bookrequests.Viewer) ([]handlers.EbookRequestInstallation, error) {
	rows, err := s.pool.Query(ctx, `
 SELECT i.id,c.capability_id FROM plugin_installations i
 JOIN plugin_capabilities c ON c.plugin_installation_id=i.id AND c.capability_type='request_router.v1' AND c.capability_id<>$2
 JOIN resource_owners ro ON ro.id=i.owner_id
 WHERE i.enabled AND i.kind='plugin' AND i.plugin_id='bloem.requests.bookwarehouse'
 AND (ro.kind='platform' OR (ro.kind='organization' AND ro.organization_id=$1))
 ORDER BY i.id,c.capability_id`, v.OrganizationID, bookrequests.AudiobookBookwarehouseCapabilityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []handlers.EbookRequestInstallation{}
	for rows.Next() {
		var i handlers.EbookRequestInstallation
		if err = rows.Scan(&i.ID, &i.CapabilityID); err != nil {
			return nil, err
		}
		i.Name = "Bookwarehouse"
		out = append(out, i)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	nativeSources, err := s.nativeSources(ctx, v)
	if err != nil {
		return nil, err
	}
	for _, src := range nativeSources {
		out = append(out, handlers.EbookRequestInstallation{
			ID:            src.InstallationID,
			Name:          storageInstallationLabel(src),
			CapabilityID:  src.CapabilityID,
			StorageBacked: true,
		})
	}
	return out, nil
}

func (s bloemEbookSetup) List(ctx context.Context, v bookrequests.Viewer) (handlers.EbookRequestSetup, error) {
	integrations, err := s.books.GetEbookIntegrationLibraries(ctx, v)
	if err != nil {
		return handlers.EbookRequestSetup{}, err
	}
	libraries, err := s.books.EbookLibraries(ctx, v)
	if err != nil {
		return handlers.EbookRequestSetup{}, err
	}
	installations, err := s.installations(ctx, v)
	if err != nil {
		return handlers.EbookRequestSetup{}, err
	}
	enabled, err := serversettings.NewServerSettingsRepo(s.pool).Get(ctx, config.EbookRequestsEnabledSettingKey)
	if err != nil {
		return handlers.EbookRequestSetup{}, err
	}
	return handlers.EbookRequestSetup{Available: true, Enabled: enabled == "true", Integrations: integrations, Libraries: libraries, Installations: installations}, nil
}

func (s bloemEbookSetup) SetEnabled(ctx context.Context, v bookrequests.Viewer, enabled bool) error {
	if err := s.requirePlatform(ctx, v); err != nil {
		return err
	}
	return serversettings.NewServerSettingsRepo(s.pool).UpdateAtomicInTransaction(ctx, func(_ map[string]string, tx pgx.Tx) (map[string]string, error) {
		// Recheck durable authority under row locks before the policy write.
		var id int
		err := tx.QueryRow(ctx, `SELECT u.id FROM users u
 JOIN organization_memberships m ON m.account_id=u.id AND m.organization_id=$2 AND m.status='active'
 JOIN organizations o ON o.id=m.organization_id AND o.is_default AND (o.status='active' OR o.status='initializing')
 WHERE u.id=$1 AND u.enabled AND u.role='admin' FOR SHARE OF u,m,o`, v.UserID, v.OrganizationID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, bookrequests.ErrForbidden
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{config.EbookRequestsEnabledSettingKey: strconv.FormatBool(enabled)}, nil
	})
}

func (s bloemEbookSetup) requirePlatform(ctx context.Context, v bookrequests.Viewer) error {
	if s.platform == nil || !v.Admin {
		return bookrequests.ErrForbidden
	}
	allowed, err := s.platform.IsPlatformAdmin(ctx, v.UserID)
	if err != nil {
		return errors.New("ebook request configuration authority unavailable")
	}
	if !allowed {
		return bookrequests.ErrForbidden
	}
	// Library discovery performs the durable default-organization, active
	// membership/account checks even when acquisition is opted out.
	_, err = s.books.EbookLibraries(ctx, v)
	return err
}

func (s bloemEbookSetup) Create(ctx context.Context, v bookrequests.Viewer, in handlers.EbookRequestConnectionInput) (bookrequests.EbookIntegration, error) {
	if err := s.requirePlatform(ctx, v); err != nil {
		return bookrequests.EbookIntegration{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	if in.Name == "" || len(in.Name) > 500 || !utf8.ValidString(in.Name) || in.InstallationID <= 0 {
		return bookrequests.EbookIntegration{}, bookrequests.ErrInvalid
	}
	installations, err := s.installations(ctx, v)
	if err != nil {
		return bookrequests.EbookIntegration{}, err
	}
	index := slices.IndexFunc(installations, func(installation handlers.EbookRequestInstallation) bool {
		return installation.ID == in.InstallationID && installation.CapabilityID == in.CapabilityID
	})
	if index < 0 {
		return bookrequests.EbookIntegration{}, bookrequests.ErrInvalid
	}
	if installations[index].StorageBacked {
		return s.createStorageBacked(ctx, v, in)
	}
	if in.BaseURL == "" || len(in.BaseURL) > 4096 || in.APIKey == "" || len(in.APIKey) > 8192 {
		return bookrequests.EbookIntegration{}, bookrequests.ErrInvalid
	}
	connection, err := s.requests.CreateIntegration(ctx, requests.Viewer{UserID: v.UserID, IsAdmin: true}, requests.Integration{Name: in.Name, Enabled: true, BaseURL: in.BaseURL, APIKeyRef: in.APIKey, InstallationID: &in.InstallationID, CapabilityID: in.CapabilityID, SupportedMediaTypes: []string{"book"}, PluginConfig: map[string]any{"preferred_format": "epub", "allow_http": in.AllowHTTP}})
	if err != nil {
		if errors.Is(err, requests.ErrForbidden) {
			return bookrequests.EbookIntegration{}, bookrequests.ErrForbidden
		}
		return bookrequests.EbookIntegration{}, errors.New("ebook fulfillment connection could not be created")
	}
	return bookrequests.EbookIntegration{ID: connection.ID, Name: connection.Name}, nil
}

func (s bloemEbookSetup) SetLibrary(ctx context.Context, v bookrequests.Viewer, id string, libraryID int) (bookrequests.EbookIntegration, error) {
	if err := s.requirePlatform(ctx, v); err != nil {
		return bookrequests.EbookIntegration{}, err
	}
	return s.books.SetEbookIntegrationLibrary(ctx, v, id, libraryID)
}

func (s bloemEbookSetup) createStorageBacked(ctx context.Context, v bookrequests.Viewer, in handlers.EbookRequestConnectionInput) (bookrequests.EbookIntegration, error) {
	nativeSources, err := s.nativeSources(ctx, v)
	if err != nil {
		return bookrequests.EbookIntegration{}, err
	}
	srcIdx := slices.IndexFunc(nativeSources, func(src plugins.NativeStorageRequestSource) bool {
		return src.InstallationID == in.InstallationID && src.CapabilityID == in.CapabilityID
	})
	if srcIdx < 0 {
		return bookrequests.EbookIntegration{}, bookrequests.ErrInvalid
	}
	created, err := s.books.CreateStorageRequestIntegration(ctx, v.OrganizationID, nativeSources[srcIdx].SourceKey, in.CapabilityID, in.Name, map[string]any{})
	if err != nil {
		if errors.Is(err, bookrequests.ErrConflict) || errors.Is(err, bookrequests.ErrInvalid) {
			return bookrequests.EbookIntegration{}, err
		}
		return bookrequests.EbookIntegration{}, errors.New("ebook fulfillment connection could not be created")
	}
	return bookrequests.EbookIntegration{ID: created.ID, Name: created.Name, LibraryID: created.LibraryID, StorageBacked: true}, nil
}

func (s bloemEbookSetup) testStorageBacked(ctx context.Context, integration bookrequests.EbookIntegration) (handlers.RequestIntegrationTestResult, error) {
	stored, err := s.books.GetStorageRequestIntegration(ctx, integration.ID)
	if errors.Is(err, bookrequests.ErrNotFound) {
		return handlers.RequestIntegrationTestResult{}, bookrequests.ErrNotFound
	}
	if err != nil || stored == nil {
		return handlers.RequestIntegrationTestResult{}, errors.New("ebook fulfillment connection unavailable")
	}
	if stored.InstallationID != integration.InstallationID || stored.CapabilityID != integration.CapabilityID {
		return handlers.RequestIntegrationTestResult{}, bookrequests.ErrConflict
	}
	var secrets []string
	if s.native != nil && s.native.Registry != nil {
		if conn, err := s.native.Registry.RequestRouterConnection(ctx, stored.InstallationID); err == nil && conn.APIKey != "" {
			secrets = append(secrets, conn.APIKey)
		}
	}
	instID := stored.InstallationID
	return checkRequestConnection(ctx, s.router, requests.Integration{ID: stored.ID, InstallationID: &instID, CapabilityID: stored.CapabilityID, PluginConfig: stored.PluginConfig}, secrets)
}

// Test runs the Bookwarehouse plugin's connection test against a saved
// connection that this organization's ebook lane can use.
func (s bloemEbookSetup) Test(ctx context.Context, v bookrequests.Viewer, id string) (handlers.RequestIntegrationTestResult, error) {
	if err := s.requirePlatform(ctx, v); err != nil {
		return handlers.RequestIntegrationTestResult{}, err
	}
	integrations, err := s.books.GetEbookIntegrationLibraries(ctx, v)
	if err != nil {
		return handlers.RequestIntegrationTestResult{}, err
	}
	index := slices.IndexFunc(integrations, func(row bookrequests.EbookIntegration) bool { return row.ID == id })
	if index < 0 {
		return handlers.RequestIntegrationTestResult{}, bookrequests.ErrNotFound
	}
	if integrations[index].StorageBacked {
		return s.testStorageBacked(ctx, integrations[index])
	}
	if s.store == nil {
		return handlers.RequestIntegrationTestResult{}, errors.New("ebook fulfillment connections unavailable")
	}
	stored, err := s.store.GetIntegration(ctx, id)
	if errors.Is(err, requests.ErrNotFound) {
		return handlers.RequestIntegrationTestResult{}, bookrequests.ErrNotFound
	}
	if err != nil || stored == nil {
		return handlers.RequestIntegrationTestResult{}, errors.New("ebook fulfillment connection unavailable")
	}
	if stored.InstallationID == nil || *stored.InstallationID != integrations[index].InstallationID || stored.CapabilityID != integrations[index].CapabilityID {
		return handlers.RequestIntegrationTestResult{}, bookrequests.ErrConflict
	}
	return checkRequestConnection(ctx, s.router, *stored, []string{stored.APIKeyRef})
}

// ResolvePlatformViewer binds only ebook setup to the deployment's default
// organization. Initializing organizations qualify only while Silo switching is
// enabled.
func (s bloemEbookSetup) ResolvePlatformViewer(ctx context.Context, accountID int) (bookrequests.Viewer, error) {
	tenant, err := tenancy.NewResolver(tenancy.NewStore(s.pool)).Resolve(ctx, accountID, nil, true)
	if err != nil {
		return bookrequests.Viewer{}, bookrequests.ErrForbidden
	}
	if !tenant.OrganizationDefault || tenant.AccountID != accountID || tenant.MembershipStatus != tenancy.MembershipActive {
		return bookrequests.Viewer{}, bookrequests.ErrForbidden
	}
	if tenant.OrganizationStatus == tenancy.OrganizationInitializing {
		switchable, err := tenancy.SiloSwitchingEnabled(ctx, s.pool)
		if err != nil {
			return bookrequests.Viewer{}, err
		}
		if !switchable {
			return bookrequests.Viewer{}, bookrequests.ErrForbidden
		}
	} else if tenant.OrganizationStatus != tenancy.OrganizationActive {
		return bookrequests.Viewer{}, bookrequests.ErrForbidden
	}
	viewer := bookrequests.Viewer{UserID: accountID, OrganizationID: tenant.OrganizationID, Admin: true}
	if err := s.requirePlatform(ctx, viewer); err != nil {
		return bookrequests.Viewer{}, err
	}
	return viewer, nil
}
