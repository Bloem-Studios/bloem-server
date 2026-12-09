package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/auth"
)

// A request that leaves out X-Profile-Id is refused with Silo's 400 when the
// household's profiles sit in other access groups than the account, so it
// cannot resolve through the wider account group. Named profiles and API keys
// go on to Silo's gate; a failed lookup fails closed.
func TestBloemHouseholdGroupGate(t *testing.T) {
	siloRan := false
	silo := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			siloRan = true
			next.ServeHTTP(w, r)
		})
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

	for _, tc := range []struct {
		name      string
		differ    HouseholdGroupsDiffer
		profileID string
		tokenType string
		want      int
		wantSilo  bool
	}{
		{name: "groups differ, no profile", differ: func(context.Context, int) (bool, error) { return true, nil }, want: http.StatusBadRequest},
		{name: "groups match, no profile", differ: func(context.Context, int) (bool, error) { return false, nil }, want: http.StatusNoContent, wantSilo: true},
		{name: "named profile", differ: func(context.Context, int) (bool, error) { return true, nil }, profileID: "child", want: http.StatusNoContent, wantSilo: true},
		{name: "api key", differ: func(context.Context, int) (bool, error) { return true, nil }, tokenType: auth.TokenTypeAPIKey, want: http.StatusNoContent, wantSilo: true},
		{name: "lookup fails", differ: func(context.Context, int) (bool, error) { return false, errors.New("db down") }, want: http.StatusInternalServerError},
		{name: "no lookup", want: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			siloRan = false
			req := httptest.NewRequest(http.MethodGet, "/api/v2/direct-download/x", nil)
			if tc.profileID != "" {
				req.Header.Set("X-Profile-Id", tc.profileID)
			}
			req = req.WithContext(SetClaims(req.Context(), &auth.Claims{UserID: 7, SessionID: "login-1", TokenType: tc.tokenType}))
			rec := httptest.NewRecorder()
			BloemHouseholdGroupGate(tc.differ, silo)(ok).ServeHTTP(rec, req)
			if rec.Code != tc.want || siloRan != tc.wantSilo {
				t.Fatalf("status=%d silo=%v body=%s, want %d silo=%v", rec.Code, siloRan, rec.Body.String(), tc.want, tc.wantSilo)
			}
		})
	}
}
