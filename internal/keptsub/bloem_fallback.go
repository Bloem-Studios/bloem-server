package keptsub

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

// bloemShownEpisodeFiles lists an episode's files as the catalog shows them
// (catalog.HideFallbackVersions): a copy under a fallback root is left out
// while its primary is present and healthy, and a primary in trouble while a
// healthy copy stands in. NextEpisodeFile reads through it, so the next
// episode's subtitle prefetch reads the file that will play, never a copy
// that only the lower id put first. With no fallback root the list is the
// repository's own.
type bloemShownEpisodeFiles struct {
	EpisodeFiles
}

func (f bloemShownEpisodeFiles) GetByEpisodeID(ctx context.Context, episodeID string) ([]*models.MediaFile, error) {
	files, err := f.EpisodeFiles.GetByEpisodeID(ctx, episodeID)
	if err != nil {
		return files, err
	}
	return catalog.HideFallbackVersions(files), nil
}
