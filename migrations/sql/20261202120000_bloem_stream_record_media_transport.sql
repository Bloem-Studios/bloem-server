-- +goose Up
-- +goose StatementBegin
-- Stream insights (docs/architecture/bloem-stream-insights.md): the
-- media_transport of a live stream's current playback plan, direct or
-- regular, so a live record shows a Direct play as Direct and a replan that
-- switches the transport marks the record as changed. Empty until a plan is
-- read, and for sessions without one (Jellyfin, Audiobookshelf). Bloem-only;
-- nothing here references or constrains a table Silo writes.
ALTER TABLE public.bloem_stream_records
    ADD COLUMN media_transport text NOT NULL DEFAULT ''
        CHECK (media_transport IN ('', 'direct', 'regular'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE public.bloem_stream_records DROP COLUMN IF EXISTS media_transport;
-- +goose StatementEnd
