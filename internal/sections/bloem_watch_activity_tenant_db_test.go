package sections

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// Two organizations share a library. Under tenancy, the watch-activity rails
// show a member of organization B nothing that only organization A's account
// watched, show it to A's other member, and show nothing without a tenant.
// The shared cache keeps one row per organization.
func TestWatchActivityRailsStayInsideTheOrganizationPostgres(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	resetResolvedListCacheForTest()
	t.Cleanup(resetResolvedListCacheForTest)

	fx := seedWatchActivityTenants(t, ctx, pool)
	folder, watched, orgA, orgB, viewerA, viewerB := fx.folder, fx.watched, fx.orgA, fx.orgB, fx.viewerA, fx.viewerB

	RequireWatchHistoryTenant(true)
	t.Cleanup(func() { RequireWatchHistoryTenant(false) })

	fetcher := NewFetcher(pool)
	rails := map[SectionType]json.RawMessage{
		SectionProfileActivityFeed: json.RawMessage(`{"profile_id":""}`),
		SectionTrendingOnServer:    json.RawMessage(`{"window":"7d"}`),
		SectionMostWatched:         json.RawMessage(`{"window":"week"}`),
	}
	fetch := func(t *testing.T, sectionType SectionType, ctx context.Context, userID int) []string {
		t.Helper()
		section := ResolvedSection{ID: "rail", SectionType: sectionType, ItemLimit: 20, Config: rails[sectionType]}
		result, err := fetcher.FetchOne(ctx, section, nil, []int{folder}, userID, "p-viewer", catalog.AccessFilter{AllowedLibraryIDs: []int{folder}})
		if err != nil {
			t.Fatalf("FetchOne(%s) error: %v", sectionType, err)
		}
		var ids []string
		for _, item := range result.Items {
			ids = append(ids, item.ContentID)
		}
		return ids
	}
	inTenant := func(org uuid.UUID, account int) context.Context {
		return tenancy.WithContext(ctx, tenancy.Context{OrganizationID: org, AccountID: account})
	}
	for sectionType := range rails {
		t.Run(string(sectionType), func(t *testing.T) {
			// B first, so its row comes from the query and not from A's cache entry.
			if got := fetch(t, sectionType, inTenant(orgB, viewerB), viewerB); len(got) != 0 {
				t.Fatalf("organization B sees %v, want nothing", got)
			}
			if got := fetch(t, sectionType, inTenant(orgA, viewerA), viewerA); len(got) != 1 || got[0] != watched {
				t.Fatalf("organization A sees %v, want [%s]", got, watched)
			}
			if got := fetch(t, sectionType, inTenant(orgB, viewerB), viewerB); len(got) != 0 {
				t.Fatalf("organization B after A's fetch sees %v, want nothing (shared cache)", got)
			}
			if got := fetch(t, sectionType, ctx, viewerB); len(got) != 0 {
				t.Fatalf("no tenant sees %v, want nothing", got)
			}
		})
	}

	// Silo mode: without the bound every account's history counts, as Silo built it.
	RequireWatchHistoryTenant(false)
	resetResolvedListCacheForTest()
	if got := fetch(t, SectionTrendingOnServer, ctx, viewerB); len(got) != 1 || got[0] != watched {
		t.Fatalf("Silo mode sees %v, want [%s]", got, watched)
	}
}

type watchActivityTenants struct {
	folder           int
	watched          string
	orgA, orgB       uuid.UUID
	viewerA, viewerB int
}

// seedWatchActivityTenants makes organizations A (a watcher and a viewer) and
// B (a viewer) sharing one library, and one title only A's watcher watched.
func seedWatchActivityTenants(t *testing.T, ctx context.Context, pool *pgxpool.Pool) watchActivityTenants {
	t.Helper()
	prefix := "wa-tenant-" + uuid.NewString()[:8]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var folder int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type,name,enabled) VALUES ('movies',$1,true) RETURNING id`, prefix).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	account := func(name string) int {
		var id int
		if err := pool.QueryRow(ctx, `INSERT INTO users (username,role) VALUES ($1,'user') RETURNING id`, prefix+"-"+name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	watcherA, viewerA, viewerB := account("watcher-a"), account("viewer-a"), account("viewer-b")
	organization := func(name string, owner int, members ...int) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO organizations (slug,name,status,owner_account_id) VALUES ($1,$1,'active',$2) RETURNING id`, prefix+"-"+name, owner).Scan(&id); err != nil {
			t.Fatal(err)
		}
		for _, member := range members {
			exec(`DELETE FROM organization_memberships WHERE account_id=$1`, member)
			exec(`INSERT INTO organization_memberships (organization_id,account_id,status,legacy_role) VALUES ($1,$2,'active','user')`, id, member)
		}
		return id
	}
	orgA := organization("a", watcherA, watcherA, viewerA)
	orgB := organization("b", viewerB, viewerB)
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM organization_memberships WHERE organization_id IN ($1,$2)`, orgA, orgB)
		_, _ = pool.Exec(bg, `DELETE FROM organizations WHERE id IN ($1,$2)`, orgA, orgB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id IN ($1,$2,$3)`, watcherA, viewerA, viewerB)
		_, _ = pool.Exec(bg, `DELETE FROM media_item_libraries WHERE media_folder_id=$1`, folder)
		_, _ = pool.Exec(bg, `DELETE FROM media_items WHERE content_id LIKE $1`, prefix+"%")
		_, _ = pool.Exec(bg, `DELETE FROM media_folders WHERE id=$1`, folder)
	})
	watched := prefix + "-watched-by-a"
	exec(`INSERT INTO media_items (content_id,type,title) VALUES ($1,'movie',$1)`, watched)
	exec(`INSERT INTO media_item_libraries (content_id,media_folder_id) VALUES ($1,$2)`, watched, folder)
	exec(`INSERT INTO user_watch_history (id,user_id,profile_id,media_item_id,watched_at,completed) VALUES ($1,$2,'p-watcher',$3,now()-interval '1 hour',true)`,
		prefix+"-h1", watcherA, watched)
	return watchActivityTenants{folder: folder, watched: watched, orgA: orgA, orgB: orgB, viewerA: viewerA, viewerB: viewerB}
}
