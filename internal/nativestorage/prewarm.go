package nativestorage

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

const (
	// DefaultPrewarmCooldown is the minimum interval between pre-warms for the
	// same (fileID, location) pair.
	DefaultPrewarmCooldown = 5 * time.Minute
	// DefaultPrewarmMaxConcurrency bounds concurrent pre-warm opens.
	DefaultPrewarmMaxConcurrency = 2
	// DefaultPrewarmTimeout caps how long a single pre-warm open may wait.
	DefaultPrewarmTimeout = 5 * time.Second

	maxPrewarmTrackedKeys = 4096
)

// PrewarmOpener opens a native-storage file handle so the underlying storage
// plugin warms its runtime lease and remote file metadata/headers.
type PrewarmOpener interface {
	OpenForPrewarm(ctx context.Context, file *models.MediaFile) (mediasource.File, error)
}

// OpenForPrewarm implements PrewarmOpener using the coordinator's authorized
// ebook opener.
func (c *Coordinator) OpenForPrewarm(ctx context.Context, file *models.MediaFile) (mediasource.File, error) {
	if c == nil {
		return nil, storagesource.ErrSourceUnavailable
	}
	return c.OpenAuthorizedEbook(ctx, file)
}

// PlaybackPrewarmOpener adapts a Coordinator and PlaybackAuthority to
// PrewarmOpener for playback streams that use viewer/session authority.
type PlaybackPrewarmOpener struct {
	Coordinator *Coordinator
	Authority   PlaybackAuthority
}

// OpenForPrewarm opens the authorized playback file for lease and header warming.
func (o PlaybackPrewarmOpener) OpenForPrewarm(ctx context.Context, file *models.MediaFile) (mediasource.File, error) {
	if o.Coordinator == nil {
		return nil, storagesource.ErrSourceUnavailable
	}
	opened, err := o.Coordinator.OpenAuthorizedPlayback(ctx, file, o.Authority)
	if err != nil || opened == nil {
		return nil, err
	}
	return opened, nil
}

// LeasePrewarmerConfig configures a LeasePrewarmer. Zero values select defaults.
type LeasePrewarmerConfig struct {
	Cooldown       time.Duration
	MaxConcurrency int
	Timeout        time.Duration
	Now            func() time.Time
}

type prewarmKey struct {
	fileID   int
	location string
}

// LeasePrewarmer performs best-effort, bounded, cooldown-deduplicated
// pre-warming of native-storage file leases and headers without blocking
// playback callers.
type LeasePrewarmer struct {
	opener     PrewarmOpener
	cooldown   time.Duration
	timeout    time.Duration
	now        func() time.Time
	sem        chan struct{}
	mu         sync.Mutex
	lastWarmed map[prewarmKey]time.Time
	wg         sync.WaitGroup
}

// NewLeasePrewarmer constructs a LeasePrewarmer with safe defaults for any
// zero-valued config fields.
func NewLeasePrewarmer(opener PrewarmOpener, cfg LeasePrewarmerConfig) *LeasePrewarmer {
	cooldown := cfg.Cooldown
	if cooldown <= 0 {
		cooldown = DefaultPrewarmCooldown
	}
	maxConc := cfg.MaxConcurrency
	if maxConc <= 0 {
		maxConc = DefaultPrewarmMaxConcurrency
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultPrewarmTimeout
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &LeasePrewarmer{
		opener:     opener,
		cooldown:   cooldown,
		timeout:    timeout,
		now:        nowFn,
		sem:        make(chan struct{}, maxConc),
		lastWarmed: make(map[prewarmKey]time.Time),
	}
}

// Prewarm schedules a best-effort asynchronous open+close of file to warm its
// native-storage lease and remote headers. It never blocks and returns true
// only when a pre-warm was actually dispatched.
func (p *LeasePrewarmer) Prewarm(ctx context.Context, file *models.MediaFile) bool {
	if p == nil || p.opener == nil || file == nil || file.ID <= 0 || strings.TrimSpace(file.FilePath) == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	} else if ctx.Err() != nil {
		return false
	}

	key := prewarmKey{fileID: file.ID, location: file.FilePath}
	if !p.tryClaim(key) {
		return false
	}

	fileCopy := *file
	p.wg.Add(1)
	go p.runPrewarm(ctx, fileCopy)
	return true
}

// Wait blocks until all currently running pre-warm operations finish.
func (p *LeasePrewarmer) Wait() {
	if p == nil {
		return
	}
	p.wg.Wait()
}

func (p *LeasePrewarmer) tryClaim(key prewarmKey) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	if last, ok := p.lastWarmed[key]; ok && now.Sub(last) < p.cooldown {
		return false
	}
	select {
	case p.sem <- struct{}{}:
	default:
		return false
	}
	if len(p.lastWarmed) >= maxPrewarmTrackedKeys {
		p.pruneExpiredLocked(now)
	}
	p.lastWarmed[key] = now
	return true
}

func (p *LeasePrewarmer) pruneExpiredLocked(now time.Time) {
	for k, ts := range p.lastWarmed {
		if now.Sub(ts) >= p.cooldown {
			delete(p.lastWarmed, k)
		}
	}
}

func (p *LeasePrewarmer) runPrewarm(ctx context.Context, file models.MediaFile) {
	defer p.wg.Done()
	defer func() { <-p.sem }()

	warmCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	opened, err := p.opener.OpenForPrewarm(warmCtx, &file)
	if opened != nil {
		_ = opened.Close()
	}
	if err != nil {
		slog.DebugContext(warmCtx, "native storage lease prewarm skipped",
			slog.Int("file_id", file.ID),
			slog.Any("error", err),
		)
	}
}
