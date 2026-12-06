package apiv2

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// BloemOPDSInput filters and paginates the viewer's personal OPDS 1.2 feed.
type BloemOPDSInput struct {
	Q      string `query:"q" required:"false" doc:"Optional literal title substring filter."`
	Limit  int    `query:"limit" required:"false" doc:"Maximum entries per page (default 50, max 100)."`
	Offset int    `query:"offset" required:"false" doc:"Zero-based entry offset for pagination."`
}

// BloemEbookExportInput identifies an ebook to export as a clean-filename attachment.
type BloemEbookExportInput struct {
	ContentID string `path:"content_id" doc:"Content id of the ebook." example:"ebook:dune"`
	FileID    int    `query:"file_id" required:"false" doc:"Optional specific media file id. When omitted, prefers an accessible EPUB file or the first reader-supported ebook file."`
}

func registerBloemOPDS(reg *Registry) {
	opds := bloemClientDocumentOp(reg, http.MethodGet, "/opds", "getBloemOPDSFeed", "ebooks",
		"Personal OPDS 1.2 Atom acquisition feed of the viewer's accessible ebooks. Respects profile library scope, maturity limits, and download permission.", http.StatusOK)
	opds.Responses["200"] = &huma.Response{
		Description: "OPDS 1.2 acquisition feed XML.",
		Headers: map[string]*huma.Header{
			"Cache-Control": {Schema: &huma.Schema{Type: "string"}, Description: "private, no-store"},
		},
		Content: map[string]*huma.MediaType{
			"application/atom+xml": {Schema: &huma.Schema{Type: "string"}},
		},
	}
	bloemDocumentErrors[BloemNativeError](reg, &opds, map[int]string{
		403: "download_forbidden: the selected profile is not permitted to export ebooks.",
	})
	registerBloemChiDocument[BloemOPDSInput, struct{}](reg, opds)

	export := bloemClientDocumentOp(reg, http.MethodGet, "/ebooks/{content_id}/export", "exportBloemEbook", "ebooks",
		"Download an accessible ebook with a clean title-based attachment filename. Supports local and native-storage ebooks with Range/HEAD semantics.", http.StatusOK)
	export.Responses["200"] = &huma.Response{
		Description: "Ebook file attachment bytes.",
		Headers: map[string]*huma.Header{
			"Content-Disposition": {Schema: &huma.Schema{Type: "string"}, Description: "Attachment disposition with a sanitized title filename."},
		},
		Content: map[string]*huma.MediaType{
			"application/epub+zip":     {Schema: &huma.Schema{Type: "string", Format: "binary"}},
			"application/pdf":          {Schema: &huma.Schema{Type: "string", Format: "binary"}},
			"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		},
	}
	bloemDocumentErrors[BloemNativeError](reg, &export, map[int]string{
		400: "bad_request: content_id is blank or file_id is not a positive integer.",
		403: "download_forbidden or playback_forbidden: the selected profile may not export this ebook.",
		404: "not_found: the ebook or file does not exist or is outside the viewer's scope.",
		409: "conflict: a native-storage ebook revision changed during export.",
		415: "unsupported: the selected file is not a supported ebook format.",
	})
	registerBloemChiDocument[BloemEbookExportInput, struct{}](reg, export)
}
