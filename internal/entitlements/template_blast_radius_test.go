package entitlements

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type stubBlastRadiusCountRow struct {
	key   string
	count int
}

type stubBlastRadiusRows struct {
	pgx.Rows
	items []stubBlastRadiusCountRow
	idx   int
}

func (r *stubBlastRadiusRows) Next() bool {
	if r.idx >= len(r.items) {
		return false
	}
	r.idx++
	return true
}

func (r *stubBlastRadiusRows) Scan(dest ...any) error {
	item := r.items[r.idx-1]
	*(dest[0].(*string)) = item.key
	*(dest[1].(*int)) = item.count
	return nil
}

func (r *stubBlastRadiusRows) Err() error { return nil }
func (r *stubBlastRadiusRows) Close()     {}

type stubBlastRadiusQuerier struct {
	orgRows    []stubBlastRadiusCountRow
	directRows []stubBlastRadiusCountRow
	queries    []string
	lastKeys   []string
}

func (q *stubBlastRadiusQuerier) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	q.queries = append(q.queries, sql)
	if len(args) > 0 {
		if keys, ok := args[0].([]string); ok {
			q.lastKeys = append([]string(nil), keys...)
		}
	}
	if strings.Contains(sql, "o.is_default") {
		return &stubBlastRadiusRows{items: q.directRows}, nil
	}
	return &stubBlastRadiusRows{items: q.orgRows}, nil
}

func TestAttachTemplateBlastRadiusUnit(t *testing.T) {
	ctx := context.Background()

	t.Run("empty list does not query", func(t *testing.T) {
		querier := &stubBlastRadiusQuerier{}
		if err := attachTemplateBlastRadius(ctx, querier, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(querier.queries) != 0 {
			t.Fatalf("queries = %d, want 0", len(querier.queries))
		}
	})

	t.Run("populates zero for unused templates and accurate counts for assigned templates", func(t *testing.T) {
		querier := &stubBlastRadiusQuerier{
			orgRows: []stubBlastRadiusCountRow{
				{key: "pro", count: 4},
			},
			directRows: []stubBlastRadiusCountRow{
				{key: "pro", count: 12},
				{key: "starter", count: 3},
			},
		}
		templates := []Template{
			{Key: "unused", Revision: 1},
			{Key: "pro", Revision: 2},
			{Key: "pro", Revision: 1},
			{Key: "starter", Revision: 1},
		}
		if err := attachTemplateBlastRadius(ctx, querier, templates); err != nil {
			t.Fatalf("attachTemplateBlastRadius: %v", err)
		}
		if len(querier.queries) != 2 {
			t.Fatalf("queries = %d, want 2", len(querier.queries))
		}
		if len(querier.lastKeys) != 3 {
			t.Fatalf("deduplicated keys = %v, want 3 unique keys", querier.lastKeys)
		}
		if templates[0].OrganizationCount != 0 || templates[0].DirectAccountCount != 0 {
			t.Fatalf("unused counts = (%d, %d), want (0, 0)", templates[0].OrganizationCount, templates[0].DirectAccountCount)
		}
		if templates[1].OrganizationCount != 4 || templates[1].DirectAccountCount != 12 {
			t.Fatalf("pro rev 2 counts = (%d, %d), want (4, 12)", templates[1].OrganizationCount, templates[1].DirectAccountCount)
		}
		if templates[2].OrganizationCount != 4 || templates[2].DirectAccountCount != 12 {
			t.Fatalf("pro rev 1 counts = (%d, %d), want (4, 12)", templates[2].OrganizationCount, templates[2].DirectAccountCount)
		}
		if templates[3].OrganizationCount != 0 || templates[3].DirectAccountCount != 3 {
			t.Fatalf("starter counts = (%d, %d), want (0, 3)", templates[3].OrganizationCount, templates[3].DirectAccountCount)
		}
	})
}
