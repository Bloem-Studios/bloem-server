package bookrequests

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

func bookwarehouseEbookLibraryFixture(t *testing.T, pool *pgxpool.Pool, name string) (int, storagesource.SourceConfig) {
	t.Helper()
	var owner uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT bloem_platform_resource_owner_id()`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	var storageID int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO bloem_storage_installations(plugin_id,version,install_path,owner_id) VALUES($1,'0.5.1','/fixture',$2) RETURNING installation_id`, StorageRequestPluginID, owner).Scan(&storageID); err != nil {
		t.Fatal(err)
	}
	source, err := storagesource.NewRepository(pool).CreateSource(t.Context(), storagesource.SourceConfig{
		OwnerID:               owner,
		InstallationID:        &storageID,
		PluginID:              StorageRequestPluginID,
		ProviderSourceID:      "books-" + name,
		RootEntryID:           "root",
		ConfigurationRevision: 1,
		Enabled:               true,
	})
	if err != nil {
		t.Fatal(err)
	}
	folder, err := catalog.NewFolderRepository(pool).Create(t.Context(), catalog.CreateFolderInput{
		Type: "ebooks",
		Name: name,
		AttachStorage: func(ctx context.Context, tx pgx.Tx, id int) error {
			return nativestorage.NewLibraryLocations(pool).AttachTx(ctx, tx, source.Key, id)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return folder.ID, source
}

func TestStorageBackedBookwarehouseEbookIntegrationLifecycleDB(t *testing.T) {
	s, v, pool := databaseFixture(t)
	admin := v
	admin.Admin = true

	bookSQL(t, pool, `UPDATE request_settings SET requests_enabled=true`)
	bookSQL(t, pool, `INSERT INTO server_settings(key,value) VALUES($1,'true') ON CONFLICT (key) DO UPDATE SET value='true'`, config.EbookRequestsEnabledSettingKey)

	libA, srcA := bookwarehouseEbookLibraryFixture(t, pool, "BW Ebooks A")
	libB, _ := bookwarehouseEbookLibraryFixture(t, pool, "BW Ebooks B")

	// Creating a storage-backed ebook integration auto-binds the single ebook library backed by srcA.
	created, err := s.CreateStorageRequestIntegration(t.Context(), v.OrganizationID, srcA.Key, EbookStorageCapabilityID, "Bookwarehouse Storage Ebooks", map[string]any{})
	if err != nil {
		t.Fatalf("CreateStorageRequestIntegration: %v", err)
	}
	if created.LibraryID != libA {
		t.Fatalf("expected auto-bound library %d, got %d", libA, created.LibraryID)
	}

	// Duplicate for same (org, source, capability) is refused.
	if _, err = s.CreateStorageRequestIntegration(t.Context(), v.OrganizationID, srcA.Key, EbookStorageCapabilityID, "Duplicate", map[string]any{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate, got %v", err)
	}

	// Listing exposes StorageBacked=true and bound library.
	listed, err := s.GetEbookIntegrationLibraries(t.Context(), admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID || !listed[0].StorageBacked || listed[0].LibraryID != libA {
		t.Fatalf("unexpected listed ebook integrations: %+v", listed)
	}

	// Binding to a library backed by a DIFFERENT Bookwarehouse source is refused.
	if _, err = s.SetEbookIntegrationLibrary(t.Context(), admin, created.ID, libB); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid binding to foreign Bookwarehouse source, got %v", err)
	}

	// Unbinding and rebinding to libA succeeds.
	unbound, err := s.SetEbookIntegrationLibrary(t.Context(), admin, created.ID, 0)
	if err != nil || unbound.LibraryID != 0 || !unbound.StorageBacked {
		t.Fatalf("unbind: %+v %v", unbound, err)
	}
	rebound, err := s.SetEbookIntegrationLibrary(t.Context(), admin, created.ID, libA)
	if err != nil || rebound.LibraryID != libA || !rebound.StorageBacked {
		t.Fatalf("rebind: %+v %v", rebound, err)
	}

	// Dispatch uses the storage-backed integration and completes once present in libA.
	var calledWith EbookIntegration
	s.SetEbookFulfillment(ebookRouterFixture{
		fulfill: func(_ context.Context, in DispatchInput) (Receipt, error) {
			calledWith = in.Integration
			return Receipt{ExternalID: "bwh1.synthetic", Status: "queued"}, nil
		},
		recover: func(_ context.Context, _ DispatchInput) (Receipt, error) {
			return Receipt{ExternalID: "bwh1.unknown", Status: "unknown"}, nil
		},
		status: func(_ context.Context, _ DispatchInput, _ Receipt) (ProviderStatus, error) {
			return ProviderStatus{Status: "completed"}, nil
		},
	})

	req := approveEbook(t, s, v, "9780306406157")
	if _, err = s.ReconcileEbooks(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if calledWith.ID != created.ID || !calledWith.StorageBacked || calledWith.StorageSourceKey != srcA.Key || calledWith.InstallationID != created.InstallationID {
		t.Fatalf("unexpected dispatched ebook integration: %+v", calledWith)
	}

	publishEbookCatalogFixture(t, pool, srcA, libA, "ebook-content-1", "9780306406157", "ebooks/book-1.epub")
	dueEbook(t, pool, req.ID)
	completed, err := s.ReconcileEbooks(t.Context(), 10)
	if err != nil || completed != 1 {
		t.Fatalf("expected 1 completed ebook, got %d err=%v", completed, err)
	}
}

func TestStorageBackedBookwarehouseAudiobookIntegrationLifecycleDB(t *testing.T) {
	s, v, pool := databaseFixture(t)
	admin := v
	admin.Admin = true

	bookSQL(t, pool, `UPDATE request_settings SET requests_enabled=true`)

	libA := bookwarehouseAudioLibraryFixture(t, pool, "BW Audio A")
	libB := bookwarehouseAudioLibraryFixture(t, pool, "BW Audio B")

	available, err := AudiobookAcquisitionAvailable(t.Context(), pool, v.OrganizationID)
	if err != nil || available {
		t.Fatalf("expected unavailable before creation, got available=%v err=%v", available, err)
	}

	created, err := s.CreateStorageRequestIntegration(t.Context(), v.OrganizationID, libA.source.Key, AudiobookBookwarehouseCapabilityID, "Bookwarehouse Storage Audio", map[string]any{})
	if err != nil {
		t.Fatalf("CreateStorageRequestIntegration: %v", err)
	}
	if created.LibraryID != libA.folder {
		t.Fatalf("expected auto-bound library %d, got %d", libA.folder, created.LibraryID)
	}

	available, err = AudiobookAcquisitionAvailable(t.Context(), pool, v.OrganizationID)
	if err != nil || !available {
		t.Fatalf("expected available after auto-bound creation, got available=%v err=%v", available, err)
	}

	listed, err := s.ListAudiobookIntegrations(t.Context(), admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID || !listed[0].Bookwarehouse || !listed[0].StorageBacked || !listed[0].Ready || listed[0].LibraryID != libA.folder {
		t.Fatalf("unexpected listed audiobook integrations: %+v", listed)
	}

	// Download roots are rejected; foreign Bookwarehouse source library is rejected.
	if _, err = s.SetAudiobookIntegrationLibrary(t.Context(), admin, created.ID, libA.folder, []string{"/tmp/audio"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for download roots, got %v", err)
	}
	if _, err = s.SetAudiobookIntegrationLibrary(t.Context(), admin, created.ID, libB.folder, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for foreign Bookwarehouse source library, got %v", err)
	}

	// Name update preserves binding and revision increments.
	updated, err := s.UpdateStorageRequestIntegration(t.Context(), v.OrganizationID, created.ID, "Bookwarehouse Audio Renamed", map[string]any{}, created.Revision)
	if err != nil || updated.Name != "Bookwarehouse Audio Renamed" || updated.Revision != created.Revision+1 {
		t.Fatalf("UpdateStorageRequestIntegration: %+v %v", updated, err)
	}

	// Ordinary integration co-exists cleanly alongside the storage-backed one.
	ordinaryID := bookwarehouseAudioIntegration(t, pool)
	listed, err = s.ListAudiobookIntegrations(t.Context(), admin)
	if err != nil || len(listed) != 2 {
		t.Fatalf("expected 2 co-existing integrations (ordinary + storage-backed), got %+v err=%v", listed, err)
	}
	var sawOrdinary, sawStorage bool
	for _, row := range listed {
		if row.ID == ordinaryID && row.Bookwarehouse && !row.StorageBacked {
			sawOrdinary = true
		}
		if row.ID == created.ID && row.Bookwarehouse && row.StorageBacked {
			sawStorage = true
		}
	}
	if !sawOrdinary || !sawStorage {
		t.Fatalf("missing expected integration flags in %+v", listed)
	}
}
