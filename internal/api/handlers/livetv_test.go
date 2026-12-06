package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/livetv"
)

type fakeLiveTVStore struct {
	tuners          []livetv.Tuner
	programs        []livetv.Program
	lastGuideIDs    []string
	listGuideCalled bool
}

func (s *fakeLiveTVStore) GetRecording(context.Context, string) (*livetv.Recording, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) GetSeriesRule(context.Context, string) (*livetv.SeriesRule, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ListTuners(context.Context) ([]livetv.Tuner, error) {
	return s.tuners, nil
}
func (s *fakeLiveTVStore) GetTuner(context.Context, string) (*livetv.Tuner, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CreateTuner(context.Context, *livetv.Tuner) (*livetv.Tuner, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) DeleteTuner(context.Context, string) error { return nil }
func (s *fakeLiveTVStore) ReplaceChannelsForTuner(context.Context, string, []livetv.Channel) error {
	return nil
}
func (s *fakeLiveTVStore) ListChannels(context.Context, string) ([]livetv.Channel, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) GetChannel(context.Context, string) (*livetv.Channel, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) UpdateChannel(context.Context, string, livetv.ChannelPatch) (*livetv.Channel, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ListGuideSources(context.Context, bool) ([]livetv.GuideSource, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) GetGuideSource(context.Context, string) (*livetv.GuideSource, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CreateGuideSource(context.Context, *livetv.GuideSource) (*livetv.GuideSource, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) UpdateGuideSource(context.Context, *livetv.GuideSource) (*livetv.GuideSource, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) DeleteGuideSource(context.Context, string) error { return nil }
func (s *fakeLiveTVStore) SetGuideSourceSyncStatus(context.Context, string, string, string, *time.Time, *time.Time) error {
	return nil
}
func (s *fakeLiveTVStore) UpsertPrograms(context.Context, string, []livetv.Program) error {
	return nil
}
func (s *fakeLiveTVStore) ListGuide(_ context.Context, channelIDs []string, _, _ time.Time) ([]livetv.Program, error) {
	s.listGuideCalled = true
	s.lastGuideIDs = append([]string(nil), channelIDs...)
	if len(channelIDs) == 0 {
		return s.programs, nil
	}
	want := make(map[string]struct{}, len(channelIDs))
	for _, id := range channelIDs {
		want[id] = struct{}{}
	}
	var out []livetv.Program
	for _, p := range s.programs {
		if _, ok := want[p.ChannelID]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}
func (s *fakeLiveTVStore) GetProgram(context.Context, string) (*livetv.Program, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ListUpcomingPrograms(context.Context, time.Time) ([]livetv.Program, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ActiveSessionTunerIndices(context.Context, string) ([]int, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CreateSession(context.Context, livetv.SessionCreate) (*livetv.LiveSession, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) GetSession(context.Context, string) (*livetv.LiveSession, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ReleaseSession(context.Context, string) (*livetv.LiveSession, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) TouchSession(context.Context, string) error { return nil }
func (s *fakeLiveTVStore) ReleaseSessionsLastSeenBefore(context.Context, time.Time) ([]livetv.LiveSession, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) ListRecordings(context.Context, string) ([]livetv.Recording, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CreateRecording(context.Context, *livetv.Recording) (*livetv.Recording, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) UpdateRecording(context.Context, *livetv.Recording) (*livetv.Recording, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CancelRecording(context.Context, string) (*livetv.Recording, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) RecordingExists(context.Context, string, string) (bool, error) {
	return false, nil
}
func (s *fakeLiveTVStore) ListActiveRecordingPairs(context.Context) (map[string]struct{}, error) {
	return map[string]struct{}{}, nil
}
func (s *fakeLiveTVStore) FailDueRecordings(context.Context, time.Time, string) (int, error) {
	return 0, nil
}
func (s *fakeLiveTVStore) ListSeriesRules(context.Context) ([]livetv.SeriesRule, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) CreateSeriesRule(context.Context, *livetv.SeriesRule) (*livetv.SeriesRule, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) DeleteSeriesRule(context.Context, string) error { return nil }

func TestLiveTVHandlerListTuners(t *testing.T) {
	svc := livetv.NewServiceWithStore(&fakeLiveTVStore{
		tuners: []livetv.Tuner{{ID: "t1", Type: livetv.TunerTypeHDHomeRun, DeviceID: "abc", Status: "ready"}},
	})
	h := NewLiveTVHandler(svc)
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/tuners", nil)
	rec := httptest.NewRecorder()
	h.HandleListTuners(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Tuners []livetv.Tuner `json:"tuners"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Tuners) != 1 || body.Tuners[0].DeviceID != "abc" {
		t.Fatalf("unexpected body: %+v", body)
	}
}

func TestLiveTVHandlerGetProgramNotFound(t *testing.T) {
	svc := livetv.NewServiceWithStore(&fakeLiveTVStore{})
	h := NewLiveTVHandler(svc)
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/programs/missing", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("programId", "missing")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.HandleGetProgram(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %s", rec.Code, rec.Body.String())
	}
}

func TestLiveTVHandlerListGuideOmittedAndFilteredChannels(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	store := &fakeLiveTVStore{
		programs: []livetv.Program{
			{ID: "p1", ChannelID: "ch1", Title: "News", Start: now, Stop: now.Add(time.Hour)},
			{ID: "p2", ChannelID: "ch2", Title: "Sports", Start: now, Stop: now.Add(time.Hour)},
			{ID: "p3", ChannelID: "ch3", Title: "Drama", Start: now, Stop: now.Add(time.Hour)},
		},
	}
	svc := livetv.NewServiceWithStore(store)
	h := NewLiveTVHandler(svc)

	// Omitted channels returns all enabled-channel programs without URI bloat.
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/guide?start=2026-09-19T12:00:00Z&end=2026-09-19T18:00:00Z", nil)
	rec := httptest.NewRecorder()
	h.HandleListGuide(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("omitted channels status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !store.listGuideCalled || len(store.lastGuideIDs) != 0 {
		t.Fatalf("expected empty channelIDs when omitted, got %v", store.lastGuideIDs)
	}
	var all livetv.GuideResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil {
		t.Fatalf("decode omitted guide: %v", err)
	}
	if len(all.Programs) != 3 {
		t.Fatalf("omitted guide programs = %d, want 3", len(all.Programs))
	}

	// Explicit channels filters and deduplicates as expected.
	req2 := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/guide?channels=ch1,%20ch2,ch1,&start=2026-09-19T12:00:00Z&end=2026-09-19T18:00:00Z", nil)
	rec2 := httptest.NewRecorder()
	h.HandleListGuide(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("filtered channels status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	if len(store.lastGuideIDs) != 2 || store.lastGuideIDs[0] != "ch1" || store.lastGuideIDs[1] != "ch2" {
		t.Fatalf("filtered channelIDs = %v, want [ch1 ch2]", store.lastGuideIDs)
	}
	var filtered livetv.GuideResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode filtered guide: %v", err)
	}
	if len(filtered.Programs) != 2 {
		t.Fatalf("filtered guide programs = %d, want 2", len(filtered.Programs))
	}
}
