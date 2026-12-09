package resourcetenancy

import (
	"fmt"
	"testing"
)

func TestSharedFileOwnerLookups(t *testing.T) {
	x := newResourceTenancyFixture(t)
	store := NewStore(x.pool)
	file := func(folder RootRef, path string) int {
		t.Helper()
		var id int
		if err := x.pool.QueryRow(x.ctx, `INSERT INTO media_files (media_folder_id, file_path) VALUES ($1, $2) RETURNING id`, folder.ID, path).Scan(&id); err != nil {
			t.Fatalf("create media file: %v", err)
		}
		return id
	}
	subtitle := func(fileID int) int {
		t.Helper()
		var id int
		if err := x.pool.QueryRow(x.ctx, `INSERT INTO downloaded_subtitles (media_file_id, provider, language, format, s3_key) VALUES ($1, 'upload', 'en', 'srt', $2) RETURNING id`, fileID, fmt.Sprintf("k%d", fileID)).Scan(&id); err != nil {
			t.Fatalf("create stored subtitle: %v", err)
		}
		return id
	}
	platformFile := file(x.platformFolder, "/platform/a.mkv")
	ownedFile := file(x.ownedFolder, "/owned/a.mkv")
	for _, c := range []struct {
		name string
		file int
		want bool
	}{{"platform", platformFile, true}, {"organization", ownedFile, false}, {"unknown", 0, false}} {
		got, err := store.MediaFilePlatformOwned(x.ctx, c.file)
		if err != nil || got != c.want {
			t.Errorf("%s file: platform = %v, %v; want %v", c.name, got, err, c.want)
		}
		if c.file == 0 {
			continue
		}
		got, err = store.StoredSubtitlePlatformOwned(x.ctx, subtitle(c.file))
		if err != nil || got != c.want {
			t.Errorf("%s subtitle: platform = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	if got, err := store.StoredSubtitlePlatformOwned(x.ctx, 0); err != nil || got {
		t.Errorf("unknown subtitle: platform = %v, %v; want false", got, err)
	}
}
