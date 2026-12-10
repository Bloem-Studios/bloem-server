package bookcatalog

import "testing"

func TestNormalizeTitle(t *testing.T) {
	cases := map[string]string{
		"The Hobbit: or There and Back Again": "hobbit",
		"Brontë":                              "bronte",
		"三体":                                  "三体",
		"A Game of Thrones - Book One":        "game of thrones",
		"  Harry   Potter!! (Part 2) ":        "harry potter part 2",
		"An Echo":                             "echo",
		"Theodore":                            "theodore",
	}
	for in, want := range cases {
		if got := NormalizeTitle(in); got != want {
			t.Errorf("NormalizeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeAuthor(t *testing.T) {
	cases := map[string]string{
		"J.R.R. Tolkien": "jrr tolkien",
		"Brontë, Emily":  "bronte emily",
		"The Author":     "the author",
	}
	for in, want := range cases {
		if got := NormalizeAuthor(in); got != want {
			t.Errorf("NormalizeAuthor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeTitleDropsUnabridged(t *testing.T) {
	for _, in := range []string{"The Mist (Unabridged)", "The Mist [unabridged]", "The Mist"} {
		if got := NormalizeTitle(in); got != "mist" {
			t.Errorf("NormalizeTitle(%q) = %q", in, got)
		}
	}
	if got := NormalizeTitle("The Hobbit (Abridged)"); got == NormalizeTitle("The Hobbit") {
		t.Errorf("an abridged edition must stay apart: %q", got)
	}
}

func TestAppleAuthorsSplitsCoAuthors(t *testing.T) {
	got := appleAuthors("Stephen King & Peter Straub")
	if len(got) != 2 || got[0] != "Stephen King" || got[1] != "Peter Straub" {
		t.Fatalf("got %q", got)
	}
	if appleAuthors("") != nil {
		t.Fatal("no artist must give no authors")
	}
}
