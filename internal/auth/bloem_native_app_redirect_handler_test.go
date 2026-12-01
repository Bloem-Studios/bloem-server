package auth

// Bloem-owned handler tests for the Direct test app's callback scheme
// (bloem_native_app_redirect.go). Every app redirect of a native flow, success
// or failure, ends on the test app's scheme when its app_state carries the
// mark, and on Silo's scheme, byte for byte as Silo builds it, when it does
// not. The redirect is chosen from the stored flow's app_state, so the code is
// still bound to the stored PKCE challenge.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	directAppState = BloemDirectTestAppStatePrefix + "abc"
	// storeAppState is what the store app sends: 32 random bytes, base64url.
	storeAppState = "q3V8m1yB0xZ_aRk-7pLwT2uN9cE4sJhD6fGiOvQ5bYA"
)

// redirectBase is the scheme and path of an app redirect, without its query.
func redirectBase(t *testing.T, location string) string {
	t.Helper()
	base, _, ok := strings.Cut(location, "?")
	if !ok {
		t.Fatalf("app redirect has no query: %q", location)
	}
	return base
}

// wantSiloBytes fails unless location is exactly what Silo's appRedirect
// builds: its constant, "?", and the query encoded in Silo's order.
func wantSiloBytes(t *testing.T, location string, q url.Values) {
	t.Helper()
	if want := NativeAppRedirectURI + "?" + q.Encode(); location != want {
		t.Fatalf("store-app redirect = %q, want Silo's exact %q", location, want)
	}
}

func nativeCallbackLocation(t *testing.T, rig *oauthTestRig, cookie *http.Cookie) string {
	t.Helper()
	return rig.nativeCallback(t, cookie).String()
}

func TestBloemNativeRedirect_Success(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			w, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&code_challenge_method=S256&app_state="+tc.appState)
			if w.Code != http.StatusFound || cookie == nil {
				t.Fatalf("start: code = %d body = %s", w.Code, w.Body.String())
			}
			location := nativeCallbackLocation(t, rig, cookie)
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			q := loc.Query()
			if q.Get("code") == "" || q.Get("state") != tc.appState || q.Get("iss") != "https://silo.test" || q.Get("server") != testServerID || q.Get("error") != "" {
				t.Fatalf("redirect query = %v", q)
			}
			if tc.wantBase == NativeAppRedirectURI {
				wantSiloBytes(t, location, q)
			}
			// The code is still bound to the stored challenge: only the
			// verifier redeems it.
			if _, err := rig.h.Complete(context.Background(), q.Get("code"), nativeVerifier+"x", ""); !errors.Is(err, ErrOAuthInvalidGrant) {
				t.Fatalf("wrong verifier: %v", err)
			}
			if _, err := rig.h.Complete(context.Background(), q.Get("code"), nativeVerifier, ""); err != nil {
				t.Fatalf("redeem: %v", err)
			}
		})
	}
}

func TestBloemNativeRedirect_ProviderError(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			_, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&code_challenge_method=S256&app_state="+tc.appState)
			r := rig.callback(t, "42", "error=access_denied&state="+url.QueryEscape(rig.client.gotInit.GetState()), cookie)
			location := r.Header().Get("Location")
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			q := loc.Query()
			if q.Get("error") == "" || q.Get("code") != "" || q.Get("state") != tc.appState {
				t.Fatalf("redirect query = %v", q)
			}
			if tc.wantBase == NativeAppRedirectURI {
				wantSiloBytes(t, location, q)
			}
		})
	}
}

func TestBloemNativeRedirect_ExpiredFlow(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			rig.h.deps.StateTTL = -time.Second
			_, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&code_challenge_method=S256&app_state="+tc.appState)
			location := nativeCallbackLocation(t, rig, cookie)
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			if q := loc.Query(); q.Get("error") != OAuthReasonSessionExpired || q.Get("state") != tc.appState {
				t.Fatalf("redirect query = %v", q)
			}
		})
	}
}

func TestBloemNativeRedirect_StartFailure(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			rig.client.initErr = errors.New("provider is down")
			w, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&code_challenge_method=S256&app_state="+tc.appState)
			if w.Code != http.StatusFound || cookie != nil {
				t.Fatalf("start: code = %d cookie = %v body = %s", w.Code, cookie, w.Body.String())
			}
			location := w.Header().Get("Location")
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			q := loc.Query()
			if q.Get("error") != OAuthReasonProviderUnavailable || q.Get("state") != tc.appState || q.Get("iss") != "https://silo.test" {
				t.Fatalf("redirect query = %v", q)
			}
			if tc.wantBase == NativeAppRedirectURI {
				wantSiloBytes(t, location, q)
			}
		})
	}
}

// A start on the app's saved LAN address is parked and resumed on the public
// origin with only the flow ID; the mark travels with the parked start.
func TestBloemNativeRedirect_ParkedStartKeepsTheMark(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			flow := parkedFlow(t, rig.nativeStartOn(lanOrigin, tc.appState, ""))
			w := rig.resumeNative(flow, 42)
			cookie := binderOf(w)
			if w.Code != http.StatusFound || cookie == nil {
				t.Fatalf("resume: code = %d", w.Code)
			}
			location := nativeCallbackLocation(t, rig, cookie)
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			q := loc.Query()
			if q.Get("iss") != lanOrigin || q.Get("state") != tc.appState || q.Get("code") == "" {
				t.Fatalf("redirect query = %v", q)
			}
			if tc.wantBase == NativeAppRedirectURI {
				wantSiloBytes(t, location, q)
			}
		})
	}
}

func TestBloemNativeRedirect_Link(t *testing.T) {
	for _, tc := range []struct {
		appState, wantBase string
	}{
		{directAppState, bloemDirectTestRedirectURI},
		{storeAppState, NativeAppRedirectURI},
	} {
		t.Run(tc.appState, func(t *testing.T) {
			rig := newOAuthRig(t)
			ctx := context.Background()
			ticket, err := rig.h.IssueLinkTicket(ctx, 7, 42, "right password")
			if err != nil {
				t.Fatal(err)
			}
			_, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&app_state="+tc.appState+"&link_ticket="+ticket.Ticket)
			location := nativeCallbackLocation(t, rig, cookie)
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ := url.Parse(location)
			q := loc.Query()
			if q.Get("link") != "1" || q.Get("code") == "" || q.Get("state") != tc.appState {
				t.Fatalf("redirect query = %v", q)
			}
			if tc.wantBase == NativeAppRedirectURI {
				wantSiloBytes(t, location, q)
			}
			if err := rig.h.CompleteLink(ctx, 7, q.Get("code"), nativeVerifier); err != nil {
				t.Fatalf("complete link: %v", err)
			}

			// An unknown link ticket ends the start on the same scheme.
			w, cookie := rig.nativeStart(t, "code_challenge="+nativeChallenge+"&app_state="+tc.appState+"&link_ticket=unknown-ticket")
			if cookie != nil {
				t.Fatal("an unknown ticket started a flow")
			}
			location = w.Header().Get("Location")
			if got := redirectBase(t, location); got != tc.wantBase {
				t.Fatalf("expired ticket redirect base = %q, want %q (%s)", got, tc.wantBase, location)
			}
			loc, _ = url.Parse(location)
			if q := loc.Query(); q.Get("error") != OAuthReasonSessionExpired || q.Get("state") != tc.appState {
				t.Fatalf("expired ticket query = %v", q)
			}
		})
	}
}
