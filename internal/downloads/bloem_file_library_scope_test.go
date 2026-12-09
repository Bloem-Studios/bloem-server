package downloads

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/models"
)

// A download request that names a file explicitly must not register a file in
// a library the viewer may not open, even when its title also sits in one it
// can (2026-12-09 audit).
func TestCreateRefusesNamedFileOutsideViewerLibraries(t *testing.T) {
	file := &models.MediaFile{ID: 42, ContentID: "movie", MediaFolderID: 2, FilePath: "/library-two/Movie.mkv"}
	svc := &Service{fileRepo: fakeFileResolver{file: file}}

	if _, err := svc.resolveFile(context.Background(), 7, CreateRequest{FileID: 42}, catalog.AccessFilter{AllowedLibraryIDs: []int{1}}); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Fatalf("file in a library outside the allowlist: err = %v, want not found", err)
	}
	if _, err := svc.resolveFile(context.Background(), 7, CreateRequest{FileID: 42}, catalog.AccessFilter{DisabledLibraryIDs: []int{2}}); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Fatalf("file in a disabled library: err = %v, want not found", err)
	}
	// Library membership only: a quality cap below the file's resolution is
	// the download policy's decision, not a reason to call the file missing.
	got, err := svc.resolveFile(context.Background(), 7, CreateRequest{FileID: 42}, catalog.AccessFilter{AllowedLibraryIDs: []int{2}, MaxPlaybackQuality: "480p"})
	if err != nil || got != file {
		t.Fatalf("file in an allowed library: got %v, err %v", got, err)
	}
}

// An embedded subtitle of a managed download is extracted only while the
// download's file sits in a library the viewer may open, as its external and
// downloaded subtitles and its bytes already are (2026-12-09 audit).
func TestEmbeddedSubtitleRefusesFileOutsideViewerLibrariesDB(t *testing.T) {
	ctx := context.Background()
	f := seedManagedFixture(t)
	var otherFolder int
	if err := f.pool.QueryRow(ctx, `INSERT INTO media_folders (type, name) VALUES ('movies', $1) RETURNING id`,
		fmt.Sprintf("Downloads Scope Test %d", time.Now().UnixNano())).Scan(&otherFolder); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, otherFolder) })

	svc := NewService(f.repo, nil, NewQuantityLimiter(f.repo, 0, 0, 0), nil, nil, nil, nil, allowDownloadItemAccess{}, nil, &config.DownloadConfig{Enabled: true})
	req := CreateRequest{ContentID: f.contentID, ProfileID: f.profileA, DeviceID: f.deviceA}
	rows, err := svc.ensureManaged(ctx, f.userID, req, []managedItem{{
		file:      &models.MediaFile{ID: f.fileID, ContentID: f.contentID, FileSize: 1024},
		contentID: f.contentID,
	}}, originalDecision(), "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("register download: %+v %v", rows, err)
	}

	ffmpeg := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nprintf 'PGS'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	svc.artifacts = &ArtifactManager{liveCfg: func() *config.Config {
		return &config.Config{Playback: config.PlaybackConfig{FFmpegPath: ffmpeg}}
	}}
	svc.fileRepo = fakeFileResolver{file: &models.MediaFile{
		ID: f.fileID, ContentID: f.contentID, MediaFolderID: f.folderID, FilePath: t.TempDir() + "/missing.mkv",
		SubtitleTracks: []models.SubtitleTrack{{Codec: "hdmv_pgs_subtitle"}},
	}}

	w := httptest.NewRecorder()
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		err = svc.ServeSubtitle(ctx, w, httptest.NewRequest(http.MethodGet, "/", nil), f.userID, f.profileA, f.deviceA, rows[0].ID,
			"embedded:0", catalog.AccessFilter{AllowedLibraryIDs: []int{otherFolder}})
	}()
	if recovered != nil || !errors.Is(err, ErrAssetNotFound) || w.Body.Len() != 0 {
		t.Fatalf("embedded track of a file outside the viewer's libraries: recovered %v, err %v, body %q", recovered, err, w.Body.String())
	}
}
