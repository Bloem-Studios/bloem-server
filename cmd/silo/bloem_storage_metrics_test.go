package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// The storage trouble tracker the server starts registers its gauges on the
// default registry, which the operator metrics listener serves, so a scrape
// of /metrics reads the storage status under the exact names monitoring
// depends on.
func TestMetricsListenerServesStorageGauges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(func() { storagetrouble.SetDefault(nil); fallbackroots.SetDefault(nil) })
	fallbackroots.SetDefault(fallbackroots.NewRegistry([]fallbackroots.Root{{LibraryID: 2, Path: "/mnt/copy"}}))
	tracker := startBloemStorageTrouble(ctx, &api.Dependencies{})
	tracker.MarkFolder(storagetrouble.Folder{LibraryID: 2, Root: "/mnt/gone"}, "playback")

	rec := httptest.NewRecorder()
	newMetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, err := io.ReadAll(rec.Result().Body)
	if err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics: %d %v", rec.Code, err)
	}
	var lines []string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "bloem_storage_") {
			lines = append(lines, line)
		}
	}
	t.Logf("/metrics:\n%s", strings.Join(lines, "\n"))
	for _, want := range []string{
		`^bloem_storage_fallback_roots 1$`,
		`^bloem_storage_files_in_trouble 0$`,
		`^bloem_storage_folders_in_trouble 1$`,
		`^bloem_storage_last_scrape_timestamp_seconds \d\.\d+e\+09$`,
		`^bloem_storage_status_up 1$`,
	} {
		re := regexp.MustCompile(want)
		found := false
		for _, line := range lines {
			found = found || re.MatchString(line)
		}
		if !found {
			t.Errorf("no line matches %s in:\n%s", want, strings.Join(lines, "\n"))
		}
	}
}
