package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// playbackFallbackFixture is one movie (or episode) with a primary file and,
// optionally, its hidden second copy under a fallback root of library 1. The
// version list the handler reads is fixed: whatever the preflight learns
// about the primary is never visible in it, as with a refetch that races the
// asynchronous folder mark.
type playbackFallbackFixture struct {
	handler  *PlaybackHandler
	sessions *playback.SessionManager
	tracker  *storagetrouble.Tracker
	store    userstore.UserStore
	primary  *models.MediaFile
	fallback *models.MediaFile
	// files is what the handler loads by id, versions the item's file list.
	files    map[int]*models.MediaFile
	versions []*models.MediaFile
	episode  bool
}

type playbackFallbackOptions struct {
	withoutFallback bool
	episode         bool
	// tracker installs a storage trouble tracker; the folder resolver stays
	// unset, so the preflight records nothing on its own.
	tracker bool
}

func newPlaybackFallbackFixture(t *testing.T, opts playbackFallbackOptions) *playbackFallbackFixture {
	t.Helper()
	primary := v3HandlerFixtureFile(t)
	primary.MediaFolderID = 1
	primary.EditionKey = "theatrical"
	copyValue := *primary
	fallback := &copyValue
	fallback.ID = 84
	fallback.EditionKey = ""
	fallback.FilePath = writePlaybackTestMediaFile(t, "movie.mp4")
	if opts.episode {
		primary.ContentID, primary.EpisodeID = "ep-1", "ep-1"
		fallback.ContentID, fallback.EpisodeID = "ep-1", "ep-1"
	}

	prevRoots, prevTrouble := fallbackroots.Default(), storagetrouble.Default()
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 1, Path: filepath.Dir(fallback.FilePath)}}))
	var tracker *storagetrouble.Tracker
	if opts.tracker {
		tracker = storagetrouble.New(storagetrouble.Options{
			Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: true} },
		})
	}
	storagetrouble.SetDefault(tracker)
	SetStorageFolderResolver(nil)
	t.Cleanup(func() {
		bloemStorageTrouble.wait()
		corroboration.wg.Wait()
		corroboration.reads.Wait()
		fallbackroots.SetDefault(prevRoots)
		storagetrouble.SetDefault(prevTrouble)
	})

	versions := []*models.MediaFile{primary}
	if !opts.withoutFallback {
		versions = append(versions, fallback)
	}
	sessions := playback.NewSessionManager(0, 0)
	files := map[int]*models.MediaFile{primary.ID: primary, fallback.ID: fallback}
	handler := newKeyedPlaybackHandler(sessions, mapPlaybackFileResolver{files: files})
	handler.ItemAccess = allowAllPlaybackItemAccess{}
	handler.SettingsRepo = &mutablePlaybackSettingsV3{values: map[string]string{}}
	handler.InstallationID = serviceInstallation
	if opts.episode {
		handler.EpisodeLookup = testEpisodeLookup{episode: &models.Episode{ContentID: "ep-1", SeriesID: "series-1"}}
	}
	store := newPlaybackTestStore(t)
	handler.StoreProvider = testUserStoreProvider{store: store}
	fx := &playbackFallbackFixture{handler: handler, sessions: sessions, tracker: tracker, store: store, primary: primary, fallback: fallback, files: files, episode: opts.episode}
	fx.setVersions(versions)
	return fx
}

// setVersions makes versions the item's file list.
func (fx *playbackFallbackFixture) setVersions(versions []*models.MediaFile) {
	fx.versions = versions
	if fx.episode {
		fx.handler.FileVersionFetcher = testPlaybackFileVersionFetcher{byEpisode: map[string][]*models.MediaFile{"ep-1": versions}}
	} else {
		fx.handler.FileVersionFetcher = testPlaybackFileVersionFetcher{byContent: map[string][]*models.MediaFile{"movie-1": versions}}
	}
}

// addPrimary adds another primary of the item, a copy of the first with its
// own id, edition and folder, listed before every other file so that list
// order never picks it out.
func (fx *playbackFallbackFixture) addPrimary(t *testing.T, id int, edition string) *models.MediaFile {
	t.Helper()
	value := *fx.primary
	file := &value
	file.ID = id
	file.EditionKey = edition
	file.FilePath = writePlaybackTestMediaFile(t, "movie.mp4")
	fx.files[id] = file
	fx.setVersions(append([]*models.MediaFile{file}, fx.versions...))
	return file
}

// primaryFolderInTrouble marks the primary's folder in trouble, as the
// preflight does once it has resolved a failing file's folder.
func (fx *playbackFallbackFixture) primaryFolderInTrouble() {
	fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.primary.FilePath)}, "eio")
}

func (fx *playbackFallbackFixture) start(t *testing.T, attemptID string) (playback.DecisionResponseV3, error) {
	t.Helper()
	return fx.startFile(t, fx.primary.ID, attemptID)
}

// startFile is the viewer's start naming fileID.
func (fx *playbackFallbackFixture) startFile(t *testing.T, fileID int, attemptID string) (playback.DecisionResponseV3, error) {
	t.Helper()
	request := v3HandlerStartRequest()
	request.FileID = fileID
	request.PlaybackAttemptID = attemptID
	response, err := fx.handler.StartPlaybackV2(newAuthorizedPlaybackContext(), PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request)
	if err == nil && response.SessionID != "" {
		fx.handler.waitForPlaybackStartSideEffectsV3(context.Background(), response.SessionID)
	}
	return response, err
}

func (fx *playbackFallbackFixture) startPlayable(t *testing.T, attemptID string) playback.DecisionResponseV3 {
	t.Helper()
	response, err := fx.start(t, attemptID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if response.PlaybackPlan == nil {
		t.Fatalf("start returned no plan: %#v", response)
	}
	return response
}

func requireEffectiveFile(t *testing.T, response playback.DecisionResponseV3, want int) {
	t.Helper()
	if response.PlaybackPlan == nil || response.PlaybackPlan.EffectiveMediaFileID != want {
		t.Fatalf("decision outcome %q terminal %+v plan %+v, want effective file %d", response.Outcome, response.Terminal, response.PlaybackPlan, want)
	}
}

func TestStartUsesFallbackWhenPrimaryFolderInTrouble(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	requireEffectiveFile(t, fx.startPlayable(t, "attempt-fallback-healthy"), fx.primary.ID)

	fx.primaryFolderInTrouble()
	response := fx.startPlayable(t, "attempt-fallback-trouble")
	requireEffectiveFile(t, response, fx.fallback.ID)
	if response.PlaybackPlan.RequestedMediaFileID != fx.primary.ID {
		t.Fatalf("requested file = %d, want the primary %d", response.PlaybackPlan.RequestedMediaFileID, fx.primary.ID)
	}
	record, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), response.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if record.RequestedMediaFileID != fx.primary.ID || record.EffectiveMediaFileID != fx.fallback.ID {
		t.Fatalf("stored attempt requested %d effective %d, want %d and %d", record.RequestedMediaFileID, record.EffectiveMediaFileID, fx.primary.ID, fx.fallback.ID)
	}
}

// The primary is gone from disk, and the version list still shows it present:
// the fallback is found without waiting for the missing mark to be read back.
func TestStartUsesFallbackWhenPrimaryMissing(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{})
	if err := os.Remove(fx.primary.FilePath); err != nil {
		t.Fatal(err)
	}
	requireEffectiveFile(t, fx.startPlayable(t, "attempt-fallback-missing"), fx.fallback.ID)
}

// A stat that fails with a storage errno is answered with the fallback in the
// same request, although the failure is not yet recorded anywhere: no folder
// resolver runs, so nothing marks the folder, and the version list still
// shows a present primary, which would hide the copy from findAlternateFiles.
func TestStartFallbackDoesNotWaitForTheFailureToBeRecorded(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	previousStat := playbackPreflightStat
	t.Cleanup(func() { playbackPreflightStat = previousStat })
	playbackPreflightStat = func(ctx context.Context, name string) (os.FileInfo, error) {
		if name == fx.primary.FilePath {
			return nil, &os.PathError{Op: "stat", Path: name, Err: syscall.EIO}
		}
		return os.Stat(name)
	}

	requireEffectiveFile(t, fx.startPlayable(t, "attempt-fallback-unrecorded"), fx.fallback.ID)
	if storagetrouble.InTrouble(fx.primary.ID, fx.primary.FilePath) {
		t.Fatal("the primary's failure was recorded; this test needs it unrecorded")
	}
}

func TestStartWithoutFallbackIs503(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, withoutFallback: true})
	fx.primaryFolderInTrouble()

	_, err := fx.start(t, "attempt-no-fallback")
	var op *PlaybackOperationError
	if !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable || op.Code != "source_unavailable" || op.RetryAfter != 5 {
		t.Fatalf("start error = %#v, want 503 source_unavailable with Retry-After 5", err)
	}

	// A fallback whose own storage is down is no way out either.
	fx = newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	fx.primaryFolderInTrouble()
	fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.fallback.FilePath)}, "enotconn")
	if _, err := fx.start(t, "attempt-fallback-down"); !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable {
		t.Fatalf("start with the fallback down too = %#v, want 503", err)
	}

	// A missing primary whose copy's storage is down may come back: 503.
	fx = newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	if err := os.Remove(fx.primary.FilePath); err != nil {
		t.Fatal(err)
	}
	fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.fallback.FilePath)}, "enotconn")
	if _, err := fx.start(t, "attempt-missing-fallback-down"); !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable {
		t.Fatalf("missing primary with the fallback down = %#v, want 503", err)
	}

	// A missing primary with no copy keeps Silo's 404.
	fx = newPlaybackFallbackFixture(t, playbackFallbackOptions{withoutFallback: true})
	if err := os.Remove(fx.primary.FilePath); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.start(t, "attempt-missing-no-fallback"); !errors.As(err, &op) || op.Status != http.StatusNotFound {
		t.Fatalf("missing primary without a fallback = %#v, want 404", err)
	}
}

// A fallback copy the viewer may not play (here: above the quality ceiling)
// is no way out.
func TestStartFallbackKeepsAccessChecks(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	fx.fallback.Resolution = "2160p"
	fx.primaryFolderInTrouble()
	filter := AccessFilterFromContext(newAuthorizedPlaybackContext(), "")
	filter.MaxPlaybackQuality = "1080p"
	if got, err := fx.handler.bloemFallbackFor(context.Background(), fx.primary, filter); got != nil || err != nil {
		t.Fatalf("fallback above the quality ceiling = %+v (%v), want none", got, err)
	}
	filter.MaxPlaybackQuality = ""
	if got, err := fx.handler.bloemFallbackFor(context.Background(), fx.primary, filter); err != nil || got == nil || got.ID != fx.fallback.ID {
		t.Fatalf("fallback without a ceiling = %+v (%v), want file %d", got, err, fx.fallback.ID)
	}
}

func failureReplanV3(started playback.DecisionResponseV3, id string) playback.ReplanRequestV3 {
	startRequest := v3HandlerStartRequest()
	currentKey := playback.PlanAttemptKeyV3(*started.PlaybackPlan, startRequest.ClientPlaybackContext.Output.OutputContextID, nil)
	return playback.ReplanRequestV3{
		ProtocolVersion:       playback.ProtocolV3,
		Operation:             playback.ReplanOperationFailureRecoveryV3,
		PlaybackAttemptID:     startRequest.PlaybackAttemptID,
		ReplanRequestID:       id,
		FailedPlanID:          started.PlaybackPlan.PlanID,
		PlanAttemptID:         "plan-attempt-" + id,
		PlanAttemptKey:        currentKey,
		AttemptedPlanKeys:     []string{currentKey},
		AttemptCount:          1,
		PositionSeconds:       12,
		Failure:               playback.FailureV3{Classification: "network_error"},
		Capabilities:          startRequest.Capabilities,
		ClientPlaybackContext: startRequest.ClientPlaybackContext,
	}
}

func TestReplanSwitchesToFallback(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
	requireEffectiveFile(t, started, fx.primary.ID)

	fx.primaryFolderInTrouble()
	replanned := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, failureReplanV3(started, "fallback-replan-0001"))
	requireEffectiveFile(t, replanned, fx.fallback.ID)
	record, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), started.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if record.RequestedMediaFileID != fx.primary.ID || record.EffectiveMediaFileID != fx.fallback.ID {
		t.Fatalf("stored attempt requested %d effective %d, want %d and %d", record.RequestedMediaFileID, record.EffectiveMediaFileID, fx.primary.ID, fx.fallback.ID)
	}
}

// The session plays the fallback, the fallback's storage fails and the
// primary has recovered: the replan goes back to the primary.
func TestReplanFromFailedFallbackReturnsToRecoveredPrimary(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	fx.primaryFolderInTrouble()
	started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
	requireEffectiveFile(t, started, fx.fallback.ID)

	fx.tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(fx.tracker)
	fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.fallback.FilePath)}, "enotconn")
	replanned := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, failureReplanV3(started, "fallback-replan-back-0001"))
	requireEffectiveFile(t, replanned, fx.primary.ID)
}

// Without a fallback, an unavailable source decides no replan: the answer is
// a retryable 503, nothing is stored, and the same request runs again later.
func TestReplanWithoutFallbackIsRetryable(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, withoutFallback: true})
	started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
	before, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), started.SessionID)
	if err != nil {
		t.Fatal(err)
	}

	fx.primaryFolderInTrouble()
	replan := failureReplanV3(started, "no-fallback-replan-0001")
	body, err := json.Marshal(replan)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fx.handler.ReplanPlaybackV2(newAuthorizedPlaybackContext(), PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation},
		started.SessionID, PlaybackReplanCommand{Request: replan, Digest: ReplanDigestV3(body)})
	var op *PlaybackOperationError
	if !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable || op.RetryAfter <= 0 {
		t.Fatalf("replan error = %#v, want a retryable 503 with Retry-After", err)
	}
	after, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), started.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if after.CurrentReplanRequestID != before.CurrentReplanRequestID || after.CurrentPlanID != before.CurrentPlanID {
		t.Fatalf("an unavailable source stored a replan decision: before %q/%q after %q/%q",
			before.CurrentReplanRequestID, before.CurrentPlanID, after.CurrentReplanRequestID, after.CurrentPlanID)
	}

	// Once the storage is back, the same request runs again and is decided
	// by the planner (the failed route is excluded, so it may be refused).
	storagetrouble.SetDefault(storagetrouble.New(storagetrouble.Options{}))
	decision := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, replan)
	if decision.Terminal != nil && decision.Terminal.Reason == playbackSourceUnavailableCode {
		t.Fatalf("replan after recovery = %+v, want it planned", decision.Terminal)
	}
}

func TestFallbackNeverSavedAsPreference(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	ctx := context.Background()

	requireEffectiveFile(t, fx.startPlayable(t, "attempt-pref-healthy"), fx.primary.ID)
	pref, err := fx.store.GetSeriesPlaybackPreference(ctx, "profile-1", "movie-1")
	if err != nil || pref == nil || pref.FileID != fx.primary.ID {
		t.Fatalf("healthy start saved %+v (%v), want the primary %d", pref, err, fx.primary.ID)
	}

	fx.primaryFolderInTrouble()
	requireEffectiveFile(t, fx.startPlayable(t, "attempt-pref-fallback"), fx.fallback.ID)
	pref, err = fx.store.GetSeriesPlaybackPreference(ctx, "profile-1", "movie-1")
	if err != nil || pref == nil || pref.FileID != fx.primary.ID {
		t.Fatalf("fallback start saved %+v (%v), want the primary %d kept", pref, err, fx.primary.ID)
	}

	// A copy the viewer started itself, because it was the only version
	// left, is not saved either.
	if err := fx.store.DeleteSeriesPlaybackPreference(ctx, "profile-1", "movie-1"); err != nil {
		t.Fatal(err)
	}
	request := v3HandlerStartRequest()
	request.FileID = fx.fallback.ID
	request.PlaybackAttemptID = "attempt-pref-copy"
	response, err := fx.handler.StartPlaybackV2(newAuthorizedPlaybackContext(), PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request)
	if err != nil {
		t.Fatal(err)
	}
	requireEffectiveFile(t, response, fx.fallback.ID)
	fx.handler.waitForPlaybackStartSideEffectsV3(ctx, response.SessionID)
	if pref, err := fx.store.GetSeriesPlaybackPreference(ctx, "profile-1", "movie-1"); err != nil || pref != nil {
		t.Fatalf("a started copy saved %+v (%v), want no preference", pref, err)
	}
}

func TestProgressWrittenToSameEpisode(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, episode: true})
	fx.primaryFolderInTrouble()
	response := fx.startPlayable(t, "attempt-progress-fallback")
	requireEffectiveFile(t, response, fx.fallback.ID)

	session, err := fx.sessions.GetSession(response.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	fx.handler.persistProgress(context.Background(), session, playback.ProgressSampleV3{Sequence: 1, Position: 900})
	progress, err := fx.store.GetProgress(context.Background(), "profile-1", "ep-1")
	if err != nil || progress == nil {
		t.Fatalf("episode progress = %+v (%v), want a row", progress, err)
	}
	if progress.PositionSeconds != 900 {
		t.Fatalf("episode position = %v, want 900", progress.PositionSeconds)
	}
	if progress.LastFileID == nil || *progress.LastFileID != fx.primary.ID {
		t.Fatalf("last file hint = %v, want the requested primary %d", progress.LastFileID, fx.primary.ID)
	}
}

// The subtitle-font route answers a source whose storage is in trouble with
// the retryable 503 the other playback routes answer, not a 500.
func TestSubtitleFontsUnavailableSourceIs503(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	fx.primaryFolderInTrouble()
	manager := playback.NewSessionManager(0, 0)
	session, err := manager.StartSession(1, "profile-1", fx.primary.ID, playback.PlayDirect, false)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewStreamHandler(manager, testPlaybackFileResolver{file: fx.primary})
	handler.PlaybackConfig = func() config.PlaybackConfig { return config.PlaybackConfig{} }
	_, err = handler.SubtitleFonts(newAuthorizedPlaybackContext(), SubtitleFontRequest{SessionID: session.ID, Track: "0", Query: url.Values{}})
	failure, ok := errors.AsType[*APIError](err)
	if !ok || failure.Status != http.StatusServiceUnavailable || failure.Code != "source_unavailable" || failure.RetryAfter != 5 {
		t.Fatalf("fonts error = %#v, want 503 source_unavailable with Retry-After 5", err)
	}
}

func seekReplanV3(started playback.DecisionResponseV3, operation playback.ReplanOperationV3, id string, position float64) playback.ReplanRequestV3 {
	startRequest := v3HandlerStartRequest()
	currentKey := playback.PlanAttemptKeyV3(*started.PlaybackPlan, startRequest.ClientPlaybackContext.Output.OutputContextID, nil)
	replan := playback.ReplanRequestV3{
		ProtocolVersion:       playback.ProtocolV3,
		Operation:             operation,
		PlaybackAttemptID:     startRequest.PlaybackAttemptID,
		ReplanRequestID:       id,
		FailedPlanID:          started.PlaybackPlan.PlanID,
		PlanAttemptID:         "plan-attempt-" + id,
		PlanAttemptKey:        currentKey,
		AttemptedPlanKeys:     []string{currentKey},
		AttemptCount:          1,
		QualityPreference:     startRequest.QualityPreference,
		PositionSeconds:       position,
		SelectedTracks:        started.PlaybackPlan.SelectedTracks,
		Capabilities:          startRequest.Capabilities,
		ClientPlaybackContext: startRequest.ClientPlaybackContext,
	}
	if operation == playback.ReplanOperationSeekFailureRecoveryV3 {
		replan.Failure = playback.FailureV3{Classification: "decoder_failure", Message: "the seek's route failed"}
	}
	return replan
}

// A seek during an outage moves onto the copy at the seek position: the copy
// is the same content, so the position stays valid. Silo's rule that a seek
// never changes version still holds for every other version.
func TestSeekReplanSwitchesToFallback(t *testing.T) {
	for _, operation := range []playback.ReplanOperationV3{playback.ReplanOperationSeekReanchorV3, playback.ReplanOperationSeekFailureRecoveryV3} {
		t.Run(string(operation), func(t *testing.T) {
			fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
			started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
			requireEffectiveFile(t, started, fx.primary.ID)

			fx.primaryFolderInTrouble()
			replanned := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, seekReplanV3(started, operation, "seek-fallback-0001", 321))
			requireEffectiveFile(t, replanned, fx.fallback.ID)
			if got := replanned.PlaybackPlan.Timeline.SourceStartSeconds; got != 321 {
				t.Fatalf("source start = %v, want the seek position 321", got)
			}
			record, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), started.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if record.EffectiveMediaFileID != fx.fallback.ID || !record.FrozenRecipe.ValidFor(record.CurrentPlan) {
				t.Fatalf("stored attempt effective %d (recipe valid %v), want the copy %d with a fresh recipe",
					record.EffectiveMediaFileID, record.FrozenRecipe.ValidFor(record.CurrentPlan), fx.fallback.ID)
			}
			session, err := fx.sessions.GetSession(started.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if session.MediaFileID != fx.fallback.ID {
				t.Fatalf("live session file = %d, want the copy %d", session.MediaFileID, fx.fallback.ID)
			}
		})
	}
}

// Without a copy, a seek during an outage is still the retryable 503.
func TestSeekReplanWithoutFallbackIsRetryable(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, withoutFallback: true})
	started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
	fx.primaryFolderInTrouble()
	replan := seekReplanV3(started, playback.ReplanOperationSeekReanchorV3, "seek-no-fallback-0001", 321)
	body, err := json.Marshal(replan)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fx.handler.ReplanPlaybackV2(newAuthorizedPlaybackContext(), PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation},
		started.SessionID, PlaybackReplanCommand{Request: replan, Digest: ReplanDigestV3(body)})
	var op *PlaybackOperationError
	if !errors.As(err, &op) || op.Status != http.StatusServiceUnavailable || op.RetryAfter <= 0 {
		t.Fatalf("seek replan error = %#v, want a retryable 503", err)
	}
}

// A session that plays the copy is served the copy's bytes by the direct
// stream route: its library recheck and file load do not refuse a file the
// version lists hide.
func TestDirectStreamServesFallbackCopy(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	if err := os.WriteFile(fx.fallback.FilePath, []byte("fallback-copy-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	fx.handler.JWTSecret = "test-secret"
	fx.primaryFolderInTrouble()
	started := fx.startPlayable(t, "attempt-direct-fallback")
	requireEffectiveFile(t, started, fx.fallback.ID)
	if started.PlaybackPlan.Delivery != playback.DeliveryOriginalHTTPV3 {
		t.Fatalf("delivery = %q, want direct play", started.PlaybackPlan.Delivery)
	}

	stream := NewStreamHandler(fx.sessions, mapPlaybackFileResolver{files: map[int]*models.MediaFile{fx.primary.ID: fx.primary, fx.fallback.ID: fx.fallback}})
	stream.TM = fx.handler.TranscodeManager()
	stream.PlanStoreV3 = fx.handler.PlanStoreV3
	stream.JWTSecret = fx.handler.JWTSecret
	fetch := func(rangeHeader string) *httptest.ResponseRecorder {
		routeCtx := chi.NewRouteContext()
		routeCtx.URLParams.Add("session_id", started.SessionID)
		request := httptest.NewRequest(http.MethodGet, started.PlaybackPlan.Stream.URL, nil).
			WithContext(context.WithValue(newAuthorizedPlaybackContext(), chi.RouteCtxKey, routeCtx))
		if rangeHeader != "" {
			request.Header.Set("Range", rangeHeader)
		}
		rr := httptest.NewRecorder()
		stream.HandleStream(rr, request)
		return rr
	}
	if rr := fetch(""); rr.Code != http.StatusOK || rr.Body.String() != "fallback-copy-bytes" {
		t.Fatalf("direct stream = %d %q, want 200 with the copy's bytes", rr.Code, rr.Body.String())
	}
	if rr := fetch("bytes=0-7"); rr.Code != http.StatusPartialContent || rr.Body.String() != "fallback" {
		t.Fatalf("ranged direct stream = %d %q, want 206 with the copy's first bytes", rr.Code, rr.Body.String())
	}
}

// A start that names a primary already marked missing (a cached file ID:
// continue watching, a deep link) plays the copy, with the primary as the
// requested file. Without a copy the viewer may play, Silo's 404 stays.
func TestStartByMarkedMissingPrimaryPlaysFallback(t *testing.T) {
	markMissing := func(t *testing.T, fx *playbackFallbackFixture) {
		t.Helper()
		if err := os.Remove(fx.primary.FilePath); err != nil {
			t.Fatal(err)
		}
		fx.primary.MissingSince = new(time.Now())
	}
	t.Run("copy", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, episode: true})
		markMissing(t, fx)
		response := fx.startPlayable(t, "attempt-marked-missing")
		requireEffectiveFile(t, response, fx.fallback.ID)
		if response.PlaybackPlan.RequestedMediaFileID != fx.primary.ID {
			t.Fatalf("requested file = %d, want the primary %d", response.PlaybackPlan.RequestedMediaFileID, fx.primary.ID)
		}
	})
	var op *PlaybackOperationError
	t.Run("no copy", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, withoutFallback: true})
		markMissing(t, fx)
		if _, err := fx.start(t, "attempt-marked-missing-alone"); !errors.As(err, &op) || op.Status != http.StatusNotFound {
			t.Fatalf("start = %#v, want Silo's 404", err)
		}
	})
	t.Run("copy the viewer may not play", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		markMissing(t, fx)
		fx.fallback.MediaFolderID = 2
		fx.handler.ItemAccess = allowAllPlaybackItemAccess{}
		ctx := access.SetScope(newAuthorizedPlaybackContext(), access.Scope{UserID: 1, DisabledLibraryIDs: []int{2}})
		request := v3HandlerStartRequest()
		request.PlaybackAttemptID = "attempt-marked-missing-unreachable"
		if _, err := fx.handler.StartPlaybackV2(ctx, PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request); !errors.As(err, &op) || op.Status != http.StatusNotFound {
			t.Fatalf("start = %#v, want Silo's 404", err)
		}
	})
	t.Run("primary the viewer may not reach", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		markMissing(t, fx)
		fx.primary.MediaFolderID = 2
		ctx := access.SetScope(newAuthorizedPlaybackContext(), access.Scope{UserID: 1, DisabledLibraryIDs: []int{2}})
		request := v3HandlerStartRequest()
		request.PlaybackAttemptID = "attempt-marked-missing-primary-unreachable"
		if _, err := fx.handler.StartPlaybackV2(ctx, PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request); !errors.As(err, &op) || op.Status != http.StatusNotFound {
			t.Fatalf("start = %#v, want Silo's 404", err)
		}
	})
	t.Run("no registry", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		markMissing(t, fx)
		fallbackroots.SetDefault(nil)
		if _, err := fx.start(t, "attempt-marked-missing-no-roots"); !errors.As(err, &op) || op.Status != http.StatusNotFound {
			t.Fatalf("start = %#v, want Silo's 404", err)
		}
	})
}

// A session playing a primary that is then marked missing replans onto the
// copy.
func TestReplanFromMarkedMissingPrimaryUsesFallback(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	started := fx.startPlayable(t, v3HandlerStartRequest().PlaybackAttemptID)
	requireEffectiveFile(t, started, fx.primary.ID)
	if err := os.Remove(fx.primary.FilePath); err != nil {
		t.Fatal(err)
	}
	fx.primary.MissingSince = new(time.Now())
	replanned := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, failureReplanV3(started, "marked-missing-replan-0001"))
	requireEffectiveFile(t, replanned, fx.fallback.ID)
}

// A start that names the copy (a stale page, a session resumed across the
// recovery, a Watch Party room, a cached ID) plays the primary while the
// primary plays, with the copy kept as the requested file, and saves no
// copy as the preference. The copy plays only when no primary the viewer may
// reach can.
func TestStartOfCopyPlaysHealthyPrimary(t *testing.T) {
	ctx := context.Background()
	t.Run("primary healthy", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		response, err := fx.startFile(t, fx.fallback.ID, "attempt-copy-primary-healthy")
		if err != nil {
			t.Fatal(err)
		}
		requireEffectiveFile(t, response, fx.primary.ID)
		if response.PlaybackPlan.RequestedMediaFileID != fx.fallback.ID {
			t.Fatalf("requested file = %d, want the copy %d as sent", response.PlaybackPlan.RequestedMediaFileID, fx.fallback.ID)
		}
		if pref, err := fx.store.GetSeriesPlaybackPreference(ctx, "profile-1", "movie-1"); err != nil || (pref != nil && pref.FileID == fx.fallback.ID) {
			t.Fatalf("preference = %+v (%v), want no copy", pref, err)
		}
	})
	t.Run("copy gone, primary healthy", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		if err := os.Remove(fx.fallback.FilePath); err != nil {
			t.Fatal(err)
		}
		response, err := fx.startFile(t, fx.fallback.ID, "attempt-copy-gone")
		if err != nil {
			t.Fatal(err)
		}
		requireEffectiveFile(t, response, fx.primary.ID)
	})
	t.Run("primary in trouble", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.primaryFolderInTrouble()
		response, err := fx.startFile(t, fx.fallback.ID, "attempt-copy-primary-trouble")
		if err != nil {
			t.Fatal(err)
		}
		requireEffectiveFile(t, response, fx.fallback.ID)
	})
	t.Run("primary the viewer may not reach", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.primary.MediaFolderID = 2
		request := v3HandlerStartRequest()
		request.FileID = fx.fallback.ID
		request.PlaybackAttemptID = "attempt-copy-primary-unreachable"
		ctx := access.SetScope(newAuthorizedPlaybackContext(), access.Scope{UserID: 1, DisabledLibraryIDs: []int{2}})
		response, err := fx.handler.StartPlaybackV2(ctx, PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request)
		if err != nil {
			t.Fatal(err)
		}
		requireEffectiveFile(t, response, fx.fallback.ID)
	})
}

// A session that asked for the copy, because the primary could not play
// when it started, replans onto the primary once that plays again: when the
// copy fails, and on a failure the copy's storage did not cause.
func TestReplanOfRequestedCopyReturnsToPrimary(t *testing.T) {
	for _, copyFails := range []bool{true, false} {
		t.Run(fmt.Sprintf("copy fails %v", copyFails), func(t *testing.T) {
			fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
			fx.primaryFolderInTrouble()
			started, err := fx.startFile(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
			if err != nil {
				t.Fatal(err)
			}
			requireEffectiveFile(t, started, fx.fallback.ID)

			fx.tracker = storagetrouble.New(storagetrouble.Options{})
			storagetrouble.SetDefault(fx.tracker)
			if copyFails {
				fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.fallback.FilePath)}, "enotconn")
			}
			replanned := replanPlaybackDecisionV2(t, fx.handler, started.SessionID, failureReplanV3(started, "copy-replan-0001"))
			requireEffectiveFile(t, replanned, fx.primary.ID)
			record, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), started.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if record.RequestedMediaFileID != fx.fallback.ID || record.EffectiveMediaFileID != fx.primary.ID {
				t.Fatalf("stored attempt requested %d effective %d, want %d and %d", record.RequestedMediaFileID, record.EffectiveMediaFileID, fx.fallback.ID, fx.primary.ID)
			}
		})
	}
}
