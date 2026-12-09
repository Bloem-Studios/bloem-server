package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/adultbridge"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/permissioncatalog"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

const testAdultBridgeSecret = "super-secret-adult-bridge-test-key-0123456789" //nolint:gosec // test fixture secret

type fakeAdultBridgeStore struct {
	mu          sync.Mutex
	orgs        map[uuid.UUID]adultbridge.OrganizationEntitlement
	profiles    map[string]adultbridge.ProfileAccess
	knownOrgs   map[uuid.UUID]bool
	failGetOrg  error
	failGetProf error
	failUpsert  error
	failBump    error
}

func newFakeAdultBridgeStore(orgID uuid.UUID) *fakeAdultBridgeStore {
	return &fakeAdultBridgeStore{
		orgs:      map[uuid.UUID]adultbridge.OrganizationEntitlement{},
		profiles:  map[string]adultbridge.ProfileAccess{},
		knownOrgs: map[uuid.UUID]bool{orgID: true},
	}
}

func profileStoreKey(userID int, profileID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(profileID)).String() + ":" + string(rune(userID))
}

func (s *fakeAdultBridgeStore) GetOrganizationEntitlement(_ context.Context, orgID uuid.UUID) (adultbridge.OrganizationEntitlement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failGetOrg != nil {
		return adultbridge.OrganizationEntitlement{}, s.failGetOrg
	}
	if ent, ok := s.orgs[orgID]; ok {
		return ent, nil
	}
	return adultbridge.OrganizationEntitlement{OrganizationID: orgID, Enabled: false}, nil
}

func (s *fakeAdultBridgeStore) SetOrganizationEntitlement(_ context.Context, orgID uuid.UUID, enabled bool, updatedByUserID int) (adultbridge.OrganizationEntitlement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownOrgs[orgID] {
		return adultbridge.OrganizationEntitlement{}, adultbridge.ErrOrganizationNotFound
	}
	var actor *int
	if updatedByUserID > 0 {
		v := updatedByUserID
		actor = &v
	}
	ent := adultbridge.OrganizationEntitlement{
		OrganizationID:  orgID,
		Enabled:         enabled,
		UpdatedByUserID: actor,
		UpdatedAt:       time.Now().UTC(),
	}
	s.orgs[orgID] = ent
	return ent, nil
}

func (s *fakeAdultBridgeStore) GetProfileAccess(_ context.Context, userID int, profileID string) (adultbridge.ProfileAccess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failGetProf != nil {
		return adultbridge.ProfileAccess{}, s.failGetProf
	}
	if acc, ok := s.profiles[profileStoreKey(userID, profileID)]; ok {
		return acc, nil
	}
	return adultbridge.ProfileAccess{UserID: userID, ProfileID: profileID, OptedIn: false}, nil
}

func (s *fakeAdultBridgeStore) UpsertProfileAccess(_ context.Context, userID int, profileID string, optedIn bool, confirmAge bool) (adultbridge.ProfileAccess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failUpsert != nil {
		return adultbridge.ProfileAccess{}, s.failUpsert
	}
	key := profileStoreKey(userID, profileID)
	now := time.Now().UTC()
	existing, exists := s.profiles[key]
	if !exists {
		acc := adultbridge.ProfileAccess{
			UserID:      userID,
			ProfileID:   profileID,
			OptedIn:     optedIn,
			UnlockedRev: 1,
			UpdatedAt:   now,
		}
		if confirmAge {
			acc.AgeConfirmedAt = &now
		}
		s.profiles[key] = acc
		return acc, nil
	}
	existing.OptedIn = optedIn
	if confirmAge && existing.AgeConfirmedAt == nil {
		existing.AgeConfirmedAt = &now
	}
	if !optedIn {
		existing.UnlockedRev++
	}
	existing.UpdatedAt = now
	s.profiles[key] = existing
	return existing, nil
}

func (s *fakeAdultBridgeStore) BumpProfileUnlockedRev(_ context.Context, userID int, profileID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failBump != nil {
		return 0, s.failBump
	}
	key := profileStoreKey(userID, profileID)
	existing, exists := s.profiles[key]
	if !exists {
		s.profiles[key] = adultbridge.ProfileAccess{
			UserID:      userID,
			ProfileID:   profileID,
			OptedIn:     false,
			UnlockedRev: 2,
			UpdatedAt:   time.Now().UTC(),
		}
		return 2, nil
	}
	existing.UnlockedRev++
	existing.UpdatedAt = time.Now().UTC()
	s.profiles[key] = existing
	return existing.UnlockedRev, nil
}

func (s *fakeAdultBridgeStore) OrganizationExists(_ context.Context, orgID uuid.UUID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.knownOrgs[orgID], nil
}

type fakeAdultFixture struct {
	orgID         uuid.UUID
	user          *models.User
	profile       *userstore.Profile
	policy        access.EffectiveUserPolicy
	policyErr     error
	tenantErr     error
	expectedPIN   string
	store         *fakeAdultBridgeStore
	profileTokens *access.ProfileTokenService
	handler       *BloemAdultBridgeHandler
}

func newFakeAdultFixture(t *testing.T) *fakeAdultFixture {
	t.Helper()
	orgID := uuid.New()
	store := newFakeAdultBridgeStore(orgID)
	_, _ = store.SetOrganizationEntitlement(context.Background(), orgID, true, 1)

	f := &fakeAdultFixture{
		orgID: orgID,
		user: &models.User{
			ID:          7,
			Username:    "alice",
			Role:        models.RoleUser,
			Enabled:     true,
			Permissions: []string{permissioncatalog.AccessAdult},
		},
		profile: &userstore.Profile{
			ID:             "prof-adult",
			Name:           "Alice",
			PINHash:        "hashed-pin",
			PINRevision:    3,
			OrganizationID: orgID.String(),
		},
		policy: access.EffectiveUserPolicy{
			PlaybackAllowed: true,
			Permissions:     []string{permissioncatalog.AccessAdult},
		},
		expectedPIN:   "4242",
		store:         store,
		profileTokens: access.NewProfileTokenService("profile-token-test-secret", time.Hour),
	}
	f.rebuildHandler(adultbridge.Config{
		InternalURL:  "http://127.0.0.1:9444",
		PublicOrigin: "https://adult.example.test",
		BridgeSecret: testAdultBridgeSecret,
		TicketTTL:    30 * time.Second,
	})
	return f
}

func (f *fakeAdultFixture) rebuildHandler(cfg adultbridge.Config) {
	f.handler = NewBloemAdultBridgeHandler(BloemAdultBridgeDeps{
		Config:        cfg,
		Store:         f.store,
		Users:         f,
		Profiles:      f,
		Policy:        f,
		ProfileTokens: f.profileTokens,
		PINVerifier:   f,
		Organizations: f.store,
		Tenants:       f,
	})
}

func (f *fakeAdultFixture) ResolveProfile(_ context.Context, accountID int, organizationID uuid.UUID) (tenancy.Context, error) {
	if f.tenantErr != nil {
		return tenancy.Context{}, f.tenantErr
	}
	return tenancy.Context{AccountID: accountID, OrganizationID: organizationID, OrganizationStatus: tenancy.OrganizationActive, MembershipStatus: tenancy.MembershipActive}, nil
}

func (f *fakeAdultFixture) GetByID(_ context.Context, id int) (*models.User, error) {
	if f.user != nil && f.user.ID == id {
		return f.user, nil
	}
	return nil, nil
}

func (f *fakeAdultFixture) GetProfile(_ context.Context, userID int, profileID string) (*userstore.Profile, error) {
	if f.profile != nil && f.user != nil && f.user.ID == userID && f.profile.ID == profileID {
		return f.profile, nil
	}
	return nil, nil
}

func (f *fakeAdultFixture) ResolvePolicy(_ context.Context, _ *models.User, _ string, _ uuid.UUID) (access.EffectiveUserPolicy, error) {
	return f.policy, f.policyErr
}

func (f *fakeAdultFixture) VerifyPIN(_ context.Context, _ int, _ *userstore.Profile, pin string) (bool, error) {
	return pin == f.expectedPIN, nil
}

func (f *fakeAdultFixture) interactiveRequest(method, target, body string, verifiedScope bool) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	claims := &auth.Claims{
		UserID:    f.user.ID,
		Role:      f.user.Role,
		SessionID: "sess-1",
		TokenType: auth.TokenTypeAccess,
	}
	ctx := apimw.SetClaims(req.Context(), claims)
	ctx = apimw.SetProfileID(ctx, f.profile.ID)
	ctx = tenancy.WithContext(ctx, tenancy.Context{
		AccountID:          f.user.ID,
		OrganizationID:     f.orgID,
		OrganizationStatus: tenancy.OrganizationActive,
		MembershipID:       uuid.New(),
		MembershipStatus:   tenancy.MembershipActive,
		PolicyRevision:     1,
		SecurityRevision:   1,
	})
	if verifiedScope {
		ctx = access.SetScope(ctx, access.Scope{
			UserID:             f.user.ID,
			ProfileID:          f.profile.ID,
			ProfilePINRevision: f.profile.PINRevision,
			ProfileVerified:    true,
		})
	}
	return req.WithContext(ctx)
}

func (f *fakeAdultFixture) mintProfileToken(t *testing.T) string {
	t.Helper()
	tok, _, err := f.profileTokens.Mint(access.ProfileTokenClaims{
		UserID:      f.user.ID,
		SessionID:   "sess-1",
		ProfileID:   f.profile.ID,
		PINRevision: f.profile.PINRevision,
	})
	if err != nil {
		t.Fatalf("mint profile token: %v", err)
	}
	return tok
}

func TestBloemAdultBridgeCapabilityTiersAndNoSecretLeak(t *testing.T) {
	f := newFakeAdultFixture(t)

	// Unauthenticated request returns 401.
	rec := httptest.NewRecorder()
	f.handler.HandleCapability(rec, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/adult/capability", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	// Platform disabled: must not leak internal URL, public origin, or secret.
	f.rebuildHandler(adultbridge.Config{})
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, false, false, adultbridge.DenyPlatformDisabled)
	if strings.Contains(rec.Body.String(), "127.0.0.1") || strings.Contains(rec.Body.String(), testAdultBridgeSecret) {
		t.Fatalf("capability leaked internal config: %s", rec.Body.String())
	}

	// Re-enable platform and test tier order.
	f.rebuildHandler(adultbridge.Config{
		InternalURL:  "http://127.0.0.1:9444",
		PublicOrigin: "https://adult.example.test",
		BridgeSecret: testAdultBridgeSecret,
	})
	_, _ = f.store.SetOrganizationEntitlement(context.Background(), f.orgID, false, 1)
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, false, false, adultbridge.DenyOrganizationNotEntitled)

	_, _ = f.store.SetOrganizationEntitlement(context.Background(), f.orgID, true, 1)
	f.policy.PreviewOnly = true
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, false, false, adultbridge.DenyPreviewForbidden)

	f.policy.PreviewOnly = false
	f.policy.Permissions = nil
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, false, false, adultbridge.DenyPermissionDenied)

	f.policy.Permissions = []string{permissioncatalog.AccessAdult}
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, true, false, adultbridge.DenyProfileNotOptedIn)

	_, _ = f.store.UpsertProfileAccess(context.Background(), f.user.ID, f.profile.ID, true, true)
	rec = httptest.NewRecorder()
	f.handler.HandleCapability(rec, f.interactiveRequest(http.MethodGet, "/api/bloem/v2/adult/capability", "", false))
	assertCapability(t, rec, true, true, "")
	if strings.Contains(rec.Body.String(), "adult.example.test") || strings.Contains(rec.Body.String(), "9444") {
		t.Fatalf("capability response leaked URLs: %s", rec.Body.String())
	}
}

func TestBloemAdultBridgeUpdateProfileAccessOptInAndOptOut(t *testing.T) {
	f := newFakeAdultFixture(t)

	// Opt-in without PIN verification must fail closed.
	rec := httptest.NewRecorder()
	f.handler.HandleUpdateProfileAccess(rec, f.interactiveRequest(http.MethodPut, "/api/bloem/v2/adult/profile-access", `{"opted_in":true,"confirm_age":true}`, false))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unverified opt-in status = %d, want 403", rec.Code)
	}

	// Opt-in without age confirmation must fail closed.
	rec = httptest.NewRecorder()
	f.handler.HandleUpdateProfileAccess(rec, f.interactiveRequest(http.MethodPut, "/api/bloem/v2/adult/profile-access", `{"opted_in":true}`, true))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), adultbridge.DenyAgeConfirmationRequired) {
		t.Fatalf("missing age confirmation: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Child profile cannot opt in.
	f.profile.IsChild = true
	rec = httptest.NewRecorder()
	f.handler.HandleUpdateProfileAccess(rec, f.interactiveRequest(http.MethodPut, "/api/bloem/v2/adult/profile-access", `{"opted_in":true,"confirm_age":true}`, true))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), adultbridge.DenyChildProfileForbidden) {
		t.Fatalf("child profile opt-in: status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.profile.IsChild = false

	// Valid opt-in succeeds with unlocked_rev=1.
	rec = httptest.NewRecorder()
	f.handler.HandleUpdateProfileAccess(rec, f.interactiveRequest(http.MethodPut, "/api/bloem/v2/adult/profile-access", `{"opted_in":true,"confirm_age":true}`, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid opt-in status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp BloemAdultProfileAccessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OptedIn || !resp.AgeConfirmed || resp.UnlockedRev != 1 {
		t.Fatalf("opt-in response = %+v", resp)
	}

	// Opt-out succeeds and bumps unlocked_rev to 2.
	rec = httptest.NewRecorder()
	f.handler.HandleUpdateProfileAccess(rec, f.interactiveRequest(http.MethodPut, "/api/bloem/v2/adult/profile-access", `{"opted_in":false}`, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("opt-out status = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.OptedIn || resp.UnlockedRev != 2 {
		t.Fatalf("opt-out response = %+v, want opted_in=false unlocked_rev=2", resp)
	}
}

func TestBloemAdultBridgeLaunchRejectsNonInteractiveAndRestrictedProfiles(t *testing.T) {
	f := newFakeAdultFixture(t)
	_, _ = f.store.UpsertProfileAccess(context.Background(), f.user.ID, f.profile.ID, true, true)
	impersonator := 1

	nonInteractiveCases := []struct {
		name   string
		claims *auth.Claims
	}{
		{"api key", &auth.Claims{UserID: f.user.ID, TokenType: auth.TokenTypeAPIKey, APIKeyID: 9}},
		{"impersonated", &auth.Claims{UserID: f.user.ID, SessionID: "s1", TokenType: auth.TokenTypeAccess, ImpersonatorUserID: &impersonator}},
		{"remote playback", &auth.Claims{UserID: f.user.ID, SessionID: "s1", TokenType: auth.TokenTypeAccess, SessionPurpose: models.SessionPurposeRemotePlayback}},
	}
	for _, tc := range nonInteractiveCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/launch", strings.NewReader(`{"pin":"4242"}`))
			ctx := apimw.SetClaims(req.Context(), tc.claims)
			ctx = apimw.SetProfileID(ctx, f.profile.ID)
			rec := httptest.NewRecorder()
			f.handler.HandleLaunch(rec, req.WithContext(ctx))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s status = %d, want 403", tc.name, rec.Code)
			}
		})
	}

	// Maturity-capped profile rejected.
	f.profile.MaxContentRating = "PG-13"
	rec := httptest.NewRecorder()
	f.handler.HandleLaunch(rec, f.interactiveRequest(http.MethodPost, "/api/bloem/v2/adult/launch", `{"pin":"4242"}`, true))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), adultbridge.DenyMaturityLimitActive) {
		t.Fatalf("maturity cap launch: status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.profile.MaxContentRating = ""

	// Wrong PIN in body is rejected even when a valid X-Profile-Token is also present.
	req := f.interactiveRequest(http.MethodPost, "/api/bloem/v2/adult/launch", `{"pin":"0000"}`, true)
	req.Header.Set("X-Profile-Token", f.mintProfileToken(t))
	rec = httptest.NewRecorder()
	f.handler.HandleLaunch(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), adultbridge.DenyPINVerificationRequired) {
		t.Fatalf("wrong PIN launch: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestBloemAdultBridgeLaunchAndSingleUseExchange(t *testing.T) {
	f := newFakeAdultFixture(t)
	_, _ = f.store.UpsertProfileAccess(context.Background(), f.user.ID, f.profile.ID, true, true)

	// Launch with interactive PIN in body.
	rec := httptest.NewRecorder()
	f.handler.HandleLaunch(rec, f.interactiveRequest(http.MethodPost, "/api/bloem/v2/adult/launch", `{"pin":"4242"}`, false))
	if rec.Code != http.StatusOK {
		t.Fatalf("launch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want private, no-store", got)
	}
	var launchResp BloemAdultLaunchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &launchResp); err != nil {
		t.Fatal(err)
	}
	const prefix = "https://adult.example.test/sso#ticket="
	if !strings.HasPrefix(launchResp.LaunchURL, prefix) {
		t.Fatalf("launch_url = %q, want prefix %q", launchResp.LaunchURL, prefix)
	}
	ticket := strings.TrimPrefix(launchResp.LaunchURL, prefix)

	// Missing bridge secret rejected.
	exReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/exchange", strings.NewReader(`{"ticket":"`+ticket+`"}`))
	exRec := httptest.NewRecorder()
	f.handler.HandleInternalExchange(exRec, exReq)
	if exRec.Code != http.StatusUnauthorized {
		t.Fatalf("exchange without secret status = %d, want 401", exRec.Code)
	}

	// Valid bridge secret exchanges ticket once.
	exReq = httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/exchange", strings.NewReader(`{"ticket":"`+ticket+`"}`))
	exReq.Header.Set(headerAdultBridgeSecret, testAdultBridgeSecret)
	exRec = httptest.NewRecorder()
	f.handler.HandleInternalExchange(exRec, exReq)
	if exRec.Code != http.StatusOK {
		t.Fatalf("exchange status = %d body=%s", exRec.Code, exRec.Body.String())
	}
	var exResp BloemAdultInternalExchangeResponse
	if err := json.Unmarshal(exRec.Body.Bytes(), &exResp); err != nil {
		t.Fatal(err)
	}
	if exResp.OrganizationID != f.orgID.String() || exResp.UserID != f.user.ID || exResp.ProfileID != f.profile.ID || exResp.UnlockedRev != 1 {
		t.Fatalf("exchange payload = %+v", exResp)
	}

	// Replaying the same ticket fails.
	replayReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/exchange", strings.NewReader(`{"ticket":"`+ticket+`"}`))
	replayReq.Header.Set(headerAdultBridgeSecret, testAdultBridgeSecret)
	replayRec := httptest.NewRecorder()
	f.handler.HandleInternalExchange(replayRec, replayReq)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replay exchange status = %d, want 401", replayRec.Code)
	}
}

// A ticket minted before the organization was suspended must not exchange
// after it.
func TestBloemAdultBridgeExchangeRefusesSuspendedOrganization(t *testing.T) {
	f := newFakeAdultFixture(t)
	_, _ = f.store.UpsertProfileAccess(context.Background(), f.user.ID, f.profile.ID, true, true)
	rec := httptest.NewRecorder()
	f.handler.HandleLaunch(rec, f.interactiveRequest(http.MethodPost, "/api/bloem/v2/adult/launch", `{"pin":"4242"}`, false))
	if rec.Code != http.StatusOK {
		t.Fatalf("launch status = %d body=%s", rec.Code, rec.Body.String())
	}
	var launchResp BloemAdultLaunchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &launchResp); err != nil {
		t.Fatal(err)
	}
	ticket := strings.TrimPrefix(launchResp.LaunchURL, "https://adult.example.test/sso#ticket=")

	f.tenantErr = tenancy.ErrTenantSuspended
	exReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/exchange", strings.NewReader(`{"ticket":"`+ticket+`"}`))
	exReq.Header.Set(headerAdultBridgeSecret, testAdultBridgeSecret)
	exRec := httptest.NewRecorder()
	f.handler.HandleInternalExchange(exRec, exReq)
	if exRec.Code != http.StatusForbidden {
		t.Fatalf("exchange for suspended organization status = %d body=%s, want 403", exRec.Code, exRec.Body.String())
	}
}

func TestBloemAdultBridgeInternalIntrospectAndRevoke(t *testing.T) {
	f := newFakeAdultFixture(t)
	_, _ = f.store.UpsertProfileAccess(context.Background(), f.user.ID, f.profile.ID, true, true)

	introspect := func(rev int64) BloemAdultInternalIntrospectResponse {
		body, _ := json.Marshal(BloemAdultInternalIntrospectRequest{
			OrganizationID: f.orgID.String(),
			UserID:         f.user.ID,
			ProfileID:      f.profile.ID,
			UnlockedRev:    rev,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/introspect", bytes.NewReader(body))
		req.Header.Set(headerAdultBridgeSecret, testAdultBridgeSecret)
		rec := httptest.NewRecorder()
		f.handler.HandleInternalIntrospect(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("introspect status = %d body=%s", rec.Code, rec.Body.String())
		}
		var out BloemAdultInternalIntrospectResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := introspect(1); !got.Active || got.Reason != "" {
		t.Fatalf("active introspect = %+v, want active=true", got)
	}

	// Revoke bumps unlocked_rev -> rev 1 is immediately rejected.
	revReq := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/adult/internal/revoke", strings.NewReader(`{"user_id":7,"profile_id":"prof-adult"}`))
	revReq.Header.Set(headerAdultBridgeSecret, testAdultBridgeSecret)
	revRec := httptest.NewRecorder()
	f.handler.HandleInternalRevoke(revRec, revReq)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d body=%s", revRec.Code, revRec.Body.String())
	}
	var revResp BloemAdultInternalRevokeResponse
	if err := json.Unmarshal(revRec.Body.Bytes(), &revResp); err != nil || !revResp.Revoked || revResp.UnlockedRev != 2 {
		t.Fatalf("revoke response = %+v, err=%v", revResp, err)
	}
	if got := introspect(1); got.Active || got.Reason != adultReasonRevoked {
		t.Fatalf("revoked introspect = %+v, want active=false reason=%s", got, adultReasonRevoked)
	}
	if got := introspect(2); !got.Active {
		t.Fatalf("new rev introspect = %+v, want active=true", got)
	}

	// A suspended organization or membership ends the live session, as it
	// ends every other request.
	for _, standing := range []error{tenancy.ErrTenantSuspended, tenancy.ErrTenantNotFoundOrHidden, tenancy.ErrTenantUnavailable} {
		f.tenantErr = standing
		if got := introspect(2); got.Active || got.Reason != adultReasonOrgMismatch {
			t.Fatalf("introspect with standing %v = %+v, want active=false reason=%s", standing, got, adultReasonOrgMismatch)
		}
	}
	f.tenantErr = nil

	// Without the standing check wired the bridge fails closed.
	f.handler.tenants = nil
	if got := introspect(2); got.Active || got.Reason != adultReasonEvaluationError {
		t.Fatalf("unwired standing introspect = %+v, want active=false reason=%s", got, adultReasonEvaluationError)
	}
	f.rebuildHandler(f.handler.cfg)

	// Store failure must fail closed.
	f.store.failGetOrg = errors.New("db down")
	if got := introspect(2); got.Active || got.Reason != adultReasonEvaluationError {
		t.Fatalf("db error introspect = %+v, want active=false reason=%s", got, adultReasonEvaluationError)
	}
	f.store.failGetOrg = nil

	// Org entitlement disabled fails live introspect.
	_, _ = f.store.SetOrganizationEntitlement(context.Background(), f.orgID, false, 1)
	if got := introspect(2); got.Active || got.Reason != adultbridge.DenyOrganizationNotEntitled {
		t.Fatalf("disabled org introspect = %+v, want organization_not_entitled", got)
	}
}

func TestBloemAdultBridgeAdminOrgEntitlement(t *testing.T) {
	f := newFakeAdultFixture(t)
	newOrg := uuid.New()
	f.store.knownOrgs[newOrg] = true

	router := chi.NewRouter()
	router.Get("/api/bloem/v2/admin/platform/organizations/{organization_id}/adult-entitlement", f.handler.HandleGetOrgEntitlement)
	router.Put("/api/bloem/v2/admin/platform/organizations/{organization_id}/adult-entitlement", f.handler.HandleSetOrgEntitlement)

	url := "/api/bloem/v2/admin/platform/organizations/" + newOrg.String() + "/adult-entitlement"

	// Non-platform admin rejected.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing platform admin status = %d, want 403", rec.Code)
	}

	withPlatform := func(req *http.Request) *http.Request {
		return req.WithContext(apimw.SetAdminContextClaims(req.Context(), auth.AdminContextClaims{
			AccountID: 99,
			Scope:     auth.AdminScopePlatform,
		}))
	}

	// Default is false.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatform(httptest.NewRequest(http.MethodGet, url, nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("get default entitlement status = %d body=%s", rec.Code, rec.Body.String())
	}
	var ent BloemAdultOrgEntitlementResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ent); err != nil || ent.Enabled {
		t.Fatalf("default entitlement = %+v, err=%v, want enabled=false", ent, err)
	}

	// Missing enabled field returns 422.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatform(httptest.NewRequest(http.MethodPut, url, strings.NewReader(`{}`))))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing enabled status = %d, want 422", rec.Code)
	}

	// Enable organization entitlement.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatform(httptest.NewRequest(http.MethodPut, url, strings.NewReader(`{"enabled":true}`))))
	if rec.Code != http.StatusOK {
		t.Fatalf("set entitlement status = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ent); err != nil || !ent.Enabled || ent.UpdatedByUserID == nil || *ent.UpdatedByUserID != 99 {
		t.Fatalf("enabled entitlement = %+v, err=%v", ent, err)
	}

	// Unknown organization returns 404.
	unknownURL := "/api/bloem/v2/admin/platform/organizations/" + uuid.New().String() + "/adult-entitlement"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, withPlatform(httptest.NewRequest(http.MethodGet, unknownURL, nil)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown org status = %d, want 404", rec.Code)
	}
}

func assertCapability(t *testing.T, rec *httptest.ResponseRecorder, wantAvail, wantEnabled bool, wantReason string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("capability status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got BloemAdultCapabilityResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode capability: %v", err)
	}
	if got.Available != wantAvail || got.Enabled != wantEnabled || got.Reason != wantReason {
		t.Fatalf("capability = %+v, want available=%v enabled=%v reason=%q", got, wantAvail, wantEnabled, wantReason)
	}
}
