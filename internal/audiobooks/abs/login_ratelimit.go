package abs

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/Silo-Server/silo-server/internal/clientip"
	"github.com/Silo-Server/silo-server/internal/netaccess"
	"github.com/Silo-Server/silo-server/internal/ratelimit"
)

// loginLimitBurst caps the number of body-creds /login attempts a single
// source IP can make in quick succession. The token bucket refills at
// loginLimitPerToken (10/min ≈ one every 6s), so a bursty client can spend
// the burst and then must wait. Tuned to be invisible to legitimate listeners
// (who attempt login once and succeed) while making credential-stuffing
// expensive.
const (
	loginLimitBurst    = 10
	loginLimitPerToken = 6 * time.Second
	loginLimitIdle     = 10 * time.Minute
	loginLimitGCEvery  = 5 * time.Minute
	// loginPeerBudgetMultiplier sizes the budget every forwarded client behind
	// one transport peer shares, in client budgets, as the native listener's
	// sign-in limiter does: a reverse proxy fronting many listeners needs more
	// than one client's allowance, and a client rotating forwarding headers
	// gets no more than this.
	loginPeerBudgetMultiplier = 10
)

type loginLimiterEntry struct {
	limiter *rate.Limiter
	last    time.Time
}

// LoginLimiter is a process-local per-IP rate limiter for the standalone-port
// body-creds login path. The header-authenticated path is never gated here —
// that traffic comes from the trusted silo host proxy.
//
// Construct one per process (in server wiring) and inject via
// Dependencies.LoginLimiter. Constructing one per Handler would leak a
// janitor goroutine on every reconfigure.
type LoginLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*loginLimiterEntry
	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewLoginLimiter builds a limiter and starts its background janitor. The
// janitor exits when Stop() is called.
func NewLoginLimiter() *LoginLimiter {
	l := &LoginLimiter{
		buckets: make(map[string]*loginLimiterEntry),
		stopCh:  make(chan struct{}),
	}
	go l.janitor()
	return l
}

// Stop terminates the janitor goroutine. Safe to call multiple times.
func (l *LoginLimiter) Stop() { l.stopOnce.Do(func() { close(l.stopCh) }) }

func (l *LoginLimiter) allow(key string) bool {
	return l.allowAt(key, loginLimitPerToken, loginLimitBurst)
}

// allowPeer spends the looser budget that every forwarded client behind one
// transport peer shares (loginPeerBudgetMultiplier client budgets).
func (l *LoginLimiter) allowPeer(key string) bool {
	return l.allowAt(key, loginLimitPerToken/loginPeerBudgetMultiplier, loginLimitBurst*loginPeerBudgetMultiplier)
}

func (l *LoginLimiter) allowAt(key string, every time.Duration, burst int) bool {
	if key == "" {
		return true
	}
	l.mu.Lock()
	e, ok := l.buckets[key]
	if !ok {
		e = &loginLimiterEntry{
			limiter: rate.NewLimiter(rate.Every(every), burst),
		}
		l.buckets[key] = e
	}
	e.last = time.Now()
	lim := e.limiter
	l.mu.Unlock()
	return lim.Allow()
}

func (l *LoginLimiter) janitor() {
	ticker := time.NewTicker(loginLimitGCEvery)
	defer ticker.Stop()
	for {
		select {
		case <-l.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-loginLimitIdle)
			l.mu.Lock()
			for k, e := range l.buckets {
				if e.last.Before(cutoff) {
					delete(l.buckets, k)
				}
			}
			l.mu.Unlock()
		}
	}
}

// clientIP returns the rate-limit key for a request. The standalone listener
// is public, so spoofable forwarding headers are deliberately ignored: the key
// is always the transport peer, an IPv6 peer by its /64 as on the native
// listener (ratelimit.SourceKey).
//
// r.RemoteAddr is not that peer once clientip.Middleware has run — it has been
// replaced with the header-derived viewer address, which an attacker fronted by
// any trusted proxy (including Docker's bridge) can rotate per request to get a
// fresh bucket. PeerFromContext carries the pre-overwrite address for exactly
// this case; RemoteAddr is only correct when the middleware is absent.
func clientIP(r *http.Request) string {
	addr := r.RemoteAddr
	if peer := clientip.PeerFromContext(r.Context()); peer != "" {
		addr = peer
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ratelimit.SourceKey(addr)
	}
	return ratelimit.SourceKey(host)
}

// authAttemptKeys returns the budgets an ABS sign-in, token refresh or
// password change spends. The client's own budget is keyed by the address the
// trusted-proxy resolver found (clientip.FromContext), so listeners behind one
// reverse proxy or edge no longer share one small budget; a peer outside the
// trusted proxies resolves to itself. When that address came from forwarding
// headers, the request also spends peer, the looser budget all clients behind
// that transport peer share, so a client that can rotate forwarding headers
// (behind Docker's userland proxy, say) gains at most that. A request through a
// network access ingress counts by the peer its provider vouched for, as
// password sign-in does, and spends no peer budget: the provider writes those
// headers itself. Without the clientip middleware the key is clientIP's.
func authAttemptKeys(r *http.Request) (client, peer string) {
	ctx := r.Context()
	if path := netaccess.PathFromContext(ctx); !path.IsDefault() {
		if path.Peer.IsValid() {
			return "overlay:" + strconv.Itoa(path.InstallationID) + ":" + ratelimit.SourceKey(path.Peer.String()), ""
		}
		return clientIP(r), ""
	}
	resolved := clientip.FromContext(ctx)
	if resolved == "" {
		return clientIP(r), ""
	}
	client = ratelimit.SourceKey(resolved)
	if peerIP := clientip.PeerIP(ctx); peerIP != "" && peerIP != resolved {
		peer = "peer:" + ratelimit.SourceKey(peerIP)
	}
	return client, peer
}
