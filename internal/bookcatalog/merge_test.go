package bookcatalog

import (
	"fmt"
	"reflect"
	"testing"
)

func TestMergeDedupesKeepsIdentifiers(t *testing.T) {
	apple := Book{Title: "The Hobbit", Authors: []string{"J.R.R. Tolkien"}, CoverURL: "https://apple/cover.jpg", Source: "apple", SourceID: "1"}
	ol := Book{Title: "The Hobbit: or There and Back Again", Authors: []string{"J. R. R. Tolkien"}, ISBNs: []string{"111", "222"}, OpenLibraryWork: "OL1W", Source: "openlibrary", SourceID: "OL1W", TypoTolerant: true}
	got := Merge([]Book{apple}, []Book{ol})
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1: %+v", len(got), got)
	}
	b := got[0]
	if b.CoverURL != "https://apple/cover.jpg" || !reflect.DeepEqual(b.ISBNs, []string{"111", "222"}) || b.OpenLibraryWork != "OL1W" || !b.TypoTolerant {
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

func TestMergeRanksTypoTolerantFirstAndCaps20(t *testing.T) {
	var in []Book
	for i := 0; i < 30; i++ {
		in = append(in, Book{Title: fmt.Sprintf("Book %d", i), Authors: []string{"A"}, TypoTolerant: i%3 == 0})
	}
	got := Merge(in)
	if len(got) != 20 {
		t.Fatalf("len = %d, want 20", len(got))
	}
	var want []string
	for i := 0; i < 30; i += 3 {
		want = append(want, fmt.Sprintf("Book %d", i))
	}
	for i := 0; i < 30 && len(want) < 20; i++ {
		if i%3 != 0 {
			want = append(want, fmt.Sprintf("Book %d", i))
		}
	}
	for i, b := range got {
		if b.Title != want[i] {
			t.Errorf("pos %d = %q, want %q", i, b.Title, want[i])
		}
	}
}

func TestMergeKeepsUntitledBooksSeparate(t *testing.T) {
	got := Merge([]Book{{Title: "", Source: "a"}, {Title: "!!!", Source: "b"}, {Title: ":x", Source: "c"}})
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(got), got)
	}
}
