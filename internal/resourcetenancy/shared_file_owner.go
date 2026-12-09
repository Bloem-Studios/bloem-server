package resourcetenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Per-file state such as manual skip markers, stored subtitles and subtitle
// timing is one record per media file. A platform-owned library is shared
// with every organization entitled to it, so a write there changes what all
// of them see. These lookups tell the shared-file write guard which files
// those are.

const mediaFilePlatformOwnedQuery = `
		SELECT owners.kind = 'platform'
		FROM media_files AS files
		JOIN media_folders AS folders ON folders.id = files.media_folder_id
		JOIN resource_owners AS owners ON owners.id = folders.owner_id
		WHERE files.id = $1`

const storedSubtitlePlatformOwnedQuery = `
		SELECT owners.kind = 'platform'
		FROM downloaded_subtitles AS subtitles
		JOIN media_files AS files ON files.id = subtitles.media_file_id
		JOIN media_folders AS folders ON folders.id = files.media_folder_id
		JOIN resource_owners AS owners ON owners.id = folders.owner_id
		WHERE subtitles.id = $1`

// MediaFilePlatformOwned reports whether a media file belongs to a
// platform-owned library. An unknown file is not.
func (s *Store) MediaFilePlatformOwned(ctx context.Context, fileID int) (bool, error) {
	return s.platformOwned(ctx, mediaFilePlatformOwnedQuery, fileID)
}

// StoredSubtitlePlatformOwned reports whether a stored subtitle belongs to a
// file of a platform-owned library. An unknown subtitle is not.
func (s *Store) StoredSubtitlePlatformOwned(ctx context.Context, subtitleID int) (bool, error) {
	return s.platformOwned(ctx, storedSubtitlePlatformOwnedQuery, subtitleID)
}

func (s *Store) platformOwned(ctx context.Context, query string, id int) (bool, error) {
	if s == nil || s.pool == nil {
		return false, ErrResourceUnavailable
	}
	var platform bool
	err := s.pool.QueryRow(ctx, query, id).Scan(&platform)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: load file owner: %w", ErrResourceUnavailable, err)
	}
	return platform, nil
}
