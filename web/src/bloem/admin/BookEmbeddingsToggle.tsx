import { useBloemT } from "@/bloem/i18n";
import { Button } from "@/components/ui/button";
import { useOptionalAdminContext } from "@/contexts/AdminContextProvider";
import { useSettingsForm } from "@/hooks/useSettingsForm";
import { FieldGroup } from "@/pages/admin-settings/FieldGroup";
import { SettingField } from "@/pages/admin-settings/SettingField";

export const EMBED_BOOKS_ENABLED_KEY = "bloem.recommendations.embed_books_enabled";
const KEYS = [EMBED_BOOKS_ENABLED_KEY];

/**
 * Platform-admin toggle on the Search settings page controlling whether
 * ebooks and audiobooks are embedded into media_item_embeddings and counted
 * toward semantic search coverage. Renders nothing outside a Platform context.
 */
export function BookEmbeddingsToggle() {
  const platform = useOptionalAdminContext()?.active?.scope === "platform";
  return platform ? <BookEmbeddingsCard /> : null;
}

function BookEmbeddingsCard() {
  const bt = useBloemT();
  const form = useSettingsForm({ keys: KEYS });
  if (form.isPending || form.isLoading || (form.loadError && !form.loaded)) {
    return null;
  }

  const value = form.getValue(EMBED_BOOKS_ENABLED_KEY) || "true";
  const dirty = form.isDirty(EMBED_BOOKS_ENABLED_KEY);

  return (
    <FieldGroup label={bt("bloem.admin.bookEmbeddings.heading")} dirty={dirty}>
      <SettingField
        label={bt("bloem.admin.bookEmbeddings.label")}
        type="toggle"
        description={bt("bloem.admin.bookEmbeddings.description")}
        dirty={dirty}
        value={value}
        onChange={(next) => form.setValue(EMBED_BOOKS_ENABLED_KEY, next)}
      />
      {dirty && (
        <div className="flex items-center justify-end gap-2 pt-3">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={form.discard}
            disabled={form.isSaving}
          >
            {bt("bloem.admin.bookEmbeddings.discard")}
          </Button>
          <Button type="button" size="sm" onClick={() => void form.save()} disabled={form.isSaving}>
            {form.isSaving
              ? bt("bloem.admin.bookEmbeddings.saving")
              : bt("bloem.admin.bookEmbeddings.save")}
          </Button>
        </div>
      )}
    </FieldGroup>
  );
}
