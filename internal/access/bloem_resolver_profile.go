package access

import (
	"context"
	"fmt"
	"sync"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// bloemResolve runs Resolve with Bloem's tenant-scoped profile group lookup and
// Bloem scope fields (PlaybackAllowed, LiveTVAllowed, DownloadAllowed) while
// keeping Silo's parallel read structure. A missing profile answers
// ErrProfileNotFound before the tenant group lookup, and the profile is read
// once.
func (r *Resolver) bloemResolve(ctx context.Context, input ResolveInput) (Scope, bool, error) {
	var (
		user         *models.User
		userErr      error
		allowUnrated bool
		store        userstore.UserStore
		storeErr     error
		preferences  ViewerPreferences
		profile      *userstore.Profile
		profileErr   error
		outer        sync.WaitGroup
	)
	outer.Add(1)
	go func() {
		defer outer.Done()
		user, userErr = r.users.GetByID(ctx, input.UserID)
	}()
	if r.unrated != nil {
		outer.Add(1)
		go func() {
			defer outer.Done()
			allowUnrated = r.unrated.AllowUnratedContent(ctx)
		}()
	}
	if r.storeFactory != nil {
		outer.Add(1)
		go func() {
			defer outer.Done()
			store, storeErr = r.storeFactory.ForUser(ctx, input.UserID)
			if storeErr != nil || store == nil {
				return
			}
			var inner sync.WaitGroup
			if !input.SkipViewerPreferences {
				inner.Add(1)
				go func() {
					defer inner.Done()
					preferences = ResolveViewerPreferences(ctx, store, r.defaults, input.ProfileID)
				}()
			}
			if input.ProfileID != "" {
				inner.Add(1)
				go func() {
					defer inner.Done()
					profile, profileErr = store.GetProfile(ctx, input.ProfileID)
				}()
			}
			inner.Wait()
		}()
	}
	outer.Wait()

	if userErr != nil {
		return Scope{}, true, fmt.Errorf("loading user %d: %w", input.UserID, userErr)
	}
	if storeErr != nil {
		return Scope{}, true, fmt.Errorf("opening user store for %d: %w", input.UserID, storeErr)
	}
	if input.ProfileID != "" {
		if profileErr != nil {
			return Scope{}, true, fmt.Errorf("loading profile %s: %w", input.ProfileID, profileErr)
		}
		if profile == nil {
			return Scope{}, true, ErrProfileNotFound
		}
	}

	effective, err := EffectivePolicyForRequest(ctx, user, input.ProfileID, r.groups)
	if err != nil {
		return Scope{}, true, fmt.Errorf("loading access group policy for user %d: %w", input.UserID, err)
	}

	if input.EffectivePolicyOut != nil {
		*input.EffectivePolicyOut = ResolvedUserPolicy{
			UserID:   user.ID,
			Policy:   effective,
			Resolved: true,
		}
	}
	scope := Scope{
		UserID:                     user.ID,
		ProfileID:                  input.ProfileID,
		AllowedLibraryIDs:          cloneInts(effective.LibraryIDs),
		LibrariesRestricted:        effective.LibraryIDs != nil,
		MaxPlaybackQuality:         NormalizePlaybackQuality(effective.MaxPlaybackQuality),
		MaxRemoteStreamBitrateKbps: effective.MaxRemoteStreamBitrateKbps,
		MaxLocalStreamBitrateKbps:  effective.MaxLocalStreamBitrateKbps,
		PolicyRevision:             user.AccessPolicyRevision,
		ProfileVerified:            input.ProfileID == "",
		AllowUnratedContent:        allowUnrated,
		PlaybackAllowed:            effective.PlaybackAllowed,
		LiveTVAllowed:              LiveTVAllowed(user, profile, effective),
		DownloadAllowed:            effective.DownloadAllowed,
	}

	if input.ProfileID != "" {
		scope.MaturityLimits = ProfileMaturity(profile, scope.AllowUnratedContent)
		scope.MaxPlaybackQuality = MinQuality(scope.MaxPlaybackQuality, NormalizePlaybackQuality(profile.MaxPlaybackQuality))
		scope.PreferredMetadataLanguage = preferences.PreferredMetadataLanguage
		scope.MetadataLanguageOverrides = preferences.MetadataLanguageOverrides
		scope.NextUpMode = preferences.NextUpMode
		scope.NextUpNewReleasesFirst = preferences.NextUpNewReleasesFirst
		scope.HideWatchedItemsOnHome = preferences.HideWatchedItemsOnHome
		scope.CardAvailability = preferences.CardAvailability
		scope.AllowedLibraryIDs, scope.LibrariesRestricted = ProfileLibraries(effective.LibraryIDs, profile)
		verified, pinSkipped, err := VerifyProfileForRequest(profile, input, user.ID, r.tokens)
		if err != nil {
			return Scope{}, true, err
		}
		scope.ProfileVerified = verified
		scope.PINVerificationSkipped = pinSkipped
		scope.ProfilePINRevision = profile.PINRevision
	}

	scope.PreferencesDegraded = preferences.Degraded

	disabled := preferences.DisabledLibraryIDs
	if len(disabled) > 0 && !input.ContentAccessOnly {
		if scope.AllowedLibraryIDs != nil {
			if hidden := intersectInts(scope.AllowedLibraryIDs, disabled); len(hidden) > 0 {
				scope.HiddenLibraryIDs = hidden
			}
			scope.AllowedLibraryIDs = subtractInts(scope.AllowedLibraryIDs, disabled)
		} else {
			scope.DisabledLibraryIDs = disabled
		}
	}

	return scope, true, nil
}
