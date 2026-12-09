package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Suspensions on a switchable database. Bloem enforces a suspended membership
// or organization in its tenant resolver, which stock Silo does not have: Silo
// reads only users.enabled and its own sessions. So while switching is on, a
// suspended membership is carried to the account the way the member lifecycle
// suspends one (SetSuspendedInTransaction): the account is switched off and its
// sign-ins end, and resuming the membership switches it on again. Enabling
// switching carries suspensions made before it, and PrepareForSilo refuses
// what it cannot carry: a suspended or retired organization, or a suspended
// membership whose account is still enabled.

// CarryMembershipSuspensionInTransaction carries a membership's suspension, or
// its end, to the account in the caller's transaction while switching is on,
// and does nothing otherwise. Resuming leaves a household login switched off
// while its main account is.
func CarryMembershipSuspensionInTransaction(ctx context.Context, tx pgx.Tx, accountID int, suspended bool) error {
	var switching bool
	if err := tx.QueryRow(ctx, `SELECT public.bloem_silo_switching_enabled()`).Scan(&switching); err != nil {
		return fmt.Errorf("tenancy: read silo switching: %w", err)
	}
	if !switching {
		return nil
	}
	if suspended {
		if _, err := tx.Exec(ctx, `
			UPDATE users SET enabled = false, access_policy_revision = access_policy_revision + 1, updated_at = now()
			WHERE id = $1 AND enabled`, accountID); err != nil {
			return fmt.Errorf("tenancy: switch suspended account off: %w", err)
		}
		if _, err := tx.Exec(ctx, `SELECT bloem_household_revoke_sign_ins(ARRAY[$1::int])`, accountID); err != nil {
			return fmt.Errorf("tenancy: end suspended account's sign-ins: %w", err)
		}
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users AS account SET enabled = true, access_policy_revision = account.access_policy_revision + 1, updated_at = now()
		WHERE account.id = $1 AND NOT account.enabled
		  AND NOT EXISTS (SELECT 1 FROM users AS main WHERE main.id = account.household_main_user_id AND NOT main.enabled)`, accountID); err != nil {
		return fmt.Errorf("tenancy: switch resumed account on: %w", err)
	}
	return nil
}

// carrySuspendedMembershipsInTransaction switches off every account whose
// membership is suspended and ends its sign-ins, for enabling switching.
func carrySuspendedMembershipsInTransaction(ctx context.Context, tx pgx.Tx) error {
	var ids []int
	if err := tx.QueryRow(ctx, `
		WITH switched_off AS (
			UPDATE users AS u SET enabled = false, access_policy_revision = u.access_policy_revision + 1, updated_at = now()
			FROM organization_memberships AS m
			WHERE m.account_id = u.id AND m.status = $1 AND u.enabled
			RETURNING u.id)
		SELECT COALESCE(array_agg(id ORDER BY id), '{}') FROM switched_off`, MembershipSuspended).Scan(&ids); err != nil {
		return fmt.Errorf("tenancy: switch suspended members off: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT bloem_household_revoke_sign_ins($1)`, ids); err != nil {
		return fmt.Errorf("tenancy: end suspended members' sign-ins: %w", err)
	}
	return nil
}

// errSuspensionNotCarried refuses a handover to stock Silo that would serve
// someone Bloem has suspended.
var errSuspensionNotCarried = errors.New("tenancy: stock Silo would serve a suspended organization or member")

// checkSuspensionsForSilo refuses a handover while an organization is
// suspended or retired (stock Silo reads no organization state, so it would
// serve every member) or a suspended membership's account is enabled.
func checkSuspensionsForSilo(ctx context.Context, pool *pgxpool.Pool) error {
	var organizations, members int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM organizations WHERE status = $1),
		       (SELECT count(*) FROM organization_memberships AS m JOIN users AS u ON u.id = m.account_id
		        WHERE m.status = $2 AND u.enabled)`, OrganizationSuspended, MembershipSuspended).Scan(&organizations, &members); err != nil {
		return fmt.Errorf("tenancy: check suspensions for Silo: %w", err)
	}
	if organizations > 0 {
		return fmt.Errorf("%w: %d organization(s) suspended or retired; reactivate it before Silo serves", errSuspensionNotCarried, organizations)
	}
	if members > 0 {
		return fmt.Errorf("%w: %d suspended member(s) still enabled; suspend them again or disable their accounts before Silo serves", errSuspensionNotCarried, members)
	}
	return nil
}
