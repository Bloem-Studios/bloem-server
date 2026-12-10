package bookcatalog

import (
	"fmt"
	"reflect"
	"testing"
)

func TestMergeDedupesKeepsIdentifiers(t *testing.T) {
	apple := Book{Title: "The Hobbit", Authors: []string{"J.R.R. Tolkien"}, CoverURL: "https://apple/cover.jpg", Source: "apple", SourceID: "1"}
	ol := Book{Title: "The Hobbit: or There and Back Again", Authors: []string{"J. R. R. Tolkien"}, ISBNs: []string{"111", "222"}, OpenLibraryWork: "OL1W", Source: "openlibrary", SourceID: "OL1W", Popularity: 50}
	got := Merge([]Book{apple}, []Book{ol})
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1: %+v", len(got), got)
	}
	b := got[0]
	if b.CoverURL != "https://apple/cover.jpg" || !reflect.DeepEqual(b.ISBNs, []string{"111", "222"}) || b.OpenLibraryWork != "OL1W" || b.Popularity != 50 || b.hits != 2 {
		t.Errorf("merged book lost data: %+v", b)
	}
	if b.Source != "apple" {
		t.Errorf("Source = %q, want first", b.Source)
	}
}

func TestMergeUnionsISBNsAndFirstNonEmpty(t *testing.T) {
	a := Book{Title: "X", Authors: []string{"Y"}, ISBNs: []string{"1", "2"}, LibraryItemID: "", Year: 0}
	b := Book{Title: "X", Authors: []string{"Y"}, ISBNs: []string{"2", "3"}, LibraryItemID: "lib", Year: 1999, ASIN: "B0", DurationMinutes: 60, Narrators: []string{"N"}, Description: "d"}
	got := Merge([]Book{a, b})
	if len(got) != 1 {
		t.Fatalf("len = %d", len(got))
	}
	m := got[0]
	if !reflect.DeepEqual(m.ISBNs, []string{"1", "2", "3"}) || m.LibraryItemID != "lib" || m.Year != 1999 || m.ASIN != "B0" || m.DurationMinutes != 60 || m.Description != "d" || !reflect.DeepEqual(m.Narrators, []string{"N"}) {
		t.Errorf("unexpected merge: %+v", m)
	}
}

func TestMergeKeepsDifferentAuthors(t *testing.T) {
	got := Merge([]Book{{Title: "Dune", Authors: []string{"Frank Herbert"}}}, []Book{{Title: "Dune", Authors: []string{"Someone Else"}}})
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
}

func TestMergeTakesTurnsByRank(t *testing.T) {
	list := func(prefix string, n int) []Book {
		var out []Book
		for i := 0; i < n; i++ {
			out = append(out, Book{Title: fmt.Sprintf("%s %d", prefix, i), Authors: []string{"A"}})
		}
		return out
	}
	got := Merge(list("Audible", 3), list("Apple", 1), list("Open", 2))
	want := []string{"Audible 0", "Apple 0", "Open 0", "Audible 1", "Open 1", "Audible 2"}
	if len(got) != len(want) {
		t.Fatalf("got %d books, want %d", len(got), len(want))
	}
	for i, b := range got {
		if b.Title != want[i] {
			t.Errorf("pos %d = %q, want %q", i, b.Title, want[i])
		}
	}
}

func TestMergeCapsAtMaxResults(t *testing.T) {
	var a, b []Book
	for i := 0; i < 100; i++ {
		a = append(a, Book{Title: fmt.Sprintf("A %d", i)})
		b = append(b, Book{Title: fmt.Sprintf("B %d", i)})
	}
	if got := Merge(a, b); len(got) != maxResults {
		t.Fatalf("len = %d, want %d", len(got), maxResults)
	}
}

func TestMergeKeepsUntitledBooksSeparate(t *testing.T) {
	got := Merge([]Book{{Title: "", Source: "a"}, {Title: "!!!", Source: "b"}, {Title: ":x", Source: "c"}})
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(got), got)
	}
}

func TestMergeCountsEachSourceOnce(t *testing.T) {
	issue := func(n int) Book {
		return Book{Title: fmt.Sprintf("Wheel of Time: Issue %d", n), Authors: []string{"Robert Jordan"}}
	}
	got := Merge([]Book{issue(1), issue(2), issue(3)}, []Book{issue(4)})
	if len(got) != 1 || got[0].hits != 2 || got[0].rank != 0 {
		t.Fatalf("got %d books, hits %d, rank %d", len(got), got[0].hits, got[0].rank)
	}
}
