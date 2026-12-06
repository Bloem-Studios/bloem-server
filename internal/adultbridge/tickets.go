package adultbridge

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	ticketTokenBytes  = 32
	defaultMaxTickets = 4096
)

// ErrTicketStoreFull is returned when the in-memory ticket store reaches its
// bounded capacity with active non-expired tickets.
var ErrTicketStoreFull = errors.New("adultbridge: ticket store capacity reached")

// LaunchTicket holds the short-lived, single-use SSO handoff payload issued by Bloem.
type LaunchTicket struct {
	OrganizationID string
	AccountID      int
	ProfileID      string
	DisplayName    string
	UnlockedRev    int64
	IssuedAt       time.Time
	ExpiresAt      time.Time
}

// MemoryTicketStore stores single-use launch tickets in bounded memory with
// race-safe atomic consumption and expired entry pruning.
type MemoryTicketStore struct {
	mu         sync.Mutex
	ttl        time.Duration
	now        func() time.Time
	maxEntries int
	tickets    map[string]LaunchTicket
}

// NewMemoryTicketStore creates a bounded in-memory store for single-use launch tickets.
// Non-positive TTL values default to DefaultTicketTTL; values above MaxTicketTTL are clamped.
func NewMemoryTicketStore(ttl time.Duration, now func() time.Time) *MemoryTicketStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryTicketStore{
		ttl:        clampTicketTTL(ttl),
		now:        now,
		maxEntries: defaultMaxTickets,
		tickets:    make(map[string]LaunchTicket),
	}
}

// Issue stores a new single-use launch ticket and returns its 32-byte base64url token.
func (s *MemoryTicketStore) Issue(ticket LaunchTicket) (string, error) {
	token, err := generateTicketToken()
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	s.pruneExpiredLocked(now)
	if len(s.tickets) >= s.maxEntries {
		return "", ErrTicketStoreFull
	}

	ticket.IssuedAt = now
	ticket.ExpiresAt = now.Add(s.ttl)
	s.tickets[token] = ticket
	return token, nil
}

// Consume atomically retrieves and deletes a launch ticket. It returns false
// when the token is unknown, already consumed, or expired.
func (s *MemoryTicketStore) Consume(token string) (LaunchTicket, bool) {
	if token == "" {
		return LaunchTicket{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ticket, ok := s.tickets[token]
	if !ok {
		return LaunchTicket{}, false
	}
	delete(s.tickets, token)

	if !s.now().UTC().Before(ticket.ExpiresAt) {
		return LaunchTicket{}, false
	}
	return ticket, true
}

func (s *MemoryTicketStore) pruneExpiredLocked(now time.Time) {
	for token, ticket := range s.tickets {
		if !now.Before(ticket.ExpiresAt) {
			delete(s.tickets, token)
		}
	}
}

func generateTicketToken() (string, error) {
	var raw [ticketTokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("adultbridge: generate ticket token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
