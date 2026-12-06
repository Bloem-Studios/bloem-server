import { useBloemT } from "@/bloem/i18n";
import { type FormEvent, useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  type StorageArtifact,
  type StorageSource,
  useInstallStorageSource,
  useStorageScope,
} from "@/hooks/queries/admin/storageSources";
import { randomUUID } from "@/lib/uuid";

import { S3AddForm } from "./S3AddForm";

const S3_PLUGIN = "bloem.storage.s3";
const BOOKWAREHOUSE_PLUGIN = "bloem.storage.bookwarehouse";
const INFINIDYSK_PLUGIN = "bloem.storage.infinidysk";

function byVersion(a: StorageArtifact, b: StorageArtifact): number {
  return a.version.localeCompare(b.version, undefined, { numeric: true });
}

/** The newest catalog release of one plugin, if the catalog carries it. */
function latestRelease(
  artifacts: StorageArtifact[],
  pluginId: string,
): StorageArtifact | undefined {
  return artifacts
    .filter((a) => a.catalog && a.plugin_id === pluginId)
    .sort(byVersion)
    .at(-1);
}

function PluginRow({
  title,
  description,
  children,
}: {
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-start justify-between gap-3 rounded-lg border p-3 sm:flex-row sm:items-center">
      <div>
        <p className="font-medium">{title}</p>
        <p className="text-muted-foreground text-sm">{description}</p>
      </div>
      {children}
    </div>
  );
}

function BookwarehouseRow({ artifact, onDone }: { artifact: StorageArtifact; onDone: () => void }) {
  const bt = useBloemT();
  const install = useInstallStorageSource();
  return (
    <PluginRow
      title={bt("bloem.admin.storage.addDialog.bookwarehouse")}
      description={bt("bloem.admin.storage.addDialog.epubAndPdfBooks", {
        version: artifact.version,
      })}
    >
      <Button
        disabled={install.isPending}
        onClick={() =>
          install.mutate(
            {
              artifactKey: artifact.artifact_key,
              providerSourceId: `bookwarehouse_${randomUUID().replaceAll("-", "")}`,
              rootEntryId: "root",
              config: {},
            },
            { onSuccess: onDone },
          )
        }
      >
        {install.isPending
          ? bt("bloem.admin.storage.addDialog.installing")
          : bt("bloem.admin.storage.addDialog.installBookwarehouse")}
      </Button>
    </PluginRow>
  );
}

/**
 * A Bookwarehouse audiobook source reads its feed from the moment it is
 * installed: the plugin only reports the audiobook root once configured, so
 * the connection goes with the installation rather than after it.
 */
function BookwarehouseAudioForm({
  artifact,
  onBack,
  onDone,
}: {
  artifact: StorageArtifact;
  onBack: () => void;
  onDone: () => void;
}) {
  const bt = useBloemT();
  const install = useInstallStorageSource();
  const [url, setURL] = useState("");
  const [apiKey, setAPIKey] = useState("");
  const [alsoEbooks, setAlsoEbooks] = useState(false);
  const ready = url.trim() !== "" && apiKey !== "" && !install.isPending;
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready) return;
    const trimmedURL = url.trim();
    const sourceID = `bookwarehouse_audio_${randomUUID().replaceAll("-", "")}`;
    install.mutate(
      {
        artifactKey: artifact.artifact_key,
        providerSourceId: sourceID,
        rootEntryId: "audio-root",
        config: {
          connection: {
            base_url: trimmedURL,
            api_key: apiKey,
            content: "audiobooks",
            source_id: sourceID,
            source_name: "Bookwarehouse audiobooks",
          },
        },
      },
      {
        onSuccess: () => {
          if (!alsoEbooks) {
            onDone();
            return;
          }
          const ebookSourceID = `bookwarehouse_${randomUUID().replaceAll("-", "")}`;
          install.mutate(
            {
              artifactKey: artifact.artifact_key,
              providerSourceId: ebookSourceID,
              rootEntryId: "root",
              config: {
                connection: {
                  base_url: trimmedURL,
                  api_key: apiKey,
                },
              },
            },
            { onSuccess: onDone },
          );
        },
      },
    );
  }
  return (
    <form onSubmit={submit} className="space-y-3">
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.bookwarehouseServerUrl")}
        <Input
          type="url"
          required
          placeholder={bt("bloem.admin.storage.addDialog.httpsBooksExample")}
          value={url}
          onChange={(e) => setURL(e.target.value)}
          autoComplete="off"
        />
      </label>
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.apiKey")}
        <Input
          type="password"
          required
          value={apiKey}
          onChange={(e) => setAPIKey(e.target.value)}
          autoComplete="new-password"
        />
      </label>
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          className="border-input accent-primary h-4 w-4 rounded"
          checked={alsoEbooks}
          disabled={install.isPending}
          onChange={(e) => setAlsoEbooks(e.target.checked)}
        />
        {bt("bloem.admin.storage.addDialog.alsoInstallEbooks")}
      </label>
      <div className="flex justify-between gap-2">
        <Button type="button" variant="ghost" onClick={onBack} disabled={install.isPending}>
          {bt("bloem.admin.storage.addDialog.back")}
        </Button>
        <Button type="submit" disabled={!ready}>
          {install.isPending
            ? bt("bloem.admin.storage.addDialog.installing")
            : bt("bloem.admin.storage.addDialog.installAudiobooks")}
        </Button>
      </div>
    </form>
  );
}

function InfinidyskAddForm({
  artifact,
  onBack,
  onDone,
}: {
  artifact: StorageArtifact;
  onBack: () => void;
  onDone: () => void;
}) {
  const bt = useBloemT();
  const install = useInstallStorageSource();
  const [sourceName, setSourceName] = useState("Infinidysk");
  const [baseURL, setBaseURL] = useState("");
  const [apiKey, setAPIKey] = useState("");
  const [webdavUser, setWebdavUser] = useState("");
  const [webdavPassword, setWebdavPassword] = useState("");
  const [layoutMode, setLayoutMode] = useState<"direct" | "symlink">("direct");
  const [rootPath, setRootPath] = useState("/content");
  const [libraryRoot, setLibraryRoot] = useState("");
  const [linkTargetPrefix, setLinkTargetPrefix] = useState("/mnt/fallback/dav");
  const [allowMovies, setAllowMovies] = useState(true);
  const [allowSeries, setAllowSeries] = useState(true);
  const [allowInsecureHTTP, setAllowInsecureHTTP] = useState(false);

  const mediaKinds = [...(allowMovies ? ["movies"] : []), ...(allowSeries ? ["series"] : [])];
  const layoutValid = layoutMode === "direct" ? rootPath.trim() !== "" : libraryRoot.trim() !== "";
  const ready =
    baseURL.trim() !== "" &&
    apiKey !== "" &&
    webdavUser.trim() !== "" &&
    webdavPassword !== "" &&
    mediaKinds.length > 0 &&
    layoutValid &&
    !install.isPending;

  function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready) return;
    const sourceID = `infinidysk_${randomUUID().replaceAll("-", "")}`;
    const connection: Record<string, unknown> = {
      source_id: sourceID,
      source_name: sourceName.trim() || "Infinidysk",
      base_url: baseURL.trim(),
      api_key: apiKey,
      webdav_user: webdavUser.trim(),
      webdav_password: webdavPassword,
      media_kinds: mediaKinds,
      allow_insecure_http: allowInsecureHTTP,
    };
    if (layoutMode === "direct") {
      connection.root_path = rootPath.trim();
    } else {
      connection.library_root = libraryRoot.trim();
      if (linkTargetPrefix.trim() !== "") {
        connection.link_target_prefix = linkTargetPrefix.trim();
      }
    }
    install.mutate(
      {
        artifactKey: artifact.artifact_key,
        providerSourceId: sourceID,
        rootEntryId: "root",
        config: { connection },
      },
      { onSuccess: onDone },
    );
  }

  return (
    <form onSubmit={submit} className="space-y-3">
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.infinidyskSourceName")}
        <Input
          type="text"
          value={sourceName}
          onChange={(e) => setSourceName(e.target.value)}
          placeholder={bt("bloem.admin.storage.addDialog.infinidyskSourceNamePlaceholder")}
          autoComplete="off"
        />
      </label>
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.infinidyskServerUrl")}
        <Input
          type="url"
          required
          placeholder={bt("bloem.admin.storage.addDialog.infinidyskServerUrlPlaceholder")}
          value={baseURL}
          onChange={(e) => setBaseURL(e.target.value)}
          autoComplete="off"
        />
      </label>
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.apiKey")}
        <Input
          type="password"
          required
          value={apiKey}
          onChange={(e) => setAPIKey(e.target.value)}
          autoComplete="new-password"
        />
      </label>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label className="block text-sm">
          {bt("bloem.admin.storage.addDialog.infinidyskWebdavUser")}
          <Input
            type="text"
            required
            value={webdavUser}
            onChange={(e) => setWebdavUser(e.target.value)}
            autoComplete="off"
          />
        </label>
        <label className="block text-sm">
          {bt("bloem.admin.storage.addDialog.infinidyskWebdavPassword")}
          <Input
            type="password"
            required
            value={webdavPassword}
            onChange={(e) => setWebdavPassword(e.target.value)}
            autoComplete="new-password"
          />
        </label>
      </div>
      <label className="block text-sm">
        {bt("bloem.admin.storage.addDialog.infinidyskLayoutMode")}
        <select
          className="border-input bg-background mt-1 block w-full rounded-md border px-3 py-2 text-sm"
          value={layoutMode}
          onChange={(e) => setLayoutMode(e.target.value as "direct" | "symlink")}
        >
          <option value="direct">{bt("bloem.admin.storage.addDialog.infinidyskDirectMode")}</option>
          <option value="symlink">
            {bt("bloem.admin.storage.addDialog.infinidyskSymlinkMode")}
          </option>
        </select>
      </label>
      {layoutMode === "direct" ? (
        <label className="block text-sm">
          {bt("bloem.admin.storage.addDialog.infinidyskRootPath")}
          <Input
            type="text"
            required
            value={rootPath}
            onChange={(e) => setRootPath(e.target.value)}
            placeholder={bt("bloem.admin.storage.addDialog.infinidyskRootPathPlaceholder")}
            autoComplete="off"
          />
        </label>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="block text-sm">
            {bt("bloem.admin.storage.addDialog.infinidyskLibraryRoot")}
            <Input
              type="text"
              required
              value={libraryRoot}
              onChange={(e) => setLibraryRoot(e.target.value)}
              placeholder={bt("bloem.admin.storage.addDialog.infinidyskLibraryRootPlaceholder")}
              autoComplete="off"
            />
          </label>
          <label className="block text-sm">
            {bt("bloem.admin.storage.addDialog.infinidyskLinkTargetPrefix")}
            <Input
              type="text"
              value={linkTargetPrefix}
              onChange={(e) => setLinkTargetPrefix(e.target.value)}
              placeholder={bt(
                "bloem.admin.storage.addDialog.infinidyskLinkTargetPrefixPlaceholder",
              )}
              autoComplete="off"
            />
          </label>
        </div>
      )}
      <fieldset className="space-y-1.5">
        <legend className="text-sm">
          {bt("bloem.admin.storage.addDialog.infinidyskMediaKinds")}
        </legend>
        <div className="flex flex-wrap gap-4 text-sm">
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={allowMovies}
              onChange={(e) => setAllowMovies(e.target.checked)}
            />
            {bt("bloem.admin.storage.addDialog.infinidyskMovies")}
          </label>
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={allowSeries}
              onChange={(e) => setAllowSeries(e.target.checked)}
            />
            {bt("bloem.admin.storage.addDialog.infinidyskSeries")}
          </label>
        </div>
      </fieldset>
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={allowInsecureHTTP}
          onChange={(e) => setAllowInsecureHTTP(e.target.checked)}
        />
        {bt("bloem.admin.storage.addDialog.infinidyskAllowInsecureHttp")}
      </label>
      <div className="flex justify-between gap-2">
        <Button type="button" variant="ghost" onClick={onBack} disabled={install.isPending}>
          {bt("bloem.admin.storage.addDialog.back")}
        </Button>
        <Button type="submit" disabled={!ready}>
          {install.isPending
            ? bt("bloem.admin.storage.addDialog.installing")
            : bt("bloem.admin.storage.addDialog.installInfinidysk")}
        </Button>
      </div>
    </form>
  );
}

function DialogBody({
  artifacts,
  sources,
  error,
  onRetry,
  isRetrying = false,
  onClose,
  onBusyChange,
}: {
  artifacts?: StorageArtifact[];
  sources: StorageSource[];
  error?: unknown;
  onRetry?: () => void;
  isRetrying?: boolean;
  onClose: () => void;
  onBusyChange: (busy: boolean) => void;
}) {
  const bt = useBloemT();
  const { scope } = useStorageScope();
  const [choice, setChoice] = useState<"s3" | "bookwarehouse-audio" | "infinidysk" | null>(null);

  if (!artifacts) {
    if (error) {
      return (
        <div role="alert" className="space-y-3 text-sm">
          <p className="text-destructive">
            {bt("bloem.admin.storage.addDialog.theListOfStorageTypes")}
          </p>
          {onRetry ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isRetrying}
              onClick={onRetry}
            >
              {isRetrying
                ? bt("bloem.admin.storage.addDialog.retrying")
                : bt("bloem.admin.storage.addDialog.retry")}
            </Button>
          ) : null}
        </div>
      );
    }
    return (
      <p className="text-muted-foreground text-sm">
        {bt("bloem.admin.storage.addDialog.loadingStorageTypes")}
      </p>
    );
  }

  // Offered in every administrative scope: an organization administrator adds
  // sources owned by their own organization. Infinidysk is platform-admin only.
  const s3 = latestRelease(artifacts, S3_PLUGIN);
  const bookwarehouse = latestRelease(artifacts, BOOKWAREHOUSE_PLUGIN);
  const infinidysk = scope === "platform" ? latestRelease(artifacts, INFINIDYSK_PLUGIN) : undefined;

  if (choice === "s3" && s3) {
    return (
      <S3AddForm
        artifact={s3}
        sources={sources}
        onBack={() => setChoice(null)}
        onDone={onClose}
        onBusyChange={onBusyChange}
      />
    );
  }

  if (choice === "bookwarehouse-audio" && bookwarehouse) {
    return (
      <BookwarehouseAudioForm
        artifact={bookwarehouse}
        onBack={() => setChoice(null)}
        onDone={onClose}
      />
    );
  }

  if (choice === "infinidysk" && infinidysk) {
    return (
      <InfinidyskAddForm artifact={infinidysk} onBack={() => setChoice(null)} onDone={onClose} />
    );
  }

  if (!s3 && !bookwarehouse && !infinidysk) {
    return (
      <p className="text-muted-foreground text-sm">
        {bt("bloem.admin.storage.addDialog.noStorageTypesAreAvailable")}
      </p>
    );
  }
  return (
    <div className="space-y-3">
      {s3 ? (
        <PluginRow
          title={bt("bloem.admin.storage.addDialog.s3CompatibleStorage")}
          description={bt("bloem.admin.storage.addDialog.backblazeB2WasabiCloudflareR2", {
            version: s3.version,
          })}
        >
          <Button variant="outline" onClick={() => setChoice("s3")}>
            {bt("bloem.admin.storage.addDialog.setUpS3")}
          </Button>
        </PluginRow>
      ) : null}
      {infinidysk ? (
        <PluginRow
          title={bt("bloem.admin.storage.addDialog.infinidysk")}
          description={bt("bloem.admin.storage.addDialog.infinidyskDescription", {
            version: infinidysk.version,
          })}
        >
          <Button variant="outline" onClick={() => setChoice("infinidysk")}>
            {bt("bloem.admin.storage.addDialog.setUpInfinidysk")}
          </Button>
        </PluginRow>
      ) : null}
      {bookwarehouse ? <BookwarehouseRow artifact={bookwarehouse} onDone={onClose} /> : null}
      {bookwarehouse ? (
        <PluginRow
          title={bt("bloem.admin.storage.addDialog.bookwarehouseAudiobooks")}
          description={bt("bloem.admin.storage.addDialog.audiobookTracks", {
            version: bookwarehouse.version,
          })}
        >
          <Button variant="outline" onClick={() => setChoice("bookwarehouse-audio")}>
            {bt("bloem.admin.storage.addDialog.setUpAudiobooks")}
          </Button>
        </PluginRow>
      ) : null}
    </div>
  );
}

/**
 * Adds a storage source. Which plugins are offered, and what an S3 source asks
 * for, comes from the verified catalog.
 */
export function AddStorageSourceDialog({
  artifacts,
  sources,
  open,
  onOpenChange,
  error,
  onRetry,
  isRetrying,
}: {
  artifacts?: StorageArtifact[];
  sources: StorageSource[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  error?: unknown;
  onRetry?: () => void;
  /** True while the catalog is being refetched after Retry. */
  isRetrying?: boolean;
}) {
  const bt = useBloemT();
  const [locked, setLocked] = useState(false);
  return (
    // Sources are being added one after another: closing now would leave a half-finished batch
    // that nobody is watching, so Escape, the overlay and the X are all ignored until it ends.
    <Dialog open={open} onOpenChange={(next) => (locked && !next ? undefined : onOpenChange(next))}>
      <DialogContent showCloseButton={!locked}>
        <DialogHeader>
          <DialogTitle>{bt("bloem.admin.storage.addDialog.addStorageSource")}</DialogTitle>
          <DialogDescription>
            {bt("bloem.admin.storage.addDialog.chooseWhereALibraryCan")}
          </DialogDescription>
        </DialogHeader>
        <DialogBody
          artifacts={artifacts}
          sources={sources}
          error={error}
          onRetry={onRetry}
          isRetrying={isRetrying}
          onClose={() => onOpenChange(false)}
          onBusyChange={setLocked}
        />
      </DialogContent>
    </Dialog>
  );
}
