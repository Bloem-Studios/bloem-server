package watchsync

// Bloem-owned tests for watched-history backfill re-queuing (bloem_history_backfill.go).

import (
	"context"
	"errors"
	"testing"
	"time"
)

type recordingBackfillRepo struct {
	Repository
	calls []struct {
		connectionID string
		cutoff       time.Time
		limit        int
	}
	requeued int64
	err      error
}

func (r *recordingBackfillRepo) RequeueStaleHistoryExports(
	_ context.Context,
	connectionID string,
	cutoff time.Time,
	limit int,
) (int64, error) {
	r.calls = append(r.calls, struct {
		connectionID string
		cutoff       time.Time
		limit        int
	}{connectionID: connectionID, cutoff: cutoff, limit: limit})
	return r.requeued, r.err
}

func TestRequeueBackfillExportsPolicies(t *testing.T) {
	now := time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)
	conn := Connection{ID: "conn-1", Provider: "pastime", UserID: 7, ProfileID: "profile-1"}

	t.Run("scheduled sync applies 24h cooldown and bounded limit", func(t *testing.T) {
		repo := &recordingBackfillRepo{requeued: 3}
		svc := &Service{repo: repo, now: func() time.Time { return now }}
		svc.requeueBackfillExports(t.Context(), conn, "scheduled")
		if len(repo.calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(repo.calls))
		}
		got := repo.calls[0]
		wantCutoff := now.Add(-24 * time.Hour)
		if got.connectionID != conn.ID || !got.cutoff.Equal(wantCutoff) || got.limit != scheduledHistoryBackfillLimit {
			t.Fatalf("call = %+v, want conn=%q cutoff=%v limit=%d", got, conn.ID, wantCutoff, scheduledHistoryBackfillLimit)
		}
	})

	t.Run("manual sync requeues immediately with larger limit", func(t *testing.T) {
		repo := &recordingBackfillRepo{requeued: 12}
		svc := &Service{repo: repo, now: func() time.Time { return now }}
		svc.requeueBackfillExports(t.Context(), conn, "manual")
		if len(repo.calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(repo.calls))
		}
		got := repo.calls[0]
		if got.connectionID != conn.ID || !got.cutoff.Equal(now) || got.limit != manualHistoryBackfillLimit {
			t.Fatalf("call = %+v, want conn=%q cutoff=%v limit=%d", got, conn.ID, now, manualHistoryBackfillLimit)
		}
	})

	t.Run("errors and empty connection IDs are non-fatal", func(t *testing.T) {
		repo := &recordingBackfillRepo{err: errors.New("db hiccup")}
		svc := &Service{repo: repo, now: func() time.Time { return now }}
		svc.requeueBackfillExports(t.Context(), conn, "scheduled")
		svc.requeueBackfillExports(t.Context(), Connection{}, "scheduled")
		if len(repo.calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(repo.calls))
		}
	})

	t.Run("nil pool on PostgresRepository returns zero without error", func(t *testing.T) {
		n, err := (&PostgresRepository{}).RequeueStaleHistoryExports(t.Context(), conn.ID, now, 10)
		if err != nil || n != 0 {
			t.Fatalf("got (%d, %v), want (0, nil)", n, err)
		}
	})
}
