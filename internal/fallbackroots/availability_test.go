package fallbackroots

import (
	"context"
	"errors"
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// testClock is a settable clock for the availability cache.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// blockingStat is a stat that never answers until the test ends, counting
// its calls.
func blockingStat(t *testing.T, calls *atomic.Int32) func(string) error {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return func(string) error {
		calls.Add(1)
		<-release
		return nil
	}
}

func newTestAvailability(stat func(string) error, clock *testClock) *Availability {
	a := NewAvailability(stat)
	a.now = clock.Now
	a.timeout = 50 * time.Millisecond
	return a
}

// A root whose stat never answers is unreachable once the deadline passes:
// the caller never waits on the stat beyond it, the answer is kept for the
// cache's lifetime, and a stat still blocked when the answer expires is
// waited on again rather than joined by a second one.
func TestReachableGivesUpOnAStatThatBlocks(t *testing.T) {
	clock := &testClock{now: time.Unix(1_000_000, 0)}
	var calls atomic.Int32
	a := newTestAvailability(blockingStat(t, &calls), clock)

	start := time.Now()
	if a.Reachable(t.Context(), "/fb") {
		t.Fatal("a root whose stat blocks is reachable")
	}
	if waited := time.Since(start); waited > time.Second {
		t.Fatalf("Reachable waited %v on a blocked stat; the deadline is %v", waited, a.timeout)
	}
	start = time.Now()
	if a.Reachable(t.Context(), "/fb") || time.Since(start) > a.timeout/2 {
		t.Fatal("a cached unreachable answer is not returned at once")
	}
	clock.Advance(ReachableTTL + time.Second)
	if a.Reachable(t.Context(), "/fb") {
		t.Fatal("a root whose stat still blocks is reachable after the cache expired")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("stat ran %d times; a blocked stat must be waited on again, not stacked", n)
	}
}

func TestReachableCachesItsAnswerForTheTTL(t *testing.T) {
	clock := &testClock{now: time.Unix(1_000_000, 0)}
	var calls atomic.Int32
	var fail atomic.Bool
	a := newTestAvailability(func(root string) error {
		calls.Add(1)
		if root == "/fb" && fail.Load() {
			return fs.ErrNotExist
		}
		return nil
	}, clock)

	if !a.Reachable(t.Context(), "/fb") {
		t.Fatal("a root whose stat answers is unreachable")
	}
	fail.Store(true)
	clock.Advance(ReachableTTL - time.Second)
	if !a.Reachable(t.Context(), "/fb") {
		t.Fatal("the cached reachable answer was not kept for the TTL")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("stat ran %d times within the TTL, want 1", n)
	}
	clock.Advance(2 * time.Second)
	if a.Reachable(t.Context(), "/fb") {
		t.Fatal("a root whose stat fails is reachable after the cache expired")
	}
	if !a.Reachable(t.Context(), "/other") {
		t.Fatal("roots share one answer")
	}
}

// A caller whose context ends stops waiting at once and caches nothing.
func TestReachableReturnsWhenItsContextEnds(t *testing.T) {
	clock := &testClock{now: time.Unix(1_000_000, 0)}
	var calls atomic.Int32
	a := NewAvailability(blockingStat(t, &calls))
	a.now = clock.Now
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if a.Reachable(ctx, "/fb") {
		t.Fatal("Reachable with an ended context answered reachable")
	}
	a.mu.Lock()
	e := a.roots["/fb"]
	cached := e != nil && !e.until.IsZero()
	a.mu.Unlock()
	if cached {
		t.Fatal("an answer given up by the caller was cached")
	}
}

// Lookup bounds one filesystem call under a root. A call that does not
// answer by the deadline, or fails with a storage error, marks the root
// unreachable, and later lookups and Reachable answer at once without
// touching the storage. A file-level error is the caller's, and marks
// nothing.
func TestLookupMarksTheRootUnreachableOnAHangOrAStorageError(t *testing.T) {
	cases := map[string]func(release <-chan struct{}) (string, error){
		"hang": func(release <-chan struct{}) (string, error) {
			<-release
			return "late", nil
		},
		"eio": func(<-chan struct{}) (string, error) {
			return "", &fs.PathError{Op: "stat", Path: "/fb/x", Err: syscall.EIO}
		},
		"enotconn": func(<-chan struct{}) (string, error) {
			return "", &fs.PathError{Op: "stat", Path: "/fb/x", Err: syscall.ENOTCONN}
		},
	}
	for name, lookup := range cases {
		t.Run(name, func(t *testing.T) {
			clock := &testClock{now: time.Unix(1_000_000, 0)}
			var statCalls atomic.Int32
			a := newTestAvailability(func(string) error { statCalls.Add(1); return nil }, clock)
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })

			start := time.Now()
			_, err := LookupWith(t.Context(), a, "/fb", func() (string, error) { return lookup(release) })
			if !errors.Is(err, ErrUnreachable) {
				t.Fatalf("Lookup error = %v, want ErrUnreachable", err)
			}
			if waited := time.Since(start); waited > time.Second {
				t.Fatalf("Lookup waited %v; the deadline is %v", waited, a.timeout)
			}
			var ran atomic.Bool
			if _, err := LookupWith(t.Context(), a, "/fb", func() (string, error) { ran.Store(true); return "", nil }); !errors.Is(err, ErrUnreachable) || ran.Load() {
				t.Fatalf("a lookup under a root marked unreachable ran (%v) or answered %v", ran.Load(), err)
			}
			if a.Reachable(t.Context(), "/fb") || statCalls.Load() != 0 {
				t.Fatal("Reachable does not answer from the mark")
			}
			clock.Advance(ReachableTTL + time.Second)
			if v, err := LookupWith(t.Context(), a, "/fb", func() (string, error) { return "ok", nil }); err != nil || v != "ok" {
				t.Fatalf("after the mark expired, Lookup = %q, %v; want the lookup's answer", v, err)
			}
		})
	}
}

func TestLookupPassesFileErrorsThrough(t *testing.T) {
	clock := &testClock{now: time.Unix(1_000_000, 0)}
	a := newTestAvailability(func(string) error { return nil }, clock)
	for _, fileErr := range []error{fs.ErrNotExist, fs.ErrPermission, &fs.PathError{Op: "stat", Path: "/fb/x", Err: syscall.ENOTDIR}} {
		if _, err := LookupWith(t.Context(), a, "/fb", func() (int, error) { return 0, fileErr }); !errors.Is(err, fileErr) || errors.Is(err, ErrUnreachable) {
			t.Fatalf("Lookup error = %v, want %v as it is", err, fileErr)
		}
	}
	if !a.Reachable(t.Context(), "/fb") {
		t.Fatal("a file error marked the root unreachable")
	}
}

// With no availability installed, the package functions use a default one
// whose probe is a real stat.
func TestDefaultAvailabilityStatsTheRoot(t *testing.T) {
	t.Cleanup(func() { SetDefaultAvailability(nil) })
	SetDefaultAvailability(nil)
	if !Reachable(t.Context(), t.TempDir()) {
		t.Fatal("an existing directory is unreachable")
	}
	if Reachable(t.Context(), "/nonexistent-fallback-root-for-test") {
		t.Fatal("a missing root is reachable")
	}
}
