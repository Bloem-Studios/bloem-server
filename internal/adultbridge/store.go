package adultbridge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgForeignKeyViolationCode = "23503"

var (
	// ErrOrganizationNotFound indicates the target organization does not exist.
	ErrOrganizationNotFound = errors.New("adultbridge: organization not found")
	// ErrProfileNotFound indicates the target account or profile does not exist.
	ErrProfileNotFound = errors.New("adultbridge: profile not found")
	// ErrInvalidInput indicates a missing or malformed store identifier.
	ErrInvalidInput = errors.New("adultbridge: invalid input")
	// ErrStoreUnavailable indicates the backing database store is not configured.
	ErrStoreUnavailable = errors.New("adultbridge: store unavailable")
)

// OrganizationEntitlement represents the Tier 2 adult entitlement state for an organization.
type OrganizationEntitlement struct {
	OrganizationID  uuid.UUID
	Enabled         bool
	UpdatedByUserID *int
	UpdatedAt       time.Time
}

// ProfileAccess represents the Tier 4 per-profile adult opt-in, age confirmation,
// and revocation counter state.
type ProfileAccess struct {
	UserID         int
	ProfileID      string
	OptedIn        bool
	AgeConfirmedAt *time.Time
	UnlockedRev    int64
	UpdatedAt      time.Time
}

// AgeConfirmed reports whether the profile has recorded an age confirmation timestamp.
func (p ProfileAccess) AgeConfirmed() bool {
	return p.AgeConfirmedAt != nil && !p.AgeConfirmedAt.IsZero()
}

// Store persists Tier 2 organization entitlements and Tier 4 profile adult access state.
type Store interface {
	GetOrganizationEntitlement(ctx context.Context, orgID uuid.UUID) (OrganizationEntitlement, error)
	SetOrganizationEntitlement(ctx context.Context, orgID uuid.UUID, enabled bool, updatedByUserID int) (OrganizationEntitlement, error)
	GetProfileAccess(ctx context.Context, userID int, profileID string) (ProfileAccess, error)
	UpsertProfileAccess(ctx context.Context, userID int, profileID string, optedIn bool, confirmAge bool) (ProfileAccess, error)
	BumpProfileUnlockedRev(ctx context.Context, userID int, profileID string) (int64, error)
}

type pgRowQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PGStore implements Store over PostgreSQL.
type PGStore struct {
	db pgRowQueryer
}

// NewPGStore constructs a PGStore backed by pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	if pool == nil {
		return &PGStore{}
	}
	return &PGStore{db: pool}
}

// GetOrganizationEntitlement reads an organization's Tier 2 adult entitlement.
// Missing rows fail closed with Enabled=false.
func (s *PGStore) GetOrganizationEntitlement(ctx context.Context, orgID uuid.UUID) (OrganizationEntitlement, error) {
	if orgID == uuid.Nil {
		return OrganizationEntitlement{}, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return OrganizationEntitlement{}, ErrStoreUnavailable
	}

	var ent OrganizationEntitlement
	err := s.db.QueryRow(ctx, `
		SELECT organization_id, enabled, updated_by_user_id, updated_at
		FROM bloem_organization_adult_entitlements
		WHERE organization_id = $1`, orgID).Scan(
		&ent.OrganizationID, &ent.Enabled, &ent.UpdatedByUserID, &ent.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrganizationEntitlement{OrganizationID: orgID, Enabled: false}, nil
	}
	if err != nil {
		return OrganizationEntitlement{}, fmt.Errorf("adultbridge: get organization entitlement: %w", err)
	}
	return ent, nil
}

// SetOrganizationEntitlement upserts an organization's Tier 2 adult entitlement.
func (s *PGStore) SetOrganizationEntitlement(ctx context.Context, orgID uuid.UUID, enabled bool, updatedByUserID int) (OrganizationEntitlement, error) {
	if orgID == uuid.Nil {
		return OrganizationEntitlement{}, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return OrganizationEntitlement{}, ErrStoreUnavailable
	}

	var updatedBy *int
	if updatedByUserID > 0 {
		updatedBy = &updatedByUserID
	}

	var ent OrganizationEntitlement
	err := s.db.QueryRow(ctx, `
		INSERT INTO bloem_organization_adult_entitlements (organization_id, enabled, updated_by_user_id, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (organization_id) DO UPDATE
		SET enabled = EXCLUDED.enabled,
		    updated_by_user_id = EXCLUDED.updated_by_user_id,
		    updated_at = now()
		RETURNING organization_id, enabled, updated_by_user_id, updated_at`,
		orgID, enabled, updatedBy,
	).Scan(&ent.OrganizationID, &ent.Enabled, &ent.UpdatedByUserID, &ent.UpdatedAt)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == pgForeignKeyViolationCode &&
		strings.Contains(pgErr.ConstraintName, "organization_id") {
		return OrganizationEntitlement{}, ErrOrganizationNotFound
	}
	if err != nil {
		return OrganizationEntitlement{}, fmt.Errorf("adultbridge: set organization entitlement: %w", err)
	}
	return ent, nil
}

// GetProfileAccess reads a profile's Tier 4 adult access state.
// Missing rows fail closed with OptedIn=false.
func (s *PGStore) GetProfileAccess(ctx context.Context, userID int, profileID string) (ProfileAccess, error) {
	profileID = strings.TrimSpace(profileID)
	if userID <= 0 || profileID == "" {
		return ProfileAccess{}, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return ProfileAccess{}, ErrStoreUnavailable
	}

	var acc ProfileAccess
	err := s.db.QueryRow(ctx, `
		SELECT user_id, profile_id, opted_in, age_confirmed_at, unlocked_rev, updated_at
		FROM bloem_profile_adult_access
		WHERE user_id = $1 AND profile_id = $2`, userID, profileID).Scan(
		&acc.UserID, &acc.ProfileID, &acc.OptedIn, &acc.AgeConfirmedAt, &acc.UnlockedRev, &acc.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProfileAccess{UserID: userID, ProfileID: profileID, OptedIn: false}, nil
	}
	if err != nil {
		return ProfileAccess{}, fmt.Errorf("adultbridge: get profile access: %w", err)
	}
	return acc, nil
}

// UpsertProfileAccess inserts or updates a profile's opt-in and age confirmation state.
// Opting out (optedIn=false) increments unlocked_rev so active sidecar sessions are revoked.
func (s *PGStore) UpsertProfileAccess(ctx context.Context, userID int, profileID string, optedIn bool, confirmAge bool) (ProfileAccess, error) {
	profileID = strings.TrimSpace(profileID)
	if userID <= 0 || profileID == "" {
		return ProfileAccess{}, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return ProfileAccess{}, ErrStoreUnavailable
	}

	var acc ProfileAccess
	err := s.db.QueryRow(ctx, `
		INSERT INTO bloem_profile_adult_access (user_id, profile_id, opted_in, age_confirmed_at, unlocked_rev, updated_at)
		VALUES ($1, $2, $3, CASE WHEN $4 THEN now() ELSE NULL END, 1, now())
		ON CONFLICT (user_id, profile_id) DO UPDATE
		SET opted_in = EXCLUDED.opted_in,
		    age_confirmed_at = CASE
		        WHEN $4 THEN COALESCE(bloem_profile_adult_access.age_confirmed_at, now())
		        ELSE bloem_profile_adult_access.age_confirmed_at
		    END,
		    unlocked_rev = CASE
		        WHEN NOT EXCLUDED.opted_in THEN bloem_profile_adult_access.unlocked_rev + 1
		        ELSE bloem_profile_adult_access.unlocked_rev
		    END,
		    updated_at = now()
		RETURNING user_id, profile_id, opted_in, age_confirmed_at, unlocked_rev, updated_at`,
		userID, profileID, optedIn, confirmAge,
	).Scan(&acc.UserID, &acc.ProfileID, &acc.OptedIn, &acc.AgeConfirmedAt, &acc.UnlockedRev, &acc.UpdatedAt)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == pgForeignKeyViolationCode {
		return ProfileAccess{}, ErrProfileNotFound
	}
	if err != nil {
		return ProfileAccess{}, fmt.Errorf("adultbridge: upsert profile access: %w", err)
	}
	return acc, nil
}

// BumpProfileUnlockedRev atomically increments unlocked_rev for (userID, profileID),
// creating a fail-closed opted_in=false row if none exists yet.
func (s *PGStore) BumpProfileUnlockedRev(ctx context.Context, userID int, profileID string) (int64, error) {
	profileID = strings.TrimSpace(profileID)
	if userID <= 0 || profileID == "" {
		return 0, ErrInvalidInput
	}
	if s == nil || s.db == nil {
		return 0, ErrStoreUnavailable
	}

	var rev int64
	err := s.db.QueryRow(ctx, `
		INSERT INTO bloem_profile_adult_access (user_id, profile_id, opted_in, unlocked_rev, updated_at)
		VALUES ($1, $2, false, 2, now())
		ON CONFLICT (user_id, profile_id) DO UPDATE
		SET unlocked_rev = bloem_profile_adult_access.unlocked_rev + 1,
		    updated_at = now()
		RETURNING unlocked_rev`,
		userID, profileID,
	).Scan(&rev)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == pgForeignKeyViolationCode {
		return 0, ErrProfileNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("adultbridge: bump profile unlocked_rev: %w", err)
	}
	return rev, nil
}
