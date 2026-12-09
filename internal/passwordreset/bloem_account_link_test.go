package passwordreset

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/orgdomains"
)

// orgRepo is fakeRepo that names each account's organization.
type orgRepo struct {
	fakeRepo
	org uuid.UUID
	err error
}

func (r *orgRepo) accountOrganization(context.Context, int) (uuid.UUID, error) {
	return r.org, r.err
}

// orgSettings answers server.public_url for the organization presentation
// follows (orgdomains.OrganizationFor), as the organization-domain settings
// overlay does.
type orgSettings struct {
	hosts map[uuid.UUID]string
}

func (s orgSettings) Get(ctx context.Context, key string) (string, error) {
	switch key {
	case SettingSelfService:
		return "true", nil
	case "server.public_url":
		if org, ok := orgdomains.OrganizationFor(ctx); ok {
			if host, ok := s.hosts[org]; ok {
				return "https://" + host, nil
			}
		}
		return "https://platform.example.test", nil
	}
	return "", nil
}

// A self-service reset asked for on organization A's domain, for an account of
// organization B, carries a link on B's domain: the requester picks the host,
// so the link must not follow it.
func TestSelfServiceResetLinkFollowsTheAccountsOrganization(t *testing.T) {
	orgA, orgB := uuid.New(), uuid.New()
	settings := orgSettings{hosts: map[uuid.UUID]string{orgA: "a.example.test", orgB: "b.example.test"}}
	requestOnA := orgdomains.WithRequestOrganization(context.Background(), orgA)

	repo := &orgRepo{org: orgB}
	sender := &fakeMail{enabled: true}
	s := newTestService(&repo.fakeRepo, sender, nil)
	s.repo, s.settings = repo, settings
	if err := s.Request(requestOnA, "alice"); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	if body := sender.sent[0].TextBody; !strings.Contains(body, "https://b.example.test/reset-password#") || strings.Contains(body, "a.example.test") {
		t.Fatalf("link not on the account's organization domain:\n%s", body)
	}

	// Without the account's organization nothing is sent.
	failing := &orgRepo{err: errors.New("db down")}
	sender = &fakeMail{enabled: true}
	s = newTestService(&failing.fakeRepo, sender, nil)
	s.repo, s.settings = failing, settings
	if err := s.Request(requestOnA, "alice"); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 0 || len(failing.requested) != 0 {
		t.Fatalf("sent %d emails and stored %d links after a failed organization lookup, want none", len(sender.sent), len(failing.requested))
	}
}
