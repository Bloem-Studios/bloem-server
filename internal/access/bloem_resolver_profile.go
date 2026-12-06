package access

import (
	"context"
	"fmt"
	"sync"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

type bloemResolveFacts struct {
	user         *models.User
	userErr      error
	allowUnrated bool
	storeErr     error
	preferences  ViewerPreferences
	profile      *userstore.Profile
	profileErr   error
}

func (r *Resolver) bloemLoadResolveFacts(ctx context.Context, input ResolveInput) bloemResolveFacts {
	var facts bloemResolveFacts
	var outer sync.WaitGroup
	outer.Add(1)
	go func() {
		defer outer.Done()
		facts.user, facts.userErr = r.users.GetByID(ctx, input.UserID)
	}()
	if r.unrated != nil {
		outer.Add(1)
		go func() {
			defer outer.Done()
			facts.allowUnrated = r.unrated.AllowUnratedContent(ctx)
		}()
	}
	if r.storeFactory != nil {
		outer.Add(1)
		go func() {
			defer outer.Done()
			store, storeErr := r.storeFactory.ForUser(ctx, input.UserID)
			facts.storeErr = storeErr
			if storeErr != nil || store == nil {
				return
			}
			var inner sync.WaitGroup
			if !input.SkipViewerPreferences {
				inner.Add(1)
				go func() {
					defer inner.Done()
					facts.preferences = ResolveViewerPreferences(ctx, store, r.defaults, input.ProfileID)
				}()
			}
			if input.ProfileID != "" {
				inner.Add(1)
				go func() {
					defer inner.Done()
					facts.profile, facts.profileErr = store.GetProfile(ctx, input.ProfileID)
				}()
			}
			inner.Wait()
		}()
	}
	outer.Wait()
	return facts
}

func bloemApplyDisabledLibraries(scope *Scope, disabled []int, contentAccessOnly bool) {
	if len(disabled) == 0 || contentAccessOnly {
		return
	}
	if scope.AllowedLibraryIDs == nil {
		scope.DisabledLibraryIDs = disabled
		return
	}
	if hidden := intersectInts(scope.AllowedLibraryIDs, disabled); len(hidden) > 0 {
		scope.HiddenLibraryIDs = hidden
	}
	scope.AllowedLibraryIDs = subtractInts(scope.AllowedLibraryIDs, disabled)
}

// bloemResolve runs Resolve with Bloem's tenant-scoped profile group lookup and
// Bloem scope fields (PlaybackAllowed, LiveTVAllowed, DownloadAllowed) while
// keeping Silo's parallel read structure. A missing profile answers
// ErrProfileNotFound before the tenant group lookup, and the profile is read
// once.
func (r *Resolver) bloemResolve(ctx context.Context, input ResolveInput) (Scope, bool, error) {
	facts := r.bloemLoadResolveFacts(ctx, input)
	if facts.userErr != nil {
		return Scope{}, true, fmt.Errorf("loading user %d: %w", input.UserID, facts.userErr)
	}
	if facts.storeErr != nil {
		return Scope{}, true, fmt.Errorf("opening user store for %d: %w", input.UserID, facts.storeErr)
	}
	if input.ProfileID != "" {
		if facts.profileErr != nil {
			return Scope{}, true, fmt.Errorf("loading profile %s: %w", input.ProfileID, facts.profileErr)
		}
		if facts.profile == nil {
			return Scope{}, true, ErrProfileNotFound
		}
	}

	effective, err := EffectivePolicyForRequest(ctx, facts.user, input.ProfileID, r.groups)
	if err != nil {
		return Scope{}, true, fmt.Errorf("loading access group policy for user %d: %w", input.UserID, err)
	}

	if input.EffectivePolicyOut != nil {
		*input.EffectivePolicyOut = ResolvedUserPolicy{
			UserID:   facts.user.ID,
			Policy:   effective,
			Resolved: true,
		}
	}
	scope := Scope{
		UserID:                     facts.user.ID,
		ProfileID:                  input.ProfileID,
		AllowedLibraryIDs:          cloneInts(effective.LibraryIDs),
		LibrariesRestricted:        effective.LibraryIDs != nil,
		MaxPlaybackQuality:         NormalizePlaybackQuality(effective.MaxPlaybackQuality),
		MaxRemoteStreamBitrateKbps: effective.MaxRemoteStreamBitrateKbps,
		MaxLocalStreamBitrateKbps:  effective.MaxLocalStreamBitrateKbps,
		PolicyRevision:             facts.user.AccessPolicyRevision,
		ProfileVerified:            input.ProfileID == "",
		AllowUnratedContent:        facts.allowUnrated,
		PlaybackAllowed:            effective.PlaybackAllowed,
		LiveTVAllowed:              LiveTVAllowed(facts.user, facts.profile, effective),
		DownloadAllowed:            effective.DownloadAllowed,
	}

	if input.ProfileID != "" {
		scope.MaturityLimits = ProfileMaturity(facts.profile, scope.AllowUnratedContent)
		scope.MaxPlaybackQuality = MinQuality(scope.MaxPlaybackQuality, NormalizePlaybackQuality(facts.profile.MaxPlaybackQuality))
		scope.PreferredMetadataLanguage = facts.preferences.PreferredMetadataLanguage
		scope.MetadataLanguageOverrides = facts.preferences.MetadataLanguageOverrides
		scope.NextUpMode = facts.preferences.NextUpMode
		scope.NextUpNewReleasesFirst = facts.preferences.NextUpNewReleasesFirst
		scope.HideWatchedItemsOnHome = facts.preferences.HideWatchedItemsOnHome
		scope.CardAvailability = facts.preferences.CardAvailability
		scope.AllowedLibraryIDs, scope.LibrariesRestricted = ProfileLibraries(effective.LibraryIDs, facts.profile)
		verified, pinSkipped, err := VerifyProfileForRequest(facts.profile, input, facts.user.ID, r.tokens)
		if err != nil {
			return Scope{}, true, err
		}
		scope.ProfileVerified = verified
		scope.PINVerificationSkipped = pinSkipped
		scope.ProfilePINRevision = facts.profile.PINRevision
	}

	scope.PreferencesDegraded = facts.preferences.Degraded
	bloemApplyDisabledLibraries(&scope, facts.preferences.DisabledLibraryIDs, input.ContentAccessOnly)
	return scope, true, nil
}
