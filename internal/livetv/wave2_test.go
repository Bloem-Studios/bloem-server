package livetv

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestSearchGuideMatchesFieldsFiltersDisabledAndClampsLimit(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	store.channels["ch-on"] = Channel{ID: "ch-on", TunerID: "t1", Enabled: true}
	store.channels["ch-off"] = Channel{ID: "ch-off", TunerID: "t1", Enabled: false}

	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store.programs["p1"] = Program{
		ID: "p1", ChannelID: "ch-on", Start: base.Add(2 * time.Hour), Stop: base.Add(3 * time.Hour),
		Title: "Evening News", Subtitle: "World Update", Description: "Daily briefing", Genres: []string{"News"},
	}
	store.programs["p2"] = Program{
		ID: "p2", ChannelID: "ch-on", Start: base, Stop: base.Add(time.Hour),
		Title: "Premier League", Subtitle: "North London Derby", Description: "Live match", Genres: []string{"Sports", "Soccer"},
	}
	store.programs["p3"] = Program{
		ID: "p3", ChannelID: "ch-on", Start: base.Add(time.Hour), Stop: base.Add(2 * time.Hour),
		Title: "Documentary", Subtitle: "Ocean Deep", Description: "Rare soccer fish footage", Genres: []string{"Nature"},
	}
	store.programs["p4"] = Program{
		ID: "p4", ChannelID: "ch-off", Start: base, Stop: base.Add(time.Hour),
		Title: "Disabled Soccer Special", Description: "Should not appear", Genres: []string{"Soccer"},
	}

	svc := NewServiceWithStore(store)
	ctx := context.Background()

	// Blank query returns empty list without error.
	empty, err := svc.SearchGuide(ctx, "   ", time.Time{}, time.Time{}, 0)
	if err != nil {
		t.Fatalf("blank SearchGuide: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("blank query returned %d programs, want 0", len(empty))
	}

	// Case-insensitive match across title, subtitle, description, genres; disabled channel excluded; ordered by start_at ASC.
	matches, err := svc.SearchGuide(ctx, "SOCCER", time.Time{}, time.Time{}, 0)
	if err != nil {
		t.Fatalf("SearchGuide SOCCER: %v", err)
	}
	if len(matches) != 2 || matches[0].ID != "p2" || matches[1].ID != "p3" {
		t.Fatalf("matches = %+v, want [p2, p3]", matches)
	}

	// Subtitle match.
	subMatches, err := svc.SearchGuide(ctx, "world update", time.Time{}, time.Time{}, 0)
	if err != nil {
		t.Fatalf("SearchGuide subtitle: %v", err)
	}
	if len(subMatches) != 1 || subMatches[0].ID != "p1" {
		t.Fatalf("subtitle matches = %+v, want [p1]", subMatches)
	}

	// Time window filtering.
	windowed, err := svc.SearchGuide(ctx, "soccer", base.Add(90*time.Minute), base.Add(3*time.Hour), 0)
	if err != nil {
		t.Fatalf("SearchGuide windowed: %v", err)
	}
	if len(windowed) != 1 || windowed[0].ID != "p3" {
		t.Fatalf("windowed matches = %+v, want [p3]", windowed)
	}

	// Invalid window rejected.
	if _, err := svc.SearchGuide(ctx, "soccer", base.Add(2*time.Hour), base.Add(time.Hour), 0); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("invalid window err = %v, want ErrInvalidArgument", err)
	}

	// Default 50 / max 200 bounds.
	for i := 0; i < 230; i++ {
		id := fmt.Sprintf("bulk-%03d", i)
		store.programs[id] = Program{
			ID: id, ChannelID: "ch-on",
			Start: base.Add(time.Duration(i) * time.Minute),
			Stop:  base.Add(time.Duration(i+30) * time.Minute),
			Title: "BulkMatch Show",
		}
	}
	defaultBounded, err := svc.SearchGuide(ctx, "BulkMatch", time.Time{}, time.Time{}, 0)
	if err != nil || len(defaultBounded) != 50 {
		t.Fatalf("default limit len = %d, err = %v; want 50", len(defaultBounded), err)
	}
	maxBounded, err := svc.SearchGuide(ctx, "BulkMatch", time.Time{}, time.Time{}, 500)
	if err != nil || len(maxBounded) != 200 {
		t.Fatalf("max limit len = %d, err = %v; want 200", len(maxBounded), err)
	}
}

func TestEscapeLikePattern(t *testing.T) {
	t.Parallel()
	got := escapeLikePattern(`100%_test\match`)
	want := `100\%\_test\\match`
	if got != want {
		t.Fatalf("escapeLikePattern = %q, want %q", got, want)
	}
}

func TestDetectRecordingConflictsSlotMathAndIsolation(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	store.tuners["t1"] = Tuner{ID: "t1", Type: TunerTypeHDHomeRun, TunerCount: 2}
	store.tuners["t2"] = Tuner{ID: "t2", Type: TunerTypeXtream, TunerCount: 0} // defaults to 1
	store.channels["ch1"] = Channel{ID: "ch1", TunerID: "t1", Enabled: true}
	store.channels["ch2"] = Channel{ID: "ch2", TunerID: "t1", Enabled: true}
	store.channels["ch3"] = Channel{ID: "ch3", TunerID: "t2", Enabled: true}

	base := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	// Back-to-back recordings on t1: [18:00, 19:00] and [19:00, 20:00].
	store.recordings["r1"] = Recording{ID: "r1", ChannelID: "ch1", Status: "scheduled", Start: base, Stop: base.Add(time.Hour)}
	store.recordings["r2"] = Recording{ID: "r2", ChannelID: "ch2", Status: "recording", Start: base.Add(time.Hour), Stop: base.Add(2 * time.Hour)}
	// Cancelled/completed/failed on t1 must be ignored.
	store.recordings["r-cancel"] = Recording{ID: "r-cancel", ChannelID: "ch1", Status: "cancelled", Start: base, Stop: base.Add(2 * time.Hour)}
	store.recordings["r-done"] = Recording{ID: "r-done", ChannelID: "ch2", Status: "completed", Start: base, Stop: base.Add(2 * time.Hour)}
	store.recordings["r-fail"] = Recording{ID: "r-fail", ChannelID: "ch1", Status: "failed", Start: base, Stop: base.Add(2 * time.Hour)}
	// Different tuner (t2) recording must not affect t1, but does saturate t2 (default limit 1).
	store.recordings["r-xt"] = Recording{ID: "r-xt", ChannelID: "ch3", Status: "scheduled", Start: base.Add(30 * time.Minute), Stop: base.Add(90 * time.Minute)}

	svc := NewServiceWithStore(store)
	ctx := context.Background()

	// On 2-tuner t1, back-to-back r1 + r2 have peak concurrency 1 (< 2) during [18:00, 20:00].
	check1, err := svc.DetectRecordingConflicts(ctx, "ch1", base, base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("DetectRecordingConflicts back-to-back: %v", err)
	}
	if check1.HasConflict || check1.SlotLimit != 2 || check1.OverlappingCount != 1 || check1.ConflictWarning != nil {
		t.Fatalf("back-to-back check = %+v, want no conflict peak=1 limit=2", check1)
	}

	// Add a simultaneous recording on t1 overlapping r1 during [18:30, 19:00] -> peak=2 >= 2 (CONFLICT).
	store.recordings["r3"] = Recording{ID: "r3", ChannelID: "ch2", Status: "scheduled", Start: base.Add(30 * time.Minute), Stop: base.Add(90 * time.Minute)}
	check2, err := svc.DetectRecordingConflicts(ctx, "ch1", base, base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("DetectRecordingConflicts overloaded: %v", err)
	}
	if !check2.HasConflict || check2.SlotLimit != 2 || check2.OverlappingCount != 2 || check2.ConflictWarning == nil {
		t.Fatalf("overloaded check = %+v, want conflict peak=2 limit=2", check2)
	}
	if len(check2.OverlappingIDs) != 3 {
		// r1+r3 overload [18:30,19:00] and r2+r3 overload [19:00,19:30], so all three participate.
		t.Fatalf("overloaded IDs = %v, want [r1 r2 r3]", check2.OverlappingIDs)
	}

	// Excluding r3 drops peak back to 1 (< 2).
	checkExcl, err := svc.DetectRecordingConflictsExcluding(ctx, "ch1", base, base.Add(2*time.Hour), "r3")
	if err != nil {
		t.Fatalf("DetectRecordingConflictsExcluding: %v", err)
	}
	if checkExcl.HasConflict || checkExcl.OverlappingCount != 1 {
		t.Fatalf("excluded check = %+v, want no conflict", checkExcl)
	}

	// Xtream tuner t2 with TunerCount=0 defaults to slot_limit=1 -> r-xt causes conflict.
	checkXt, err := svc.DetectRecordingConflicts(ctx, "ch3", base, base.Add(time.Hour))
	if err != nil {
		t.Fatalf("DetectRecordingConflicts xtream: %v", err)
	}
	if !checkXt.HasConflict || checkXt.SlotLimit != 1 || checkXt.OverlappingCount != 1 || len(checkXt.OverlappingIDs) != 1 || checkXt.OverlappingIDs[0] != "r-xt" {
		t.Fatalf("xtream check = %+v", checkXt)
	}
}

func TestWave2NilStoreGuards(t *testing.T) {
	t.Parallel()
	svc := NewService(nil)
	ctx := context.Background()
	if _, err := svc.SearchGuide(ctx, "news", time.Time{}, time.Time{}, 10); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("SearchGuide nil store = %v, want ErrNotConfigured", err)
	}
	if _, err := svc.ProbeChannel(ctx, "ch1"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("ProbeChannel nil store = %v, want ErrNotConfigured", err)
	}
	if _, err := svc.DetectRecordingConflicts(ctx, "ch1", time.Now(), time.Now().Add(time.Hour)); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("DetectRecordingConflicts nil store = %v, want ErrNotConfigured", err)
	}
	if snap := svc.ChannelHealthSnapshot(); len(snap) != 0 {
		t.Fatalf("ChannelHealthSnapshot on nil store = %+v, want empty", snap)
	}
}
