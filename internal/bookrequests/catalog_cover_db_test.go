package bookrequests

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestRequestCatalogCoverRoundTripDatabase(t *testing.T) {
	s, v, pool := databaseFixture(t)
	const cover = "https://is3-ssl.mzstatic.com/cover.jpg"

	plain, _, err := s.Create(t.Context(), v, CreateInput{Title: "Plain", ISBN: "0306406152"}, uuid.NewString())
	if err != nil || plain.HasCover {
		t.Fatalf("request without a catalog result: %+v %v", plain, err)
	}

	in := CreateInput{Title: "Chosen", Author: "Author", ASIN: "B012345678", Note: "n", CatalogResultID: "res-1"}.WithCatalog(cover, "audible")
	key := "catalog-retry-key-0001"
	r, created, err := s.Create(t.Context(), v, in, key)
	if err != nil || !created || !r.HasCover {
		t.Fatalf("catalog request: %+v created=%v %v", r, created, err)
	}
	var storedURL, storedSource string
	if err = pool.QueryRow(t.Context(), `SELECT catalog_cover_url,catalog_source FROM bloem_book_requests WHERE id=$1`, r.ID).Scan(&storedURL, &storedSource); err != nil || storedURL != cover || storedSource != "audible" {
		t.Fatalf("stored columns: %q %q %v", storedURL, storedSource, err)
	}
	listed, err := s.Get(t.Context(), v, r.ID)
	if err != nil || !listed.HasCover {
		t.Fatalf("Get lost the cover flag: %+v %v", listed, err)
	}

	// The cover URL is for the owner's profile and the organization's admin only.
	if got, err := s.CoverURL(t.Context(), v, r.ID); err != nil || got != cover {
		t.Fatalf("owner cover: %q %v", got, err)
	}
	admin := Viewer{UserID: 1, OrganizationID: v.OrganizationID, Admin: true}
	if got, err := s.CoverURL(t.Context(), admin, r.ID); err != nil || got != cover {
		t.Fatalf("admin cover: %q %v", got, err)
	}
	sibling := v
	sibling.ProfileID = "sibling"
	if _, err = s.CoverURL(t.Context(), sibling, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sibling read the cover: %v", err)
	}
	foreignAdmin := admin
	foreignAdmin.OrganizationID = uuid.New()
	if _, err = s.CoverURL(t.Context(), foreignAdmin, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another organization's admin read the cover: %v", err)
	}
	if _, err = s.CoverURL(t.Context(), v, plain.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cover for a request without one: %v", err)
	}
	if _, err = s.CoverURL(t.Context(), v, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}

	// A retry with the same result id returns the original without re-resolving;
	// the key used with another result id is a conflict.
	replay, found, err := s.Replay(t.Context(), v, CreateInput{Note: " n ", CatalogResultID: "res-1"}, key)
	if err != nil || !found || replay.ID != r.ID {
		t.Fatalf("replay: %+v found=%v %v", replay, found, err)
	}
	if _, found, err = s.Replay(t.Context(), v, CreateInput{Note: "n", CatalogResultID: "res-2"}, key); err != nil || found {
		t.Fatalf("replay with another result id: found=%v %v", found, err)
	}
	if _, found, err = s.Replay(t.Context(), v, CreateInput{CatalogResultID: "res-1"}, uuid.NewString()); err != nil || found {
		t.Fatalf("replay of an unused key: found=%v %v", found, err)
	}
	again, created, err := s.Create(t.Context(), v, in, key)
	if err != nil || created || again.ID != r.ID {
		t.Fatalf("create retry: %+v created=%v %v", again, created, err)
	}
}

func TestEbookCatalogCoverRoundTripDatabase(t *testing.T) {
	s, v, pool := databaseFixture(t)
	setEbookOptIn(t, pool, "true")
	const cover = "https://covers.openlibrary.org/b/id/1-L.jpg"
	key := "ebook-catalog-key-00001"
	in := EbookCreateInput{Title: "Edition", Author: "Author", ISBN: "9780306406157", CatalogResultID: "res-1", CatalogCoverURL: cover, CatalogSource: "openlibrary"}
	r, created, err := s.CreateEbook(t.Context(), v, in, key)
	if err != nil || !created || !r.HasCover || r.MediaType != "book" {
		t.Fatalf("ebook catalog request: %+v %v", r, err)
	}
	if got, err := s.CoverURLEbook(t.Context(), v, r.ID); err != nil || got != cover {
		t.Fatalf("ebook cover: %q %v", got, err)
	}
	if _, err = s.CoverURL(t.Context(), v, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("audiobook lane served an ebook cover: %v", err)
	}
	replay, found, err := s.ReplayEbook(t.Context(), v, EbookCreateInput{CatalogResultID: "res-1"}, key)
	if err != nil || !found || replay.ID != r.ID {
		t.Fatalf("ebook replay: %+v found=%v %v", replay, found, err)
	}
	if _, found, _ = s.Replay(t.Context(), v, CreateInput{CatalogResultID: "res-1"}, key); found {
		t.Fatal("audiobook replay matched an ebook request")
	}
}
