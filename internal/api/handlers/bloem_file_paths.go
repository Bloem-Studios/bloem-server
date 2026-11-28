package handlers

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/access"
)

// BloemProfileScopedGroups wraps the tenant group store the items handler
// holds, so CanViewFilePaths resolves the viewer's profile group as the
// metadata curation gate does (bloemPolicyRequest in the middleware package).
// Silo's check names the account alone, so a profile whose organization group
// masks metadata_curation off still saw on-disk paths through its account's
// group. An account-only subject gets the profile of the request's verified
// viewer scope; with no scope nothing changes. Any other provider is returned
// as it is.
func BloemProfileScopedGroups(groups access.GroupPolicyProvider) access.GroupPolicyProvider {
	scoped, ok := groups.(access.SubjectPolicyProvider)
	if !ok {
		return groups
	}
	return bloemProfileScopedGroups{GroupPolicyProvider: groups, scoped: scoped}
}

type bloemProfileScopedGroups struct {
	access.GroupPolicyProvider
	scoped access.SubjectPolicyProvider
}

func (g bloemProfileScopedGroups) ResolvePolicy(ctx context.Context, subject access.GroupSubject) (*access.GroupPolicy, error) {
	if subject.ProfileID == "" {
		if scope, ok := access.GetScope(ctx); ok && scope.UserID == subject.AccountID {
			subject.ProfileID = scope.ProfileID
		}
	}
	return g.scoped.ResolvePolicy(ctx, subject)
}
