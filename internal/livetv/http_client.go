package livetv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

const (
	mediaFetchTimeout   = 30 * time.Second
	mediaFetchRedirects = 3
)

// publicOnlyDialKey marks a request whose connection must not reach a private
// address. A redirect check sets it on a cross-host hop, so the rule holds for
// the address a host name resolves to, not only for an IP literal in Location.
type publicOnlyDialKey struct{}

func withPublicOnlyDial(ctx context.Context) context.Context {
	return context.WithValue(ctx, publicOnlyDialKey{}, true)
}

func publicOnlyDial(ctx context.Context) bool {
	publicOnly, _ := ctx.Value(publicOnlyDialKey{}).(bool)
	return publicOnly
}

// mediaDialControl checks the resolved address of every Live TV connection.
// Loopback, link-local and metadata addresses are always refused; private,
// ULA and CGNAT addresses only on a connection marked withPublicOnlyDial.
func mediaDialControl(ctx context.Context, _, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("livetv dial: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("livetv dial: invalid address %q", address)
	}
	if isBlockedMetadataIP(ip) {
		return errors.New("livetv dial: metadata addresses are not allowed")
	}
	if isBlockedMediaIP(ip) {
		return errors.New("livetv dial: address is not allowed")
	}
	if publicOnlyDial(ctx) {
		if addr, ok := netip.AddrFromSlice(ip); ok && isPrivateMediaAddr(addr) {
			return errors.New("livetv dial: private address is not allowed")
		}
	}
	return nil
}

func newMediaTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:        5 * time.Second,
		ControlContext: mediaDialControl,
	}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: mediaFetchTimeout,
	}
}

func mediaCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= mediaFetchRedirects {
		return errors.New("too many redirects")
	}
	if err := ValidateMediaFetchURL(req.URL.String()); err != nil {
		return err
	}
	return nil
}

// NewMediaHTTPClient builds an HTTP client for tuner/guide metadata fetches.
// Private LAN destinations are allowed (HDHomeRun), but cloud-metadata IPs are
// blocked at dial time and redirects are re-validated + bounded.
// Do not use this client for long-lived MPEG-TS proxying — Client.Timeout would
// cut the body mid-stream; use NewStreamHTTPClient instead.
func NewMediaHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       mediaFetchTimeout,
		Transport:     newMediaTransport(),
		CheckRedirect: mediaCheckRedirect,
	}
}

// NewStreamHTTPClient builds an HTTP client for long-lived live stream proxying.
// It keeps dial/header/redirect safeguards from NewMediaHTTPClient but omits
// Client.Timeout so active MPEG-TS body reads are not terminated early.
func NewStreamHTTPClient() *http.Client {
	return &http.Client{
		Transport:     newMediaTransport(),
		CheckRedirect: mediaCheckRedirect,
	}
}
