-- +goose Up
-- +goose StatementBegin
-- Native storage fallback roots (internal/fallbackroots): tracks the
-- library_storage_locations rows that bloem.fallback_roots added for native
-- storage plugins (for example bloem.storage.infinidysk), so removing a root
-- from the setting removes only locations Bloem added and keeps their files
-- hidden under bloem-storage:<location_id>/ until a scan drops them.
-- Bloem-only and Silo-switchable: there is no foreign key, constraint or
-- trigger on media_folders or library_storage_locations.
CREATE TABLE public.bloem_fallback_storage_locations (
    location_id uuid PRIMARY KEY,
    library_id bigint NOT NULL,
    source_key uuid NOT NULL,
    directory_id text NOT NULL DEFAULT '',
    logical_path text NOT NULL DEFAULT '',
    path text NOT NULL UNIQUE,
    origin text NOT NULL DEFAULT 'added' CHECK (origin IN ('added', 'admin')),
    added_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz
);
CREATE UNIQUE INDEX bloem_fallback_storage_locations_lib_source_active_idx
    ON public.bloem_fallback_storage_locations (library_id, source_key)
    WHERE retired_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_fallback_storage_locations;
-- +goose StatementEnd
