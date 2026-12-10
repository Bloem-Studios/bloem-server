package bookcatalog

import (
	"math"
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

// Score weights, tuned on live searches. Matching the query counts, but
// never so much that a little-known book with the exact title beats the
// well-known one the sources put first: sources match on series and
// keywords Bloem never sees ("wheel of time" finds "The Eye of the World").
var tierWeight = [...]float64{tierNone: 0, tierSome: 0.75, tierAll: 1.5, tierExactly: 1.75}

const (
	rankWeight       = 2.0 // a source's first result; falls to 0 at rankHorizon
	rankHorizon      = 50  // positions past this count as last
	extraSourceBonus = 0.5 // per further source that listed the book
	popularityWeight = 0.8 // per tenfold ratings or reading logs
	// weakMatchHorizon is the source position past which a book missing
	// query words gets no credit for popularity.
	weakMatchHorizon = 10
)

// Rank orders books best first by a score that adds up how well the title
// and authors match q, how high the sources ranked the book, how many sources
// listed it and how popular it is. A query word matches exactly, as the start
// of a word for the query's last word (it may be half typed), or with one
// typo (two in words of eight letters or more). Equal scores keep the merged
// order.
func Rank(q string, books []Book) []Book {
	words := queryWords(q)
	title := NormalizeTitle(q)
	scores := make([]float64, len(books))
	order := make([]int, len(books))
	for i, b := range books {
		scores[i] = score(matchTier(words, title, b), b)
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool { return scores[order[x]] > scores[order[y]] })
	out := make([]Book, len(books))
	for k, i := range order {
		out[k] = books[i]
	}
	return out
}

func score(tier int, b Book) float64 {
	s := tierWeight[tier]
	s += rankWeight * (1 - float64(min(b.rank, rankHorizon))/rankHorizon)
	if b.hits > 1 {
		s += extraSourceBonus * float64(b.hits-1)
	}
	popularity := popularityWeight * math.Log10(1+float64(max(b.Popularity, 0)))
	if tier < tierAll {
		// A book missing query words is only as good as the sources thought
		// it: a source's top results keep their popularity, and a famous
		// book a source listed far down ("Frankenstein" for "the hobit")
		// does not climb on fame alone.
		popularity *= 1 - float64(min(b.rank, weakMatchHorizon))/weakMatchHorizon
	}
	return s + popularity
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
