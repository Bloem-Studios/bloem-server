// Package issuereporting holds Bloem's per-organization switch for Silo's
// issue reporting. Silo's issue_settings.enabled stays the platform switch;
// an organization reports only while both are on. An organization platform
// staff never set has no row and reports.
package issuereporting

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrOrganizationNotFound is returned when the organization does not exist.
var ErrOrganizationNotFound = errors.New("issuereporting: organization not found")

// Store reads and writes bloem_organization_issue_reporting.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store over pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Enabled reports whether the organization's viewers may report issues. An
// organization without a row reports.
func (s *Store) Enabled(ctx context.Context, organizationID uuid.UUID) (bool, error) {
	var enabled bool
	err := s.pool.QueryRow(ctx,
		`SELECT enabled FROM bloem_organization_issue_reporting WHERE organization_id = $1`,
		organizationID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("issuereporting: read organization setting: %w", err)
	}
	return enabled, nil
}

// Set stores the organization's switch. actorAccountID is the platform
// administrator who changed it.
func (s *Store) Set(ctx context.Context, organizationID uuid.UUID, enabled bool, actorAccountID int) error {
	var actor *int
	if actorAccountID > 0 {
		actor = &actorAccountID
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO bloem_organization_issue_reporting (organization_id, enabled, updated_by_account_id, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (organization_id) DO UPDATE
		SET enabled = EXCLUDED.enabled, updated_by_account_id = EXCLUDED.updated_by_account_id, updated_at = now()`,
		organizationID, enabled, actor)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23503" && pgErr.ConstraintName == "bloem_organization_issue_reporting_organization_id_fkey" {
		return ErrOrganizationNotFound
	}
	if err != nil {
		return fmt.Errorf("issuereporting: store organization setting: %w", err)
	}
	return nil
}
