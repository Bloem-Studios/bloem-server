package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/auth"
	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/subtitles"
	"github.com/Silo-Server/silo-server/internal/subtitles/subsync"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

const (
	platformFileID     = 10
	organizationFileID = 20
	platformSubtitleID = 30
	ownSubtitleID      = 40
)

type fakeSharedFileOwners struct{}

func (fakeSharedFileOwners) MediaFilePlatformOwned(_ context.Context, fileID int) (bool, error) {
	return fileID == platformFileID, nil
}

func (fakeSharedFileOwners) StoredSubtitlePlatformOwned(_ context.Context, id int) (bool, error) {
	return id == platformSubtitleID, nil
}

type fakePlatformAdmins map[int]bool

func (f fakePlatformAdmins) IsPlatformAdmin(_ context.Context, id int) (bool, error) {
	return f[id], nil
}

// recordingSharedWrites records which writes reached the wrapped services.
type recordingSharedWrites struct {
	apiv2.SubtitleSyncAPI
	writes int
}

func (r *recordingSharedWrites) GetMarkers(_ context.Context, _ catalogpkg.AccessFilter, target handlers.MarkerTarget) (handlers.FileMarkersView, error) {
	if target.ItemID == "movie:platform" {
		return handlers.FileMarkersView{FileID: platformFileID}, nil
	}
	return handlers.FileMarkersView{FileID: organizationFileID}, nil
}

func (r *recordingSharedWrites) SetMarkers(context.Context, catalogpkg.AccessFilter, handlers.MarkerTarget, handlers.MarkerChanges) (handlers.FileMarkersView, error) {
	r.writes++
	return handlers.FileMarkersView{}, nil
}

func (r *recordingSharedWrites) ClearMarker(context.Context, catalogpkg.AccessFilter, int, string) (handlers.FileMarkersView, error) {
	r.writes++
	return handlers.FileMarkersView{}, nil
}

func (r *recordingSharedWrites) UploadStoredSubtitle(context.Context, catalogpkg.AccessFilter, subtitles.UploadRequest) (*subtitles.DownloadedSubtitle, error) {
	r.writes++
	return &subtitles.DownloadedSubtitle{}, nil
}

func (r *recordingSharedWrites) GetViewerSubtitleForDeletion(context.Context, catalogpkg.AccessFilter, int) (*subtitles.DownloadedSubtitle, error) {
	return &subtitles.DownloadedSubtitle{}, nil
}

func (r *recordingSharedWrites) DeleteViewerSubtitle(context.Context, catalogpkg.AccessFilter, int, int64) error {
	r.writes++
	return nil
}

func (r *recordingSharedWrites) RequestStoredSubtitleSync(context.Context, catalogpkg.AccessFilter, int) (*subsync.Job, error) {
	r.writes++
	return &subsync.Job{}, nil
}

func (r *recordingSharedWrites) SetStoredSubtitleTiming(context.Context, catalogpkg.AccessFilter, int, int64, subtitles.Timing) (*subtitles.DownloadedSubtitle, error) {
	r.writes++
	return &subtitles.DownloadedSubtitle{}, nil
}

func (r *recordingSharedWrites) StartSubtitleSync(context.Context, catalogpkg.AccessFilter, int, string) (*handlers.SubtitleSyncState, error) {
	r.writes++
	return &handlers.SubtitleSyncState{}, nil
}

func (r *recordingSharedWrites) SetSubtitleSyncTiming(context.Context, catalogpkg.AccessFilter, int, string, int64, string, subtitles.Timing) (*handlers.SubtitleSyncState, error) {
	r.writes++
	return &handlers.SubtitleSyncState{}, nil
}

// sharedWrites runs every guarded write against one file or subtitle of the
// platform library (platform true) or of the organization's own library.
func sharedWrites(ctx context.Context, deps apiv2.Dependencies, platform bool) []error {
	file, item, subtitle := organizationFileID, "movie:own", ownSubtitleID
	if platform {
		file, item, subtitle = platformFileID, "movie:platform", platformSubtitleID
	}
	var access catalogpkg.AccessFilter
	var errs []error
	collect := func(err error) { errs = append(errs, err) }
	_, err := deps.Markers.SetMarkers(ctx, access, handlers.MarkerTarget{FileID: file}, nil)
	collect(err)
	_, err = deps.Markers.SetMarkers(ctx, access, handlers.MarkerTarget{ItemID: item}, nil)
	collect(err)
	_, err = deps.Markers.ClearMarker(ctx, access, file, "intro")
	collect(err)
	_, err = deps.SubtitleUploads.UploadStoredSubtitle(ctx, access, subtitles.UploadRequest{MediaFileID: file})
	collect(err)
	collect(deps.ViewerSubtitleDelete.DeleteViewerSubtitle(ctx, access, subtitle, 1))
	_, err = deps.SubtitleSync.RequestStoredSubtitleSync(ctx, access, subtitle)
	collect(err)
	_, err = deps.SubtitleSync.SetStoredSubtitleTiming(ctx, access, subtitle, 1, subtitles.Timing{})
	collect(err)
	_, err = deps.SubtitleSync.StartSubtitleSync(ctx, access, file, "k")
	collect(err)
	_, err = deps.SubtitleSync.SetSubtitleSyncTiming(ctx, access, file, "k", 1, "sha", subtitles.Timing{})
	collect(err)
	return errs
}

func guardedSharedWrites() (apiv2.Dependencies, *recordingSharedWrites) {
	inner := &recordingSharedWrites{}
	deps := apiv2.Dependencies{}
	deps.Markers, deps.SubtitleUploads, deps.ViewerSubtitleDelete, deps.SubtitleSync = inner, inner, inner, inner
	wireBloemSharedFileWrites(&deps, fakeSharedFileOwners{}, fakePlatformAdmins{1: true})
	return deps, inner
}

func sharedWriteContext(userID int, role string, organization bool) context.Context {
	ctx := apimw.SetClaims(context.Background(), &auth.Claims{UserID: userID, Role: role})
	ctx = apimw.SetActingAdminDecider(ctx, func(context.Context, apimw.ActingAdminRequest) (bool, error) { return true, nil })
	if organization {
		ctx = tenancy.WithContext(ctx, tenancy.Context{OrganizationID: uuid.New(), AccountID: userID})
	}
	return ctx
}

func TestSharedFileWritesOnPlatformLibrariesArePlatformAdminOnly(t *testing.T) {
	member := sharedWriteContext(2, models.RoleUser, true)
	deps, inner := guardedSharedWrites()
	for i, err := range sharedWrites(member, deps, true) {
		var apiErr *handlers.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
			t.Errorf("member write %d on a platform library: err = %v, want 403", i, err)
		}
	}
	if inner.writes != 0 {
		t.Fatalf("%d member writes reached a platform library's file", inner.writes)
	}

	// A role-admin account that is not a platform admin is refused too.
	stale := sharedWriteContext(3, models.RoleAdmin, true)
	for i, err := range sharedWrites(stale, deps, true) {
		if err == nil {
			t.Errorf("non-platform admin write %d on a platform library was allowed", i)
		}
	}

	for name, ctx := range map[string]context.Context{
		"platform admin": sharedWriteContext(1, models.RoleAdmin, true),
	} {
		deps, inner := guardedSharedWrites()
		for i, err := range sharedWrites(ctx, deps, true) {
			if err != nil {
				t.Errorf("%s write %d on a platform library: %v", name, i, err)
			}
		}
		if inner.writes != 9 {
			t.Errorf("%s: %d writes reached the services, want 9", name, inner.writes)
		}
	}
}

func TestSharedFileWritesStayOpenOnOwnLibrariesAndPlainSilo(t *testing.T) {
	for name, c := range map[string]struct {
		ctx      context.Context
		platform bool
	}{
		"member on own library":        {sharedWriteContext(2, models.RoleUser, true), false},
		"no organization (plain Silo)": {sharedWriteContext(2, models.RoleUser, false), true},
	} {
		deps, inner := guardedSharedWrites()
		for i, err := range sharedWrites(c.ctx, deps, c.platform) {
			if err != nil {
				t.Errorf("%s write %d: %v", name, i, err)
			}
		}
		if inner.writes != 9 {
			t.Errorf("%s: %d writes reached the services, want 9", name, inner.writes)
		}
	}
}
