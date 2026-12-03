package libraryingest

import (
	"slices"

	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
)

// declaresComics reports whether the source serves comics. A manga library
// reads them like manga, but its series are left out of manga enrichment,
// whose providers describe manga, not comics.
func declaresComics(description *storagev1.DescribeResponse, sourceID string) bool {
	for _, source := range description.GetSources() {
		if source.GetId() == sourceID {
			return slices.Contains(source.GetMediaKinds(), "comics")
		}
	}
	return false
}
