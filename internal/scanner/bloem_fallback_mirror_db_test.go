package scanner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// mirrorTestProbe is a fake ffprobe that describes every file as a 4K HEVC
// episode with two audio tracks, a subtitle track and two chapters, and logs
// the file of each run.
type mirrorTestProbe struct{ path, log string }

func writeMirrorTestProbe(t *testing.T) mirrorTestProbe {
	t.Helper()
	dir := t.TempDir()
	probe := mirrorTestProbe{path: filepath.Join(dir, "ffprobe"), log: filepath.Join(dir, "runs.log")}
	const out = `{"format":{"format_name":"matroska,webm","duration":"2712.480000","bit_rate":"18000000"},` +
		`"streams":[` +
		`{"index":0,"codec_type":"video","codec_name":"hevc","profile":"Main 10","width":3840,"height":2160,"pix_fmt":"yuv420p10le","color_range":"tv","color_transfer":"smpte2084","color_primaries":"bt2020","r_frame_rate":"24000/1001"},` +
		`{"index":1,"codec_type":"audio","codec_name":"eac3","channels":6,"channel_layout":"5.1(side)","sample_rate":"48000","tags":{"language":"eng"}},` +
		`{"index":2,"codec_type":"audio","codec_name":"aac","channels":2,"sample_rate":"48000","tags":{"language":"jpn"}},` +
		`{"index":3,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng","title":"Full"}}],` +
		`"chapters":[` +
		`{"id":0,"start_time":"0.000000","end_time":"90.000000","tags":{"title":"Opening"}},` +
		`{"id":1,"start_time":"90.000000","end_time":"2712.480000","tags":{"title":"Episode"}}]}`
	writeFakeTool(t, probe.path, `#!/bin/sh
for arg; do file=$arg; done
echo "$file" >> '`+probe.log+`'
echo '`+out+`'
`)
	return probe
}

// runsUnder counts the probe's runs on files under any of dirs.
func (p mirrorTestProbe) runsUnder(t *testing.T, dirs ...string) int {
	t.Helper()
	log, err := os.ReadFile(p.log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(log), "\n") {
		for _, dir := range dirs {
			if strings.HasPrefix(line, dir+string(filepath.Separator)) {
				n++
				break
			}
		}
	}
	return n
}

// installMirrorRoot registers root as library libraryID's fallback root whose
// files mirror the files under prefix, for the test.
func installMirrorRoot(t *testing.T, libraryID int, root, prefix string) {
	t.Helper()
	t.Cleanup(func() {
		fallbackroots.SetDefault(nil)
		fallbackroots.SetDefaultAvailability(nil)
	})
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: libraryID, Path: root, MirrorsPrefix: prefix}}))
	fallbackroots.SetDefaultAvailability(nil)
}

// mirrorLayout is a series library with a Ceph root holding one two-episode
// file, a harvest root, and a backend folder the harvest links point into.
type mirrorLayout struct {
	pool                   *pgxpool.Pool
	folder                 *models.MediaFolder
	ceph, harvest, backend string
	series, e1, e2         string
	rel, keep              string
}

func newMirrorLayout(t *testing.T, pool *pgxpool.Pool) *mirrorLayout {
	t.Helper()
	tag := strconv.FormatInt(time.Now().UnixNano(), 10)
	l := &mirrorLayout{
		pool:    pool,
		ceph:    t.TempDir(),
		harvest: filepath.Join(t.TempDir(), "harvest-tv"),
		backend: t.TempDir(),
		series:  "mirror-series-" + tag,
		e1:      "mirror-episode-1-" + tag,
		e2:      "mirror-episode-2-" + tag,
		rel:     filepath.Join("Mirror Show (2001)", "Season 01", "Mirror Show (2001) - S01E01-E02.mkv"),
		keep:    filepath.Join("Keep Show (2005)", "Season 01", "Keep Show (2005) - S01E01.mkv"),
	}
	folderID := seedDeadRootTestFolder(t, pool, "series", "fallback-mirror-"+tag)
	l.folder = &models.MediaFolder{ID: folderID, Type: "series", Paths: []string{l.ceph}}
	return l
}

// seedSeries adds the series and its two episodes to the library, as the
// matcher would have.
func (l *mirrorLayout) seedSeries(t *testing.T) {
	t.Helper()
	ctx, pool, folderID := context.Background(), l.pool, l.folder.ID
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM media_files WHERE media_folder_id = $1`, folderID)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = $1`, l.series)
	})
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO media_items (content_id, type, title, status) VALUES ($1, 'series', 'Mirror Show', 'matched')`, []any{l.series}},
		{`INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ($1, $2)`, []any{l.series, folderID}},
		{`INSERT INTO episodes (content_id, series_id, season_number, episode_number, title, still_path) VALUES ($1, $2, 1, 1, 'One', '')`, []any{l.e1, l.series}},
		{`INSERT INTO episodes (content_id, series_id, season_number, episode_number, title, still_path) VALUES ($1, $2, 1, 2, 'Two', '')`, []any{l.e2, l.series}},
		{`INSERT INTO episode_libraries (episode_id, media_folder_id) VALUES ($1, $2)`, []any{l.e1, folderID}},
		{`INSERT INTO episode_libraries (episode_id, media_folder_id) VALUES ($1, $2)`, []any{l.e2, folderID}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed %s: %v", q.sql, err)
		}
	}
}

// link makes the harvest copy of rel: a link into the backend to a file of
// size bytes.
func (l *mirrorLayout) link(t *testing.T, rel string, size int) string {
	t.Helper()
	target := filepath.Join(l.backend, fmt.Sprintf("%d.mkv", time.Now().UnixNano()))
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*7 + 3)
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(l.harvest, rel)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// relink loads the harvest copy of rel again: a fresh link of size bytes.
func (l *mirrorLayout) relink(t *testing.T, rel string, size int) string {
	t.Helper()
	if err := os.Remove(filepath.Join(l.harvest, rel)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return l.link(t, rel, size)
}

func (l *mirrorLayout) file(t *testing.T, path string) *models.MediaFile {
	t.Helper()
	f, err := NewFileRepository(l.pool).GetByPath(context.Background(), path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return f
}

// scanPrimary writes the primary on the Ceph root and scans it, then links
// it as the matcher would to the series and its first episode, with an
// edition an import named. It also writes keep, a second Ceph file, so the
// Ceph root never scans empty. It returns the primary's row.
func (l *mirrorLayout) scanPrimary(t *testing.T, s *Scanner, probe mirrorTestProbe) *models.MediaFile {
	t.Helper()
	return l.scanPrimaryIn(t, s, probe, l.folder)
}

// scanPrimaryIn is scanPrimary with the Ceph root a path of library folder.
// The primary also gets audio details, as an audio probe would record them,
// so that copying them is checked against a real value.
func (l *mirrorLayout) scanPrimaryIn(t *testing.T, s *Scanner, probe mirrorTestProbe, folder *models.MediaFolder) *models.MediaFile {
	t.Helper()
	ctx := t.Context()
	primaryPath := filepath.Join(l.ceph, l.rel)
	writeRelinkTestMedia(t, primaryPath, 1)
	writeRelinkTestMedia(t, filepath.Join(l.ceph, l.keep), 2)
	if _, err := s.ScanFolder(ctx, folder); err != nil {
		t.Fatalf("scan of the primary: %v", err)
	}
	if probe.runsUnder(t, l.ceph) == 0 {
		t.Fatal("the primary was not probed")
	}
	l.seedSeries(t)
	if _, err := l.pool.Exec(ctx, `
		UPDATE media_files SET content_id = $1, episode_id = $2,
			edition_raw = 'Extended', edition_key = 'extended', edition_source = 'import', edition_confidence = 1,
			audio_details = '{"version":1,"format":"Matroska / WebM","bit_rate":640000,"time_base":"1/48000","channel_layout":"5.1"}'
		WHERE file_path = $3`, l.series, l.e1, primaryPath); err != nil {
		t.Fatal(err)
	}
	primary := l.file(t, primaryPath)
	if primary.AudioDetails == nil || primary.AudioDetails.BitRate != 640000 {
		t.Fatalf("primary audio_details = %+v, want the seeded details", primary.AudioDetails)
	}
	if primary.MultiEpisodeStart != 1 || primary.MultiEpisodeEnd != 2 || len(primary.Chapters) != 2 || len(primary.AudioTracks) != 2 {
		t.Fatalf("primary = episodes %d-%d, %d chapters, %d audio tracks; the test needs a probed two-episode file",
			primary.MultiEpisodeStart, primary.MultiEpisodeEnd, len(primary.Chapters), len(primary.AudioTracks))
	}
	return primary
}

// A new harvest copy whose primary is cataloged joins the primary's item,
// episodes, edition and parts, and takes the primary's media info, without a
// probe or a read of the copy: its size is the link target's. The next scan
// leaves it alone, and the hiding rule treats it as the primary's copy.
func TestMirroredCopyJoinsPrimaryItemWithoutProbeDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	primary := l.scanPrimary(t, s, probe)
	primaryPath := primary.FilePath

	// The same release, its size within the tolerance of the primary's.
	copyPath := l.link(t, l.rel, int(primary.FileSize)+1000)
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan of the copy: %v", err)
	}
	if n := probe.runsUnder(t, l.harvest, l.backend); n != 0 {
		t.Errorf("the mirrored copy was probed %d times, want 0", n)
	}

	cp := l.file(t, copyPath)
	checkMirroredJoin(t, l, cp, primary)
	checkMirroredMediaInfo(t, l, cp, primary, copyPath)

	// The copy serves the second episode as the primary does.
	var serving int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM episode_serving_files($1, $2) WHERE file_path = $3`, l.e2, l.folder.ID, copyPath).Scan(&serving); err != nil {
		t.Fatal(err)
	}
	if serving != 1 {
		t.Errorf("episode 2 is served by the copy %d times, want 1", serving)
	}
	// While the primary is healthy, the copy is hidden.
	if kept := catalog.HideFallbackVersions([]*models.MediaFile{primary, cp}); len(kept) != 1 || kept[0].FilePath != primaryPath {
		t.Errorf("HideFallbackVersions kept %d files, want only the primary", len(kept))
	}

	// The next scan finds nothing to repair: no probe, no change.
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if n := probe.runsUnder(t, l.harvest, l.backend); n != 0 {
		t.Fatalf("the rescan probed the mirrored copy %d times, want 0", n)
	}
	if again := l.file(t, copyPath); !again.UpdatedAt.Equal(cp.UpdatedAt) {
		t.Errorf("the rescan rewrote the copy (updated_at %v -> %v)", cp.UpdatedAt, again.UpdatedAt)
	}
}

// checkMirroredJoin checks that the copy joined the primary's item,
// episodes, edition and parts.
func checkMirroredJoin(t *testing.T, l *mirrorLayout, cp, primary *models.MediaFile) {
	t.Helper()
	if cp.ContentID != l.series || cp.EpisodeID != l.e1 || cp.SeasonNumber != 1 || cp.EpisodeNumber != 1 ||
		cp.MultiEpisodeStart != 1 || cp.MultiEpisodeEnd != 2 {
		t.Errorf("copy = content %q episode %q S%dE%d range %d-%d; want the primary's %q %q S1E1 range 1-2",
			cp.ContentID, cp.EpisodeID, cp.SeasonNumber, cp.EpisodeNumber, cp.MultiEpisodeStart, cp.MultiEpisodeEnd, l.series, l.e1)
	}
	if cp.EditionKey != primary.EditionKey || cp.EditionRaw != primary.EditionRaw || cp.EditionSource != primary.EditionSource ||
		cp.PresentationKind != primary.PresentationKind || cp.PresentationGroupKey != primary.PresentationGroupKey ||
		cp.PresentationPartIndex != primary.PresentationPartIndex || cp.PresentationPartTotal != primary.PresentationPartTotal {
		t.Errorf("copy edition/parts = %q %q %q %q %q %d/%d; want the primary's %q %q %q %q %q %d/%d",
			cp.EditionKey, cp.EditionRaw, cp.EditionSource, cp.PresentationKind, cp.PresentationGroupKey, cp.PresentationPartIndex, cp.PresentationPartTotal,
			primary.EditionKey, primary.EditionRaw, primary.EditionSource, primary.PresentationKind, primary.PresentationGroupKey, primary.PresentationPartIndex, primary.PresentationPartTotal)
	}
}

// checkMirroredMediaInfo checks that the copy took the primary's media info,
// its own size, a bit rate from its own size, and was never read.
func checkMirroredMediaInfo(t *testing.T, l *mirrorLayout, cp, primary *models.MediaFile, copyPath string) {
	t.Helper()
	for name, pair := range map[string][2]any{
		"codec_video":      {cp.CodecVideo, primary.CodecVideo},
		"codec_audio":      {cp.CodecAudio, primary.CodecAudio},
		"resolution":       {cp.Resolution, primary.Resolution},
		"audio_channels":   {cp.AudioChannels, primary.AudioChannels},
		"hdr":              {cp.HDR, primary.HDR},
		"container":        {cp.Container, primary.Container},
		"duration":         {cp.Duration, primary.Duration},
		"precise_duration": {cp.PreciseDuration, primary.PreciseDuration},
		"audio_details":    {cp.AudioDetails, primary.AudioDetails},
		"video_tracks":     {cp.VideoTracks, primary.VideoTracks},
		"audio_tracks":     {cp.AudioTracks, primary.AudioTracks},
		"subtitle_tracks":  {cp.SubtitleTracks, primary.SubtitleTracks},
		"chapters":         {cp.Chapters, primary.Chapters},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("copy %s = %v, want the primary's %v", name, pair[0], pair[1])
		}
	}
	if cp.AudioDetails == nil || cp.AudioDetails.BitRate != 640000 || cp.AudioDetails.ChannelLayout != "5.1" {
		t.Errorf("copy audio_details = %+v, want the primary's (640000 bit/s, 5.1)", cp.AudioDetails)
	}
	target, err := os.Stat(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if cp.FileSize != target.Size() || cp.FileSize == primary.FileSize {
		t.Errorf("copy file_size = %d, want its link target's %d (the primary's is %d)", cp.FileSize, target.Size(), primary.FileSize)
	}
	if want := int(float64(primary.Bitrate) * float64(target.Size()) / float64(primary.FileSize)); cp.Bitrate != want || cp.Bitrate == primary.Bitrate {
		t.Errorf("copy bitrate = %d kbps, want %d from its own size", cp.Bitrate, want)
	}
	if cp.ProbeSource != "mirror" || cp.ProbeUpdatedAt == nil || cp.ProbeFailedAt != nil || cp.FileHash != "" {
		t.Errorf("copy probe_source %q, probe_updated_at %v, probe_failed_at %v, file_hash %q; want mirror, set, nil, none read",
			cp.ProbeSource, cp.ProbeUpdatedAt, cp.ProbeFailedAt, cp.FileHash)
	}
	if !strings.HasPrefix(cp.ObservedRootPath, l.harvest+string(filepath.Separator)) {
		t.Errorf("copy observed_root_path = %q, want its own folder under the harvest root", cp.ObservedRootPath)
	}
}

// A harvest copy whose primary is not cataloged, or is cataloged but was
// never probed, is scanned as Silo scans any new file: probed, and left for
// the matcher.
func TestMirroredCopyWithoutPrimaryIsProbedNormallyDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)

	copyPath := l.link(t, l.rel, 300<<10)
	// A primary row the scan has not probed yet (an import wrote it).
	unprobedRel := filepath.Join("Unprobed Show (2003)", "Season 01", "Unprobed Show (2003) - S01E01.mkv")
	if _, err := pool.Exec(ctx, `INSERT INTO media_files (media_folder_id, file_path, file_size) VALUES ($1, $2, 1)`,
		l.folder.ID, filepath.Join(l.ceph, unprobedRel)); err != nil {
		t.Fatal(err)
	}
	unprobedCopy := l.link(t, unprobedRel, 200<<10)
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	writeRelinkTestMedia(t, filepath.Join(l.ceph, "Other Show (2002)", "Season 01", "Other Show (2002) - S01E01.mkv"), 2)
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, path := range []string{copyPath, unprobedCopy} {
		if n := probe.runsUnder(t, filepath.Dir(path)); n == 0 {
			t.Errorf("%s was not probed", path)
		}
		cp := l.file(t, path)
		if cp.ProbeSource != probeSourceLocal || cp.ContentID != "" || cp.EpisodeID != "" || cp.FileHash == "" || len(cp.Chapters) != 2 {
			t.Errorf("%s = probe_source %q, content %q, episode %q, file_hash %q, %d chapters; want a local probe, no match yet, an OSHash",
				path, cp.ProbeSource, cp.ContentID, cp.EpisodeID, cp.FileHash, len(cp.Chapters))
		}
	}
}

// A copy under a mirroring root is the primary's release only within 1% of
// its size. Against a 262144-byte primary, a copy 2600 bytes larger (0.99%)
// joins, and one 2700 bytes larger (1.03%) is another release: it is probed
// and left for the matcher, never given the primary's media info. The sizes
// are literal, so a different tolerance fails the test.
func TestMirroredCopySizeToleranceIsOnePercentDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	primary := l.scanPrimary(t, s, probe)
	if keep := l.file(t, filepath.Join(l.ceph, l.keep)); primary.FileSize != 262144 || keep.FileSize != 262144 {
		t.Fatalf("primaries are %d and %d bytes; the test's sizes assume 262144", primary.FileSize, keep.FileSize)
	}

	within := l.link(t, l.rel, 262144+2600)
	beyond := l.link(t, l.keep, 262144+2700)
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan: %v", err)
	}

	if n := probe.runsUnder(t, filepath.Dir(within)); n != 0 {
		t.Errorf("the copy within 1%% was probed %d times, want 0", n)
	}
	if cp := l.file(t, within); cp.ProbeSource != probeSourceMirror || cp.ContentID != l.series || cp.EpisodeID != l.e1 {
		t.Errorf("copy within 1%% = probe_source %q, content %q, episode %q; want mirror, joined to %q %q",
			cp.ProbeSource, cp.ContentID, cp.EpisodeID, l.series, l.e1)
	}
	if n := probe.runsUnder(t, filepath.Dir(beyond)); n == 0 {
		t.Error("the copy beyond 1% was not probed")
	}
	if cp := l.file(t, beyond); cp.ProbeSource != probeSourceLocal || cp.FileHash == "" {
		t.Errorf("copy beyond 1%% = probe_source %q, file_hash %q; want a local probe and an OSHash", cp.ProbeSource, cp.FileHash)
	}
}

// expectProbedUnmatched checks that the copy at path went through Silo's own
// path: probed, hashed, and not joined to any item by the mirror path.
func expectProbedUnmatched(t *testing.T, l *mirrorLayout, probe mirrorTestProbe, path string) {
	t.Helper()
	if n := probe.runsUnder(t, filepath.Dir(path)); n == 0 {
		t.Errorf("%s was not probed", path)
	}
	cp := l.file(t, path)
	if cp.ProbeSource != probeSourceLocal || cp.ContentID != "" || cp.EpisodeID != "" || cp.ExtraID != "" || cp.FileHash == "" {
		t.Errorf("%s = probe_source %q, content %q, episode %q, extra %q, file_hash %q; want a local probe, unmatched, an OSHash",
			path, cp.ProbeSource, cp.ContentID, cp.EpisodeID, cp.ExtraID, cp.FileHash)
	}
}

// One mirrors_prefix (the Ceph mount) serves every library's harvest root,
// so a copy filed under the wrong library's root maps to a primary of
// another library. It is never joined to that library's item: it is probed
// and left for the matcher.
func TestMirroredCopyOfAnotherLibrarysPrimaryIsProbedNormallyDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	otherID := seedDeadRootTestFolder(t, pool, "series", fmt.Sprintf("fallback-mirror-other-%d", time.Now().UnixNano()))
	other := &models.MediaFolder{ID: otherID, Type: "series", Paths: []string{l.ceph}}
	primary := l.scanPrimaryIn(t, s, probe, other)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_files WHERE media_folder_id = $1`, otherID)
	})
	if primary.MediaFolderID != otherID || primary.ContentID != l.series {
		t.Fatalf("primary is in library %d with content %q; want library %d, %q", primary.MediaFolderID, primary.ContentID, otherID, l.series)
	}

	copyPath := l.link(t, l.rel, int(primary.FileSize))
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.harvest}
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan: %v", err)
	}
	expectProbedUnmatched(t, l, probe, copyPath)
}

// A copy whose primary is an extra (a trailer or featurette of the item) is
// never made a version of the item by the mirror path: it is probed and left
// for the matcher.
func TestMirroredCopyOfAnExtraIsProbedNormallyDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	primary := l.scanPrimary(t, s, probe)
	extra := l.series + "-extra"
	if _, err := pool.Exec(ctx, `INSERT INTO media_extras (content_id, parent_id, kind, title) VALUES ($1, $2, 'featurette', 'Behind the Scenes')`,
		extra, l.series); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE media_files SET extra_id = $1, content_id = NULL, episode_id = NULL WHERE id = $2`, extra, primary.ID); err != nil {
		t.Fatal(err)
	}

	copyPath := l.link(t, l.rel, int(primary.FileSize))
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	// The scan a new root gets (fallback_root_added): its subtree only, so
	// the library scan's extras pass does not touch the primary.
	if _, err := s.ScanSubtree(ctx, l.folder, l.harvest); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if p := l.file(t, primary.FilePath); p.ExtraID != extra {
		t.Fatalf("the scan changed the primary's extra_id to %q; the test needs it to stay an extra", p.ExtraID)
	}
	expectProbedUnmatched(t, l, probe, copyPath)
}

// A primary marked missing still describes the release its copy is: a new
// copy joins it and takes its media info without a probe.
func TestMirroredCopyJoinsAPrimaryMarkedMissingDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	primary := l.scanPrimary(t, s, probe)
	if err := os.Remove(primary.FilePath); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan after the primary left: %v", err)
	}
	if p := l.file(t, primary.FilePath); p.MissingSince == nil {
		t.Fatal("the primary is not marked missing")
	}

	copyPath := l.link(t, l.rel, int(primary.FileSize))
	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	if _, err := s.ScanFolder(ctx, l.folder); err != nil {
		t.Fatalf("scan of the copy: %v", err)
	}
	if n := probe.runsUnder(t, filepath.Dir(copyPath)); n != 0 {
		t.Errorf("the copy was probed %d times, want 0", n)
	}
	cp := l.file(t, copyPath)
	if cp.ProbeSource != probeSourceMirror || cp.ContentID != l.series || cp.EpisodeID != l.e1 || cp.Duration != primary.Duration {
		t.Errorf("copy = probe_source %q, content %q, episode %q, duration %d; want mirror, joined to %q %q, duration %d",
			cp.ProbeSource, cp.ContentID, cp.EpisodeID, cp.Duration, l.series, l.e1, primary.Duration)
	}
}

// A mirrored copy whose row was marked missing (its link was unloaded) and
// comes back (loaded again) rejoins its primary and takes its media info
// without a probe, keeping its row. Once the primary's row is gone, a copy
// that comes back is probed as Silo probes it.
func TestReactivatedMirroredCopyRejoinsWithoutProbeDB(t *testing.T) {
	pool := newScannerTestPool(t)
	ctx := t.Context()
	probe := writeMirrorTestProbe(t)
	l := newMirrorLayout(t, pool)
	s := NewScanner(NewFileRepository(pool), probe.path, nil, 2, false, time.Hour)
	primary := l.scanPrimary(t, s, probe)
	keep := l.file(t, filepath.Join(l.ceph, l.keep))

	installMirrorRoot(t, l.folder.ID, l.harvest, l.ceph)
	l.folder.Paths = []string{l.ceph, l.harvest}
	// A second copy keeps the harvest root from scanning empty.
	l.link(t, l.keep, int(keep.FileSize))
	copyPath := l.link(t, l.rel, int(primary.FileSize))
	copyDir := filepath.Dir(copyPath)
	scan := func(step string) {
		t.Helper()
		if _, err := s.ScanFolder(ctx, l.folder); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	unload := func(step string) {
		t.Helper()
		if err := os.Remove(copyPath); err != nil {
			t.Fatal(err)
		}
		scan(step)
		if cp := l.file(t, copyPath); cp.MissingSince == nil {
			t.Fatalf("%s: the unloaded copy is not marked missing", step)
		}
	}
	scan("activation")
	first := l.file(t, copyPath)
	if first.ProbeSource != probeSourceMirror {
		t.Fatalf("activation: probe_source %q, want mirror", first.ProbeSource)
	}

	unload("rollback")
	l.relink(t, l.rel, int(primary.FileSize))
	scan("reactivation")
	if n := probe.runsUnder(t, copyDir); n != 0 {
		t.Errorf("the reactivated copy was probed %d times, want 0", n)
	}
	cp := l.file(t, copyPath)
	if cp.ID != first.ID || cp.MissingSince != nil || cp.ContentID != l.series || cp.EpisodeID != l.e1 ||
		cp.ProbeSource != probeSourceMirror || cp.FileHash != "" || len(cp.Chapters) != 2 {
		t.Errorf("reactivated copy = id %d (was %d), missing %v, content %q, episode %q, probe_source %q, file_hash %q, %d chapters; "+
			"want the same row present, joined to %q %q, mirrored, unread",
			cp.ID, first.ID, cp.MissingSince, cp.ContentID, cp.EpisodeID, cp.ProbeSource, cp.FileHash, len(cp.Chapters), l.series, l.e1)
	}

	// The primary leaves the catalog; a copy that comes back then is probed.
	unload("second rollback")
	if err := os.Remove(primary.FilePath); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE file_path = $1`, primary.FilePath); err != nil {
		t.Fatal(err)
	}
	l.relink(t, l.rel, int(primary.FileSize))
	scan("reactivation without a primary")
	if n := probe.runsUnder(t, copyDir); n == 0 {
		t.Error("a copy that came back without a primary was not probed")
	}
	if cp := l.file(t, copyPath); cp.MissingSince != nil || cp.ProbeSource != probeSourceLocal {
		t.Errorf("copy without a primary = missing %v, probe_source %q; want present, a local probe", cp.MissingSince, cp.ProbeSource)
	}
}
