package adultbridge

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testPublicOrigin = "https://adult.example.com"
	testInternalURL  = "http://127.0.0.1:9090"
)

func validTestSecret() string {
	return strings.Repeat("s", MinBridgeSecretLen)
}

func validAccessInput() AccessInput {
	return AccessInput{
		PlatformEnabled:          true,
		OrgEntitled:              true,
		HasAccessAdultPermission: true,
		IsPreviewOrBrowseOnly:    false,
		ProfileOptedIn:           true,
		AgeConfirmed:             true,
		IsChildProfile:           false,
		MaxContentRating:         "",
		MaxAdvisoryAge:           0,
		HasPIN:                   true,
		InteractivePINVerified:   true,
	}
}

func TestEvaluateAccess_AllTiersAndDenyReasons(t *testing.T) {
	if PermissionAccessAdult != "access_adult" {
		t.Fatalf("PermissionAccessAdult = %q, want %q", PermissionAccessAdult, "access_adult")
	}

	cases := []struct {
		name       string
		mutate     func(*AccessInput)
		wantAllow  bool
		wantReason string
	}{
		{"happy path all four tiers satisfied", func(*AccessInput) {}, true, ""},
		{"zero value input defaults to deny", func(in *AccessInput) { *in = AccessInput{} }, false, DenyPlatformDisabled},
		{"tier 1 platform disabled", func(in *AccessInput) { in.PlatformEnabled = false }, false, DenyPlatformDisabled},
		{"tier 2 organization not entitled", func(in *AccessInput) { in.OrgEntitled = false }, false, DenyOrganizationNotEntitled},
		{"tier 3 preview or browse only forbidden", func(in *AccessInput) { in.IsPreviewOrBrowseOnly = true }, false, DenyPreviewForbidden},
		{"tier 3 permission denied", func(in *AccessInput) { in.HasAccessAdultPermission = false }, false, DenyPermissionDenied},
		{"tier 4 child profile forbidden", func(in *AccessInput) { in.IsChildProfile = true }, false, DenyChildProfileForbidden},
		{"tier 4 max content rating active", func(in *AccessInput) { in.MaxContentRating = "PG-13" }, false, DenyMaturityLimitActive},
		{"tier 4 whitespace content rating fails closed", func(in *AccessInput) { in.MaxContentRating = " " }, false, DenyMaturityLimitActive},
		{"tier 4 max advisory age active", func(in *AccessInput) { in.MaxAdvisoryAge = 16 }, false, DenyMaturityLimitActive},
		{"tier 4 pin required", func(in *AccessInput) { in.HasPIN = false }, false, DenyPINRequired},
		{"tier 4 interactive pin verification required", func(in *AccessInput) { in.InteractivePINVerified = false }, false, DenyPINVerificationRequired},
		{"tier 4 profile not opted in", func(in *AccessInput) { in.ProfileOptedIn = false }, false, DenyProfileNotOptedIn},
		{"tier 4 age confirmation required", func(in *AccessInput) { in.AgeConfirmed = false }, false, DenyAgeConfirmationRequired},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validAccessInput()
			tc.mutate(&in)
			got := EvaluateAccess(in)
			if got.Allowed != tc.wantAllow || got.DenyReason != tc.wantReason {
				t.Fatalf("EvaluateAccess() = %+v, want {Allowed:%v DenyReason:%q}", got, tc.wantAllow, tc.wantReason)
			}
		})
	}
}

func TestEvaluateAccess_StrictTierPrecedence(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(*AccessInput)
		wantReason string
	}{
		{
			name: "tier 1 beats tier 2",
			mutate: func(in *AccessInput) {
				in.PlatformEnabled = false
				in.OrgEntitled = false
			},
			wantReason: DenyPlatformDisabled,
		},
		{
			name: "tier 2 beats tier 3",
			mutate: func(in *AccessInput) {
				in.OrgEntitled = false
				in.IsPreviewOrBrowseOnly = true
				in.HasAccessAdultPermission = false
			},
			wantReason: DenyOrganizationNotEntitled,
		},
		{
			name: "preview forbidden beats permission denied",
			mutate: func(in *AccessInput) {
				in.IsPreviewOrBrowseOnly = true
				in.HasAccessAdultPermission = false
			},
			wantReason: DenyPreviewForbidden,
		},
		{
			name: "child profile beats maturity limit and pin",
			mutate: func(in *AccessInput) {
				in.IsChildProfile = true
				in.MaxAdvisoryAge = 12
				in.HasPIN = false
			},
			wantReason: DenyChildProfileForbidden,
		},
		{
			name: "pin required beats pin verification required",
			mutate: func(in *AccessInput) {
				in.HasPIN = false
				in.InteractivePINVerified = false
			},
			wantReason: DenyPINRequired,
		},
		{
			name: "profile opt in beats age confirmation",
			mutate: func(in *AccessInput) {
				in.ProfileOptedIn = false
				in.AgeConfirmed = false
			},
			wantReason: DenyProfileNotOptedIn,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validAccessInput()
			tc.mutate(&in)
			got := EvaluateAccess(in)
			if got.Allowed || got.DenyReason != tc.wantReason {
				t.Fatalf("EvaluateAccess() = %+v, want denied with %q", got, tc.wantReason)
			}
		})
	}
}

func validConfig() Config {
	return Config{
		InternalURL:  testInternalURL,
		PublicOrigin: testPublicOrigin,
		BridgeSecret: validTestSecret(),
	}
}

func TestConfig_Enabled(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   bool
	}{
		{"valid https origin and http internal", func(*Config) {}, true},
		{"valid local dev localhost origin", func(c *Config) {
			c.InternalURL = "https://sidecar.local:8443"
			c.PublicOrigin = "http://localhost:3000"
			c.BridgeSecret += "extra"
		}, true},
		{"valid local dev loopback origin", func(c *Config) { c.PublicOrigin = "http://127.0.0.1:4000" }, true},
		{"short bridge secret rejected", func(c *Config) { c.BridgeSecret = strings.Repeat("s", MinBridgeSecretLen-1) }, false},
		{"whitespace only secret rejected", func(c *Config) { c.BridgeSecret = strings.Repeat(" ", MinBridgeSecretLen) }, false},
		{"missing public origin rejected", func(c *Config) { c.PublicOrigin = "" }, false},
		{"missing internal url rejected", func(c *Config) { c.InternalURL = "" }, false},
		{"javascript public origin rejected", func(c *Config) { c.PublicOrigin = "javascript:alert(1)" }, false},
		{"non-local http public origin rejected", func(c *Config) { c.PublicOrigin = "http://adult.example.com" }, false},
		{"spoofed loopback prefix origin rejected", func(c *Config) { c.PublicOrigin = "http://127.0.0.1.example.com" }, false},
		{"public origin with path rejected", func(c *Config) { c.PublicOrigin = testPublicOrigin + "/nested" }, false},
		{"public origin with query or fragment rejected", func(c *Config) { c.PublicOrigin = testPublicOrigin + "?a=1#b" }, false},
		{"public origin with userinfo rejected", func(c *Config) { c.PublicOrigin = "https://user:pass@adult.example.com" }, false},
		{"non-http internal url rejected", func(c *Config) { c.InternalURL = "ftp://127.0.0.1:9090" }, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(&cfg)
			if got := cfg.Enabled(); got != tc.want {
				t.Fatalf("Enabled() = %v, want %v (cfg=%+v)", got, tc.want, cfg)
			}
		})
	}
}

func TestConfig_LoadFromEnvAndSecretValidation(t *testing.T) {
	secret := validTestSecret()
	t.Setenv(envInternalURL, "  "+testInternalURL+"  ")
	t.Setenv(envPublicOrigin, "  "+testPublicOrigin+"  ")
	t.Setenv(envBridgeSecret, "  "+secret+"  ")

	cfg := LoadConfigFromEnv()
	if !cfg.Enabled() {
		t.Fatalf("LoadConfigFromEnv() expected enabled config, got %+v", cfg)
	}
	if cfg.TicketTTL != DefaultTicketTTL || cfg.IntrospectTTL != DefaultIntrospectTTL {
		t.Fatalf("unexpected default TTLs: ticket=%v introspect=%v", cfg.TicketTTL, cfg.IntrospectTTL)
	}
	if !cfg.ValidateBridgeSecret(secret) {
		t.Fatal("ValidateBridgeSecret() = false for matching secret, want true")
	}
	if cfg.ValidateBridgeSecret(secret[:len(secret)-1] + "x") {
		t.Fatal("ValidateBridgeSecret() = true for mismatched secret, want false")
	}
	if cfg.ValidateBridgeSecret("") {
		t.Fatal("ValidateBridgeSecret() = true for empty secret, want false")
	}

	disabled := Config{
		InternalURL:  "",
		PublicOrigin: testPublicOrigin,
		BridgeSecret: secret,
	}
	if disabled.ValidateBridgeSecret(secret) {
		t.Fatal("ValidateBridgeSecret() = true on disabled config, want false")
	}

	if got := (Config{TicketTTL: 2 * time.Minute}).EffectiveTicketTTL(); got != MaxTicketTTL {
		t.Fatalf("EffectiveTicketTTL() = %v, want %v", got, MaxTicketTTL)
	}
	if got := (Config{}).EffectiveTicketTTL(); got != DefaultTicketTTL {
		t.Fatalf("EffectiveTicketTTL() = %v, want %v", got, DefaultTicketTTL)
	}
	if got := (Config{}).EffectiveIntrospectTTL(); got != DefaultIntrospectTTL {
		t.Fatalf("EffectiveIntrospectTTL() = %v, want %v", got, DefaultIntrospectTTL)
	}
}

func TestBuildLaunchURL(t *testing.T) {
	cases := []struct {
		name         string
		publicOrigin string
		ticket       string
		wantURL      string
		wantErr      error
	}{
		{
			name:         "https origin uses fragment",
			publicOrigin: testPublicOrigin,
			ticket:       "abcDEF_123-456",
			wantURL:      testPublicOrigin + "/sso#ticket=abcDEF_123-456",
		},
		{
			name:         "trailing slash normalized",
			publicOrigin: testPublicOrigin + "/",
			ticket:       "tok+with/chars=",
			wantURL:      testPublicOrigin + "/sso#ticket=tok%2Bwith%2Fchars%3D",
		},
		{
			name:         "local dev loopback allowed",
			publicOrigin: "http://127.0.0.1:4173",
			ticket:       "local-ticket",
			wantURL:      "http://127.0.0.1:4173/sso#ticket=local-ticket",
		},
		{
			name:         "javascript origin rejected",
			publicOrigin: "javascript:alert(1)",
			ticket:       "abc",
			wantErr:      ErrInvalidPublicOrigin,
		},
		{
			name:         "non-local http origin rejected",
			publicOrigin: "http://adult.example.com",
			ticket:       "abc",
			wantErr:      ErrInvalidPublicOrigin,
		},
		{
			name:         "empty ticket rejected",
			publicOrigin: testPublicOrigin,
			ticket:       "   ",
			wantErr:      ErrEmptyTicket,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BuildLaunchURL(tc.publicOrigin, tc.ticket)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("BuildLaunchURL() err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildLaunchURL() unexpected err: %v", err)
			}
			if got != tc.wantURL {
				t.Fatalf("BuildLaunchURL() = %q, want %q", got, tc.wantURL)
			}
			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatalf("url.Parse(%q) failed: %v", got, err)
			}
			if parsed.RawQuery != "" || strings.Contains(got, "?ticket=") {
				t.Fatalf("launch URL leaked ticket into query string: %q", got)
			}
			if !strings.HasPrefix(parsed.Fragment, "ticket=") {
				t.Fatalf("launch URL fragment = %q, want prefix ticket=", parsed.Fragment)
			}
		})
	}
}

func TestMemoryTicketStore_SingleUseAndExpiry(t *testing.T) {
	now := time.Date(2026, time.December, 6, 5, 0, 0, 0, time.UTC)
	store := NewMemoryTicketStore(30*time.Second, func() time.Time { return now })

	in := LaunchTicket{
		OrganizationID: "org-1",
		AccountID:      42,
		ProfileID:      "prof-9",
		DisplayName:    "Alex",
		UnlockedRev:    7,
	}

	token, err := store.Issue(in)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != ticketTokenBytes {
		t.Fatalf("token %q did not decode to %d bytes (len=%d, err=%v)", token, ticketTokenBytes, len(raw), err)
	}

	got, ok := store.Consume(token)
	if !ok {
		t.Fatal("first Consume() = false, want true")
	}
	if got.OrganizationID != in.OrganizationID || got.AccountID != in.AccountID ||
		got.ProfileID != in.ProfileID || got.DisplayName != in.DisplayName || got.UnlockedRev != in.UnlockedRev {
		t.Fatalf("consumed ticket payload mismatch: got %+v, want %+v", got, in)
	}
	if !got.IssuedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(30*time.Second)) {
		t.Fatalf("unexpected timestamps: issued=%v expires=%v", got.IssuedAt, got.ExpiresAt)
	}

	if _, ok := store.Consume(token); ok {
		t.Fatal("second Consume() = true, want false")
	}
	if _, ok := store.Consume("unknown-token"); ok {
		t.Fatal("Consume(unknown) = true, want false")
	}
	if _, ok := store.Consume(""); ok {
		t.Fatal("Consume(empty) = true, want false")
	}

	expiringToken, err := store.Issue(in)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	now = now.Add(30 * time.Second)
	if _, ok := store.Consume(expiringToken); ok {
		t.Fatal("Consume() succeeded at exact expiry boundary, want false")
	}
}

func TestMemoryTicketStore_TTLClampingAndBoundedPruning(t *testing.T) {
	now := time.Date(2026, time.December, 6, 5, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	clamped := NewMemoryTicketStore(5*time.Minute, clock)
	if clamped.ttl != MaxTicketTTL {
		t.Fatalf("clamped ttl = %v, want %v", clamped.ttl, MaxTicketTTL)
	}

	defaulted := NewMemoryTicketStore(0, clock)
	if defaulted.ttl != DefaultTicketTTL {
		t.Fatalf("defaulted ttl = %v, want %v", defaulted.ttl, DefaultTicketTTL)
	}

	bounded := NewMemoryTicketStore(10*time.Second, clock)
	bounded.maxEntries = 2

	if _, err := bounded.Issue(LaunchTicket{AccountID: 1}); err != nil {
		t.Fatalf("first Issue() error = %v", err)
	}
	if _, err := bounded.Issue(LaunchTicket{AccountID: 2}); err != nil {
		t.Fatalf("second Issue() error = %v", err)
	}
	if _, err := bounded.Issue(LaunchTicket{AccountID: 3}); !errors.Is(err, ErrTicketStoreFull) {
		t.Fatalf("third Issue() err = %v, want %v", err, ErrTicketStoreFull)
	}

	now = now.Add(11 * time.Second)
	token, err := bounded.Issue(LaunchTicket{AccountID: 4})
	if err != nil {
		t.Fatalf("Issue() after expiry pruning failed: %v", err)
	}
	got, ok := bounded.Consume(token)
	if !ok || got.AccountID != 4 {
		t.Fatalf("Consume() after prune = (%+v, %v), want AccountID=4, ok=true", got, ok)
	}
}

func TestMemoryTicketStore_ConcurrentDoubleConsume(t *testing.T) {
	store := NewMemoryTicketStore(30*time.Second, nil)
	token, err := store.Issue(LaunchTicket{
		OrganizationID: "org-race",
		AccountID:      99,
		ProfileID:      "prof-race",
	})
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	const goroutines = 64
	start := make(chan struct{})
	var wins atomic.Int32
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for range goroutines {
		go func() {
			defer wg.Done()
			<-start
			if ticket, ok := store.Consume(token); ok && ticket.AccountID == 99 {
				wins.Add(1)
			}
		}()
	}

	close(start)
	wg.Wait()

	if got := wins.Load(); got != 1 {
		t.Fatalf("concurrent Consume() winners = %d, want exactly 1", got)
	}
}
