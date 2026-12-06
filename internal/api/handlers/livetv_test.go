package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/livetv"
)

type fakeLiveTVStore struct {
	tuners          []livetv.Tuner
	channels        []livetv.Channel
	programs        []livetv.Program
	recordings      []livetv.Recording
	lastGuideIDs    []string
	listGuideCalled bool
	lastSearchQuery string
	lastSearchLimit int
	nextRecID       int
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
func (s *fakeLiveTVStore) GetTuner(_ context.Context, id string) (*livetv.Tuner, error) {
	for i := range s.tuners {
		if s.tuners[i].ID == id {
			t := s.tuners[i]
			return &t, nil
		}
	}
	return nil, nil
}
func (s *fakeLiveTVStore) CreateTuner(context.Context, *livetv.Tuner) (*livetv.Tuner, error) {
	return nil, nil
}
func (s *fakeLiveTVStore) DeleteTuner(context.Context, string) error { return nil }
func (s *fakeLiveTVStore) ReplaceChannelsForTuner(context.Context, string, []livetv.Channel) error {
	return nil
}
func (s *fakeLiveTVStore) ListChannels(_ context.Context, tunerID string) ([]livetv.Channel, error) {
	if tunerID == "" {
		return s.channels, nil
	}
	var out []livetv.Channel
	for _, ch := range s.channels {
		if ch.TunerID == tunerID {
			out = append(out, ch)
		}
	}
	return out, nil
}
func (s *fakeLiveTVStore) GetChannel(_ context.Context, id string) (*livetv.Channel, error) {
	for i := range s.channels {
		if s.channels[i].ID == id {
			ch := s.channels[i]
			return &ch, nil
		}
	}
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
func (s *fakeLiveTVStore) SearchGuide(_ context.Context, query string, from, to time.Time, limit int) ([]livetv.Program, error) {
	s.lastSearchQuery = query
	s.lastSearchLimit = limit
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return []livetv.Program{}, nil
	}
	var out []livetv.Program
	for _, p := range s.programs {
		if !from.IsZero() && !p.Stop.After(from) {
			continue
		}
		if !to.IsZero() && !p.Start.Before(to) {
			continue
		}
		hay := strings.ToLower(p.Title + " " + p.Subtitle + " " + p.Description + " " + strings.Join(p.Genres, " "))
		if strings.Contains(hay, needle) {
			out = append(out, p)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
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
func (s *fakeLiveTVStore) ListRecordings(_ context.Context, status string) ([]livetv.Recording, error) {
	var out []livetv.Recording
	for _, rec := range s.recordings {
		if status == "" || rec.Status == status {
			out = append(out, rec)
		}
	}
	return out, nil
}
func (s *fakeLiveTVStore) CreateRecording(_ context.Context, rec *livetv.Recording) (*livetv.Recording, error) {
	s.nextRecID++
	created := *rec
	if created.ID == "" {
		created.ID = fmt.Sprintf("rec-%d", s.nextRecID)
	}
	if created.Status == "" {
		created.Status = "scheduled"
	}
	s.recordings = append(s.recordings, created)
	return &created, nil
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

func TestLiveTVHandlerSearchGuide(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := &fakeLiveTVStore{
		programs: []livetv.Program{
			{ID: "p1", ChannelID: "ch1", Title: "Championship Final", Genres: []string{"Sports"}, Start: now, Stop: now.Add(time.Hour)},
			{ID: "p2", ChannelID: "ch2", Title: "Evening News", Start: now.Add(time.Hour), Stop: now.Add(2 * time.Hour)},
		},
	}
	h := NewLiveTVHandler(livetv.NewServiceWithStore(store))

	// Blank query returns empty list and echoes empty query.
	recBlank := httptest.NewRecorder()
	h.HandleSearchGuide(recBlank, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/guide/search?q=%20", nil))
	if recBlank.Code != http.StatusOK {
		t.Fatalf("blank status = %d, body = %s", recBlank.Code, recBlank.Body.String())
	}
	var blankResp livetv.GuideSearchResponse
	if err := json.Unmarshal(recBlank.Body.Bytes(), &blankResp); err != nil {
		t.Fatalf("decode blank: %v", err)
	}
	if len(blankResp.Programs) != 0 || blankResp.Query != "" {
		t.Fatalf("unexpected blank resp: %+v", blankResp)
	}

	// Matching query with valid window and limit.
	req := httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/guide/search?q=sports&from=2026-12-06T11:00:00Z&to=2026-12-06T15:00:00Z&limit=25", nil)
	rec := httptest.NewRecorder()
	h.HandleSearchGuide(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp livetv.GuideSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if resp.Query != "sports" || len(resp.Programs) != 1 || resp.Programs[0].ID != "p1" || store.lastSearchLimit != 25 {
		t.Fatalf("unexpected search resp: %+v (limit=%d)", resp, store.lastSearchLimit)
	}

	// Bad limit -> 400.
	recBad := httptest.NewRecorder()
	h.HandleSearchGuide(recBad, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/guide/search?q=sports&limit=0", nil))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("bad limit status = %d, want 400", recBad.Code)
	}
}

func TestLiveTVHandlerChannelHealthAndProbe(t *testing.T) {
	store := &fakeLiveTVStore{
		tuners: []livetv.Tuner{{ID: "t1", Type: livetv.TunerTypeHDHomeRun, TunerCount: 2}},
		channels: []livetv.Channel{
			{ID: "ch1", TunerID: "t1", Enabled: true, StreamURL: "http://169.254.169.254/latest/meta-data/"},
		},
	}
	h := NewLiveTVHandler(livetv.NewServiceWithStore(store))

	// Probe missing channel -> 404.
	reqMissing := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/livetv/admin/channels/missing/test", nil)
	rctxMissing := chi.NewRouteContext()
	rctxMissing.URLParams.Add("id", "missing")
	reqMissing = reqMissing.WithContext(context.WithValue(reqMissing.Context(), chi.RouteCtxKey, rctxMissing))
	recMissing := httptest.NewRecorder()
	h.HandleProbeChannel(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("missing probe status = %d, want 404", recMissing.Code)
	}

	// Probe blocked SSRF URL -> 200 with ok=false and updates health snapshot.
	reqProbe := httptest.NewRequest(http.MethodPost, "/api/bloem/v2/livetv/admin/channels/ch1/test", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "ch1")
	reqProbe = reqProbe.WithContext(context.WithValue(reqProbe.Context(), chi.RouteCtxKey, rctx))
	recProbe := httptest.NewRecorder()
	h.HandleProbeChannel(recProbe, reqProbe)
	if recProbe.Code != http.StatusOK {
		t.Fatalf("probe status = %d, body = %s", recProbe.Code, recProbe.Body.String())
	}
	var probeResp livetv.ChannelProbeResult
	if err := json.Unmarshal(recProbe.Body.Bytes(), &probeResp); err != nil {
		t.Fatalf("decode probe: %v", err)
	}
	if probeResp.OK || probeResp.ChannelID != "ch1" || probeResp.Status != livetv.ChannelHealthStatusDegraded {
		t.Fatalf("unexpected probe resp: %+v", probeResp)
	}

	// Health list reflects the failed probe.
	recHealth := httptest.NewRecorder()
	h.HandleListChannelHealth(recHealth, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/admin/channels/health", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("health list status = %d, body = %s", recHealth.Code, recHealth.Body.String())
	}
	var healthResp livetv.ChannelHealthListResponse
	if err := json.Unmarshal(recHealth.Body.Bytes(), &healthResp); err != nil {
		t.Fatalf("decode health list: %v", err)
	}
	if healthResp.Channels["ch1"].ConsecutiveFailures != 1 || healthResp.Channels["ch1"].Status != livetv.ChannelHealthStatusDegraded {
		t.Fatalf("unexpected health snapshot: %+v", healthResp.Channels)
	}
}

func TestLiveTVHandlerRecordingConflictsAndScheduleAdditiveWarning(t *testing.T) {
	store := &fakeLiveTVStore{
		tuners: []livetv.Tuner{{ID: "t1", Type: livetv.TunerTypeHDHomeRun, TunerCount: 1}},
		channels: []livetv.Channel{
			{ID: "ch1", TunerID: "t1", Enabled: true},
			{ID: "ch2", TunerID: "t1", Enabled: true},
		},
	}
	h := NewLiveTVHandler(livetv.NewServiceWithStore(store))

	// First recording: 201 Created with NO conflict_warning key.
	body1 := `{"channel_id":"ch1","start":"2026-12-06T20:00:00Z","stop":"2026-12-06T21:00:00Z","title":"Show A"}`
	rec1 := httptest.NewRecorder()
	h.HandleScheduleRecording(rec1, httptest.NewRequest(http.MethodPost, "/api/bloem/v2/livetv/recordings", strings.NewReader(body1)))
	if rec1.Code != http.StatusCreated {
		t.Fatalf("schedule 1 status = %d, body = %s", rec1.Code, rec1.Body.String())
	}
	if strings.Contains(rec1.Body.String(), "conflict_warning") {
		t.Fatalf("expected no conflict_warning on first recording, got %s", rec1.Body.String())
	}

	// Pre-check conflicts before scheduling overlapping Show B -> has_conflict=true.
	recCheck := httptest.NewRecorder()
	h.HandleCheckRecordingConflicts(recCheck, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/recordings/conflicts?channel_id=ch2&start=2026-12-06T20:30:00Z&stop=2026-12-06T21:30:00Z", nil))
	if recCheck.Code != http.StatusOK {
		t.Fatalf("check conflicts status = %d, body = %s", recCheck.Code, recCheck.Body.String())
	}
	var checkResp livetv.RecordingConflictCheckResponse
	if err := json.Unmarshal(recCheck.Body.Bytes(), &checkResp); err != nil {
		t.Fatalf("decode check: %v", err)
	}
	if !checkResp.HasConflict || checkResp.SlotLimit != 1 || checkResp.OverlappingCount != 1 || len(checkResp.OverlappingIDs) != 1 || checkResp.OverlappingIDs[0] != "rec-1" {
		t.Fatalf("unexpected conflict check: %+v", checkResp)
	}

	// Second overlapping recording still succeeds with 201 Created AND includes conflict_warning.
	body2 := `{"channel_id":"ch2","start":"2026-12-06T20:30:00Z","stop":"2026-12-06T21:30:00Z","title":"Show B"}`
	rec2 := httptest.NewRecorder()
	h.HandleScheduleRecording(rec2, httptest.NewRequest(http.MethodPost, "/api/bloem/v2/livetv/recordings", strings.NewReader(body2)))
	if rec2.Code != http.StatusCreated {
		t.Fatalf("schedule 2 status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	var schedResp livetv.ScheduleRecordingResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &schedResp); err != nil {
		t.Fatalf("decode schedule 2: %v", err)
	}
	if schedResp.ID != "rec-2" || schedResp.ConflictWarning == nil || schedResp.ConflictWarning.SlotLimit != 1 || schedResp.ConflictWarning.OverlappingCount != 1 {
		t.Fatalf("unexpected schedule 2 resp: %+v", schedResp)
	}

	// Missing query params on conflict check -> 400.
	recBad := httptest.NewRecorder()
	h.HandleCheckRecordingConflicts(recBad, httptest.NewRequest(http.MethodGet, "/api/bloem/v2/livetv/recordings/conflicts?channel_id=ch2", nil))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("missing start status = %d, want 400", recBad.Code)
	}
}
