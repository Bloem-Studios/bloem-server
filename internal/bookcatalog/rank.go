package bookcatalog

import (
	"sort"
	"strings"
)

// Match tiers, best first.
const (
	tierNone    = iota // no query word found
	tierSome           // some query words found in the title or authors
	tierAll            // every query word found in the title or authors
	tierExactly        // the title is the query
)

// queryFiller are words left out of matching when the query has others.
var queryFiller = map[string]bool{"the": true, "a": true, "an": true, "of": true, "and": true, "by": true}

// Rank orders books by how well their title and authors match q, best first:
// the title is the query, then every query word is in the title or authors,
// then some are, then none. Words match exactly, as the start of a word for
// the query's last word (it may be half typed), or with one typo (two in
// words of eight letters or more). Within a tier the merged order is kept,
// except that among partial matches a typo-tolerant source's books come
// first: they are likely what a misspelled query meant.
func Rank(q string, books []Book) []Book {
	words := queryWords(q)
	title := NormalizeTitle(q)
	tiers := make([]int, len(books))
	order := make([]int, len(books))
	for i, b := range books {
		tiers[i] = matchTier(words, title, b)
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool {
		i, j := order[x], order[y]
		if tiers[i] != tiers[j] {
			return tiers[i] > tiers[j]
		}
		if tiers[i] < tierAll {
			return books[i].TypoTolerant && !books[j].TypoTolerant
		}
		return false
	})
	out := make([]Book, len(books))
	for k, i := range order {
		out[k] = books[i]
	}
	return out
}

func queryWords(q string) []string {
	all := strings.Fields(fold(q))
	words := all[:0:0]
	for _, w := range all {
		if !queryFiller[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return all
	}
	return words
}

func matchTier(words []string, queryTitle string, b Book) int {
	if len(words) == 0 {
		return tierNone
	}
	if t := NormalizeTitle(b.Title); t != "" && t == queryTitle {
		return tierExactly
	}
	hay := strings.Fields(fold(b.Title))
	for _, a := range b.Authors {
		hay = append(hay, strings.Fields(fold(a))...)
	}
	found := 0
	for i, w := range words {
		if wordFound(w, hay, i == len(words)-1) {
			found++
		}
	}
	switch {
	case found == len(words):
		return tierAll
	case found > 0:
		return tierSome
	}
	return tierNone
}

func wordFound(w string, hay []string, last bool) bool {
	n := len([]rune(w))
	allowed := 0
	switch {
	case n >= 8:
		allowed = 2
	case n >= 4:
		allowed = 1
	}
	for _, h := range hay {
		if h == w || (last && n >= 3 && strings.HasPrefix(h, w)) {
			return true
		}
		if allowed > 0 && withinEdits(w, h, allowed) {
			return true
		}
	}
	return false
}

// withinEdits reports whether a and b are at most limit single-letter
// insertions, deletions, substitutions or swaps of adjacent letters apart.
func withinEdits(a, b string, limit int) bool {
	ra, rb := []rune(a), []rune(b)
	if d := len(ra) - len(rb); d > limit || -d > limit {
		return false
	}
	// Optimal string alignment distance, three rows.
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		best := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			best = min(best, v)
		}
		if best > limit {
			return false
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)] <= limit
}
