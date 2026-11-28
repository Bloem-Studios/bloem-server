package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/streamtoken"
)

const testStreamSecret = "test-stream-secret"

func signStreamToken(t *testing.T, sessionID string, ttl time.Duration) string {
	t.Helper()
	token, err := streamtoken.Sign(streamtoken.Claims{SessionID: sessionID}, testStreamSecret, ttl)
	if err != nil {
		t.Fatalf("signing stream token: %v", err)
	}
	return token
}

// serveWithStreamTokenAuth runs the middleware and reports whether the request
// came out marked as stream-token authorized.
func serveWithStreamTokenAuth(t *testing.T, secret, target string) bool {
	t.Helper()
	var authorized bool
	handler := (&AuthMiddleware{}).StreamTokenAuth(secret)(http.HandlerFunc(
		func(_ http.ResponseWriter, r *http.Request) {
			authorized = IsStreamTokenAuthorized(r.Context())
		},
	))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	return authorized
}

func TestStreamTokenAuthAuthorizesDeliveryPaths(t *testing.T) {
	const session = "f1e5e994-29eb-4b2c-8a8f-c75c005baf12"
	token := signStreamToken(t, session, time.Hour)

	for _, target := range []string{
		"/api/v2/playback/transcode/" + session + "/master.m3u8?st=" + token,
		// The player follows the master's variant URI itself, so this fetch
		// carries the stream token and no bearer. It must authorize like the
		// master does.
		"/api/v2/playback/transcode/" + session + "/media.m3u8?st=" + token,
		"/api/v2/playback/transcode/" + session + "/segment/seg-00001.m4s?st=" + token,
	} {
		if !serveWithStreamTokenAuth(t, testStreamSecret, target) {
			t.Errorf("%s was not authorized by a valid session-bound stream token", target)
		}
	}
}

// The token must only ever buy delivery of the session it names. A token for
// session A fetching session B's bytes is the one thing binding prevents.
func TestStreamTokenAuthRejectsCrossSessionToken(t *testing.T) {
	token := signStreamToken(t, "session-a", time.Hour)
	target := "/api/v2/playback/transcode/session-b/master.m3u8?st=" + token
	if serveWithStreamTokenAuth(t, testStreamSecret, target) {
		t.Fatal("a token minted for session-a authorized delivery of session-b")
	}
}

func TestStreamTokenAuthRejectsCrossSessionTokenOnMediaPlaylist(t *testing.T) {
	token := signStreamToken(t, "session-a", time.Hour)
	if serveWithStreamTokenAuth(t, testStreamSecret,
		"/api/v2/playback/transcode/session-b/media.m3u8?st="+token) {
		t.Fatal("a token for session-a authorized session-b's media playlist")
	}
}

func TestStreamTokenAuthRejectsBadSignatureAndExpiry(t *testing.T) {
	const session = "session-1"
	base := "/api/v2/playback/transcode/" + session + "/master.m3u8?st="

	if serveWithStreamTokenAuth(t, testStreamSecret, base+"not-a-jwt") {
		t.Error("a malformed token authorized delivery")
	}
	// Signed with a different secret: right shape, wrong signer.
	foreign, err := streamtoken.Sign(streamtoken.Claims{SessionID: session}, "other-secret", time.Hour)
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	if serveWithStreamTokenAuth(t, testStreamSecret, base+foreign) {
		t.Error("a token signed with a foreign secret authorized delivery")
	}
	if serveWithStreamTokenAuth(t, testStreamSecret, base+signStreamToken(t, session, -time.Minute)) {
		t.Error("an expired token authorized delivery")
	}
}

// A stream token is not a general-purpose credential: it must not unlock any
// route other than the two delivery shapes, or the bypass becomes an escalation.
func TestStreamTokenAuthOnlyAppliesToDeliveryPaths(t *testing.T) {
	const session = "session-1"
	token := signStreamToken(t, session, time.Hour)

	for _, target := range []string{
		"/api/v2/admin/users?st=" + token,
		"/api/v2/playback/start?st=" + token,
		"/api/v2/playback/" + session + "/progress?st=" + token,
		"/api/v2/playback/transcode/" + session + "?st=" + token,
		"/api/v2/playback/transcode/" + session + "/other.m3u8?st=" + token,
		"/api/v2/playback/transcode/" + session + "/segment/?st=" + token,
		// Must not climb out of the segment namespace.
		"/api/v2/playback/transcode/" + session + "/segment/../../admin?st=" + token,
	} {
		if serveWithStreamTokenAuth(t, testStreamSecret, target) {
			t.Errorf("%s was authorized by a stream token; only HLS delivery paths may be", target)
		}
	}
}

func TestStreamTokenAuthInertWithoutTokenOrSecret(t *testing.T) {
	const session = "session-1"
	token := signStreamToken(t, session, time.Hour)
	delivery := "/api/v2/playback/transcode/" + session + "/master.m3u8"

	if serveWithStreamTokenAuth(t, testStreamSecret, delivery) {
		t.Error("a delivery request with no stream token was authorized")
	}
	// No configured secret must not mean "verify nothing".
	if serveWithStreamTokenAuth(t, "", delivery+"?st="+token) {
		t.Error("stream token accepted while no signing secret is configured")
	}
}

// The parameter name is a wire contract shared by the handler that appends it,
// this middleware that authorizes on it, and the manifest rewriter that threads
// it into segment URIs. Pin the value so a rename cannot silently stop the
// player's URLs from authorizing.
func TestStreamTokenQueryParamIsTheSharedContract(t *testing.T) {
	if streamtoken.QueryParam != "st" {
		t.Fatalf("streamtoken.QueryParam = %q, want \"st\" — existing clients and manifests carry this name", streamtoken.QueryParam)
	}
	const session = "session-1"
	target := "/api/v2/playback/transcode/" + session + "/master.m3u8?" +
		streamtoken.QueryParam + "=" + signStreamToken(t, session, time.Hour)
	if !serveWithStreamTokenAuth(t, testStreamSecret, target) {
		t.Error("a token presented under streamtoken.QueryParam was not honored")
	}
}

func TestStreamTokenDeliverySessionParsing(t *testing.T) {
	for target, want := range map[string]string{
		"/api/v2/playback/transcode/abc/master.m3u8":       "abc",
		"/api/v2/playback/transcode/abc/media.m3u8":        "abc",
		"/api/v2/playback/transcode/abc/segment/seg-1.m4s": "abc",
		"/playback/transcode/abc/master.m3u8":              "abc",
		"/api/v2/playback/transcode//master.m3u8":          "",
		"/api/v2/playback/transcode/abc":                   "",
		"/api/v2/playback/transcode/abc/":                  "",
		"/api/v2/playback/transcode/abc/segment":           "",
		"/api/v2/playback/transcode/abc/segment/a/b":       "",
		"/api/v2/playback/transcode/abc/master.m3u8/extra": "",
		// Progressive (direct-play / remux) delivery. Previously excluded because
		// this middleware was HLS-only, which 401'd every native-player fetch of
		// the stream_url the server itself had signed.
		"/api/v2/stream/abc": "abc",
		// chi trims the mount prefix for sub-routers, so the middleware sees this
		// shape too. Requiring the API prefix here 401'd every real request.
		"/stream/abc": "abc",
		// Sub-resources stay out: a stream token authorizes the session's media
		// bytes and nothing wider.
		"/api/v2/stream/abc/subtitles/2": "",
		// Unanchored matching would let any route containing "/stream/" through.
		"/api/v2/playback/transcode/abc/stream/evil": "",
		// Anchoring and segment hygiene apply to transcode delivery too.
		"/internal/playback/transcode/abc/master.m3u8": "",
		"/api/v1/playback/transcode/abc/master.m3u8":   "", // v1-guard: allow
		"/api/v2/playback/transcode/../master.m3u8":    "",
		"/api/v2/playback/transcode/abc/segment/..":    "",
		"/api/v2/playback/transcode/abc/segment/.":     "",
		// Live TV HLS delivery. The app embeds its own access token here and hands
		// the URL to a native player that cannot refresh it, so a rotating bearer
		// 401'd the player forever once the token went stale.
		"/api/bloem/v2/livetv/live-hls/abc/index.m3u8":   "abc",
		"/api/bloem/v2/livetv/live-hls/abc/seg_00001.ts": "abc",
		"/livetv/live-hls/abc/index.m3u8":                "abc",
		// The name is one path segment: a token must not walk out of its session.
		"/api/bloem/v2/livetv/live-hls/abc/../../evil": "",
		"/api/bloem/v2/livetv/live-hls/abc/a/b":        "",
		"/api/bloem/v2/livetv/live-hls/abc":            "",
		"/api/bloem/v2/livetv/live-hls/abc/":           "",
		"/api/bloem/v2/livetv/live-hls//index.m3u8":    "",
		// Silo retired its v1 API and Bloem's API moved to /api/bloem/v2, so the
		// old delivery paths no longer take a stream token.
		"/api/v1/stream/abc":                     "", // v1-guard: allow
		"/api/v1/livetv/live-hls/abc/index.m3u8": "", // v1-guard: allow
	} {
		got, ok := streamTokenDeliverySession(target)
		if want == "" {
			if ok {
				t.Errorf("streamTokenDeliverySession(%q) matched, want no match (got %q)", target, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("streamTokenDeliverySession(%q) = (%q, %v), want (%q, true)", target, got, ok, want)
		}
	}
}

// RequireAuth must honor the marker, since that is what actually unblocks the
// player, and must still reject an unmarked request with no bearer.
func TestRequireAuthHonorsStreamTokenMarker(t *testing.T) {
	am := &AuthMiddleware{}
	const session = "session-1"
	target := "/api/v2/playback/transcode/" + session + "/master.m3u8?st=" + signStreamToken(t, session, time.Hour)

	var reached bool
	chain := am.StreamTokenAuth(testStreamSecret)(am.RequireAuth(http.HandlerFunc(
		func(_ http.ResponseWriter, _ *http.Request) { reached = true },
	)))

	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if !reached || rec.Code != http.StatusOK {
		t.Fatalf("stream-token delivery blocked by RequireAuth: status=%d reached=%v", rec.Code, reached)
	}

	// Same path, no token: still needs a bearer.
	reached = false
	rec = httptest.NewRecorder()
	chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v2/playback/transcode/"+session+"/master.m3u8", nil))
	if reached || rec.Code != http.StatusUnauthorized {
		t.Fatalf("tokenless delivery reached the handler: status=%d reached=%v", rec.Code, reached)
	}
}

// TestRequireViewerAccessHonorsStreamTokenMarker used to prove the marker
// short-circuited RequireViewerAccess entirely (a nil resolver would have
// panicked otherwise). That was the bug: a stream-token request carries no
// bearer claims and passes through no tenant middleware either, so skipping
// scope resolution here meant a revoked library entitlement never stopped
// delivery on this path. RequireViewerAccess must now resolve a scope from
// the token's own claims (uid/pid as lookup keys, re-verified against the
// live policy) instead of skipping, and fail closed when it has no resolver
// to do that with — see ViewerAccessMiddleware.SetTokenResolver.
func TestRequireViewerAccessHonorsStreamTokenMarker(t *testing.T) {
	const session = "session-1"
	target := "/api/v2/playback/transcode/" + session + "/master.m3u8?st=" + signStreamToken(t, session, time.Hour)

	t.Run("no token resolver wired fails closed", func(t *testing.T) {
		// A middleware built without SetTokenResolver (e.g. wiring that never
		// authorizes a stream-token request at all) must refuse rather than
		// silently admit, which is what unconditionally skipping used to do.
		m := &ViewerAccessMiddleware{}
		var reached bool
		chain := (&AuthMiddleware{}).StreamTokenAuth(testStreamSecret)(m.RequireViewerAccess(http.HandlerFunc(
			func(_ http.ResponseWriter, _ *http.Request) { reached = true },
		)))
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if reached || rec.Code != http.StatusUnauthorized {
			t.Fatalf("stream-token request with no wired resolver must fail closed: status=%d reached=%v", rec.Code, reached)
		}
	})

	t.Run("token resolver resolves scope and admits", func(t *testing.T) {
		resolver := &recordingViewerResolver{}
		m := &ViewerAccessMiddleware{}
		m.SetTokenResolver(resolver)
		var reached bool
		var sawScope bool
		chain := (&AuthMiddleware{}).StreamTokenAuth(testStreamSecret)(m.RequireViewerAccess(http.HandlerFunc(
			func(_ http.ResponseWriter, r *http.Request) {
				reached = true
				_, sawScope = access.GetScope(r.Context())
			},
		)))
		token, err := streamtoken.Sign(streamtoken.Claims{SessionID: session, UserID: 9, ProfileID: "profile-1"}, testStreamSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
			"/api/v2/playback/transcode/"+session+"/master.m3u8?st="+token, nil))
		if !reached || rec.Code != http.StatusOK {
			t.Fatalf("stream-token delivery blocked by viewer access: status=%d reached=%v", rec.Code, reached)
		}
		if !sawScope {
			t.Fatal("a resolved viewer scope must be in context for the handler")
		}
		if resolver.input.UserID != 9 || resolver.input.ProfileID != "profile-1" {
			t.Fatalf("resolver did not see the token's own claims as lookup keys: %+v", resolver.input)
		}
	})
}

// The progressive endpoint had a token minted for it all along --
// playbackStreamURL appends one to every non-transcode stream_url -- but nothing
// honored it here, so a native player following that URL got a 401 on every
// attempt and surfaced it as a connection failure.
func TestStreamTokenDeliverySessionAcceptsProgressiveStream(t *testing.T) {
	sessionID, ok := streamTokenDeliverySession("/api/v2/stream/abc-123")
	if !ok || sessionID != "abc-123" {
		t.Fatalf("streamTokenDeliverySession(progressive) = (%q, %v), want (abc-123, true)", sessionID, ok)
	}
}

// A stream token authorizes the session's media bytes and nothing wider. The
// sub-resources are excluded on purpose, so widening that is a deliberate
// decision rather than a side effect of prefix matching.
func TestStreamTokenDeliverySessionRejectsProgressiveSubResources(t *testing.T) {
	for _, path := range []string{
		"/api/v2/stream/abc-123/subtitles/2",
		"/api/v2/stream/abc-123/subtitles/2/fonts",
		"/api/v2/stream/",
		"/api/v2/stream/abc-123/",
	} {
		if sessionID, ok := streamTokenDeliverySession(path); ok {
			t.Errorf("streamTokenDeliverySession(%q) = (%q, true), want no session", path, sessionID)
		}
	}
}

// Anchoring matters: an unanchored search for "/stream/" would also match a
// nested segment of some other route and quietly widen what a token authorizes.
func TestStreamTokenDeliverySessionRejectsNestedStreamSegment(t *testing.T) {
	for _, path := range []string{
		"/api/v2/playback/transcode/sess-1/stream/evil",
		"/api/bloem/v2/stream/abc-123",
		"/internal/stream/abc-123",
	} {
		if sessionID, ok := streamTokenDeliverySession(path); ok {
			t.Errorf("streamTokenDeliverySession(%q) = (%q, true), want no session", path, sessionID)
		}
	}
}

// Live TV segments must authorize alongside the playlist. serveLiveHLSPlaylist
// copies the request query onto every relative media URI, so the player's
// segment fetches carry the stream token and no bearer -- authorizing only the
// playlist would 401 every segment and stall playback after the first fetch.
func TestStreamTokenAuthAuthorizesLiveHLSDelivery(t *testing.T) {
	const session = "136434354095130390"
	token := signStreamToken(t, session, time.Hour)

	for _, target := range []string{
		"/api/bloem/v2/livetv/live-hls/" + session + "/index.m3u8?st=" + token,
		"/api/bloem/v2/livetv/live-hls/" + session + "/seg_00000.ts?st=" + token,
	} {
		if !serveWithStreamTokenAuth(t, testStreamSecret, target) {
			t.Errorf("%s was not authorized by a valid session-bound stream token", target)
		}
	}
}

// The session binding has to hold for Live TV too, or the migration would trade
// an expiring credential for an unbounded one.
func TestStreamTokenAuthRejectsCrossSessionLiveHLSToken(t *testing.T) {
	token := signStreamToken(t, "session-a", time.Hour)
	target := "/api/bloem/v2/livetv/live-hls/session-b/index.m3u8?st=" + token
	if serveWithStreamTokenAuth(t, testStreamSecret, target) {
		t.Error("a token minted for session-a authorized session-b's live HLS bytes")
	}
}

// Live TV's mutation and metadata routes must keep requiring a bearer, so the
// token cannot be spent as a general-purpose Live TV credential.
func TestStreamTokenAuthOnlyAppliesToLiveHLSDelivery(t *testing.T) {
	const session = "abc"
	token := signStreamToken(t, session, time.Hour)

	for _, target := range []string{
		"/api/bloem/v2/livetv/guide?st=" + token,
		"/api/bloem/v2/livetv/channels?st=" + token,
		"/api/bloem/v2/livetv/recordings?st=" + token,
		"/api/bloem/v2/livetv/sessions/" + session + "?st=" + token,
		"/api/bloem/v2/livetv/channels/" + session + "/session?st=" + token,
	} {
		if serveWithStreamTokenAuth(t, testStreamSecret, target) {
			t.Errorf("%s was authorized by a stream token; only delivery paths may be", target)
		}
	}
}

func TestStreamTokenAuthRejectsNonReadMethods(t *testing.T) {
	const session = "session-1"
	target := "/api/v2/playback/transcode/" + session + "/master.m3u8?st=" + signStreamToken(t, session, time.Hour)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		var authorized bool
		handler := (&AuthMiddleware{}).StreamTokenAuth(testStreamSecret)(http.HandlerFunc(
			func(_ http.ResponseWriter, r *http.Request) {
				authorized = IsStreamTokenAuthorized(r.Context())
			},
		))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, target, nil))
		if authorized {
			t.Errorf("%s %s was authorized by a stream token; only GET/HEAD may be", method, target)
		}
	}
}

// recordingViewerResolver resolves any input to a verified scope and keeps the
// input it saw.
type recordingViewerResolver struct{ input access.ResolveInput }

func (r *recordingViewerResolver) Resolve(_ context.Context, input access.ResolveInput) (access.Scope, error) {
	r.input = input
	return access.Scope{UserID: input.UserID, ProfileID: input.ProfileID, ProfileVerified: true}, nil
}
