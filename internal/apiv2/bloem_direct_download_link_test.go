package apiv2

import (
	"net/http"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/models"
)

// A direct-download link must work behind Bloem's stream-token gate, which
// heads every authenticated chain in production. Silo's gate swap used to
// replace that gate and leave Silo's RequireAuth in front, so a browser
// download, which carries only `dl`, was refused as unauthenticated.
func TestBloemDirectDownloadLinkBehindStreamTokenGate(t *testing.T) {
	deps, _ := catalogDeps(t)
	signer := auth.NewJWTService(linkTestSecret, time.Hour, time.Hour)
	users := fakeUsers{map[int]*models.User{householdUserID: {ID: householdUserID, Role: "user", Enabled: true}}}
	tokens := linkTokens{fake: fakeTokens{map[string]*auth.Claims{
		householdToken: {UserID: householdUserID, Role: "user", SessionID: "s5", TokenType: auth.TokenTypeAccess},
	}}, jwt: signer}
	deps.Auth = apimw.NewAuthMiddleware(tokens, fakeSessions{map[string]string{"s5": "user"}}, fakeAPIKeys{}, users)
	streamGate := 0
	deps.StreamTokens = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			streamGate++
			next.ServeHTTP(w, r)
		})
	}
	files := new(linkFiles)
	dl := handlers.NewDownloadHandler(files)
	dl.SetDirectDownloadLinks(signer)
	deps.DirectDownloads = &DirectDownloadHandlers{Original: http.HandlerFunc(dl.HandleDirectDownload), Proxy: http.HandlerFunc(dl.HandleDirectDownloadViaProxy)}
	deps.DirectDownloadLinks = dl
	h := newTestHandler(t, deps)

	link := mintLink(t, h, "42", kidHeaders)
	for _, raw := range []string{link.URL, link.ProxyURL} {
		before := streamGate
		res := do(t, h, http.MethodGet, raw, "", nil)
		if res.Code != http.StatusOK || res.Body.String() != "0123456789" {
			t.Fatal(raw, res.Code, res.Body)
		}
		if files.access.ProfileID != "p-kid" {
			t.Fatalf("served as %+v", files.access)
		}
		if streamGate == before {
			t.Fatal("the stream-token gate no longer runs on the download route")
		}
	}
	// Without a link the route still needs an account credential.
	requireProblem(t, do(t, h, http.MethodGet, Prefix+directDownloadPath+"?file_id=42", "", nil), TypeAuthenticationRequired)
}
