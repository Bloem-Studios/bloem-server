package requests

// Bloem-owned. Silo's request presence is server-wide: CatalogPresence counts
// every enabled library, which in one Silo household is the household's own.
// On a multi-tenant deployment that reports a title as available, with its
// content ID and per-season counts, when only another organization's private
// library holds it, refuses a request for it as already_available, and lets
// the reconcile pass complete a waiting request from that library.
//
// ScopePresenceToOrganizations wraps the service's CatalogPresence so a
// lookup counts only the libraries of one organization: those it owns and
// the platform libraries it is entitled to, the set catalog reads use. The
// organization is, in order:
//
//   - the one a request was filed in (media_requests.organization_id), which
//     the reconcile, submission, completion and notification paths put on the
//     context for each request (requestPresenceContext);
//   - otherwise the tenant the HTTP request was resolved into.
//
// A lookup with neither finds nothing: presence fails closed rather than
// falling back to every library. Left unset, presence stays Silo's.

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// OrganizationLibraryResolver lists the media folders an organization may
// read: the ones it owns and platform folders with an active entitlement.
// *resourcetenancy.Store satisfies it.
type OrganizationLibraryResolver interface {
	OrganizationMediaFolderIDs(ctx context.Context, organizationID uuid.UUID) ([]int, error)
}

// organizationPresence is a CatalogPresence whose catalog reads are bounded
// to one organization's libraries.
type organizationPresence struct{ *CatalogPresence }

// ScopePresenceToOrganizations bounds the service's library presence to the
// organization of the viewer or request. It applies to a *CatalogPresence;
// another resolver (a test fake) is left as it is.
func (s *Service) ScopePresenceToOrganizations(libraries OrganizationLibraryResolver, pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	s.scopePresence(libraries, pgLibraryHoldings{pool: pool})
}

func (s *Service) scopePresence(libraries OrganizationLibraryResolver, holdings libraryHoldings) {
	inner, ok := s.presence.(*CatalogPresence)
	if !ok || inner == nil || libraries == nil || holdings == nil {
		return
	}
	scope := &presenceLibraryScope{libraries: libraries, holdings: holdings}
	scoped := &CatalogPresence{tmdbBackfill: inner.tmdbBackfill}
	if inner.items != nil {
		scoped.items = organizationItemLookup{inner: inner.items, scope: scope}
	}
	if inner.seasons != nil {
		scoped.seasons = organizationSeasonLookup{inner: inner.seasons, scope: scope}
	}
	s.presence = organizationPresence{scoped}
}

func (s *Service) presenceScoped() bool {
	_, ok := s.presence.(organizationPresence)
	return ok
}

type requestPresenceOrganizationKey struct{}

// withPresenceOrganization makes presence lookups on ctx count the libraries
// of organizationID. uuid.Nil counts none.
func withPresenceOrganization(ctx context.Context, organizationID uuid.UUID) context.Context {
	return context.WithValue(ctx, requestPresenceOrganizationKey{}, organizationID)
}

// presenceOrganization reports the organization whose libraries a lookup on
// ctx counts, and false when ctx names none.
func presenceOrganization(ctx context.Context) (uuid.UUID, bool) {
	if organizationID, ok := ctx.Value(requestPresenceOrganizationKey{}).(uuid.UUID); ok {
		return organizationID, true
	}
	if tenant, ok := tenancy.FromContext(ctx); ok {
		return tenant.OrganizationID, true
	}
	return uuid.Nil, false
}

// requestPresenceContext makes presence lookups on the returned context judge
// req against the libraries of the organization it was filed in. A request
// whose organization cannot be read counts no library.
func (s *Service) requestPresenceContext(ctx context.Context, req Request) context.Context {
	if !s.presenceScoped() {
		return ctx
	}
	organizationID, err := s.requestOrganizationID(ctx, &req)
	if err != nil {
		slog.WarnContext(ctx, "requests: resolving request organization for presence failed", "component", "requests", "request_id", req.ID, "err", err)
		organizationID = uuid.Nil
	}
	return withPresenceOrganization(ctx, organizationID)
}

// viewerPresenceContext bounds presence to the viewer's organization when ctx
// carries no tenant, as a watchlist sync outside an HTTP request does. The
// organization is the one such a viewer's request is filed in.
func (s *Service) viewerPresenceContext(ctx context.Context, viewer Viewer) context.Context {
	if !s.presenceScoped() {
		return ctx
	}
	if _, ok := presenceOrganization(ctx); ok {
		return ctx
	}
	organizationID := uuid.Nil
	if s.tenantScope != nil {
		resolved, err := s.tenantScope.AccountOrganization(ctx, viewer.UserID)
		if err != nil {
			slog.WarnContext(ctx, "requests: resolving viewer organization for presence failed", "component", "requests", "user_id", viewer.UserID, "err", err)
		} else {
			organizationID = resolved
		}
	}
	return withPresenceOrganization(ctx, organizationID)
}

// requestOrganizationsStore is the optional batch form of
// requestOrganizationStore. *Repository implements it.
type requestOrganizationsStore interface {
	RequestOrganizations(ctx context.Context, requestIDs []string) (map[string]uuid.UUID, error)
}

// presentRequestsInOrganizations replaces Silo's batched presentRequests
// answer with one that judges each request against its own organization's
// libraries: one batched pass per organization. Without an organization on
// ctx, Silo's pass counted no library and read nothing. A request whose
// organization cannot be read is not present. Unscoped, Silo's answer stands.
func (s *Service) presentRequestsInOrganizations(ctx context.Context, reqs []*Request, present map[string]bool, err error) (map[string]bool, error) {
	if err != nil || !s.presenceScoped() {
		return present, err
	}
	if _, ok := ctx.Value(requestPresenceOrganizationKey{}).(uuid.UUID); ok {
		return present, nil
	}
	organizations, err := s.requestOrganizations(ctx, reqs)
	if err != nil {
		return nil, err
	}
	groups := map[uuid.UUID][]*Request{}
	for _, req := range reqs {
		if req == nil {
			continue
		}
		if organizationID, ok := organizations[req.ID]; ok {
			groups[organizationID] = append(groups[organizationID], req)
		}
	}
	out := make(map[string]bool, len(reqs))
	for _, organizationID := range slices.SortedFunc(maps.Keys(groups), func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }) {
		present, err := s.presentRequests(withPresenceOrganization(ctx, organizationID), groups[organizationID])
		if err != nil {
			return nil, err
		}
		maps.Copy(out, present)
	}
	return out, nil
}

func (s *Service) requestOrganizations(ctx context.Context, reqs []*Request) (map[string]uuid.UUID, error) {
	if batch, ok := s.store.(requestOrganizationsStore); ok {
		ids := make([]string, 0, len(reqs))
		for _, req := range reqs {
			if req != nil {
				ids = append(ids, req.ID)
			}
		}
		return batch.RequestOrganizations(ctx, ids)
	}
	out := make(map[string]uuid.UUID, len(reqs))
	for _, req := range reqs {
		if req == nil {
			continue
		}
		organizationID, err := s.requestOrganizationID(ctx, req)
		if err != nil {
			slog.WarnContext(ctx, "requests: resolving request organization for presence failed", "component", "requests", "request_id", req.ID, "err", err)
			continue
		}
		out[req.ID] = organizationID
	}
	return out, nil
}

// presenceLibraryScope resolves the libraries a lookup on a context counts.
type presenceLibraryScope struct {
	libraries OrganizationLibraryResolver
	holdings  libraryHoldings
}

// libraryHoldings reports which of contentIDs an enabled library among
// libraries holds.
type libraryHoldings interface {
	HeldContentIDs(ctx context.Context, contentIDs []string, libraries []int) (map[string]bool, error)
}

type pgLibraryHoldings struct{ pool *pgxpool.Pool }

func (h pgLibraryHoldings) HeldContentIDs(ctx context.Context, contentIDs []string, libraries []int) (map[string]bool, error) {
	rows, err := h.pool.Query(ctx, `
		SELECT DISTINCT mil.content_id
		FROM media_item_libraries mil
		JOIN media_folders mf ON mf.id = mil.media_folder_id AND mf.enabled
		WHERE mil.content_id = ANY($1) AND mil.media_folder_id = ANY($2)`, contentIDs, libraries)
	if err != nil {
		return nil, fmt.Errorf("requests: organization presence: %w", err)
	}
	defer rows.Close()
	held := map[string]bool{}
	for rows.Next() {
		var contentID string
		if err := rows.Scan(&contentID); err != nil {
			return nil, fmt.Errorf("requests: organization presence: %w", err)
		}
		held[contentID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("requests: organization presence: %w", err)
	}
	return held, nil
}

// libraryIDs returns the folders a lookup on ctx counts; an empty non-nil
// slice counts none.
func (p *presenceLibraryScope) libraryIDs(ctx context.Context) ([]int, error) {
	organizationID, ok := presenceOrganization(ctx)
	if !ok || organizationID == uuid.Nil {
		return []int{}, nil
	}
	ids, err := p.libraries.OrganizationMediaFolderIDs(ctx, organizationID)
	if err != nil {
		return nil, fmt.Errorf("requests: organization libraries for presence: %w", err)
	}
	if ids == nil {
		ids = []int{}
	}
	return ids, nil
}

type organizationItemLookup struct {
	inner presenceItemLookup
	scope *presenceLibraryScope
}

// LookupExternalIDs keeps the matches whose item is in one of the
// organization's enabled libraries. Silo's lookup picks one match per title
// across every library, so a title the organization holds only under a
// second content ID, behind another organization's match, reads as missing:
// that errs toward a request, never toward showing another organization's
// holdings.
func (l organizationItemLookup) LookupExternalIDs(ctx context.Context, mediaType string, candidates []catalog.ExternalIDLookupCandidate) ([]catalog.ExternalIDMatchRow, error) {
	libraries, err := l.scope.libraryIDs(ctx)
	if err != nil || len(libraries) == 0 {
		return nil, err
	}
	rows, err := l.inner.LookupExternalIDs(ctx, mediaType, candidates)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	contentIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		contentIDs = append(contentIDs, row.MediaID)
	}
	inScope, err := l.scope.holdings.HeldContentIDs(ctx, contentIDs, libraries)
	if err != nil {
		return nil, err
	}
	kept := rows[:0]
	for _, row := range rows {
		if inScope[row.MediaID] {
			kept = append(kept, row)
		}
	}
	return kept, nil
}

type organizationSeasonLookup struct {
	inner seasonLookup
	scope *presenceLibraryScope
}

// SeriesSeasonAvailability counts only episodes in the organization's
// libraries.
func (l organizationSeasonLookup) SeriesSeasonAvailability(ctx context.Context, seriesContentIDs []string, filter catalog.AccessFilter) (map[string]map[int]catalog.SeasonAvailability, error) {
	libraries, err := l.scope.libraryIDs(ctx)
	if err != nil {
		return nil, err
	}
	if filter.AllowedLibraryIDs != nil {
		libraries = slices.DeleteFunc(libraries, func(id int) bool { return !slices.Contains(filter.AllowedLibraryIDs, id) })
	}
	filter.AllowedLibraryIDs = libraries
	return l.inner.SeriesSeasonAvailability(ctx, seriesContentIDs, filter)
}
