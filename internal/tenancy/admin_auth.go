package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AdminContextAuthorization carries the live account, login session,
// organization, and membership state loaded in a single SQL round-trip for
// administrative context authorization.
type AdminContextAuthorization struct {
	AccountFound         bool
	AccountEnabled       bool
	AccountIncarnationID uuid.UUID
	PlatformAdmin        bool

	SessionActive  bool
	SessionPurpose string

	OrganizationFound   bool
	OrganizationID      uuid.UUID
	OrganizationStatus  OrganizationStatus
	OrganizationOwnerID *int
	OrganizationDefault bool
	PolicyRevision      int64

	MembershipFound          bool
	MembershipID             uuid.UUID
	MembershipOrganizationID uuid.UUID
	MembershipAccountID      int
	MembershipStatus         MembershipStatus
	LegacyRole               string
	SecurityRevision         int64
}

// AuthorizeAdminContext fetches live account standing, login session state,
// platform-admin eligibility, and (for organization scope with a non-nil
// orgID) organization and membership authorization state in one SQL round-trip.
func (s *Store) AuthorizeAdminContext(
	ctx context.Context,
	accountID int,
	sessionID string,
	scope string,
	orgID uuid.UUID,
) (AdminContextAuthorization, error) {
	if s == nil || s.pool == nil {
		return AdminContextAuthorization{}, ErrTenantUnavailable
	}
	if accountID <= 0 {
		return AdminContextAuthorization{}, nil
	}

	var orgParam *uuid.UUID
	if scope == "organization" && orgID != uuid.Nil {
		id := orgID
		orgParam = &id
	}

	return scanAdminContextAuthorization(s.pool.QueryRow(ctx, `
		SELECT
			u.account_incarnation_id,
			u.enabled,
			u.role,
			(s.id IS NOT NULL) AS session_active,
			COALESCE(s.purpose, '') AS session_purpose,
			o.id,
			o.status,
			o.owner_account_id,
			o.policy_revision,
			o.is_default,
			m.id,
			m.organization_id,
			m.account_id,
			m.status,
			m.legacy_role,
			m.security_revision
		FROM users u
		LEFT JOIN auth_sessions s
			ON $2 <> ''
			AND s.id = $2
			AND s.user_id = u.id
			AND s.revoked_at IS NULL
			AND s.expires_at > NOW()
			AND s.impersonator_user_id IS NULL
		LEFT JOIN organizations o
			ON $3::uuid IS NOT NULL
			AND o.id = $3
		LEFT JOIN organization_memberships m
			ON o.id IS NOT NULL
			AND m.organization_id = o.id
			AND m.account_id = u.id
		WHERE u.id = $1`,
		accountID, sessionID, orgParam))
}

func scanAdminContextAuthorization(row rowScanner) (AdminContextAuthorization, error) {
	var (
		incarnationID  uuid.UUID
		accountEnabled bool
		accountRole    string
		sessionActive  bool
		sessionPurpose string

		orgID          *uuid.UUID
		orgStatus      *OrganizationStatus
		orgOwnerID     *int
		policyRevision *int64
		orgDefault     *bool

		membershipID        *uuid.UUID
		membershipOrgID     *uuid.UUID
		membershipAccountID *int
		membershipStatus    *MembershipStatus
		legacyRole          *string
		securityRevision    *int64
	)
	err := row.Scan(
		&incarnationID, &accountEnabled, &accountRole,
		&sessionActive, &sessionPurpose,
		&orgID, &orgStatus, &orgOwnerID, &policyRevision, &orgDefault,
		&membershipID, &membershipOrgID, &membershipAccountID, &membershipStatus, &legacyRole, &securityRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminContextAuthorization{}, nil
	}
	if err != nil {
		return AdminContextAuthorization{}, fmt.Errorf("%w: authorize admin context: %w", ErrTenantUnavailable, err)
	}

	result := AdminContextAuthorization{
		AccountFound:         true,
		AccountEnabled:       accountEnabled,
		AccountIncarnationID: incarnationID,
		PlatformAdmin:        accountEnabled && accountRole == legacyRoleAdmin,
		SessionActive:        sessionActive,
		SessionPurpose:       sessionPurpose,
	}
	if orgID != nil {
		result.OrganizationFound = true
		result.OrganizationID = *orgID
		result.OrganizationStatus = *orgStatus
		result.OrganizationOwnerID = orgOwnerID
		result.PolicyRevision = *policyRevision
		result.OrganizationDefault = *orgDefault
	}
	if membershipID != nil {
		result.MembershipFound = true
		result.MembershipID = *membershipID
		result.MembershipOrganizationID = *membershipOrgID
		result.MembershipAccountID = *membershipAccountID
		result.MembershipStatus = *membershipStatus
		result.LegacyRole = *legacyRole
		result.SecurityRevision = *securityRevision
	}
	return result, nil
}
