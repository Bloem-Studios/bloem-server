package fallbackroots

import (
	"context"
	"time"
)

const (
	// RefreshInterval is how often the setting and the database's State are
	// re-read when no change event arrives (another node's save whose event
	// this node missed, a bus that is down, another node's Sync), as the
	// notifications settings cache's TTL.
	RefreshInterval = 15 * time.Second
	// MaxSyncBackoff caps the wait between Syncs of an unchanged setting
	// while the same work stays outstanding (a root that stays rejected, a
	// retired root whose files a scan has not dropped yet).
	MaxSyncBackoff = 5 * time.Minute
)

// WatchOptions configure a Watcher.
type WatchOptions struct {
	// Read returns the setting's stored value ("" when unset).
	Read func(ctx context.Context) (string, error)
	// Changed signals that the setting may have changed (a settings-changed
	// event for SettingKey). It may be nil.
	Changed <-chan struct{}
	// Tick re-reads the setting on a timer (RefreshInterval). It may be nil.
	Tick <-chan time.Time
	// Apply syncs a newly read, valid list of roots. A non-nil error means
	// it did not take effect, and the same value is applied again on the
	// next change or tick.
	Apply func(ctx context.Context, roots []Root) error
	// Check reads the database's State for roots that were applied and have
	// not changed since. It may be nil (nothing is checked).
	Check func(ctx context.Context, roots []Root) (State, error)
	// Adopt takes State.Fallback after each Check, so this node follows a
	// Sync another node ran. It may be nil.
	Adopt func(fallback []Root)
	// Now is the clock for the Sync back-off; nil means time.Now.
	Now func() time.Time
	// Logf reports a read, parse, check or apply failure. It may be nil.
	Logf func(format string, args ...any)
}

// Watcher applies the setting's value whenever it changes, follows the
// database's State on every refresh, and syncs an unchanged value again
// while State says there is work, backing off while the same work stays.
type Watcher struct {
	opts    WatchOptions
	applied string
	ok      bool

	idle     bool          // the last Check found no roots and no work, with none configured
	dirty    string        // the outstanding work last seen
	backoff  time.Duration // the wait after the last Sync for it
	nextSync time.Time
}

// NewWatcher returns a watcher that has applied nothing yet.
func NewWatcher(opts WatchOptions) *Watcher {
	return &Watcher{opts: opts}
}

// Refresh reads the setting and applies it when it differs from the last
// value applied. Otherwise it checks the database's State, adopts its
// fallback roots, and applies the value again when there is work and the
// back-off allows. With nothing configured and nothing tracked, it only reads
// the setting. A read or parse failure keeps what was applied.
func (w *Watcher) Refresh(ctx context.Context) {
	raw, err := w.opts.Read(ctx)
	if err != nil {
		w.logf("read %s: %v", SettingKey, err)
		return
	}
	roots, err := Parse(raw)
	if err != nil {
		w.logf("ignoring invalid %s: %v", SettingKey, err)
		return
	}
	canonical := encode(roots)
	if !w.ok || canonical != w.applied {
		w.dirty, w.idle = "", false
		if err := w.opts.Apply(ctx, roots); err != nil {
			w.ok = false
			w.logf("apply %s: %v", SettingKey, err)
			return
		}
		w.applied, w.ok = canonical, true
		return
	}
	if w.opts.Check == nil || (w.idle && len(roots) == 0) {
		// Nothing is configured, and the last Check found nothing tracked:
		// only a change of the setting (read above) can bring work.
		return
	}
	state, err := w.opts.Check(ctx, roots)
	if err != nil {
		w.logf("check %s: %v", SettingKey, err)
		return
	}
	if w.opts.Adopt != nil {
		w.opts.Adopt(state.Fallback)
	}
	w.idle = len(roots) == 0 && len(state.Fallback) == 0 && state.Dirty == ""
	if state.Dirty == "" {
		w.dirty = ""
		return
	}
	now := w.now()
	if state.Dirty != w.dirty {
		// New work: sync at once.
		w.dirty, w.backoff, w.nextSync = state.Dirty, 0, now
	}
	if now.Before(w.nextSync) {
		return
	}
	if w.backoff == 0 {
		w.backoff = 2 * RefreshInterval
	} else {
		w.backoff = min(2*w.backoff, MaxSyncBackoff)
	}
	w.nextSync = now.Add(w.backoff)
	if err := w.opts.Apply(ctx, roots); err != nil {
		w.logf("apply %s: %v", SettingKey, err)
	}
}

// Run refreshes on every change signal and tick until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.opts.Changed:
			w.idle = false
		case <-w.opts.Tick:
		}
		if ctx.Err() != nil {
			return
		}
		w.Refresh(ctx)
	}
}

// Watch refreshes once, then runs until ctx ends.
func Watch(ctx context.Context, opts WatchOptions) {
	w := NewWatcher(opts)
	w.Refresh(ctx)
	w.Run(ctx)
}

func (w *Watcher) now() time.Time {
	if w.opts.Now != nil {
		return w.opts.Now()
	}
	return time.Now()
}

func (w *Watcher) logf(format string, args ...any) {
	if w.opts.Logf != nil {
		w.opts.Logf(format, args...)
	}
}
