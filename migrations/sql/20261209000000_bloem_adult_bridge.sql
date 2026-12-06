-- Bloem: Tier 2 organization entitlement and Tier 4 per-profile adult bridge access state.
--
-- Both tables are default-deny: absent rows mean enabled = false and
-- opted_in = false. unlocked_rev advances on opt-out, lock/revoke, and
-- profile PIN or maturity changes so any live sidecar session is rejected
-- on its next introspection check.

-- +goose Up
-- +goose StatementBegin
CREATE TABLE public.bloem_organization_adult_entitlements (
    organization_id uuid PRIMARY KEY REFERENCES public.organizations(id) ON DELETE CASCADE,
    enabled boolean NOT NULL DEFAULT false,
    updated_by_user_id integer REFERENCES public.users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE public.bloem_profile_adult_access (
    user_id integer NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    profile_id text NOT NULL,
    opted_in boolean NOT NULL DEFAULT false,
    age_confirmed_at timestamptz,
    unlocked_rev bigint NOT NULL DEFAULT 1 CHECK (unlocked_rev >= 1),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, profile_id),
    FOREIGN KEY (user_id, profile_id) REFERENCES public.user_profiles(user_id, id) ON DELETE CASCADE
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.bloem_profile_adult_access;
DROP TABLE IF EXISTS public.bloem_organization_adult_entitlements;
-- +goose StatementEnd
