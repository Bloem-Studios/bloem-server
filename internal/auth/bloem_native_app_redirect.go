package auth

import "strings"

// Bloem-owned. The side-by-side "Silo (Direct test)" Android app
// (org.siloserver.silo.direct) ends native sign-in on its own scheme, so the
// store app, which claims Silo's scheme on the same device, cannot take its
// redirect. The choice is a fixed two-entry allowlist keyed by an exact
// app_state prefix the test build sets; every other flow keeps Silo's
// NativeAppRedirectURI. The client never supplies a URI, and the app_state
// is the one stored with the flow beside its PKCE challenge, so the redirect
// is bound to the flow and the code still needs its verifier.
//
// The one call site is the overridden line in appRedirect
// (oauth_handler.go). Remove both once Silo ships Direct connections in its
// own apps (Silo-Server/silo-android#1028) and the test app is retired.
// docs/architecture/bloem-direct-test-app.md describes the whole design.

// BloemDirectTestAppStatePrefix marks the Direct test app's native app_state.
// The store app's app_state is base64url and never contains a ".", so it can
// never carry the mark. The notifications package marks the test app's push
// device_id with the same value (bloem_direct_test_push.go).
const BloemDirectTestAppStatePrefix = "org.siloserver.silo.direct."

// bloemDirectTestRedirectURI is the Direct test app's callback: a reverse-DNS
// private-use scheme (RFC 8252 section 7.1) named after its application id.
const bloemDirectTestRedirectURI = "org.siloserver.silo.direct:/auth/callback"

// bloemNativeAppRedirectURI is the fixed app redirect for a native flow with
// appState: the Direct test app's callback when appState is the mark followed
// by at least one character, and Silo's NativeAppRedirectURI otherwise.
func bloemNativeAppRedirectURI(appState string) string {
	if len(appState) > len(BloemDirectTestAppStatePrefix) && strings.HasPrefix(appState, BloemDirectTestAppStatePrefix) {
		return bloemDirectTestRedirectURI
	}
	return NativeAppRedirectURI
}
