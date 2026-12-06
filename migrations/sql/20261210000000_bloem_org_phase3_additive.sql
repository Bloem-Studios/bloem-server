-- Bloem Organizations Phase 3: blue/green-safe additive schema foundation.
--
-- Adds direct organization ownership references, default platform-library
-- inclusion flags, and the bloem_organization_libraries grant table while
-- keeping resource_owners and organization_entitlements untouched so blue
-- replicas keep running without disruption.

-- +goose Up
-- +goose StatementBegin
ALTER TABLE public.media_folders
    ADD COLUMN IF NOT EXISTS owner_organization_id uuid REFERENCES public.organizations(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS media_folders_owner_organization_id_idx
    ON public.media_folders (owner_organization_id)
    WHERE owner_organization_id IS NOT NULL;

UPDATE public.media_folders f
SET owner_organization_id = ro.organization_id
FROM public.resource_owners ro
WHERE ro.id = f.owner_id
  AND ro.kind = 'organization'
  AND ro.organization_id IS NOT NULL
  AND f.owner_organization_id IS NULL;

ALTER TABLE public.bloem_storage_installations
    ADD COLUMN IF NOT EXISTS owner_organization_id uuid REFERENCES public.organizations(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS bloem_storage_installations_owner_organization_id_idx
    ON public.bloem_storage_installations (owner_organization_id)
    WHERE owner_organization_id IS NOT NULL;

UPDATE public.bloem_storage_installations i
SET owner_organization_id = ro.organization_id
FROM public.resource_owners ro
WHERE ro.id = i.owner_id
  AND ro.kind = 'organization'
  AND ro.organization_id IS NOT NULL
  AND i.owner_organization_id IS NULL;

ALTER TABLE public.bloem_storage_sources
    ADD COLUMN IF NOT EXISTS owner_organization_id uuid REFERENCES public.organizations(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS bloem_storage_sources_owner_organization_id_idx
    ON public.bloem_storage_sources (owner_organization_id)
    WHERE owner_organization_id IS NOT NULL;

UPDATE public.bloem_storage_sources s
SET owner_organization_id = ro.organization_id
FROM public.resource_owners ro
WHERE ro.id = s.owner_id
  AND ro.kind = 'organization'
  AND ro.organization_id IS NOT NULL
  AND s.owner_organization_id IS NULL;

ALTER TABLE public.media_folders
    ADD COLUMN IF NOT EXISTS include_in_new_organizations boolean NOT NULL DEFAULT FALSE;

UPDATE public.media_folders f
SET include_in_new_organizations = TRUE
FROM public.resource_owners ro,
     public.entitlement_bundles b
JOIN public.entitlement_bundle_members m
  ON m.bundle_id = b.id
 AND m.bundle_revision = b.active_revision
WHERE ro.id = f.owner_id
  AND ro.kind = 'platform'
  AND b.is_organization_creation_default
  AND m.root_kind = 'media_folder'
  AND m.media_folder_id = f.id
  AND NOT f.include_in_new_organizations;

CREATE TABLE IF NOT EXISTS public.bloem_organization_libraries (
    organization_id uuid NOT NULL REFERENCES public.organizations(id) ON DELETE CASCADE,
    folder_id integer NOT NULL REFERENCES public.media_folders(id) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL DEFAULT NOW(),
    granted_by_account_id integer REFERENCES public.users(id) ON DELETE SET NULL,
    PRIMARY KEY (organization_id, folder_id)
);

CREATE INDEX IF NOT EXISTS bloem_organization_libraries_folder_id_idx
    ON public.bloem_organization_libraries (folder_id);

INSERT INTO public.bloem_organization_libraries (
    organization_id,
    folder_id,
    granted_at,
    granted_by_account_id
)
SELECT e.organization_id,
       e.media_folder_id,
       e.created_at,
       e.granted_by_account_id
FROM public.organization_entitlements e
JOIN public.resource_owners ro ON ro.id = e.root_owner_id
WHERE e.root_kind = 'media_folder'
  AND e.media_folder_id IS NOT NULL
  AND e.status = 'active'
  AND ro.kind = 'platform'
ON CONFLICT (organization_id, folder_id) DO NOTHING;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_organization_libraries;
DROP INDEX IF EXISTS public.bloem_storage_sources_owner_organization_id_idx;
DROP INDEX IF EXISTS public.bloem_storage_installations_owner_organization_id_idx;
DROP INDEX IF EXISTS public.media_folders_owner_organization_id_idx;
ALTER TABLE public.bloem_storage_sources
    DROP COLUMN IF EXISTS owner_organization_id;
ALTER TABLE public.bloem_storage_installations
    DROP COLUMN IF EXISTS owner_organization_id;
ALTER TABLE public.media_folders
    DROP COLUMN IF EXISTS include_in_new_organizations,
    DROP COLUMN IF EXISTS owner_organization_id;
-- +goose StatementEnd
