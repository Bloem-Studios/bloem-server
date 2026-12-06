package handlers

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/downloads"
	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// NativeAudioDownloads serves native-storage audiobooks as original downloads
// (downloads.NativeOriginals). Open opens a track under the current request's
// download authority, which the reader rechecks around every read, as for a
// native video or ebook download. Native audiobooks are never prepared or
// converted.
type NativeAudioDownloads struct {
	Service *NativeVideoService
	Open    func(context.Context, *models.MediaFile) (NativeVideoFile, error)
}

var _ downloads.NativeOriginals = (*NativeAudioDownloads)(nil)

// NativeAudioDownloadSupported reports whether file is a native-storage
// audiobook track in an admitted audio container.
func NativeAudioDownloadSupported(file *models.MediaFile) bool {
	return NativeAudioSupported(file)
}

func (d *NativeAudioDownloads) ready() bool {
	return d != nil && d.Service != nil && d.Service.AudioReady && d.Service.Presentation != nil && d.Open != nil
}

// DownloadFile admits native audiobook tracks once native audio is ready; the
// catalog size is the stored size.
func (d *NativeAudioDownloads) DownloadFile(_ context.Context, file *models.MediaFile) (*models.MediaFile, bool) {
	if !d.ready() || !NativeAudioDownloadSupported(file) {
		return nil, false
	}
	view := *file
	return &view, true
}

// OpenOriginal opens file through the native reader, pinned to the revision
// its catalog reference names.
func (d *NativeAudioDownloads) OpenOriginal(ctx context.Context, r *http.Request, file *models.MediaFile) (downloads.NativeOriginal, error) {
	if !d.ready() || !NativeAudioDownloadSupported(file) || file.MissingSince != nil {
		return nil, catalog.ErrItemNotFound
	}
	opened, err := d.Open(ctx, file)
	if err != nil {
		if opened != nil {
			_ = opened.Close()
		}
		return nil, nativeVideoDownloadError(err)
	}
	if opened == nil {
		return nil, catalog.ErrItemNotFound
	}
	identity, info := opened.Identity(), opened.Info()
	if identity.FileID != file.ID || identity.FilePath != file.FilePath || identity.MediaFolderID != file.MediaFolderID || identity.ContentID != file.ContentID || info.Size < 0 || info.Revision == "" || info.Revision != identity.Reference.Revision {
		_ = opened.Close()
		return nil, nativeVideoDownloadError(storagesource.ErrReferenceConflict)
	}
	reader, err := nativestorage.NewReadAhead(ctx, opened, nativeVideoDirectReadAhead)
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	// This check also opens the first authorization window for the reads.
	if err := reader.Reauthorize(ctx); err != nil {
		_ = reader.Close()
		return nil, nativeVideoDownloadError(err)
	}
	if r != nil && r.Header.Get("If-Range") == "" {
		reader.SetRangeEnd(nativestorage.RangeEnd(r.Header.Get("Range"), info.Size))
	}
	return &nativeAudioDownload{ReadAhead: reader, opened: opened, info: info, fileID: file.ID, container: file.Container}, nil
}

type nativeAudioDownload struct {
	*nativestorage.ReadAhead
	opened    NativeVideoFile
	info      mediasource.Info
	fileID    int
	container string
}

func (d *nativeAudioDownload) ModTime() time.Time  { return d.info.ModifiedAt.UTC() }
func (d *nativeAudioDownload) ContentType() string { return nativeAudioContentType(d.container) }
func (d *nativeAudioDownload) Extension() string {
	return nativeAudioExtension(d.info.Name, d.container)
}
func (d *nativeAudioDownload) Err() error { return errors.Join(d.ReadAhead.Err(), d.opened.Err()) }

// ETag is the strong validator native audio direct play sends, so a download
// resumed with If-Range matches the same revision.
func (d *nativeAudioDownload) ETag() string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", d.fileID, d.info.Size, d.info.Revision)))
	return fmt.Sprintf("\"%x\"", digest)
}

// nativeAudioExtension returns a whitelisted saved-file extension matching the
// admitted container family, preserving .m4b/.m4a/.opus when the source name
// carries it.
func nativeAudioExtension(name, container string) string {
	c := strings.ToLower(strings.TrimSpace(container))
	ext := strings.ToLower(path.Ext(strings.TrimSpace(name)))
	switch c {
	case "mp4", "m4a", "m4b":
		switch ext {
		case ".m4b", ".m4a", ".mp4":
			return ext
		}
		if c == "mp4" {
			return ".m4b"
		}
		return "." + c
	case "mp3":
		return ".mp3"
	case "flac":
		return ".flac"
	case "ogg", "opus":
		if ext == ".opus" || ext == ".ogg" {
			return ext
		}
		return "." + c
	case "wav":
		return ".wav"
	default:
		return ""
	}
}
