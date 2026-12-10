package bookcatalog

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/catalog"
)

// maxMarkCandidates bounds the open requests one Marks call reads by identifier.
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

// minPatternLen is the shortest word used to look up title candidates: a
// shorter one matches too much to narrow anything down.
const minPatternLen = 3

// perPatternCandidates bounds the candidates each title pattern may bring, so
// one common word cannot crowd out the other books of the batch.
const perPatternCandidates = 50

// titlePattern is a cheap SQL prefilter: the longest whole word of the title
// (at least minPatternLen letters) as a LIKE pattern over title_normalized,
// which is the lower-cased title with punctuation turned into spaces. The word
// must appear unchanged in the lower-cased title, so accent folding and number
// words (title_normalized turns "three" into "3") cannot make it miss. The
// exact comparison happens in Go; a book with no such word gets no title
// fallback.
func titlePattern(title string) string {
	raw := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	whole := map[string]bool{}
	for _, w := range raw {
		whole[w] = true
	}
	best := ""
	for _, w := range strings.Fields(NormalizeTitle(title)) {
		if len(w) >= minPatternLen && len(w) > len(best) && whole[w] && !rewrittenByNormalize(w) {
			best = w
		}
	}
	if best == "" {
		return ""
	}
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(best) + "%"
}

// numberWords mirror normalize_search_number_token (migration 138), which
// title_normalized applies to each word, plus the "and" it drops.
var numberWords = func() map[string]bool {
	m := map[string]bool{"and": true}
	for _, w := range strings.Fields(`zero zeroth one first two second three third four fourth five fifth
	 six sixth seven seventh eight eighth nine ninth ten tenth eleven eleventh twelve twelfth
	 thirteen thirteenth fourteen fourteenth fifteen fifteenth sixteen sixteenth seventeen seventeenth
	 eighteen eighteenth nineteen nineteenth twenty twentieth`) {
		m[w] = true
	}
	return m
}()

// ordinalToken matches the digit ordinals ("1st", "21st") the function rewrites.
var ordinalToken = regexp.MustCompile(`^[0-9]+(st|nd|rd|th)$`)

func rewrittenByNormalize(w string) bool { return numberWords[w] || ordinalToken.MatchString(w) }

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

// Identifier lookups name item_type as a literal and repeat the expression of
// the partial index that serves them (bloem_ebook_isbn_idx for ebooks,
// bloem_audiobook_identifiers_idx for audiobooks); a bound item_type or a
// different expression falls back to a scan of media_item_provider_ids. $5 is
// the identifier list, maturity limits bind from $6.
const (
	ebookIdentSQL = `
	 hit AS MATERIALIZED (
	  SELECT ids.content_id, upper(regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')) AS ident
	  FROM media_item_provider_ids ids
	  WHERE ids.item_type = 'ebook' AND lower(ids.provider) = 'isbn'
	    AND upper(regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')) = ANY($5::text[]))`
	audiobookIdentSQL = `
	 hit AS MATERIALIZED (
	  SELECT ids.content_id,
	         upper(CASE WHEN lower(ids.provider) = 'isbn'
	                    THEN regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')
	                    ELSE btrim(ids.provider_id) END) AS ident
	  FROM media_item_provider_ids ids
	  WHERE ids.item_type = 'audiobook' AND lower(ids.provider) IN ('isbn', 'asin')
	    AND upper(CASE WHEN lower(ids.provider) = 'isbn'
	                   THEN regexp_replace(ids.provider_id, '[-[:space:]]', '', 'g')
	                   ELSE btrim(ids.provider_id) END) = ANY($5::text[]))`
)

func identSQL(kind Kind) string {
	if kind == KindAudiobook {
		return audiobookIdentSQL
	}
	return ebookIdentSQL
}

// itemGuards is what makes item i visible to the viewer: in a library the
// scope can see and in none it disabled, with a live file there, within the
// profile's maturity limits. args are the bound arguments so far ($1-$4 from
// visibleLibrariesSQL first); the limits bind after them.
func itemGuards(scope access.Scope, args []any) (string, []any) {
	sql := `
	 AND EXISTS (SELECT 1 FROM media_item_libraries mil JOIN libs ON libs.id = mil.media_folder_id WHERE mil.content_id = i.content_id)
	 AND NOT EXISTS (SELECT 1 FROM media_item_libraries mil WHERE mil.content_id = i.content_id AND mil.media_folder_id = ANY($4::int[]))
	 AND EXISTS (SELECT 1 FROM media_files mf JOIN libs ON libs.id = mf.media_folder_id WHERE mf.content_id = i.content_id AND mf.missing_since IS NULL)`
	var conds []string
	idx := len(args) + 1
	catalog.ApplyMaturityLimits("i", catalog.AccessFilter{MaturityLimits: scope.MaturityLimits}, &conds, &args, &idx)
	if len(conds) > 0 {
		sql += "\n\t AND " + strings.Join(conds, "\n\t AND ")
	}
	return sql, args
}

func baseArgs(v Viewer) []any {
	s := v.Scope
	return []any{v.OrganizationID, s.AllowedLibraryIDs != nil, ints(s.AllowedLibraryIDs), ints(s.DisabledLibraryIDs)}
}

// identifierMatches adds the visible library items carrying one of the
// identifiers to byIdent, the first item by content id for each identifier.
func (r *MarkRepo) identifierMatches(ctx context.Context, v Viewer, kind Kind, idents []string, byIdent map[string]string) error {
	guards, args := itemGuards(v.Scope, append(baseArgs(v), idents))
	rows, err := r.pool.Query(ctx, `WITH`+visibleLibrariesSQL+`,`+identSQL(kind)+`
	 SELECT hit.content_id, hit.ident FROM hit JOIN media_items i ON i.content_id = hit.content_id
	 WHERE true`+guards+`
	 ORDER BY hit.content_id`, args...)
	if err != nil {
		return fmt.Errorf("bookcatalog: library identifiers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, ident string
		if err := rows.Scan(&id, &ident); err != nil {
			return err
		}
		if _, ok := byIdent[ident]; !ok {
			byIdent[ident] = id
		}
	}
	return rows.Err()
}

func (r *MarkRepo) libraryIndex(ctx context.Context, v Viewer, kind Kind, idents, patterns []string) (libraryIndex, error) {
	x := libraryIndex{byIdent: map[string]string{}}
	if len(idents) > 0 {
		if err := r.identifierMatches(ctx, v, kind, idents, x.byIdent); err != nil {
			return x, err
		}
	}
	if len(patterns) == 0 {
		return x, nil
	}
	var err error
	x.items, err = r.titleCandidates(ctx, v, kind, patterns)
	return x, err
}

// titleCandidates reads, for each title pattern, a bounded set of visible
// items whose normalized title contains it, for the exact comparison in Go.
func (r *MarkRepo) titleCandidates(ctx context.Context, v Viewer, kind Kind, patterns []string) ([]titleAuthors, error) {
	guards, args := itemGuards(v.Scope, append(baseArgs(v), string(kind), patterns, perPatternCandidates))
	rows, err := r.pool.Query(ctx, `WITH`+visibleLibrariesSQL+`
	 SELECT DISTINCT c.content_id, c.title,
	        COALESCE((SELECT array_agg(p.name ORDER BY ip.sort_order)
	                  FROM item_people ip JOIN people p ON p.id = ip.person_id
	                  WHERE ip.content_id = c.content_id AND ip.kind = 7), '{}')
	 FROM unnest($6::text[]) AS pat(p)
	 CROSS JOIN LATERAL (
	  SELECT i.content_id, i.title FROM media_items i
	  WHERE i.type = $5 AND i.title_normalized LIKE pat.p`+guards+`
	  ORDER BY i.content_id LIMIT $7) c
	 ORDER BY c.content_id`, args...)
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
// A request matches on a shared ISBN or ASIN, or on the same normalized title
// and first author, whether or not it carries identifiers. It never carries
// who else asked.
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
		if !match && title != "" && author != "" {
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
	const open = `organization_id = $1 AND media_type = $2 AND outcome = 'active' AND status <> 'completed'`
	rows, err := r.pool.Query(ctx, `
	 (SELECT title, author, isbn, asin, requested_by_user_id = $3 AND requested_by_profile_id = $4
	  FROM bloem_book_requests
	  WHERE `+open+`
	    AND (upper(regexp_replace(isbn, '[-[:space:]]', '', 'g')) = ANY($5::text[]) OR upper(btrim(asin)) = ANY($5::text[]))
	  ORDER BY created_at, id LIMIT $8)
	 UNION ALL
	 SELECT r.title, r.author, r.isbn, r.asin, r.mine
	 FROM unnest($6::text[]) AS pat(p)
	 CROSS JOIN LATERAL (
	  SELECT title, author, isbn, asin, requested_by_user_id = $3 AND requested_by_profile_id = $4 AS mine
	  FROM bloem_book_requests
	  WHERE `+open+` AND lower(title) LIKE pat.p
	  ORDER BY created_at, id LIMIT $7) r`,
		v.OrganizationID, requestMediaType(kind), v.UserID, v.ProfileID, idents, patterns, perPatternCandidates, maxMarkCandidates)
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
