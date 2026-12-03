package storagetrouble

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)} }

func TestNoTroubleNoProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var probes atomic.Int32
		tr := New(Options{
			Interval: 20 * time.Second,
			Probe: func(context.Context, string) rootcheck.Result {
				probes.Add(1)
				return rootcheck.Result{Reachable: true}
			},
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { tr.Run(ctx); close(done) }()
		<-time.After(3*20*time.Second + time.Second)
		synctest.Wait()
		cancel()
		<-done
		if got := probes.Load(); got != 0 {
			t.Fatalf("probes = %d, want 0", got)
		}
	})
}

func TestMarkedFolderProbedUntilHealthy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var probes atomic.Int32
		var mu sync.Mutex
		var recovered []Folder
		var changes []bool
		tr := New(Options{
			Interval: 20 * time.Second,
			Probe: func(context.Context, string) rootcheck.Result {
				if probes.Add(1) == 1 {
					return rootcheck.Result{ErrorCode: rootcheck.ErrCodeNotFound}
				}
				return rootcheck.Result{Reachable: true}
			},
			OnRecovered: func(e Entry) {
				mu.Lock()
				recovered = append(recovered, Folder{LibraryID: e.LibraryID, Root: e.Root})
				mu.Unlock()
			},
			OnChange: func(_ Entry, in bool) { mu.Lock(); changes = append(changes, in); mu.Unlock() },
		})
		f := Folder{LibraryID: 7, Root: "/m/tv"}
		tr.MarkFolder(f, "playback")
		tr.MarkFolder(f, "playback") // idempotent

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { tr.Run(ctx); close(done) }()
		<-time.After(20*time.Second + time.Second)
		synctest.Wait()
		if _, ok := tr.FolderInTrouble("/m/tv/a.mkv"); !ok {
			t.Fatal("expected still in trouble after first failing probe")
		}
		<-time.After(20 * time.Second)
		synctest.Wait()
		// Further rounds must not probe.
		<-time.After(60 * time.Second)
		synctest.Wait()
		cancel()
		<-done

		if got := probes.Load(); got != 2 {
			t.Fatalf("probes = %d, want 2", got)
		}
		if _, ok := tr.FolderInTrouble("/m/tv/a.mkv"); ok {
			t.Fatal("expected cleared")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(recovered) != 1 || recovered[0] != f {
			t.Fatalf("recovered = %v, want [%v]", recovered, f)
		}
		if len(changes) != 2 || !changes[0] || changes[1] {
			t.Fatalf("changes = %v, want [true false]", changes)
		}
	})
}

func TestEmptyRootStaysInTrouble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var probes atomic.Int32
		var recovered atomic.Int32
		tr := New(Options{
			Interval: 20 * time.Second,
			Probe: func(context.Context, string) rootcheck.Result {
				probes.Add(1)
				return rootcheck.Result{Reachable: true, Empty: true}
			},
			OnRecovered: func(Entry) { recovered.Add(1) },
		})
		tr.MarkFolder(Folder{LibraryID: 1, Root: "/m/tv"}, "playback")
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { tr.Run(ctx); close(done) }()
		<-time.After(2*20*time.Second + time.Second)
		synctest.Wait()
		cancel()
		<-done
		if probes.Load() != 2 {
			t.Fatalf("probes = %d, want 2", probes.Load())
		}
		if _, ok := tr.FolderInTrouble("/m/tv"); !ok {
			t.Fatal("empty root must stay in trouble")
		}
		if recovered.Load() != 0 {
			t.Fatal("OnRecovered must not be called")
		}
		snap := tr.Snapshot()
		if len(snap) != 1 || snap[0].LastCheck.IsZero() {
			t.Fatalf("snapshot = %+v, want one entry with LastCheck set", snap)
		}
	})
}

func TestFolderInTroublePrefixIsSeparatorSafe(t *testing.T) {
	tr := New(Options{})
	tr.MarkFolder(Folder{LibraryID: 1, Root: "/m/tv"}, "x")
	cases := map[string]bool{
		"/m/tv":        true,
		"/m/tv/a.mkv":  true,
		"/m/tv2/a.mkv": false,
		"/m/t":         false,
		"/m":           false,
	}
	for p, want := range cases {
		if _, got := tr.FolderInTrouble(p); got != want {
			t.Errorf("FolderInTrouble(%q) = %v, want %v", p, got, want)
		}
	}
	tr2 := New(Options{})
	tr2.MarkFolder(Folder{LibraryID: 1, Root: "/m/tv/"}, "x")
	if _, ok := tr2.FolderInTrouble("/m/tv/a.mkv"); !ok {
		t.Error("trailing slash root should match descendants")
	}
	if _, ok := tr2.FolderInTrouble("/m/tv2/a.mkv"); ok {
		t.Error("trailing slash root must stay separator-safe")
	}
}

func TestFileTroubleNeedsTwoFailuresWithinWindow(t *testing.T) {
	clk := newClock()
	tr := New(Options{Now: clk.Now})

	tr.RecordFileFailure(1, "/m/a.mkv")
	if tr.FileInTrouble(1) {
		t.Fatal("1 failure must not trouble the file")
	}
	clk.Advance(time.Minute)
	tr.RecordFileFailure(1, "/m/a.mkv")
	if !tr.FileInTrouble(1) {
		t.Fatal("2 failures within 2 min must trouble the file")
	}
	clk.Advance(9 * time.Minute) // 9 min after the 2nd failure
	if !tr.FileInTrouble(1) {
		t.Fatal("still in trouble at 9 min")
	}
	clk.Advance(time.Minute) // 10 min after the 2nd failure
	if tr.FileInTrouble(1) {
		t.Fatal("should have expired after 10 min")
	}

	tr.RecordFileFailure(2, "/m/b.mkv")
	clk.Advance(3 * time.Minute)
	tr.RecordFileFailure(2, "/m/b.mkv")
	if tr.FileInTrouble(2) {
		t.Fatal("2 failures 3 min apart must not trouble the file")
	}
}

func TestNilDefaultIsSafe(t *testing.T) {
	SetDefault(nil)
	if InTrouble(1, "/m/tv/a.mkv") {
		t.Fatal("InTrouble must be false with no default")
	}
	tr := New(Options{})
	tr.MarkFolder(Folder{LibraryID: 1, Root: "/m/tv"}, "x")
	SetDefault(tr)
	t.Cleanup(func() { SetDefault(nil) })
	if !InTrouble(1, "/m/tv/a.mkv") {
		t.Fatal("InTrouble should see the default tracker's folder")
	}
	if InTrouble(1, "/other/a.mkv") {
		t.Fatal("unrelated path must not be in trouble")
	}
}

// TroubledFiles lists exactly the files FileInTrouble answers true for, so
// SQL readers can mirror the file-level check.
func TestTroubledFilesListsFilesInTrouble(t *testing.T) {
	clk := newClock()
	tr := New(Options{Now: clk.Now})
	if got := tr.TroubledFiles(); len(got) != 0 {
		t.Fatalf("TroubledFiles = %v, want none", got)
	}
	tr.RecordFileFailure(7, "/m/a.mkv")
	tr.RecordFileFailure(3, "/m/b.mkv")
	tr.RecordFileFailure(7, "/m/a.mkv")
	tr.RecordFileFailure(3, "/m/b.mkv")
	tr.RecordFileFailure(5, "/m/c.mkv") // one failure: not in trouble
	if got := tr.TroubledFiles(); len(got) != 2 || got[0] != 3 || got[1] != 7 {
		t.Fatalf("TroubledFiles = %v, want [3 7]", got)
	}
	clk.Advance(11 * time.Minute)
	if got := tr.TroubledFiles(); len(got) != 0 {
		t.Fatalf("TroubledFiles after expiry = %v, want none", got)
	}
}

// The filesystem root, an empty root and a relative one would put every
// path in trouble: they are never marked.
func TestMarkFolderRefusesRootsCoveringEverything(t *testing.T) {
	tr := New(Options{})
	for _, root := range []string{"/", "//", "", "media/tv"} {
		tr.MarkFolder(Folder{LibraryID: 1, Root: root}, "x")
	}
	if got := tr.Snapshot(); len(got) != 0 {
		t.Fatalf("Snapshot = %+v, want nothing marked", got)
	}
	if _, ok := tr.FolderInTrouble("/m/tv/a.mkv"); ok {
		t.Fatal("a refused root put a path in trouble")
	}
}

func TestFolderInTroubleAmongFiltersLibraries(t *testing.T) {
	tr := New(Options{})
	tr.MarkFolder(Folder{LibraryID: 3, Root: "/m"}, "x")
	tr.MarkFolder(Folder{LibraryID: 1, Root: "/m/tv"}, "x")
	only := func(id int) func(int) bool { return func(l int) bool { return l == id } }
	if !tr.FolderInTroubleAmong("/m/tv/a.mkv", only(1)) || !tr.FolderInTroubleAmong("/m/tv/a.mkv", only(3)) {
		t.Fatal("both libraries' folders cover /m/tv/a.mkv")
	}
	if tr.FolderInTroubleAmong("/m/films/a.mkv", only(1)) {
		t.Fatal("library 1's folder does not cover /m/films/a.mkv")
	}
	if !tr.FolderInTroubleAmong("/m/films/a.mkv", only(3)) {
		t.Fatal("library 3's folder covers /m/films/a.mkv")
	}
}
