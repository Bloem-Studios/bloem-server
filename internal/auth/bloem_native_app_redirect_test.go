package auth

import "testing"

// Bloem-owned (bloem_native_app_redirect.go): only an app_state that starts
// with the exact Direct test app mark, plus at least one more character,
// picks the test app's callback; everything else keeps Silo's.
func TestBloemNativeAppRedirectURI(t *testing.T) {
	const storeAppState = "q3V8m1yB0xZ_aRk-7pLwT2uN9cE4sJhD6fGiOvQ5bYA" // 43 base64url characters, as the store app sends
	for _, tc := range []struct {
		name, appState, want string
	}{
		{"empty", "", NativeAppRedirectURI},
		{"store app base64url", storeAppState, NativeAppRedirectURI},
		{"mark in the middle", "abc.org.siloserver.silo.direct.xyz", NativeAppRedirectURI},
		{"direct in the middle", "abc.direct.xyz", NativeAppRedirectURI},
		{"mark alone", "org.siloserver.silo.direct.", NativeAppRedirectURI},
		{"mark without its trailing dot", "org.siloserver.silo.direct", NativeAppRedirectURI},
		{"mark without the dot, then a token", "org.siloserver.silo.directabc", NativeAppRedirectURI},
		{"uppercase mark", "ORG.SILOSERVER.SILO.DIRECT.abc", NativeAppRedirectURI},
		{"store id prefix only", "org.siloserver.silo.abc", NativeAppRedirectURI},
		{"mark and one character", "org.siloserver.silo.direct.a", bloemDirectTestRedirectURI},
		{"mark and a token", "org.siloserver.silo.direct." + storeAppState, bloemDirectTestRedirectURI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := bloemNativeAppRedirectURI(tc.appState); got != tc.want {
				t.Fatalf("bloemNativeAppRedirectURI(%q) = %q, want %q", tc.appState, got, tc.want)
			}
		})
	}
}

// The allowlist has exactly two fixed entries, and the mark is itself a
// valid app_state prefix, so a marked state passes Silo's validation.
func TestBloemNativeAppRedirectConstants(t *testing.T) {
	if NativeAppRedirectURI != "org.siloserver.silo:/auth/callback" {
		t.Fatalf("Silo's redirect changed: %q", NativeAppRedirectURI)
	}
	if bloemDirectTestRedirectURI != "org.siloserver.silo.direct:/auth/callback" {
		t.Fatalf("direct redirect = %q", bloemDirectTestRedirectURI)
	}
	if BloemDirectTestAppStatePrefix != "org.siloserver.silo.direct." {
		t.Fatalf("mark = %q", BloemDirectTestAppStatePrefix)
	}
	if !ValidAppState(BloemDirectTestAppStatePrefix + "x") {
		t.Fatal("a marked app_state fails Silo's app_state validation")
	}
	// The test build sends the mark plus 43 base64url characters.
	if marked := BloemDirectTestAppStatePrefix + "q3V8m1yB0xZ_aRk-7pLwT2uN9cE4sJhD6fGiOvQ5bYA"; len(marked) != 70 || !ValidAppState(marked) {
		t.Fatalf("the test build's app_state is invalid: %d characters", len(marked))
	}
}
