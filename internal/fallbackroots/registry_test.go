package fallbackroots

import (
	"context"
	"errors"
	"slices"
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

func TestWatchAppliesOnChangeAndTick(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var (
		value    = `[{"library_id":1,"path":"/fb/a"}]`
		readErr  error
		applyErr error
	)
	reads := make(chan struct{}, 16)
	changed := make(chan struct{}, 1)
	tick := make(chan time.Time, 1)
	applied := make(chan []Root, 4)
	// The test changes value and readErr only while the loop waits for a
	// change or a tick, and reads them back after the loop's read signals.
	read := func(context.Context) (string, error) {
		defer func() { reads <- struct{}{} }()
		return value, readErr
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watch(ctx, WatchOptions{
			Read:    read,
			Changed: changed,
			Tick:    tick,
			Apply: func(_ context.Context, roots []Root) error {
				err := applyErr
				applied <- roots
				return err
			},
			Logf: func(string, ...any) {},
		})
	}()
	expect := func(want []Root) {
		t.Helper()
		select {
		case got := <-applied:
			if !slices.Equal(got, want) {
				t.Fatalf("applied %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("nothing applied, want %v", want)
		}
	}
	waitRead := func() {
		t.Helper()
		select {
		case <-reads:
		case <-time.After(5 * time.Second):
			t.Fatal("the watcher did not read the setting")
		}
	}

	waitRead()
	expect([]Root{{LibraryID: 1, Path: "/fb/a"}})

	// A settings-changed event with a new value applies it.
	value = `[{"library_id":1,"path":"/fb/b"}]`
	changed <- struct{}{}
	waitRead()
	expect([]Root{{LibraryID: 1, Path: "/fb/b"}})

	// A tick with the same value applies nothing; a tick with a new value
	// (an event this node missed) applies it.
	tick <- time.Now()
	waitRead()
	value = `[{"library_id":2,"path":"/fb/c"}]`
	tick <- time.Now()
	waitRead()
	expect([]Root{{LibraryID: 2, Path: "/fb/c"}})

	// A read error or an invalid value keeps what was applied.
	readErr = errors.New("database down")
	tick <- time.Now()
	waitRead()
	readErr = nil
	value = `[{"library_id":1,"path":"relative"}]`
	changed <- struct{}{}
	waitRead()
	value = `[]`
	changed <- struct{}{}
	waitRead()
	expect(nil)

	// A failed apply is retried on the next tick with the same value, and
	// not again once it succeeds.
	applyErr = errors.New("sync failed")
	value = `[{"library_id":3,"path":"/fb/d"}]`
	changed <- struct{}{}
	waitRead()
	expect([]Root{{LibraryID: 3, Path: "/fb/d"}})
	applyErr = nil
	tick <- time.Now()
	waitRead()
	expect([]Root{{LibraryID: 3, Path: "/fb/d"}})
	tick <- time.Now()
	waitRead()

	cancel()
	<-done
	select {
	case got := <-applied:
		t.Fatalf("unexpected apply %v", got)
	default:
	}
}
