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

func TestBloemOPDSFeedListsAccessibleEbooksAndPrefersEPUB(t *testing.T) {
	fixedTime := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	browse := &fakeOPDSBrowse{
		result: &catalog.BrowseResult{
			Total: 2,
			Items: []*models.MediaItem{
				{
					ContentID: "ebook:dune",
					Type:      "ebook",
					Title:     "Dune",
					Year:      1965,
					Overview:  "Arrakis desert planet.",
					Genres:    []string{"Science Fiction"},
					UpdatedAt: fixedTime,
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
	h := NewBloemOPDSHandler(browse, nil, files, nil)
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

	var parsed opdsFeed
	if err := xml.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("xml.Unmarshal failed: %v\n%s", err, rec.Body.String())
	}
	if len(parsed.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(parsed.Entries))
	}
	entry := parsed.Entries[0]
	if entry.Title != "Dune" || !strings.Contains(rec.Body.String(), "<dc:issued>1965</dc:issued>") {
		t.Fatalf("unexpected entry metadata: %+v\n%s", entry, rec.Body.String())
	}
	if len(entry.Links) != 2 {
		t.Fatalf("acquisition links = %d, want 2 (library 2 filtered out)", len(entry.Links))
	}
	if !strings.HasSuffix(entry.Links[0].Href, "file_id=11") || entry.Links[0].Type != "application/epub+zip" {
		t.Fatalf("expected EPUB first, got %+v", entry.Links[0])
	}
	if !strings.HasSuffix(entry.Links[1].Href, "file_id=10") || entry.Links[1].Type != "application/pdf" {
		t.Fatalf("expected PDF second, got %+v", entry.Links[1])
	}
	hasNext := false
	for _, l := range parsed.Links {
		if l.Rel == opdsRelNext && strings.Contains(l.Href, "offset=1") {
			hasNext = true
		}
	}
	if !hasNext {
		t.Fatalf("expected next pagination link in %+v", parsed.Links)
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
