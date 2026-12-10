package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/imagecache"
)

type catalogStub struct {
	resolved bookcatalog.Resolved
	err      error
	viewer   bookcatalog.Viewer
	id       string
	calls    int
}

func (c *catalogStub) Resolve(_ context.Context, v bookcatalog.Viewer, id string) (bookcatalog.Resolved, error) {
	c.calls++
	c.viewer, c.id = v, id
	return c.resolved, c.err
}

// catalogRequestsStub adds the optional replay and cover methods.
type catalogRequestsStub struct {
	bookRequestsServiceStub
	replay    *bookrequests.Request
	coverOf   string // profile that owns the cover
	cover     string
	coverView bookrequests.Viewer
}

func (s *catalogRequestsStub) Replay(_ context.Context, _ bookrequests.Viewer, _ bookrequests.CreateInput, _ string) (bookrequests.Request, bool, error) {
	if s.replay == nil {
		return bookrequests.Request{}, false, nil
	}
	return *s.replay, true, nil
}

func (s *catalogRequestsStub) CoverURL(_ context.Context, v bookrequests.Viewer, _ string) (string, error) {
	s.coverView = v
	if !v.Admin && v.ProfileID != s.coverOf || s.cover == "" {
		return "", bookrequests.ErrNotFound
	}
	return s.cover, nil
}

type coverFetcherStub struct {
	image imagecache.RemoteImage
	err   error
	key   string
	url   string
	calls int
}

func (f *coverFetcherStub) Fetch(_ context.Context, key, rawURL string) (imagecache.RemoteImage, error) {
	f.calls++
	f.key, f.url = key, rawURL
	return f.image, f.err
}

func resolvedBook(kind bookcatalog.Kind) bookcatalog.Resolved {
	return bookcatalog.Resolved{
		Result:         bookcatalog.Result{Kind: kind, Title: "Resolved Title", Authors: []string{"Ann Author", "Bo Writer"}, ISBN: "9780306406157", ASIN: "B012345678"},
		Source:         "apple",
		CoverSourceURL: "https://is3-ssl.mzstatic.com/cover.jpg",
	}
}

func createCatalogRequest(t *testing.T, h *BloemBookRequestsHandler, org uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, NativeAPIPrefix+"/book-requests", strings.NewReader(body)).WithContext(seasonalViewerContext(org))
	r.Header.Set("Idempotency-Key", "stable-client-key-123")
	w := httptest.NewRecorder()
	h.HandleCreate(w, r)
	return w
}

func TestCreateWithCatalogResultOverridesClientFields(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{bookRequestsServiceStub: bookRequestsServiceStub{created: true}}
	c := &catalogStub{resolved: resolvedBook(bookcatalog.KindAudiobook)}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(c)
	w := createCatalogRequest(t, h, org, `{"title":"X","author":"Y","isbn":"9780306406157","asin":"B000000000","note":"please","catalog_result_id":"res-1"}`)
	if w.Code != 201 {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	in := s.in
	if in.Title != "Resolved Title" || in.Author != "Ann Author, Bo Writer" || in.ISBN != "9780306406157" || in.ASIN != "B012345678" || in.Note != "please" {
		t.Fatalf("client fields not overridden: %+v", in)
	}
	if cover, source := in.Catalog(); cover != "https://is3-ssl.mzstatic.com/cover.jpg" || source != "apple" {
		t.Fatalf("catalog cover/source: %q %q", cover, source)
	}
	if c.id != "res-1" || c.viewer.UserID != 7 || c.viewer.ProfileID != "viewer" || c.viewer.OrganizationID != org || !c.viewer.Scope.ProfileVerified {
		t.Fatalf("resolve viewer: %+v id=%s", c.viewer, c.id)
	}
}

func TestCreateWithCatalogResultDropsDisallowedCover(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{bookRequestsServiceStub: bookRequestsServiceStub{created: true}}
	res := resolvedBook(bookcatalog.KindAudiobook)
	res.CoverSourceURL = "https://internal.example/cover.jpg"
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(&catalogStub{resolved: res})
	if w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`); w.Code != 201 {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	if cover, source := s.in.Catalog(); cover != "" || source != "apple" {
		t.Fatalf("disallowed cover kept: %q %q", cover, source)
	}
}

func TestCreateWithExpiredCatalogResult(t *testing.T) {
	org := uuid.New()
	for name, test := range map[string]struct {
		catalog BookCatalog
	}{
		"expired":     {&catalogStub{err: bookcatalog.ErrResultExpired}},
		"disabled":    {&catalogStub{err: bookcatalog.ErrDisabled}},
		"not wired":   {nil},
		"typed error": {&catalogStub{err: errors.Join(errors.New("wrapped"), bookcatalog.ErrResultExpired)}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &catalogRequestsStub{}
			h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
			if test.catalog != nil {
				h.SetBookCatalog(test.catalog)
			}
			w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`)
			if w.Code != 409 || !strings.Contains(w.Body.String(), "catalog_result_expired") || s.calls != 0 {
				t.Fatalf("response %d %s calls=%d", w.Code, w.Body.String(), s.calls)
			}
		})
	}
}

func TestCreateWithCatalogResultOtherFailureIsUnavailable(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(&catalogStub{err: errors.New("private detail")})
	w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`)
	if w.Code != 503 || strings.Contains(w.Body.String(), "private detail") || s.calls != 0 {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
}

func TestCreateWithCatalogResultKindMismatch(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(&catalogStub{resolved: resolvedBook(bookcatalog.KindEbook)})
	w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "catalog_result_kind_mismatch") || s.calls != 0 {
		t.Fatalf("audiobook lane accepted an ebook result: %d %s", w.Code, w.Body.String())
	}
}

func TestCreateEbookCatalogNoISBN(t *testing.T) {
	org := uuid.New()
	res := resolvedBook(bookcatalog.KindEbook)
	res.Result.ISBN = ""
	svc := &ebookCatalogService{}
	h := NewBloemBookRequestsHandler(&catalogRequestsStub{}, bloemSeasonalProfilesStub{org: org})
	h.SetEbookRequests(svc)
	h.SetBookCatalog(&catalogStub{resolved: res})
	r := httptest.NewRequest(http.MethodPost, NativeAPIPrefix+"/ebook-requests", strings.NewReader(`{"title":"x","isbn":"9780306406157","catalog_result_id":"res-1"}`)).WithContext(seasonalViewerContext(org))
	r.Header.Set("Idempotency-Key", "stable-client-key-123")
	w := httptest.NewRecorder()
	h.EbookRequests().HandleCreate(w, r)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") || !strings.Contains(w.Body.String(), "ISBN") {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	// The client's own ISBN did not survive: the service saw the resolved (empty) one.
	if svc.in.ISBN != "" || svc.in.CatalogResultID != "res-1" {
		t.Fatalf("ebook input: %+v", svc.in)
	}
}

// ebookCatalogService mimics CreateEbook's ISBN rule.
type ebookCatalogService struct {
	BloemEbookRequestsService
	in bookrequests.EbookCreateInput
}

func (s *ebookCatalogService) CreateEbook(_ context.Context, _ bookrequests.Viewer, in bookrequests.EbookCreateInput, _ string) (bookrequests.Request, bool, error) {
	s.in = in
	if in.ISBN == "" {
		return bookrequests.Request{}, false, errors.Join(bookrequests.ErrInvalid, errors.New("ebooks require an ISBN"))
	}
	return bookrequests.Request{}, true, nil
}

func TestCreateReplayReturnsOriginalAfterResultExpired(t *testing.T) {
	org := uuid.New()
	prior := bookrequests.Request{ID: "original", Title: "Resolved Title"}
	s := &catalogRequestsStub{replay: &prior}
	c := &catalogStub{err: bookcatalog.ErrResultExpired}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(c)
	w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"original"`) || c.calls != 0 || s.calls != 0 {
		t.Fatalf("replay: %d %s resolves=%d creates=%d", w.Code, w.Body.String(), c.calls, s.calls)
	}
}

func TestRequestCoverOwnOnly(t *testing.T) {
	org := uuid.New()
	id := uuid.NewString()
	f := &coverFetcherStub{image: imagecache.RemoteImage{Data: []byte("jpeg"), ContentType: "image/jpeg"}}
	s := &catalogRequestsStub{coverOf: "viewer", cover: "https://is3-ssl.mzstatic.com/c.jpg"}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetCoverFetcher(f)
	serve := func(profile string) *httptest.ResponseRecorder {
		s.coverOf = profile
		r := httptest.NewRequest(http.MethodGet, "/"+id+"/cover", nil).WithContext(seasonalViewerContext(org))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id)
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleCover(w, r)
		return w
	}
	w := serve("viewer")
	if w.Code != 200 || w.Body.String() != "jpeg" || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "private, max-age=86400" || f.url != "https://is3-ssl.mzstatic.com/c.jpg" {
		t.Fatalf("own cover: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	calls := f.calls
	if w = serve("sibling"); w.Code != 404 || f.calls != calls {
		t.Fatalf("another profile's cover: %d fetches=%d", w.Code, f.calls-calls)
	}
	if strings.Contains(w.Body.String(), "mzstatic") {
		t.Fatal("cover answer leaked the outside address")
	}
}

func TestRequestCoverErrorsAndAllowlist(t *testing.T) {
	org := uuid.New()
	id := uuid.NewString()
	for name, test := range map[string]struct {
		cover   string
		fetch   error
		want    int
		fetched bool
	}{
		"no cover":        {cover: "", want: 404},
		"disallowed host": {cover: "https://internal.example/c.jpg", want: 404},
		"fetch failed":    {cover: "https://is3-ssl.mzstatic.com/c.jpg", fetch: errors.New("boom"), want: 404, fetched: true},
		"fetcher busy":    {cover: "https://is3-ssl.mzstatic.com/c.jpg", fetch: imagecache.ErrRemoteBusy, want: 503, fetched: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &coverFetcherStub{err: test.fetch}
			s := &catalogRequestsStub{coverOf: "viewer", cover: test.cover}
			h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
			h.SetCoverFetcher(f)
			r := httptest.NewRequest(http.MethodGet, "/"+id+"/cover", nil).WithContext(seasonalViewerContext(org))
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("id", id)
			r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
			w := httptest.NewRecorder()
			h.HandleCover(w, r)
			if w.Code != test.want || (f.calls > 0) != test.fetched {
				t.Fatalf("%d fetches=%d %s", w.Code, f.calls, w.Body.String())
			}
		})
	}
}

func TestAdminCoverUsesOrganizationAuthority(t *testing.T) {
	org := uuid.New()
	id := uuid.NewString()
	f := &coverFetcherStub{image: imagecache.RemoteImage{Data: []byte("png"), ContentType: "image/png"}}
	s := &catalogRequestsStub{coverOf: "someone-else", cover: "https://covers.openlibrary.org/b/id/1-L.jpg"}
	h := NewBloemBookRequestsHandler(s, nil)
	h.SetCoverFetcher(f)
	r := organizationRequest(http.MethodGet, "/"+id+"/cover", "", org, 1, map[string]string{"id": id})
	w := httptest.NewRecorder()
	h.HandleAdminCover(w, r)
	if w.Code != 200 || !s.coverView.Admin || s.coverView.OrganizationID != org || w.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("admin cover: %d %+v %v", w.Code, s.coverView, w.Header())
	}
	// A platform-scoped context is not organization authority.
	s.coverView = bookrequests.Viewer{}
	r = httptest.NewRequest(http.MethodGet, "/"+id+"/cover", nil)
	w = httptest.NewRecorder()
	h.HandleAdminCover(w, r)
	if w.Code != 403 || s.coverView.UserID != 0 {
		t.Fatalf("unauthenticated admin cover: %d", w.Code)
	}
}

func TestCreateWithCatalogResultRateLimited(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(&catalogStub{err: bookcatalog.RateLimitedError{RetryAfter: 4 * time.Second}})
	w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`)
	if w.Code != 429 || w.Header().Get("Retry-After") != "4" || !strings.Contains(w.Body.String(), "rate_limit_exceeded") || s.calls != 0 {
		t.Fatalf("response %d %v %s calls=%d", w.Code, w.Header(), w.Body.String(), s.calls)
	}
}

// Server-supplied text never makes the request invalid: a long author list is
// cut to the 500-byte limit at a character boundary.
func TestCreateWithCatalogResultTruncatesLongText(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{bookRequestsServiceStub: bookRequestsServiceStub{created: true}}
	res := resolvedBook(bookcatalog.KindAudiobook)
	res.Result.Authors = nil
	for i := 0; i < 80; i++ {
		res.Result.Authors = append(res.Result.Authors, "Émile Zöla")
	}
	res.Result.Title = strings.Repeat("é", 300)
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(&catalogStub{resolved: res})
	if w := createCatalogRequest(t, h, org, `{"title":"x","catalog_result_id":"res-1"}`); w.Code != 201 {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	for name, v := range map[string]string{"author": s.in.Author, "title": s.in.Title} {
		if len(v) > 500 || len(v) < 480 || !utf8.ValidString(v) || strings.HasSuffix(v, ",") || strings.HasSuffix(v, " ") {
			t.Fatalf("%s: %d bytes %q", name, len(v), v)
		}
	}
}

func TestCatalogViewerCarriesAcceptLanguage(t *testing.T) {
	org := uuid.New()
	s := &catalogRequestsStub{bookRequestsServiceStub: bookRequestsServiceStub{created: true}}
	c := &catalogStub{resolved: resolvedBook(bookcatalog.KindAudiobook)}
	h := NewBloemBookRequestsHandler(s, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalog(c)
	r := httptest.NewRequest(http.MethodPost, NativeAPIPrefix+"/book-requests", strings.NewReader(`{"title":"x","catalog_result_id":"res-1"}`)).WithContext(seasonalViewerContext(org))
	r.Header.Set("Idempotency-Key", "stable-client-key-123")
	r.Header.Set("Accept-Language", "de-DE,de;q=0.9,en;q=0.8")
	w := httptest.NewRecorder()
	h.HandleCreate(w, r)
	if w.Code != 201 || c.viewer.Language != "de" {
		t.Fatalf("response %d language %q", w.Code, c.viewer.Language)
	}
}
