package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/plugins"
	"github.com/Silo-Server/silo-server/internal/preview"
)

type previewTokenValidator interface {
	ValidateToken(token string) (*auth.Claims, error)
}

// previewHostAuthRoutes are the only auth routes served on the preview host:
// a guest refreshes and exits, it never signs in any other way.
var previewHostAuthRoutes = map[string]bool{
	"/api/v2/auth/refresh": true, "/api/v2/auth/logout": true,
}

func previewHostRefusesPath(path string) bool {
	trimmed := strings.TrimSuffix(path, "/")
	switch {
	case previewHostAuthRoutes[trimmed]:
		return false
	case strings.HasPrefix(path, "/api/v2/auth/"),
		strings.HasPrefix(path, "/api/v2/password-resets"), trimmed == "/api/v2/capabilities/password-reset",
		strings.HasPrefix(path, plugins.ContentPrefix+"/"):
		return true
	}
	return false
}

// previewHostAuthPath reports whether path signs in, refreshes, ends a session
// or reaches a plugin surface: every route the preview host treats specially.
func previewHostAuthPath(path string) bool {
	return previewHostAuthRoutes[strings.TrimSuffix(path, "/")] || previewHostRefusesPath(path)
}

// previewHostGuard runs ahead of routing. Every request learns its Host (never
// X-Forwarded-Host) through auth.WithRequestHost. On the preview host, sign-in
// routes and plugin surfaces are refused and only guest credentials pass.
// A failed settings read refuses the request before any sign-in can run.
func previewHostGuard(settings auth.PreviewGuestSettingsSource, tokens previewTokenValidator) func(http.Handler) http.Handler {
	traffic := apimw.NewPreviewGuestLimiter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := auth.HostOnly(r.Host)
			r = r.WithContext(auth.WithRequestHost(r.Context(), host))
			current, err := settings.PreviewGuestSettings(r.Context())
			carriesGuest := previewRequestCarriesGuest(r, tokens)
			guestRequest := (current.Host != "" && host == current.Host) || strings.HasPrefix(r.URL.Path, "/api/bloem/v2/preview/") || carriesGuest
			if guestRequest && !previewTrafficExempt(r) && !traffic.AllowGlobal() {
				previewRefusalBusy.write(w, r)
				return
			}
			if guestRequest {
				r = r.WithContext(apimw.WithPreviewPrivacy(r.Context()))
				r.RemoteAddr = ""
				for _, header := range []string{"User-Agent", "X-Silo-Client", "X-Silo-Client-Version", "X-Silo-Client-Build", "X-Silo-Client-Family", "X-Silo-Client-Channel"} {
					r.Header.Del(header)
				}
			}
			if err != nil {
				// Without settings the preview host cannot be told apart, so
				// anything that signs in or carries a credential is refused.
				// An anonymous request elsewhere passes the guard on any host
				// anyway; refusing it would also fail liveness and readiness
				// probes whenever the database is unreachable.
				if previewHostAuthPath(r.URL.Path) || carriesGuest || len(previewHostCredentials(r)) > 0 {
					previewRefusalHostUnavailable.write(w, r)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			if carriesGuest && host != current.Host {
				previewRefusalSessionInvalid.write(w, r)
				return
			}
			if current.Host == "" || host != current.Host {
				next.ServeHTTP(w, r)
				return
			}
			if previewHostRefusesPath(r.URL.Path) {
				previewRefusalHostPath.write(w, r)
				return
			}
			// Fail closed: every request here is kept out of the request
			// and activity logs, so any credential other than a guest's,
			// valid or not, is refused before it reaches a route that
			// might accept it (RequireAuth, an admin-context route).
			for _, credential := range previewHostCredentials(r) {
				if !previewGuestToken(tokens, credential) {
					previewRefusalHostCredential.write(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// previewHostCredentials returns every credential a request carries that
// RequireAuth or a route reading Authorization itself could act on: the
// bearer as RequireAuth parses it, or the whole Authorization value when it
// does not parse, and the ?token= query credential RequireAuth falls back to.
func previewHostCredentials(r *http.Request) []string {
	var credentials []string
	if header := r.Header.Get("Authorization"); strings.TrimSpace(header) != "" {
		if token, ok := apimw.ParseBearerHeader(header); ok {
			credentials = append(credentials, token)
		} else {
			credentials = append(credentials, header)
		}
	}
	if token := r.URL.Query().Get("token"); token != "" {
		credentials = append(credentials, token)
	}
	return credentials
}

var (
	previewReadersMu sync.Mutex
	previewReaders   = map[*pgxpool.Pool]*preview.Reader{}
)

// bloemPreviewReader is the process's settings reader for one database, so the
// host guard, RequireAuth and the activity filter share one cache.
func bloemPreviewReader(deps Dependencies) *preview.Reader {
	if deps.DB == nil {
		return nil
	}
	previewReadersMu.Lock()
	defer previewReadersMu.Unlock()
	if reader := previewReaders[deps.DB]; reader != nil {
		return reader
	}
	reader := preview.NewReader(preview.NewStore(deps.DB), 5*time.Second)
	previewReaders[deps.DB] = reader
	return reader
}

func useBloemPreviewHost(r chi.Router, deps Dependencies) {
	reader := bloemPreviewReader(deps)
	if reader == nil || deps.Config == nil || deps.Config.Auth.JWTSecret == "" {
		return
	}
	r.Use(previewHostGuard(reader, previewHostTokens{JWTService: auth.NewJWTService(deps.Config.Auth.JWTSecret, time.Hour, time.Hour), privacyKey: []byte(deps.Config.Auth.JWTSecret)}))
	r.Use(previewAccountLoginGuard(deps.DB))
}

// Signature-only verification is used solely to suppress identifying logs,
// including for expired guest tokens. Authorization still validates expiry.
type previewHostTokens struct {
	*auth.JWTService
	privacyKey []byte
}

func (p previewHostTokens) previewGuestCredential(raw string) bool {
	claims := &auth.Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return p.privacyKey, nil }, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithoutClaimsValidation())
	return err == nil && token.Valid && claims.AuthMethod == auth.AuthMethodPreviewGuest
}

// previewGuestToken reports whether raw is a preview guest token. With the
// host's token service the check is signature-only, so an expired guest token
// still reaches refresh and logout and gets their own answer.
func previewGuestToken(tokens previewTokenValidator, raw string) bool {
	if raw == "" || tokens == nil {
		return false
	}
	if privacy, ok := tokens.(interface{ previewGuestCredential(string) bool }); ok {
		return privacy.previewGuestCredential(raw)
	}
	claims, err := tokens.ValidateToken(raw)
	return err == nil && claims != nil && claims.AuthMethod == auth.AuthMethodPreviewGuest
}

func previewRequestCarriesGuest(r *http.Request, tokens previewTokenValidator) bool {
	isGuest := func(raw string) bool { return previewGuestToken(tokens, raw) }
	for _, credential := range previewHostCredentials(r) {
		if isGuest(credential) {
			return true
		}
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/v2/auth/refresh" || r.Body == nil {
		return false
	}
	original := r.Body
	var copied bytes.Buffer
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.NewDecoder(io.TeeReader(io.LimitReader(original, (1<<20)+1), &copied)).Decode(&body)
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(copied.Bytes()), original), original}
	return isGuest(body.RefreshToken)
}

// previewTrafficExempt reports a request the guest traffic limit does not
// count: the web app's own files and signed artwork. A library grid asks for
// a hundred covers at once, which alone used up the limit's burst of 120 and
// left covers blank (429). Artwork URLs are signed and expire, and covers read
// from book files are bounded by their own reader slots, so the limit keeps
// guarding the API calls that do real work.
func previewTrafficExempt(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return strings.HasPrefix(r.URL.Path, "/api/v2/artwork/") || !strings.HasPrefix(r.URL.Path, "/api/")
}
