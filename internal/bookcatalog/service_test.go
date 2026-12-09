package bookcatalog

import (
	"context"
	"errors"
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
	isbn string
	err  error
}

func (f fakeISBN) ChooseISBN(context.Context, Book) (string, error) { return f.isbn, f.err }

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
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	if err != nil || len(resp.Results) != 1 || resp.SourcesFailed {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestSearchAllSourcesDown(t *testing.T) {
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{err: errors.New("x")}, &fakeSearcher{err: errors.New("y")}}})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	if err != nil || !resp.SourcesFailed || len(resp.Results) != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestSearchCachesTenMinutes(t *testing.T) {
	clk := newClock()
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{src}, Now: clk.now})
	for i := 0; i < 2; i++ {
		if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "Mistborn"); err != nil {
			t.Fatal(err)
		}
	}
	// Same query after normalizing case and punctuation.
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, " mistborn! "); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("calls within 10 min = %d, want 1", n)
	}
	clk.t = clk.t.Add(10*time.Minute + time.Second)
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "Mistborn"); err != nil {
		t.Fatal(err)
	}
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls after 10 min = %d, want 2", n)
	}
}

func TestSearchDoesNotCacheFailure(t *testing.T) {
	src := &fakeSearcher{err: errors.New("x")}
	s := NewService(Config{Searchers: []Searcher{src}})
	_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	if n := src.calls.Load(); n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
}

func TestSearchShortQuery(t *testing.T) {
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Searchers: []Searcher{src}})
	for i := 0; i < 40; i++ { // short queries never count toward the limit
		resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, " mi ")
		if err != nil || resp.Results == nil || len(resp.Results) != 0 {
			t.Fatalf("resp=%+v err=%v", resp, err)
		}
	}
	if src.calls.Load() != 0 {
		t.Fatal("short query reached a source")
	}
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); err != nil {
		t.Fatal(err)
	}
}

func TestSearchRateLimit30PerMinute(t *testing.T) {
	clk := newClock()
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{books: []Book{mistborn()}}}, Now: clk.now})
	for i := 0; i < 30; i++ { // cache hits count too
		if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	_, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	var rl RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Search(ctx, Viewer{UserID: 2}, KindEbook, "mistborn"); err != nil {
		t.Fatalf("other account: %v", err)
	}
	clk.t = clk.t.Add(time.Minute)
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); err != nil {
		t.Fatalf("next minute: %v", err)
	}
}

func TestRedisCacheAndRateLimit(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	src := &fakeSearcher{books: []Book{mistborn()}}
	s := NewService(Config{Redis: rdb, Searchers: []Searcher{src}})
	first, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	if err != nil {
		t.Fatal(err)
	}
	// A second node sees the first node's cache and result records.
	s2 := NewService(Config{Redis: rdb, Searchers: []Searcher{src}})
	if _, err := s2.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); err != nil || src.calls.Load() != 1 {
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
		_, _ = s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
	}
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
}

func TestResultCoverURLIsBloemRoute(t *testing.T) {
	evil := Book{Title: "Evil", Authors: []string{"X"}, CoverURL: "https://evil.example.com/c.jpg"}
	plain := Book{Title: "Plain", Authors: []string{"Y"}, CoverURL: "http://is1-ssl.mzstatic.com/c.jpg"}
	s := NewService(Config{Searchers: []Searcher{&fakeSearcher{books: []Book{mistborn(), evil, plain}}}})
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn")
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
	resp, err := s.Search(ctx, Viewer{UserID: 9}, kind, b.Title)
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

func TestTopFailureNotCached(t *testing.T) {
	c := &flakyCharter{}
	s := NewService(Config{Charters: []Charter{c}, Searchers: []Searcher{}})
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 0 {
		t.Fatalf("first = %+v", r)
	}
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 1 {
		t.Fatalf("second = %+v", r)
	}
	if r, _ := s.Top(ctx, Viewer{UserID: 1}, KindEbook); len(r.Sections) != 1 || c.calls != 2 {
		t.Fatalf("third = %+v calls=%d", r, c.calls)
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
	if _, err := s.Search(ctx, Viewer{}, KindEbook, "mistborn"); !errors.Is(err, ErrDisabled) {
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
	if _, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn"); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(9 * time.Minute)
	resp, err := s.Search(ctx, Viewer{UserID: 1}, KindEbook, "mistborn") // cache hit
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
func (blockingSource) ChooseISBN(c context.Context, _ Book) (string, error) {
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
