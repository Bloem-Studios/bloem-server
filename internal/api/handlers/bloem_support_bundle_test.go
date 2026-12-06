package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

func supportBundleRequest(target string, claims *auth.AdminContextClaims) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if claims != nil {
		req = req.WithContext(middleware.SetAdminContextClaims(req.Context(), *claims))
	}
	rec := httptest.NewRecorder()
	HandleBloemSupportBundle(rec, req)
	return rec
}

func TestBloemSupportBundleRequiresPlatformAdmin(t *testing.T) {
	for name, claims := range map[string]*auth.AdminContextClaims{
		"no context":      nil,
		"organization":    {Scope: auth.AdminScopeOrganization, AccountID: 1},
		"missing account": {Scope: auth.AdminScopePlatform, AccountID: 0},
	} {
		rec := supportBundleRequest("/admin/platform/storage/support-bundle", claims)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", name, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("%s: Cache-Control = %q, want %q", name, got, "private, no-store")
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("%s: X-Content-Type-Options = %q, want %q", name, got, "nosniff")
		}
	}
}

func TestBloemSupportBundleReturnsRedactedSnapshot(t *testing.T) {
	tr := storagetrouble.New(storagetrouble.Options{
		Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: false} },
	})
	tr.MarkFolder(storagetrouble.Folder{LibraryID: 4, Root: "/mnt/offline"}, "playback")
	storagetrouble.SetDefault(tr)
	t.Cleanup(func() { storagetrouble.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 4, Path: "/mnt/fallback"}}))
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })

	rec := supportBundleRequest("/admin/platform/storage/support-bundle", &auth.AdminContextClaims{
		Scope:     auth.AdminScopePlatform,
		AccountID: 1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want %q", got, "private, no-store")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want %q", got, "nosniff")
	}
	if got := rec.Header().Get("Content-Disposition"); got != "" {
		t.Fatalf("Content-Disposition = %q, want empty", got)
	}

	var got BloemSupportBundle
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Redacted {
		t.Fatal("redacted = false, want true")
	}
	if got.GeneratedAt.IsZero() {
		t.Fatal("generated_at is zero")
	}
	if got.Runtime.GoVersion == "" || got.Runtime.GoVersion != runtime.Version() {
		t.Fatalf("go_version = %q, want %q", got.Runtime.GoVersion, runtime.Version())
	}
	if got.Runtime.GOOS == "" || got.Runtime.GOOS != runtime.GOOS {
		t.Fatalf("goos = %q, want %q", got.Runtime.GOOS, runtime.GOOS)
	}
	if got.Runtime.GOARCH == "" || got.Runtime.GOARCH != runtime.GOARCH {
		t.Fatalf("goarch = %q, want %q", got.Runtime.GOARCH, runtime.GOARCH)
	}
	if got.Runtime.NumCPU <= 0 {
		t.Fatalf("num_cpu = %d, want > 0", got.Runtime.NumCPU)
	}
	if got.Runtime.NumGoroutine <= 0 {
		t.Fatalf("num_goroutine = %d, want > 0", got.Runtime.NumGoroutine)
	}
	if got.Storage.Healthy {
		t.Fatal("storage.healthy = true with a folder in trouble")
	}
	if len(got.Storage.FoldersInTrouble) != 1 || got.Storage.FoldersInTrouble[0].Root != "/mnt/offline" {
		t.Fatalf("storage.folders_in_trouble = %+v", got.Storage.FoldersInTrouble)
	}
	if len(got.Storage.FallbackRoots) != 1 || got.Storage.FallbackRoots[0].Path != "/mnt/fallback" {
		t.Fatalf("storage.fallback_roots = %+v", got.Storage.FallbackRoots)
	}
}

func TestBloemSupportBundleDownloadHeader(t *testing.T) {
	storagetrouble.SetDefault(nil)
	fallbackroots.SetDefault(nil)
	claims := &auth.AdminContextClaims{Scope: auth.AdminScopePlatform, AccountID: 1}
	wantDisposition := `attachment; filename="bloem-support-bundle.json"`

	for _, query := range []string{"download=1", "download=true", "download=TRUE"} {
		rec := supportBundleRequest("/admin/platform/storage/support-bundle?"+query, claims)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", query, rec.Code, rec.Body)
		}
		if got := rec.Header().Get("Content-Disposition"); got != wantDisposition {
			t.Fatalf("%s: Content-Disposition = %q, want %q", query, got, wantDisposition)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("%s: Cache-Control = %q, want %q", query, got, "private, no-store")
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("%s: X-Content-Type-Options = %q, want %q", query, got, "nosniff")
		}
	}

	for _, query := range []string{"download=0", "download=false"} {
		rec := supportBundleRequest("/admin/platform/storage/support-bundle?"+query, claims)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", query, rec.Code)
		}
		if got := rec.Header().Get("Content-Disposition"); got != "" {
			t.Fatalf("%s: Content-Disposition = %q, want empty", query, got)
		}
	}
}
