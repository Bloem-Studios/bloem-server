package handlers

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// A request that names the fallback copy, or a session that plays it, leaves
// the copy only for a primary that may stand in for it: the file the session
// asked for, or a primary of the copy's own edition and presentation group.
// Any other version stays out, as Silo never changes a viewer's edition.

// fileInTrouble puts one file in trouble, as two corroborated failures do.
func (fx *playbackFallbackFixture) fileInTrouble(file *models.MediaFile) {
	fx.tracker.RecordFileFailure(file.ID, file.FilePath)
	fx.tracker.RecordFileFailure(file.ID, file.FilePath)
}

// clearTrouble forgets all trouble, as when every entry has expired.
func (fx *playbackFallbackFixture) clearTrouble() {
	fx.tracker = storagetrouble.New(storagetrouble.Options{})
	storagetrouble.SetDefault(fx.tracker)
}

func (fx *playbackFallbackFixture) startFilePlayable(t *testing.T, fileID int, attemptID string) playback.DecisionResponseV3 {
	t.Helper()
	response, err := fx.startFile(t, fileID, attemptID)
	if err != nil {
		t.Fatalf("start of file %d: %v", fileID, err)
	}
	if response.PlaybackPlan == nil {
		t.Fatalf("start of file %d returned no plan: %#v", fileID, response)
	}
	return response
}

// seekReplan is a seek of the session, a replan that keeps its route.
func (fx *playbackFallbackFixture) seekReplan(t *testing.T, started playback.DecisionResponseV3, id string, position float64) playback.DecisionResponseV3 {
	t.Helper()
	return replanPlaybackDecisionV2(t, fx.handler, started.SessionID, seekReplanV3(started, playback.ReplanOperationSeekReanchorV3, id, position))
}

func (fx *playbackFallbackFixture) requireStoredEffective(t *testing.T, sessionID string, want int) {
	t.Helper()
	record, err := fx.handler.PlanStoreV3.GetAttempt(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if record.EffectiveMediaFileID != want {
		t.Fatalf("stored effective file = %d, want %d", record.EffectiveMediaFileID, want)
	}
}

// A movie with a theatrical and an extended primary and a copy of the
// theatrical cut. Only the theatrical primary is in trouble (a file-level
// failure, as a lost placement group gives). Neither a start that names the
// copy nor a replan of a session on the copy ever plays the extended cut, and
// no start saves it as the viewer's version.
func TestCopyNeverReturnsToAnotherEdition(t *testing.T) {
	ctx := context.Background()
	for _, copyEdition := range []string{"theatrical", ""} {
		t.Run("copy edition "+copyEdition, func(t *testing.T) {
			setup := func(t *testing.T) (*playbackFallbackFixture, *models.MediaFile) {
				fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
				fx.fallback.EditionKey = copyEdition
				extended := fx.addPrimary(t, 85, "extended")
				fx.fileInTrouble(fx.primary)
				return fx, extended
			}
			t.Run("start naming the copy", func(t *testing.T) {
				fx, extended := setup(t)
				response := fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-two-editions")
				requireEffectiveFile(t, response, fx.fallback.ID)
				pref, err := fx.store.GetSeriesPlaybackPreference(ctx, "profile-1", "movie-1")
				if err != nil || (pref != nil && (pref.FileID == extended.ID || pref.EditionKey == extended.EditionKey)) {
					t.Fatalf("preference = %+v (%v), want never the extended cut", pref, err)
				}
			})
			t.Run("replan of a session started on the copy", func(t *testing.T) {
				fx, _ := setup(t)
				started := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
				requireEffectiveFile(t, started, fx.fallback.ID)
				requireEffectiveFile(t, fx.seekReplan(t, started, "copy-two-editions-0001", 120), fx.fallback.ID)
				fx.requireStoredEffective(t, started.SessionID, fx.fallback.ID)
			})
			t.Run("replan of a session that fell back to the copy", func(t *testing.T) {
				fx, _ := setup(t)
				started := fx.startFilePlayable(t, fx.primary.ID, v3HandlerStartRequest().PlaybackAttemptID)
				requireEffectiveFile(t, started, fx.fallback.ID)
				requireEffectiveFile(t, fx.seekReplan(t, started, "fell-back-two-editions-0001", 120), fx.fallback.ID)
				fx.requireStoredEffective(t, started.SessionID, fx.fallback.ID)
			})
		})
	}
	// Once the theatrical primary plays again, a copy of the theatrical cut
	// gives way to it. A copy that names no edition cannot tell which of the
	// two it is, so it stays where it is.
	t.Run("theatrical recovered", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.fallback.EditionKey = "theatrical"
		fx.addPrimary(t, 85, "extended")
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-theatrical-back"), fx.primary.ID)
	})
	t.Run("unlabelled copy of two editions", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.addPrimary(t, 85, "extended")
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-unlabelled"), fx.fallback.ID)
	})
	// A copy whose cut is named in another spelling of the same edition
	// (theatrical_cut beside theatrical) is still that edition.
	t.Run("edition alias", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.fallback.EditionKey = "theatrical_cut"
		fx.addPrimary(t, 85, "extended")
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-alias"), fx.primary.ID)
	})
}

// A whole-file copy of a two-part item stands in for both parts. A start that
// names it returns to part 1, never part 2. A session on it returns to part 1
// only while its position lies inside part 1, where the copy's clock and part
// 1's agree; past part 1 it stays on the copy, because the replan would have
// to move the position onto part 2's own clock.
func TestWholeFileCopyReturnsOnlyToTheFirstPart(t *testing.T) {
	setup := func(t *testing.T) (*playbackFallbackFixture, *models.MediaFile) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.primary.PresentationGroupKey, fx.primary.PresentationPartIndex, fx.primary.PresentationPartTotal = "two-part", 1, 2
		fx.primary.Duration = 1800
		part2 := fx.addPrimary(t, 86, fx.primary.EditionKey)
		part2.PresentationPartIndex = 2
		fx.fallback.Duration = 3600
		return fx, part2
	}
	t.Run("start naming the copy", func(t *testing.T) {
		fx, _ := setup(t)
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-whole-copy"), fx.primary.ID)
	})
	t.Run("start naming the copy, part 1 in trouble", func(t *testing.T) {
		fx, _ := setup(t)
		fx.fileInTrouble(fx.primary)
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-whole-copy-part1-down"), fx.fallback.ID)
	})
	for _, tc := range []struct {
		name     string
		position float64
		want     func(*playbackFallbackFixture) int
	}{
		{"inside part 1", 120, func(fx *playbackFallbackFixture) int { return fx.primary.ID }},
		{"past part 1", 2500, func(fx *playbackFallbackFixture) int { return fx.fallback.ID }},
	} {
		t.Run("replan "+tc.name, func(t *testing.T) {
			fx, _ := setup(t)
			fx.fileInTrouble(fx.primary)
			started := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
			requireEffectiveFile(t, started, fx.fallback.ID)
			fx.clearTrouble()
			requireEffectiveFile(t, fx.seekReplan(t, started, "whole-copy-0001", tc.position), tc.want(fx))
		})
	}
}

// countingProbeEnsurer counts the probe repairs per file.
type countingProbeEnsurer struct {
	mu     sync.Mutex
	probed map[int]int
}

func (e *countingProbeEnsurer) count(file *models.MediaFile) (*models.MediaFile, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.probed == nil {
		e.probed = make(map[int]int)
	}
	e.probed[file.ID]++
	return file, nil
}

func (e *countingProbeEnsurer) EnsureProbeOnly(_ context.Context, file *models.MediaFile) (*models.MediaFile, error) {
	return e.count(file)
}

func (e *countingProbeEnsurer) EnsureCopySafetyCached(_ context.Context, file *models.MediaFile) (*models.MediaFile, error) {
	return e.count(file)
}

func (e *countingProbeEnsurer) times(id int) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.probed[id]
}

// A primary already known to be in trouble is passed over before it is
// probed: a probe of hung storage would hold the start that names the copy.
func TestTroubledPrimaryIsNotProbedForACopy(t *testing.T) {
	for _, folder := range []bool{true, false} {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		probes := &countingProbeEnsurer{}
		fx.handler.ProbeEnsurer = probes
		if folder {
			fx.primaryFolderInTrouble()
		} else {
			fx.fileInTrouble(fx.primary)
		}
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-no-probe"), fx.fallback.ID)
		if n := probes.times(fx.primary.ID); n != 0 {
			t.Fatalf("folder trouble %v: the troubled primary was probed %d times, want none", folder, n)
		}
	}
}

// primaryReads makes the corroborating read of the fixture's primary end
// with err, after hang is closed when hang is set; every other file reads.
// It reports each verdict on the primary.
func (fx *playbackFallbackFixture) primaryReads(t *testing.T, err error, hang chan struct{}) chan bool {
	t.Helper()
	previousLedger, previousRead, previousWait := bloemSignalLedger, corroborationRead, bloemReturnReadWait
	bloemSignalLedger = &signalLedger{}
	bloemReturnReadWait = 50 * time.Millisecond
	primaryPath := fx.primary.FilePath
	corroborationRead = func(path string, _ float64) error {
		if path != primaryPath {
			return nil
		}
		if hang != nil {
			<-hang
		}
		return err
	}
	verdicts := make(chan bool, 16)
	primaryID := fx.primary.ID
	corroborationVerdict = func(id int, failed bool) {
		if id == primaryID {
			verdicts <- failed
		}
	}
	t.Cleanup(func() {
		if hang != nil {
			close(hang)
		}
		corroboration.wg.Wait()
		corroboration.reads.Wait()
		bloemSignalLedger, corroborationRead, bloemReturnReadWait = previousLedger, previousRead, previousWait
		corroborationVerdict = nil
		confirmedErrors.mu.Lock()
		confirmedErrors.files = nil
		confirmedErrors.mu.Unlock()
	})
	return verdicts
}

// Storage that lists its files but will not read them passes the primary's
// stat once its trouble has expired. A session on the copy, and a start that
// names the copy, leave the copy only for a primary whose data reads; a read
// that errors or does not answer in time keeps the copy, and a read that
// errors on a replan is one corroborated failure of that session.
func TestCopyLeavesOnlyForAPrimaryThatReads(t *testing.T) {
	t.Run("start, the primary's read errors", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.primaryReads(t, syscall.EIO, nil)
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-copy-unreadable-primary"), fx.fallback.ID)
	})
	t.Run("replan, the primary's read errors", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		verdicts := fx.primaryReads(t, syscall.EIO, nil)
		fx.primaryFolderInTrouble()
		first := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
		requireEffectiveFile(t, first, fx.fallback.ID)
		fx.clearTrouble()
		requireEffectiveFile(t, fx.seekReplan(t, first, "unreadable-primary-0001", 120), fx.fallback.ID)
		if failed := <-verdicts; !failed {
			t.Fatal("the primary's read errored, but its verdict is healthy")
		}
		corroboration.wg.Wait()
		if fx.tracker.FileInTrouble(fx.primary.ID) {
			t.Fatal("one session's failed read put the primary in trouble")
		}

		// A second session's replan reads it too, and two sessions' failures
		// put the primary in trouble, as two failure reports would.
		request := v3HandlerStartRequest()
		request.FileID = fx.fallback.ID
		request.PlaybackAttemptID = "attempt-unreadable-primary-second"
		second, err := fx.handler.StartPlaybackV2(newAuthorizedPlaybackContext(), PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request)
		if err != nil {
			t.Fatal(err)
		}
		requireEffectiveFile(t, second, fx.fallback.ID)
		replan := seekReplanV3(second, playback.ReplanOperationSeekReanchorV3, "unreadable-primary-0002", 120)
		replan.PlaybackAttemptID = request.PlaybackAttemptID
		requireEffectiveFile(t, replanPlaybackDecisionV2(t, fx.handler, second.SessionID, replan), fx.fallback.ID)
		corroboration.wg.Wait()
		if !fx.tracker.FileInTrouble(fx.primary.ID) {
			t.Fatal("two sessions' failed reads of the primary did not put it in trouble")
		}
	})
	t.Run("replan, the primary's read hangs", func(t *testing.T) {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
		fx.primaryReads(t, nil, make(chan struct{}))
		fx.primaryFolderInTrouble()
		started := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
		fx.clearTrouble()
		began := time.Now()
		requireEffectiveFile(t, fx.seekReplan(t, started, "hung-primary-0001", 120), fx.fallback.ID)
		if took := time.Since(began); took > 5*time.Second {
			t.Fatalf("the replan waited %v on a hung read", took)
		}
	})
}

// startFileAs is the start of fileID by a viewer of scope.
func (fx *playbackFallbackFixture) startFileAs(t *testing.T, scope access.Scope, fileID int, attemptID string) playback.DecisionResponseV3 {
	t.Helper()
	request := v3HandlerStartRequest()
	request.FileID = fileID
	request.PlaybackAttemptID = attemptID
	ctx := access.SetScope(newAuthorizedPlaybackContext(), scope)
	response, err := fx.handler.StartPlaybackV2(ctx, PlaybackCaller{UserID: 1, ProfileID: "profile-1", InstallationID: serviceInstallation}, request)
	if err != nil {
		t.Fatalf("start of file %d: %v", fileID, err)
	}
	if response.SessionID != "" {
		fx.handler.waitForPlaybackStartSideEffectsV3(context.Background(), response.SessionID)
	}
	return response
}

// A viewer's quality cap decides which primary may play, never which
// editions the item has. A 4K theatrical primary above the cap still makes
// the item one of two editions, so an unlabelled copy never gives way to the
// 1080p extended cut, and no start saves the extended cut as the preference.
func TestFallbackCopyOfCappedViewerNeverChangesEdition(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	extended := fx.addPrimary(t, 85, "extended")
	fx.primary.Resolution = "2160p"
	capped := access.Scope{UserID: 1, MaxPlaybackQuality: "1080p"}

	response := fx.startFileAs(t, capped, fx.fallback.ID, "attempt-capped-copy")
	requireEffectiveFile(t, response, fx.fallback.ID)
	pref, err := fx.store.GetSeriesPlaybackPreference(context.Background(), "profile-1", "movie-1")
	if err != nil || (pref != nil && (pref.FileID == extended.ID || pref.EditionKey == extended.EditionKey)) {
		t.Fatalf("preference = %+v (%v), want never the extended cut", pref, err)
	}

	filter := AccessFilterFromContext(access.SetScope(newAuthorizedPlaybackContext(), capped), "")
	for _, candidate := range fx.handler.bloemFallbackCandidates(context.Background(), fx.fallback, filter) {
		if candidate.ID == extended.ID || candidate.ID == fx.primary.ID {
			t.Fatalf("a failed copy's candidates hold primary %d, want neither the extended cut nor a primary above the cap", candidate.ID)
		}
	}

	// Without the cap the theatrical primary is still another edition than
	// the extended cut, and the unlabelled copy stays.
	requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-uncapped-copy"), fx.fallback.ID)
}

// addCopy adds another fallback copy of the item, a copy of the first with
// its own id, under the same fallback root.
func (fx *playbackFallbackFixture) addCopy(t *testing.T, id int, name string) *models.MediaFile {
	t.Helper()
	value := *fx.fallback
	file := &value
	file.ID = id
	file.FilePath = filepath.Join(filepath.Dir(fx.fallback.FilePath), name)
	if err := os.WriteFile(file.FilePath, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	fx.files[id] = file
	fx.setVersions(append(fx.versions, file))
	return file
}

// A copy is grabbed under another release name than its primary, so their
// name-derived presentation groups never agree. A copy gives way by
// structure instead: a double episode to the primary of the same episodes.
func TestFallbackDoubleEpisodeCopyReturnsToItsPrimary(t *testing.T) {
	setup := func(t *testing.T) *playbackFallbackFixture {
		fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true, episode: true})
		for _, f := range []*models.MediaFile{fx.primary, fx.fallback} {
			f.PresentationKind, f.MultiEpisodeStart, f.MultiEpisodeEnd = "multi_episode", 1, 2
		}
		fx.primary.PresentationGroupKey = "Show Pilot"
		fx.fallback.PresentationGroupKey = "Show 1080p WEB DL x264 GRP"
		return fx
	}
	t.Run("start naming the copy after recovery", func(t *testing.T) {
		fx := setup(t)
		fx.fileInTrouble(fx.primary)
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-double-copy-down"), fx.fallback.ID)
		fx.clearTrouble()
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-double-copy-back"), fx.primary.ID)
	})
	t.Run("replan of a copy session after recovery", func(t *testing.T) {
		fx := setup(t)
		fx.fileInTrouble(fx.primary)
		started := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
		requireEffectiveFile(t, started, fx.fallback.ID)
		fx.clearTrouble()
		requireEffectiveFile(t, fx.seekReplan(t, started, "double-copy-0001", 120), fx.primary.ID)
	})
	t.Run("the copy fails, the primary is healthy", func(t *testing.T) {
		fx := setup(t)
		fx.fileInTrouble(fx.primary)
		started := fx.startFilePlayable(t, fx.fallback.ID, v3HandlerStartRequest().PlaybackAttemptID)
		requireEffectiveFile(t, started, fx.fallback.ID)
		fx.clearTrouble()
		fx.tracker.MarkFolder(storagetrouble.Folder{LibraryID: 1, Root: filepath.Dir(fx.fallback.FilePath)}, "enotconn")
		requireEffectiveFile(t, replanPlaybackDecisionV2(t, fx.handler, started.SessionID, failureReplanV3(started, "double-copy-fails-0001")), fx.primary.ID)
	})
	// Another episode range is another presentation: a copy of the first
	// episode alone never gives way to the double.
	t.Run("copy of one episode", func(t *testing.T) {
		fx := setup(t)
		fx.fallback.PresentationKind, fx.fallback.MultiEpisodeStart, fx.fallback.MultiEpisodeEnd = "", 0, 0
		requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-single-copy"), fx.fallback.ID)
	})
}

// A two-part item with a two-part copy under another release name: each
// part of the copy gives way to the same part of the primary.
func TestFallbackPartCopiesReturnPartByPart(t *testing.T) {
	fx := newPlaybackFallbackFixture(t, playbackFallbackOptions{tracker: true})
	part2 := fx.addPrimary(t, 86, fx.primary.EditionKey)
	copy2 := fx.addCopy(t, 87, "movie.part2.mp4")
	for _, f := range []*models.MediaFile{fx.primary, part2} {
		f.PresentationKind, f.PresentationGroupKey, f.PresentationPartTotal = "multipart_movie", "Movie", 2
	}
	for _, f := range []*models.MediaFile{fx.fallback, copy2} {
		f.PresentationKind, f.PresentationGroupKey, f.PresentationPartTotal = "multipart_movie", "Movie 1080p BluRay x264 GRP", 2
	}
	fx.primary.PresentationPartIndex, fx.fallback.PresentationPartIndex = 1, 1
	part2.PresentationPartIndex, copy2.PresentationPartIndex = 2, 2

	requireEffectiveFile(t, fx.startFilePlayable(t, fx.fallback.ID, "attempt-part1-copy"), fx.primary.ID)
	requireEffectiveFile(t, fx.startFilePlayable(t, copy2.ID, "attempt-part2-copy"), part2.ID)

	// A copy cut into another number of parts is another presentation.
	copy2.PresentationPartTotal = 3
	requireEffectiveFile(t, fx.startFilePlayable(t, copy2.ID, "attempt-part2-of-3-copy"), copy2.ID)
}
