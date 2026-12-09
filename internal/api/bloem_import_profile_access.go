package api

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/historyimport"
	"github.com/Silo-Server/silo-server/internal/policy"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

var errImportScopeUnavailable = errors.New("no viewer resolver for import access")

// bloemImportProfileAccess resolves what a history import's or webhook
// delivery's target profile may open: its libraries within its organization's
// ceiling, disabled libraries and maturity limits, as a viewer read resolves
// them. A run has no request, so the organization is resolved from the
// profile itself (policy.TenantViewerResolver), a PIN does not apply, and the
// profile's hidden-library preference is not an access rule. Without a
// resolver every match is refused rather than allowed. Security fix from the
// 2026-12-09 audit.
func bloemImportProfileAccess(resolver apimw.ViewerResolver, pool *pgxpool.Pool) historyimport.ProfileAccessFunc {
	var scopes policy.AccessScopeResolver = resolver
	if _, ok := resolver.(*policy.ViewerResolver); ok && pool != nil {
		tenantStore := tenancy.NewStore(pool)
		scopes = policy.NewTenantViewerResolver(resolver, tenancy.NewSubjectResolver(tenancy.NewResolver(tenantStore), tenantStore))
	}
	var library *catalog.LibraryItemRepository
	if pool != nil {
		library = catalog.NewLibraryItemRepository(pool)
	}
	return func(ctx context.Context, userID int, profileID string) (historyimport.ContentAccess, error) {
		if resolver == nil || library == nil {
			return nil, errImportScopeUnavailable
		}
		scope, err := scopes.Resolve(ctx, access.ResolveInput{
			UserID: userID, ProfileID: profileID, SkipPINVerification: true, ContentAccessOnly: true,
		})
		if err != nil {
			return nil, err
		}
		allowed := scope.AllowedLibraryIDs
		if scope.LibrariesRestricted && allowed == nil {
			allowed = []int{}
		}
		return func(ctx context.Context, contentIDs []string) (map[string]bool, error) {
			return library.FilterAccessibleContentIDs(ctx, contentIDs, allowed, scope.DisabledLibraryIDs, scope.MaturityLimits)
		}, nil
	}
}
