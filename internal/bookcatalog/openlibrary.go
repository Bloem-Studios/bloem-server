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

const openLibraryFields = "key,title,author_name,first_publish_year,cover_i,isbn"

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
	v.Set("limit", "20")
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
}

// ChooseISBN picks the ISBN-13 to file a request under: the newest ebook
// edition of the book's work, else the newest edition that is not an audio
// edition. It finds the work by search when the book carries no work key.
func (o *OpenLibrary) ChooseISBN(ctx context.Context, b Book) (string, error) {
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
	type cand struct {
		isbn  string
		year  int
		ebook bool
	}
	var cands []cand
	for _, e := range resp.Entries {
		format := strings.ToLower(e.PhysicalFormat)
		if strings.Contains(format, "audio") {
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
		cands = append(cands, cand{isbn, yearOf(e.PublishDate), strings.Contains(strings.ReplaceAll(format, "-", ""), "ebook")})
	}
	if len(cands) == 0 {
		return "", ErrNoISBN
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].ebook != cands[j].ebook {
			return cands[i].ebook
		}
		return cands[i].year > cands[j].year
	})
	return cands[0].isbn, nil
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
