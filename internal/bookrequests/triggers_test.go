package bookrequests

import (
	"context"
	"testing"
	"time"
)

func TestReconcileTrigger(t *testing.T) {
	t.Parallel()
	var s *Service
	s.SetReconcileTrigger(func() { t.Fatal("nil service must not run trigger") })
	s.triggerReconcile()

	svc := NewService(nil, nil)
	svc.triggerReconcile()

	called := 0
	svc.SetReconcileTrigger(func() { called++ })
	svc.triggerReconcile()
	svc.triggerReconcile()
	if called != 2 {
		t.Fatalf("expected 2 reconcile trigger calls, got %d", called)
	}
}

func TestLibraryScanTriggerCooldown(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	svc := NewService(nil, nil)
	svc.audiobookNow = func() time.Time { return now }
	svc.scanCooldown = 5 * time.Minute

	var calls []int
	svc.SetLibraryScanTrigger(func(_ context.Context, libraryID int) {
		calls = append(calls, libraryID)
	})

	ctx := context.Background()
	svc.triggerLibraryScan(ctx, 0)
	svc.triggerLibraryScan(ctx, -1)
	if len(calls) != 0 {
		t.Fatalf("invalid library IDs must not trigger scan, got %v", calls)
	}

	svc.triggerLibraryScan(ctx, 25)
	svc.triggerLibraryScan(ctx, 25)
	svc.triggerLibraryScan(ctx, 28)
	if len(calls) != 2 || calls[0] != 25 || calls[1] != 28 {
		t.Fatalf("expected per-library cooldown deduplication [25 28], got %v", calls)
	}

	now = now.Add(4*time.Minute + 59*time.Second)
	svc.triggerLibraryScan(ctx, 25)
	if len(calls) != 2 {
		t.Fatalf("scan within cooldown must be skipped, got %v", calls)
	}

	now = now.Add(1 * time.Second)
	svc.triggerLibraryScan(ctx, 25)
	if len(calls) != 3 || calls[2] != 25 {
		t.Fatalf("scan at cooldown expiry must fire, got %v", calls)
	}
}
