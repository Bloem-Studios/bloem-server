package handlers

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

type fakeOPDSBrowse struct {
	result  *catalog.BrowseResult
	filters catalog.BrowseFilters
	err     error
}

func (f *fakeOPDSBrowse) Browse(_ context.Context, filters catalog.BrowseFilters) (*catalog.BrowseResult, error) {
	f.filters = filters
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

type fakeOPDSItems struct {
	items map[string]*models.MediaItem
}

func (f *fakeOPDSItems) GetByID(_ context.Context, contentID string) (*models.MediaItem, error) {
	if item, ok := f.items[contentID]; ok {
		return item, nil
	}
	return nil, catalog.ErrItemNotFound
}

type fakeOPDSFiles struct {
	byContent map[string][]*models.MediaFile
}

func (f *fakeOPDSFiles) GetByContentID(_ context.Context, contentID string) ([]*models.MediaFile, error) {
	return f.byContent[contentID], nil
}

type fakeOPDSEbookServer struct {
	resolvedFile *models.MediaFile
	resolveErr   error
	serveBody    string
	serveErr     error
	resolvedID   int
	resolvedFilt catalog.AccessFilter
}

func (f *fakeOPDSEbookServer) ResolveReaderFile(_ context.Context, _ string, fileID int, filter catalog.AccessFilter) (*models.MediaFile, error) {
	f.resolvedID = fileID
	f.resolvedFilt = filter
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f.resolvedFile, nil
}

func (f *fakeOPDSEbookServer) ServeReaderFile(w http.ResponseWriter, r *http.Request, file *models.MediaFile) error {
	if f.serveErr != nil {
		return f.serveErr
	}
	w.Header().Set("Content-Type", ebookMimeType(file.FilePath, file.Container))
	w.Header().Set("Content-Disposition", inlineContentDisposition("raw-opaque-file.epub"))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(f.serveBody))
	}
	return nil
}

func opdsRequest(method, target string, contentID string, scope *access.Scope) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	ctx := req.Context()
	if contentID != "" {
		routeCtx := chi.NewRouteContext()
		routeCtx.URLParams.Add("content_id", contentID)
		ctx = context.WithValue(ctx, chi.RouteCtxKey, routeCtx)
	}
	if scope != nil {
		ctx = access.SetScope(ctx, *scope)
	}
	return req.WithContext(ctx)
}

type fakeOPDSImages struct {
	byPath map[string]string
}

func (f *fakeOPDSImages) ResolveImageURL(_ context.Context, path, _ string) string {
	return f.byPath[path]
}

func (f *fakeOPDSImages) ResolveImageURLs(_ context.Context, paths []string, _ string) map[string]string {
	out := make(map[string]string, len(paths))
	for _, p := range paths {
		if u, ok := f.byPath[p]; ok {
			out[p] = u
		}
	}
	return out
}

type parsedOPDSFeed struct {
	XMLName      xml.Name          `xml:"http://www.w3.org/2005/Atom feed"`
	ID           string            `xml:"id"`
	Title        string            `xml:"title"`
	Updated      string            `xml:"updated"`
	Author       *opdsAuthor       `xml:"author"`
	TotalResults int               `xml:"http://a9.com/-/spec/opensearch/1.1/ totalResults"`
	ItemsPerPage int               `xml:"http://a9.com/-/spec/opensearch/1.1/ itemsPerPage"`
	StartIndex   int               `xml:"http://a9.com/-/spec/opensearch/1.1/ startIndex"`
	Links        []opdsLink        `xml:"link"`
	Entries      []parsedOPDSEntry `xml:"entry"`
}

type parsedOPDSEntry struct {
	ID         string         `xml:"id"`
	Title      string         `xml:"title"`
	Updated    string         `xml:"updated"`
	Issued     string         `xml:"http://purl.org/dc/terms/ issued"`
	Language   string         `xml:"http://purl.org/dc/terms/ language"`
	Summary    string         `xml:"summary"`
	Categories []opdsCategory `xml:"category"`
	Links      []opdsLink     `xml:"link"`
}

func TestBloemOPDSFeedListsAccessibleEbooksAndPrefersEPUB(t *testing.T) {
	fixedTime := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	browse := &fakeOPDSBrowse{
		result: &catalog.BrowseResult{
			Total: 2,
			Items: []*models.MediaItem{
				{
					ContentID:               "ebook:dune",
					Type:                    "ebook",
					Title:                   "Dune",
					Year:                    1965,
					DefaultMetadataLanguage: " en ",
					Overview:                "Arrakis desert planet.",
					Genres:                  []string{"Science Fiction"},
					PosterPath:              "ebooks/dune/poster/original.r1.webp",
					UpdatedAt:               fixedTime,
				},
			},
		},
	}
	files := &fakeOPDSFiles{
		byContent: map[string][]*models.MediaFile{
			"ebook:dune": {
				{ID: 10, ContentID: "ebook:dune", MediaFolderID: 1, BaseType: "ebook", FilePath: "/books/dune.pdf", Container: "pdf"},
				{ID: 11, ContentID: "ebook:dune", MediaFolderID: 1, BaseType: "ebook", FilePath: "bloem-storage:bw/dune.epub", Container: "epub"},
				{ID: 12, ContentID: "ebook:dune", MediaFolderID: 2, BaseType: "ebook", FilePath: "/hidden/dune.epub", Container: "epub"},
			},
		},
	}
	images := &fakeOPDSImages{
		byPath: map[string]string{
			"ebooks/dune/poster/w500.r1.webp": "/api/v2/artwork/ebooks/dune/poster/w500.r1.webp?exp=1799000000&sig=fullsig",
			"ebooks/dune/poster/w300.r1.webp": "/api/v2/artwork/ebooks/dune/poster/w300.r1.webp?exp=1799000000&sig=thumbsig",
		},
	}
	h := NewBloemOPDSHandler(browse, nil, files, nil).WithImageResolver(images)
	h.now = func() time.Time { return fixedTime }

	scope := &access.Scope{
		PlaybackAllowed:   true,
		DownloadAllowed:   true,
		AllowedLibraryIDs: []int{1},
	}
	req := opdsRequest(http.MethodGet, NativeAPIPrefix+"/opds?q=dune&limit=1&offset=0", "", scope)
	rec := httptest.NewRecorder()
	h.HandleOPDSFeed(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != opdsFeedContentType {
		t.Fatalf("Content-Type = %q, want %q", ct, opdsFeedContentType)
	}
	if browse.filters.Type != "ebook" || browse.filters.SearchTerm != "dune" || browse.filters.Limit != 1 {
		t.Fatalf("unexpected browse filters: %+v", browse.filters)
	}

	var parsed parsedOPDSFeed
	if err := xml.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("xml.Unmarshal failed: %v\n%s", err, rec.Body.String())
	}
	if parsed.Author == nil || parsed.Author.Name != "Bloem" {
		t.Fatalf("feed author = %+v, want Bloem", parsed.Author)
	}
	if parsed.TotalResults != 2 || parsed.ItemsPerPage != 1 || parsed.StartIndex != 1 {
		t.Fatalf("opensearch counts = (total=%d, perPage=%d, start=%d), want (2, 1, 1)",
			parsed.TotalResults, parsed.ItemsPerPage, parsed.StartIndex)
	}
	if len(parsed.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(parsed.Entries))
	}
	entry := parsed.Entries[0]
	if entry.Title != "Dune" || entry.Issued != "1965" || entry.Language != "en" {
		t.Fatalf("unexpected entry metadata: %+v\n%s", entry, rec.Body.String())
	}
	var acqLinks []opdsLink
	var coverLink, thumbLink *opdsLink
	for i := range entry.Links {
		l := &entry.Links[i]
		switch l.Rel {
		case opdsRelAcquisition:
			acqLinks = append(acqLinks, *l)
		case opdsRelImage:
			coverLink = l
		case opdsRelImageThumbnail:
			thumbLink = l
		}
	}
	if len(acqLinks) != 2 {
		t.Fatalf("acquisition links = %d, want 2 (library 2 filtered out)", len(acqLinks))
	}
	if !strings.HasSuffix(acqLinks[0].Href, "file_id=11") || acqLinks[0].Type != "application/epub+zip" {
		t.Fatalf("expected EPUB first, got %+v", acqLinks[0])
	}
	if !strings.HasSuffix(acqLinks[1].Href, "file_id=10") || acqLinks[1].Type != "application/pdf" {
		t.Fatalf("expected PDF second, got %+v", acqLinks[1])
	}
	if coverLink == nil || coverLink.Href != "/api/v2/artwork/ebooks/dune/poster/w500.r1.webp?exp=1799000000&sig=fullsig" || coverLink.Type != "image/webp" {
		t.Fatalf("unexpected cover link: %+v", coverLink)
	}
	if thumbLink == nil || thumbLink.Href != "/api/v2/artwork/ebooks/dune/poster/w300.r1.webp?exp=1799000000&sig=thumbsig" || thumbLink.Type != "image/webp" {
		t.Fatalf("unexpected thumbnail link: %+v", thumbLink)
	}
	hasNext, hasSortNew := false, false
	for _, l := range parsed.Links {
		if l.Rel == opdsRelNext && strings.Contains(l.Href, "offset=1") {
			hasNext = true
		}
		if l.Rel == opdsRelSortNew && l.Href == NativeAPIPrefix+"/opds" {
			hasSortNew = true
		}
	}
	if !hasNext {
		t.Fatalf("expected next pagination link in %+v", parsed.Links)
	}
	if !hasSortNew {
		t.Fatalf("expected sort/new link in %+v", parsed.Links)
	}
}

func TestBloemOPDSFeedOmitsCoverAndLanguageWhenAbsentAndPaginatesStartIndex(t *testing.T) {
	fixedTime := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	browse := &fakeOPDSBrowse{
		result: &catalog.BrowseResult{
			Total: 5,
			Items: []*models.MediaItem{
				{
					ContentID: "ebook:plain",
					Type:      "ebook",
					Title:     "Plain Text Book",
					UpdatedAt: fixedTime,
				},
				{
					ContentID:        "ebook:direct-cover",
					Type:             "ebook",
					Title:            "Direct Cover Book",
					OriginalLanguage: "fr",
					PosterPath:       "https://covers.example.test/book.jpg",
					UpdatedAt:        fixedTime,
				},
				{
					ContentID:  "ebook:unresolved-key",
					Type:       "ebook",
					Title:      "Unresolved Storage Key",
					PosterPath: "ebooks/unresolved/poster/original.r1.webp",
					UpdatedAt:  fixedTime,
				},
			},
		},
	}
	files := &fakeOPDSFiles{
		byContent: map[string][]*models.MediaFile{
			"ebook:plain":          {{ID: 1, ContentID: "ebook:plain", MediaFolderID: 1, BaseType: "ebook", FilePath: "/books/plain.epub", Container: "epub"}},
			"ebook:direct-cover":   {{ID: 2, ContentID: "ebook:direct-cover", MediaFolderID: 1, BaseType: "ebook", FilePath: "/books/direct.epub", Container: "epub"}},
			"ebook:unresolved-key": {{ID: 3, ContentID: "ebook:unresolved-key", MediaFolderID: 1, BaseType: "ebook", FilePath: "/books/unresolved.epub", Container: "epub"}},
		},
	}
	h := NewBloemOPDSHandler(browse, nil, files, nil)
	h.now = func() time.Time { return fixedTime }

	scope := &access.Scope{PlaybackAllowed: true, DownloadAllowed: true, AllowedLibraryIDs: []int{1}}
	req := opdsRequest(http.MethodGet, NativeAPIPrefix+"/opds?limit=3&offset=2", "", scope)
	rec := httptest.NewRecorder()
	h.HandleOPDSFeed(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var parsed parsedOPDSFeed
	if err := xml.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("xml.Unmarshal failed: %v\n%s", err, rec.Body.String())
	}
	if parsed.TotalResults != 5 || parsed.ItemsPerPage != 3 || parsed.StartIndex != 3 {
		t.Fatalf("opensearch counts = (total=%d, perPage=%d, start=%d), want (5, 3, 3)",
			parsed.TotalResults, parsed.ItemsPerPage, parsed.StartIndex)
	}
	if len(parsed.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(parsed.Entries))
	}

	plain := parsed.Entries[0]
	if plain.Language != "" {
		t.Fatalf("plain language = %q, want empty", plain.Language)
	}
	for _, l := range plain.Links {
		if l.Rel == opdsRelImage || l.Rel == opdsRelImageThumbnail {
			t.Fatalf("expected no cover links when PosterPath is empty, got %+v", l)
		}
	}

	direct := parsed.Entries[1]
	if direct.Language != "fr" {
		t.Fatalf("direct language = %q, want fr", direct.Language)
	}
	foundImage, foundThumb := false, false
	for _, l := range direct.Links {
		if l.Rel == opdsRelImage && l.Href == "https://covers.example.test/book.jpg" && l.Type == "image/jpeg" {
			foundImage = true
		}
		if l.Rel == opdsRelImageThumbnail && l.Href == "https://covers.example.test/book.jpg" && l.Type == "image/jpeg" {
			foundThumb = true
		}
	}
	if !foundImage || !foundThumb {
		t.Fatalf("expected direct cover & thumbnail links, got %+v", direct.Links)
	}

	unresolved := parsed.Entries[2]
	for _, l := range unresolved.Links {
		if l.Rel == opdsRelImage || l.Rel == opdsRelImageThumbnail {
			t.Fatalf("expected unresolved raw storage key to omit cover link without ImageResolver, got %+v", l)
		}
	}
}

func TestBloemOPDSFeedDeniesWhenDownloadForbidden(t *testing.T) {
	h := NewBloemOPDSHandler(&fakeOPDSBrowse{}, nil, &fakeOPDSFiles{}, nil)
	scope := &access.Scope{PlaybackAllowed: true, DownloadAllowed: false}
	req := opdsRequest(http.MethodGet, NativeAPIPrefix+"/opds", "", scope)
	rec := httptest.NewRecorder()
	h.HandleOPDSFeed(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestBloemExportEbookUsesPreferredEPUBAndCleanAttachmentFilename(t *testing.T) {
	epub := &models.MediaFile{
		ID:            22,
		ContentID:     "ebook:gatsby",
		MediaFolderID: 1,
		BaseType:      "ebook",
		FilePath:      "bloem-storage:bw/opaque-id-99",
		Container:     "epub",
	}
	files := &fakeOPDSFiles{
		byContent: map[string][]*models.MediaFile{
			"ebook:gatsby": {
				{ID: 21, ContentID: "ebook:gatsby", MediaFolderID: 1, BaseType: "ebook", FilePath: "/books/gatsby.pdf", Container: "pdf"},
				epub,
			},
		},
	}
	items := &fakeOPDSItems{
		items: map[string]*models.MediaItem{
			"ebook:gatsby": {ContentID: "ebook:gatsby", Title: "The Great Gatsby: Special / Edition?"},
		},
	}
	server := &fakeOPDSEbookServer{
		resolvedFile: epub,
		serveBody:    "EPUB-BYTES",
	}
	h := NewBloemOPDSHandler(nil, items, files, server)
	scope := &access.Scope{PlaybackAllowed: true, DownloadAllowed: true, AllowedLibraryIDs: []int{1}}
	req := opdsRequest(http.MethodGet, NativeAPIPrefix+"/ebooks/"+url.PathEscape("ebook:gatsby")+"/export", "ebook:gatsby", scope)
	rec := httptest.NewRecorder()
	h.HandleExportEbook(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if server.resolvedID != 22 {
		t.Fatalf("resolved file ID = %d, want 22 (preferred EPUB)", server.resolvedID)
	}
	gotDisp := rec.Header().Get("Content-Disposition")
	wantDisp := `attachment; filename="The Great Gatsby Special Edition.epub"`
	if gotDisp != wantDisp {
		t.Fatalf("Content-Disposition = %q, want %q", gotDisp, wantDisp)
	}
	if rec.Body.String() != "EPUB-BYTES" {
		t.Fatalf("body = %q, want EPUB-BYTES", rec.Body.String())
	}
}

func TestBloemExportEbookRejectsInvalidFileIDAndDownloadDenied(t *testing.T) {
	h := NewBloemOPDSHandler(nil, &fakeOPDSItems{}, &fakeOPDSFiles{}, &fakeOPDSEbookServer{})
	scope := &access.Scope{PlaybackAllowed: true, DownloadAllowed: true}

	badReq := opdsRequest(http.MethodGet, NativeAPIPrefix+"/ebooks/ebook:1/export?file_id=abc", "ebook:1", scope)
	badRec := httptest.NewRecorder()
	h.HandleExportEbook(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid file_id status = %d, want 400", badRec.Code)
	}

	deniedScope := &access.Scope{PlaybackAllowed: true, DownloadAllowed: false}
	deniedReq := opdsRequest(http.MethodGet, NativeAPIPrefix+"/ebooks/ebook:1/export?file_id=5", "ebook:1", deniedScope)
	deniedRec := httptest.NewRecorder()
	h.HandleExportEbook(deniedRec, deniedReq)
	if deniedRec.Code != http.StatusForbidden {
		t.Fatalf("download denied status = %d, want 403", deniedRec.Code)
	}
}
