package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/storagetrouble"
)

// BloemStorageTroubleFolder is one library root the server has learned is
// failing.
type BloemStorageTroubleFolder struct {
	LibraryID int       `json:"library_id" doc:"The library the root belongs to."`
	Root      string    `json:"root" doc:"The library root path."`
	Reason    string    `json:"reason" doc:"Short machine reason the root is in trouble."`
	Since     time.Time `json:"since" doc:"When the root was first marked as in trouble."`
	LastCheck time.Time `json:"last_check" doc:"When the root was last probed for recovery; the zero time before the first probe."`
}

// BloemStorageFallbackRoot is one configured fallback root.
type BloemStorageFallbackRoot struct {
	LibraryID int    `json:"library_id" doc:"The library the fallback root belongs to."`
	Path      string `json:"path" doc:"The fallback root path."`
}

// BloemStorageStatus is the storage trouble and fallback report.
type BloemStorageStatus struct {
	Healthy          bool                        `json:"healthy" doc:"False when any library root is in trouble."`
	FoldersInTrouble []BloemStorageTroubleFolder `json:"folders_in_trouble" nullable:"false" doc:"Every library root currently in trouble, sorted by path. Empty when nothing is wrong or no tracker is running."`
	FilesInTrouble   int                         `json:"files_in_trouble" doc:"How many single files are in trouble because they repeatedly failed to read, each failure confirmed by a read check."`
	FallbackRoots    []BloemStorageFallbackRoot  `json:"fallback_roots" nullable:"false" doc:"The configured fallback roots, sorted by path. Empty when none are configured."`
}

// HandleBloemStorageStatus handles GET /admin/platform/storage/status: what
// the storage trouble tracker has learned and which fallback roots exist, for
// platform admins and for alerting that polls it. It reads memory and never
// touches the storage.
func HandleBloemStorageStatus(w http.ResponseWriter, r *http.Request) {
	if !requireStreamInsightsPlatform(w, r) {
		return
	}
	report, _ := bloemStorageStatusReport(r.Context())
	writeJSON(w, http.StatusOK, report)
}

// bloemStorageStatusReport is the storage status as the admin endpoint and
// the operator metrics (BloemStorageCollector) report it: the process-wide
// storage trouble tracker's folders and files in trouble and the fallback
// registry's roots. It reads memory only; it never fails today, and the
// error is there so a caller that must fail closed has one to check.
func bloemStorageStatusReport(context.Context) (BloemStorageStatus, error) {
	report := BloemStorageStatus{
		Healthy:          true,
		FoldersInTrouble: []BloemStorageTroubleFolder{},
		FallbackRoots:    []BloemStorageFallbackRoot{},
	}
	if t := storagetrouble.Default(); t != nil {
		for _, e := range t.Snapshot() {
			report.Healthy = false
			report.FoldersInTrouble = append(report.FoldersInTrouble, BloemStorageTroubleFolder{
				LibraryID: e.LibraryID, Root: e.Root, Reason: e.Reason, Since: e.Since, LastCheck: e.LastCheck,
			})
		}
		report.FilesInTrouble = len(t.TroubledFiles())
	}
	for _, root := range fallbackroots.Default().Roots() {
		report.FallbackRoots = append(report.FallbackRoots, BloemStorageFallbackRoot{LibraryID: root.LibraryID, Path: root.Path})
	}
	return report, nil
}
