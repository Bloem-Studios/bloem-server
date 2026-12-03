package scanner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/Silo-Server/silo-server/internal/artworkkey"
	"github.com/Silo-Server/silo-server/internal/idgen"
	"github.com/Silo-Server/silo-server/internal/librarykind"
	"github.com/Silo-Server/silo-server/internal/mediasource"
	"github.com/Silo-Server/silo-server/internal/models"
	storagev1 "github.com/Silo-Server/silo-server/internal/storageproto/bloem/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/storagesource"
	"github.com/Silo-Server/silo-server/internal/titleutil"
)

// StorageEbook is one listed storage file, with the metadata to publish it.
type StorageEbook struct {
	Entry *storagev1.Entry
	Book  parsedEbook
	// Cover names the provider's cover image entry; empty when the book has
	// none. Covers are fetched after publication, never during a scan.
	CoverEntryID, CoverRevision, CoverThumbhash string
	// isbnPlaceholder records that the source gave a placeholder ISBN, which
	// was dropped.
	isbnPlaceholder bool
	// groupKey, when set, is the identity the file joins instead of one
	// derived from its metadata (see StorageMangaChapterFromEntry).
	groupKey string
	// mangaSeries and mangaIndex name a manga chapter's series and its place
	// in it. They link the chapter to its series item, not to an ebook series.
	mangaSeries, mangaIndex string
}

// isPlaceholderISBN reports a normalized ISBN that passes its checksum but
// names no book: one repeated digit, or an ISBN-13 outside the 978 and 979
// book prefixes. Catalogs fill one in for books without an ISBN, so grouping
// by it would make all of those books one item.
func isPlaceholderISBN(isbn string) bool {
	if isbn == "" {
		return false
	}
	if strings.Count(isbn, isbn[:1]) == len(isbn) {
		return true
	}
	return len(isbn) == 13 && !strings.HasPrefix(isbn, "978") && !strings.HasPrefix(isbn, "979")
}

// dropPlaceholderISBN clears a placeholder ISBN, so the book is grouped by its
// title, authors or path, and the placeholder is not published as its ISBN.
// raw is the ISBN as the source gave it: Silo's normalization refuses a
// placeholder outright, so only the raw value still shows that the source
// gave one.
func (b *StorageEbook) dropPlaceholderISBN(raw string) {
	if isPlaceholderISBN(rawISBNDigits(raw)) || isPlaceholderISBN(normalizeEbookISBN(b.Book.ISBN)) {
		b.Book.ISBN, b.isbnPlaceholder = "", true
	}
}

// rawISBNDigits is the digits (and a final X) of an ISBN-10 or ISBN-13 as a
// source wrote it, separators dropped; empty for anything else.
func rawISBNDigits(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r >= '0' && r <= '9', r == 'X':
			b.WriteRune(r)
		case r == '-' || r == ' ':
		default:
			return ""
		}
	}
	if d := b.String(); len(d) == 10 || len(d) == 13 {
		return d
	}
	return ""
}

// storageEbookGroupKey is the identity a new file of the book joins. A book
// that had a placeholder ISBN and names no author is keyed by its own path: a
// source such as Bookwarehouse keeps every book in one flat directory, where
// the title alone would join unrelated books that share it.
func storageEbookGroupKey(b *StorageEbook) string {
	if b.groupKey != "" {
		return b.groupKey
	}
	if b.isbnPlaceholder && !slices.ContainsFunc(b.Book.Authors, func(a string) bool { return normalizeEbookIdentityPart(a) != "" }) {
		if p := strings.TrimSpace(filepath.Clean(b.Entry.GetLogicalPath())); p != "." {
			return "ebook:path:" + p
		}
	}
	return ebookContentGroupKey(&b.Book, b.Entry.GetLogicalPath())
}

// placeholderISBNGroupKey reports a group key made from a placeholder ISBN,
// which files published before placeholders were dropped still carry.
func placeholderISBNGroupKey(key string) bool {
	isbn, ok := strings.CutPrefix(key, "ebook:isbn:")
	return ok && isPlaceholderISBN(isbn)
}

// StorageEbookFromEntry builds a StorageEbook from provider-held metadata. It
// reports false when the entry carries none and the file must be parsed.
func StorageEbookFromEntry(e *storagev1.Entry) (StorageEbook, bool) {
	meta := e.GetEbook()
	if meta == nil {
		return StorageEbook{}, false
	}
	book := parsedEbook{
		Format:      ebookFileFormat(e.GetName()),
		Title:       meta.GetTitle(),
		Authors:     boundedStrings(meta.GetAuthors()),
		Description: meta.GetDescription(),
		Publisher:   meta.GetPublisher(),
		Language:    meta.GetLanguage(),
		ISBN:        meta.GetIsbn(),
		Series:      meta.GetSeries(),
		SeriesIndex: meta.GetSeriesIndex(),
		Genres:      boundedStrings(meta.GetGenres()),
		PageCount:   int(meta.GetPageCount()),
	}
	if published, ok := parseEbookDate(meta.GetPublishedDate()); ok {
		book.PublishedAt = published
	}
	book.sanitize()
	normalizeStorageEbook(&book, time.Now())
	out := StorageEbook{Entry: e, Book: book, CoverThumbhash: strings.TrimSpace(meta.GetCoverThumbhash())}
	if meta.GetCoverEntryId() != "" && meta.GetCoverRevision() != "" {
		out.CoverEntryID, out.CoverRevision = meta.GetCoverEntryId(), meta.GetCoverRevision()
	}
	out.dropPlaceholderISBN(meta.GetIsbn())
	return out, true
}

// ParseStorageEbook reads an EPUB or PDF from a provider that supplies no
// metadata. The file must already be pinned to the entry's revision.
func ParseStorageEbook(ctx context.Context, e *storagev1.Entry, file mediasource.File) (StorageEbook, error) {
	book, err := ParseNativeEbook(ctx, file)
	if err != nil {
		return StorageEbook{}, err
	}
	// Embedded covers are not extracted on this path: cover bytes would have
	// to be uploaded inside the scan. A later cover pass can read them.
	book.Cover = nil
	normalizeStorageEbook(&book, time.Now())
	out := StorageEbook{Entry: e, Book: book}
	out.dropPlaceholderISBN(book.ISBN)
	return out, nil
}

// storageEbookSubjectCode matches a BISAC subject code such as FIC042030,
// which some publishers list among a book's subjects.
var storageEbookSubjectCode = regexp.MustCompile(`^[A-Z]{3}[0-9]{6}$`)

// normalizeStorageEbook cleans what a storage book's file or provider says
// about it. Some files pack every subject into one entry separated by
// semicolons, BISAC codes among them; each subject becomes its own genre and
// the codes are dropped. A publication date more than a year ahead is a typo
// in the file (2922 for 2022) and is ignored. Publication merges genres into
// the stored ones and keeps a stored year, so migration
// 20261120120000_bloem_storage_ebook_metadata_cleanup.sql cleaned the books
// stored before this.
func normalizeStorageEbook(book *parsedEbook, now time.Time) {
	var genres []string
	for _, value := range book.Genres {
		for _, part := range strings.Split(value, ";") {
			part = strings.TrimSpace(part)
			if part != "" && !storageEbookSubjectCode.MatchString(part) {
				genres = append(genres, part)
			}
		}
	}
	book.Genres = boundedStrings(uniqueTrimmedStrings(genres))
	latest := now.Year() + 1
	if book.PublishedAt.Year() > latest {
		book.PublishedAt = time.Time{}
	}
	if book.Year > latest {
		book.Year = 0
	}
}

func boundedStrings(values []string) []string {
	if len(values) > 64 {
		values = values[:64]
	}
	return values
}

// StoragePublishResult counts one page's publication outcome.
type StoragePublishResult struct{ New, Updated, Unchanged int }

// storagePublishedStatus marks provider-held metadata. A storage source is the
// authority for its books, so enrichment skips them and every scan reapplies
// the provider's current metadata.
const storagePublishedStatus = "matched"

// PublishStorageEbooksTx publishes one listed page of a storage library's books
// inside the transaction that records the page. It issues a fixed number of
// statements per page, independent of the page's size.
func (s *Scanner) PublishStorageEbooksTx(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location, configurationRevision int64, books []StorageEbook) (StoragePublishResult, error) {
	var result StoragePublishResult
	if len(books) == 0 {
		return result, nil
	}
	if s == nil || s.itemRepo == nil || s.fileRepo == nil || folder == nil || folder.ID != location.FolderID {
		return result, fmt.Errorf("storage ebook publication: scanner not configured")
	}
	paths := make([]string, len(books))
	for i, b := range books {
		path, err := storagesource.CatalogLocation(location.ID, b.Entry.GetId())
		if err != nil {
			return result, err
		}
		paths[i] = path
	}

	// A current file is present in the library under this configuration, so
	// listing its entry again unchanged leaves nothing to republish.
	type existingFile struct {
		contentID, revision, groupKey string
		digest                        []byte
		current                       bool
	}
	existing := map[string]existingFile{}
	rows, err := tx.Query(ctx, `SELECT f.file_path, f.content_id, COALESCE(r.revision, ''), r.entry_sha256,
		f.missing_since IS NULL AND r.configuration_revision IS NOT DISTINCT FROM $3 AND EXISTS(SELECT 1 FROM media_item_libraries m
			WHERE m.content_id = f.content_id AND m.media_folder_id = f.media_folder_id),
		COALESCE(f.content_group_key, '')
		FROM media_files f LEFT JOIN bloem_storage_file_refs r ON r.media_file_id = f.id
		WHERE f.media_folder_id = $1 AND f.file_path = ANY($2)`, folder.ID, paths, configurationRevision)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var path string
		var f existingFile
		if err := rows.Scan(&path, &f.contentID, &f.revision, &f.digest, &f.current, &f.groupKey); err != nil {
			rows.Close()
			return result, err
		}
		existing[path] = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return result, err
	}

	// New files join an existing item with the same identity (an EPUB and a
	// PDF of one ISBN), first in this page, then in the library. A published
	// file keeps its item, except one that was grouped by a placeholder ISBN:
	// it regroups by its own identity, like a new file.
	groupKeys := make([]string, len(books))
	regroup := make([]bool, len(books))
	var unresolved []string
	for i := range books {
		groupKeys[i] = storageEbookGroupKey(&books[i])
		f, ok := existing[paths[i]]
		regroup[i] = ok && f.groupKey != groupKeys[i] && placeholderISBNGroupKey(f.groupKey)
		if (!ok || regroup[i]) && groupKeys[i] != "" {
			unresolved = append(unresolved, groupKeys[i])
		}
	}
	byGroup := map[string]string{}
	if len(unresolved) > 0 {
		// The key version bounds idx_media_files_folder_group to these keys;
		// without it every page reads the library's whole folder range.
		rows, err := tx.Query(ctx, `SELECT content_group_key, min(content_id) FROM media_files
			WHERE media_folder_id = $1 AND group_key_version = $3 AND content_group_key = ANY($2) GROUP BY content_group_key`, folder.ID, unresolved, ebookGroupKeyVersion)
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var key, id string
			if err := rows.Scan(&key, &id); err != nil {
				rows.Close()
				return result, err
			}
			byGroup[key] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return result, err
		}
	}
	contentIDs := make([]string, len(books))
	digests := make([][]byte, len(books))
	republish := make([]int, 0, len(books))
	// Items a regrouped file left; each is removed once its last file has.
	var vacated []string
	for i := range books {
		digests[i] = storageEntryDigest(books[i].Entry)
		f, ok := existing[paths[i]]
		switch {
		case ok && !regroup[i]:
			contentIDs[i] = f.contentID
			changed := f.revision != books[i].Entry.GetRevision() || (f.digest != nil && !bytes.Equal(f.digest, digests[i]))
			if changed {
				result.Updated++
			} else {
				result.Unchanged++
			}
			// Republication rewrites every catalog row of a book. A forced full
			// re-listing would otherwise rewrite the whole library each time.
			if changed || !f.current || f.digest == nil {
				republish = append(republish, i)
			}
			continue
		case ok:
			// The entry itself may be unchanged; its file still moves.
			result.Updated++
			vacated = append(vacated, f.contentID)
		default:
			result.New++
		}
		republish = append(republish, i)
		if id, ok := byGroup[groupKeys[i]]; ok && groupKeys[i] != "" {
			contentIDs[i] = id
			continue
		}
		id, err := idgen.NextID()
		if err != nil {
			return result, fmt.Errorf("generate content_id: %w", err)
		}
		contentIDs[i] = id
		if groupKeys[i] != "" {
			byGroup[groupKeys[i]] = id
		}
	}

	if len(republish) == 0 {
		return result, nil
	}
	if len(republish) < len(books) {
		books, paths, groupKeys = storagePick(books, republish), storagePick(paths, republish), storagePick(groupKeys, republish)
		contentIDs, digests = storagePick(contentIDs, republish), storagePick(digests, republish)
	}

	// Items: the first book of each item supplies its metadata, applied over
	// the stored item so artwork and other writers' fields survive.
	order := make([]string, 0, len(books))
	bookFor := map[string]*StorageEbook{}
	for i := range books {
		if _, ok := bookFor[contentIDs[i]]; !ok {
			bookFor[contentIDs[i]] = &books[i]
			order = append(order, contentIDs[i])
		}
	}
	stored, err := s.itemRepo.GetByIDs(ctx, order)
	if err != nil {
		return result, fmt.Errorf("load storage ebook items: %w", err)
	}
	storedByID := make(map[string]*models.MediaItem, len(stored))
	for _, item := range stored {
		if item != nil {
			storedByID[item.ContentID] = item
		}
	}
	owned, err := storageMetadataOwnedTx(ctx, tx, order)
	if err != nil {
		return result, err
	}
	metadataOrder := make([]string, 0, len(order))
	now := time.Now().UTC()
	items := make([]*models.MediaItem, 0, len(order))
	for _, id := range order {
		b := bookFor[id]
		item := storedByID[id]
		if item == nil {
			item = &models.MediaItem{ContentID: id, Year: b.Book.Year}
		}
		if item != nil && !owned[id] {
			continue
		}
		metadataOrder = append(metadataOrder, id)
		applyEbookToMediaItem(item, &b.Book)
		if strings.TrimSpace(item.Title) == "" {
			item.Title = ebookTitleFromPath(b.Entry.GetName())
		}
		item.SortTitle = titleutil.DeriveDefaultSortTitle(item.Title)
		item.Status = storagePublishedStatus
		if item.MatchedAt == nil {
			item.MatchedAt = &now
		}
		applyStorageCover(item, b)
		items = append(items, item)
	}
	if err := s.itemRepo.UpsertBatchTx(ctx, tx, items); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO media_item_libraries (content_id, media_folder_id, first_seen_at)
		SELECT id, $2, NOW() FROM unnest($1::text[]) AS t(id)
		ON CONFLICT (content_id, media_folder_id) DO NOTHING`, order, folder.ID); err != nil {
		return result, fmt.Errorf("storage ebook library membership: %w", err)
	}

	files := make([]models.MediaFile, len(books))
	for i, b := range books {
		modified := normalizeFileModifiedAt(time.Unix(0, b.Entry.GetModifiedUnixNano()))
		files[i] = buildEbookMediaFile(folder, contentIDs[i], paths[i], b.Entry.GetSize(), modified, &books[i].Book, groupKeys[i])
		files[i].ProbeSource = "storage"
	}
	if err := s.fileRepo.UpsertBatchTx(ctx, tx, files); err != nil {
		return result, err
	}
	fileIDs := map[string]int{}
	rows, err = tx.Query(ctx, `SELECT id, file_path FROM media_files WHERE media_folder_id = $1 AND file_path = ANY($2)`, folder.ID, paths)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var id int
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			rows.Close()
			return result, err
		}
		fileIDs[path] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return result, err
	}
	refs := make([]storagesource.FileRef, len(books))
	for i, b := range books {
		refs[i] = storagesource.FileRef{MediaFileID: fileIDs[paths[i]], PersistedRef: storagesource.PersistedRef{
			LocationID: location.ID, EntryID: b.Entry.GetId(), Revision: b.Entry.GetRevision(), LogicalPath: b.Entry.GetLogicalPath(),
		}, CoverEntryID: b.CoverEntryID, CoverRevision: b.CoverRevision, EntrySHA256: digests[i]}
	}
	if err := storagesource.AttachFilesTx(ctx, tx, configurationRevision, refs); err != nil {
		return result, fmt.Errorf("attach storage files: %w", err)
	}

	if err := publishStorageEbookAuthors(ctx, tx, metadataOrder, bookFor); err != nil {
		return result, err
	}
	if err := publishStorageEbookSeries(ctx, tx, metadataOrder, bookFor); err != nil {
		return result, err
	}
	if err := publishStorageEbookISBNs(ctx, tx, metadataOrder, bookFor); err != nil {
		return result, err
	}
	if len(vacated) > 0 {
		if s.libraryRepo == nil {
			return result, errors.New("storage ebook publication: scanner not configured")
		}
		slices.Sort(vacated)
		// A removed item's stored artwork is queued for collection by the
		// media_items delete trigger; storage covers are served, not stored.
		if _, _, _, err := s.reconcileStorageItemsTx(ctx, tx, folder, location, slices.Compact(vacated)); err != nil {
			return result, err
		}
	}
	return result, nil
}

// storageEbookPublication versions how a listed entry becomes catalog rows.
// Bump it when that changes, so the next listing republishes every book.
const storageEbookPublication = "bloem.storage.ebook.publication.v1"

// storageEntryDigest identifies everything a book is published from: the
// listed entry, including its provider metadata and cover, and its revision,
// which pins any file parsed for metadata. Nil disables skipping.
func storageEntryDigest(e *storagev1.Entry) []byte {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(e)
	if err != nil {
		return nil
	}
	h := sha256.New()
	h.Write([]byte(storageEbookPublication))
	h.Write([]byte{0})
	h.Write(raw)
	return h.Sum(nil)
}

func storagePick[T any](values []T, indexes []int) []T {
	out := make([]T, len(indexes))
	for i, j := range indexes {
		out[i] = values[j]
	}
	return out
}

// applyStorageCover points an item's poster at the cover its source serves on
// demand. Provider-matched or manually chosen artwork is kept; a cover the
// host stored for the book earlier is replaced, so the source stays the only
// copy.
func applyStorageCover(item *models.MediaItem, b *StorageEbook) {
	current := strings.TrimSpace(item.PosterPath)
	if current != "" && !artworkkey.IsStorageCoverPath(current) && !strings.HasPrefix(current, localEbookPosterPrefix) {
		return
	}
	item.PosterPath = artworkkey.StorageCoverPath(item.ContentID, b.CoverEntryID, b.CoverRevision)
	item.PosterThumbhash = ""
	if item.PosterPath != "" {
		item.PosterThumbhash = b.CoverThumbhash
	}
}

// publishStorageEbookAuthors replaces the author credits of every published
// item with the provider's list, resolving people by name as file scans do.
func publishStorageEbookAuthors(ctx context.Context, tx pgx.Tx, order []string, bookFor map[string]*StorageEbook) error {
	var credited []string
	names := map[string]string{}
	for _, id := range order {
		authors := bookFor[id].Book.Authors
		if len(authors) == 0 {
			continue
		}
		credited = append(credited, id)
		for _, name := range authors {
			names[strings.ToLower(name)] = name
		}
	}
	if len(credited) == 0 {
		return nil
	}
	people, err := resolveStoragePeopleTx(ctx, tx, names)
	if err != nil {
		return err
	}
	var creditIDs, personIDs []int64
	var creditItems []string
	var sortOrders []int
	for _, id := range credited {
		seen := map[int64]bool{}
		for _, name := range bookFor[id].Book.Authors {
			person := people[strings.ToLower(name)]
			if seen[person] {
				continue
			}
			seen[person] = true
			creditID, err := nextNumericID()
			if err != nil {
				return err
			}
			creditIDs = append(creditIDs, creditID)
			creditItems = append(creditItems, id)
			personIDs = append(personIDs, person)
			sortOrders = append(sortOrders, len(seen)-1)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_people WHERE content_id = ANY($1) AND kind = $2`, credited, models.PersonKindAuthor); err != nil {
		return fmt.Errorf("clear ebook authors: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_people (id, content_id, person_id, kind, character, sort_order)
		SELECT c, i, p, $5, '', o FROM unnest($1::bigint[], $2::text[], $3::bigint[], $4::int[]) AS t(c, i, p, o)
		ON CONFLICT (content_id, person_id, kind, character) DO UPDATE SET sort_order = EXCLUDED.sort_order`,
		creditIDs, creditItems, personIDs, sortOrders, models.PersonKindAuthor); err != nil {
		return fmt.Errorf("credit ebook authors: %w", err)
	}
	return nil
}

func publishStorageEbookSeries(ctx context.Context, tx pgx.Tx, order []string, bookFor map[string]*StorageEbook) error {
	var setIDs, setNames, clearIDs []string
	var setIndexes []*float64
	for _, id := range order {
		name, index := ebookSeriesDesired(&bookFor[id].Book)
		if name == "" {
			clearIDs = append(clearIDs, id)
			continue
		}
		setIDs, setNames, setIndexes = append(setIDs, id), append(setNames, name), append(setIndexes, index)
	}
	if len(clearIDs) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM ebook_series WHERE content_id = ANY($1)`, clearIDs); err != nil {
			return fmt.Errorf("clear ebook series: %w", err)
		}
	}
	if len(setIDs) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO ebook_series (content_id, series_name, series_index, updated_at)
			SELECT * , NOW() FROM unnest($1::text[], $2::text[], $3::float8[])
			ON CONFLICT (content_id) DO UPDATE SET series_name = EXCLUDED.series_name, series_index = EXCLUDED.series_index, updated_at = NOW()`,
			setIDs, setNames, setIndexes); err != nil {
			return fmt.Errorf("publish ebook series: %w", err)
		}
	}
	return nil
}

// publishStorageEbookISBNs records each item's ISBN. An ISBN another item
// already owns stays with that item, as in file scans.
func publishStorageEbookISBNs(ctx context.Context, tx pgx.Tx, order []string, bookFor map[string]*StorageEbook) error {
	var ids, isbns []string
	seen := map[string]bool{}
	for _, id := range order {
		isbn := bookFor[id].Book.ISBN
		if isbn == "" || seen[isbn] {
			continue
		}
		seen[isbn] = true
		ids, isbns = append(ids, id), append(isbns, isbn)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO media_item_provider_ids (content_id, provider, provider_id, item_type)
		SELECT t.id, 'isbn', t.isbn, 'ebook' FROM unnest($1::text[], $2::text[]) AS t(id, isbn)
		WHERE NOT EXISTS (SELECT 1 FROM media_item_provider_ids o
			WHERE o.provider = 'isbn' AND o.provider_id = t.isbn AND o.content_id <> t.id)
		ON CONFLICT (content_id, provider) DO UPDATE SET provider_id = EXCLUDED.provider_id, updated_at = NOW()
		WHERE media_item_provider_ids.provider_id IS DISTINCT FROM EXCLUDED.provider_id`, ids, isbns)
	if err != nil {
		return fmt.Errorf("publish ebook isbns: %w", err)
	}
	return nil
}

// MarkStorageEbooksRemovedTx marks the files of entries the provider reports
// removed as missing. SweepStorageLocationTx removes them after the library's
// grace period, as file scans do; an entry listed again before then clears
// the mark when its file is republished.
func (s *Scanner) MarkStorageEbooksRemovedTx(ctx context.Context, tx pgx.Tx, location storagesource.Location, entryIDs []string) (int, error) {
	if len(entryIDs) == 0 {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE media_files f SET missing_since = NOW()
		FROM bloem_storage_file_refs r
		WHERE r.media_file_id = f.id AND r.location_id = $1 AND r.entry_id = ANY($2) AND f.missing_since IS NULL`, location.ID, entryIDs)
	if err != nil {
		return 0, fmt.Errorf("mark removed storage ebooks: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// SweepStorageLocationTx reconciles the completing location and empties its
// expired trash inside the caller's authorized completion transaction. The
// library repository retains its orphan, present-file and removal-grace guards.
// Native publication has no filesystem roots. A TV library's series items are
// reconciled here like movies; its episode memberships follow the committed
// missing flags afterwards (ReconcileStorageEpisodeMemberships).
// The returned artwork directories may be removed only after a successful commit.
func (s *Scanner) SweepStorageLocationTx(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location) (int, []string, error) {
	result, directories, err := s.SweepStorageLocationCountsTx(ctx, tx, folder, location)
	return result.FilesDeleted, directories, err
}

// SweepStorageLocationCountsTx also reports catalog membership and item changes.
// Apply its counters only after the authorized completion transaction commits.
// reconcileStorageItemsTx removes the library's membership of each candidate
// left without a present file, and deletes the items that leaves orphaned.
// Files of other lanes protect their items from that purge, including
// versions already marked missing.
func (s *Scanner) reconcileStorageItemsTx(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location, candidates []string) (int, int, []string, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT mf.content_id FROM media_files mf WHERE mf.content_id=ANY($1::text[]) AND NOT EXISTS(SELECT 1 FROM bloem_storage_file_refs r WHERE r.media_file_id=mf.id AND r.location_id=$2)`, candidates, location.ID)
	if err != nil {
		return 0, 0, nil, err
	}
	retained, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, 0, nil, err
	}
	memberships, items, dirs, err := s.libraryRepo.ReconcileItemsMembershipTx(ctx, tx, folder.ID, candidates, nil, retained)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("reconciling storage library membership for folder %d: %w", folder.ID, err)
	}
	return memberships, items, dirs, nil
}

func (s *Scanner) SweepStorageLocationCountsTx(ctx context.Context, tx pgx.Tx, folder *models.MediaFolder, location storagesource.Location) (ScanResult, []string, error) {
	if s == nil || s.libraryRepo == nil || s.fileRepo == nil || tx == nil || folder == nil ||
		(!librarykind.IsEbook(folder.Type) && !librarykind.IsManga(folder.Type) && !librarykind.IsMovie(folder.Type) && !librarykind.IsTV(folder.Type) && !librarykind.Of(folder.Type).Audiobook) || folder.ID != location.FolderID {
		return ScanResult{}, nil, fmt.Errorf("storage sweep: scanner or library not configured")
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT mf.content_id FROM media_files mf JOIN bloem_storage_file_refs r ON r.media_file_id=mf.id WHERE r.location_id=$1 AND mf.media_folder_id=$2 AND mf.content_id IS NOT NULL ORDER BY mf.content_id`, location.ID, folder.ID)
	if err != nil {
		return ScanResult{}, nil, err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return ScanResult{}, nil, err
	}
	membershipsRemoved, itemsDeleted, orphanedImageDirs, err := s.reconcileStorageItemsTx(ctx, tx, folder, location, candidates)
	if err != nil {
		return ScanResult{}, nil, err
	}
	trashed := 0
	if s.emptyTrashAfterScan {
		// Match DeleteMissingByFolder's grace cutoff and retained orphan guard.
		// Only this location owns these trash candidates.
		tag, err := tx.Exec(ctx, `DELETE FROM media_files mf
			WHERE mf.media_folder_id = $1
              AND EXISTS (SELECT 1 FROM bloem_storage_file_refs native WHERE native.media_file_id=mf.id AND native.location_id=$3)
			  AND mf.missing_since IS NOT NULL
			  AND mf.missing_since < $2
			  AND (NOT EXISTS (
				SELECT 1 FROM media_items mi
				WHERE mi.content_id = mf.content_id
				  AND NOT EXISTS (SELECT 1 FROM media_item_libraries mil WHERE mil.content_id = mi.content_id)
              ) OR EXISTS (
                SELECT 1 FROM media_files retained
                WHERE retained.content_id=mf.content_id
                AND NOT EXISTS (SELECT 1 FROM bloem_storage_file_refs owned WHERE owned.media_file_id=retained.id AND owned.location_id=$3)
              ))`, folder.ID, time.Now().UTC().Add(-s.fileRemovalGrace), location.ID)
		if err != nil {
			return ScanResult{}, nil, fmt.Errorf("emptying storage trash for folder %d: %w", folder.ID, err)
		}
		trashed = int(tag.RowsAffected())
	}
	return ScanResult{FilesDeleted: trashed, MembershipsRemoved: membershipsRemoved, ItemsDeleted: itemsDeleted}, orphanedImageDirs, nil
}

// CleanupStorageLibraryArtwork removes artwork no committed catalog row owns.
// Call it only after SweepStorageLocationTx's transaction commits successfully.
func (s *Scanner) CleanupStorageLibraryArtwork(ctx context.Context, directories []string) {
	if s == nil || s.artworkStore == nil {
		return
	}
	for _, dir := range directories {
		_, _ = s.artworkStore.DeletePrefix(ctx, dir)
	}
}

func nextNumericID() (int64, error) {
	text, err := idgen.NextID()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(text, 10, 64)
}
