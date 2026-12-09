package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/auth"
	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/subtitles"
	"github.com/Silo-Server/silo-server/internal/subtitles/subsync"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// Manual skip markers, stored subtitle tracks and subtitle timing are one
// record per media file. A platform-owned library is shared with every
// organization entitled to it, so on its files only a platform admin may
// change them: a member's edit would change what every other organization
// sees. On an organization's own libraries its members keep these writes,
// and a request without an organization (plain Silo) is not checked. AI
// subtitle jobs stay open to members; their translation budget bounds them.
// See docs/architecture/resource-tenancy-foundation.md.

// sharedFileOwners tells which files and stored subtitles belong to a
// platform-owned library (*resourcetenancy.Store).
type sharedFileOwners interface {
	MediaFilePlatformOwned(ctx context.Context, fileID int) (bool, error)
	StoredSubtitlePlatformOwned(ctx context.Context, subtitleID int) (bool, error)
}

type sharedFileWriteGuard struct {
	owners   sharedFileOwners
	platform auth.PlatformAdminAuthorizer
}

// refused is the error a member's write to a platform library's file gets.
// The v2 listener renders it as permission_denied.
func refusedSharedFileWrite(message string) error {
	return &handlers.APIError{Status: http.StatusForbidden, Code: "forbidden", Message: message}
}

var sharedFileWriteUnavailable = &handlers.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: http.StatusText(http.StatusServiceUnavailable), RetryAfter: 5}

// allow reports, as an error, whether the caller may write shared per-file
// state of a file platformOwned describes.
func (g sharedFileWriteGuard) allow(ctx context.Context, refusal string, platformOwned func() (bool, error)) error {
	tenant, ok := tenancy.FromContext(ctx)
	if !ok || tenant.OrganizationID == uuid.Nil {
		return nil
	}
	shared, err := platformOwned()
	if err != nil {
		slog.ErrorContext(ctx, "reading a file's library owner", "component", "api", "error", err)
		return sharedFileWriteUnavailable
	}
	if !shared {
		return nil
	}
	if admin, err := apimw.ActingAdmin(ctx); err != nil || !admin {
		return refusedSharedFileWrite(refusal)
	}
	claims := apimw.GetClaims(ctx)
	if claims == nil || g.platform == nil {
		return refusedSharedFileWrite(refusal)
	}
	platformAdmin, err := g.platform.IsPlatformAdmin(ctx, claims.UserID)
	if err != nil {
		slog.ErrorContext(ctx, "checking platform admin authority", "component", "api", "error", err)
		return sharedFileWriteUnavailable
	}
	if !platformAdmin {
		return refusedSharedFileWrite(refusal)
	}
	return nil
}

func (g sharedFileWriteGuard) allowFile(ctx context.Context, fileID int) error {
	return g.allow(ctx, http.StatusText(http.StatusForbidden), func() (bool, error) {
		return g.owners.MediaFilePlatformOwned(ctx, fileID)
	})
}

func (g sharedFileWriteGuard) allowStoredSubtitle(ctx context.Context, subtitleID int, refusal string) error {
	return g.allow(ctx, refusal, func() (bool, error) {
		return g.owners.StoredSubtitlePlatformOwned(ctx, subtitleID)
	})
}

// bloemSharedMarkers guards manual marker writes.
type bloemSharedMarkers struct {
	apiv2.MarkerService
	guard sharedFileWriteGuard
}

func (m bloemSharedMarkers) SetMarkers(ctx context.Context, access catalogpkg.AccessFilter, target handlers.MarkerTarget, changes handlers.MarkerChanges) (handlers.FileMarkersView, error) {
	fileID := target.FileID
	if target.ItemID != "" || fileID <= 0 {
		// An item names the file the write lands on only through the
		// service's own resolution; a read resolves it the same way.
		view, err := m.MarkerService.GetMarkers(ctx, access, target)
		if err != nil {
			return handlers.FileMarkersView{}, err
		}
		fileID = view.FileID
	}
	if err := m.guard.allowFile(ctx, fileID); err != nil {
		return handlers.FileMarkersView{}, err
	}
	return m.MarkerService.SetMarkers(ctx, access, target, changes)
}

func (m bloemSharedMarkers) ClearMarker(ctx context.Context, access catalogpkg.AccessFilter, fileID int, segment string) (handlers.FileMarkersView, error) {
	if err := m.guard.allowFile(ctx, fileID); err != nil {
		return handlers.FileMarkersView{}, err
	}
	return m.MarkerService.ClearMarker(ctx, access, fileID, segment)
}

// bloemSharedSubtitleUploads guards manual subtitle uploads.
type bloemSharedSubtitleUploads struct {
	apiv2.SubtitleUploadService
	guard sharedFileWriteGuard
}

func (u bloemSharedSubtitleUploads) UploadStoredSubtitle(ctx context.Context, access catalogpkg.AccessFilter, req subtitles.UploadRequest) (*subtitles.DownloadedSubtitle, error) {
	if err := u.guard.allowFile(ctx, req.MediaFileID); err != nil {
		return nil, err
	}
	return u.SubtitleUploadService.UploadStoredSubtitle(ctx, access, req)
}

// bloemSharedSubtitleDeletes guards stored subtitle deletion.
type bloemSharedSubtitleDeletes struct {
	apiv2.ViewerSubtitleDeleteService
	guard sharedFileWriteGuard
}

func (d bloemSharedSubtitleDeletes) DeleteViewerSubtitle(ctx context.Context, access catalogpkg.AccessFilter, id int, revision int64) error {
	// Silo's refusal for a subtitle the caller may not delete.
	if err := d.guard.allowStoredSubtitle(ctx, id, "Not authorized to delete this subtitle"); err != nil {
		return err
	}
	return d.ViewerSubtitleDeleteService.DeleteViewerSubtitle(ctx, access, id, revision)
}

// bloemSharedSubtitleSync guards subtitle timing: manual corrections and
// audio alignment, which writes one.
type bloemSharedSubtitleSync struct {
	apiv2.SubtitleSyncAPI
	guard sharedFileWriteGuard
}

func (s bloemSharedSubtitleSync) RequestStoredSubtitleSync(ctx context.Context, access catalogpkg.AccessFilter, id int) (*subsync.Job, error) {
	if err := s.guard.allowStoredSubtitle(ctx, id, http.StatusText(http.StatusForbidden)); err != nil {
		return nil, err
	}
	return s.SubtitleSyncAPI.RequestStoredSubtitleSync(ctx, access, id)
}

func (s bloemSharedSubtitleSync) SetStoredSubtitleTiming(ctx context.Context, access catalogpkg.AccessFilter, id int, revision int64, timing subtitles.Timing) (*subtitles.DownloadedSubtitle, error) {
	if err := s.guard.allowStoredSubtitle(ctx, id, http.StatusText(http.StatusForbidden)); err != nil {
		return nil, err
	}
	return s.SubtitleSyncAPI.SetStoredSubtitleTiming(ctx, access, id, revision, timing)
}

func (s bloemSharedSubtitleSync) StartSubtitleSync(ctx context.Context, access catalogpkg.AccessFilter, fileID int, key string) (*handlers.SubtitleSyncState, error) {
	if err := s.guard.allowFile(ctx, fileID); err != nil {
		return nil, err
	}
	return s.SubtitleSyncAPI.StartSubtitleSync(ctx, access, fileID, key)
}

func (s bloemSharedSubtitleSync) SetSubtitleSyncTiming(ctx context.Context, access catalogpkg.AccessFilter, fileID int, key string, revision int64, sha string, timing subtitles.Timing) (*handlers.SubtitleSyncState, error) {
	if err := s.guard.allowFile(ctx, fileID); err != nil {
		return nil, err
	}
	return s.SubtitleSyncAPI.SetSubtitleSyncTiming(ctx, access, fileID, key, revision, sha, timing)
}

// wireBloemSharedFileWrites wraps the v2 services that write shared per-file
// state with the platform-library guard.
func wireBloemSharedFileWrites(v2deps *apiv2.Dependencies, owners sharedFileOwners, platform auth.PlatformAdminAuthorizer) {
	guard := sharedFileWriteGuard{owners: owners, platform: platform}
	if v2deps.Markers != nil {
		v2deps.Markers = bloemSharedMarkers{MarkerService: v2deps.Markers, guard: guard}
	}
	if v2deps.SubtitleUploads != nil {
		v2deps.SubtitleUploads = bloemSharedSubtitleUploads{SubtitleUploadService: v2deps.SubtitleUploads, guard: guard}
	}
	if v2deps.ViewerSubtitleDelete != nil {
		v2deps.ViewerSubtitleDelete = bloemSharedSubtitleDeletes{ViewerSubtitleDeleteService: v2deps.ViewerSubtitleDelete, guard: guard}
	}
	if v2deps.SubtitleSync != nil {
		v2deps.SubtitleSync = bloemSharedSubtitleSync{SubtitleSyncAPI: v2deps.SubtitleSync, guard: guard}
	}
}
