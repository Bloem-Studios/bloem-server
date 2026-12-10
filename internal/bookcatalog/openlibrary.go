package bookcatalog

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ErrNoISBN means Open Library knows no ISBN-13 for the book.
var ErrNoISBN = errors.New("bookcatalog: no ISBN found")

const (
	openLibraryBase = "https://openlibrary.org"
	maxBookISBNs    = 10
)

// OpenLibrary searches Open Library for ebooks and reads its trending list.
type OpenLibrary struct {
	client *http.Client
	base   string
}

// NewOpenLibrary returns the Open Library source. An empty base uses the real host.
func NewOpenLibrary(c *http.Client, base string) *OpenLibrary {
	if base = strings.TrimRight(base, "/"); base == "" {
		base = openLibraryBase
	}
	return &OpenLibrary{client: c, base: base}
}

func (o *OpenLibrary) Name() string { return "openlibrary" }

type openLibraryDoc struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	AuthorName       []string `json:"author_name"`
	FirstPublishYear int      `json:"first_publish_year"`
	CoverI           int64    `json:"cover_i"`
	ISBN             []string `json:"isbn"`
	ReadingLogCount  int      `json:"readinglog_count"`
}

func (d openLibraryDoc) book() (Book, bool) {
	work := strings.TrimPrefix(d.Key, "/works/")
	if d.Title == "" || work == "" {
		return Book{}, false
	}
	b := Book{
		Title:           d.Title,
		Authors:         d.AuthorName,
		Year:            d.FirstPublishYear,
		Source:          "openlibrary",
		SourceID:        work,
		OpenLibraryWork: work,
		Popularity:      d.ReadingLogCount,
	}
	if d.CoverI > 0 {
		b.CoverURL = "https://covers.openlibrary.org/b/id/" + strconv.FormatInt(d.CoverI, 10) + "-L.jpg"
	}
	for _, i := range d.ISBN {
		if len(b.ISBNs) == maxBookISBNs {
			break
		}
		b.ISBNs = append(b.ISBNs, i)
	}
	return b, true
}

type openLibrarySearchResponse struct {
	Docs []openLibraryDoc `json:"docs"`
}

const openLibraryFields = "key,title,author_name,first_publish_year,cover_i,isbn,readinglog_count"

// Search implements Searcher. Open Library is used for ebooks only.
func (o *OpenLibrary) Search(ctx context.Context, kind Kind, q, _ string) ([]Book, error) {
	if kind != KindEbook {
		return nil, nil
	}
	q = strings.TrimSpace(q)
	if i := isbn13(q); i != "" {
		q = "isbn:" + i
	}
	v := url.Values{}
	v.Set("q", q)
	v.Set("limit", "50")
	v.Set("fields", openLibraryFields)
	var resp openLibrarySearchResponse
	if err := getJSON(ctx, o.client, o.base+"/search.json?"+v.Encode(), &resp); err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(resp.Docs))
	for _, d := range resp.Docs {
		if b, ok := d.book(); ok {
			out = append(out, b)
		}
	}
	return out, nil
}

// Top implements Charter with Open Library's daily trending list. It has no
// separate audiobook list, so both kinds read the same one.
func (o *OpenLibrary) Top(ctx context.Context, kind Kind, _ string, limit int) ([]Book, error) {
	if kind != KindEbook && kind != KindAudiobook {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	var resp struct {
		Works []openLibraryDoc `json:"works"`
	}
	if err := getJSON(ctx, o.client, o.base+"/trending/daily.json?limit="+strconv.Itoa(limit), &resp); err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(resp.Works))
	for _, d := range resp.Works {
		if b, ok := d.book(); ok {
			b.ISBNs = nil
			out = append(out, b)
		}
	}
	return out, nil
}

type openLibraryEdition struct {
	PhysicalFormat string   `json:"physical_format"`
	PublishDate    string   `json:"publish_date"`
	ISBN13         []string `json:"isbn_13"`
	ISBN10         []string `json:"isbn_10"`
	Languages      []struct {
		Key string `json:"key"`
	} `json:"languages"`
}

// edition is one edition ChooseISBN may pick.
type edition struct {
	isbn      string
	year      int
	ebook     bool
	languages []string // Open Library codes: "eng", "ger"
}

func (e edition) in(lang string) bool {
	for _, l := range e.languages {
		if l == lang {
			return true
		}
	}
	return false
}

// isAudioFormat and isEbookFormat read Open Library's free-text physical_format.
func isAudioFormat(format string) bool { return strings.Contains(strings.ToLower(format), "audio") }

func isEbookFormat(format string) bool {
	f := strings.ToLower(strings.ReplaceAll(format, "-", ""))
	for _, w := range []string{"ebook", "epub", "kindle", "electronic"} {
		if strings.Contains(f, w) {
			return true
		}
	}
	return false
}

// ChooseISBN picks the ISBN-13 to file an ebook request under from the
// editions of the book's work. Audio editions are skipped. It takes the
// editions in the viewer's language (a primary language subtag such as "de"),
// else in English, else all of them; among those an ebook edition first, then
// the newest. It finds the work by search when the book carries no work key.
func (o *OpenLibrary) ChooseISBN(ctx context.Context, b Book, language string) (string, error) {
	work := strings.TrimPrefix(b.OpenLibraryWork, "/works/")
	if work == "" {
		var err error
		if work, err = o.findWork(ctx, b); err != nil {
			return "", err
		}
	}
	var resp struct {
		Entries []openLibraryEdition `json:"entries"`
	}
	if err := getJSON(ctx, o.client, o.base+"/works/"+url.PathEscape(work)+"/editions.json?limit=100", &resp); err != nil {
		return "", err
	}
	var eds []edition
	for _, e := range resp.Entries {
		if isAudioFormat(e.PhysicalFormat) {
			continue
		}
		isbn := ""
		for _, s := range e.ISBN13 {
			if isbn = isbn13(s); isbn != "" {
				break
			}
		}
		if isbn == "" {
			for _, s := range e.ISBN10 {
				if isbn = isbn13(s); isbn != "" {
					break
				}
			}
		}
		if isbn == "" {
			continue
		}
		ed := edition{isbn: isbn, year: yearOf(e.PublishDate), ebook: isEbookFormat(e.PhysicalFormat)}
		for _, l := range e.Languages {
			ed.languages = append(ed.languages, strings.TrimPrefix(l.Key, "/languages/"))
		}
		eds = append(eds, ed)
	}
	if len(eds) == 0 {
		return "", ErrNoISBN
	}
	return pickEdition(eds, openLibraryLanguage(language)).isbn, nil
}

// pickEdition applies ChooseISBN's order to editions that all carry an ISBN.
func pickEdition(eds []edition, lang string) edition {
	best := func(list []edition) edition {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].ebook != list[j].ebook {
				return list[i].ebook
			}
			return list[i].year > list[j].year
		})
		return list[0]
	}
	tiers := []string{"eng"}
	if lang != "" && lang != "eng" {
		tiers = []string{lang, "eng"}
	}
	for _, t := range tiers {
		var in []edition
		for _, e := range eds {
			if e.in(t) {
				in = append(in, e)
			}
		}
		if len(in) > 0 {
			return best(in)
		}
	}
	return best(eds)
}

func (o *OpenLibrary) findWork(ctx context.Context, b Book) (string, error) {
	if strings.TrimSpace(b.Title) == "" {
		return "", ErrNoISBN
	}
	v := url.Values{}
	v.Set("title", b.Title)
	if len(b.Authors) > 0 {
		v.Set("author", b.Authors[0])
	}
	v.Set("limit", "1")
	v.Set("fields", "key")
	var resp openLibrarySearchResponse
	if err := getJSON(ctx, o.client, o.base+"/search.json?"+v.Encode(), &resp); err != nil {
		return "", err
	}
	if len(resp.Docs) == 0 {
		return "", ErrNoISBN
	}
	return strings.TrimPrefix(resp.Docs[0].Key, "/works/"), nil
}
