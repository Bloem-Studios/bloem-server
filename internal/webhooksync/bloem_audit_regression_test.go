package webhooksync

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/historyimport"
	"github.com/Silo-Server/silo-server/internal/secret"
	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
)

func TestUpdateConnectionRejectsEmptyDefaultProfileID(t *testing.T) {
	svc := &Service{}
	for _, value := range []string{"", "   "} {
		v := value
		_, err := svc.UpdateConnection(t.Context(), 1, "conn-1", UpdateConnectionInput{
			DefaultProfileID: &v,
		})
		if err == nil || !strings.Contains(err.Error(), "default_profile_id") {
			t.Fatalf("UpdateConnection(DefaultProfileID=%q) error = %v, want default_profile_id error", value, err)
		}
	}
}

type failingDefaultUserProvider struct {
	err error
}

func (p failingDefaultUserProvider) ID() string { return ProviderEmby }

func (p failingDefaultUserProvider) ValidateCreateInput(CreateConnectionInput) error { return nil }

func (p failingDefaultUserProvider) DefaultUser(context.Context, *Connection, CreateConnectionInput) (string, string, bool, error) {
	return "", "", false, p.err
}

func (p failingDefaultUserProvider) DiscoverUsers(context.Context, *Connection, []ProfileMapping) ([]DiscoveredUser, bool, error) {
	return nil, false, nil
}

func (p failingDefaultUserProvider) ParseWebhook(context.Context, *Connection, *http.Request) (*CanonicalEvent, error) {
	return nil, nil
}

func TestCreateConnectionCleansUpOrphanOnDefaultUserErrorDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	profileID := uuid.NewString()
	userID, cleanup := bloemSyncProfileFixture(t, pool, profileID, "Primary")
	t.Cleanup(cleanup)

	cipher, err := secret.New([]byte("synthetic-webhook-sync-orphan-test-key"))
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(pool, cipher)
	svc := NewService(repo, historyimport.NewRepository(pool, cipher), pgstore.NewPostgresProvider(pool))
	wantErr := errors.New("default user lookup failed")
	svc.providers[ProviderEmby] = failingDefaultUserProvider{err: wantErr}

	_, err = svc.CreateConnection(ctx, userID, CreateConnectionInput{
		Provider:         ProviderEmby,
		ServerID:         "srv-" + uuid.NewString(),
		ServerName:       "Test Server",
		DefaultProfileID: profileID,
	}, "https://bloem.example.test")
	if !errors.Is(err, wantErr) {
		t.Fatalf("CreateConnection error = %v, want %v", err, wantErr)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM webhook_sync_connections WHERE user_id = $1`, userID).Scan(&count); err != nil {
		t.Fatalf("count webhook_sync_connections error = %v", err)
	}
	if count != 0 {
		t.Fatalf("expected orphaned connection to be deleted, found %d connection(s)", count)
	}
}
