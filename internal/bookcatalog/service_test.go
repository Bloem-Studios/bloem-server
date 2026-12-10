package bookcatalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/Silo-Server/silo-server/internal/access"
)

type fakeSearcher struct {
	name  string
	books []Book
	err   error
	calls atomic.Int32
	last  atomic.Value
}

func (f *fakeSearcher) Name() string { return f.name }
func (f *fakeSearcher) Search(_ context.Context, _ Kind, q, _ string) ([]Book, error) {
	f.calls.Add(1)
	f.last.Store(q)
	return f.books, f.err
}

type fakeCharter struct {
	books []Book
	err   error
}

func (f *fakeCharter) Name() string { return "chart" }
func (f *fakeCharter) Top(context.Context, Kind, string, int) ([]Book, error) {
	return f.books, f.err
}

type fakeISBN struct {
	isbn  string
	err   error
	calls *atomic.Int32
}

func (f fakeISBN) ChooseISBN(context.Context, Book, string) (string, error) {
	if f.calls != nil {
		f.calls.Add(1)
	}
	return f.isbn, f.err
}

type fakePopular struct {
	books []Book
	err   error
}

func (f fakePopular) Popular(context.Context, uuid.UUID, Kind, access.Scope, int) ([]Book, error) {
	return f.books, f.err
}

type fakeMarks struct {
	calls atomic.Int32
	err   error
}

func (f *fakeMarks) Marks(_ context.Context, _ Viewer, _ Kind, books []Book) ([]Marks, error) {
	f.calls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]Marks, len(books))
	for i, b := range books {
		out[i].RequestedHere = b.Title == "Mistborn"
	}
	return out, nil
}

type fakeSettings struct{ enabled bool }

func (f fakeSettings) BookCatalogEnabled(context.Context) bool { return f.enabled }
func (f fakeSettings) BookCatalogCountry(context.Context) string {
	return "us"
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

var ctx = context.Background()

func newClock() *clock { return &clock{t: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)} }

func mistborn() Book {
	return Book{Title: "Mistborn", Authors: []string{"Brandon Sanderson"}, Source: "apple",
		CoverURL: "https://is1-ssl.mzstatic.com/image/cover.jpg"}
}

func TestSearchSkipsFailingSource(t *testing.T) {
	bad := &fakeSearcher{name: "a", err: errors.New("boom")}
	good := &fakeSearcher{name: "b", books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{bad, good}, Now: newClock().now})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if err != nil || len(resp.Results) != 1 || resp.SourcesFailed {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestSearchAllSourcesDown(t *testing.T) {
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{err: errors.New("x")}, &fakeSearcher{err: errors.New("y")}}})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if err != nil || !resp.SourcesFailed || len(resp.Results) != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestSearchCachesTenMinutes(t *testing.T) {
	clk := newClock()
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{src}, Now: clk.now})
	for i := 0; i < 2; i++ {
		if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "Mistborn", 1); err != nil {
			t.Fatal(err)
		}
	}
	// Same query after normalizing case and punctuation.
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, " mistborn! ", 1); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("calls within 10 min = %d, want 1", n)
	}
	clk.t = clk.t.Add(10*time.Minute + time.Second)
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "Mistborn", 1); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls after 10 min = %d, want 2", n)
	}
}

func TestSearchDoesNotCacheFailure(t *testing.T) {
	src := &fakeSearcher{err: errors.New("x")}
	s := NewService(Config{Searchers: []Searcher{src}})
	_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
}

func TestSearchPagesOneCachedList(t *testing.T) {
	var books []Book
	for i := 0; i < 45; i++ {
		books = append(books, Book{Title: fmt.Sprintf("Mistborn %d", i), Authors: []string{"Brandon Sanderson"}})
	}
	src := &fakeSearcher{books: books}
	s := NewService(Config{Searchers: []Searcher{src}, Now: newClock().now})
	seen := map[string]bool{}
	for page, want := range map[int]struct {
		n    int
		more bool
	}{1: {20, true}, 2: {20, true}, 3: {5, false}, 4: {0, false}} {
		resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", page)
		if err != nil || len(resp.Results) != want.n || resp.HasMore != want.more || resp.Results == nil {
			t.Fatalf("page %d: %d results, has_more %v, err %v", page, len(resp.Results), resp.HasMore, err)
		}
		for _, r := range resp.Results {
			if seen[r.Title] {
				t.Fatalf("page %d repeats %q", page, r.Title)
			}
			seen[r.Title] = true
		}
	}
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("source calls = %d, want 1", n)
	}
}

func TestSearchKeepsAPartialListOneMinute(t *testing.T) {
	clk := newClock()
	good := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{good, &fakeSearcher{err: errors.New("x")}}, Now: clk.now})
	for i := 0; i < 2; i++ {
		if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
			t.Fatal(err)
		}
	}
	if n := good.calls.Load(); n != 1 {
		t.Fatalf("calls within a minute = %d, want 1", n)
	}
	clk.t = clk.t.Add(failedTTL + time.Second)
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
		t.Fatal(err)
	}
	if n := good.calls.Load(); n != 2 {
		t.Fatalf("calls after a minute = %d, want 2", n)
	}
}

func TestSearchShortQuery(t *testing.T) {
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{src}})
	for i := 0; i < 40; i++ { // short queries never count toward the limit
		resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, " mi ", 1)
		if err != nil || resp.Results == nil || len(resp.Results) != 0 {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	}
	if src.calls.Load() != 0 {
		t.Fatal("short query reached a source")
	}
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
		t.Fatal(err)
	}
}

func TestSearchRateLimit30PerMinute(t *testing.T) {
	clk := newClock()
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{books: []Book{mistborn()}}}, Now: clk.now})
	for i := 0; i < 30; i++ { // cache hits count too
		if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	_, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	var rl RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Search(ctx, Viewer{UserID: 2}, KindEbook, "mistborn", 1); err != nil {
		t.Fatalf("other account: %v", err)
	}
	clk.t = clk.t.Add(time.Minute)
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
		t.Fatalf("next minute: %v", err)
	}
}

func TestRedisCacheAndRateLimit(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Redis: rdb, Searchers: []Searcher{src}})
	first, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if err != nil {
		t.Fatal(err)
	}
	// A second node sees the first node's cache and result records.
	s2 := NewService(Config{Redis: rdb, Searchers: []Searcher{src}})
	if _, err := s2.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil || src.calls.Load() != 1 {
		t.Fatalf("calls=%d err=%v", src.calls.Load(), err)
	}
	if _, err := s2.Resolve(ctx, Viewer{UserID: 1}, first.Results[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, k := range mr.Keys() {
		if !strings.HasPrefix(k, "bloem:bookcatalog:") {
			t.Fatalf("key %q lacks prefix", k)
		}
	}
	for i := 0; i < 28; i++ {
		_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	}
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
}

func TestResultCoverURLIsBloemRoute(t *testing.T) {
	evil := Book{Title: "Evil", Authors: []string{"X"}, CoverURL: "https://evil.example.com/c.jpg"}
	plain := Book{Title: "Plain", Authors: []string{"Y"}, CoverURL: "http://is1-ssl.mzstatic.com/c.jpg"}
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{books: []Book{mistborn(), evil, plain}}}})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if err != nil || len(resp.Results) != 3 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	cover := resp.Results[0].CoverURL
	if !strings.HasPrefix(cover, "/api/bloem/v2/book-catalog/covers/") || strings.Contains(cover, "mzstatic") {
		t.Fatalf("cover = %q", cover)
	}
	key := strings.TrimPrefix(cover, "/api/bloem/v2/book-catalog/covers/")
	u, err := s.CoverSourceURL(ctx, key)
	if err != nil || u != "https://is1-ssl.mzstatic.com/image/cover.jpg" {
		t.Fatalf("u=%q err=%v", u, err)
	}
	if _, err := s.CoverSourceURL(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if resp.Results[1].CoverURL != "" || resp.Results[2].CoverURL != "" {
		t.Fatal("non-allowlisted cover got a key")
	}
}

func TestAllowedCoverURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://is3-ssl.mzstatic.com/a.jpg":      true,
		"https://covers.openlibrary.org/b/1.jpg":  true,
		"https://m.media-amazon.com/images/a.jpg": true,
		"https://mzstatic.com.evil.com/a.jpg":     false,
		"https://evilmzstatic.com/a.jpg":          false,
		"http://covers.openlibrary.org/b/1.jpg":   false,
		"https://user@covers.openlibrary.org/x":   false,
		"https://covers.openlibrary.org:8443/x":   false,
		"":                                        false,
	} {
		if got := AllowedCoverURL(raw); got != want {
			t.Errorf("AllowedCoverURL(%q) = %v", raw, got)
		}
	}
}

func resolveID(t *testing.T, s *Service, kind Kind, b Book) string {
	t.Helper()
	s.cfg.Searchers = []Searcher{&fakeSearcher{books: []Book{b}}}
	resp, err := s.Search(ctx, Viewer{UserID: 9}, kind, b.Title, 1)
	if err != nil || len(resp.Results) != 1 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	return resp.Results[0].ID
}

func TestResolveEbookChoosesISBN(t *testing.T) {
	s := NewService(Config{ISBN: fakeISBN{isbn: "9780765311788"}, Searchers: []Searcher{}})
	id := resolveID(t, s, KindEbook, mistborn())
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, id)
	if err != nil || got.Result.ISBN != "9780765311788" || got.Source != "apple" ||
		got.CoverSourceURL != "https://is1-ssl.mzstatic.com/image/cover.jpg" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

// The search-level ISBN list of an Open Library work mixes translations, so a
// work's ISBN always comes from its editions.
func TestResolveEbookWithWorkIgnoresSearchISBNs(t *testing.T) {
	var calls atomic.Int32
	b := mistborn()
	b.OpenLibraryWork = "OL5738148W"
	b.ISBNs = []string{"9783453523364", "9788419260444"}
	s := NewService(Config{ISBN: fakeISBN{isbn: "9781938570599", calls: &calls}, Searchers: []Searcher{}})
	id := resolveID(t, s, KindEbook, b)
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, id)
	if err != nil || got.Result.ISBN != "9781938570599" || calls.Load() != 1 {
		t.Fatalf("got=%+v calls=%d err=%v", got, calls.Load(), err)
	}
}

func TestEbookSearchResultsCarryNoISBN(t *testing.T) {
	b := mistborn()
	b.ISBNs = []string{"9783453523364"}
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{books: []Book{b}}}})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1)
	if err != nil || resp.Results[0].ISBN != "" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	resp, _ = s.Search(ctx, Viewer{UserID: 1}, KindAudiobook, "mistborn", 1)
	if resp.Results[0].ISBN != "9783453523364" {
		t.Fatalf("audiobook result lost its ISBN: %+v", resp)
	}
}

func TestResolveEbookKeepsExistingISBN(t *testing.T) {
	b := mistborn()
	b.ISBNs = []string{"0765311786", "9780765311788"}
	s := NewService(Config{ISBN: fakeISBN{err: errors.New("must not be called")}, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindEbook, b))
	if err != nil || got.Result.ISBN != "9780765311788" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestResolveEbookNoISBN(t *testing.T) {
	s := NewService(Config{ISBN: fakeISBN{err: ErrNoISBN}, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindEbook, mistborn()))
	if err != nil || got.Result.ISBN != "" || got.Result.Title != "Mistborn" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestResolveAudiobookFindsASIN(t *testing.T) {
	audible := &fakeSearcher{name: "audible", books: []Book{
		{Title: "Other Book", Authors: []string{"Someone"}, ASIN: "B0WRONG000"},
		{Title: "Mistborn: The Final Empire", Authors: []string{"Brandon Sanderson"}, ASIN: "B0ABCDEFGH", Narrators: []string{"Michael Kramer"}},
	}}
	s := NewService(Config{ASIN: audible, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindAudiobook, mistborn()))
	if err != nil || got.Result.ASIN != "B0ABCDEFGH" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if q, _ := audible.last.Load().(string); q != "Mistborn Brandon Sanderson" {
		t.Fatalf("audible query = %q", q)
	}
}

func TestResolveAudiobookNoMatch(t *testing.T) {
	audible := &fakeSearcher{books: []Book{{Title: "Other", Authors: []string{"Z"}, ASIN: "B0WRONG000"}}}
	s := NewService(Config{ASIN: audible, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindAudiobook, mistborn()))
	if err != nil || got.Result.ASIN != "" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestResolveExpired(t *testing.T) {
	clk := newClock()
	s := NewService(Config{Searchers: []Searcher{}, Now: clk.now})
	if _, err := s.Resolve(ctx, Viewer{}, "unknown"); !errors.Is(err, ErrResultExpired) {
		t.Fatalf("err = %v", err)
	}
	id := resolveID(t, s, KindEbook, mistborn())
	clk.t = clk.t.Add(11 * time.Minute)
	if _, err := s.Resolve(ctx, Viewer{}, id); !errors.Is(err, ErrResultExpired) {
		t.Fatalf("err = %v", err)
	}
}

func ids(sections []TopSection) []string {
	var out []string
	for _, s := range sections {
		out = append(out, s.ID)
	}
	return out
}

func TestTopSectionsOrderAndOmitEmpty(t *testing.T) {
	lib := Book{Title: "Library Book", Authors: []string{"L"}, LibraryItemID: "item-1"}
	s := NewService(Config{
		Charters:  []Charter{&fakeCharter{books: []Book{mistborn()}}},
		Trending:  []Charter{&fakeCharter{books: []Book{{Title: "Trend", Authors: []string{"T"}}}}},
		Popular:   fakePopular{books: []Book{lib}},
		Searchers: []Searcher{},
	})
	resp, err := s.Top(ctx, Viewer{UserID: 1}, KindEbook)
	if err != nil || strings.Join(ids(resp.Sections), ",") != "charts,trending,popular_here" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	m := resp.Sections[2].Results[0].Marks
	if !m.InLibrary || m.LibraryItemID != "item-1" {
		t.Fatalf("marks = %+v", m)
	}

	// An empty section and a failing source are both omitted.
	s = NewService(Config{
		Charters:  []Charter{&fakeCharter{err: errors.New("flaky")}},
		Trending:  []Charter{&fakeCharter{}},
		Popular:   fakePopular{books: []Book{lib}},
		Searchers: []Searcher{},
	})
	resp, err = s.Top(ctx, Viewer{UserID: 1}, KindEbook)
	if err != nil || strings.Join(ids(resp.Sections), ",") != "popular_here" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	// No popular reader: section omitted.
	s = NewService(Config{Charters: []Charter{&fakeCharter{books: []Book{mistborn()}}}, Searchers: []Searcher{}})
	resp, _ = s.Top(ctx, Viewer{UserID: 1}, KindEbook)
	if strings.Join(ids(resp.Sections), ",") != "charts" {
		t.Fatalf("resp=%+v", resp)
	}
}

func TestTopFailureRestsSourceOneMinute(t *testing.T) {
	clk := newClock()
	c := &flakyCharter{}
	s := NewService(Config{Charters: []Charter{c}, Searchers: []Searcher{}, Now: clk.now})
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 0 {
		t.Fatalf("first = %+v", r)
	}
	// Within a minute the failed source is not asked again.
	clk.t = clk.t.Add(59 * time.Second)
	if r, _ := s.Top(ctx, Viewer{UserID: 2}, KindEbook); len(r.Sections) != 0 || c.calls != 1 {
		t.Fatalf("while resting = %+v calls=%d", r, c.calls)
	}
	clk.t = clk.t.Add(2 * time.Second)
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 1 || c.calls != 2 {
		t.Fatalf("after a minute = %+v calls=%d", r, c.calls)
	}
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 1 || c.calls != 2 {
		t.Fatalf("cached = %+v calls=%d", r, c.calls)
	}
}

func TestChartIDsSharedAcrossViewsAndOutliveList(t *testing.T) {
	clk := newClock()
	s := NewService(Config{Charters: []Charter{&fakeCharter{books: []Book{mistborn()}}}, Searchers: []Searcher{}, Now: clk.now})
	first, err := s.Top(ctx, Viewer{UserID: 1}, KindAudiobook)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := s.Top(ctx, Viewer{UserID: 2}, KindAudiobook)
	a, b := first.Sections[0].Results[0], second.Sections[0].Results[0]
	if a.ID != b.ID || a.CoverURL != b.CoverURL {
		t.Fatalf("ids minted per view: %q/%q %q/%q", a.ID, b.ID, a.CoverURL, b.CoverURL)
	}
	// Shown just before the list expires, the id still resolves afterwards.
	clk.t = clk.t.Add(chartsTTL - time.Second)
	last, _ := s.Top(ctx, Viewer{UserID: 3}, KindAudiobook)
	clk.t = clk.t.Add(10 * time.Minute)
	if _, err := s.Resolve(ctx, Viewer{UserID: 3}, last.Sections[0].Results[0].ID); err != nil {
		t.Fatalf("resolve after the list expired: %v", err)
	}
}

type flakyCharter struct{ calls int }

func (f *flakyCharter) Name() string { return "flaky" }
func (f *flakyCharter) Top(context.Context, Kind, string, int) ([]Book, error) {
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("down")
	}
	return []Book{mistborn()}, nil
}

func TestMarksOncePerResponseAndErrors(t *testing.T) {
	m := &fakeMarks{}
	s := NewService(Config{
		Marks:     m,
		Charters:  []Charter{&fakeCharter{books: []Book{mistborn()}}},
		Trending:  []Charter{&fakeCharter{books: []Book{{Title: "Trend", Authors: []string{"T"}}}}},
		Searchers: []Searcher{},
	})
	resp, err := s.Top(ctx, Viewer{UserID: 1}, KindEbook)
	if err != nil || m.calls.Load() != 1 || !resp.Sections[0].Results[0].Marks.RequestedHere || resp.Sections[1].Results[0].Marks.RequestedHere {
		t.Fatalf("resp=%+v calls=%d err=%v", resp, m.calls.Load(), err)
	}
	m.err = errors.New("db down")
	if _, err := s.Top(ctx, Viewer{UserID: 1}, KindEbook); err == nil {
		t.Fatal("marks error was swallowed")
	}
}

func TestDisabled(t *testing.T) {
	s := NewService(Config{Settings: fakeSettings{enabled: false}, Searchers: []Searcher{}})
	if _, err := s.Search(ctx, Viewer{}, KindEbook, "mistborn", 1); !errors.Is(err, ErrDisabled) {
		t.Fatalf("search: %v", err)
	}
	if _, err := s.Top(ctx, Viewer{}, KindEbook); !errors.Is(err, ErrDisabled) {
		t.Fatalf("top: %v", err)
	}
	if _, err := s.Resolve(ctx, Viewer{}, "x"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("resolve: %v", err)
	}
}

func TestResolveSourceErrorsDegrade(t *testing.T) {
	s := NewService(Config{ISBN: fakeISBN{err: errors.New("down")}, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindEbook, mistborn()))
	if err != nil || got.Result.ISBN != "" || got.Result.Title != "Mistborn" {
		t.Fatalf("ebook: got=%+v err=%v", got, err)
	}
	s = NewService(Config{ASIN: &fakeSearcher{err: errors.New("down")}, Searchers: []Searcher{}})
	got, err = s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindAudiobook, mistborn()))
	if err != nil || got.Result.ASIN != "" || got.Result.Title != "Mistborn" {
		t.Fatalf("audiobook: got=%+v err=%v", got, err)
	}
}

func TestCachedResultIDsOutliveTheCacheEntry(t *testing.T) {
	clk := newClock()
	s := NewService(Config{ISBN: fakeISBN{isbn: "9780765311788"}, Searchers: []Searcher{&fakeSearcher{books: []Book{mistborn()}}}, Now: clk.now})
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(9 * time.Minute)
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn", 1) // cache hit
	if err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(2 * time.Minute)
	if _, err := s.Resolve(ctx, Viewer{UserID: 1}, resp.Results[0].ID); err != nil {
		t.Fatalf("resolve after cache hit: %v", err)
	}
	key := strings.TrimPrefix(resp.Results[0].CoverURL, "/api/bloem/v2/book-catalog/covers/")
	if _, err := s.CoverSourceURL(ctx, key); err != nil {
		t.Fatalf("cover after cache hit: %v", err)
	}
}

type blockingSource struct{}

func (blockingSource) Name() string { return "block" }
func (blockingSource) Search(c context.Context, _ Kind, _, _ string) ([]Book, error) {
	<-c.Done()
	return nil, c.Err()
}
func (blockingSource) ChooseISBN(c context.Context, _ Book, _ string) (string, error) {
	<-c.Done()
	return "", c.Err()
}

func TestResolveBudgetExpiryDegrades(t *testing.T) {
	old := resolveLimit
	resolveLimit = 20 * time.Millisecond
	defer func() { resolveLimit = old }()

	s := NewService(Config{ISBN: blockingSource{}, Searchers: []Searcher{}})
	got, err := s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindEbook, mistborn()))
	if err != nil || got.Result.ISBN != "" || got.Result.Title != "Mistborn" {
		t.Fatalf("ebook: got=%+v err=%v", got, err)
	}
	s = NewService(Config{ASIN: blockingSource{}, Searchers: []Searcher{}})
	got, err = s.Resolve(ctx, Viewer{UserID: 9}, resolveID(t, s, KindAudiobook, mistborn()))
	if err != nil || got.Result.ASIN != "" || got.CoverSourceURL == "" {
		t.Fatalf("audiobook: got=%+v err=%v", got, err)
	}
}

func TestResolveCallerCancelStillFails(t *testing.T) {
	s := NewService(Config{ISBN: blockingSource{}, Searchers: []Searcher{}})
	id := resolveID(t, s, KindEbook, mistborn())
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Resolve(c, Viewer{UserID: 9}, id); err == nil {
		t.Fatal("cancelled caller got no error")
	}
}

// countingASIN is an ASIN finder that counts calls and can be switched off.
type countingASIN struct {
	calls atomic.Int32
	down  atomic.Bool
}

func (c *countingASIN) Search(context.Context, Kind, string, string) ([]Book, error) {
	c.calls.Add(1)
	if c.down.Load() {
		return nil, errors.New("down")
	}
	return []Book{{Title: "Mistborn", Authors: []string{"Brandon Sanderson"}, ASIN: "B0ABCDEFGH"}}, nil
}

func TestResolveKeepsTheAnswerForCreate(t *testing.T) {
	clk := newClock()
	audible := &countingASIN{}
	s := NewService(Config{ASIN: audible, Searchers: []Searcher{}, Now: clk.now})
	id := resolveID(t, s, KindAudiobook, mistborn())
	first, err := s.Resolve(ctx, Viewer{UserID: 9}, id)
	if err != nil || first.Result.ASIN != "B0ABCDEFGH" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	// The create's Resolve reuses the answer even after the source went down.
	audible.down.Store(true)
	clk.t = clk.t.Add(9 * time.Minute)
	again, err := s.Resolve(ctx, Viewer{UserID: 9}, id)
	if err != nil || again.Result.ASIN != "B0ABCDEFGH" || audible.calls.Load() != 1 {
		t.Fatalf("again=%+v calls=%d err=%v", again, audible.calls.Load(), err)
	}
	// The kept answer dies with the result.
	clk.t = clk.t.Add(2 * time.Minute)
	if _, err := s.Resolve(ctx, Viewer{UserID: 9}, id); !errors.Is(err, ErrResultExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestResolveFailedLookupKeptOneMinute(t *testing.T) {
	clk := newClock()
	audible := &countingASIN{}
	audible.down.Store(true)
	s := NewService(Config{ASIN: audible, Searchers: []Searcher{}, Now: clk.now})
	id := resolveID(t, s, KindAudiobook, mistborn())
	if got, err := s.Resolve(ctx, Viewer{UserID: 9}, id); err != nil || got.Result.ASIN != "" {
		t.Fatalf("degraded: %+v %v", got, err)
	}
	audible.down.Store(false)
	if got, _ := s.Resolve(ctx, Viewer{UserID: 9}, id); got.Result.ASIN != "" || audible.calls.Load() != 1 {
		t.Fatalf("within a minute: %+v calls=%d", got, audible.calls.Load())
	}
	clk.t = clk.t.Add(61 * time.Second)
	if got, _ := s.Resolve(ctx, Viewer{UserID: 9}, id); got.Result.ASIN != "B0ABCDEFGH" || audible.calls.Load() != 2 {
		t.Fatalf("after a minute: %+v calls=%d", got, audible.calls.Load())
	}
}

func TestResolveKeptPerEditionLanguage(t *testing.T) {
	var calls atomic.Int32
	b := mistborn()
	b.OpenLibraryWork = "OL1W"
	s := NewService(Config{ISBN: fakeISBN{isbn: "9780765311788", calls: &calls}, Searchers: []Searcher{}})
	id := resolveID(t, s, KindEbook, b)
	for _, lang := range []string{"en", "", "xx", "de", "de"} {
		if _, err := s.Resolve(ctx, Viewer{UserID: 9, Language: lang}, id); err != nil {
			t.Fatal(err)
		}
	}
	// English, unknown and unsupported languages share the English edition.
	if calls.Load() != 2 {
		t.Fatalf("lookups = %d, want 2", calls.Load())
	}
}

func TestResolveRateLimit60PerMinute(t *testing.T) {
	clk := newClock()
	s := NewService(Config{ASIN: &countingASIN{}, Searchers: []Searcher{}, Now: clk.now})
	s.cfg.Searchers = []Searcher{&fakeSearcher{books: []Book{mistborn()}}}
	var ids []string
	for i := 0; i < 62; i++ {
		// Each search mints fresh ids; searches use their own budget, so
		// spread them across accounts.
		resp, err := s.Search(ctx, Viewer{UserID: 100 + i}, KindAudiobook, "mistborn", 1)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, resp.Results[0].ID)
	}
	for i := 0; i < 60; i++ {
		if _, err := s.Resolve(ctx, Viewer{UserID: 9}, ids[i]); err != nil {
			t.Fatalf("resolve %d: %v", i, err)
		}
	}
	// A kept answer costs nothing.
	if _, err := s.Resolve(ctx, Viewer{UserID: 9}, ids[0]); err != nil {
		t.Fatalf("kept answer: %v", err)
	}
	_, err := s.Resolve(ctx, Viewer{UserID: 9}, ids[60])
	var limited RateLimitedError
	if !errors.As(err, &limited) || limited.RetryAfter <= 0 {
		t.Fatalf("61st: %v", err)
	}
	// Another account and the search budget are unaffected.
	if _, err := s.Resolve(ctx, Viewer{UserID: 10}, ids[60]); err != nil {
		t.Fatalf("other account: %v", err)
	}
	if _, err := s.Search(ctx, Viewer{UserID: 9}, KindAudiobook, "mistborn", 1); err != nil {
		t.Fatalf("search budget: %v", err)
	}
	clk.t = clk.t.Add(time.Minute)
	if _, err := s.Resolve(ctx, Viewer{UserID: 9}, ids[61]); err != nil {
		t.Fatalf("next window: %v", err)
	}
}

func TestViewerLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"de-DE,de;q=0.9,en;q=0.8": "de",
		"EN-us":                   "en",
		"pt-BR":                   "pt",
		" fr ; q=1":               "fr",
		"*":                       "",
		"":                        "",
		"x-klingon":               "",
		"zh-Hant-TW":              "zh",
	} {
		if got := ViewerLanguage(in); got != want {
			t.Errorf("ViewerLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}
