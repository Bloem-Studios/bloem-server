-- +goose Up
-- A library deletion marks its root in a short committed transaction and
-- deletes the catalog in batches without holding a transaction open. Until
-- now the worker held the bundle-reference fence and the root's row lock for
-- the whole deletion, which kept a transaction open for as long as a large
-- library took to delete. The fence still takes the same lock, so a writer
-- that got in first finishes before the mark is made; after that, a new
-- reference to a marked root is refused at once, as the foreign key refuses
-- one to a deleted root. The mark goes with its root.
CREATE TABLE public.bloem_library_deletion_marks (
    media_folder_id bigint PRIMARY KEY REFERENCES public.media_folders(id) ON DELETE CASCADE,
    marked_at timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.bloem_fence_media_folder_bundle_reference()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
 IF NEW.media_folder_id IS NOT NULL THEN
  PERFORM public.bloem_lock_media_folder_bundle_reference(NEW.media_folder_id);
  IF TG_OP = 'UPDATE' THEN
   IF NEW.media_folder_id IS NOT DISTINCT FROM OLD.media_folder_id THEN
    RETURN NEW;
   END IF;
  END IF;
  IF EXISTS (SELECT 1 FROM public.bloem_library_deletion_marks m WHERE m.media_folder_id = NEW.media_folder_id) THEN
   RAISE EXCEPTION 'library % is being deleted', NEW.media_folder_id
    USING ERRCODE = 'foreign_key_violation';
  END IF;
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.bloem_fence_media_folder_bundle_reference()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
 IF NEW.media_folder_id IS NOT NULL THEN
  PERFORM public.bloem_lock_media_folder_bundle_reference(NEW.media_folder_id);
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
DROP TABLE public.bloem_library_deletion_marks;
