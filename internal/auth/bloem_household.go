package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/auditmutation"
	"github.com/Silo-Server/silo-server/internal/models"
)

// Household logins (Bloem): an account whose household_main_user_id names a
// main account signs in with its own credentials but follows that main
// account's enabled state. Silo checks users.enabled wherever it admits an
// account, so keeping the login's enabled column in step with its main
// account covers every one of those checks. The database keeps them in step
// (migration 20261122213808_bloem_household_logins_under_silo_switching), so
// a suspension holds when stock Silo writes users.enabled too; updateUser
// calls householdBeforeUpdate only to refuse, with a typed error, enabling a
// login whose main account is disabled.

// ErrHouseholdMainDisabled refuses enabling a household login whose main
// account is disabled.
var ErrHouseholdMainDisabled = errors.New("the main account is disabled")

// householdBeforeUpdate runs before an update writes account id. It refuses
// enabling a household login whose main account is disabled. The main account
// is locked first, in the same order a main account's own update takes
// (main, then its logins); the database refuses the same write
// (bloem_household_main_disabled) for a writer that skips this check.
func householdBeforeUpdate(ctx context.Context, db userCreateQuerier, id int, input models.UpdateUserInput) error {
	if input.Enabled == nil || !*input.Enabled {
		return nil
	}
	var main *int
	err := db.QueryRow(ctx, `SELECT household_main_user_id FROM users WHERE id = $1`, id).Scan(&main)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && main == nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading household link: %w", err)
	}
	var mainEnabled bool
	if err := db.QueryRow(ctx, `SELECT enabled FROM users WHERE id = $1 FOR SHARE`, *main).Scan(&mainEnabled); err != nil {
		return fmt.Errorf("reading main account: %w", err)
	}
	if !mainEnabled {
		return ErrHouseholdMainDisabled
	}
	return nil
}

// DeleteHouseholdLoginsInTransaction deletes mainID's household logins inside
// the main account's own delete transaction (MutateAdminAccount), so the logins
// and the main account go together or not at all. Each login takes the steps
// MutateAdminAccount takes to delete one account, in its order: the row is
// locked (main, then its logins, as householdBeforeUpdate locks them), then
// its identities, check runs (the caller's refusals and in-transaction reads
// for that account), its sign-ins are revoked, the row is deleted and the
// delete is recorded for audit. Keep these steps in line with
// MutateAdminAccount's delete path. Pass each returned entry to
// auditmutation.CommitMutation once the transaction commits.
func DeleteHouseholdLoginsInTransaction(ctx context.Context, tx pgx.Tx, mainID int, check func(*models.User) error) ([]*auditmutation.Entry, error) {
	rows, err := tx.Query(ctx, `SELECT `+allColumns+` FROM users WHERE household_main_user_id = $1 ORDER BY id FOR UPDATE`, mainID)
	if err != nil {
		return nil, fmt.Errorf("locking household logins: %w", err)
	}
	logins, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*models.User, error) { return scanUser(row) })
	if err != nil {
		return nil, fmt.Errorf("reading household logins: %w", err)
	}
	audits := make([]*auditmutation.Entry, 0, len(logins))
	for _, login := range logins {
		if err := lockIdentitiesBeforeSessions(ctx, tx, login.ID, true); err != nil {
			return nil, err
		}
		if check != nil {
			if err := check(login); err != nil {
				return nil, err
			}
		}
		if err := RevokeSignInsInTransaction(ctx, tx, login.ID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, login.ID); err != nil {
			return nil, fmt.Errorf("deleting household login %d: %w", login.ID, err)
		}
		audit, err := auditmutation.RecordUserMutation(ctx, tx, login, nil, false)
		if err != nil {
			return nil, err
		}
		audits = append(audits, audit)
	}
	return audits, nil
}
