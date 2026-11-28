package main

// Bloem-owned tests for this package. Kept out of Silo's own test files so
// upstream merges do not conflict here; see contracts/seams.txt.

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/pluginhost"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/worker"
)

type lifecycleWorkerStub struct {
	started chan struct{}
	stopped chan struct{}
}

func (w *lifecycleWorkerStub) Run(ctx context.Context) {
	close(w.started)
	<-ctx.Done()
	close(w.stopped)
}

func TestStartAdminPeopleBackgroundWorkerOwnsLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	worker := &lifecycleWorkerStub{started: make(chan struct{}), stopped: make(chan struct{})}

	startAdminPeopleBackgroundWorker(ctx, worker)
	select {
	case <-worker.started:
	case <-time.After(time.Second):
		t.Fatal("admin people worker did not start")
	}

	cancel()
	select {
	case <-worker.stopped:
	case <-time.After(time.Second):
		t.Fatal("admin people worker did not stop with application context")
	}
}

type workerShutdownRecorder struct {
	mu     sync.Mutex
	events []string
}

func (r *workerShutdownRecorder) record(event string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *workerShutdownRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.events...)
}

type reconcilerShutdownStub struct {
	recorder *workerShutdownRecorder
	waitErr  error
}

func (s *reconcilerShutdownStub) Stop() {
	s.recorder.record("reconciler-stop")
}

func (s *reconcilerShutdownStub) StopAndWait(context.Context) error {
	s.recorder.record("reconciler-wait")
	return s.waitErr
}

type heartbeatShutdownStub struct {
	recorder   *workerShutdownRecorder
	waitErr    error
	cleanupErr error
}

func (s *heartbeatShutdownStub) Stop() {
	s.recorder.record("heartbeat-stop")
}

func (s *heartbeatShutdownStub) StopAndWait(context.Context) error {
	s.recorder.record("heartbeat-wait")
	return s.waitErr
}

func (s *heartbeatShutdownStub) CleanupSelf(context.Context) error {
	s.recorder.record("cleanup")
	return s.cleanupErr
}

func TestJoinSharedWorkersSignalsBothBeforeJoiningEither(t *testing.T) {
	recorder := &workerShutdownRecorder{}
	reconciler := &reconcilerShutdownStub{recorder: recorder}
	heartbeat := &heartbeatShutdownStub{recorder: recorder}

	result := joinSharedWorkers(context.Background(), reconciler, heartbeat)
	if result.reconcilerJoinErr != nil || result.heartbeatJoinErr != nil || !result.cleanupAllowed() {
		t.Fatalf("join result = %+v, want both joined and cleanup allowed", result)
	}
	// Cleanup is Silo's own shutdown step, after the watch time is saved.
	want := []string{"reconciler-stop", "heartbeat-stop", "reconciler-wait", "heartbeat-wait"}
	if got := recorder.snapshot(); !slices.Equal(got, want) {
		t.Fatalf("shutdown events = %v, want %v", got, want)
	}
}

func TestJoinSharedWorkersRefusesCleanupAfterEitherJoinError(t *testing.T) {
	reconcilerErr := errors.New("reconciler blocked")
	heartbeatErr := errors.New("heartbeat blocked")
	tests := []struct {
		name              string
		reconcilerWaitErr error
		heartbeatWaitErr  error
	}{
		{name: "reconciler join", reconcilerWaitErr: reconcilerErr},
		{name: "heartbeat join", heartbeatWaitErr: heartbeatErr},
		{name: "both joins", reconcilerWaitErr: reconcilerErr, heartbeatWaitErr: heartbeatErr},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &workerShutdownRecorder{}
			reconciler := &reconcilerShutdownStub{recorder: recorder, waitErr: tc.reconcilerWaitErr}
			heartbeat := &heartbeatShutdownStub{recorder: recorder, waitErr: tc.heartbeatWaitErr}

			result := joinSharedWorkers(context.Background(), reconciler, heartbeat)
			if !errors.Is(result.reconcilerJoinErr, tc.reconcilerWaitErr) {
				t.Fatalf("reconciler join error = %v, want %v", result.reconcilerJoinErr, tc.reconcilerWaitErr)
			}
			if !errors.Is(result.heartbeatJoinErr, tc.heartbeatWaitErr) {
				t.Fatalf("heartbeat join error = %v, want %v", result.heartbeatJoinErr, tc.heartbeatWaitErr)
			}
			if result.cleanupAllowed() {
				t.Fatal("cleanup allowed after a failed join; a late writer could recreate the rows")
			}
		})
	}
}

func TestBloemJoinSharedWorkersAcceptsNilConcreteWriters(t *testing.T) {
	var reconciler *worker.Reconciler
	var heartbeat *worker.HeartbeatWriter
	if !bloemJoinSharedWorkers(t.Context(), reconciler, heartbeat) {
		t.Fatal("no writers to join, so cleanup must be allowed")
	}
}

// TestBloemNodeURLPrefersNODEURL keeps a replica's heartbeat on the URL the
// operator set in NODE_URL (Live TV ownership and cross-replica stops reach it
// there) and falls back to Silo's derived URL when NODE_URL is unset or blank.
func TestBloemNodeURLPrefersNODEURL(t *testing.T) {
	const derived = "http://api-1:8080"
	t.Setenv("NODE_URL", "")
	if got := bloemNodeURL(derived); got != derived {
		t.Fatalf("unset NODE_URL: got %q, want %q", got, derived)
	}
	t.Setenv("NODE_URL", "   ")
	if got := bloemNodeURL(derived); got != derived {
		t.Fatalf("blank NODE_URL: got %q, want %q", got, derived)
	}
	t.Setenv("NODE_URL", " https://api-1.internal:8443 ")
	if got := bloemNodeURL(derived); got != "https://api-1.internal:8443" {
		t.Fatalf("set NODE_URL: got %q", got)
	}
}

// TestMainKeepsBloemOwnLines keeps the Bloem lines that follow a Silo line in
// main.go and replace what it built. Each was once folded into the Silo line;
// as its own line it survives Silo merges cleanly, but a conflict resolved in
// Silo's favor could drop it silently, so the source is checked here.
func TestMainKeepsBloemOwnLines(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"nodeURL = bloemNodeURL(nodeURL)",
		"brandingSvc = branding.NewService(orgdomains.NewSettingsOverlay(settingsRepo, orgDirectory, orgDomainStore, orgdomains.OverlayOptions{}), brandingStore)",
		"rootHandler = orgdomains.WrapListener(rootHandler, ipResolver, orgDirectory)",
		"compatDeps.FileResolver = bloemGuardNativeStorageFiles(deps.FileRepo)",
		"compatDeps.ArtworkHandler = apiv2.NewBloemArtworkHandler(deps.Blobs.Assets, deps.ArtworkSigner, deps.ArtworkRepair, storageCovers(deps))",
		"libDataSource = wrapBloemPluginLibrarySource(libDataSource, deps.DB)",
	} {
		if !strings.Contains(string(src), line) {
			t.Errorf("main.go lost Bloem's line %q", line)
		}
	}
}

type stubPluginLibrarySource struct {
	records   []pluginhost.LibraryRecord
	gotUserID string
	gotTenant tenancy.Context
	hasTenant bool
}

func (s *stubPluginLibrarySource) List(ctx context.Context, userID string) ([]pluginhost.LibraryRecord, error) {
	s.gotUserID = userID
	s.gotTenant, s.hasTenant = tenancy.FromContext(ctx)
	return s.records, nil
}

func TestBloemPluginLibrarySourceBoundsUserLibrariesToOrganization(t *testing.T) {
	orgID := uuid.New()
	inner := &stubPluginLibrarySource{
		records: []pluginhost.LibraryRecord{
			{ID: "1", Name: "Org Movies"},
			{ID: "2", Name: "Other Org Movies"},
			{ID: "3", Name: "Org Series"},
		},
	}
	src := bloemPluginLibrarySource{
		inner: inner,
		tenants: func(_ context.Context, accountID int) (tenancy.Context, error) {
			if accountID != 42 {
				return tenancy.Context{}, tenancy.ErrTenantNotFoundOrHidden
			}
			return tenancy.Context{OrganizationID: orgID, AccountID: accountID}, nil
		},
		resources: func(_ context.Context, tenant tenancy.Context) ([]int, error) {
			if tenant.OrganizationID != orgID {
				t.Fatalf("unexpected organization %s", tenant.OrganizationID)
			}
			return []int{1, 3}, nil
		},
	}

	// Server-wide listing passes straight through.
	all, err := src.List(t.Context(), "")
	if err != nil || len(all) != 3 {
		t.Fatalf("List(empty) = (%v, %v), want 3 records", all, err)
	}

	// User-scoped listing supplies validated tenancy to inner and intersects with org libraries.
	scoped, err := src.List(t.Context(), "42")
	if err != nil {
		t.Fatalf("List(42) error = %v", err)
	}
	if !inner.hasTenant || inner.gotTenant.OrganizationID != orgID || inner.gotTenant.AccountID != 42 {
		t.Fatalf("inner did not receive validated tenant: has=%t tenant=%+v", inner.hasTenant, inner.gotTenant)
	}
	if len(scoped) != 2 || scoped[0].ID != "1" || scoped[1].ID != "3" {
		t.Fatalf("List(42) = %+v, want only org libraries [1, 3]", scoped)
	}

	// Unknown/suspended tenant fails closed to empty list without calling inner.
	hidden, err := src.List(t.Context(), "99")
	if err != nil || len(hidden) != 0 {
		t.Fatalf("List(99) = (%v, %v), want empty without error", hidden, err)
	}
}
