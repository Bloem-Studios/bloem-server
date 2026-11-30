package handlers

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

func nativeEbookDownloadFixture(body, revision string) (*NativeEbookDownloads, *models.MediaFile) {
	file := &models.MediaFile{ID: 9, ContentID: "book", MediaFolderID: 25, FilePath: "bloem-storage:book", BaseType: "ebook", Container: "epub", FileSize: int64(len(body))}
	identity := nativestorage.PlaybackIdentity{FileID: 9, MediaFolderID: 25, ContentID: "book", FilePath: file.FilePath, Reference: storagesource.PersistedRef{Revision: "rev-1"}}
	closed := new(int)
	d := &NativeEbookDownloads{Open: func(context.Context, *models.MediaFile) (NativeVideoFile, error) {
		inner := &videoFileFixture{Reader: bytes.NewReader([]byte(body)), id: identity, info: mediasource.Info{Name: "Mortice.epub", Size: int64(len(body)), Revision: revision}, closed: closed}
		return &nativeDeliverySource{NativeVideoFile: inner, revoked: new(atomic.Bool), reads: new(atomic.Int32), closes: new(atomic.Int32)}, nil
	}}
	return d, file
}

func TestNativeEbookDownloadServesTheStoredBook(t *testing.T) {
	d, file := nativeEbookDownloadFixture("epub-bytes", "rev-1")
	if view, ok := d.DownloadFile(t.Context(), file); !ok || view == file {
		t.Fatalf("view=%+v ok=%v", view, ok)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	opened, err := d.OpenOriginal(t.Context(), req, file)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if opened.Extension() != ".epub" || opened.ContentType() != "application/epub+zip" || opened.ETag() == "" {
		t.Fatalf("ext=%s type=%s etag=%s", opened.Extension(), opened.ContentType(), opened.ETag())
	}
	rr := httptest.NewRecorder()
	http.ServeContent(rr, req, "Mortice.epub", opened.ModTime(), opened)
	if rr.Code != http.StatusOK || rr.Body.String() != "epub-bytes" || opened.Err() != nil {
		t.Fatalf("status=%d body=%q err=%v", rr.Code, rr.Body.String(), opened.Err())
	}
}

func TestNativeEbookDownloadAdmitsOnlyNativeEbooks(t *testing.T) {
	d, file := nativeEbookDownloadFixture("x", "rev-1")
	local := *file
	local.FilePath = "/books/Mortice.epub"
	video := &models.MediaFile{ID: 1, FilePath: "bloem-storage:movie", Container: "mkv", VideoTracks: []models.VideoTrack{{Codec: "h264"}}}
	audio := &models.MediaFile{ID: 2, FilePath: "bloem-storage:track", BaseType: "audiobook", Container: "mp3"}
	unknown := *file
	unknown.Container = "docx"
	for _, f := range []*models.MediaFile{&local, video, audio, &unknown, nil} {
		if _, ok := d.DownloadFile(t.Context(), f); ok {
			t.Fatalf("admitted %+v", f)
		}
		if _, err := d.OpenOriginal(t.Context(), nil, f); !errors.Is(err, catalog.ErrItemNotFound) {
			t.Fatalf("opened %+v: %v", f, err)
		}
	}
}

func TestNativeEbookDownloadRefusesAChangedRevision(t *testing.T) {
	d, file := nativeEbookDownloadFixture("x", "rev-2")
	if _, err := d.OpenOriginal(t.Context(), nil, file); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Fatalf("err=%v", err)
	}
}
