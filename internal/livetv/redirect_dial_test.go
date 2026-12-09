package livetv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// A connection marked public-only refuses a private resolved address whatever
// name it was dialed by; an unmarked one (a LAN tuner origin) keeps working.
func TestMediaDialControlRefusesPrivateAddressesOnlyWhenMarked(t *testing.T) {
	marked := withPublicOnlyDial(t.Context())
	for _, address := range []string{"10.0.0.5:80", "192.168.1.10:5004", "100.64.0.1:80", "[fd00::1]:80", "[64:ff9b::a00:5]:80"} {
		if err := mediaDialControl(marked, "tcp", address, nil); err == nil || !strings.Contains(err.Error(), "private") {
			t.Errorf("marked dial to %s = %v, want private address refusal", address, err)
		}
		if err := mediaDialControl(t.Context(), "tcp", address, nil); err != nil {
			t.Errorf("unmarked dial to %s = %v, want allowed", address, err)
		}
	}
	if err := mediaDialControl(marked, "tcp", "203.0.113.10:80", nil); err != nil {
		t.Errorf("marked dial to a public address = %v", err)
	}
}

// The redirect checks must carry the public-only mark to the dial of a
// cross-host hop: a Location host name that resolves to a private address
// passes the lexical check, so only the dial can refuse it.
func TestCrossHostRedirectMarksTheDial(t *testing.T) {
	allowLoopbackMediaFetch(t)
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	_, targetPort, _ := net.SplitHostPort(strings.TrimPrefix(target.URL, "http://"))

	var origin *httptest.Server
	origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			// A host name, not an IP literal: lexically it is not private.
			http.Redirect(w, r, "http://localhost:"+targetPort+"/internal", http.StatusFound)
		case "/same":
			http.Redirect(w, r, origin.URL+"/ok", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(origin.Close)

	for name, check := range map[string]func(*http.Request, []*http.Request) error{
		"xtream": xtreamCheckRedirect,
		"probe":  probeCheckRedirect,
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var markedDials []string
			dialer := &net.Dialer{
				Timeout: 5 * time.Second,
				ControlContext: func(ctx context.Context, network, address string, c syscall.RawConn) error {
					if publicOnlyDial(ctx) {
						mu.Lock()
						markedDials = append(markedDials, address)
						mu.Unlock()
						// Stands in for a private resolved address.
						return errors.New("livetv dial: private address is not allowed")
					}
					return mediaDialControl(ctx, network, address, c)
				},
			}
			client := &http.Client{
				Transport:     &http.Transport{DialContext: dialer.DialContext},
				CheckRedirect: check,
			}
			t.Cleanup(client.CloseIdleConnections)
			before := targetHits.Load()

			resp, err := client.Get(origin.URL + "/same")
			if err != nil {
				t.Fatalf("same-host redirect: %v", err)
			}
			_ = resp.Body.Close()
			mu.Lock()
			sameMarked := len(markedDials)
			mu.Unlock()
			if sameMarked != 0 {
				t.Fatalf("same-host hop dialed public-only: %v", markedDials)
			}

			resp, err = client.Get(origin.URL + "/cross")
			if err == nil {
				_ = resp.Body.Close()
				t.Fatal("cross-host redirect to a private address was followed")
			}
			if targetHits.Load() != before {
				t.Fatal("cross-host redirect reached the private target")
			}
			mu.Lock()
			defer mu.Unlock()
			if len(markedDials) == 0 {
				t.Fatal("cross-host hop was not dialed public-only")
			}
		})
	}
}
