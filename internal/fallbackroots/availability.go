package fallbackroots

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Silo-Server/silo-server/internal/fspath"
)

// A fallback root's files can sit on storage that hangs instead of failing
// (a network or FUSE mount whose backend is gone), where every lookup costs
// seconds. A scan that walked such a root file by file would stall in
// proportion to its size, so the scanner asks Reachable before it walks one,
// and bounds each lookup it makes under one with Lookup.

const (
	// ReachableTTL is how long an answer about a root is kept.
	ReachableTTL = 30 * time.Second
	// LookupTimeout bounds Reachable's probe and every Lookup.
	LookupTimeout = 2 * time.Second
	// maxInFlightLookupsPerRoot caps concurrent LookupWith syscalls per root so
	// a hung FUSE/WebDAV mount cannot leak unbounded D-state goroutines.
	maxInFlightLookupsPerRoot = 4
)

// ErrUnreachable is the error of a Lookup under a root whose storage does
// not answer.
var ErrUnreachable = errors.New("fallback root storage is not answering")

// Availability caches whether fallback roots answer. It is safe for
// concurrent use.
type Availability struct {
	stat    func(path string) error
	now     func() time.Time
	timeout time.Duration

	mu    sync.Mutex
	roots map[string]*rootAvailability
}

type rootAvailability struct {
	reachable bool
	until     time.Time // zero: no answer yet
	probe     *availabilityProbe
	inFlight  int // concurrent LookupWith calls currently blocked under this root
}

type availabilityProbe struct {
	done chan struct{}
	err  error
}

// NewAvailability returns an empty cache whose probe calls stat on a root;
// nil stat stats the (encoded) path and verifies it is a directory.
func NewAvailability(stat func(path string) error) *Availability {
	if stat == nil {
		stat = func(path string) error {
			info, err := fspath.Stat(path)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return syscall.ENOTDIR
			}
			return nil
		}
	}
	return &Availability{stat: stat, now: time.Now, timeout: LookupTimeout, roots: map[string]*rootAvailability{}}
}

// Reachable reports whether root answers. The answer is kept for
// ReachableTTL. Without one, a single stat of root probes it in a goroutine
// that is waited on for at most LookupTimeout: a stat that has not answered
// by then makes the root unreachable, and is left to finish on its own. A
// stat still blocked when the answer expires is waited on again, never
// joined by a second one, so a hung root holds one goroutine. A caller whose
// ctx ends stops waiting at once, gets false and caches nothing.
func (a *Availability) Reachable(ctx context.Context, root string) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	e := a.entry(root)
	if a.now().Before(e.until) {
		reachable := e.reachable
		a.mu.Unlock()
		return reachable
	}
	call := e.probe
	if call == nil {
		call = &availabilityProbe{done: make(chan struct{})}
		e.probe = call
		go func() {
			err := a.stat(root)
			call.err = err
			a.mu.Lock()
			if e.probe == call {
				e.probe = nil
				// Do not clobber a newer markUnreachable(root) that already
				// set e.until into the future while this probe was running.
				now := a.now()
				if e.reachable || !now.Before(e.until) {
					e.reachable = err == nil
					e.until = now.Add(ReachableTTL)
				}
			}
			a.mu.Unlock()
			close(call.done)
		}()
	}
	a.mu.Unlock()

	timer := time.NewTimer(a.timeout)
	defer timer.Stop()
	select {
	case <-call.done:
		return call.err == nil
	case <-timer.C:
		a.mu.Lock()
		// Only record a timeout if this probe is still in flight; if it
		// finished right before we acquired mu, return its real outcome.
		if e.probe == call {
			e.reachable, e.until = false, a.now().Add(ReachableTTL)
			a.mu.Unlock()
			return false
		}
		reachable := call.err == nil
		a.mu.Unlock()
		return reachable
	case <-ctx.Done():
		return false
	}
}

// markUnreachable records that root did not answer, for ReachableTTL.
func (a *Availability) markUnreachable(root string) {
	a.mu.Lock()
	e := a.entry(root)
	e.reachable, e.until = false, a.now().Add(ReachableTTL)
	a.mu.Unlock()
}

// knownUnreachable reports whether a kept answer says root does not answer.
func (a *Availability) knownUnreachable(root string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.roots[root]
	return e != nil && !e.reachable && a.now().Before(e.until)
}

// entry returns root's entry, creating it. a.mu is held.
func (a *Availability) entry(root string) *rootAvailability {
	e := a.roots[root]
	if e == nil {
		e = &rootAvailability{}
		a.roots[root] = e
	}
	return e
}

// LookupWith runs lookup, one filesystem call under root, in a goroutine
// waited on for at most LookupTimeout. A root already known not to answer
// fails at once with ErrUnreachable, without running lookup. A lookup that
// has not answered by the deadline, or that fails with a storage error
// (EIO, ENOTCONN, ESTALE, ETIMEDOUT, EHOSTDOWN), marks root unreachable for
// ReachableTTL and fails with ErrUnreachable; a hung lookup is left to
// finish on its own. Any other error (not found, permission, not a
// directory) is the file's, and is returned as it is. A caller whose ctx
// ends gets ctx.Err().
func LookupWith[T any](ctx context.Context, a *Availability, root string, lookup func() (T, error)) (T, error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	e := a.entry(root)
	if !e.reachable && a.now().Before(e.until) {
		a.mu.Unlock()
		return zero, fmt.Errorf("%w: %s", ErrUnreachable, root)
	}
	if e.inFlight >= maxInFlightLookupsPerRoot {
		e.reachable, e.until = false, a.now().Add(ReachableTTL)
		a.mu.Unlock()
		return zero, fmt.Errorf("%w: %s: too many in-flight lookups (%d)", ErrUnreachable, root, e.inFlight)
	}
	e.inFlight++
	a.mu.Unlock()

	type answer struct {
		v   T
		err error
	}
	done := make(chan answer, 1)
	go func() {
		defer func() {
			a.mu.Lock()
			e.inFlight--
			a.mu.Unlock()
		}()
		v, err := lookup()
		done <- answer{v, err}
	}()
	timer := time.NewTimer(a.timeout)
	defer timer.Stop()
	select {
	case got := <-done:
		if storageError(got.err) {
			a.markUnreachable(root)
			return zero, fmt.Errorf("%w: %s: %w", ErrUnreachable, root, got.err)
		}
		return got.v, got.err
	case <-timer.C:
		a.markUnreachable(root)
		return zero, fmt.Errorf("%w: %s: no answer within %v", ErrUnreachable, root, a.timeout)
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// storageErrnos are the errors that mean the storage, not the file, failed.
// The playback preflight counts the same ones (bloem_storage_preflight.go).
var storageErrnos = []syscall.Errno{syscall.EIO, syscall.ENOTCONN, syscall.ESTALE, syscall.ETIMEDOUT, syscall.EHOSTDOWN}

func storageError(err error) bool {
	if err == nil {
		return false
	}
	for _, errno := range storageErrnos {
		if errors.Is(err, errno) {
			return true
		}
	}
	return false
}

var defaultAvailability atomic.Pointer[Availability]

func init() { defaultAvailability.Store(NewAvailability(nil)) }

// SetDefaultAvailability installs the process-wide cache that Reachable and
// Lookup use; nil installs a fresh one that stats the root.
func SetDefaultAvailability(a *Availability) {
	if a == nil {
		a = NewAvailability(nil)
	}
	defaultAvailability.Store(a)
}

// Reachable is Availability.Reachable on the process-wide cache.
func Reachable(ctx context.Context, root string) bool {
	return defaultAvailability.Load().Reachable(ctx, root)
}

// Lookup is LookupWith on the process-wide cache.
func Lookup[T any](ctx context.Context, root string, lookup func() (T, error)) (T, error) {
	return LookupWith(ctx, defaultAvailability.Load(), root, lookup)
}
