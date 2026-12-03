package trickplay

import (
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

func TestBloemSkipFallbackAdd(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	args := []any{AlgorithmVersion, videoLibraryTypes, 5000}

	fallbackroots.SetDefault(nil)
	if query, got := bloemSkipFallbackAdd(addSQL, args); query != addSQL || len(got) != len(args) {
		t.Fatalf("with no registry the add step changed: %q %v", query, got)
	}

	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb/tv"}}))
	query, got := bloemSkipFallbackAdd(addSQL, args)
	if query == addShapeChanged {
		t.Fatal("addSQL no longer has the clause bloemSkipFallbackAdd places its condition before")
	}
	condition, values := fallbackroots.SkipsBackgroundReadsSQL("mf.file_path", 4)
	if !strings.Contains(query, "AND NOT "+condition+addOrderClause) {
		t.Fatalf("the add step does not leave out the fallback root before its ORDER BY:\n%s", query)
	}
	if len(got) != len(args)+len(values) || got[3] != "/fb/tv" {
		t.Fatalf("args = %v", got)
	}
	if len(args) != 3 {
		t.Fatal("bloemSkipFallbackAdd changed the caller's args")
	}
	if shape, values := bloemSkipFallbackAdd(removeSQL, args); shape != addShapeChanged || values != nil {
		t.Fatalf("another step gave %q, want the failing statement", shape)
	}
}

// A job already queued for a file under a fallback root is released, with
// no failure counted, before anything reads the file.
func TestProcessReleasesAFallbackCopyUnread(t *testing.T) {
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/fb/tv"}}))
	q, extractor := newFakeQueue(), &fakeExtractor{}
	s := testService(q, &fakeStore{}, extractor, fakeSettings{})

	job := testJob(4, 600)
	job.FilePath = "/fb/tv/Show/Season 01/Show - S01E01.mkv"
	s.process(t.Context(), job)
	if got := q.finished[4]; got != (finishCall{Released, releaseDelay}) {
		t.Fatalf("finished %+v, want a release after %s", got, releaseDelay)
	}
	if len(extractor.requests) != 0 {
		t.Fatalf("the copy was read: %d extract requests", len(extractor.requests))
	}

	s.process(t.Context(), testJob(5, 600))
	if len(extractor.requests) == 0 {
		t.Fatal("a primary file was not read")
	}
}
