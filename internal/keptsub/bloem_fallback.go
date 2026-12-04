package keptsub

import (
	"context"
	"slices"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// bloemShownEpisodeFiles lists an episode's files as the catalog shows them
// (catalog.HideFallbackVersions) and excludes fallback copies altogether
// (fallbackroots.SkipsBackgroundReads): background subtitle prefetch must
// never speculatively read fallback storage even while primary storage is in
// trouble or when a next episode exists only on fallback storage.
type bloemShownEpisodeFiles struct {
	EpisodeFiles
}

func (f bloemShownEpisodeFiles) GetByEpisodeID(ctx context.Context, episodeID string) ([]*models.MediaFile, error) {
	files, err := f.EpisodeFiles.GetByEpisodeID(ctx, episodeID)
	if err != nil {
		return files, err
	}
	shown := catalog.HideFallbackVersions(files)
	return slices.DeleteFunc(shown, func(mf *models.MediaFile) bool {
		return mf != nil && fallbackroots.SkipsBackgroundReads(mf.FilePath)
	}), nil
}
