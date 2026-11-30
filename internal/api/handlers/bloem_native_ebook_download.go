package handlers

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/downloads"
	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

// NativeEbookDownloads serves native-storage ebooks as original downloads
// (downloads.NativeOriginals). Open opens a file under the current request's
// download authority, which the reader rechecks around every read, as for a
// native video download. Ebooks are never prepared or converted.
type NativeEbookDownloads struct {
	Open func(context.Context, *models.MediaFile) (NativeVideoFile, error)
}

var _ downloads.NativeOriginals = (*NativeEbookDownloads)(nil)

// NativeEbookDownloadSupported reports whether file is a native-storage
// ebook in a format the ebook reader admits.
func NativeEbookDownloadSupported(file *models.MediaFile) bool {
	return file != nil && storagesource.IsNativeLocation(file.FilePath) && isEbookFile(file)
}

// DownloadFile admits native ebooks; the catalog size is the stored size.
func (d *NativeEbookDownloads) DownloadFile(_ context.Context, file *models.MediaFile) (*models.MediaFile, bool) {
	if d == nil || d.Open == nil || !NativeEbookDownloadSupported(file) {
		return nil, false
	}
	view := *file
	return &view, true
}

// OpenOriginal opens file through the native reader, pinned to the revision
// its catalog reference names.
func (d *NativeEbookDownloads) OpenOriginal(ctx context.Context, r *http.Request, file *models.MediaFile) (downloads.NativeOriginal, error) {
	if d == nil || d.Open == nil || !NativeEbookDownloadSupported(file) || file.MissingSince != nil {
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
	return &nativeEbookDownload{ReadAhead: reader, opened: opened, info: info, fileID: file.ID, format: ebookReaderFormat(info.Name, file.Container)}, nil
}

type nativeEbookDownload struct {
	*nativestorage.ReadAhead
	opened NativeVideoFile
	info   mediasource.Info
	fileID int
	format string
}

func (d *nativeEbookDownload) ModTime() time.Time  { return d.info.ModifiedAt.UTC() }
func (d *nativeEbookDownload) ContentType() string { return ebookMimeType("", d.format) }
func (d *nativeEbookDownload) Err() error          { return errors.Join(d.ReadAhead.Err(), d.opened.Err()) }

// ETag is the validator the native ebook reader sends for the same revision.
func (d *nativeEbookDownload) ETag() string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s:%s", d.fileID, d.info.Size, d.format, d.info.Revision)))
	return fmt.Sprintf("\"%x\"", digest)
}

func (d *nativeEbookDownload) Extension() string {
	if d.format == "" {
		return ""
	}
	return "." + d.format
}
