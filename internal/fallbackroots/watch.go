package fallbackroots

import (
	"context"
	"time"
)

// RefreshInterval is how often the setting is re-read when no change event
// arrives (another node's save whose event this node missed, or a bus that
// is down), as the notifications settings cache's TTL.
const RefreshInterval = 15 * time.Second

// WatchOptions configure a Watcher.
type WatchOptions struct {
	// Read returns the setting's stored value ("" when unset).
	Read func(ctx context.Context) (string, error)
	// Changed signals that the setting may have changed (a settings-changed
	// event for SettingKey). It may be nil.
	Changed <-chan struct{}
	// Tick re-reads the setting on a timer (RefreshInterval). It may be nil.
	Tick <-chan time.Time
	// Apply takes a newly read, valid list of roots. A non-nil error means
	// it did not take effect, and the same value is applied again on the
	// next change or tick.
	Apply func(ctx context.Context, roots []Root) error
	// Logf reports a read, parse or apply failure. It may be nil.
	Logf func(format string, args ...any)
}

// Watcher applies the setting's value whenever it changes.
type Watcher struct {
	opts    WatchOptions
	applied string
	ok      bool
}

// NewWatcher returns a watcher that has applied nothing yet.
func NewWatcher(opts WatchOptions) *Watcher {
	return &Watcher{opts: opts}
}

// Refresh reads the setting and applies it when it differs from the last
// value applied. A read or parse failure keeps what was applied.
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
	if w.ok && canonical == w.applied {
		return
	}
	if err := w.opts.Apply(ctx, roots); err != nil {
		w.ok = false
		w.logf("apply %s: %v", SettingKey, err)
		return
	}
	w.applied, w.ok = canonical, true
}

// Run refreshes on every change signal and tick until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.opts.Changed:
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

func (w *Watcher) logf(format string, args ...any) {
	if w.opts.Logf != nil {
		w.opts.Logf(format, args...)
	}
}
