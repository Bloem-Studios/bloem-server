package bookcatalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/Silo-Server/silo-server/internal/access"
)

const (
	searchTTL   = 10 * time.Minute
	chartsTTL   = 6 * time.Hour
	popularTTL  = 15 * time.Minute
	minQueryLen = 3
	topLimit    = 20
	// pageSize is how many search results one page carries.
	pageSize   = 20
	coverRoute = "/api/bloem/v2/book-catalog/covers/"
	// chartIDGrace keeps chart and trending result ids alive past their
	// list, so an id shown just before the list expires can still be picked.
	chartIDGrace = 30 * time.Minute
	// failedTTL is how long a failed chart source is left alone, and how long
	// a resolution that a failed lookup cut short is reused.
	failedTTL = time.Minute
)

// resolveLimit is the time budget of one Resolve (a variable so tests can shorten it).
var resolveLimit = 8 * time.Second

var (
	// ErrDisabled means the platform setting turned the catalog off.
	ErrDisabled = errors.New("bookcatalog: disabled")
	// ErrResultExpired means a result id is unknown or older than its cache entry.
	ErrResultExpired = errors.New("bookcatalog: result expired")
	// ErrNotFound means a cover key is unknown or expired.
	ErrNotFound = errors.New("bookcatalog: not found")
)

// RateLimitedError means the account went over its searches or resolves per
// minute. Match
// it with errors.Is(err, ErrRateLimited) or read RetryAfter with errors.As.
type RateLimitedError struct{ RetryAfter time.Duration }

// ErrRateLimited matches any RateLimitedError with errors.Is.
var ErrRateLimited = RateLimitedError{}

func (e RateLimitedError) Error() string {
	return fmt.Sprintf("bookcatalog: rate limited, retry in %s", e.RetryAfter.Round(time.Second))
}

// Is makes every RateLimitedError match ErrRateLimited, whatever the delay.
func (RateLimitedError) Is(target error) bool { _, ok := target.(RateLimitedError); return ok }

// Viewer is who is asking.
type Viewer struct {
	UserID         int
	ProfileID      string
	OrganizationID uuid.UUID
	Scope          access.Scope
	// Language is the primary subtag of the viewer's preferred language
	// ("de"), from ViewerLanguage; empty when unknown. It picks the edition
	// an ebook request is filed under.
	Language string
}

// Marks tell the viewer a result is already in the library or requested.
type Marks struct {
	InLibrary      bool   `json:"in_library"`
	LibraryItemID  string `json:"library_item_id,omitempty"`
	RequestedHere  bool   `json:"requested_here"`
	RequestedByYou bool   `json:"requested_by_you"`
}

// Result is one book as the browser sees it. It never carries an outside URL.
type Result struct {
	ID              string   `json:"result_id"`
	Kind            Kind     `json:"kind"`
	Title           string   `json:"title"`
	Authors         []string `json:"authors"`
	Narrators       []string `json:"narrators,omitempty"`
	Year            int      `json:"year,omitempty"`
	DurationMinutes int      `json:"duration_minutes,omitempty"`
	Description     string   `json:"description,omitempty"`
	ISBN            string   `json:"isbn,omitempty"`
	ASIN            string   `json:"asin,omitempty"`
	CoverURL        string   `json:"cover_url,omitempty"`
	Marks           Marks    `json:"marks"`
}

// SearchResponse is one page of the answer to a search.
type SearchResponse struct {
	Results       []Result `json:"results"`
	SourcesFailed bool     `json:"sources_failed"`
	// HasMore says the next page has results.
	HasMore bool `json:"has_more"`
}

// TopSection is one row of top books: charts, trending or popular_here.
type TopSection struct {
	ID      string   `json:"id"`
	Results []Result `json:"results"`
}

// TopResponse is the answer to a top-books request.
type TopResponse struct {
	Sections []TopSection `json:"sections"`
}

// Resolved is a picked result with the identifiers to request it with.
type Resolved struct {
	Result Result
	Source string
	// CoverSourceURL is the outside cover URL (allowlisted), kept for the request.
	CoverSourceURL string
}

// MarkReader computes the marks for books, one entry per book in order.
type MarkReader interface {
	Marks(ctx context.Context, v Viewer, kind Kind, books []Book) ([]Marks, error)
}

// PopularReader lists what the viewer's organization asks for or reads most.
type PopularReader interface {
	Popular(ctx context.Context, org uuid.UUID, kind Kind, scope access.Scope, limit int) ([]Book, error)
}

// SettingsReader reads the platform settings.
type SettingsReader interface {
	BookCatalogEnabled(ctx context.Context) bool
	BookCatalogCountry(ctx context.Context) string
}

// ISBNChooser picks the ISBN of the edition to request a book in. language
// is a primary language subtag ("de") or empty.
type ISBNChooser interface {
	ChooseISBN(ctx context.Context, b Book, language string) (string, error)
}

// ASINFinder searches the audiobook catalog that carries ASINs.
type ASINFinder interface {
	Search(ctx context.Context, kind Kind, q, country string) ([]Book, error)
}

// Config wires the service. Sources left nil use the real outside catalogs.
type Config struct {
	HTTP     *http.Client
	Redis    *redis.Client
	Settings SettingsReader
	Marks    MarkReader
	Popular  PopularReader
	Now      func() time.Time

	// Searchers answer searches, in rank order for merging.
	Searchers []Searcher
	// Charters fill the charts section; Trending fills the trending section.
	Charters []Charter
	Trending []Charter
	ISBN     ISBNChooser
	ASIN     ASINFinder
}

// Service searches the outside catalogs for viewers.
type Service struct {
	cfg   Config
	now   func() time.Time
	cache cache
	rate  limiter
}

// NewService returns a Service.
func NewService(cfg Config) *Service {
	s := &Service{cfg: cfg, now: cfg.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if cfg.Redis != nil {
		s.cache, s.rate = redisCache{cfg.Redis}, redisLimiter{cfg.Redis}
	} else {
		s.cache, s.rate = newMemCache(s.now), newMemLimiter()
	}
	if cfg.Searchers == nil && cfg.Charters == nil && cfg.Trending == nil && cfg.ISBN == nil && cfg.ASIN == nil {
		apple := NewApple(cfg.HTTP, "")
		audible := NewAudible(cfg.HTTP)
		ol := NewOpenLibrary(cfg.HTTP, "")
		s.cfg.Searchers = []Searcher{audible, apple, ol}
		s.cfg.Charters = []Charter{apple}
		s.cfg.Trending = []Charter{ol}
		s.cfg.ISBN = ol
		s.cfg.ASIN = audible
	}
	return s
}

// Enabled reports whether the platform setting has the catalog on.
func (s *Service) Enabled(ctx context.Context) bool { return s.enabled(ctx) }

func (s *Service) enabled(ctx context.Context) bool {
	return s.cfg.Settings == nil || s.cfg.Settings.BookCatalogEnabled(ctx)
}

func (s *Service) country(ctx context.Context) string {
	if s.cfg.Settings != nil {
		if c := strings.ToLower(strings.TrimSpace(s.cfg.Settings.BookCatalogCountry(ctx))); c != "" {
			return c
		}
	}
	return "us"
}

// entry is a result as cached: the browser's view without marks, plus the book.
type entry struct {
	Result Result `json:"result"`
	Book   Book   `json:"book"`
}

// record is what a result id resolves to.
type record struct {
	Book    Book      `json:"book"`
	Kind    Kind      `json:"kind"`
	Country string    `json:"country"`
	Expires time.Time `json:"expires"`
}

// resolution is a record after Resolve looked its identifiers up. It is kept
// beside the record, per edition language, so creating the request reuses it
// without asking the sources again.
type resolution struct {
	Book Book `json:"book"`
}

func randomKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func (s *Service) put(ctx context.Context, key string, v any, ttl time.Duration) {
	if b, err := json.Marshal(v); err == nil {
		s.cache.Set(ctx, key, b, ttl)
	}
}

func (s *Service) get(ctx context.Context, key string, v any) bool {
	b, ok := s.cache.Get(ctx, key)
	return ok && json.Unmarshal(b, v) == nil
}

// AllowedCoverURL reports whether raw is a cover the server may fetch: https
// and one of the hosts the sources use.
func AllowedCoverURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".mzstatic.com") || h == "covers.openlibrary.org" || h == "m.media-amazon.com"
}

func preferredISBN(isbns []string) string {
	for _, i := range isbns {
		if isbn13(i) == i {
			return i
		}
	}
	if len(isbns) > 0 {
		return isbns[0]
	}
	return ""
}

// register gives books result ids and cover keys that live for ttl. An ebook
// result carries no ISBN: a search-level ISBN list mixes every edition and
// translation of a work, so it only feeds the marks, and Resolve picks the
// edition.
func (s *Service) register(ctx context.Context, books []Book, kind Kind, country string, ttl time.Duration) []entry {
	out := make([]entry, 0, len(books))
	items := make([]cacheItem, 0, 2*len(books))
	expires := s.now().Add(ttl)
	add := func(key string, v any) {
		if b, err := json.Marshal(v); err == nil {
			items = append(items, cacheItem{key, b})
		}
	}
	for _, b := range books {
		r := Result{
			ID:              randomKey(),
			Kind:            kind,
			Title:           b.Title,
			Authors:         nonNil(b.Authors),
			Narrators:       b.Narrators,
			Year:            b.Year,
			DurationMinutes: b.DurationMinutes,
			Description:     b.Description,
			ASIN:            b.ASIN,
		}
		if kind != KindEbook {
			r.ISBN = preferredISBN(b.ISBNs)
		}
		if AllowedCoverURL(b.CoverURL) {
			ck := randomKey()
			add("cover:"+ck, b.CoverURL)
			r.CoverURL = coverRoute + ck
		} else {
			b.CoverURL = ""
		}
		add("result:"+r.ID, record{Book: b, Kind: kind, Country: country, Expires: expires})
		out = append(out, entry{Result: r, Book: b})
	}
	s.cache.SetMany(ctx, items, ttl)
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// withMarks turns groups of entries into results with marks, asking the
// MarkReader once for all of them.
func (s *Service) withMarks(ctx context.Context, v Viewer, kind Kind, groups ...[]entry) ([][]Result, error) {
	var books []Book
	for _, g := range groups {
		for _, e := range g {
			books = append(books, e.Book)
		}
	}
	var marks []Marks
	if s.cfg.Marks != nil && len(books) > 0 {
		var err error
		if marks, err = s.cfg.Marks.Marks(ctx, v, kind, books); err != nil {
			return nil, fmt.Errorf("bookcatalog: marks: %w", err)
		}
		if len(marks) != len(books) {
			return nil, fmt.Errorf("bookcatalog: marks: got %d for %d books", len(marks), len(books))
		}
	}
	out := make([][]Result, len(groups))
	i := 0
	for gi, g := range groups {
		out[gi] = make([]Result, 0, len(g))
		for _, e := range g {
			r := e.Result
			if marks != nil {
				r.Marks = marks[i]
			}
			if e.Book.LibraryItemID != "" {
				r.Marks.InLibrary = true
				r.Marks.LibraryItemID = e.Book.LibraryItemID
			}
			out[gi] = append(out[gi], r)
			i++
		}
	}
	return out, nil
}

// Search looks a query up in the outside catalogs and answers one page of
// pageSize results (page 1 is the first). The ranked list is cached for
// searchTTL, so later pages come from the same list; a list some source
// failed to add to is cached for failedTTL only.
func (s *Service) Search(ctx context.Context, v Viewer, kind Kind, q string, page int) (SearchResponse, error) {
	if !s.enabled(ctx) {
		return SearchResponse{}, ErrDisabled
	}
	if kind != KindEbook && kind != KindAudiobook {
		return SearchResponse{}, ErrNotFound
	}
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < minQueryLen {
		return SearchResponse{Results: []Result{}}, nil
	}
	page = max(page, 1)
	now := s.now()
	if ok, retry := s.rate.Allow(ctx, searchBudget, v.UserID, now); !ok {
		return SearchResponse{}, RateLimitedError{RetryAfter: retry}
	}
	country := s.country(ctx)
	sum := sha256.Sum256([]byte(fold(q)))
	key := fmt.Sprintf("search2:%s:%s:%s", kind, country, hex.EncodeToString(sum[:16]))

	var books []Book
	failed := false
	if !s.get(ctx, key, &books) {
		var lists [][]Book
		lists, failedN := s.fanOut(len(s.cfg.Searchers), func(i int) ([]Book, error) {
			return s.cfg.Searchers[i].Search(ctx, kind, q, country)
		})
		books = Rank(q, Merge(lists...))
		failed = failedN > 0 && len(books) == 0
		switch {
		case failedN == 0:
			s.put(ctx, key, books, searchTTL)
		case len(books) > 0:
			s.put(ctx, key, books, failedTTL)
		}
	}
	start := min((page-1)*pageSize, len(books))
	end := min(start+pageSize, len(books))
	// Ids and cover keys are minted per response so they outlive the response.
	res, err := s.withMarks(ctx, v, kind, s.register(ctx, books[start:end], kind, country, searchTTL))
	if err != nil {
		return SearchResponse{}, err
	}
	return SearchResponse{Results: res[0], SourcesFailed: failed, HasMore: end < len(books)}, nil
}

// fanOut runs n source calls at once and returns the successful lists in
// source order and the number of failures.
func (s *Service) fanOut(n int, call func(i int) ([]Book, error)) ([][]Book, int) {
	lists := make([][]Book, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lists[i], errs[i] = call(i)
		}()
	}
	wg.Wait()
	failed := 0
	for i := range errs {
		if errs[i] != nil {
			lists[i] = nil
			failed++
		}
	}
	return lists, failed
}

// Top lists charts, trending and popular-here books.
func (s *Service) Top(ctx context.Context, v Viewer, kind Kind) (TopResponse, error) {
	if !s.enabled(ctx) {
		return TopResponse{}, ErrDisabled
	}
	if kind != KindEbook && kind != KindAudiobook {
		return TopResponse{}, ErrNotFound
	}
	country := s.country(ctx)
	var ids []string
	var groups [][]entry
	add := func(id string, e []entry) {
		if len(e) > 0 {
			ids, groups = append(ids, id), append(groups, e)
		}
	}
	add("charts", s.chartSection(ctx, "charts", kind, country, s.cfg.Charters))
	add("trending", s.chartSection(ctx, "trending", kind, country, s.cfg.Trending))
	add("popular_here", s.popularSection(ctx, v, kind, country))

	resp := TopResponse{Sections: []TopSection{}}
	if len(groups) == 0 {
		return resp, nil
	}
	res, err := s.withMarks(ctx, v, kind, groups...)
	if err != nil {
		return TopResponse{}, err
	}
	for i := range ids {
		resp.Sections = append(resp.Sections, TopSection{ID: ids[i], Results: res[i]})
	}
	return resp, nil
}

// errSourceResting stands for a chart source that failed within failedTTL.
var errSourceResting = errors.New("bookcatalog: source failed recently")

// chartSection caches the list with its result ids: charts and trending hold
// public data only, so every viewer shares the ids, which outlive the list by
// chartIDGrace. A source that fails is not asked again for failedTTL.
func (s *Service) chartSection(ctx context.Context, name string, kind Kind, country string, sources []Charter) []entry {
	if len(sources) == 0 {
		return nil
	}
	key := fmt.Sprintf("top:%s:%s:%s", name, kind, country)
	var entries []entry
	if s.get(ctx, key, &entries) {
		return entries
	}
	lists, failed := s.fanOut(len(sources), func(i int) ([]Book, error) {
		down := fmt.Sprintf("topdown:%s:%s:%s:%d:%s", name, kind, country, i, sources[i].Name())
		var resting bool
		if s.get(ctx, down, &resting) {
			return nil, errSourceResting
		}
		books, err := sources[i].Top(ctx, kind, country, topLimit)
		if err != nil && ctx.Err() == nil {
			s.put(ctx, down, true, failedTTL)
		}
		return books, err
	})
	entries = s.register(ctx, capBooks(Merge(lists...)), kind, country, chartsTTL+chartIDGrace)
	if failed == 0 {
		s.put(ctx, key, entries, chartsTTL)
	}
	return entries
}

func capBooks(b []Book) []Book {
	if len(b) > topLimit {
		return b[:topLimit]
	}
	return b
}

// popularSection is cached per viewer scope, not only per organization: the
// library items it names depend on which libraries and ratings the viewer may see.
func (s *Service) popularSection(ctx context.Context, v Viewer, kind Kind, country string) []entry {
	if s.cfg.Popular == nil {
		return nil
	}
	key := fmt.Sprintf("top:popular:%s:%s:%d:%s:%d", v.OrganizationID, kind, v.UserID, v.ProfileID, v.Scope.PolicyRevision)
	var books []Book
	if !s.get(ctx, key, &books) {
		var err error
		if books, err = s.cfg.Popular.Popular(ctx, v.OrganizationID, kind, v.Scope, topLimit); err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "book catalog: popular here failed", "kind", kind, "error", err)
			}
			return nil
		}
		books = capBooks(books)
		s.put(ctx, key, books, popularTTL)
	}
	return s.register(ctx, books, kind, country, popularTTL)
}

// Resolve finds the identifiers to request a picked result with. The first
// Resolve of a result asks the outside sources, within the account's resolve
// budget, and keeps the answer for the rest of the result's life; a later
// Resolve, such as the one that files the request, reuses it.
func (s *Service) Resolve(ctx context.Context, v Viewer, resultID string) (Resolved, error) {
	if !s.enabled(ctx) {
		return Resolved{}, ErrDisabled
	}
	var rec record
	if !s.get(ctx, "result:"+resultID, &rec) {
		return Resolved{}, ErrResultExpired
	}
	b, err := s.resolution(ctx, v, resultID, rec)
	if err != nil {
		return Resolved{}, err
	}

	r := Result{
		ID: resultID, Kind: rec.Kind, Title: b.Title, Authors: nonNil(b.Authors), Narrators: b.Narrators,
		Year: b.Year, DurationMinutes: b.DurationMinutes, Description: b.Description,
		ISBN: preferredISBN(b.ISBNs), ASIN: b.ASIN,
	}
	out := Resolved{Source: b.Source}
	if AllowedCoverURL(b.CoverURL) {
		out.CoverSourceURL = b.CoverURL
		ck := randomKey()
		s.put(ctx, "cover:"+ck, b.CoverURL, searchTTL)
		r.CoverURL = coverRoute + ck
	}
	// The marks still match every edition the search knew of.
	marked := b
	marked.ISBNs = unionStrings(b.ISBNs, rec.Book.ISBNs)
	res, err := s.withMarks(ctx, v, rec.Kind, []entry{{Result: r, Book: marked}})
	if err != nil {
		return Resolved{}, err
	}
	out.Result = res[0][0]
	return out, nil
}

// resolution returns the record's book with its identifiers looked up,
// reusing an earlier lookup of the same result in the same edition language.
// A lookup a source failure cut short is reused for failedTTL only.
func (s *Service) resolution(ctx context.Context, v Viewer, resultID string, rec record) (Book, error) {
	lang := ""
	if rec.Kind == KindEbook {
		if lang = openLibraryLanguage(v.Language); lang == "" {
			lang = "eng"
		}
	}
	key := "resolved:" + resultID + ":" + lang
	var kept resolution
	if s.get(ctx, key, &kept) {
		return kept.Book, nil
	}
	now := s.now()
	if ok, retry := s.rate.Allow(ctx, resolveBudget, v.UserID, now); !ok {
		return Book{}, RateLimitedError{RetryAfter: retry}
	}
	lookup, cancel := context.WithTimeout(ctx, resolveLimit)
	defer cancel()

	b := rec.Book
	settled := true
	var err error
	switch rec.Kind {
	case KindEbook:
		settled, err = s.resolveISBN(ctx, lookup, &b, v.Language)
	case KindAudiobook:
		settled, err = s.resolveASIN(ctx, lookup, &b, rec.Country)
	}
	if err != nil {
		return Book{}, err
	}
	ttl := rec.Expires.Sub(now)
	if !settled && ttl > failedTTL {
		ttl = failedTTL
	}
	if ttl > 0 {
		s.put(ctx, key, resolution{Book: b}, ttl)
	}
	return b, nil
}

func firstAuthor(b Book) string {
	if len(b.Authors) > 0 {
		return b.Authors[0]
	}
	return ""
}

// CoverSourceURL returns the outside URL a cover key stands for.
func (s *Service) CoverSourceURL(ctx context.Context, key string) (string, error) {
	var u string
	if !s.get(ctx, "cover:"+key, &u) || !AllowedCoverURL(u) {
		return "", ErrNotFound
	}
	return u, nil
}

// resolveISBN picks the edition to request an ebook in. A book with an Open
// Library work always gets its ISBN from the work's editions, in the viewer's
// language when known; the ISBNs a search found are dropped, since they mix
// every edition and translation. A book without a work keeps an ISBN its
// source gave (ISBN-13 first), or one is looked up. A book with no ISBN
// anywhere stays without. settled is false when a failed lookup left it so.
func (s *Service) resolveISBN(ctx, lookup context.Context, b *Book, language string) (settled bool, err error) {
	if b.OpenLibraryWork == "" {
		if i := preferredISBN(b.ISBNs); i != "" {
			b.ISBNs = []string{i}
			return true, nil
		}
	}
	b.ISBNs = nil
	if s.cfg.ISBN == nil {
		return true, nil
	}
	i, err := s.cfg.ISBN.ChooseISBN(lookup, *b, language)
	if errors.Is(err, ErrNoISBN) {
		return true, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		slog.WarnContext(ctx, "book catalog: choosing an ISBN failed", "error", err)
		return false, nil
	}
	b.ISBNs = []string{i}
	return true, nil
}

// resolveASIN searches Audible for a book that has no ASIN and takes the first
// result with the same title and first author. No match leaves it without.
func (s *Service) resolveASIN(ctx, lookup context.Context, b *Book, country string) (settled bool, err error) {
	if b.ASIN != "" || s.cfg.ASIN == nil {
		return true, nil
	}
	found, err := s.cfg.ASIN.Search(lookup, KindAudiobook, strings.TrimSpace(b.Title+" "+firstAuthor(*b)), country)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		slog.WarnContext(ctx, "book catalog: finding an ASIN failed", "error", err)
		return false, nil
	}
	want := BookKey(*b)
	for _, f := range found {
		if f.ASIN == "" || BookKey(f) != want {
			continue
		}
		b.ASIN = f.ASIN
		if len(b.Narrators) == 0 {
			b.Narrators = f.Narrators
		}
		if b.DurationMinutes == 0 {
			b.DurationMinutes = f.DurationMinutes
		}
		break
	}
	return true, nil
}
