-- +goose NO TRANSACTION

-- +goose Up
-- Bloem's "popular here" list for audiobooks counts the accounts that played an
-- item recently. user_watch_progress is keyed by user first, so reaching the
-- rows of one item read the whole table. The index holds media_item_id only:
-- progress rows are rewritten on every playback tick, and an indexed
-- updated_at would turn each of those writes into a non-HOT update.
CREATE INDEX CONCURRENTLY IF NOT EXISTS bloem_user_watch_progress_item_idx
 ON public.user_watch_progress (media_item_id);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.bloem_user_watch_progress_item_idx;
