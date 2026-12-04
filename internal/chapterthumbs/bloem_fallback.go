package chapterthumbs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
)

// errFallbackCopyStill is returned by ExtractStill when the file lies under a
// fallback root: extra stills and movie frame posters must not read fallback
// storage.
var errFallbackCopyStill = errors.New("file is a fallback copy; still extraction skipped")

// bloemSkipFallbackFile reports whether file lies under a fallback root
// (fallbackroots.SkipsBackgroundReads), and if so skips it unread without
// writing a sticky retry penalty (the SQL backfill queries already filter out
// fallback roots directly, so removing a root from bloem.fallback_roots makes
// its files immediately eligible again).
func (s *Service) bloemSkipFallbackFile(ctx context.Context, file *models.MediaFile, _ time.Time) bool {
	if file == nil || !fallbackroots.SkipsBackgroundReads(file.FilePath) {
		return false
	}
	slog.InfoContext(ctx, "chapter thumbnail request skipped", "component", "chapterthumbs", "file_id", file.ID, "reason", "fallback_copy")
	return true
}

// bloemSkipFallbackStill guards ExtractStill (used by extrastills and movie
// frame posters) against reading fallback copies.
func bloemSkipFallbackStill(file *models.MediaFile) error {
	if file != nil && fallbackroots.SkipsBackgroundReads(file.FilePath) {
		return errFallbackCopyStill
	}
	return nil
}
