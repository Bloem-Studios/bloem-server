package bookcatalog

import (
	"reflect"
	"testing"
)

func titles(books []Book) []string {
	out := make([]string, len(books))
	for i, b := range books {
		out[i] = b.Title
	}
	return out
}

func TestRankPutsBestMatchesFirst(t *testing.T) {
	in := []Book{
		{Title: "A Study Guide to Mistborn", Authors: []string{"Someone"}},
		{Title: "Unrelated", Authors: []string{"Nobody"}},
		{Title: "The Well of Ascension", Authors: []string{"Brandon Sanderson"}},
		{Title: "Mistborn: The Final Empire", Authors: []string{"Brandon Sanderson"}},
	}
	got := titles(Rank("Mistborn Sanderson", in))
	want := []string{"Mistborn: The Final Empire", "A Study Guide to Mistborn", "The Well of Ascension", "Unrelated"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRankExactTitleFirst(t *testing.T) {
	in := []Book{
		{Title: "Dune Messiah", Authors: []string{"Frank Herbert"}},
		{Title: "Dune", Authors: []string{"Frank Herbert"}},
	}
	if got := titles(Rank("the dune", in)); got[0] != "Dune" {
		t.Fatalf("got %v", got)
	}
}

func TestRankToleratesTyposAndHalfTypedLastWord(t *testing.T) {
	in := []Book{
		{Title: "Other", Authors: []string{"Nobody"}},
		{Title: "Project Hail Mary", Authors: []string{"Andy Weir"}},
	}
	for _, q := range []string{"projcet hail mary", "project hail ma", "andy wier"} {
		if got := titles(Rank(q, in)); got[0] != "Project Hail Mary" {
			t.Fatalf("%q: got %v", q, got)
		}
	}
}

func TestRankKeepsMergedOrderWithinATier(t *testing.T) {
	in := []Book{
		{Title: "Sanderson One", Source: "a"},
		{Title: "Sanderson Two", Source: "b", TypoTolerant: true},
		{Title: "Sanderson Three", Source: "a"},
	}
	got := titles(Rank("sanderson", in))
	if !reflect.DeepEqual(got, []string{"Sanderson One", "Sanderson Two", "Sanderson Three"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRankPartialMatchesPreferTypoTolerantSources(t *testing.T) {
	in := []Book{
		{Title: "Hail Storms", Source: "openlibrary"},
		{Title: "Hail Caesar", Source: "apple", TypoTolerant: true},
	}
	if got := titles(Rank("hail zzzzzzz", in)); got[0] != "Hail Caesar" {
		t.Fatalf("got %v", got)
	}
}

func TestWithinEdits(t *testing.T) {
	cases := []struct {
		a, b string
		max  int
		want bool
	}{
		{"sanderson", "sanderson", 0, true},
		{"sandreson", "sanderson", 1, true}, // swapped adjacent letters
		{"sandersen", "sanderson", 1, true},
		{"sndrsn", "sanderson", 2, false},
		{"weir", "wier", 1, true},
		{"dune", "dome", 1, false},
	}
	for _, c := range cases {
		if got := withinEdits(c.a, c.b, c.max); got != c.want {
			t.Errorf("withinEdits(%q,%q,%d) = %v", c.a, c.b, c.max, got)
		}
	}
}
