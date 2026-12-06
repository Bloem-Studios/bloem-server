package handlers

import (
	"net/http"
	"runtime"
	"strings"
	"time"
)

// BloemSupportRuntime summarizes non-sensitive Go runtime characteristics for
// the redacted platform support bundle.
type BloemSupportRuntime struct {
	GoVersion    string `json:"go_version" doc:"Go toolchain version that built the running server."`
	GOOS         string `json:"goos" doc:"Target operating system of the running binary."`
	GOARCH       string `json:"goarch" doc:"Target architecture of the running binary."`
	NumCPU       int    `json:"num_cpu" doc:"Number of logical CPUs usable by the running process."`
	NumGoroutine int    `json:"num_goroutine" doc:"Number of goroutines that currently exist."`
}

// BloemSupportBundle is a secret-free diagnostic snapshot for platform
// administrators.
type BloemSupportBundle struct {
	GeneratedAt time.Time           `json:"generated_at" doc:"UTC timestamp when the bundle was generated."`
	Redacted    bool                `json:"redacted" doc:"Always true; secrets, credentials and environment values are excluded."`
	Runtime     BloemSupportRuntime `json:"runtime" doc:"Non-sensitive Go runtime summary for the running process."`
	Storage     BloemStorageStatus  `json:"storage" doc:"In-memory storage trouble and fallback root report."`
}

// HandleBloemSupportBundle handles GET /admin/platform/storage/support-bundle:
// a redacted, secret-free platform diagnostic snapshot combining Go runtime
// telemetry and the in-memory storage status report.
func HandleBloemSupportBundle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !requireStreamInsightsPlatform(w, r) {
		return
	}
	if wantsSupportBundleDownload(r.URL.Query().Get("download")) {
		w.Header().Set("Content-Disposition", `attachment; filename="bloem-support-bundle.json"`)
	}
	storage, _ := bloemStorageStatusReport(r.Context())
	bundle := BloemSupportBundle{
		GeneratedAt: time.Now().UTC(),
		Redacted:    true,
		Runtime: BloemSupportRuntime{
			GoVersion:    runtime.Version(),
			GOOS:         runtime.GOOS,
			GOARCH:       runtime.GOARCH,
			NumCPU:       runtime.NumCPU(),
			NumGoroutine: runtime.NumGoroutine(),
		},
		Storage: storage,
	}
	writeJSON(w, http.StatusOK, bundle)
}

func wantsSupportBundleDownload(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true":
		return true
	default:
		return false
	}
}
