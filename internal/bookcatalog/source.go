package bookcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	sourceTimeout   = 4 * time.Second
	maxResponseSize = 2 << 20
	userAgent       = "Bloem-Server book catalog"
)

// ErrTooLarge means an outside source answered with more than 2 MiB.
var ErrTooLarge = errors.New("bookcatalog: response too large")

// Searcher finds books in one outside catalog.
type Searcher interface {
	Name() string
	Search(ctx context.Context, kind Kind, q, country string) ([]Book, error)
}

// Charter lists the popular books of one outside catalog.
type Charter interface {
	Name() string
	Top(ctx context.Context, kind Kind, country string, limit int) ([]Book, error)
}

// getJSON fetches rawURL within the per-source time budget and decodes the
// JSON body into v. Bodies over 2 MiB are refused.
func getJSON(ctx context.Context, c *http.Client, rawURL string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	if c == nil {
		c = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("bookcatalog: source answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return err
	}
	if len(body) > maxResponseSize {
		return ErrTooLarge
	}
	return json.Unmarshal(body, v)
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

// plainText drops HTML tags from a source description and collapses spaces.
func plainText(s string) string {
	s = htmlTag.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// yearOf reads the first four-digit year (1000-2999) in s, or 0.
func yearOf(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if s[i] != '1' && s[i] != '2' {
			continue
		}
		if y, err := strconv.Atoi(s[i : i+4]); err == nil && (i+4 == len(s) || s[i+4] < '0' || s[i+4] > '9') && (i == 0 || s[i-1] < '0' || s[i-1] > '9') {
			return y
		}
	}
	return 0
}

// isbn13 returns the ISBN-13 form of an ISBN-10 or a valid ISBN-13, or "".
func isbn13(raw string) string {
	var d []byte
	for i := 0; i < len(raw); i++ {
		r := raw[i]
		switch {
		case r >= '0' && r <= '9', (r == 'X' || r == 'x') && len(d) == 9:
			d = append(d, r)
		case r == '-' || r == ' ':
		default:
			return ""
		}
	}
	switch len(d) {
	case 13:
		if d[12] == 'X' || d[12] == 'x' || checkDigit13(string(d[:12])) != d[12] {
			return ""
		}
		return string(d)
	case 10:
		// The ISBN-10 check digit is not verified: only the converted ISBN-13's is.
		base := "978" + string(d[:9])
		return base + string(checkDigit13(base))
	}
	return ""
}

func checkDigit13(first12 string) byte {
	sum := 0
	for i := 0; i < 12; i++ {
		v := int(first12[i] - '0')
		if i%2 == 1 {
			v *= 3
		}
		sum += v
	}
	return byte('0' + (10-sum%10)%10)
}

var (
	_ Searcher = (*Apple)(nil)
	_ Searcher = (*Audible)(nil)
	_ Searcher = (*OpenLibrary)(nil)
	_ Charter  = (*Apple)(nil)
	_ Charter  = (*OpenLibrary)(nil)
)
