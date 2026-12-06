package tenancy_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	. "github.com/Silo-Server/silo-server/internal/tenancy"
)

func TestAuthorizeAdminContextNilStoreFailsClosed(t *testing.T) {
	var nilStore *Store
	if _, err := nilStore.AuthorizeAdminContext(context.Background(), 1, "sess", "platform", uuid.Nil); !errors.Is(err, ErrTenantUnavailable) {
		t.Fatalf("nil store error = %v, want ErrTenantUnavailable", err)
	}
	emptyStore := NewStore(nil)
	if _, err := emptyStore.AuthorizeAdminContext(context.Background(), 1, "sess", "platform", uuid.Nil); !errors.Is(err, ErrTenantUnavailable) {
		t.Fatalf("nil pool error = %v, want ErrTenantUnavailable", err)
	}
}

func TestAuthorizeAdminContextSingleQueryPlatformAndOrganization(t *testing.T) {
	store, fixture := newTenancyFixture(t)
	if _, err := store.ActivateInitialOwnership(fixture.ctx, fixture.adminID); err != nil {
		t.Fatalf("ActivateInitialOwnership: %v", err)
	}
	org := fixture.defaultOrganization(t)
	membership, err := store.GetMembership(fixture.ctx, fixture.adminID, org.ID)
	if err != nil {
		t.Fatalf("GetMembership: %v", err)
	}

	const sessionID = "admin-auth-live-session"
	insertAuthSession(t, fixture, sessionID, fixture.adminID, "account", nil, time.Now().Add(time.Hour), nil)

	platformState, err := store.AuthorizeAdminContext(fixture.ctx, fixture.adminID, sessionID, "platform", uuid.Nil)
	if err != nil {
		t.Fatalf("platform AuthorizeAdminContext: %v", err)
	}
	if !platformState.AccountFound || !platformState.AccountEnabled || !platformState.PlatformAdmin ||
		!platformState.SessionActive || platformState.OrganizationFound || platformState.MembershipFound {
		t.Fatalf("platformState = %+v", platformState)
	}

	orgState, err := store.AuthorizeAdminContext(fixture.ctx, fixture.adminID, sessionID, "organization", org.ID)
	if err != nil {
		t.Fatalf("organization AuthorizeAdminContext: %v", err)
	}
	if !orgState.AccountFound || !orgState.AccountEnabled || !orgState.PlatformAdmin || !orgState.SessionActive ||
		!orgState.OrganizationFound || orgState.OrganizationID != org.ID || orgState.OrganizationStatus != OrganizationActive ||
		!orgState.OrganizationDefault || orgState.PolicyRevision != org.PolicyRevision ||
		!orgState.MembershipFound || orgState.MembershipID != membership.ID || orgState.MembershipStatus != MembershipActive ||
		orgState.LegacyRole != "admin" || orgState.SecurityRevision != membership.SecurityRevision {
		t.Fatalf("orgState = %+v", orgState)
	}
}

func TestAuthorizeAdminContextReflectsRevokedExpiredAndImpersonatedSessions(t *testing.T) {
	store, fixture := newTenancyFixture(t)
	revokedAt := time.Now().Add(-time.Minute)
	impersonator := fixture.otherID

	insertAuthSession(t, fixture, "sess-revoked", fixture.adminID, "account", nil, time.Now().Add(time.Hour), &revokedAt)
	insertAuthSession(t, fixture, "sess-expired", fixture.adminID, "account", nil, time.Now().Add(-time.Minute), nil)
	insertAuthSession(t, fixture, "sess-impersonated", fixture.adminID, "account", &impersonator, time.Now().Add(time.Hour), nil)

	for _, sessionID := range []string{"", "sess-missing", "sess-revoked", "sess-expired", "sess-impersonated"} {
		state, err := store.AuthorizeAdminContext(fixture.ctx, fixture.adminID, sessionID, "platform", uuid.Nil)
		if err != nil {
			t.Fatalf("session %q error = %v", sessionID, err)
		}
		if state.SessionActive {
			t.Fatalf("session %q reported active = true, want false", sessionID)
		}
	}

	missing, err := store.AuthorizeAdminContext(fixture.ctx, 999999, "sess-missing", "platform", uuid.Nil)
	if err != nil {
		t.Fatalf("missing account error = %v", err)
	}
	if missing.AccountFound {
		t.Fatalf("missing account = %+v, want AccountFound=false", missing)
	}
}

func insertAuthSession(
	t *testing.T,
	fixture tenancyFixture,
	sessionID string,
	userID int,
	purpose string,
	impersonatorID *int,
	expiresAt time.Time,
	revokedAt *time.Time,
) {
	t.Helper()
	if _, err := fixture.pool.Exec(fixture.ctx, `
		INSERT INTO auth_sessions (id, user_id, purpose, impersonator_user_id, expires_at, revoked_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		sessionID, userID, purpose, impersonatorID, expiresAt, revokedAt); err != nil {
		t.Fatalf("insert auth_session %q: %v", sessionID, err)
	}
}
