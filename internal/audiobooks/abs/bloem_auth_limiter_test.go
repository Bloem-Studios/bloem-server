package abs

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/clientip"
)

// The ABS sign-in and refresh budget belongs to the client, as the trusted
// proxy resolver finds it: one listener spending its budget behind a shared
// reverse proxy does not lock out the others behind it. A client rotating
// forwarding headers through that proxy is still held by the peer's looser
// shared budget, and a peer outside the trusted proxies keeps one budget
// whatever it forwards.
func TestABSAuthLimiterKeysTheResolvedClient(t *testing.T) {
	_, trusted, _ := net.ParseCIDR("10.0.0.0/8")
	limiter := NewLoginLimiter()
	defer limiter.Stop()
	h := &Handler{deps: Dependencies{LoginLimiter: limiter}}
	var code int
	handler := clientip.Middleware(clientip.NewResolver([]*net.IPNet{trusted}))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code = http.StatusOK
		if !h.allowAuthAttempt(w, r) {
			code = http.StatusTooManyRequests
		}
	}))
	attempt := func(peer, forwardedFor string) int {
		r := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
		r.RemoteAddr = peer + ":40000"
		if forwardedFor != "" {
			r.Header.Set("X-Forwarded-For", forwardedFor)
		}
		handler.ServeHTTP(httptest.NewRecorder(), r)
		return code
	}

	// Client A behind the trusted proxy spends its whole budget.
	for i := range loginLimitBurst {
		if got := attempt("10.0.0.1", "203.0.113.1"); got != http.StatusOK {
			t.Fatalf("client A attempt %d = %d, want 200", i+1, got)
		}
	}
	if got := attempt("10.0.0.1", "203.0.113.1"); got != http.StatusTooManyRequests {
		t.Fatalf("client A over its budget = %d, want 429", got)
	}
	// Client B behind the same proxy is not locked out.
	if got := attempt("10.0.0.1", "198.51.100.2"); got != http.StatusOK {
		t.Fatalf("client B behind the same proxy = %d, want 200", got)
	}

	// Rotating forwarded addresses through one trusted peer is capped by the
	// peer's shared budget.
	allowed := 0
	for i := range loginLimitBurst * loginPeerBudgetMultiplier * 2 {
		if attempt("10.0.0.9", net.IPv4(192, 0, 2, byte(i%250)).String()+","+net.IPv4(198, 18, byte(i/250), byte(i%250)).String()) == http.StatusOK {
			allowed++
		}
	}
	if peerBudget := loginLimitBurst * loginPeerBudgetMultiplier; allowed > peerBudget {
		t.Fatalf("rotating clients behind one peer got %d attempts, want at most %d", allowed, peerBudget)
	}

	// An untrusted peer's forwarding headers buy nothing.
	allowed = 0
	for i := range loginLimitBurst + 5 {
		if attempt("192.0.2.50", net.IPv4(203, 0, 113, byte(i)).String()) == http.StatusOK {
			allowed++
		}
	}
	if allowed > loginLimitBurst {
		t.Fatalf("untrusted peer got %d attempts, want at most %d", allowed, loginLimitBurst)
	}
}
