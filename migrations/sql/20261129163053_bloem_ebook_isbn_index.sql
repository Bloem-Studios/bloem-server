-- +goose NO TRANSACTION

-- +goose Up
-- Bloem's ebook requests are fulfilled from the library when an ebook carries
-- the request's ISBN (bookrequests.findEbookLibraryMatch). ISBNs are matched
-- without hyphens or spaces, in upper case. Silo's unique index holds the raw
-- values, so without this one every dispatch check read every ebook's
-- identifiers (about 8 s per check on production, rechecked every 30 s per
-- open request). Only ebook ISBN rows are indexed.
CREATE INDEX CONCURRENTLY IF NOT EXISTS bloem_ebook_isbn_idx
 ON public.media_item_provider_ids (upper(regexp_replace(provider_id, '[-[:space:]]', '', 'g')))
 WHERE item_type = 'ebook' AND lower(provider) = 'isbn';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.bloem_ebook_isbn_idx;
