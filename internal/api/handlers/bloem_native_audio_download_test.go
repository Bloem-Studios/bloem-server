package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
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

func nativeAudioDownloadFixture(body, name, container, revision string) (*NativeAudioDownloads, *models.MediaFile, *atomic.Bool) {
	file := &models.MediaFile{
		ID:            15,
		ContentID:     "audiobook-1",
		MediaFolderID: 30,
		FilePath:      "bloem-storage:track-1",
		BaseType:      "audiobook",
		Container:     container,
		CodecAudio:    "aac",
		FileSize:      int64(len(body)),
	}
	identity := nativestorage.PlaybackIdentity{
		FileID:        file.ID,
		MediaFolderID: file.MediaFolderID,
		ContentID:     file.ContentID,
		FilePath:      file.FilePath,
		Reference:     storagesource.PersistedRef{Revision: "rev-1"},
	}
	revoked := new(atomic.Bool)
	closed := new(int)
	service := &NativeVideoService{
		AudioReady:   true,
		Presentation: func(context.Context, *models.MediaFile) error { return nil },
	}
	d := &NativeAudioDownloads{
		Service: service,
		Open: func(context.Context, *models.MediaFile) (NativeVideoFile, error) {
			inner := &videoFileFixture{
				Reader: bytes.NewReader([]byte(body)),
				id:     identity,
				info:   mediasource.Info{Name: name, Size: int64(len(body)), Revision: revision},
				closed: closed,
			}
			return &nativeDeliverySource{
				NativeVideoFile: inner,
				revoked:         revoked,
				reads:           new(atomic.Int32),
				closes:          new(atomic.Int32),
			}, nil
		},
	}
	return d, file, revoked
}

func TestNativeAudioDownloadServesRangesAndPreservesExtension(t *testing.T) {
	d, file, _ := nativeAudioDownloadFixture("0123456789", "Thorns.m4b", "mp4", "rev-1")
	if view, ok := d.DownloadFile(t.Context(), file); !ok || view == file {
		t.Fatalf("view=%+v ok=%v", view, ok)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Range", "bytes=3-6")
	opened, err := d.OpenOriginal(t.Context(), req, file)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if opened.Extension() != ".m4b" || opened.ContentType() != "audio/mp4" || opened.ETag() == "" {
		t.Fatalf("ext=%s type=%s etag=%s", opened.Extension(), opened.ContentType(), opened.ETag())
	}
	rr := httptest.NewRecorder()
	http.ServeContent(rr, req, "Thorns.m4b", opened.ModTime(), opened)
	if rr.Code != http.StatusPartialContent || rr.Body.String() != "3456" || opened.Err() != nil {
		t.Fatalf("status=%d body=%q err=%v", rr.Code, rr.Body.String(), opened.Err())
	}

	for _, tc := range []struct {
		name      string
		container string
		wantExt   string
		wantType  string
	}{
		{"book.m4a", "mp4", ".m4a", "audio/mp4"},
		{"book", "mp4", ".m4b", "audio/mp4"},
		{"book.evil", "mp4", ".m4b", "audio/mp4"},
		{"track.mp3", "mp3", ".mp3", "audio/mpeg"},
		{"track.opus", "ogg", ".opus", "audio/ogg"},
		{"track.flac", "flac", ".flac", "audio/flac"},
		{"track.wav", "wav", ".wav", "audio/wav"},
	} {
		ad, af, _ := nativeAudioDownloadFixture("abc", tc.name, tc.container, "rev-1")
		o, err := ad.OpenOriginal(t.Context(), httptest.NewRequest(http.MethodGet, "/", nil), af)
		if err != nil {
			t.Fatalf("%s/%s: %v", tc.name, tc.container, err)
		}
		if o.Extension() != tc.wantExt || o.ContentType() != tc.wantType {
			t.Fatalf("%s/%s: got ext=%q type=%q, want %q %q", tc.name, tc.container, o.Extension(), o.ContentType(), tc.wantExt, tc.wantType)
		}
		_ = o.Close()
	}
}

func TestNativeAudioDownloadAdmitsOnlyReadyNativeAudiobooks(t *testing.T) {
	d, file, _ := nativeAudioDownloadFixture("x", "book.m4b", "mp4", "rev-1")
	local := *file
	local.FilePath = "/audiobooks/book.m4b"
	video := &models.MediaFile{ID: 1, FilePath: "bloem-storage:movie", Container: "mkv", VideoTracks: []models.VideoTrack{{Codec: "h264"}}}
	ebook := &models.MediaFile{ID: 2, FilePath: "bloem-storage:book", BaseType: "ebook", Container: "epub"}
	movieAudio := *file
	movieAudio.BaseType = "movie"
	unknown := *file
	unknown.Container = "wma"
	for _, f := range []*models.MediaFile{&local, video, ebook, &movieAudio, &unknown, nil} {
		if _, ok := d.DownloadFile(t.Context(), f); ok {
			t.Fatalf("admitted %+v", f)
		}
		if _, err := d.OpenOriginal(t.Context(), nil, f); !errors.Is(err, catalog.ErrItemNotFound) {
			t.Fatalf("opened %+v: %v", f, err)
		}
	}

	d.Service.AudioReady = false
	if _, ok := d.DownloadFile(t.Context(), file); ok {
		t.Fatal("admitted before AudioReady")
	}
	if _, err := d.OpenOriginal(t.Context(), nil, file); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Fatalf("opened before AudioReady: %v", err)
	}

	d.Service.AudioReady = true
	d.Service.Presentation = nil
	if _, ok := d.DownloadFile(t.Context(), file); ok {
		t.Fatal("admitted without Presentation verifier")
	}
}

func TestNativeAudioDownloadRefusesChangedRevisionAndRevocation(t *testing.T) {
	changed, file, _ := nativeAudioDownloadFixture("x", "book.m4b", "mp4", "rev-2")
	if _, err := changed.OpenOriginal(t.Context(), nil, file); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Fatalf("changed revision err=%v", err)
	}

	d, file, revoked := nativeAudioDownloadFixture("0123456789", "book.m4b", "mp4", "rev-1")
	opened, err := d.OpenOriginal(t.Context(), httptest.NewRequest(http.MethodGet, "/", nil), file)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	revoked.Store(true)
	reader := opened.(*nativeAudioDownload)
	if err := reader.Reauthorize(t.Context()); err == nil {
		t.Fatal("revoked audio source still authorized")
	}
	if _, err := io.ReadAll(opened); err == nil {
		t.Fatal("bytes left after failed authority check")
	}
	if opened.Err() == nil {
		t.Fatal("failure not reported")
	}
}
