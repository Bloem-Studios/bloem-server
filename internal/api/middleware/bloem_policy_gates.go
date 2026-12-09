package middleware

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// bloemPolicyRequest gives Silo's EffectivePolicyForUser call in the
// permission gates a context naming the request's declared profile, whose
// organization group applies, and requiring the validated request tenant
// (no fallback to the no-group policy). The gate puts the original request
// back right after the call, so nothing downstream sees this context.
func bloemPolicyRequest(r *http.Request, declaredProfileID string) *http.Request {
	return r.WithContext(access.WithPolicyProfile(access.RequireTenantPolicy(r.Context()), declaredProfileID))
}

// TenantLibraryCeiling reads the media folders a validated request tenant may
// use: its own folders plus the platform folders granted to it
// (resourcetenancy.Store.AvailableMediaFolderIDs).
type TenantLibraryCeiling interface {
	AvailableMediaFolderIDs(context.Context, tenancy.Context) ([]int, error)
}

// BoundCurationToTenant holds delegated metadata curators to the request
// tenant's libraries. The organization's libraries are a hard ceiling: a
// curator whose group or account names no libraries reaches all of them and
// nothing else, and a list naming another organization's folder loses that
// folder. Acting admins (platform administrators) keep their full reach.
func (m *PolicyPermissionMiddleware) BoundCurationToTenant(ceiling TenantLibraryCeiling) *PolicyPermissionMiddleware {
	if m != nil {
		m.tenantLibraries = ceiling
	}
	return m
}

var errCurationTenantUnavailable = errors.New("metadata curation: no validated tenant for the curator")

// bloemTenantCurationLibraries bounds a curator's effective library list by
// the validated request tenant's ceiling. It runs right after Silo's
// EffectivePolicyForUser call in authorizeCurator and passes that call's error
// through. Without a ceiling (Silo mode) the policy is unchanged. With one,
// the result is never nil, so every downstream check (the PDP input, the
// in-transaction authorizer, the queued-job scope and the listing predicate)
// is restricted; a missing tenant or a failed read refuses.
func bloemTenantCurationLibraries(ctx context.Context, ceiling TenantLibraryCeiling, accountID int, effective access.EffectiveUserPolicy, err error) (access.EffectiveUserPolicy, error) {
	if err != nil || ceiling == nil {
		return effective, err
	}
	tenant, ok := tenancy.FromContext(ctx)
	if !ok || tenant.AccountID != accountID {
		return effective, errCurationTenantUnavailable
	}
	available, err := ceiling.AvailableMediaFolderIDs(ctx, tenant)
	if err != nil {
		return effective, err
	}
	bounded := make([]int, 0, len(available))
	for _, id := range available {
		if effective.LibraryIDs == nil || slices.Contains(effective.LibraryIDs, id) {
			bounded = append(bounded, id)
		}
	}
	slices.Sort(bounded)
	effective.LibraryIDs = slices.Compact(bounded)
	return effective, nil
}
