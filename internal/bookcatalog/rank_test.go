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

// listed is a book as Merge leaves it: at a source position, in hits sources.
func listed(title, author string, rank, hits, popularity int) Book {
	return Book{Title: title, Authors: []string{author}, Popularity: popularity, rank: rank, hits: hits}
}

func TestRankPopularBookBeatsObscureSameTitle(t *testing.T) {
	in := []Book{
		listed("The Martian", "George du Maurier", 0, 1, 3),
		listed("The Martian", "Ellen Ripley Carter", 1, 1, 0),
		listed("The Martian", "Andy Weir", 1, 2, 45000),
	}
	if got := Rank("the martian", in); got[0].Authors[0] != "Andy Weir" {
		t.Fatalf("got %v", got)
	}
}

func TestRankTrustsTheSourcesOverTitleWords(t *testing.T) {
	// The sources find a series' books by series name; their titles need not
	// carry the query's words.
	in := []Book{
		listed("The Wheel of Time", "Carlos Castaneda", 3, 1, 20),
		listed("The Eye of the World", "Robert Jordan", 0, 2, 4000),
	}
	if got := titles(Rank("wheel of time", in)); got[0] != "The Eye of the World" {
		t.Fatalf("got %v", got)
	}
}

func TestRankRealBookBeatsItsSummaries(t *testing.T) {
	in := []Book{
		listed("Project Hail Mary Summary", "Instant-Summary", 0, 1, 0),
		listed("Summary of Project Hail Mary", "SellWave Audio", 1, 1, 2),
		listed("Project Hail Mary", "Andy Weir", 1, 2, 30000),
	}
	if got := titles(Rank("projcet hail mary", in)); got[0] != "Project Hail Mary" {
		t.Fatalf("got %v", got)
	}
}

func TestRankMatchDecidesBetweenEquals(t *testing.T) {
	in := []Book{
		listed("Unrelated", "Nobody", 0, 1, 100),
		listed("The Well of Ascension", "Brandon Sanderson", 0, 1, 100),
		listed("Mistborn: The Final Empire", "Brandon Sanderson", 0, 1, 100),
	}
	got := titles(Rank("Mistborn Sanderson", in))
	want := []string{"Mistborn: The Final Empire", "The Well of Ascension", "Unrelated"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRankToleratesTyposAndHalfTypedLastWord(t *testing.T) {
	in := []Book{
		listed("Other", "Nobody", 0, 1, 0),
		listed("Project Hail Mary", "Andy Weir", 0, 1, 0),
	}
	for _, q := range []string{"projcet hail mary", "project hail mar", "andy wier"} {
		if got := titles(Rank(q, in)); got[0] != "Project Hail Mary" {
			t.Fatalf("%q: got %v", q, got)
		}
	}
}

func TestRankKeepsMergedOrderOnEqualScores(t *testing.T) {
	in := []Book{
		listed("Sanderson One", "A", 0, 1, 0),
		listed("Sanderson Two", "B", 0, 1, 0),
		listed("Sanderson Three", "C", 0, 1, 0),
	}
	got := titles(Rank("sanderson", in))
	if !reflect.DeepEqual(got, []string{"Sanderson One", "Sanderson Two", "Sanderson Three"}) {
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
