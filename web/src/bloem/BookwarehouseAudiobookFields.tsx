import { useBloemT } from "@/bloem/i18n";
import { Input } from "@/components/ui/input";
import type { BookwarehouseAudiobookValues } from "./bookwarehouseAudiobookValues";

// The settings form of a Bookwarehouse audiobook connection.
export function BookwarehouseAudiobookFields({
  values,
  setValues,
  disabled,
  keySaved,
}: {
  values: BookwarehouseAudiobookValues;
  setValues: (values: BookwarehouseAudiobookValues) => void;
  disabled: boolean;
  /** Set when editing: whether a key is saved. Absent when adding. */
  keySaved?: boolean;
}) {
  const bt = useBloemT();
  const editing = keySaved !== undefined;
  return (
    <fieldset className="grid gap-4 rounded-lg border p-4 sm:grid-cols-2">
      <label className="grid gap-2 text-sm font-medium">
        {bt("bloem.admin.bookRequests.ebookSetup.baseUrl")}
        <Input
          type="url"
          value={values.baseUrl}
          required
          maxLength={4096}
          disabled={disabled}
          onChange={(event) => setValues({ ...values, baseUrl: event.target.value })}
        />
      </label>
      <label className="grid gap-2 text-sm font-medium">
        {bt("bloem.admin.bookRequests.ebookSetup.apiKey")}
        <Input
          type="password"
          autoComplete="off"
          value={values.apiKey}
          required={!editing}
          maxLength={8192}
          placeholder={
            editing
              ? keySaved
                ? bt("bloem.admin.bookRequests.audiobookSetup.credentialSaved")
                : bt("bloem.admin.bookRequests.audiobookSetup.credentialNotSet")
              : undefined
          }
          disabled={disabled}
          onChange={(event) => setValues({ ...values, apiKey: event.target.value })}
        />
      </label>
      <label className="flex items-center gap-2 text-sm sm:col-span-2">
        <input
          type="checkbox"
          checked={values.allowHttp}
          disabled={disabled}
          onChange={(event) => setValues({ ...values, allowHttp: event.target.checked })}
        />
        {bt("bloem.admin.bookRequests.ebookSetup.allowHttp")}
      </label>
      <p className="text-muted-foreground text-xs sm:col-span-2">
        {bt("bloem.admin.bookRequests.audiobookSetup.bookwarehouse.apiKeyHelp")}
      </p>
    </fieldset>
  );
}
