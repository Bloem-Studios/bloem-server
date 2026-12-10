-- +goose NO TRANSACTION

-- +goose Up
-- Bloem's "popular here" list for audiobooks counts the accounts that played an
-- item in the last 30 days. user_watch_progress is keyed by user first, so
-- reaching the rows of one item read the whole table. updated_at and
-- synced_seq are already indexed, so progress writes are not HOT updates today
-- and indexing updated_at here costs them nothing new; it lets the read keep
-- the 30-day window inside the index. Built concurrently so playback writes are
-- not blocked; an invalid index left by an interrupted build is dropped first.
DROP INDEX CONCURRENTLY IF EXISTS public.bloem_user_watch_progress_item_idx;
CREATE INDEX CONCURRENTLY bloem_user_watch_progress_item_idx
    ON public.user_watch_progress (media_item_id, updated_at);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS public.bloem_user_watch_progress_item_idx;
