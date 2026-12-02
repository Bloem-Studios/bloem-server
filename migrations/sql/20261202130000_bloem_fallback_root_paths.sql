-- +goose Up
-- +goose StatementBegin
-- Fallback roots (internal/fallbackroots): the library paths that the
-- bloem.fallback_roots setting added, so that removing a root from the
-- setting removes only the path Bloem added and never one an admin added.
-- A removed root is retired (retired_at) rather than forgotten: its files
-- stay hidden as fallback copies until a library scan has dropped them.
-- library_id and path identify the root again when a library edit replaces
-- its path rows (new ids). Bloem-only and Silo-switchable: there is no
-- foreign key, constraint or trigger on media_folder_paths or media_folders,
-- so Silo's writes to them are never refused; Bloem forgets a row whose path
-- is gone on its next sync.
CREATE TABLE public.bloem_fallback_root_paths (
    media_folder_path_id integer PRIMARY KEY,
    library_id bigint NOT NULL,
    path text NOT NULL UNIQUE,
    added_at timestamptz NOT NULL DEFAULT now(),
    retired_at timestamptz
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_fallback_root_paths;
-- +goose StatementEnd
