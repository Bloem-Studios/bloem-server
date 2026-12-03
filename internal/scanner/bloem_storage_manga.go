package scanner

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/idgen"
	"github.com/Silo-Server/silo-server/internal/models"
	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/storagesource"
	"github.com/Silo-Server/silo-server/internal/titleutil"
)

// A manga library on a storage source has the shape of Silo's manga folders:
// each directory holding chapter archives is one series. Each chapter is
// published as a readable ebook item, exactly as storage ebooks are, and
// linked to one type='manga' series item per directory, as manga_scan.go does
// for files on disk.

// StorageMangaChapterFromEntry builds a chapter from a CBZ or CBR entry the
// source describes. A chapter archive is never parsed during a scan, so an
// entry without provider metadata is not published.
func StorageMangaChapterFromEntry(e *storagev1.Entry) (StorageEbook, bool) {
	switch strings.ToLower(path.Ext(e.GetName())) {
	case ".cbz", ".cbr":
	default:
		return StorageEbook{}, false
	}
	chapter, ok := StorageEbookFromEntry(e)
	if !ok {
		return StorageEbook{}, false
	}
	// Chapter titles repeat across series ("Alien #1") and carry no ISBN, so
	// a chapter is its own file: two series' chapters never share an item.
	chapter.groupKey = "ebook:path:" + path.Clean(e.GetLogicalPath())
	chapter.Book.ISBN = ""
	// As for chapters on disk, the series is the manga series item, not an
	// ebook series row.
	chapter.mangaSeries, chapter.mangaIndex = chapter.Book.Series, chapter.Book.SeriesIndex
	chapter.Book.Series, chapter.Book.SeriesIndex = "", ""
	return chapter, true
}

// storageMangaSeries is one series directory of a published page.
type storageMangaSeries struct {
	key, title string
	chapters   []int
}

// PublishStorageMangaTx publishes one listed page of a manga library's chapter
// archives inside the page's transaction: the chapters as storage ebooks do,
// then their series items and chapter links. A series item is created as
// "pending", for manga enrichment to match, unless enrich is false (a comics
// source, whose series the manga providers do not describe).
func (s *Scanner) PublishStorageMangaTx(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location, configurationRevision int64, chapters []StorageEbook, enrich bool) (StoragePublishResult, error) {
	result, err := s.PublishStorageEbooksTx(ctx, tx, folder, location, configurationRevision, chapters)
	if err != nil || len(chapters) == 0 {
		return result, err
	}
	paths := make([]string, len(chapters))
	var order []string
	bySeries := map[string]*storageMangaSeries{}
	for i := range chapters {
		if paths[i], err = storagesource.CatalogLocation(location.ID, chapters[i].Entry.GetId()); err != nil {
			return result, err
		}
		dir := path.Dir(path.Clean(chapters[i].Entry.GetLogicalPath()))
		if dir == "." || dir == "/" {
			// A chapter outside any series directory has no series to join.
			continue
		}
		key := fmt.Sprintf("manga:storage:%d:%s:%s", folder.ID, location.ID, dir)
		series := bySeries[key]
		if series == nil {
			title := strings.TrimSpace(chapters[i].mangaSeries)
			if title == "" {
				title = path.Base(dir)
			}
			series = &storageMangaSeries{key: key, title: title}
			bySeries[key] = series
			order = append(order, key)
		}
		series.chapters = append(series.chapters, i)
	}
	if len(order) == 0 {
		return result, nil
	}

	chapterIDs := map[string]string{}
	rows, err := tx.Query(ctx, `SELECT file_path, content_id FROM media_files WHERE media_folder_id = $1 AND file_path = ANY($2) AND content_id IS NOT NULL`, folder.ID, paths)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var filePath, contentID string
		if err := rows.Scan(&filePath, &contentID); err != nil {
			rows.Close()
			return result, err
		}
		chapterIDs[filePath] = contentID
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return result, err
	}

	seriesIDs, err := s.storageMangaSeriesIDsTx(ctx, tx, order, bySeries, enrich)
	if err != nil {
		return result, err
	}
	members := make([]string, 0, len(order))
	for _, key := range order {
		members = append(members, seriesIDs[key])
	}
	// A series item has no file, so it joins the library explicitly; the
	// chapters' links commit with it, so the scan's orphan cleanup never sees
	// a new series without chapters.
	if _, err := tx.Exec(ctx, `INSERT INTO media_item_libraries (content_id, media_folder_id, first_seen_at)
		SELECT id, $2, NOW() FROM unnest($1::text[]) AS t(id)
		ON CONFLICT (content_id, media_folder_id) DO NOTHING`, members, folder.ID); err != nil {
		return result, fmt.Errorf("storage manga series membership: %w", err)
	}
	var linkChapters, linkSeries []string
	var linkIndexes []*float64
	for _, key := range order {
		for _, i := range bySeries[key].chapters {
			chapterID := chapterIDs[paths[i]]
			if chapterID == "" || slices.Contains(linkChapters, chapterID) {
				continue
			}
			linkChapters = append(linkChapters, chapterID)
			linkSeries = append(linkSeries, seriesIDs[key])
			linkIndexes = append(linkIndexes, storageMangaIndex(chapters[i].mangaIndex))
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO manga_chapters (chapter_content_id, series_content_id, chapter_index, volume, updated_at)
		SELECT c, s, i, '', NOW() FROM unnest($1::text[], $2::text[], $3::numeric[]) AS t(c, s, i)
		ON CONFLICT (chapter_content_id) DO UPDATE SET series_content_id = EXCLUDED.series_content_id,
			chapter_index = EXCLUDED.chapter_index, volume = EXCLUDED.volume, updated_at = NOW()
		WHERE (manga_chapters.series_content_id, manga_chapters.chapter_index, manga_chapters.volume)
			IS DISTINCT FROM (EXCLUDED.series_content_id, EXCLUDED.chapter_index, EXCLUDED.volume)`,
		linkChapters, linkSeries, linkIndexes); err != nil {
		return result, fmt.Errorf("link storage manga chapters: %w", err)
	}
	return result, nil
}

// storageMangaIndex is a chapter's place in its series, or nil when the
// source gives none.
func storageMangaIndex(index string) *float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(index), 64)
	if err != nil {
		return nil
	}
	return &n
}

// storageMangaSeriesIDsTx resolves each series key to its series item,
// creating the missing ones. The manga_series identity anchor is unique, so a
// series created concurrently by another scan wins and this one's new item is
// removed again.
func (s *Scanner) storageMangaSeriesIDsTx(ctx context.Context, tx pgx.Tx, keys []string, bySeries map[string]*storageMangaSeries, enrich bool) (map[string]string, error) {
	ids := map[string]string{}
	lookup := func(keys []string) error {
		rows, err := tx.Query(ctx, `SELECT provider_id, content_id FROM media_item_provider_ids
			WHERE provider = $1 AND item_type = 'manga' AND provider_id = ANY($2)`, mangaSeriesProvider, keys)
		if err != nil {
			return fmt.Errorf("lookup storage manga series: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var key, id string
			if err := rows.Scan(&key, &id); err != nil {
				return err
			}
			ids[key] = id
		}
		return rows.Err()
	}
	if err := lookup(keys); err != nil {
		return nil, err
	}
	var missing []string
	for _, key := range keys {
		if ids[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) == 0 {
		return ids, nil
	}
	status := "pending"
	if !enrich {
		status = storagePublishedStatus
	}
	items := make([]*models.MediaItem, 0, len(missing))
	minted := make([]string, 0, len(missing))
	for _, key := range missing {
		id, err := idgen.NextID()
		if err != nil {
			return nil, fmt.Errorf("generate manga series content_id: %w", err)
		}
		title := bySeries[key].title
		items = append(items, &models.MediaItem{ContentID: id, Type: "manga", Status: status, Title: title, SortTitle: titleutil.DeriveDefaultSortTitle(title)})
		minted = append(minted, id)
	}
	if err := s.itemRepo.UpsertBatchTx(ctx, tx, items); err != nil {
		return nil, fmt.Errorf("create storage manga series: %w", err)
	}
	rows, err := tx.Query(ctx, `INSERT INTO media_item_provider_ids (content_id, provider, provider_id, item_type)
		SELECT id, $3, key, 'manga' FROM unnest($1::text[], $2::text[]) AS t(id, key)
		ON CONFLICT (provider, provider_id, item_type) DO NOTHING
		RETURNING provider_id`, minted, missing, mangaSeriesProvider)
	if err != nil {
		return nil, fmt.Errorf("record storage manga series keys: %w", err)
	}
	recorded, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("record storage manga series keys: %w", err)
	}
	var lost, lostKeys []string
	for i, key := range missing {
		if slices.Contains(recorded, key) {
			ids[key] = minted[i]
		} else {
			lost, lostKeys = append(lost, minted[i]), append(lostKeys, key)
		}
	}
	if len(lost) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM media_items WHERE content_id = ANY($1)`, lost); err != nil {
			return nil, fmt.Errorf("remove duplicate storage manga series: %w", err)
		}
		if err := lookup(lostKeys); err != nil {
			return nil, err
		}
	}
	for _, key := range keys {
		if ids[key] == "" {
			return nil, fmt.Errorf("storage manga series %q unresolved", key)
		}
	}
	return ids, nil
}

// DeleteOrphanedStorageMangaSeries removes a manga library's series items left
// without chapters, as every manga scan of files on disk does at its end. Run
// it after the location's completion commits, so swept chapters are gone.
func (s *Scanner) DeleteOrphanedStorageMangaSeries(ctx context.Context, folderID int) (int, error) {
	return s.deleteOrphanedMangaSeries(ctx, folderID)
}
