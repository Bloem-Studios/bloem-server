package nativestorage

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/storagesource"
)

type stubPrewarmFile struct {
	closed atomic.Int32
}

func (f *stubPrewarmFile) Read([]byte) (int, error)          { return 0, io.EOF }
func (f *stubPrewarmFile) ReadAt([]byte, int64) (int, error) { return 0, io.EOF }
func (f *stubPrewarmFile) Seek(int64, int) (int64, error)    { return 0, nil }
func (f *stubPrewarmFile) Info() mediasource.Info            { return mediasource.Info{} }
func (f *stubPrewarmFile) Close() error {
	f.closed.Add(1)
	return nil
}

type stubPrewarmOpener struct {
	fn func(ctx context.Context, file *models.MediaFile) (mediasource.File, error)
}

func (o stubPrewarmOpener) OpenForPrewarm(ctx context.Context, file *models.MediaFile) (mediasource.File, error) {
	return o.fn(ctx, file)
}

func TestLeasePrewarmerOpensAndClosesCleanly(t *testing.T) {
	t.Parallel()

	var opened atomic.Int32
	var gotDeadline atomic.Bool
	fileHandle := &stubPrewarmFile{}

	opener := stubPrewarmOpener{fn: func(ctx context.Context, file *models.MediaFile) (mediasource.File, error) {
		opened.Add(1)
		if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= 3*time.Second {
			gotDeadline.Store(true)
		}
		if file.ID != 42 || file.FilePath != "storage://loc-1/entry-a" {
			return nil, errors.New("unexpected file")
		}
		return fileHandle, nil
	}}

	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{
		Timeout: 2 * time.Second,
	})

	mediaFile := &models.MediaFile{ID: 42, FilePath: "storage://loc-1/entry-a"}
	if !prewarmer.Prewarm(t.Context(), mediaFile) {
		t.Fatal("expected first Prewarm to be scheduled")
	}
	prewarmer.Wait()

	if opened.Load() != 1 {
		t.Fatalf("expected 1 open call, got %d", opened.Load())
	}
	if fileHandle.closed.Load() != 1 {
		t.Fatalf("expected opened handle to be closed exactly once, got %d", fileHandle.closed.Load())
	}
	if !gotDeadline.Load() {
		t.Fatal("expected per-file timeout deadline on prewarm context")
	}
}

func TestLeasePrewarmerCooldownDeduplication(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	var opens atomic.Int32
	var closes atomic.Int32
	opener := stubPrewarmOpener{fn: func(_ context.Context, _ *models.MediaFile) (mediasource.File, error) {
		opens.Add(1)
		return &countingCloseFile{closes: &closes}, nil
	}}

	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{
		Cooldown: 5 * time.Minute,
		Now:      clock,
	})

	fileA := &models.MediaFile{ID: 10, FilePath: "storage://loc-1/a.m4b"}
	fileADiffLoc := &models.MediaFile{ID: 10, FilePath: "storage://loc-2/a.m4b"}
	fileB := &models.MediaFile{ID: 11, FilePath: "storage://loc-1/a.m4b"}

	if !prewarmer.Prewarm(t.Context(), fileA) {
		t.Fatal("first prewarm for fileA should run")
	}
	if prewarmer.Prewarm(t.Context(), fileA) {
		t.Fatal("duplicate prewarm within cooldown should be skipped")
	}
	if !prewarmer.Prewarm(t.Context(), fileADiffLoc) {
		t.Fatal("different location for same fileID should not be deduplicated")
	}
	prewarmer.Wait()

	if !prewarmer.Prewarm(t.Context(), fileB) {
		t.Fatal("different fileID should not be deduplicated")
	}
	prewarmer.Wait()

	advance(4*time.Minute + 59*time.Second)
	if prewarmer.Prewarm(t.Context(), fileA) {
		t.Fatal("prewarm before cooldown expiry must be skipped")
	}

	advance(time.Second)
	if !prewarmer.Prewarm(t.Context(), fileA) {
		t.Fatal("prewarm at cooldown expiry should run again")
	}
	prewarmer.Wait()

	if opens.Load() != 4 {
		t.Fatalf("expected 4 total opens, got %d", opens.Load())
	}
	if closes.Load() != 4 {
		t.Fatalf("expected 4 total closes, got %d", closes.Load())
	}
}

type countingCloseFile struct {
	stubPrewarmFile
	closes *atomic.Int32
}

func (f *countingCloseFile) Close() error {
	f.closes.Add(1)
	return nil
}

func TestLeasePrewarmerSaturationSkipsWithoutBlocking(t *testing.T) {
	t.Parallel()

	entered := make(chan int, 2)
	release := make(chan struct{})
	var closes atomic.Int32

	opener := stubPrewarmOpener{fn: func(_ context.Context, file *models.MediaFile) (mediasource.File, error) {
		entered <- file.ID
		<-release
		return &countingCloseFile{closes: &closes}, nil
	}}

	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{
		MaxConcurrency: 2,
		Timeout:        5 * time.Second,
	})

	f1 := &models.MediaFile{ID: 1, FilePath: "storage://loc/1"}
	f2 := &models.MediaFile{ID: 2, FilePath: "storage://loc/2"}
	f3 := &models.MediaFile{ID: 3, FilePath: "storage://loc/3"}

	if !prewarmer.Prewarm(t.Context(), f1) {
		t.Fatal("expected f1 to acquire slot 1")
	}
	if !prewarmer.Prewarm(t.Context(), f2) {
		t.Fatal("expected f2 to acquire slot 2")
	}

	// Wait until both slots are actively inside the opener.
	<-entered
	<-entered

	// Third distinct file must drop/skip immediately without blocking.
	if prewarmer.Prewarm(t.Context(), f3) {
		t.Fatal("expected f3 to be skipped when semaphore is saturated")
	}

	close(release)
	prewarmer.Wait()

	// Skipped file must not be poisoned in cooldown; once capacity frees up it runs.
	if !prewarmer.Prewarm(t.Context(), f3) {
		t.Fatal("expected previously saturated f3 to succeed after slots free up")
	}
	<-entered
	prewarmer.Wait()

	if closes.Load() != 3 {
		t.Fatalf("expected 3 closed handles, got %d", closes.Load())
	}
}

func TestLeasePrewarmerNilAndInvalidInputs(t *testing.T) {
	t.Parallel()

	var nilPrewarmer *LeasePrewarmer
	if nilPrewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 1, FilePath: "storage://a"}) {
		t.Fatal("nil prewarmer must return false")
	}
	nilPrewarmer.Wait()

	noOpener := NewLeasePrewarmer(nil, LeasePrewarmerConfig{})
	if noOpener.Prewarm(t.Context(), &models.MediaFile{ID: 1, FilePath: "storage://a"}) {
		t.Fatal("nil opener must return false")
	}

	var nilCoord *Coordinator
	if _, err := nilCoord.OpenForPrewarm(t.Context(), &models.MediaFile{ID: 1}); !errors.Is(err, storagesource.ErrSourceUnavailable) {
		t.Fatalf("expected ErrSourceUnavailable from nil Coordinator, got %v", err)
	}
	if _, err := (PlaybackPrewarmOpener{}).OpenForPrewarm(t.Context(), &models.MediaFile{ID: 1}); !errors.Is(err, storagesource.ErrSourceUnavailable) {
		t.Fatalf("expected ErrSourceUnavailable from empty PlaybackPrewarmOpener, got %v", err)
	}

	opener := stubPrewarmOpener{fn: func(_ context.Context, _ *models.MediaFile) (mediasource.File, error) {
		t.Error("opener must not be called for invalid inputs")
		return nil, nil
	}}
	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{})

	if prewarmer.Prewarm(t.Context(), nil) {
		t.Fatal("nil file must return false")
	}
	if prewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 0, FilePath: "storage://a"}) {
		t.Fatal("zero file ID must return false")
	}
	if prewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 1, FilePath: "   "}) {
		t.Fatal("blank file path must return false")
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if prewarmer.Prewarm(canceledCtx, &models.MediaFile{ID: 1, FilePath: "storage://a"}) {
		t.Fatal("already canceled context must return false")
	}
	prewarmer.Wait()
}

func TestLeasePrewarmerCancellationAndErrors(t *testing.T) {
	t.Parallel()

	partialFile := &stubPrewarmFile{}
	started := make(chan struct{})
	var callNum atomic.Int32
	opener := stubPrewarmOpener{fn: func(ctx context.Context, _ *models.MediaFile) (mediasource.File, error) {
		switch callNum.Add(1) {
		case 1:
			return nil, errors.New("plugin unavailable")
		case 2:
			return partialFile, errors.New("partial open error")
		case 3:
			return nil, nil
		default:
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}}

	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{
		MaxConcurrency: 2,
		Timeout:        5 * time.Second,
	})

	if !prewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 1, FilePath: "storage://err"}) {
		t.Fatal("expected error case to schedule")
	}
	prewarmer.Wait()

	if !prewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 2, FilePath: "storage://partial"}) {
		t.Fatal("expected partial handle case to schedule")
	}
	prewarmer.Wait()
	if partialFile.closed.Load() != 1 {
		t.Fatalf("expected partial handle to be closed even on error, got %d", partialFile.closed.Load())
	}

	if !prewarmer.Prewarm(t.Context(), &models.MediaFile{ID: 3, FilePath: "storage://nil-nil"}) {
		t.Fatal("expected nil-nil case to schedule")
	}
	prewarmer.Wait()

	cancelCtx, cancelRun := context.WithCancel(t.Context())
	if !prewarmer.Prewarm(cancelCtx, &models.MediaFile{ID: 4, FilePath: "storage://cancel"}) {
		t.Fatal("expected in-flight cancel case to schedule")
	}
	<-started
	cancelRun()
	prewarmer.Wait()
}

func TestLeasePrewarmerConcurrentRace(t *testing.T) {
	t.Parallel()

	var inFlight atomic.Int32
	var maxSeen atomic.Int32
	var opened atomic.Int32
	var closes atomic.Int32

	opener := stubPrewarmOpener{fn: func(_ context.Context, _ *models.MediaFile) (mediasource.File, error) {
		cur := inFlight.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		opened.Add(1)
		inFlight.Add(-1)
		return &countingCloseFile{closes: &closes}, nil
	}}

	prewarmer := NewLeasePrewarmer(opener, LeasePrewarmerConfig{
		MaxConcurrency: 2,
		Cooldown:       time.Minute,
	})

	var callers sync.WaitGroup
	for i := range 32 {
		callers.Add(1)
		go func(id int) {
			defer callers.Done()
			// Overlap file IDs to exercise concurrent cooldown deduplication.
			file := &models.MediaFile{ID: (id % 8) + 1, FilePath: "storage://loc/shared"}
			prewarmer.Prewarm(t.Context(), file)
		}(i)
	}
	callers.Wait()
	prewarmer.Wait()

	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded semaphore limit: max=%d", maxSeen.Load())
	}
	if opened.Load() == 0 {
		t.Fatal("expected at least one prewarm to run")
	}
	if opened.Load() != closes.Load() {
		t.Fatalf("handle leak: opened=%d closed=%d", opened.Load(), closes.Load())
	}
}
