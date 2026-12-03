package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

func storageStatusRequest(claims *auth.AdminContextClaims) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/admin/platform/storage/status", nil)
	if claims != nil {
		req = req.WithContext(middleware.SetAdminContextClaims(req.Context(), *claims))
	}
	rec := httptest.NewRecorder()
	HandleBloemStorageStatus(rec, req)
	return rec
}

func TestStorageStatusListsTroubledFolders(t *testing.T) {
	tr := storagetrouble.New(storagetrouble.Options{
		Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: false} },
	})
	tr.MarkFolder(storagetrouble.Folder{LibraryID: 2, Root: "/mnt/gone"}, "playback")
	storagetrouble.SetDefault(tr)
	t.Cleanup(func() { storagetrouble.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/mnt/copy"}}))
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })

	rec := storageStatusRequest(&auth.AdminContextClaims{Scope: auth.AdminScopePlatform, AccountID: 1})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got BloemStorageStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Healthy {
		t.Fatal("healthy = true with a folder in trouble")
	}
	if len(got.FoldersInTrouble) != 1 || got.FoldersInTrouble[0].Root != "/mnt/gone" ||
		got.FoldersInTrouble[0].LibraryID != 2 || got.FoldersInTrouble[0].Reason != "playback" ||
		got.FoldersInTrouble[0].Since.IsZero() {
		t.Fatalf("folders = %+v", got.FoldersInTrouble)
	}
	if len(got.FallbackRoots) != 1 || got.FallbackRoots[0].Path != "/mnt/copy" || got.FallbackRoots[0].LibraryID != 2 {
		t.Fatalf("fallback roots = %+v", got.FallbackRoots)
	}
	if got.FilesInTrouble != 0 {
		t.Fatalf("files = %d", got.FilesInTrouble)
	}
}

func TestStorageStatusRequiresPlatformAdmin(t *testing.T) {
	for name, claims := range map[string]*auth.AdminContextClaims{
		"no context":   nil,
		"organization": {Scope: auth.AdminScopeOrganization, AccountID: 1},
	} {
		if rec := storageStatusRequest(claims); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", name, rec.Code)
		}
	}
}

func TestStorageStatusNoTracker(t *testing.T) {
	storagetrouble.SetDefault(nil)
	fallbackroots.SetDefault(nil)
	rec := storageStatusRequest(&auth.AdminContextClaims{Scope: auth.AdminScopePlatform, AccountID: 1})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	want := "{\"healthy\":true,\"folders_in_trouble\":[],\"files_in_trouble\":0,\"fallback_roots\":[]}\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %q", got)
	}
}
