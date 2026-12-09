-- +goose Up
-- A Jellyfin-compatible sign-in (jellycompat_sessions) checks a profile's PIN
-- once, at sign-in, and stores no PIN revision; every later request skips the
-- PIN. Setting a profile's first PIN, or changing it, must end those sessions,
-- as it ends the profile's native profile tokens (pin_revision) and its
-- Audiobookshelf tokens. Clearing a PIN leaves them: nothing is left to prove.
--
-- A trigger, like user_profiles_pin_revision, covers every writer of pin_hash:
-- this release's profile store, an older node during a rolling deploy, upstream
-- Silo on a switchable database, support tools and manual SQL. It only deletes
-- compat session rows, so it refuses no write. Persistent session lookups read
-- the stored row on every request, so the deletion ends the session on every
-- replica at its next request.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.end_jellycompat_sessions_on_pin_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM public.jellycompat_sessions
    WHERE streamapp_user_id = NEW.user_id AND profile_id = NEW.id;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS user_profiles_end_jellycompat_sessions_on_pin_change ON public.user_profiles;
CREATE TRIGGER user_profiles_end_jellycompat_sessions_on_pin_change
    AFTER UPDATE OF pin_hash ON public.user_profiles
    FOR EACH ROW
    WHEN (NEW.pin_hash IS DISTINCT FROM OLD.pin_hash AND NEW.pin_hash <> '')
    EXECUTE FUNCTION public.end_jellycompat_sessions_on_pin_change();

-- +goose Down
DROP TRIGGER IF EXISTS user_profiles_end_jellycompat_sessions_on_pin_change ON public.user_profiles;
DROP FUNCTION IF EXISTS public.end_jellycompat_sessions_on_pin_change();
