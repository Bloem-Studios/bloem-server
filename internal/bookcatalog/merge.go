package bookcatalog

// maxResults caps the merged list: six pages of search results.
const maxResults = 120

// Merge combines result lists into one, taking the lists' books in turns by
// rank (each list's first book, then each list's second, ...), so every
// source's best matches come early. Books with the same BookKey become one
// entry at the position of their first occurrence, and the list is capped at
// maxResults. Each book remembers its best position in a list and how many
// lists had it, for Rank.
func Merge(lists ...[]Book) []Book {
	var out []Book
	index := map[string]int{}
	longest := 0
	for _, list := range lists {
		longest = max(longest, len(list))
	}
	// from records which lists each merged book came from, so a source that
	// lists one book several times (a comic's issues) counts once.
	from := map[string]map[int]bool{}
	for rank := 0; rank < longest; rank++ {
		for li, list := range lists {
			if rank >= len(list) {
				continue
			}
			b := list[rank]
			b.rank, b.hits = rank, 1
			if NormalizeTitle(b.Title) == "" {
				// Untitled books have no identity to merge on.
				out = append(out, b)
				continue
			}
			key := BookKey(b)
			if i, ok := index[key]; ok {
				if from[key][li] {
					b.hits = 0
				}
				from[key][li] = true
				out[i] = combine(out[i], b)
				continue
			}
			index[key] = len(out)
			from[key] = map[int]bool{li: true}
			out = append(out, b)
		}
	}
	if len(out) > maxResults {
		out = out[:maxResults]
	}
	return out
}

// combine merges b into a: ISBNs are unioned, Popularity keeps the larger,
// rank the better, hits add up (Merge zeroes b's when its list was counted),
// other fields keep the first non-empty value.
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
	a.Popularity = max(a.Popularity, b.Popularity)
	a.rank = min(a.rank, b.rank)
	a.hits += b.hits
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
