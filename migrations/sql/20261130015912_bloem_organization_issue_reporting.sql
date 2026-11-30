-- Bloem: whether an organization's viewers may report issues.
--
-- Silo's issue_settings.enabled is the platform switch. This table holds the
-- organizations platform staff set themselves: an organization without a row
-- follows the platform switch, so reporting stays on for every organization
-- until staff turn it off for one. See docs/architecture/bloem-issue-reporting.md.

-- +goose Up
-- +goose StatementBegin
CREATE TABLE public.bloem_organization_issue_reporting (
    organization_id uuid PRIMARY KEY REFERENCES public.organizations(id) ON DELETE CASCADE,
    enabled boolean NOT NULL,
    updated_by_account_id integer REFERENCES public.users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_organization_issue_reporting;
-- +goose StatementEnd
