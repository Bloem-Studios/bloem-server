package bookcatalog

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
)

const (
	// popularMinAccounts is how many distinct accounts must ask for or read a
	// book before it shows, so one person's taste never does.
	popularMinAccounts = 3
	popularRequestDays = 90
	popularReadDays    = 30
)

// PopularRepo lists popular books of one organization from Postgres.
type PopularRepo struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// NewPopularRepo returns a PopularRepo.
func NewPopularRepo(pool *pgxpool.Pool) *PopularRepo {
	return &PopularRepo{pool: pool, now: time.Now}
}

var _ PopularReader = (*PopularRepo)(nil)

type popularBook struct {
	book     Book
	accounts int
	last     time.Time
}

// Popular returns books at least three accounts of the organization requested
// in the last 90 days or read in the last 30, most popular first. It never
// reads another organization's rows and never says who.
func (r *PopularRepo) Popular(ctx context.Context, org uuid.UUID, kind Kind, scope access.Scope, limit int) ([]Book, error) {
	if limit <= 0 {
		return []Book{}, nil
	}
	now := r.now()
	found, err := r.requested(ctx, org, kind, now, limit)
	if err != nil {
		return nil, err
	}
	read, err := r.read(ctx, org, kind, scope, now, limit)
	if err != nil {
		return nil, err
	}
	found = append(found, read...)
	return rank(found, limit), nil
}

func (r *PopularRepo) requested(ctx context.Context, org uuid.UUID, kind Kind, now time.Time, limit int) ([]popularBook, error) {
	var found []popularBook
	reqRows, err := r.pool.Query(ctx, `
	 SELECT min(title), min(author), min(isbn), min(asin), count(DISTINCT requested_by_user_id), max(created_at)
	 FROM bloem_book_requests
	 WHERE organization_id = $1 AND media_type = $2 AND created_at > $3
	 GROUP BY identity_key
	 HAVING count(DISTINCT requested_by_user_id) >= $4
	 ORDER BY 5 DESC, 6 DESC LIMIT $5`,
		org, requestMediaType(kind), now.AddDate(0, 0, -popularRequestDays), popularMinAccounts, limit)
	if err != nil {
		return nil, fmt.Errorf("bookcatalog: popular requests: %w", err)
	}
	for reqRows.Next() {
		var title, author, isbn, asin string
		var p popularBook
		if err := reqRows.Scan(&title, &author, &isbn, &asin, &p.accounts, &p.last); err != nil {
			reqRows.Close()
			return nil, err
		}
		p.book = Book{Title: title, ASIN: asin}
		if author != "" {
			p.book.Authors = []string{author}
		}
		if isbn != "" {
			p.book.ISBNs = []string{isbn}
		}
		found = append(found, p)
	}
	reqRows.Close()
	return found, reqRows.Err()
}

func (r *PopularRepo) read(ctx context.Context, org uuid.UUID, kind Kind, scope access.Scope, now time.Time, limit int) ([]popularBook, error) {
	var found []popularBook
	progress := `SELECT user_id, content_id, updated_at FROM ebook_reader_progress`
	if kind == KindAudiobook {
		progress = `SELECT user_id, media_item_id AS content_id, updated_at FROM user_watch_progress`
	}
	readRows, err := r.pool.Query(ctx, `WITH`+visibleLibrariesSQL+`,
	 reads AS (`+progress+` WHERE updated_at > $5)
	 SELECT i.content_id, i.title,
	        COALESCE((SELECT array_agg(p.name ORDER BY ip.sort_order)
	                  FROM item_people ip JOIN people p ON p.id = ip.person_id
	                  WHERE ip.content_id = i.content_id AND ip.kind = 7), '{}'),
	        COALESCE((SELECT provider_id FROM media_item_provider_ids WHERE content_id = i.content_id AND lower(provider) = 'isbn' LIMIT 1), ''),
	        COALESCE((SELECT provider_id FROM media_item_provider_ids WHERE content_id = i.content_id AND lower(provider) = 'asin' LIMIT 1), ''),
	        count(DISTINCT rd.user_id), max(rd.updated_at)
	 FROM reads rd
	 JOIN media_items i ON i.content_id = rd.content_id AND i.type = $6
	 WHERE EXISTS (SELECT 1 FROM media_item_libraries mil JOIN libs ON libs.id = mil.media_folder_id WHERE mil.content_id = i.content_id)
	   AND EXISTS (SELECT 1 FROM users u JOIN organization_memberships m ON m.account_id = u.id
	               WHERE u.id = rd.user_id AND m.organization_id = $1 AND m.status = 'active')
	 GROUP BY i.content_id, i.title
	 HAVING count(DISTINCT rd.user_id) >= $7
	 ORDER BY 6 DESC, 7 DESC LIMIT $8`,
		org, scope.AllowedLibraryIDs != nil, ints(scope.AllowedLibraryIDs), ints(scope.DisabledLibraryIDs),
		now.AddDate(0, 0, -popularReadDays), string(kind), popularMinAccounts, limit)
	if err != nil {
		return nil, fmt.Errorf("bookcatalog: popular reads: %w", err)
	}
	defer readRows.Close()
	for readRows.Next() {
		var p popularBook
		var isbn, asin string
		if err := readRows.Scan(&p.book.LibraryItemID, &p.book.Title, &p.book.Authors, &isbn, &asin, &p.accounts, &p.last); err != nil {
			return nil, err
		}
		p.book.ASIN = strings.ToUpper(strings.TrimSpace(asin))
		if isbn != "" {
			p.book.ISBNs = []string{normIdent(isbn)}
		}
		found = append(found, p)
	}
	return found, readRows.Err()
}

// rank orders by distinct accounts then recency and drops repeats of one book,
// keeping the library id when the same book was both read and requested.
func rank(found []popularBook, limit int) []Book {
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].accounts != found[j].accounts {
			return found[i].accounts > found[j].accounts
		}
		return found[i].last.After(found[j].last)
	})
	out, seen := []Book{}, map[string]int{}
	for _, p := range found {
		key := BookKey(p.book)
		if at, dup := seen[key]; dup {
			// The same book read and requested: keep one, with the library id.
			if out[at].LibraryItemID == "" {
				out[at].LibraryItemID = p.book.LibraryItemID
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, p.book)
		if len(out) == limit {
			break
		}
	}
	return out
}
