-- +goose Up
-- A request made from a catalog search result keeps the cover the viewer saw
-- and the source that found it. The cover URL is an outside address the server
-- fetches on demand; it is never sent to a browser.
ALTER TABLE public.bloem_book_requests
 ADD COLUMN IF NOT EXISTS catalog_cover_url text,
 ADD COLUMN IF NOT EXISTS catalog_source text;

-- +goose Down
ALTER TABLE public.bloem_book_requests
 DROP COLUMN IF EXISTS catalog_source,
 DROP COLUMN IF EXISTS catalog_cover_url;
