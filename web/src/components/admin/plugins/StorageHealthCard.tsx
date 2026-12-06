import { useState } from "react";
import { Download, RefreshCw } from "lucide-react";
import { toast } from "sonner";

import { adminV2Api, captureAdminRequestContext } from "@/api/adminV2Client";
import { useBloemT } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useStorageScope, useStorageStatus } from "@/hooks/queries/admin/storageSources";
import { formatDateTime } from "@/lib/datetime";

/**
 * Platform-only live summary of the storage trouble tracker and configured
 * fallback roots (`GET /api/bloem/v2/admin/platform/storage/status`).
 */
export function StorageHealthCard() {
  const bt = useBloemT();
  const { scope, key } = useStorageScope();
  const status = useStorageStatus(scope === "platform");
  const [downloadingBundle, setDownloadingBundle] = useState(false);

  if (scope !== "platform" || !status.data) return null;

  const { healthy, folders_in_trouble, files_in_trouble, fallback_roots } = status.data;

  const handleDownloadSupportBundle = async () => {
    if (downloadingBundle) return;
    setDownloadingBundle(true);
    try {
      const data = await adminV2Api<unknown>(
        "/platform/storage/support-bundle",
        {},
        "safe",
        captureAdminRequestContext(key),
      );
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
      const objectUrl = URL.createObjectURL(blob);
      try {
        const link = document.createElement("a");
        link.href = objectUrl;
        link.download = "bloem-support-bundle.json";
        document.body.appendChild(link);
        link.click();
        link.remove();
      } finally {
        URL.revokeObjectURL(objectUrl);
      }
      toast.success(bt("bloem.admin.storage.health.supportBundleDownloaded"));
    } catch {
      toast.error(bt("bloem.admin.storage.health.supportBundleFailed"));
    } finally {
      setDownloadingBundle(false);
    }
  };

  return (
    <div
      className="border-border bg-muted/25 mt-4 space-y-2.5 rounded-lg border p-3.5"
      aria-label={bt("bloem.admin.storage.health.title")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-medium">{bt("bloem.admin.storage.health.title")}</h3>
          <Badge
            variant="outline"
            className={
              healthy
                ? "border-transparent bg-emerald-600/15 text-emerald-700 dark:text-emerald-400"
                : "border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300"
            }
          >
            {healthy
              ? bt("bloem.admin.storage.health.healthy")
              : bt("bloem.admin.storage.health.attention")}
          </Badge>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={downloadingBundle}
            onClick={() => void handleDownloadSupportBundle()}
          >
            <Download className="h-3.5 w-3.5" aria-hidden="true" />
            {downloadingBundle
              ? bt("bloem.admin.storage.health.downloadingSupportBundle")
              : bt("bloem.admin.storage.health.downloadSupportBundle")}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={status.isFetching}
            onClick={() => void status.refetch()}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${status.isFetching ? "animate-spin" : ""}`} />
            {bt("bloem.admin.storage.health.refresh")}
          </Button>
        </div>
      </div>

      <p className="text-muted-foreground text-[0.8125rem]">
        {bt("bloem.admin.storage.health.summary", {
          folders: folders_in_trouble.length,
          files: files_in_trouble,
          fallbacks: fallback_roots.length,
        })}
      </p>

      {folders_in_trouble.length > 0 ? (
        <ul className="space-y-2" role="alert">
          {folders_in_trouble.map((folder) => (
            <li
              key={`${folder.library_id}:${folder.root}`}
              className="border-destructive/30 bg-destructive/5 rounded-md border px-3 py-2 text-xs"
            >
              <p className="text-destructive font-medium break-all">
                {bt("bloem.admin.storage.health.troubledFolderItem", {
                  libraryId: folder.library_id,
                  root: folder.root,
                })}
              </p>
              <p className="text-muted-foreground mt-0.5">
                {bt("bloem.admin.storage.health.troubledFolderMeta", {
                  reason: folder.reason,
                  since: formatDateTime(folder.since),
                })}
              </p>
            </li>
          ))}
        </ul>
      ) : null}

      {fallback_roots.length > 0 ? (
        <details className="border-t pt-2">
          <summary className="text-muted-foreground cursor-pointer text-xs font-medium">
            {bt("bloem.admin.storage.health.fallbackRootsHeading", {
              count: fallback_roots.length,
            })}
          </summary>
          <ul className="mt-2 space-y-1 text-xs">
            {fallback_roots.map((root) => (
              <li
                key={`${root.library_id}:${root.path}`}
                className="text-muted-foreground font-mono break-all"
              >
                {bt("bloem.admin.storage.health.fallbackRootItem", {
                  libraryId: root.library_id,
                  path: root.path,
                })}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </div>
  );
}
