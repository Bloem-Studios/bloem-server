package bloeminsights

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// insertAttempt stores a live playback attempt for session whose current
// plan carries media (omitted when empty), as Silo's planner stores it.
func insertAttempt(t *testing.T, pool *pgxpool.Pool, session, media string) {
	t.Helper()
	ctx := context.Background()
	var account, folder, file int
	if err := pool.QueryRow(ctx, `INSERT INTO users(username, role) VALUES ($1, 'user') RETURNING id`, "insights-"+uuid.NewString()).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type, name) VALUES ('movies', $1) RETURNING id`, "insights-"+uuid.NewString()).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO media_files(media_folder_id, file_path) VALUES ($1, $2) RETURNING id`, folder, "/insights/"+uuid.NewString()+".mkv").Scan(&file); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM playback_v3_attempts WHERE session_id = $1::uuid`, session)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, folder)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, account)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO playback_v3_attempts
		(playback_attempt_id, session_id, user_id, profile_id, requested_media_file_id, effective_media_file_id,
		 current_plan_id, current_plan, normalized_request, expires_at)
		VALUES ($1, $2::uuid, $3, 'p1', $4, $4, 'plan-1', $5::jsonb, '{}', NOW() + interval '1 hour')`,
		uuid.NewString(), session, account, file, planJSON(media)); err != nil {
		t.Fatal(err)
	}
}

func planJSON(media string) string {
	if media == "" {
		return `{"plan_id":"plan-1"}`
	}
	return `{"plan_id":"plan-1","media_transport":"` + media + `"}`
}

// replan switches the session's current plan to media, as a replan does.
func replan(t *testing.T, pool *pgxpool.Pool, session, media string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE playback_v3_attempts SET current_plan = $2::jsonb, updated_at = NOW()
		WHERE session_id = $1::uuid`, session, planJSON(media)); err != nil {
		t.Fatal(err)
	}
}

func readMediaTransport(t *testing.T, pool *pgxpool.Pool, session string) string {
	t.Helper()
	var media string
	if err := pool.QueryRow(context.Background(), `SELECT media_transport FROM bloem_stream_records WHERE session_id = $1`, session).Scan(&media); err != nil {
		t.Fatal(err)
	}
	return media
}

// A Direct play reads Direct from its start, before any media request and
// long before its end-of-play facts; a fallback replan to regular flips it
// and marks the change; a replan back flips it again; the stop's facts
// then overwrite the class with full detail.
func TestLiveDirectPlanFollowsReplansUntilEndFacts(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	session := uuid.NewString()
	insertAttempt(t, pool, session, "direct")
	observer := NewObserver(store, nil, nil, nil)

	observer.apply(ctx, startedEvent(session, 1))
	row, ok := readRecord(t, store, session)
	if !ok || row.viewerTransport != string(TransportUDP) || row.transportChanged || row.endedAt != nil {
		t.Fatalf("live direct row = %+v ok = %v, want udp (Direct) before the end", row, ok)
	}
	if media := readMediaTransport(t, pool, session); media != "direct" {
		t.Fatalf("media_transport = %q, want direct", media)
	}

	// The fallback: the plan goes regular, and the next media request comes
	// over TCP.
	replan(t, pool, session, "regular")
	observer.NoteMediaRequest(session, RequestFacts{Proto: "HTTP/2.0", At: time.Now()})
	observer.flushPlans(ctx)
	row, _ = readRecord(t, store, session)
	if row.viewerTransport != string(TransportTCP) || !row.transportChanged {
		t.Fatalf("after the fallback replan row = %+v, want tcp and transport_changed", row)
	}
	if media := readMediaTransport(t, pool, session); media != "regular" {
		t.Fatalf("media_transport after fallback = %q, want regular", media)
	}

	// A pause while regular keeps the change and the regular class.
	paused := startedEvent(session, 2)
	paused.State = "paused"
	observer.apply(ctx, paused)
	row, _ = readRecord(t, store, session)
	if !row.transportChanged || row.viewerTransport != string(TransportTCP) {
		t.Fatalf("a pause after the fallback = %+v, want transport_changed kept and tcp", row)
	}

	replan(t, pool, session, "direct")
	observer.NoteMediaRequest(session, RequestFacts{Proto: "HTTP/3.0", At: time.Now()})
	observer.flushPlans(ctx)
	row, _ = readRecord(t, store, session)
	if row.viewerTransport != string(TransportUDP) || !row.transportChanged {
		t.Fatalf("after the replan back to direct row = %+v, want udp and transport_changed", row)
	}

	summary := &FactsSummary{
		Latest:  RequestFacts{Proto: "HTTP/1.1", Edge: &EdgeHop{Name: "ams-1", Latitude: 52.37, Longitude: 4.89, ViewerProto: "h1"}, CFColo: "AMS"},
		Counts:  map[Transport]int64{TransportTCP: 9, TransportUDP: 2},
		Changed: true,
	}
	if err := store.ApplyLifecycle(ctx, stoppedEvent(session, 3, lifecycleBase.Add(time.Hour)), nil, summary); err != nil {
		t.Fatal(err)
	}
	row, _ = readRecord(t, store, session)
	if row.endedAt == nil || row.viewerTransport != string(TransportTCP) || row.viewerProto != "h1" || row.serverProto != "HTTP/1.1" ||
		row.edgeName != "ams-1" || row.cfColo != "AMS" || !row.transportChanged {
		t.Fatalf("stopped row = %+v, want the facts' tcp majority with full detail", row)
	}

	// An ended record no longer follows the plan.
	replan(t, pool, session, "regular")
	observer.NoteMediaRequest(session, RequestFacts{Proto: "HTTP/3.0", At: time.Now()})
	observer.flushPlans(ctx)
	if row, _ = readRecord(t, store, session); row.viewerTransport != string(TransportTCP) {
		t.Fatalf("a plan read after the stop changed the ended record: %+v", row)
	}
}

// A regular plan keeps the facts' derivation: unknown at start, the latest
// request's class on a later event, and never a change by itself.
func TestLiveRegularPlanKeepsFactsDerivation(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	session := uuid.NewString()
	insertAttempt(t, pool, session, "")
	facts := NewMemoryFactsStore(time.Hour, nil)
	observer := NewObserver(store, nil, facts, nil)

	observer.apply(ctx, startedEvent(session, 1))
	row, _ := readRecord(t, store, session)
	if row.viewerTransport != string(TransportUnknown) || row.transportChanged {
		t.Fatalf("live regular row at start = %+v, want unknown", row)
	}
	if media := readMediaTransport(t, pool, session); media != "regular" {
		t.Fatalf("media_transport = %q, want regular for a plan without the field", media)
	}

	_ = facts.Record(ctx, session, RequestFacts{Proto: "HTTP/2.0", At: time.Now()})
	observer.NoteMediaRequest(session, RequestFacts{Proto: "HTTP/2.0", At: time.Now()})
	observer.flushPlans(ctx)
	paused := startedEvent(session, 2)
	paused.State = "paused"
	observer.apply(ctx, paused)
	row, _ = readRecord(t, store, session)
	if row.viewerTransport != string(TransportTCP) || row.transportChanged || row.serverProto != "HTTP/2.0" {
		t.Fatalf("live regular row after a request = %+v, want tcp from the facts and no change", row)
	}
}

// Sessions with no plan (Jellyfin, Audiobookshelf, an id that is not a
// playback session) are left alone, and one bad id does not stop the rest.
func TestPlanFlushSkipsSessionsWithoutAPlan(t *testing.T) {
	pool := testPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	planned := uuid.NewString()
	insertAttempt(t, pool, planned, "direct")
	observer := NewObserver(store, nil, nil, nil)
	for _, id := range []string{"jellyfin-session", planned} {
		if err := store.ApplyLifecycle(ctx, startedEvent(id, 1), nil, nil); err != nil {
			t.Fatal(err)
		}
		observer.NoteMediaRequest(id, RequestFacts{Proto: "HTTP/3.0", At: time.Now()})
	}
	observer.NoteMediaRequest(uuid.NewString(), RequestFacts{Proto: "HTTP/3.0", At: time.Now()})
	observer.flushPlans(ctx)
	if row, _ := readRecord(t, store, "jellyfin-session"); row.viewerTransport != string(TransportUnknown) {
		t.Fatalf("a session without a plan = %+v, want it untouched", row)
	}
	if row, _ := readRecord(t, store, planned); row.viewerTransport != string(TransportUDP) {
		t.Fatalf("the planned direct session = %+v, want udp", row)
	}
}
