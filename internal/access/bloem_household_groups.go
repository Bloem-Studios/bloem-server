package access

import (
	"context"
	"fmt"
)

// HouseholdProfileGroupsDiffer reports whether any of a non-admin account's
// household profiles sits in a different access group than the account.
//
// A request that names no profile resolves through the account's own group
// (users.access_group_id), while a request that names one resolves through
// that profile's group (user_profiles.access_group_id). Organization
// administrators narrow a member by moving the member's profiles to another
// group, which leaves the account's group where it was. When the groups
// differ, leaving out X-Profile-Id could reach libraries, downloads or stream
// limits that every profile was moved away from, so the household must name a
// profile, as it must when a profile has a PIN or a limit
// (HouseholdRequiresProfile). Admin accounts are never capped by a group
// (EffectivePolicyForSubject), so their profile groups widen nothing.
func HouseholdProfileGroupsDiffer(ctx context.Context, db groupQueryRower, accountID int) (bool, error) {
	var differ bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM user_profiles p
			JOIN users u ON u.id = p.user_id
			WHERE p.user_id = $1
			  AND u.role <> 'admin'
			  AND p.access_group_id IS DISTINCT FROM u.access_group_id
		)`, accountID).Scan(&differ); err != nil {
		return false, fmt.Errorf("comparing profile access groups for account %d: %w", accountID, err)
	}
	return differ, nil
}
