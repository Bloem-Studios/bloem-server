package audiobooks

import (
	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/catalog"
)

// bloemABSTransportDenials carries Bloem's playback and download policy from
// the resolved scope into the ABS access filter, so the ABS byte routes can
// refuse a browse-only principal (abs/bloem_playback_policy.go). The filter's
// catalog predicates are unchanged: such a principal still browses.
func bloemABSTransportDenials(scope access.Scope) catalog.BloemTransportDenials {
	return catalog.BloemTransportDenials{
		PlaybackDenied: !scope.PlaybackAllowed,
		DownloadDenied: !scope.DownloadAllowed,
	}
}
