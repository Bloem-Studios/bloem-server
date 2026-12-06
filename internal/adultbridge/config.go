// Package adultbridge implements Bloem's default-deny authority gatekeeper and
// one-time SSO launch ticket engine for the federated adult sidecar bridge.
package adultbridge

import (
	"crypto/subtle"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// DefaultTicketTTL is the default lifetime of a one-time SSO launch ticket.
	DefaultTicketTTL = 30 * time.Second
	// MaxTicketTTL is the hard upper bound for a one-time SSO launch ticket TTL.
	MaxTicketTTL = 60 * time.Second
	// DefaultIntrospectTTL is the default introspection TTL.
	DefaultIntrospectTTL = 30 * time.Second
	// MinBridgeSecretLen is the minimum byte length required for BridgeSecret.
	MinBridgeSecretLen = 32

	envInternalURL  = "BLOEM_ADULT_INTERNAL_URL"
	envPublicOrigin = "BLOEM_ADULT_PUBLIC_ORIGIN"
	envBridgeSecret = "BLOEM_ADULT_BRIDGE_SECRET" //nolint:gosec // environment variable name, not a credential
)

var (
	// ErrInvalidPublicOrigin indicates a malformed or disallowed public origin.
	ErrInvalidPublicOrigin = errors.New("adultbridge: invalid public origin")
	// ErrEmptyTicket indicates an empty SSO launch ticket token.
	ErrEmptyTicket = errors.New("adultbridge: launch ticket must not be empty")
)

// Config holds runtime configuration for the federated adult sidecar bridge.
type Config struct {
	InternalURL   string
	PublicOrigin  string
	BridgeSecret  string
	TicketTTL     time.Duration
	IntrospectTTL time.Duration
}

// LoadConfigFromEnv builds a Config from environment variables with safe default TTLs.
func LoadConfigFromEnv() Config {
	return Config{
		InternalURL:   strings.TrimSpace(os.Getenv(envInternalURL)),
		PublicOrigin:  strings.TrimSpace(os.Getenv(envPublicOrigin)),
		BridgeSecret:  strings.TrimSpace(os.Getenv(envBridgeSecret)),
		TicketTTL:     DefaultTicketTTL,
		IntrospectTTL: DefaultIntrospectTTL,
	}
}

// Enabled reports whether the adult sidecar bridge has a valid, complete configuration.
func (c Config) Enabled() bool {
	if !validateInternalURL(c.InternalURL) {
		return false
	}
	if _, err := normalizePublicOrigin(c.PublicOrigin); err != nil {
		return false
	}
	trimmedSecret := strings.TrimSpace(c.BridgeSecret)
	return len(trimmedSecret) >= MinBridgeSecretLen && trimmedSecret == c.BridgeSecret
}

// ValidateBridgeSecret compares a presented bridge secret in constant time.
// It returns false when the bridge is disabled or the presented secret is empty.
func (c Config) ValidateBridgeSecret(presented string) bool {
	if !c.Enabled() || presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.BridgeSecret), []byte(presented)) == 1
}

// EffectiveTicketTTL returns TicketTTL bounded to (0, MaxTicketTTL], defaulting to DefaultTicketTTL.
func (c Config) EffectiveTicketTTL() time.Duration {
	return clampTicketTTL(c.TicketTTL)
}

// EffectiveIntrospectTTL returns IntrospectTTL or DefaultIntrospectTTL when non-positive.
func (c Config) EffectiveIntrospectTTL() time.Duration {
	if c.IntrospectTTL <= 0 {
		return DefaultIntrospectTTL
	}
	return c.IntrospectTTL
}

// BuildLaunchURL constructs the sidecar SSO launch URL using a URL fragment
// ({publicOrigin}/sso#ticket=...) so launch tickets are never logged in proxy
// query strings.
func BuildLaunchURL(publicOrigin, ticket string) (string, error) {
	origin, err := normalizePublicOrigin(publicOrigin)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(ticket) == "" {
		return "", ErrEmptyTicket
	}
	return origin + "/sso#ticket=" + url.QueryEscape(ticket), nil
}

func clampTicketTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return DefaultTicketTTL
	}
	if ttl > MaxTicketTTL {
		return MaxTicketTTL
	}
	return ttl
}

func normalizePublicOrigin(raw string) (string, error) {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.Contains(raw, "#") {
		return "", ErrInvalidPublicOrigin
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", ErrInvalidPublicOrigin
	}
	if u.Path != "" && u.Path != "/" {
		return "", ErrInvalidPublicOrigin
	}
	host := u.Hostname()
	if host == "" || u.Host == "" {
		return "", ErrInvalidPublicOrigin
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (scheme != "http" || !isLocalDevHost(host)) {
		return "", ErrInvalidPublicOrigin
	}
	return scheme + "://" + u.Host, nil
}

func validateInternalURL(raw string) bool {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return u.Hostname() != "" && u.Host != ""
}

func isLocalDevHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1"
}
