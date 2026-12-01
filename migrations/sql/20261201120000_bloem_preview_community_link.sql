-- +goose Up
-- The preview banner's link to the operator's community (a chat server
-- invite, say). Empty shows no link.
ALTER TABLE public.bloem_preview_settings
    ADD COLUMN community_label text NOT NULL DEFAULT '',
    ADD COLUMN community_url text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE public.bloem_preview_settings
    DROP COLUMN community_url,
    DROP COLUMN community_label;
