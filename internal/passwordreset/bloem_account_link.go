package passwordreset

// Bloem-owned. A self-requested reset link is built for the account's own
// organization, not for the domain the anonymous request arrived on.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/orgdomains"
)

// accountOrganizationReader finds the organization an account's reset link and
// email are presented for.
type accountOrganizationReader interface {
	accountOrganization(ctx context.Context, userID int) (uuid.UUID, error)
}

// accountOrganization is the account's organization: its active membership,
// else any membership, else the deployment default organization, whose
// presentation is the platform's own public URL and branding.
func (r *Repository) accountOrganization(ctx context.Context, userID int) (uuid.UUID, error) {
	var org uuid.UUID
	if err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(
			(SELECT m.organization_id FROM organization_memberships m
			 WHERE m.account_id = $1
			 ORDER BY (m.status = 'active') DESC, m.created_at, m.id
			 LIMIT 1),
			(SELECT o.id FROM organizations o WHERE o.is_default))`, userID).Scan(&org); err != nil {
		return uuid.Nil, fmt.Errorf("finding account %d's organization: %w", userID, err)
	}
	if org == uuid.Nil {
		return uuid.Nil, fmt.Errorf("finding account %d's organization: none", userID)
	}
	return org, nil
}

// bloemAccountLinkContext names the account's own organization in ctx, so the
// link host and branding of a self-requested reset follow the account
// (orgdomains.OrganizationFor prefers it over the request's domain). The
// request may arrive on any organization's registered domain; a link on
// another organization's domain would hand the bearer token in its fragment
// to whoever serves that domain. When the lookup fails nothing is sent.
// Storage that cannot name an organization (Silo's test doubles; NewService
// always stores a *Repository) keeps Silo's behavior.
func (s *Service) bloemAccountLinkContext(ctx context.Context, userID int) (context.Context, error) {
	reader, ok := s.repo.(accountOrganizationReader)
	if !ok {
		return ctx, nil
	}
	org, err := reader.accountOrganization(ctx, userID)
	if err != nil {
		return ctx, err
	}
	return orgdomains.WithOrganization(ctx, org), nil
}
