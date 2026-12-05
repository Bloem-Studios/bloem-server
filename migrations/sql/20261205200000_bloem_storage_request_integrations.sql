-- +goose Up
-- +goose StatementBegin
-- Storage-backed request routing connections (for example bloem.storage.bookwarehouse
-- serving request_router.v1 ebooks and audiobooks alongside its storage provider).
-- Credentials remain in bloem_storage_installation_configs; this table holds only
-- secret-free routing configuration and the optional library binding.
-- Bloem-only and Silo-switchable: there is no foreign key, constraint or trigger on
-- Silo tables (media_folders or request_integrations).
CREATE TABLE public.bloem_storage_request_integrations (
    id text PRIMARY KEY CHECK (octet_length(id) BETWEEN 1 AND 128),
    organization_id uuid NOT NULL REFERENCES public.organizations(id) ON DELETE CASCADE,
    storage_source_key uuid NOT NULL REFERENCES public.bloem_storage_sources(key) ON DELETE CASCADE,
    capability_id text NOT NULL CHECK (capability_id IN ('ebooks', 'audiobooks')),
    name text NOT NULL CHECK (octet_length(name) BETWEEN 1 AND 500),
    enabled boolean NOT NULL DEFAULT true,
    media_folder_id bigint CHECK (media_folder_id IS NULL OR media_folder_id > 0),
    plugin_config jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(plugin_config) = 'object'),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    binding_revision bigint NOT NULL DEFAULT 1 CHECK (binding_revision > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, storage_source_key, capability_id)
);
CREATE INDEX bloem_storage_request_integrations_source_idx
    ON public.bloem_storage_request_integrations (storage_source_key);
CREATE INDEX bloem_storage_request_integrations_org_cap_idx
    ON public.bloem_storage_request_integrations (organization_id, capability_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_storage_request_integrations;
-- +goose StatementEnd
