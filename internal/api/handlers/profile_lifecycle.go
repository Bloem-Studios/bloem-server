package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/profileavatar"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// updateProfileWithLifecycle commits profile columns and canonical setting
// projections together, then applies the same avatar-lock replacement and
// best-effort object cleanup as the native profile update path.
func (h *ProfileHandler) updateProfileWithLifecycle(
	ctx context.Context,
	store userstore.UserStore,
	userID int,
	current *userstore.Profile,
	input userstore.UpdateProfileInput,
	settingsSync []profileSettingSync,
) error {
	// An avatar equal to the stored one, compared in normalized form so a bare
	// legacy preset matches its preset: reference, writes nothing and takes no
	// avatar lock.
	if input.Avatar != nil {
		if normalizedCurrent, err := normalizePresetAvatarReference(current.ID, current.Avatar); err == nil && normalizedCurrent == *input.Avatar {
			input.Avatar = nil
		}
	}
	// Only server-admin resource writes use this helper. The admin role
	// authorizes them, not a household PIN, so no acting profile is checked.
	if input.Avatar != nil {
		syncErr, lockErr := h.syncReplacingAvatar(ctx, store, userID, current.ID, input, settingsSync, nil)
		if syncErr != nil {
			return syncErr
		}
		if lockErr != nil {
			return avatarError(lockErr, apiError(http.StatusInternalServerError, "internal_error", "Failed to update profile"))
		}
		return nil
	}
	changedKeys, err := h.applyProfileUpdateSettingsSync(
		ctx, store, userID, current.ID, input, settingsSync, nil,
	)
	h.publishProfileSettingsEvents(ctx, userID, current.ID, changedKeys)
	return err
}

// deleteProfileWithLifecycle removes the profile under the account's avatar
// lock, matching the native endpoint's transaction boundary and best-effort
// avatar cleanup, then purges shared device/download rows and deleted
// collection artwork. Cleanup failure never resurrects a deleted profile or
// changes the successful HTTP result.
func (h *ProfileHandler) deleteProfileWithLifecycle(
	ctx context.Context,
	store userstore.UserStore,
	userID int,
	profile *userstore.Profile,
) error {
	var deletedCollections []string
	var deleteErr error
	var followUp func(context.Context)
	err := h.Avatars.WithDeleteLock(ctx, userID, store, func(ctx context.Context, held *profileavatar.Held) error {
		if err := held.Check(ctx); err != nil {
			return err
		}
		locked := held.Store()
		if deferred, ok := locked.(userstore.DeferredProfileDeleter); ok {
			deletedCollections, followUp, deleteErr = deferred.DeleteProfileDeferred(ctx, profile.ID, nil)
		} else {
			deletedCollections, deleteErr = locked.DeleteProfile(ctx, profile.ID)
		}
		if deleteErr != nil {
			return deleteErr
		}
		held.Remove(ctx, profile.ID)
		return nil
	})
	if err != nil {
		if deleteErr != nil && errors.Is(err, deleteErr) {
			return deleteErr
		}
		return avatarError(err, apiError(http.StatusInternalServerError, "internal_error", "Failed to delete profile"))
	}
	if followUp != nil {
		followUp(ctx)
	}
	h.completeProfileDeleteAfterCommit(ctx, userID, profile)
	removeDeletedCollectionArtwork(ctx, h.ArtworkStore, userCollectionImagePrefix, deletedCollections...)
	return nil
}

func (h *ProfileHandler) completeProfileDeleteAfterCommit(ctx context.Context, userID int, profile *userstore.Profile) {
	if h.DeviceLibraryPurger != nil {
		purgeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if purgeErr := h.DeviceLibraryPurger.PurgeProfileDevices(purgeCtx, userID, profile.ID); purgeErr != nil {
			slog.WarnContext(ctx, "profile device-library purge failed after delete",
				"component", "api", "user_id", userID, "profile_id", profile.ID, "error", purgeErr)
		}
	}
}
