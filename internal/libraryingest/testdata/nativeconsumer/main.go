// Synthetic, finite provider for consumer integration tests only.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	publicv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
)

type object struct {
	entry *storagev1.Entry
	data  []byte
}
type server struct {
	publicv1.UnimplementedRuntimeServer
	storagev1.UnimplementedStorageProviderServer
	manifest             *publicv1.PluginManifest
	objects              []object
	mode, notify         string
	pinned               bool
	describeCalls        atomic.Uint32
	audioRevisionChanged atomic.Bool
}

func (s *server) GetManifest(context.Context, *publicv1.GetManifestRequest) (*publicv1.GetManifestResponse, error) {
	return &publicv1.GetManifestResponse{Manifest: s.manifest}, nil
}
func (s *server) Configure(_ context.Context, r *publicv1.ConfigureRequest) (*publicv1.ConfigureResponse, error) {
	if len(r.Config) != 1 || r.Config[0].Key != "source" {
		return nil, status.Error(codes.InvalidArgument, "source required")
	}
	f := r.Config[0].Value.GetFields()
	s.mode = f["mode"].GetStringValue()
	s.notify = f["notify"].GetStringValue()
	if _, err := os.Stat(s.notify + ".offline"); err == nil {
		return nil, status.Error(codes.Unavailable, "owned provider offline")
	}
	s.pinned = s.mode != "false"
	revision := f["revision"].GetStringValue()
	if revision == "" {
		revision = "v1"
	}
	s.objects = fixtures(revision)
	if s.mode == "series" {
		var err error
		if s.objects, err = seriesFixtures(s.notify, revision); err != nil {
			return nil, status.Error(codes.InvalidArgument, "series fixture unavailable")
		}
	}
	if strings.HasPrefix(s.mode, "movies") {
		var err error
		if strings.HasPrefix(s.mode, "movies-folders") {
			s.objects, err = movieFolderFixtures(s.notify, revision)
		} else {
			s.objects, err = movieFixtures(s.notify, revision)
		}
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "movie fixture unavailable")
		}
		s.pinned = s.mode != "movies-no-pin"
		if s.mode == "movies-abandon" {
			// One movie larger than a probe reads, like a remote object.
			s.objects = s.objects[:1]
			s.objects[0].data = bytes.Repeat([]byte{0}, 64<<10)
			s.objects[0].entry.Size = int64(len(s.objects[0].data))
		}
		if s.mode == "movies-invalid" {
			s.objects[0].data = []byte("not a movie container")
			s.objects[0].entry.Size = int64(len(s.objects[0].data))
		}
		if s.mode == "movies-empty" || s.mode == "movies-removed" {
			s.objects = nil
		}
	}
	if strings.HasPrefix(s.mode, "audio") {
		extension := "mp3"
		if s.mode == "audio-m4b" {
			extension = "m4b"
		}
		data, err := os.ReadFile(s.notify + "." + extension)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "audio fixture unavailable")
		}
		s.objects = []object{{entry: &storagev1.Entry{Id: "track", Name: "1." + extension, LogicalPath: "Book/1." + extension, Kind: storagev1.EntryKind_ENTRY_KIND_FILE, Size: int64(len(data)), Revision: revision, AudioFile: &storagev1.AudioFileMetadata{DiscNumber: 1, TrackNumber: 1}}, data: data}}
	}
	if s.mode == "list-metadata-gate" {
		for _, o := range s.objects {
			o.entry.Ebook = &storagev1.EbookMetadata{Title: "Provider Book", Authors: []string{"Fixture Writer"}}
		}
	}
	if s.mode == "roots" {
		epub := s.objects[0].data
		s.objects = nil
		for _, root := range []struct{ id, prefix, title string }{{"bare", "", "Bare Root"}, {"slash", "/", "Slash Root"}, {"double", "//", "Double Root"}} {
			entry := &storagev1.Entry{Id: map[string]string{"bare": "01-bare", "slash": "02-slash", "double": "03-double"}[root.id], Name: "Book.epub", LogicalPath: root.prefix + "Book.epub", Size: int64(len(epub)), Revision: revision, Kind: storagev1.EntryKind_ENTRY_KIND_FILE}
			s.objects = append(s.objects, object{entry, epub})
			opf := []byte(fmt.Sprintf("<package><metadata><title>%s</title><creator>Root Writer</creator></metadata></package>", root.title))
			s.objects = append(s.objects, object{&storagev1.Entry{Id: "04-opf-" + root.id, Name: "Book.opf", LogicalPath: root.prefix + "Book.opf", Size: int64(len(opf)), Revision: revision, Kind: storagev1.EntryKind_ENTRY_KIND_FILE}, opf})
		}
	}
	if s.mode == "multibook" {
		s.objects[len(s.objects)-1].entry.Name = "other.fb2.zip"
		s.objects[len(s.objects)-1].entry.LogicalPath = "Books//../one/other.fb2.zip"
	}
	if s.mode == "unsupported" {
		s.objects = s.objects[len(s.objects)-1:]
	}
	return &publicv1.ConfigureResponse{}, nil
}
func (s *server) Describe(ctx context.Context, _ *storagev1.DescribeRequest) (*storagev1.DescribeResponse, error) {
	if s.mode == "describe-gate" && s.describeCalls.Add(1) > 1 {
		s.signal("describe")
		poll := time.NewTicker(5 * time.Millisecond)
		defer poll.Stop()
		for {
			if _, err := os.Stat(s.notify + ".release"); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			case <-poll.C:
			}
		}
	}
	d := &storagev1.DescribeResponse{Revision: 1, Sources: []*storagev1.Source{{Id: "books", RootEntryId: "root", RevisionPinnedReads: s.pinned}}}
	if s.mode == "series" {
		d.Sources[0].MediaKinds = []string{"series"}
	}
	if s.mode == "manga-catalog" {
		// A manga library also reads a comics source.
		d.Sources[0].MediaKinds = []string{"comics"}
	}
	if strings.HasPrefix(s.mode, "audio") {
		d.Sources[0].DirectoryOnlyListing = s.mode != "audio-no-directory"
		if s.mode != "audio-no-kind" {
			d.Sources[0].MediaKinds = []string{"audiobooks"}
		}
	}
	switch s.mode {
	case "describe-source":
		d.Sources[0].Id = "other"
	case "describe-root":
		d.Sources[0].RootEntryId = "other"
	case "describe-duplicate":
		d.Sources = append(d.Sources, d.Sources[0])
	case "describe-malformed":
		d.Sources = append(d.Sources, &storagev1.Source{Id: "other"})
	}
	return d, nil
}
func (s *server) audit(kind string) {
	if s.notify == "" {
		return
	}
	f, err := os.OpenFile(s.notify+".io", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		_, _ = fmt.Fprintln(f, kind)
		_ = f.Close()
	}
}
func (s *server) signal(kind string) {
	if s.notify != "" {
		_ = os.WriteFile(s.notify, []byte(kind), 0600)
	}
}
func (s *server) List(ctx context.Context, r *storagev1.ListRequest) (*storagev1.ListResponse, error) {
	s.audit("list")
	if s.mode == "catalog" || s.mode == "manga-catalog" {
		return s.listCatalog(r)
	}
	if s.mode == "series" {
		return s.listSeries(r)
	}
	if s.mode == "describe-gate" {
		return nil, status.Error(codes.Unavailable, "unexpected listing after Describe gate")
	}
	if s.mode == "audio-catalog" && r.SourceId == "books" && r.MaxEntries > 0 {
		return s.listAudioCatalog(r)
	}
	if r.SourceId != "books" || r.DirectoryId != "root" || r.MaxEntries <= 0 {
		return nil, status.Error(codes.InvalidArgument, "wrong list scope")
	}
	if s.mode == "listblock" {
		s.signal("list")
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if s.mode == "list-metadata-gate" {
		s.signal("list")
		poll := time.NewTicker(5 * time.Millisecond)
		defer poll.Stop()
		for {
			if _, err := os.Stat(s.notify + ".release"); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return nil, status.FromContextError(ctx.Err()).Err()
			case <-poll.C:
			}
		}
	}
	objects := s.objects
	if s.mode == "movies-folders-filtered" {
		objects = s.filteredMovieFolderListing()
	}
	offset := 0
	if r.Cursor != "" {
		var err error
		offset, err = strconv.Atoi(r.Cursor)
		if err != nil || offset < 0 || offset >= len(objects) {
			return nil, status.Error(codes.InvalidArgument, "cursor")
		}
	}
	end := min(offset+2, len(objects))
	page := &storagev1.ListResponse{Complete: end == len(objects)}
	if s.mode == "audio-token" {
		page.ChangeToken = "must-not-persist"
		if r.ChangesSince != "" {
			return nil, status.Error(codes.InvalidArgument, "audio requested delta")
		}
	}
	if s.mode == "movies-removed" {
		page.RemovedEntryIds = []string{"01-movie", "02-movie"}
	}
	for _, o := range objects[offset:end] {
		page.Entries = append(page.Entries, o.entry)
	}
	if !page.Complete {
		page.NextCursor = strconv.Itoa(end)
	}
	return page, nil
}

// audioCatalogTracks are audio-catalog's books, one track each. A test steers them
// through files beside notify: <book>.rev holds a track's revision,
// <book>.removed removes the book and <book>.missing keeps it listed while
// reads of its track find no bytes. With notify.listed every track lists its
// audio metadata.
func (s *server) audioCatalogTracks() []object {
	_, err := os.Stat(s.notify + ".listed")
	listed := err == nil
	var out []object
	for _, book := range []string{"book-1", "book-2"} {
		if _, err := os.Stat(s.notify + "." + book + ".removed"); err == nil {
			continue
		}
		revision := "v1"
		if b, err := os.ReadFile(s.notify + "." + book + ".rev"); err == nil {
			revision = string(b)
		}
		data := s.objects[0].data
		meta := &storagev1.AudioFileMetadata{DiscNumber: 1, TrackNumber: 1}
		if listed {
			meta.DurationSeconds, meta.Codec, meta.Bitrate, meta.SampleRate, meta.Channels = 2.75, "mp3", 64000, 44100, 1
		}
		out = append(out, object{entry: &storagev1.Entry{Id: book + "/track", Name: "1.mp3", LogicalPath: book + "/1.mp3", Kind: storagev1.EntryKind_ENTRY_KIND_FILE, Size: int64(len(data)), Revision: revision, AudioFile: meta}, data: data})
	}
	return out
}

// listAudioCatalog lists audio-catalog: root holds one directory per book and
// issues change tokens; a listing from a token returns only the books named
// in notify.changed and removes those named in notify.gone. Books are listed
// in full.
func (s *server) listAudioCatalog(r *storagev1.ListRequest) (*storagev1.ListResponse, error) {
	s.audit("list " + r.DirectoryId + " since=" + r.ChangesSince)
	// notify.fail-once makes the next listing fail as an unavailable provider;
	// notify.fail-times holds how many listings in a row fail so.
	if err := os.Remove(s.notify + ".fail-once"); err == nil {
		return nil, status.Error(codes.Unavailable, "provider hiccup")
	}
	if b, err := os.ReadFile(s.notify + ".fail-times"); err == nil {
		if n, _ := strconv.Atoi(strings.TrimSpace(string(b))); n > 0 {
			if err := os.WriteFile(s.notify+".fail-times", []byte(strconv.Itoa(n-1)), 0o600); err != nil {
				return nil, status.Error(codes.Internal, "fixture state")
			}
			return nil, status.Error(codes.Unavailable, "provider outage")
		}
	}
	tracks := s.audioCatalogTracks()
	if r.DirectoryId == "root" {
		page := &storagev1.ListResponse{Complete: true, ChangeToken: "catalog"}
		changed := map[string]bool{}
		if r.ChangesSince != "" {
			if b, err := os.ReadFile(s.notify + ".changed"); err == nil {
				for _, id := range strings.Fields(string(b)) {
					changed[id] = true
				}
			}
			if b, err := os.ReadFile(s.notify + ".gone"); err == nil {
				page.RemovedEntryIds = strings.Fields(string(b))
			}
		}
		for _, t := range tracks {
			book := strings.TrimSuffix(t.entry.Id, "/track")
			if r.ChangesSince == "" || changed[book] {
				page.Entries = append(page.Entries, &storagev1.Entry{Id: book, Name: book, LogicalPath: book, Kind: storagev1.EntryKind_ENTRY_KIND_DIRECTORY, Revision: "dir"})
			}
		}
		return page, nil
	}
	if r.ChangesSince != "" {
		return nil, status.Error(codes.FailedPrecondition, "books are listed in full")
	}
	for _, t := range tracks {
		if t.entry.Id == r.DirectoryId+"/track" {
			return &storagev1.ListResponse{Complete: true, Entries: []*storagev1.Entry{t.entry}}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "unknown directory")
}
func (s *server) find(source, id, rev string) (object, error) {
	if s.mode == "audio-read-revision-change" && s.audioRevisionChanged.Load() {
		return object{}, status.Error(codes.FailedPrecondition, "revision changed")
	}
	if source != "books" {
		return object{}, status.Error(codes.PermissionDenied, "wrong source")
	}
	objects := s.objects
	if s.mode == "audio-catalog" {
		objects = s.audioCatalogTracks()
	}
	for _, o := range objects {
		if o.entry.Id == id {
			if o.entry.Revision != rev {
				return object{}, status.Error(codes.FailedPrecondition, "revision changed")
			}
			return o, nil
		}
	}
	return object{}, status.Error(codes.NotFound, "unknown entry")
}
func (s *server) Stat(_ context.Context, r *storagev1.StatRequest) (*storagev1.StatResponse, error) {
	s.audit("stat " + r.EntryId)
	o, err := s.find(r.SourceId, r.EntryId, r.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	if s.mode == "movies-dataloss" && r.EntryId == "01-movie" {
		return nil, status.Error(codes.DataLoss, "file unhealthy")
	}
	if s.mode == "movies-stat-conflict" || s.mode == "audio-stat-conflict" {
		copy := proto.CloneOf(o.entry)
		copy.Revision = "unlisted-version"
		return &storagev1.StatResponse{Entry: copy}, nil
	}
	return &storagev1.StatResponse{Entry: o.entry}, nil
}
func (s *server) Read(r *storagev1.ReadRequest, out grpc.ServerStreamingServer[storagev1.ReadChunk]) error {
	s.audit("read " + r.EntryId)
	o, err := s.find(r.SourceId, r.EntryId, r.ExpectedRevision)
	if err != nil {
		return err
	}
	if s.mode == "movies-dataloss" && r.EntryId == "01-movie" {
		return status.Error(codes.DataLoss, "file unhealthy")
	}
	if s.mode == "readblock" {
		s.signal("read")
		<-out.Context().Done()
		return status.FromContextError(out.Context().Err()).Err()
	}
	if s.mode == "movies-read-gate" {
		s.signal("read")
		poll := time.NewTicker(5 * time.Millisecond)
		defer poll.Stop()
		for {
			if _, err := os.Stat(s.notify + ".release"); err == nil {
				break
			}
			select {
			case <-out.Context().Done():
				return status.FromContextError(out.Context().Err()).Err()
			case <-poll.C:
			}
		}
	}
	if s.mode == "movies-abandon" && r.Offset > 0 {
		// A remote range still streaming when the probe exits; only the
		// host's cleanup ends it.
		s.signal("read")
		<-out.Context().Done()
		return status.FromContextError(out.Context().Err()).Err()
	}
	if s.mode == "crash" {
		s.signal("crash")
		os.Exit(7)
	}
	if s.mode == "denied" {
		return status.Error(codes.PermissionDenied, "synthetic denied")
	}
	if s.mode == "audio-catalog" {
		if _, err := os.Stat(s.notify + "." + strings.TrimSuffix(r.EntryId, "/track") + ".missing"); err == nil {
			return status.Error(codes.NotFound, "track bytes absent")
		}
	}
	if r.Offset < 0 || r.Length <= 0 || r.Offset+r.Length > int64(len(o.data)) {
		return status.Error(codes.OutOfRange, "range")
	}
	if s.mode == "audio-read-revision-change" {
		// The retained version disappears after admission and the first bytes.
		s.audioRevisionChanged.Store(true)
		if err := out.Send(&storagev1.ReadChunk{Offset: r.Offset, Data: o.data[r.Offset:min(r.Offset+16, r.Offset+r.Length)]}); err != nil {
			return err
		}
		return status.Error(codes.FailedPrecondition, "revision changed during read")
	}
	end := r.Offset + r.Length
	if s.mode == "late" || s.mode == "movies-late" {
		if err = out.Send(&storagev1.ReadChunk{Offset: r.Offset, Data: o.data[r.Offset:end], Eof: true}); err != nil {
			return err
		}
		return status.Error(codes.Unavailable, "late pinned read error")
	}
	for off := r.Offset; off < end; {
		next := min(off+64<<10, end)
		if err = out.Send(&storagev1.ReadChunk{Offset: off, Data: o.data[off:next], Eof: next == end}); err != nil {
			return err
		}
		off = next
	}
	return nil
}
func fixtures(revision string) []object {
	var epub bytes.Buffer
	z := zip.NewWriter(&epub)
	for _, f := range []struct{ name, data string }{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?><container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"OPS/book.opf", `<package><metadata><title>Embedded EPUB</title><creator>Ada Writer</creator><language>en</language><date>2024-01-02</date></metadata></package>`},
	} {
		w, _ := z.Create(f.name)
		_, _ = w.Write([]byte(f.data))
	}
	_ = z.Close()
	pdf := []byte("%PDF-1.7\n1 0 obj\n<< /Title (Native PDF) /Author (Ben Writer) /CreationDate (D:20250102000000Z) >>\nendobj\n")
	xref := len(pdf)
	offset := bytes.Index(pdf, []byte("1 0 obj"))
	pdf = fmt.Appendf(pdf, "xref\n0 2\n0000000000 65535 f \n%010d 00000 n \ntrailer\n<< /Size 2 >>\nstartxref\n%d\n%%%%EOF\n", offset, xref)
	var cover bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{100, 50, uint8(x * 10), 255})
		}
	}
	_ = png.Encode(&cover, img)
	data := []struct {
		id, name, path string
		data           []byte
	}{
		{"01-epub", "book.epub", "Books//../one/book.epub", epub.Bytes()},
		{"02-pdf", "report.pdf", "Books/two/report.pdf", pdf},
		{"03-opf", "book.opf", "Books//../one/book.opf", []byte(`<package><metadata><title>Sidecar EPUB</title><creator>Sidecar Writer</creator><language>nl</language><date>2026-02-03</date></metadata></package>`)},
		{"04-cover", "cover.png", "Books//../one/cover.png", cover.Bytes()},
		{"05-mobi", "other.mobi", "Books/three/other.mobi", []byte("unsupported fixture")},
	}
	var result []object
	for _, f := range data {
		result = append(result, object{&storagev1.Entry{Id: f.id, Name: f.name, LogicalPath: f.path, Size: int64(len(f.data)), Revision: revision, Kind: storagev1.EntryKind_ENTRY_KIND_FILE, ModifiedUnixNano: 1700000000000000000}, f.data})
	}
	return result
}

type extension struct {
	*sdkruntime.GRPCPlugin
	storage storagev1.StorageProviderServer
}

func (e *extension) GRPCServer(b *plugin.GRPCBroker, s *grpc.Server) error {
	if err := e.GRPCPlugin.GRPCServer(b, s); err != nil {
		return err
	}
	storagev1.RegisterStorageProviderServer(s, e.storage)
	return nil
}
func main() {
	path, _ := os.Executable()
	binary, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(binary)
	s := &server{manifest: &publicv1.PluginManifest{PluginId: "bloem.consumer.fixture", Version: "1.0.0", SiloApiVersion: "v1", Checksum: hex.EncodeToString(sum[:]), SupportedPlatforms: []*publicv1.SupportedPlatform{{Os: runtime.GOOS, Arch: runtime.GOARCH}}, GlobalConfigSchema: []*publicv1.ConfigSchema{{Key: "source", JsonSchema: `{"type":"object","properties":{"mode":{"type":"string"},"notify":{"type":"string"},"revision":{"type":"string"}},"additionalProperties":false}`}}}}
	sdkruntime.Serve(sdkruntime.ServeConfig{Plugins: plugin.PluginSet{sdkruntime.PluginSetName: &extension{GRPCPlugin: &sdkruntime.GRPCPlugin{Servers: sdkruntime.CapabilityServers{Runtime: s}}, storage: s}}})
}
