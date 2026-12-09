package bookcatalog

import "sort"

// maxResults caps the merged list.
const maxResults = 20

// Merge combines result lists into one: books with the same BookKey become
// one entry at the position of their first occurrence, typo-tolerant results
// rank first (order otherwise stable), and the list is capped at 20.
func Merge(lists ...[]Book) []Book {
	var out []Book
	index := map[string]int{}
	for _, list := range lists {
		for _, b := range list {
			if NormalizeTitle(b.Title) == "" {
				// Untitled books have no identity to merge on.
				out = append(out, b)
				continue
			}
			key := BookKey(b)
			if i, ok := index[key]; ok {
				out[i] = combine(out[i], b)
				continue
			}
			index[key] = len(out)
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].TypoTolerant && !out[j].TypoTolerant
	})
	if len(out) > maxResults {
		out = out[:maxResults]
	}
	return out
}

// combine merges b into a: ISBNs are unioned, other fields keep the first
// non-empty value, TypoTolerant is true if either is.
func combine(a, b Book) Book {
	a.ISBNs = unionStrings(a.ISBNs, b.ISBNs)
	if a.ASIN == "" {
		a.ASIN = b.ASIN
	}
	if a.CoverURL == "" {
		a.CoverURL = b.CoverURL
	}
	if a.Description == "" {
		a.Description = b.Description
	}
	if a.Year == 0 {
		a.Year = b.Year
	}
	if a.DurationMinutes == 0 {
		a.DurationMinutes = b.DurationMinutes
	}
	if len(a.Narrators) == 0 {
		a.Narrators = b.Narrators
	}
	if a.OpenLibraryWork == "" {
		a.OpenLibraryWork = b.OpenLibraryWork
	}
	if a.LibraryItemID == "" {
		a.LibraryItemID = b.LibraryItemID
	}
	a.TypoTolerant = a.TypoTolerant || b.TypoTolerant
	return a
}

func unionStrings(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
