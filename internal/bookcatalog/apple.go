package bookcatalog

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	appleSearchBase = "https://itunes.apple.com"
	appleChartsBase = "https://rss.marketingtools.apple.com"
	appleSearchMax  = 100
)

// Apple searches Apple Books and Apple audiobooks and reads their charts.
type Apple struct {
	client     *http.Client
	searchBase string
	chartsBase string
}

// NewApple returns the Apple source. An empty base uses Apple's own hosts; a
// non-empty base serves both search and charts (tests).
func NewApple(c *http.Client, base string) *Apple {
	a := &Apple{client: c, searchBase: appleSearchBase, chartsBase: appleChartsBase}
	if base = strings.TrimRight(base, "/"); base != "" {
		a.searchBase, a.chartsBase = base, base
	}
	return a
}

func (a *Apple) Name() string { return "apple" }

type appleSearchResponse struct {
	Results []struct {
		TrackID        int64  `json:"trackId"`
		TrackName      string `json:"trackName"`
		CollectionID   int64  `json:"collectionId"`
		CollectionName string `json:"collectionName"`
		ArtistName     string `json:"artistName"`
		Description    string `json:"description"`
		ReleaseDate    string `json:"releaseDate"`
		ArtworkURL100  string `json:"artworkUrl100"`
		// UserRatingCount is set for ebooks only.
		UserRatingCount int `json:"userRatingCount"`
	} `json:"results"`
}

// Search implements Searcher.
func (a *Apple) Search(ctx context.Context, kind Kind, q, country string) ([]Book, error) {
	media := "ebook"
	if kind == KindAudiobook {
		media = "audiobook"
	} else if kind != KindEbook {
		return nil, nil
	}
	v := url.Values{}
	v.Set("term", q)
	v.Set("media", media)
	v.Set("country", appleCountry(country))
	v.Set("limit", strconv.Itoa(appleSearchMax))
	var resp appleSearchResponse
	if err := getJSON(ctx, a.client, a.searchBase+"/search?"+v.Encode(), &resp); err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(resp.Results))
	for _, r := range resp.Results {
		title, id := r.TrackName, r.TrackID
		if kind == KindAudiobook {
			title, id = r.CollectionName, r.CollectionID
		}
		if title == "" || id == 0 {
			continue
		}
		b := Book{
			Title:       title,
			Description: plainText(r.Description),
			Year:        yearOf(r.ReleaseDate),
			CoverURL:    r.ArtworkURL100,
			Source:      "apple",
			SourceID:    strconv.FormatInt(id, 10),
			Popularity:  r.UserRatingCount,
		}
		b.Authors = appleAuthors(r.ArtistName)
		out = append(out, b)
	}
	return out, nil
}

type appleChartsResponse struct {
	Feed struct {
		Results []struct {
			ArtistName    string `json:"artistName"`
			ID            string `json:"id"`
			Name          string `json:"name"`
			ReleaseDate   string `json:"releaseDate"`
			ArtworkURL100 string `json:"artworkUrl100"`
		} `json:"results"`
	} `json:"feed"`
}

// Top implements Charter.
func (a *Apple) Top(ctx context.Context, kind Kind, country string, limit int) ([]Book, error) {
	if limit <= 0 {
		limit = 10
	}
	var path string
	cc := url.PathEscape(appleCountry(country))
	switch kind {
	case KindEbook:
		path = "/api/v2/" + cc + "/books/top-paid/" + strconv.Itoa(limit) + "/books.json"
	case KindAudiobook:
		path = "/api/v2/" + cc + "/audio-books/top/" + strconv.Itoa(limit) + "/audio-books.json"
	default:
		return nil, nil
	}
	var resp appleChartsResponse
	if err := getJSON(ctx, a.client, a.chartsBase+path, &resp); err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(resp.Feed.Results))
	for _, r := range resp.Feed.Results {
		if r.Name == "" || r.ID == "" {
			continue
		}
		b := Book{
			Title:    r.Name,
			Year:     yearOf(r.ReleaseDate),
			CoverURL: r.ArtworkURL100,
			Source:   "apple",
			SourceID: r.ID,
		}
		b.Authors = appleAuthors(r.ArtistName)
		out = append(out, b)
	}
	return out, nil
}

// appleAuthors splits Apple's artist name, which joins co-authors as
// "A, B & C".
func appleAuthors(artist string) []string {
	var out []string
	for _, part := range strings.Split(artist, " & ") {
		for _, a := range strings.Split(part, ", ") {
			if a = strings.TrimSpace(a); a != "" {
				out = append(out, a)
			}
		}
	}
	return out
}

func appleCountry(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	if len(c) != 2 {
		return "us"
	}
	return c
}
