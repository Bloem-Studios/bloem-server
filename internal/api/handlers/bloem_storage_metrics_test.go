package handlers

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// storageMetricsAt is a collector whose clock reads at.
func storageMetricsAt(at time.Time) *BloemStorageCollector {
	c := NewBloemStorageCollector()
	c.now = func() time.Time { return at }
	return c
}

var storageMetricNames = []string{
	"bloem_storage_folders_in_trouble", "bloem_storage_files_in_trouble", "bloem_storage_fallback_roots",
	"bloem_storage_status_up", "bloem_storage_last_scrape_timestamp_seconds",
}

// The gauges report what the storage status endpoint reports, from the
// same tracker and registry.
func TestStorageMetricsReportTheStatus(t *testing.T) {
	tr := storagetrouble.New(storagetrouble.Options{
		Probe: func(context.Context, string) rootcheck.Result { return rootcheck.Result{Reachable: false} },
	})
	tr.MarkFolder(storagetrouble.Folder{LibraryID: 2, Root: "/mnt/gone"}, "playback")
	storagetrouble.SetDefault(tr)
	t.Cleanup(func() { storagetrouble.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/mnt/copy"}, {LibraryID: 3, Path: "/mnt/copy2"}}))
	t.Cleanup(func() { fallbackroots.SetDefault(nil) })

	want := `
# HELP bloem_storage_fallback_roots Number of configured fallback roots.
# TYPE bloem_storage_fallback_roots gauge
bloem_storage_fallback_roots 2
# HELP bloem_storage_files_in_trouble Number of single files in trouble (the storage status files_in_trouble).
# TYPE bloem_storage_files_in_trouble gauge
bloem_storage_files_in_trouble 0
# HELP bloem_storage_folders_in_trouble Number of library roots in trouble (the storage status folders_in_trouble).
# TYPE bloem_storage_folders_in_trouble gauge
bloem_storage_folders_in_trouble 1
# HELP bloem_storage_last_scrape_timestamp_seconds Unix time the storage status was computed.
# TYPE bloem_storage_last_scrape_timestamp_seconds gauge
bloem_storage_last_scrape_timestamp_seconds 1.7647632005e+09
# HELP bloem_storage_status_up 1 when the storage status was computed; 0 when it failed or timed out, and the trouble gauges are then absent.
# TYPE bloem_storage_status_up gauge
bloem_storage_status_up 1
`
	c := storageMetricsAt(time.Unix(1764763200, 500_000_000))
	if err := testutil.CollectAndCompare(c, strings.NewReader(want), storageMetricNames...); err != nil {
		t.Fatal(err)
	}
}

// With no tracker and no fallback registry the status is healthy and the
// gauges say so: nothing in trouble, no roots.
func TestStorageMetricsWithoutTrackerOrRegistry(t *testing.T) {
	storagetrouble.SetDefault(nil)
	fallbackroots.SetDefault(nil)
	want := `
# HELP bloem_storage_fallback_roots Number of configured fallback roots.
# TYPE bloem_storage_fallback_roots gauge
bloem_storage_fallback_roots 0
# HELP bloem_storage_files_in_trouble Number of single files in trouble (the storage status files_in_trouble).
# TYPE bloem_storage_files_in_trouble gauge
bloem_storage_files_in_trouble 0
# HELP bloem_storage_folders_in_trouble Number of library roots in trouble (the storage status folders_in_trouble).
# TYPE bloem_storage_folders_in_trouble gauge
bloem_storage_folders_in_trouble 0
# HELP bloem_storage_status_up 1 when the storage status was computed; 0 when it failed or timed out, and the trouble gauges are then absent.
# TYPE bloem_storage_status_up gauge
bloem_storage_status_up 1
`
	c := storageMetricsAt(time.Unix(1764763200, 0))
	if err := testutil.CollectAndCompare(c, strings.NewReader(want), storageMetricNames[:4]...); err != nil {
		t.Fatal(err)
	}
}

const storageMetricsDown = `
# HELP bloem_storage_last_scrape_timestamp_seconds Unix time the storage status was computed.
# TYPE bloem_storage_last_scrape_timestamp_seconds gauge
bloem_storage_last_scrape_timestamp_seconds 1.764763201e+09
# HELP bloem_storage_status_up 1 when the storage status was computed; 0 when it failed or timed out, and the trouble gauges are then absent.
# TYPE bloem_storage_status_up gauge
bloem_storage_status_up 0
`

// A status that fails, or panics, fails closed: only up 0 and the
// timestamp, never zero or stale trouble values.
func TestStorageMetricsFailClosed(t *testing.T) {
	for name, status := range map[string]func(context.Context) (BloemStorageStatus, error){
		"error": func(context.Context) (BloemStorageStatus, error) {
			return BloemStorageStatus{}, errors.New("status unavailable")
		},
		"panic": func(context.Context) (BloemStorageStatus, error) { panic("status broke") },
	} {
		t.Run(name, func(t *testing.T) {
			c := storageMetricsAt(time.Unix(1764763201, 0))
			c.status = status
			if err := testutil.CollectAndCompare(c, strings.NewReader(storageMetricsDown), storageMetricNames...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A status that does not answer within the timeout fails closed, and while
// it is still stuck the next scrape fails at once instead of piling up
// another computation.
func TestStorageMetricsTimeOut(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var calls atomic.Int32
	c := storageMetricsAt(time.Unix(1764763201, 0))
	c.timeout = 20 * time.Millisecond
	c.status = func(ctx context.Context) (BloemStorageStatus, error) {
		calls.Add(1)
		<-release
		return BloemStorageStatus{}, nil
	}
	for range 2 {
		if err := testutil.CollectAndCompare(c, strings.NewReader(storageMetricsDown), storageMetricNames...); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("the stuck status was started %d times, want once", n)
	}
}
