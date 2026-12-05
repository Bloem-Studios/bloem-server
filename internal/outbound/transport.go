package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

type resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type dialContext func(ctx context.Context, network, address string) (net.Conn, error)

type clientOptions struct {
	resolver resolver
	dial     dialContext
	timeout  time.Duration
}

// Option configures a Client without weakening its destination policy.
type Option func(*clientOptions)

// WithResolver supplies the resolver used for destination validation. It is
// primarily useful for deterministic tests and controlled resolver stacks.
func WithResolver(value resolver) Option {
	return func(options *clientOptions) {
		if value != nil {
			options.resolver = value
		}
	}
}

// WithTimeout sets the total request timeout. Zero leaves the standard
// timeout in place.
func WithTimeout(value time.Duration) Option {
	return func(options *clientOptions) {
		if value > 0 {
			options.timeout = value
		}
	}
}

// Client couples URL validation, DNS resolution, and dialing. The transport
// dials only an address from the exact answer set it validated, and re-checks
// the destination policy on every HTTP round trip so dynamic private-access
// toggles take effect immediately even on pooled keep-alive/HTTP2 connections.
type Client struct {
	policy    Policy
	resolver  resolver
	transport *http.Transport
	http      *http.Client

	mu          sync.Mutex
	lastPrivate bool
}

// NewClient constructs an outbound client for one immutable policy.
func NewClient(policy Policy, options ...Option) *Client {
	configuration := clientOptions{
		resolver: net.DefaultResolver,
		timeout:  30 * time.Second,
	}
	client := &Client{policy: policy}
	baseDialer := &net.Dialer{
		Timeout:        10 * time.Second,
		ControlContext: client.control,
	}
	configuration.dial = baseDialer.DialContext
	for _, option := range options {
		option(&configuration)
	}
	client.resolver = configuration.resolver

	client.transport = &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     true,
		DialContext:           client.validatedDial(configuration.resolver, configuration.dial),
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: configuration.timeout,
	}
	client.http = &http.Client{
		Timeout:   configuration.timeout,
		Transport: guardedRoundTripper{client: client},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if policy.MaxRedirects >= 0 && len(via) > policy.MaxRedirects {
				return fmt.Errorf("outbound: too many redirects")
			}
			return policy.validateURL(request.URL)
		},
	}
	return client
}

type guardedRoundTripper struct {
	client *Client
}

func (rt guardedRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	if request == nil || request.URL == nil {
		return nil, fmt.Errorf("outbound: request is required")
	}
	if err := rt.client.policy.validateURL(request.URL); err != nil {
		return nil, err
	}
	if !rt.client.checkPrivateAllowed() {
		if err := rt.client.validateHost(request.Context(), request.URL.Hostname()); err != nil {
			return nil, err
		}
	}
	return rt.client.transport.RoundTrip(request)
}

func (c *Client) checkPrivateAllowed() bool {
	allow := c.policy.privateAllowed()
	c.mu.Lock()
	dropIdle := c.lastPrivate && !allow
	c.lastPrivate = allow
	c.mu.Unlock()
	if dropIdle && c.transport != nil {
		c.transport.CloseIdleConnections()
	}
	return allow
}

func (c *Client) validateHost(ctx context.Context, host string) error {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if blockedHostName(host) {
		return ErrPrivateDestination
	}
	addresses, err := resolve(ctx, c.resolver, host)
	if err != nil {
		return err
	}
	if len(addresses) == 0 {
		return fmt.Errorf("outbound: destination has no addresses")
	}
	for _, address := range addresses {
		if !c.policy.addressAllowed(address) {
			return ErrPrivateDestination
		}
	}
	return nil
}

func (c *Client) control(_ context.Context, _, address string, _ syscall.RawConn) error {
	addrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return ErrPrivateDestination
	}
	if !c.policy.addressAllowed(addrPort.Addr()) {
		return ErrPrivateDestination
	}
	return nil
}

// HTTPClient exposes the guarded standard-library client for callers that
// need streaming request/response handling.
func (c *Client) HTTPClient() *http.Client {
	return c.http
}

// Do validates the initial URL before the standard client handles it. Redirect
// URLs are validated independently by CheckRedirect.
func (c *Client) Do(request *http.Request) (*http.Response, error) {
	if request == nil {
		return nil, fmt.Errorf("outbound: request is required")
	}
	if err := c.policy.validateURL(request.URL); err != nil {
		return nil, err
	}
	return c.http.Do(request)
}

// Validate checks a URL and its complete current DNS answer set without
// issuing a request. Delivery still repeats validation in the dialer so this
// method is suitable for registration-time feedback, not authorization.
func (c *Client) Validate(ctx context.Context, target *url.URL) error {
	if err := c.policy.validateURL(target); err != nil {
		return err
	}
	if c.policy.privateAllowed() {
		return nil
	}
	addresses, err := resolve(ctx, c.resolver, target.Hostname())
	if err != nil {
		return err
	}
	if len(addresses) == 0 {
		return fmt.Errorf("outbound: destination has no addresses")
	}
	for _, address := range addresses {
		if !c.policy.addressAllowed(address) {
			return ErrPrivateDestination
		}
	}
	return nil
}

func (c *Client) validatedDial(resolver resolver, dial dialContext) dialContext {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("outbound: split destination: %w", err)
		}
		allowPrivate := c.checkPrivateAllowed()
		if !allowPrivate && blockedHostName(host) {
			return nil, ErrPrivateDestination
		}
		addresses, err := resolve(ctx, resolver, host)
		if err != nil {
			return nil, err
		}
		if len(addresses) == 0 {
			return nil, fmt.Errorf("outbound: destination has no addresses")
		}
		for _, candidate := range addresses {
			if !allowPrivate && !c.policy.addressAllowed(candidate) {
				return nil, ErrPrivateDestination
			}
		}
		var errs []error
		for _, candidate := range addresses {
			selected := candidate.WithZone("").Unmap()
			conn, dialErr := dial(ctx, network, net.JoinHostPort(selected.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			errs = append(errs, dialErr)
		}
		return nil, errors.Join(errs...)
	}
}

func resolve(ctx context.Context, resolver resolver, host string) ([]netip.Addr, error) {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if literal, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{literal.WithZone("").Unmap()}, nil
	}
	addresses, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("outbound: resolve %q: %w", host, err)
	}
	return addresses, nil
}
