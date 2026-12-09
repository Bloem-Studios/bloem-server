package requests

// Bloem-owned. Request presence counts one organization's libraries: a title
// held only in another organization's library is missing for this one, in
// the viewer's answers and when the reconcile pass judges a request.

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// Library 1 is Alpha's, library 2 is Beta's.
type fakeOrganizationLibraries map[uuid.UUID][]int

func (f fakeOrganizationLibraries) OrganizationMediaFolderIDs(_ context.Context, organizationID uuid.UUID) ([]int, error) {
	return f[organizationID], nil
}

// fakeHoldings maps a content ID to the library that holds it.
type fakeHoldings map[string]int

func (f fakeHoldings) HeldContentIDs(_ context.Context, contentIDs []string, libraries []int) (map[string]bool, error) {
	held := map[string]bool{}
	for _, id := range contentIDs {
		if slices.Contains(libraries, f[id]) {
			held[id] = true
		}
	}
	return held, nil
}

// serverWideItems answers every TMDB id with content "c<id>", as Silo's
// lookup does across every library.
type serverWideItems struct{}

func (serverWideItems) LookupExternalIDs(_ context.Context, _ string, candidates []catalog.ExternalIDLookupCandidate) ([]catalog.ExternalIDMatchRow, error) {
	rows := make([]catalog.ExternalIDMatchRow, 0, len(candidates))
	for _, c := range candidates {
		rows = append(rows, catalog.ExternalIDMatchRow{QueryTMDBID: c.TMDBID, MediaID: "c" + c.TMDBID, MatchedProvider: "tmdb"})
	}
	return rows, nil
}

type recordingSeasons struct{ filters []catalog.AccessFilter }

func (r *recordingSeasons) SeriesSeasonAvailability(_ context.Context, _ []string, filter catalog.AccessFilter) (map[string]map[int]catalog.SeasonAvailability, error) {
	r.filters = append(r.filters, filter)
	return nil, nil
}

func scopedPresenceService(store Store, seasons *recordingSeasons) *Service {
	svc := NewService(store, &fakeTMDBClient{}, &CatalogPresence{items: serverWideItems{}, seasons: seasons})
	svc.scopePresence(
		fakeOrganizationLibraries{orgAlpha: {1}, orgBeta: {2}},
		fakeHoldings{"c10": 1, "c20": 2},
	)
	return svc
}

func TestBloemPresenceCountsOnlyTheViewersOrganization(t *testing.T) {
	seasons := &recordingSeasons{}
	svc := scopedPresenceService(newFakeStore(), seasons)
	candidates := []PresenceCandidate{{TMDBID: 10}, {TMDBID: 20}}
	for _, tc := range []struct {
		name string
		ctx  func() context.Context
		want []int
	}{
		{"alpha", func() context.Context { return actingIn(1, orgAlpha) }, []int{10}},
		{"beta", func() context.Context { return actingIn(2, orgBeta) }, []int{20}},
		{"no organization", context.Background, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matches, err := svc.lookupPresence(tc.ctx(), MediaTypeMovie, candidates)
			if err != nil {
				t.Fatal(err)
			}
			var got []int
			for id, m := range matches {
				if m.Available {
					got = append(got, id)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("available = %v, want %v", got, tc.want)
			}
		})
	}
	resolver := svc.presence.(SeasonPresenceResolver)
	if _, err := resolver.SeasonAvailability(actingIn(1, orgAlpha), []string{"c20"}); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.SeasonAvailability(context.Background(), []string{"c20"}); err != nil {
		t.Fatal(err)
	}
	if len(seasons.filters) != 2 || !slices.Equal(seasons.filters[0].AllowedLibraryIDs, []int{1}) ||
		seasons.filters[1].AllowedLibraryIDs == nil || len(seasons.filters[1].AllowedLibraryIDs) != 0 {
		t.Fatalf("season filters = %+v, want Alpha's library, then none", seasons.filters)
	}
}

// The reconcile pass runs without a tenant and batches every organization's
// waiting requests: each completes only from its own organization's library.
func TestBloemReconcileCompletesRequestsFromTheirOwnOrganization(t *testing.T) {
	base := newFakeStore()
	orgOf := map[string]uuid.UUID{}
	for _, r := range []struct {
		id   string
		tmdb int
		org  uuid.UUID
	}{
		{"alpha-wants-betas", 20, orgAlpha},
		{"alpha-wants-own", 10, orgAlpha},
		{"beta-wants-own", 20, orgBeta},
	} {
		req := &Request{ID: r.id, RequestedByUserID: 7, MediaType: MediaTypeMovie, TMDBID: r.tmdb, Title: strconv.Itoa(r.tmdb), Status: StatusPending, Outcome: OutcomeActive}
		base.requests[r.id] = req
		base.waiting = append(base.waiting, req)
		orgOf[r.id] = r.org
	}
	svc := scopedPresenceService(&stampedStore{fakeStore: base, orgOf: orgOf}, &recordingSeasons{})
	if _, err := svc.ReconcileRequests(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]Status{"alpha-wants-betas": StatusPending, "alpha-wants-own": StatusCompleted, "beta-wants-own": StatusCompleted} {
		if got := base.requests[id].Status; got != want {
			t.Errorf("%s: status %s, want %s", id, got, want)
		}
	}
}

// Without the Bloem wiring, presence is Silo's.
func TestBloemPresenceUnscopedIsSilos(t *testing.T) {
	svc := NewService(newFakeStore(), &fakeTMDBClient{}, &CatalogPresence{items: serverWideItems{}})
	matches, err := svc.lookupPresence(context.Background(), MediaTypeMovie, []PresenceCandidate{{TMDBID: 20}})
	if err != nil || !matches[20].Available {
		t.Fatalf("unscoped presence = %+v, %v; want available", matches, err)
	}
}

// The two reads the scoped presence adds: each request's stamped organization,
// and which content an organization's enabled libraries hold.
func TestBloemPresenceScopeReadsDatabase(t *testing.T) {
	f := newRequestOrgFixture(t)
	ctx := context.Background()
	repo := NewRepository(f.pool, nil)
	base := int(time.Now().UnixNano()%1_000_000_000) + 1
	inE := f.create(t, tenancy.WithContext(ctx, tenancy.Context{AccountID: f.accountE, OrganizationID: f.orgE}), repo, f.accountE, base)
	inT := f.create(t, ctx, repo, f.accountT, base+1)
	orgs, err := repo.RequestOrganizations(ctx, []string{inE.ID, inT.ID, "missing"})
	if err != nil || len(orgs) != 2 || orgs[inE.ID] != f.orgE || orgs[inT.ID] != f.orgT {
		t.Fatalf("RequestOrganizations = %v, %v", orgs, err)
	}

	var enabled, disabled, other int
	for _, folder := range []struct {
		id      *int
		enabled bool
	}{{&enabled, true}, {&disabled, false}, {&other, true}} {
		if err := f.pool.QueryRow(ctx, `INSERT INTO media_folders (name, type, enabled) VALUES ('presence', 'movies', $1) RETURNING id`, folder.enabled).Scan(folder.id); err != nil {
			t.Fatal(err)
		}
	}
	for content, folder := range map[string]int{"held": enabled, "disabled": disabled, "elsewhere": other} {
		if _, err := f.pool.Exec(ctx, `INSERT INTO media_items (content_id, type, title) VALUES ($1, 'movie', $1)`, content); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ($1, $2)`, content, folder); err != nil {
			t.Fatal(err)
		}
	}
	held, err := pgLibraryHoldings{pool: f.pool}.HeldContentIDs(ctx, []string{"held", "disabled", "elsewhere"}, []int{enabled, disabled})
	if err != nil || len(held) != 1 || !held["held"] {
		t.Fatalf("HeldContentIDs = %v, %v; want only the enabled library's item", held, err)
	}
}
