package fallbackroots

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseRejectsRelativeAndDuplicates(t *testing.T) {
	bad := map[string]string{
		"relative":              `[{"library_id":1,"path":"media/fallback"}]`,
		"empty path":            `[{"library_id":1,"path":""}]`,
		"filesystem root":       `[{"library_id":1,"path":"/"}]`,
		"duplicate":             `[{"library_id":1,"path":"/fb/movies"},{"library_id":2,"path":"/fb/movies"}]`,
		"duplicate once clean":  `[{"library_id":1,"path":"/fb/movies"},{"library_id":1,"path":"/fb/movies/"}]`,
		"nested":                `[{"library_id":1,"path":"/fb"},{"library_id":2,"path":"/fb/movies"}]`,
		"no library":            `[{"path":"/fb/movies"}]`,
		"zero library":          `[{"library_id":0,"path":"/fb/movies"}]`,
		"unknown field":         `[{"library_id":1,"path":"/fb/movies","primary":true}]`,
		"null element":          `[null]`,
		"not an array":          `{"library_id":1,"path":"/fb/movies"}`,
		"not json":              `/fb/movies`,
		"nul byte":              `[{"library_id":1,"path":"/fb/mo\u0000vies"}]`,
		"string library":        `[{"library_id":"1","path":"/fb/movies"}]`,
		"trailing value":        `[] []`,
		"fractional library id": `[{"library_id":1.5,"path":"/fb/movies"}]`,
	}
	for name, raw := range bad {
		if _, err := Parse(raw); err == nil {
			t.Errorf("%s: Parse(%s) accepted it", name, raw)
		}
	}

	for _, empty := range []string{"", "  ", "[]", "null"} {
		roots, err := Parse(empty)
		if err != nil || len(roots) != 0 {
			t.Errorf("Parse(%q) = %v, %v; want no roots", empty, roots, err)
		}
	}

	roots, err := Parse(`[{"library_id":2,"path":"/fb/shows/"},{"library_id":1,"path":"/fb/movies"},{"library_id":1,"path":"/fb/movies2"}]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{{LibraryID: 2, Path: "/fb/shows"}, {LibraryID: 1, Path: "/fb/movies"}, {LibraryID: 1, Path: "/fb/movies2"}}
	if !slices.Equal(roots, want) {
		t.Fatalf("Parse = %v, want %v", roots, want)
	}
}

func TestNormalizeIsCanonical(t *testing.T) {
	for raw, want := range map[string]string{
		"":   "[]",
		"[]": "[]",
		` [ {"path":"/fb/movies/", "library_id": 3} ] `: `[{"library_id":3,"path":"/fb/movies"}]`,
	} {
		got, err := Normalize(raw)
		if err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := Normalize(`[{"library_id":1,"path":"x"}]`); err == nil {
		t.Error("Normalize accepted a relative path")
	}
}

func TestIsFallbackSeparatorSafe(t *testing.T) {
	r := NewRegistry([]Root{{LibraryID: 1, Path: "/fb/movies"}, {LibraryID: 2, Path: "/fb/tv shows"}})
	for path, want := range map[string]bool{
		"/fb/movies":                   true,
		"/fb/movies/Heat (1995)/a.mkv": true,
		"/fb/movies/":                  true,
		"/fb/tv shows/S01/e1.mkv":      true,
		"/fb/movies2/a.mkv":            false,
		"/fb/movies-old/a.mkv":         false,
		"/fb/movie":                    false,
		"/fb":                          false,
		"/fb/tv shows2/e1.mkv":         false,
		"/media/movies/a.mkv":          false,
		"fb/movies/a.mkv":              false,
		"":                             false,
		"/fb/movies/../movies2/a.mkv":  false,
		"/fb/other/../movies/a.mkv":    true,
	} {
		if got := r.IsFallback(path); got != want {
			t.Errorf("IsFallback(%q) = %v, want %v", path, got, want)
		}
	}
	if root, ok := r.RootOf("/fb/tv shows/S01/e1.mkv"); !ok || root != "/fb/tv shows" {
		t.Errorf("RootOf = %q, %v; want the root the path lies under", root, ok)
	}

	var nilRegistry *Registry
	if nilRegistry.IsFallback("/fb/movies/a.mkv") || len(nilRegistry.Roots()) != 0 {
		t.Error("a nil registry must hold no roots")
	}
	if NewRegistry(nil).IsFallback("/anything") {
		t.Error("an empty registry must hold no roots")
	}
}

func TestRegistrySetAndRanges(t *testing.T) {
	r := NewRegistry(nil)
	if !r.Set([]Root{{LibraryID: 2, Path: "/fb/shows"}, {LibraryID: 1, Path: "/fb/movies"}}) {
		t.Fatal("Set reported no change")
	}
	if r.Set([]Root{{LibraryID: 1, Path: "/fb/movies"}, {LibraryID: 2, Path: "/fb/shows"}}) {
		t.Fatal("Set of the same roots reported a change")
	}
	roots := r.Roots()
	if !slices.Equal(roots, []Root{{LibraryID: 1, Path: "/fb/movies"}, {LibraryID: 2, Path: "/fb/shows"}}) {
		t.Fatalf("Roots = %v", roots)
	}
	roots[0].Path = "/mutated"
	if r.Roots()[0].Path != "/fb/movies" {
		t.Fatal("Roots returned the registry's own slice")
	}

	lows, highs := r.Ranges()
	if !slices.Equal(lows, []string{"/fb/movies/", "/fb/shows/"}) || !slices.Equal(highs, []string{"/fb/movies0", "/fb/shows0"}) {
		t.Fatalf("Ranges = %v, %v", lows, highs)
	}
	for _, p := range []string{"/fb/movies/a.mkv", "/fb/movies2/a.mkv", "/fb/movies-x/a.mkv"} {
		inRange := p >= lows[0] && p < highs[0]
		if inRange != r.IsFallback(p) {
			t.Errorf("Ranges and IsFallback disagree on %q", p)
		}
	}
}

func TestDefaultRegistry(t *testing.T) {
	previous := Default()
	t.Cleanup(func() { SetDefault(previous) })

	SetDefault(nil)
	if Default().IsFallback("/fb/movies/a.mkv") {
		t.Fatal("no default registry must hold no roots")
	}
	r := NewRegistry([]Root{{LibraryID: 1, Path: "/fb/movies"}})
	SetDefault(r)
	if Default() != r || !Default().IsFallback("/fb/movies/a.mkv") {
		t.Fatal("Default did not return the registry SetDefault installed")
	}
}

// watchHarness runs Watch on test channels. The test changes value,
// readErr and applyErr only while the loop waits for a change or a tick, and
// waits for the loop's read (and Stale check) before changing them again.
type watchHarness struct {
	t        *testing.T
	value    string
	readErr  error
	applyErr error
	stale    atomic.Bool
	reads    chan struct{}
	checks   chan struct{}
	changed  chan struct{}
	tick     chan time.Time
	applied  chan []Root
	done     chan struct{}
}

func startWatchHarness(ctx context.Context, t *testing.T, value string) *watchHarness {
	h := &watchHarness{
		t: t, value: value,
		reads: make(chan struct{}, 16), checks: make(chan struct{}, 16),
		changed: make(chan struct{}, 1), tick: make(chan time.Time, 1),
		applied: make(chan []Root, 4), done: make(chan struct{}),
	}
	go func() {
		defer close(h.done)
		Watch(ctx, WatchOptions{
			Read: func(context.Context) (string, error) {
				defer func() { h.reads <- struct{}{} }()
				return h.value, h.readErr
			},
			Changed: h.changed,
			Tick:    h.tick,
			Apply: func(_ context.Context, roots []Root) error {
				err := h.applyErr
				h.applied <- roots
				return err
			},
			Check: func(context.Context, []Root) (State, error) {
				defer func() { h.checks <- struct{}{} }()
				if h.stale.Load() {
					return State{Dirty: "retired 3 /fb/old"}, nil
				}
				return State{}, nil
			},
			Logf: func(string, ...any) {},
		})
	}()
	return h
}

func (h *watchHarness) wait(ch <-chan struct{}, what string) {
	h.t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		h.t.Fatal("the watcher did not " + what)
	}
}

// refresh sends a change or a tick and waits for the read, and for the
// State check when the value is unchanged.
func (h *watchHarness) refresh(event string, checked bool) {
	h.t.Helper()
	if event == "change" {
		h.changed <- struct{}{}
	} else {
		h.tick <- time.Now()
	}
	h.wait(h.reads, "read the setting")
	if checked {
		h.wait(h.checks, "ask whether the roots are stale")
	}
}

func (h *watchHarness) expect(want []Root) {
	h.t.Helper()
	select {
	case got := <-h.applied:
		if !slices.Equal(got, want) {
			h.t.Fatalf("applied %v, want %v", got, want)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatalf("nothing applied, want %v", want)
	}
}

func TestWatchAppliesOnChangeAndTick(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := startWatchHarness(ctx, t, `[{"library_id":1,"path":"/fb/a"}]`)
	h.wait(h.reads, "read the setting")
	h.expect([]Root{{LibraryID: 1, Path: "/fb/a"}})

	// A settings-changed event with a new value applies it.
	h.value = `[{"library_id":1,"path":"/fb/b"}]`
	h.refresh("change", false)
	h.expect([]Root{{LibraryID: 1, Path: "/fb/b"}})

	// A tick with the same value applies nothing; a tick with a new value
	// (an event this node missed) applies it.
	h.refresh("tick", true)
	h.value = `[{"library_id":2,"path":"/fb/c"}]`
	h.refresh("tick", false)
	h.expect([]Root{{LibraryID: 2, Path: "/fb/c"}})

	// A read error or an invalid value keeps what was applied.
	h.readErr = errors.New("database down")
	h.refresh("tick", false)
	h.readErr = nil
	h.value = `[{"library_id":1,"path":"relative"}]`
	h.refresh("change", false)
	h.value = `[]`
	h.refresh("change", false)
	h.expect(nil)

	// A failed apply is retried on the next tick with the same value, and
	// not again once it succeeds.
	h.applyErr = errors.New("sync failed")
	h.value = `[{"library_id":3,"path":"/fb/d"}]`
	h.refresh("change", false)
	h.expect([]Root{{LibraryID: 3, Path: "/fb/d"}})
	h.applyErr = nil
	h.refresh("tick", false)
	h.expect([]Root{{LibraryID: 3, Path: "/fb/d"}})
	h.refresh("tick", true)

	// An unchanged value is applied again while the State has work (a
	// rejected root, a missing path, a retired root), and not after.
	h.stale.Store(true)
	h.refresh("tick", true)
	h.expect([]Root{{LibraryID: 3, Path: "/fb/d"}})
	h.stale.Store(false)
	h.refresh("tick", true)

	cancel()
	<-h.done
	select {
	case got := <-h.applied:
		t.Fatalf("unexpected apply %v", got)
	default:
	}
}

// fakeWatch drives a Watcher's Refresh directly on a fake clock.
type fakeWatch struct {
	now     time.Time
	state   State
	applies int
	adopted [][]Root
	w       *Watcher
}

func newFakeWatch(value string) *fakeWatch {
	f := &fakeWatch{now: time.Unix(1_800_000_000, 0)}
	f.w = NewWatcher(WatchOptions{
		Read:  func(context.Context) (string, error) { return value, nil },
		Apply: func(context.Context, []Root) error { f.applies++; return nil },
		Check: func(context.Context, []Root) (State, error) { return f.state, nil },
		Adopt: func(fallback []Root) { f.adopted = append(f.adopted, fallback) },
		Now:   func() time.Time { return f.now },
	})
	return f
}

// at advances the clock to offset from the start and refreshes.
func (f *fakeWatch) at(start time.Time, offset time.Duration) {
	f.now = start.Add(offset)
	f.w.Refresh(context.Background())
}

func TestWatchBacksOffWhileTheSameWorkStays(t *testing.T) {
	f := newFakeWatch(`[{"library_id":1,"path":"/fb/a"}]`)
	start := f.now
	f.at(start, 0) // the first value is applied
	if f.applies != 1 {
		t.Fatalf("applies = %d", f.applies)
	}

	f.state = State{Fallback: []Root{{LibraryID: 1, Path: "/fb/a"}}, Dirty: "unregistered 1 /fb/a"}
	want := map[time.Duration]int{
		15 * time.Second: 2,                      // new work: synced at once
		30 * time.Second: 2, 45 * time.Second: 3, // then after 30 s
		60 * time.Second: 3, 90 * time.Second: 3, 105 * time.Second: 4, // 60 s
		225 * time.Second: 5,                       // 120 s
		345 * time.Second: 5, 465 * time.Second: 6, // 240 s
		705 * time.Second: 6, 765 * time.Second: 7, // capped at 5 min
		1065 * time.Second: 8,
	}
	offsets := []time.Duration{15 * time.Second, 30 * time.Second, 45 * time.Second, 60 * time.Second, 90 * time.Second,
		105 * time.Second, 225 * time.Second, 345 * time.Second, 465 * time.Second, 705 * time.Second,
		765 * time.Second, 1065 * time.Second}
	for _, o := range offsets {
		f.at(start, o)
		if f.applies != want[o] {
			t.Fatalf("at %v applies = %d, want %d", o, f.applies, want[o])
		}
	}
	// Different work syncs at once; settled work syncs never.
	f.state.Dirty = "retired 1 /fb/old"
	f.at(start, 1070*time.Second)
	if f.applies != 9 {
		t.Fatalf("new work: applies = %d", f.applies)
	}
	f.state.Dirty = ""
	for _, o := range []time.Duration{1080 * time.Second, 2000 * time.Second, 9000 * time.Second} {
		f.at(start, o)
	}
	if f.applies != 9 {
		t.Fatalf("settled: applies = %d", f.applies)
	}
	// Every check hands its fallback roots over, synced or not.
	if len(f.adopted) != len(offsets)+4 || !slices.Equal(f.adopted[0], []Root{{LibraryID: 1, Path: "/fb/a"}}) {
		t.Fatalf("adopted %d times: %v", len(f.adopted), f.adopted)
	}
}

func TestWatchSkipsCheckWhileNothingIsConfiguredOrTracked(t *testing.T) {
	value := ""
	checks := 0
	f := newFakeWatch("")
	f.w = NewWatcher(WatchOptions{
		Read:  func(context.Context) (string, error) { return value, nil },
		Apply: func(context.Context, []Root) error { f.applies++; return nil },
		Check: func(context.Context, []Root) (State, error) { checks++; return f.state, nil },
		Adopt: func(fallback []Root) { f.adopted = append(f.adopted, fallback) },
		Now:   func() time.Time { return f.now },
	})
	start := f.now
	f.at(start, 0) // applies the empty setting
	f.at(start, 15*time.Second)
	if checks != 1 {
		t.Fatalf("the first idle refresh checks once, checks = %d", checks)
	}
	for _, o := range []time.Duration{30 * time.Second, 45 * time.Second, 60 * time.Second} {
		f.at(start, o)
	}
	if checks != 1 {
		t.Fatalf("idle refreshes checked again, checks = %d", checks)
	}

	// A root configured later (another node's save) is still adopted.
	value = `[{"library_id":1,"path":"/fb/a"}]`
	f.at(start, 75*time.Second)
	if f.applies != 2 {
		t.Fatalf("applies = %d, want the new setting applied", f.applies)
	}
	f.state = State{Fallback: []Root{{LibraryID: 1, Path: "/fb/a"}}}
	f.at(start, 90*time.Second)
	if checks != 2 || len(f.adopted) != 2 {
		t.Fatalf("a configured root is checked: checks = %d adopted = %d", checks, len(f.adopted))
	}

	// Emptied again: tracked roots remain, so it keeps checking until none are left.
	value = ""
	f.at(start, 105*time.Second)
	f.state = State{Fallback: []Root{{LibraryID: 1, Path: "/fb/a"}}}
	f.at(start, 120*time.Second)
	f.at(start, 135*time.Second)
	if checks != 4 {
		t.Fatalf("tracked roots stay checked, checks = %d", checks)
	}
	f.state = State{}
	f.at(start, 150*time.Second)
	f.at(start, 165*time.Second)
	if checks != 5 {
		t.Fatalf("checks = %d, want idle after the last tracked root went", checks)
	}
}
