package chapterthumbs

import (
	"context"
	"log/slog"
	"time"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/scanner"
)

// fallbackDeferral is how long a fallback copy stays off the chapter
// thumbnail backfill list once a request skipped it.
const fallbackDeferral = 30 * 24 * time.Hour

// bloemSkipFallbackFile reports whether file lies under a fallback root
// (fallbackroots.SkipsBackgroundReads), and if so skips it: no chapter or
// marker image is made from a copy, since each one seeks into the file on
// storage where every read costs. The queue holds file IDs only, so the
// check runs here, once the file is loaded, before anything reads it. The
// copy is deferred for fallbackDeferral with its failure count unchanged,
// so the backfill, which lists files oldest probe first, does not list it
// every sweep ahead of the files it can serve.
func (s *Service) bloemSkipFallbackFile(ctx context.Context, file *models.MediaFile, now time.Time) bool {
	if !fallbackroots.SkipsBackgroundReads(file.FilePath) {
		return false
	}
	if err := s.fileRepo.SetChapterThumbnailFailure(ctx, file.ID, scanner.FileRevisionOf(file), now.Add(fallbackDeferral),
		file.ChapterThumbnailFailureCount, "fallback copy: no chapter or marker images are made from it"); err != nil {
		slog.WarnContext(ctx, "defer chapter thumbnails of a fallback copy failed", "component", "chapterthumbs", "file_id", file.ID, "error", err)
	}
	slog.InfoContext(ctx, "chapter thumbnail request skipped", "component", "chapterthumbs", "file_id", file.ID, "reason", "fallback_copy")
	return true
}
