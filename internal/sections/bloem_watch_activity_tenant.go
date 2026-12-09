package sections

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// Bloem: the watch-activity rails (What Others Just Watched, Trending and
// Most Watched) aggregate user_watch_history across accounts. Silo built them
// for one household; on Bloem several organizations share platform libraries,
// so a library-scope predicate alone would show one organization's viewing to
// another. Under tenancy these rails count only the history of accounts with
// an active membership in the request's organization, and their shared cache
// entry is keyed by that organization. Fetcher calls in here from three added
// lines (fetchOne, its cache key, watchActivityQuery).

var watchHistoryTenantRequired atomic.Bool

// RequireWatchHistoryTenant turns the organization bound on watch-activity
// rails on for this process. Bloem's server wiring turns it on; without it
// (Silo mode, and Silo's own tests) the rails behave as Silo wrote them.
func RequireWatchHistoryTenant(on bool) { watchHistoryTenantRequired.Store(on) }

// watchHistoryTenant is the organization whose members' history a
// watch-activity rail may count. The zero value is Silo mode: no bound.
type watchHistoryTenant struct {
	required       bool
	organizationID uuid.UUID // uuid.Nil when required: no tenant, so nothing counts
}

func countsOthersWatchHistory(t SectionType) bool {
	return t == SectionTrendingOnServer || t == SectionMostWatched || t == SectionProfileActivityFeed
}

// withWatchHistoryTenant records the request tenant on a watch-activity
// section before it is fetched. The tenant travels on the section, not the
// context, because the shared cache refreshes rows in the background with a
// fresh context.
func withWatchHistoryTenant(ctx context.Context, s ResolvedSection) ResolvedSection {
	if !watchHistoryTenantRequired.Load() || !countsOthersWatchHistory(s.SectionType) {
		return s
	}
	s.bloemWatchHistory = watchHistoryTenant{required: true}
	if tenant, ok := tenancy.FromContext(ctx); ok {
		s.bloemWatchHistory.organizationID = tenant.OrganizationID
	}
	return s
}

// cacheKey is the shared-cache key suffix: organizations with the same
// library scope must not share a row.
func (t watchHistoryTenant) cacheKey() string {
	if !t.required {
		return ""
	}
	return "|organization=" + t.organizationID.String()
}

// appendCondition adds the membership predicate to watchActivityQuery's WHERE
// clause. Without a tenant it fails closed: the row is empty.
func (t watchHistoryTenant) appendCondition(conditions []string, args []any, argIdx int) ([]string, []any, int) {
	if !t.required {
		return conditions, args, argIdx
	}
	if t.organizationID == uuid.Nil {
		return append(conditions, "FALSE"), args, argIdx
	}
	conditions = append(conditions, fmt.Sprintf(
		"uwh.user_id IN (SELECT m.account_id FROM organization_memberships m WHERE m.organization_id = $%d AND m.status = 'active')", argIdx))
	return conditions, append(args, t.organizationID), argIdx + 1
}
