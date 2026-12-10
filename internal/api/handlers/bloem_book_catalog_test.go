package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/imagecache"
)

type browserStub struct {
	catalogStub
	disabled bool
	search   bookcatalog.SearchResponse
	top      bookcatalog.TopResponse
	cover    string
	kind     bookcatalog.Kind
	query    string
	page     int
	calls    int
}

func (b *browserStub) Search(_ context.Context, v bookcatalog.Viewer, kind bookcatalog.Kind, q string, page int) (bookcatalog.SearchResponse, error) {
	b.calls++
	b.viewer, b.kind, b.query, b.page = v, kind, q, page
	return b.search, b.err
}

func (b *browserStub) Top(_ context.Context, v bookcatalog.Viewer, kind bookcatalog.Kind) (bookcatalog.TopResponse, error) {
	b.calls++
	b.viewer, b.kind = v, kind
	return b.top, b.err
}

func (b *browserStub) CoverSourceURL(_ context.Context, key string) (string, error) {
	b.calls++
	if b.cover == "" || key != "known" {
		return "", bookcatalog.ErrNotFound
	}
	return b.cover, nil
}

func (b *browserStub) Enabled(context.Context) bool { return !b.disabled }

// ebookLaneStub is the ebook lane's service; Capability answers err.
type ebookLaneStub struct {
	bookRequestsServiceStub
}

// catalogRouter mounts the catalog routes the way the router does.
func catalogRouter(h *BloemBookRequestsHandler, ctx context.Context) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(mergeContext(ctx, req.Context())))
		})
	})
	r.Get("/book-catalog/search", h.HandleSearch)
	r.Get("/book-catalog/top", h.HandleTop)
	r.Post("/book-catalog/resolve", h.HandleResolve)
	r.Get("/book-catalog/covers/{key}", h.HandleCatalogCover)
	return r
}

// mergeContext keeps the request's chi route context on top of the viewer's values.
func mergeContext(base, req context.Context) context.Context {
	return context.WithValue(base, chi.RouteCtxKey, req.Value(chi.RouteCtxKey))
}

func catalogHandler(t *testing.T, org uuid.UUID, ebookErr error) (*BloemBookRequestsHandler, *browserStub, *ebookLaneStub) {
	t.Helper()
	b := &browserStub{}
	h := NewBloemBookRequestsHandler(&bookRequestsServiceStub{}, bloemSeasonalProfilesStub{org: org})
	lane := &ebookLaneStub{bookRequestsServiceStub{err: ebookErr}}
	h.ebooks = &BloemBookRequestsHandler{service: lane, profiles: h.profiles, kind: "Ebook"}
	h.SetBookCatalogBrowser(b)
	return h, b, lane
}

func catalogGet(h http.Handler, ctx context.Context, method, target, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(ctx))
	return w
}

func TestCatalogRoutesNeedViewer(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	// A scope without a verified profile is no viewer.
	ctx := access.SetScope(seasonalViewerContext(org), access.Scope{UserID: 7, ProfileID: "viewer"})
	router := catalogRouter(h, ctx)
	for _, c := range []struct{ method, target, body string }{
		{"GET", "/book-catalog/search?kind=audiobook&q=mistborn", ""},
		{"GET", "/book-catalog/top?kind=audiobook", ""},
		{"POST", "/book-catalog/resolve", `{"result_id":"x"}`},
		{"GET", "/book-catalog/covers/known", ""},
	} {
		w := catalogGet(router, ctx, c.method, c.target, c.body)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "viewer_required") {
			t.Fatalf("%s %s: %d %s", c.method, c.target, w.Code, w.Body.String())
		}
	}
	if b.calls != 0 {
		t.Fatal("a refused viewer reached the catalog")
	}
}

func TestSearchKindAndQueryValidation(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	ctx := seasonalViewerContext(org)
	router := catalogRouter(h, ctx)
	long := strings.Repeat("a", 201)
	for name, target := range map[string]string{
		"movie kind":   "/book-catalog/search?kind=movie&q=mistborn",
		"missing kind": "/book-catalog/search?q=mistborn",
		"long query":   "/book-catalog/search?kind=audiobook&q=" + long,
		"page 0":       "/book-catalog/search?kind=audiobook&q=mistborn&page=0",
		"page 7":       "/book-catalog/search?kind=audiobook&q=mistborn&page=7",
		"page word":    "/book-catalog/search?kind=audiobook&q=mistborn&page=two",
		"top bad kind": "/book-catalog/top?kind=movie",
	} {
		if w := catalogGet(router, ctx, "GET", target, ""); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if b.calls != 0 {
		t.Fatal("invalid input reached the catalog")
	}
	b.search = bookcatalog.SearchResponse{}
	w := catalogGet(router, ctx, "GET", "/book-catalog/search?kind=audiobook&q="+strings.Repeat("a", 200), "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"results":[]`) {
		t.Fatalf("200-character query: %d %s", w.Code, w.Body.String())
	}
	if b.page != 1 {
		t.Fatalf("page without a page parameter = %d, want 1", b.page)
	}
	if w := catalogGet(router, ctx, "GET", "/book-catalog/search?kind=audiobook&q=mistborn&page=6", ""); w.Code != 200 || b.page != 6 {
		t.Fatalf("page 6: %d page=%d", w.Code, b.page)
	}
	if b.kind != bookcatalog.KindAudiobook || b.viewer.UserID != 7 || b.viewer.ProfileID != "viewer" || b.viewer.OrganizationID != org || !b.viewer.Scope.ProfileVerified {
		t.Fatalf("viewer or kind not passed: %+v %s", b.viewer, b.kind)
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("Cache-Control %q", w.Header().Get("Cache-Control"))
	}
}

func TestSearchRateLimitedReturns429RetryAfter(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	b.err = bookcatalog.RateLimitedError{RetryAfter: 12*time.Second + 300*time.Millisecond}
	ctx := seasonalViewerContext(org)
	w := catalogGet(catalogRouter(h, ctx), ctx, "GET", "/book-catalog/search?kind=ebook&q=mistborn", "")
	if w.Code != 429 || w.Header().Get("Retry-After") != "13" || !strings.Contains(w.Body.String(), `"retry_after":13`) || !strings.Contains(w.Body.String(), "rate_limit_exceeded") {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body.String())
	}
}

func TestResolveRateLimitedReturns429RetryAfter(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	b.err = bookcatalog.RateLimitedError{RetryAfter: 2 * time.Second}
	ctx := seasonalViewerContext(org)
	w := catalogGet(catalogRouter(h, ctx), ctx, "POST", "/book-catalog/resolve", `{"result_id":"res-9"}`)
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" || !strings.Contains(w.Body.String(), `"retry_after":2`) {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body.String())
	}
}

func TestCatalogDisabledReturns404(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	b.err = bookcatalog.ErrDisabled
	b.disabled = true
	ctx := seasonalViewerContext(org)
	router := catalogRouter(h, ctx)
	for _, target := range []string{"/book-catalog/search?kind=audiobook&q=mistborn", "/book-catalog/top?kind=audiobook", "/book-catalog/covers/known"} {
		if w := catalogGet(router, ctx, "GET", target, ""); w.Code != 404 {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
		}
	}
	if w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", `{"result_id":"x"}`); w.Code != 404 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body.String())
	}
	if h.BookCatalogEnabled(ctx) {
		t.Fatal("a disabled catalog reports enabled")
	}
	b.disabled = false
	if !h.BookCatalogEnabled(ctx) {
		t.Fatal("an enabled catalog reports disabled")
	}
	if (&BloemBookRequestsHandler{}).BookCatalogEnabled(ctx) {
		t.Fatal("an unwired catalog reports enabled")
	}
}

func TestCapabilityTracksBookCatalogSetting(t *testing.T) {
	enabled := true
	system := NewBloemSystemHandler(nil)
	system.SetBookCatalogReadiness(func(context.Context) bool { return enabled })
	probe := func() string {
		w := httptest.NewRecorder()
		system.HandleCapabilities(w, httptest.NewRequest(http.MethodGet, "/capabilities", nil))
		return w.Body.String()
	}
	if !strings.Contains(probe(), "book_catalog_search_v1") {
		t.Fatal("token missing while enabled")
	}
	enabled = false
	if strings.Contains(probe(), "book_catalog_search_v1") {
		t.Fatal("token advertised while disabled")
	}
	if strings.Contains(func() string {
		w := httptest.NewRecorder()
		NewBloemSystemHandler(nil).HandleCapabilities(w, httptest.NewRequest(http.MethodGet, "/capabilities", nil))
		return w.Body.String()
	}(), "book_catalog_search_v1") {
		t.Fatal("token advertised while not mounted")
	}
}

func TestEbookCatalogOutsideDefaultOrg(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, bookrequests.ErrForbidden)
	ctx := seasonalViewerContext(org)
	router := catalogRouter(h, ctx)
	for _, target := range []string{"/book-catalog/search?kind=ebook&q=mistborn", "/book-catalog/top?kind=ebook"} {
		w := catalogGet(router, ctx, "GET", target, "")
		if w.Code != 403 || !strings.Contains(w.Body.String(), "request_forbidden") {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
		}
	}
	if b.calls != 0 {
		t.Fatal("a refused ebook viewer reached the catalog")
	}
	// The audiobook kind is not affected by the ebook lane.
	if w := catalogGet(router, ctx, "GET", "/book-catalog/top?kind=audiobook", ""); w.Code != 200 {
		t.Fatalf("audiobook: %d %s", w.Code, w.Body.String())
	}
	// A result for the ebook lane obeys the lane when resolved.
	b.resolved = resolvedBook(bookcatalog.KindEbook)
	if w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", `{"result_id":"x"}`); w.Code != 403 {
		t.Fatalf("resolve: %d %s", w.Code, w.Body.String())
	}
}

func TestEbookCatalogWithoutLane(t *testing.T) {
	org := uuid.New()
	h := NewBloemBookRequestsHandler(&bookRequestsServiceStub{}, bloemSeasonalProfilesStub{org: org})
	h.SetBookCatalogBrowser(&browserStub{})
	ctx := seasonalViewerContext(org)
	if w := catalogGet(catalogRouter(h, ctx), ctx, "GET", "/book-catalog/top?kind=ebook", ""); w.Code != 404 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestResolveReturnsResultAndMapsExpiry(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	ctx := seasonalViewerContext(org)
	router := catalogRouter(h, ctx)
	b.resolved = resolvedBook(bookcatalog.KindAudiobook)
	b.resolved.Result.ID = "res-9"
	w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", `{"result_id":"res-9"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"result_id":"res-9"`) || strings.Contains(w.Body.String(), "mzstatic") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if b.id != "res-9" {
		t.Fatalf("id %q", b.id)
	}
	for _, err := range []error{bookcatalog.ErrResultExpired, bookcatalog.ErrNotFound} {
		b.err = err
		if w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", `{"result_id":"res-9"}`); w.Code != 409 || !strings.Contains(w.Body.String(), "catalog_result_expired") {
			t.Fatalf("%v: %d %s", err, w.Code, w.Body.String())
		}
	}
	b.err = errors.New("private detail")
	if w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", `{"result_id":"res-9"}`); w.Code != 503 || strings.Contains(w.Body.String(), "private detail") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, body := range []string{`{}`, `{"result_id":""}`, `{"result_id":"x","extra":1}`, `nope`} {
		if w := catalogGet(router, ctx, "POST", "/book-catalog/resolve", body); w.Code != 400 {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
}

func TestCatalogCoverRoute(t *testing.T) {
	org := uuid.New()
	h, b, _ := catalogHandler(t, org, nil)
	b.cover = "https://is3-ssl.mzstatic.com/cover.jpg"
	fetcher := &coverFetcherStub{image: imagecache.RemoteImage{ContentType: "image/jpeg", Data: []byte("jpegbytes")}}
	h.SetCoverFetcher(fetcher)
	ctx := seasonalViewerContext(org)
	router := catalogRouter(h, ctx)

	w := catalogGet(router, ctx, "GET", "/book-catalog/covers/known", "")
	if w.Code != 200 || w.Body.String() != "jpegbytes" || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("%d %v %q", w.Code, w.Header(), w.Body.String())
	}
	if fetcher.url != b.cover {
		t.Fatalf("fetched %q", fetcher.url)
	}
	fetcher.calls = 0
	if w := catalogGet(router, ctx, "GET", "/book-catalog/covers/unknown", ""); w.Code != 404 || fetcher.calls != 0 {
		t.Fatalf("unknown key: %d fetches=%d", w.Code, fetcher.calls)
	}
	b.cover = "https://internal.example/cover.jpg"
	if w := catalogGet(router, ctx, "GET", "/book-catalog/covers/known", ""); w.Code != 404 || fetcher.calls != 0 {
		t.Fatalf("disallowed host: %d fetches=%d", w.Code, fetcher.calls)
	}
	b.cover = "https://is3-ssl.mzstatic.com/cover.jpg"
	fetcher.err = errors.New("boom")
	if w := catalogGet(router, ctx, "GET", "/book-catalog/covers/known", ""); w.Code != 404 {
		t.Fatalf("fetch failure: %d", w.Code)
	}
	fetcher.err = imagecache.ErrRemoteBusy
	if w := catalogGet(router, ctx, "GET", "/book-catalog/covers/known", ""); w.Code != 503 || w.Header().Get("Retry-After") != "5" {
		t.Fatalf("busy: %d %v", w.Code, w.Header())
	}
}
