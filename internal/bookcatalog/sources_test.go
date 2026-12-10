package bookcatalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// serve answers each path with a fixture file and records request URIs and User-Agents.
func serve(t *testing.T, routes map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		if ua := r.Header.Get("User-Agent"); ua != "Bloem-Server book catalog" {
			t.Errorf("User-Agent = %q", ua)
		}
		name, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture(t, name))
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestAppleEbookSearchParses(t *testing.T) {
	srv, seen := serve(t, map[string]string{"/search": "apple_ebook_search.json"})
	books, err := NewApple(srv.Client(), srv.URL).Search(context.Background(), KindEbook, "brandon sandersen mistborn", "us")
	if err != nil {
		t.Fatal(err)
	}
	if len(books) == 0 {
		t.Fatal("no books")
	}
	b := books[0]
	if b.Title != "Mistborn" || !reflect.DeepEqual(b.Authors, []string{"Brandon Sanderson"}) {
		t.Fatalf("book = %+v", b)
	}
	if b.CoverURL == "" || b.Popularity != 4862 || len(b.ISBNs) != 0 {
		t.Fatalf("cover/popularity/isbn = %+v", b)
	}
	if b.Source != "apple" || b.SourceID != "386002824" || b.Year != 2010 {
		t.Fatalf("source = %+v", b)
	}
	if got := (*seen)[0]; got == "" || !containsAll(got, "media=ebook", "country=us") {
		t.Fatalf("request = %q", got)
	}
}

func TestAppleAudiobookSearchParses(t *testing.T) {
	srv, _ := serve(t, map[string]string{"/search": "apple_audiobook_search.json"})
	books, err := NewApple(srv.Client(), srv.URL).Search(context.Background(), KindAudiobook, "mistborn", "us")
	if err != nil || len(books) == 0 {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	if books[0].Title != "Mistborn" || books[0].SourceID != "1441809067" || books[0].Authors[0] != "Brandon Sanderson" {
		t.Fatalf("book = %+v", books[0])
	}
}

func TestAppleChartsParse(t *testing.T) {
	srv, seen := serve(t, map[string]string{
		"/api/v2/us/books/top-paid/3/books.json":        "apple_charts_books.json",
		"/api/v2/us/audio-books/top/3/audio-books.json": "apple_charts_audiobooks.json",
	})
	a := NewApple(srv.Client(), srv.URL)
	for _, kind := range []Kind{KindEbook, KindAudiobook} {
		books, err := a.Top(context.Background(), kind, "us", 3)
		if err != nil || len(books) != 3 {
			t.Fatalf("%s: books=%d err=%v seen=%v", kind, len(books), err, *seen)
		}
		if books[0].Title == "" || len(books[0].Authors) == 0 || books[0].SourceID == "" || books[0].CoverURL == "" {
			t.Fatalf("%s: book = %+v", kind, books[0])
		}
	}
}

func TestAudibleSearchParses(t *testing.T) {
	srv, seen := serve(t, map[string]string{"/1.0/catalog/products": "audible_search.json"})
	a := NewAudible(srv.Client())
	a.baseOverride = srv.URL
	books, err := a.Search(context.Background(), KindAudiobook, "brandon sandersen mistborn", "us")
	if err != nil || len(books) == 0 {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	b := books[0]
	if b.ASIN != "B002V5GLQ4" || b.SourceID != b.ASIN || b.Source != "audible" || b.Title != "The Well of Ascension" {
		t.Fatalf("book = %+v", b)
	}
	if !reflect.DeepEqual(b.Authors, []string{"Brandon Sanderson"}) || len(b.Narrators) == 0 || b.DurationMinutes != 1736 {
		t.Fatalf("people/runtime = %+v", b)
	}
	if b.CoverURL == "" || b.Popularity != 81093 {
		t.Fatalf("cover/popularity = %+v", b)
	}
	if !containsAll((*seen)[0], "keywords=brandon+sandersen+mistborn") {
		t.Fatalf("request = %q", (*seen)[0])
	}
	if got, _ := a.Search(context.Background(), KindEbook, "x", "us"); got != nil {
		t.Fatalf("ebook search = %v", got)
	}
}

func TestAudibleASINQuery(t *testing.T) {
	srv, seen := serve(t, map[string]string{"/1.0/catalog/products/B002VA9IKK": "audible_asin.json"})
	a := NewAudible(srv.Client())
	a.baseOverride = srv.URL
	books, err := a.Search(context.Background(), KindAudiobook, "B002VA9IKK", "us")
	if err != nil || len(books) != 1 || books[0].ASIN != "B002VA9IKK" || books[0].Narrators[0] != "Michael Kramer" {
		t.Fatalf("books=%+v err=%v seen=%v", books, err, *seen)
	}
}

func TestAudibleHost(t *testing.T) {
	for cc, want := range map[string]string{"us": "api.audible.com", "gb": "api.audible.co.uk", "au": "api.audible.com.au", "jp": "api.audible.co.jp", "zz": "api.audible.com", "de": "api.audible.de"} {
		if got := audibleHost(cc); got != want {
			t.Errorf("%s: %s, want %s", cc, got, want)
		}
	}
}

func TestOpenLibrarySearchParses(t *testing.T) {
	srv, _ := serve(t, map[string]string{"/search.json": "ol_search.json"})
	books, err := NewOpenLibrary(srv.Client(), srv.URL).Search(context.Background(), KindEbook, "mistborn", "us")
	if err != nil || len(books) == 0 {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	b := books[0]
	if b.Title != "The Final Empire" || b.OpenLibraryWork != "OL5738148W" || b.SourceID != "OL5738148W" || b.Source != "openlibrary" {
		t.Fatalf("book = %+v", b)
	}
	if b.CoverURL != "https://covers.openlibrary.org/b/id/14658160-L.jpg" || len(b.ISBNs) == 0 || b.Popularity != 3352 {
		t.Fatalf("cover/isbn/popularity = %+v", b)
	}
	if got, _ := NewOpenLibrary(srv.Client(), srv.URL).Search(context.Background(), KindAudiobook, "x", "us"); got != nil {
		t.Fatalf("audiobook search = %v", got)
	}
}

func TestOpenLibraryISBNQuery(t *testing.T) {
	srv, seen := serve(t, map[string]string{"/search.json": "ol_search.json"})
	if _, err := NewOpenLibrary(srv.Client(), srv.URL).Search(context.Background(), KindEbook, "0765365430", "us"); err != nil {
		t.Fatal(err)
	}
	if !containsAll((*seen)[0], "q=isbn%3A9780765365439") {
		t.Fatalf("request = %q", (*seen)[0])
	}
}

func TestOpenLibraryTrendingParses(t *testing.T) {
	srv, _ := serve(t, map[string]string{"/trending/daily.json": "ol_trending.json"})
	books, err := NewOpenLibrary(srv.Client(), srv.URL).Top(context.Background(), KindEbook, "us", 3)
	if err != nil || len(books) != 3 {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	if books[0].Title != "Atomic Habits" || books[0].OpenLibraryWork != "OL17930368W" || books[0].CoverURL == "" {
		t.Fatalf("book = %+v", books[0])
	}
}

// editionsServer serves inline editions JSON for one work.
func editionsServer(t *testing.T, body string) *OpenLibrary {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/works/OL1W/editions.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewOpenLibrary(srv.Client(), srv.URL)
}

func TestChooseISBNPrefersEbookEdition(t *testing.T) {
	// Inline: Open Library's real editions for Mistborn list no ebook format.
	o := editionsServer(t, `{"entries":[
	 {"physical_format":"Hardcover","publish_date":"2024","isbn_13":["9780765311788"]},
	 {"physical_format":"Ebook","publish_date":"2012","isbn_13":["9781429914567"]},
	 {"physical_format":"audio cd","publish_date":"2025","isbn_13":["9781427275103"]}]}`)
	got, err := o.ChooseISBN(context.Background(), Book{OpenLibraryWork: "OL1W"}, "")
	if err != nil || got != "9781429914567" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestChooseISBNNewestWithoutEbook(t *testing.T) {
	srv, _ := serve(t, map[string]string{"/works/OL5738148W/editions.json": "ol_editions.json"})
	got, err := NewOpenLibrary(srv.Client(), srv.URL).ChooseISBN(context.Background(), Book{OpenLibraryWork: "OL5738148W"}, "")
	if err != nil || got != "9781938570599" {
		t.Fatalf("got %q err %v", got, err)
	}
}

// alloyEditions are The Alloy of Law's editions in the shape Open Library
// serves them: a newer Spanish one, an English one and an English ebook.
const alloyEditions = `{"entries":[
 {"physical_format":"Paperback","publish_date":"2014","isbn_13":["9788498728767"],"languages":[{"key":"/languages/spa"}]},
 {"physical_format":"Hardcover","publish_date":"2011","isbn_13":["9780765330420"],"languages":[{"key":"/languages/eng"}]},
 {"physical_format":"Kindle Edition","publish_date":"2011","isbn_13":["9781429961813"],"languages":[{"key":"/languages/eng"}]},
 {"physical_format":"Tapa blanda","publish_date":"2016","isbn_13":["9788466658904"],"languages":[{"key":"/languages/spa"}]},
 {"physical_format":"Audio CD","publish_date":"2020","isbn_13":["9781427213037"],"languages":[{"key":"/languages/eng"}]}]}`

// TestResolvePicksTheWorksEditionNotASearchISBN searches Open Library with the
// recorded search fixture, picks a result and resolves it the way the service
// does in production. The search-level isbn list of "The Final Empire" starts
// with a German ISBN and that of "The Alloy of Law" with a Spanish one;
// neither may be what the request is filed under.
func TestResolvePicksTheWorksEditionNotASearchISBN(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			_, _ = w.Write(fixture(t, "ol_search.json"))
		case "/works/OL5738148W/editions.json":
			_, _ = w.Write(fixture(t, "ol_editions.json"))
		case "/works/OL16597059W/editions.json":
			_, _ = w.Write([]byte(alloyEditions))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ol := NewOpenLibrary(srv.Client(), srv.URL)
	s := NewService(Config{Searchers: []Searcher{ol}, ISBN: ol})
	resp, err := s.Search(context.Background(), Viewer{UserID: 1}, KindEbook, "brandon sanderson mistborn", 1)
	if err != nil {
		t.Fatal(err)
	}
	byTitle := map[string]string{}
	for _, r := range resp.Results {
		if r.ISBN != "" {
			t.Fatalf("ebook search result shows ISBN %q", r.ISBN)
		}
		byTitle[r.Title] = r.ID
	}
	for _, c := range []struct{ title, lang, want string }{
		// The fixture's editions name no language: ebook first, then newest.
		{"The Final Empire", "", "9781938570599"},
		{"The Final Empire", "de", "9781938570599"},
		// English unless the viewer reads Spanish; an English ebook first.
		{"The Alloy of Law", "", "9781429961813"},
		{"The Alloy of Law", "fr", "9781429961813"},
		// A Spanish reader gets the newest Spanish edition.
		{"The Alloy of Law", "es", "9788466658904"},
	} {
		got, err := s.Resolve(context.Background(), Viewer{UserID: 1, Language: c.lang}, byTitle[c.title])
		if err != nil || got.Result.ISBN != c.want {
			t.Errorf("%s (%q): ISBN %q, want %q (err %v)", c.title, c.lang, got.Result.ISBN, c.want, err)
		}
	}
}

func TestChooseISBNLanguageAndFormatOrder(t *testing.T) {
	o := editionsServer(t, `{"entries":[
	 {"physical_format":"Hardcover","publish_date":"2024","isbn_13":["9780765311788"],"languages":[{"key":"/languages/eng"}]},
	 {"physical_format":"EPUB","publish_date":"2012","isbn_13":["9781429914567"],"languages":[{"key":"/languages/eng"}]},
	 {"physical_format":"Taschenbuch","publish_date":"2023","isbn_13":["9783453523364"],"languages":[{"key":"/languages/ger"}]},
	 {"physical_format":"E-Book","publish_date":"2010","isbn_13":["9783641055578"],"languages":[{"key":"/languages/ger"}]},
	 {"physical_format":"Electronic resource","publish_date":"2009","isbn_13":["9788498728767"],"languages":[{"key":"/languages/spa"}]},
	 {"physical_format":"audio CD","publish_date":"2025","isbn_13":["9781427275103"],"languages":[{"key":"/languages/ger"}]}]}`)
	for lang, want := range map[string]string{
		"":   "9781429914567", // English, ebook before the newer hardcover
		"en": "9781429914567",
		"de": "9783641055578", // German, ebook first; never the audio edition
		"es": "9788498728767", // "electronic" counts as an ebook
		"ja": "9781429914567", // no Japanese edition: English
	} {
		got, err := o.ChooseISBN(context.Background(), Book{OpenLibraryWork: "OL1W"}, lang)
		if err != nil || got != want {
			t.Errorf("%q: got %q err %v, want %q", lang, got, err, want)
		}
	}
	// Neither the viewer's language nor English: ebook first, then newest.
	o = editionsServer(t, `{"entries":[
	 {"physical_format":"Hardcover","publish_date":"2024","isbn_13":["9780765311788"],"languages":[{"key":"/languages/fre"}]},
	 {"physical_format":"Kindle","publish_date":"2001","isbn_13":["9781429914567"],"languages":[{"key":"/languages/ita"}]}]}`)
	if got, err := o.ChooseISBN(context.Background(), Book{OpenLibraryWork: "OL1W"}, "de"); err != nil || got != "9781429914567" {
		t.Errorf("fallback: got %q err %v", got, err)
	}
}

func TestChooseISBNNone(t *testing.T) {
	o := editionsServer(t, `{"entries":[{"physical_format":"audio cd","publish_date":"2020","isbn_13":["9781427275103"]},{"publish_date":"2001"}]}`)
	if _, err := o.ChooseISBN(context.Background(), Book{OpenLibraryWork: "OL1W"}, ""); !errors.Is(err, ErrNoISBN) {
		t.Fatalf("err = %v", err)
	}
}

func TestChooseISBNFindsWorkWhenKeyMissing(t *testing.T) {
	var searched string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			searched = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"docs":[{"key":"/works/OL1W"}]}`))
		case "/works/OL1W/editions.json":
			_, _ = w.Write([]byte(`{"entries":[{"physical_format":"ebook","publish_date":"2019","isbn_13":["9781429914567"]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	got, err := NewOpenLibrary(srv.Client(), srv.URL).ChooseISBN(context.Background(), Book{Title: "Mistborn", Authors: []string{"Brandon Sanderson", "Other"}}, "")
	if err != nil || got != "9781429914567" {
		t.Fatalf("got %q err %v", got, err)
	}
	if !containsAll(searched, "title=Mistborn", "author=Brandon+Sanderson") {
		t.Fatalf("search = %q", searched)
	}
}

func TestSourceTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	start := time.Now()
	_, err := NewApple(srv.Client(), srv.URL).Search(context.Background(), KindEbook, "mistborn", "us")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 4500*time.Millisecond {
		t.Fatalf("took %s", d)
	}
}

func TestResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[],"pad":"`))
		_, _ = w.Write(make([]byte, 3<<20))
	}))
	t.Cleanup(srv.Close)
	if _, err := NewApple(srv.Client(), srv.URL).Search(context.Background(), KindEbook, "x", "us"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !contains(s, x) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
