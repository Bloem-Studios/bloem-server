// Package bookcatalog searches outside book catalogs so viewers can find a
// book before filing an ebook or audiobook request.
package bookcatalog

// Kind is the kind of book a viewer is looking for.
type Kind string

const (
	KindEbook     Kind = "ebook"
	KindAudiobook Kind = "audiobook"
)

// Book is one search result, from an outside catalog or from the library.
type Book struct {
	Title           string
	Authors         []string
	Narrators       []string
	Year            int
	DurationMinutes int
	Description     string
	ISBNs           []string
	ASIN            string
	CoverURL        string
	Source          string
	SourceID        string
	OpenLibraryWork string
	// LibraryItemID is set for books that come from the library itself.
	LibraryItemID string
	// Popularity is how many people rated or shelved the book at its
	// source (Apple and Audible ratings, Open Library reading logs); 0 when
	// unknown.
	Popularity int

	// rank is the book's best position in a source's list and hits the
	// number of sources that listed it. Merge sets both for Rank; they are
	// not cached.
	rank, hits int
}
