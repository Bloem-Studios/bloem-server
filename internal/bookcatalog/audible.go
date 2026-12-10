package bookcatalog

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var audibleASIN = regexp.MustCompile(`^B0[A-Z0-9]{8}$`)

const audibleGroups = "contributors,media,product_attrs,product_desc,rating"

// Audible searches Audible's public catalog for audiobooks.
type Audible struct {
	client *http.Client
	// baseOverride replaces the per-country host (tests).
	baseOverride string
}

// NewAudible returns the Audible source.
func NewAudible(c *http.Client) *Audible { return &Audible{client: c} }

func (a *Audible) Name() string { return "audible" }

// audibleHost returns the API host for a two-letter country code.
func audibleHost(country string) string {
	switch strings.ToLower(strings.TrimSpace(country)) {
	case "gb", "uk":
		return "api.audible.co.uk"
	case "de":
		return "api.audible.de"
	case "fr":
		return "api.audible.fr"
	case "ca":
		return "api.audible.ca"
	case "au":
		return "api.audible.com.au"
	case "it":
		return "api.audible.it"
	case "es":
		return "api.audible.es"
	case "jp":
		return "api.audible.co.jp"
	case "in":
		return "api.audible.in"
	}
	return "api.audible.com"
}

type audibleProduct struct {
	ASIN    string `json:"asin"`
	Title   string `json:"title"`
	Authors []struct {
		Name string `json:"name"`
	} `json:"authors"`
	Narrators []struct {
		Name string `json:"name"`
	} `json:"narrators"`
	RuntimeMin    int               `json:"runtime_length_min"`
	ReleaseDate   string            `json:"release_date"`
	Summary       string            `json:"merchandising_summary"`
	ProductImages map[string]string `json:"product_images"`
	Rating        struct {
		Overall struct {
			NumRatings int `json:"num_ratings"`
		} `json:"overall_distribution"`
	} `json:"rating"`
}

type audibleResponse struct {
	Products []audibleProduct `json:"products"`
	Product  *audibleProduct  `json:"product"`
}

// Search implements Searcher. Audible has audiobooks only.
func (a *Audible) Search(ctx context.Context, kind Kind, q, country string) ([]Book, error) {
	if kind != KindAudiobook {
		return nil, nil
	}
	base := a.baseOverride
	if base == "" {
		base = "https://" + audibleHost(country)
	}
	q = strings.TrimSpace(q)
	v := url.Values{}
	v.Set("response_groups", audibleGroups)
	var target string
	if audibleASIN.MatchString(strings.ToUpper(q)) {
		target = base + "/1.0/catalog/products/" + strings.ToUpper(q) + "?" + v.Encode()
	} else {
		v.Set("keywords", q)
		v.Set("num_results", "50") // Audible's most per page
		v.Set("products_sort_by", "Relevance")
		target = base + "/1.0/catalog/products?" + v.Encode()
	}
	var resp audibleResponse
	if err := getJSON(ctx, a.client, target, &resp); err != nil {
		return nil, err
	}
	products := resp.Products
	if resp.Product != nil {
		products = []audibleProduct{*resp.Product}
	}
	out := make([]Book, 0, len(products))
	for _, p := range products {
		if p.ASIN == "" || p.Title == "" {
			continue
		}
		b := Book{
			Title:           p.Title,
			Year:            yearOf(p.ReleaseDate),
			DurationMinutes: p.RuntimeMin,
			Description:     plainText(p.Summary),
			ASIN:            p.ASIN,
			CoverURL:        p.ProductImages["500"],
			Source:          "audible",
			SourceID:        p.ASIN,
			Popularity:      p.Rating.Overall.NumRatings,
		}
		for _, x := range p.Authors {
			b.Authors = append(b.Authors, x.Name)
		}
		for _, x := range p.Narrators {
			b.Narrators = append(b.Narrators, x.Name)
		}
		out = append(out, b)
	}
	return out, nil
}
