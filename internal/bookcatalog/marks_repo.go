package bookcatalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// maxMarkCandidates bounds the rows one Marks call reads for its title and
// author fallback.
const maxMarkCandidates = 1000

// visibleLibrariesSQL names the libraries a viewer can see in an organization:
// enabled folders the organization owns or is entitled to, narrowed to the
// profile's scope. $1 organization, $2 whether the scope is restricted, $3 the
// allowed library ids, $4 the disabled library ids.
const visibleLibrariesSQL = `
 libs AS (
	SELECT f.id
	FROM media_folders f
	JOIN resource_owners ro ON ro.id = f.owner_id
	WHERE f.enabled
	  AND ((ro.kind = 'organization' AND ro.organization_id = $1)
	    OR (ro.kind = 'platform' AND EXISTS (
	        SELECT 1 FROM organization_entitlements e
	        WHERE e.organization_id = $1 AND e.media_folder_id = f.id
	          AND e.root_owner_id = ro.id AND e.status = 'active')))
	  AND (NOT $2::boolean OR f.id = ANY($3::int[]))
	  AND NOT (f.id = ANY($4::int[]))
 )`

// MarkRepo computes marks from Postgres.
type MarkRepo struct{ pool *pgxpool.Pool }

// NewMarkRepo returns a MarkRepo.
func NewMarkRepo(pool *pgxpool.Pool) *MarkRepo { return &MarkRepo{pool: pool} }

var _ MarkReader = (*MarkRepo)(nil)

// requestMediaType is bloem_book_requests.media_type for a kind: ebooks are
// stored as "book".
func requestMediaType(kind Kind) string {
	if kind == KindAudiobook {
		return "audiobook"
	}
	return "book"
}

// Marks returns one entry per book, in order. It runs a fixed number of
// queries whatever the number of books.
func (r *MarkRepo) Marks(ctx context.Context, v Viewer, kind Kind, books []Book) ([]Marks, error) {
	out := make([]Marks, len(books))
	if len(books) == 0 {
		return out, nil
	}
	idents, patterns := markLookups(books)
	if idents == nil {
		idents = []string{}
	}
	if patterns == nil {
		patterns = []string{}
	}
	lib, err := r.libraryIndex(ctx, v, kind, idents, patterns)
	if err != nil {
		return nil, err
	}
	req, err := r.requestIndex(ctx, v, kind, idents, patterns)
	if err != nil {
		return nil, err
	}
	for i, b := range books {
		if id := lib.find(b); id != "" {
			out[i].InLibrary, out[i].LibraryItemID = true, id
		}
		out[i].RequestedHere, out[i].RequestedByYou = req.find(b)
	}
	return out, nil
}

// markLookups gathers every identifier form and title pattern of the books.
func markLookups(books []Book) (idents, patterns []string) {
	seenI, seenP := map[string]bool{}, map[string]bool{}
	for _, b := range books {
		for _, id := range bookIdentifiers(b) {
			if !seenI[id] {
				seenI[id] = true
				idents = append(idents, id)
			}
		}
		if p := titlePattern(b.Title); p != "" && !seenP[p] {
			seenP[p] = true
			patterns = append(patterns, p)
		}
	}
	return idents, patterns
}

// titlePattern is a cheap SQL prefilter: the longest word of the normalized
// title, as a LIKE pattern. The exact comparison happens in Go.
func titlePattern(title string) string {
	best, raw := "", strings.ToLower(title)
	for _, w := range strings.Fields(NormalizeTitle(title)) {
		// Only a word that appears as written can match lower(title) in SQL.
		if len(w) > len(best) && strings.Contains(raw, w) {
			best = w
		}
	}
	if best == "" {
		return ""
	}
	best = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(best)
	return "%" + best + "%"
}

// bookIdentifiers lists the normalized ISBN forms and ASIN of a book.
func bookIdentifiers(b Book) []string {
	var out []string
	for _, isbn := range b.ISBNs {
		out = append(out, isbnForms(isbn)...)
	}
	if a := strings.ToUpper(strings.TrimSpace(b.ASIN)); a != "" {
		out = append(out, a)
	}
	return out
}

// normIdent normalizes a stored identifier the way the index on
// media_item_provider_ids does: ISBNs without hyphens or spaces, upper case.
func normIdent(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(s, "-", "")), ""))
}

// isbnForms returns the ISBN-13 and, for 978 prefixes, ISBN-10 forms.
func isbnForms(isbn string) []string {
	s := normIdent(isbn)
	switch {
	case s == "":
		return nil
	case len(s) == 13 && strings.HasPrefix(s, "978"):
		if ten, ok := isbn10(s[3:12]); ok {
			return []string{s, ten}
		}
	case len(s) == 10:
		if thirteen := isbn13(s); thirteen != "" {
			return []string{s, thirteen}
		}
	}
	return []string{s}
}

func isbn10(nine string) (string, bool) {
	sum := 0
	for i, c := range nine {
		if c < '0' || c > '9' {
			return "", false
		}
		sum += int(c-'0') * (10 - i)
	}
	switch check := (11 - sum%11) % 11; check {
	case 10:
		return nine + "X", true
	default:
		return fmt.Sprintf("%s%d", nine, check), true
	}
}

type titleAuthors struct {
	title   string
	authors []string
	id      string
}

type libraryIndex struct {
	byIdent map[string]string
	items   []titleAuthors
}

// find returns the library item id for a book, or "".
func (x libraryIndex) find(b Book) string {
	for _, id := range bookIdentifiers(b) {
		if item, ok := x.byIdent[id]; ok {
			return item
		}
	}
	return titleAuthorMatch(b, x.items)
}

// titleAuthorMatch needs the same normalized title and a shared author.
func titleAuthorMatch(b Book, items []titleAuthors) string {
	title := NormalizeTitle(b.Title)
	if title == "" || len(b.Authors) == 0 {
		return ""
	}
	for _, it := range items {
		if NormalizeTitle(it.title) != title {
			continue
		}
		for _, ba := range b.Authors {
			for _, ia := range it.authors {
				if na := NormalizeAuthor(ba); na != "" && na == NormalizeAuthor(ia) {
					return it.id
				}
			}
		}
	}
	return ""
}

func (r *MarkRepo) libraryIndex(ctx context.Context, v Viewer, kind Kind, idents, patterns []string) (libraryIndex, error) {
	x := libraryIndex{byIdent: map[string]string{}}
	scope := v.Scope
	args := []any{v.OrganizationID, scope.AllowedLibraryIDs != nil, ints(scope.AllowedLibraryIDs), ints(scope.DisabledLibraryIDs)}
	const visible = `
	 AND EXISTS (SELECT 1 FROM media_item_libraries mil JOIN libs ON libs.id = mil.media_folder_id WHERE mil.content_id = i.content_id)`
	rows, err := r.pool.Query(ctx, `WITH`+visibleLibrariesSQL+`
	 SELECT ids.content_id,
	        upper(CASE WHEN lower(ids.provider) = 'isbn'
	                   THEN regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')
	                   ELSE btrim(ids.provider_id) END)
	 FROM media_item_provider_ids ids
	 JOIN media_items i ON i.content_id = ids.content_id
	 WHERE ids.item_type = $5 AND i.type = $5 AND lower(ids.provider) IN ('isbn', 'asin')
	   AND upper(CASE WHEN lower(ids.provider) = 'isbn'
	                  THEN regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')
	                  ELSE btrim(ids.provider_id) END) = ANY($6::text[])`+visible+`
	 ORDER BY ids.content_id`, append(args, string(kind), idents)...)
	if err != nil {
		return x, fmt.Errorf("bookcatalog: library identifiers: %w", err)
	}
	for rows.Next() {
		var id, ident string
		if err := rows.Scan(&id, &ident); err != nil {
			rows.Close()
			return x, err
		}
		if _, ok := x.byIdent[ident]; !ok {
			x.byIdent[ident] = id
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return x, err
	}
	if len(patterns) == 0 {
		return x, nil
	}
	x.items, err = r.titleCandidates(ctx, args, kind, patterns)
	return x, err
}

// titleCandidates reads the bounded set of visible items whose title shares a
// word with one of the books, for the exact comparison in Go.
func (r *MarkRepo) titleCandidates(ctx context.Context, args []any, kind Kind, patterns []string) ([]titleAuthors, error) {
	const visible = `
	 AND EXISTS (SELECT 1 FROM media_item_libraries mil JOIN libs ON libs.id = mil.media_folder_id WHERE mil.content_id = i.content_id)`
	rows, err := r.pool.Query(ctx, `WITH`+visibleLibrariesSQL+`
	 SELECT i.content_id, i.title,
	        COALESCE((SELECT array_agg(p.name ORDER BY ip.sort_order)
	                  FROM item_people ip JOIN people p ON p.id = ip.person_id
	                  WHERE ip.content_id = i.content_id AND ip.kind = 7), '{}')
	 FROM media_items i
	 WHERE i.type = $5 AND lower(i.title) LIKE ANY($6::text[])`+visible+`
	 ORDER BY i.content_id LIMIT $7`, append(args, string(kind), patterns, maxMarkCandidates)...)
	if err != nil {
		return nil, fmt.Errorf("bookcatalog: library candidates: %w", err)
	}
	defer rows.Close()
	var items []titleAuthors
	for rows.Next() {
		var t titleAuthors
		if err := rows.Scan(&t.id, &t.title, &t.authors); err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

type requestRow struct {
	title, author, isbn, asin string
	mine                      bool
}

type requestIndex struct{ rows []requestRow }

// find reports whether an open request matches, and whether one is the viewer's.
// It never carries who else asked.
func (x requestIndex) find(b Book) (here, mine bool) {
	idents := map[string]bool{}
	for _, id := range bookIdentifiers(b) {
		idents[id] = true
	}
	title, author := NormalizeTitle(b.Title), ""
	if len(b.Authors) > 0 {
		author = NormalizeAuthor(b.Authors[0])
	}
	for _, rq := range x.rows {
		match := rq.isbn != "" && idents[normIdent(rq.isbn)] || rq.asin != "" && idents[strings.ToUpper(strings.TrimSpace(rq.asin))]
		if !match && rq.isbn == "" && rq.asin == "" && title != "" && author != "" {
			match = NormalizeTitle(rq.title) == title && NormalizeAuthor(rq.author) == author
		}
		if match {
			here = true
			mine = mine || rq.mine
		}
	}
	return here, mine
}

func (r *MarkRepo) requestIndex(ctx context.Context, v Viewer, kind Kind, idents, patterns []string) (requestIndex, error) {
	var x requestIndex
	rows, err := r.pool.Query(ctx, `
	 SELECT title, author, isbn, asin, requested_by_user_id = $3 AND requested_by_profile_id = $4
	 FROM bloem_book_requests
	 WHERE organization_id = $1 AND media_type = $2 AND outcome = 'active' AND status <> 'completed'
	   AND (upper(regexp_replace(isbn, '[-[:space:]]', '', 'g')) = ANY($5::text[])
	     OR upper(btrim(asin)) = ANY($5::text[])
	     OR (isbn = '' AND asin = '' AND lower(title) LIKE ANY($6::text[])))
	 ORDER BY created_at, id LIMIT $7`,
		v.OrganizationID, requestMediaType(kind), v.UserID, v.ProfileID, idents, patterns, maxMarkCandidates)
	if err != nil {
		return x, fmt.Errorf("bookcatalog: open requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var rq requestRow
		if err := rows.Scan(&rq.title, &rq.author, &rq.isbn, &rq.asin, &rq.mine); err != nil {
			return x, err
		}
		x.rows = append(x.rows, rq)
	}
	return x, rows.Err()
}

// ints returns a non-nil slice so pgx sends an empty array, not NULL.
func ints(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}
