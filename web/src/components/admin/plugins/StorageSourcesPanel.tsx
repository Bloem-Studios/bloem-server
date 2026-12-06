import { useBloemT } from "@/bloem/i18n";
import { useMemo, useState } from "react";
import { ArrowUpCircle, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  type StorageArtifact,
  type StorageSource,
  useStorageArtifacts,
  useStorageScope,
  useStorageSources,
  useUpgradeStorageSource,
} from "@/hooks/queries/admin/storageSources";

import { AddStorageSourceDialog } from "./AddStorageSourceDialog";
import { StorageHealthCard } from "./StorageHealthCard";
import { StorageSourceRow } from "./StorageSourceRow";
import { type SourceStatus, sourceStatus } from "./storageStatus";

const PANEL = "rounded-xl border bg-card px-4 py-4";

/** The release describing a source's plugin: the newest catalog release, else the newest upload. */
function releaseFor(
  source: StorageSource,
  artifacts: StorageArtifact[],
): StorageArtifact | undefined {
  return artifacts
    .filter((a) => a.plugin_id === source.plugin_id)
    .sort(
      (a, b) =>
        Number(a.catalog) - Number(b.catalog) ||
        a.version.localeCompare(b.version, undefined, { numeric: true }),
    )
    .at(-1);
}

const STATUS_ORDER: Record<SourceStatus, number> = { live: 0, setup: 1, off: 2, removed: 3 };

/** Live sources first, then ones needing setup, then ones that are off. */
function byStatus(a: StorageSource, b: StorageSource): number {
  return STATUS_ORDER[sourceStatus(a)] - STATUS_ORDER[sourceStatus(b)];
}

/**
 * Storage plugins: sources a library can read its media from instead of
 * folders. A source is used by choosing it when creating a library.
 */
const S3_PLUGIN = "bloem.storage.s3";

function newestCatalogRelease(
  source: StorageSource,
  artifacts: StorageArtifact[],
): StorageArtifact | undefined {
  return artifacts
    .filter((a) => a.plugin_id === source.plugin_id && a.catalog)
    .sort((a, b) => a.version.localeCompare(b.version, undefined, { numeric: true }))
    .at(-1);
}

export function StorageSourcesPanel() {
  const bt = useBloemT();
  const sources = useStorageSources(true);
  const artifacts = useStorageArtifacts(true);
  const upgrade = useUpgradeStorageSource();
  const { scope } = useStorageScope();
  const [adding, setAdding] = useState(false);
  const [statusFilter, setStatusFilter] = useState<"all" | "live" | "setup" | "off">("all");
  const [search, setSearch] = useState("");
  const [batchUpgrade, setBatchUpgrade] = useState<{ done: number; total: number } | null>(null);
  const approved = artifacts.data ?? [];
  const all = useMemo(() => sources.data ?? [], [sources.data]);
  const current = useMemo(
    () => all.filter((source) => sourceStatus(source) !== "removed").sort(byStatus),
    [all],
  );
  const removed = useMemo(() => all.filter((source) => sourceStatus(source) === "removed"), [all]);
  const live = current.filter((source) => sourceStatus(source) === "live").length;
  const setupCount = current.filter((source) => sourceStatus(source) === "setup").length;
  const offCount = current.filter((source) => sourceStatus(source) === "off").length;
  const filteredCurrent = useMemo(() => {
    const q = search.trim().toLowerCase();
    return current.filter((source) => {
      if (statusFilter !== "all" && sourceStatus(source) !== statusFilter) return false;
      if (!q) return true;
      const summary = source.connection_summary ?? {};
      const haystack = [
        summary.source_name,
        summary.bucket,
        summary.endpoint,
        source.provider_source_id,
        source.plugin_id,
        ...(source.libraries ?? []).map((lib) => lib.name),
      ]
        .filter((value): value is string => Boolean(value))
        .join(" ")
        .toLowerCase();
      return haystack.includes(q);
    });
  }, [current, search, statusFilter]);
  const upgradable = current.flatMap((source) => {
    const platformBlocked = scope === "organization" && source.owner_kind === "platform";
    const canUpgrade =
      !platformBlocked && !(source.plugin_id === S3_PLUGIN && scope === "organization");
    if (source.state !== "attached" || !canUpgrade || !source.installed_version) return [];
    const latest = newestCatalogRelease(source, approved);
    if (
      !latest ||
      latest.version.localeCompare(source.installed_version, undefined, { numeric: true }) <= 0
    ) {
      return [];
    }
    return [{ source, artifactKey: latest.artifact_key }];
  });

  function upgradeAll() {
    if (batchUpgrade || upgradable.length === 0) return;
    const queue = [...upgradable];
    const total = queue.length;
    setBatchUpgrade({ done: 0, total });
    const step = (index: number) => {
      if (index >= queue.length) {
        setBatchUpgrade(null);
        return;
      }
      const next = queue[index]!;
      upgrade.mutate(
        { source: next.source, artifactKey: next.artifactKey },
        {
          onSuccess: () => {
            setBatchUpgrade({ done: index + 1, total });
            step(index + 1);
          },
          onError: () => {
            setBatchUpgrade(null);
          },
        },
      );
    };
    step(0);
  }

  return (
    <section className={PANEL} aria-labelledby="storage-sources-heading">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 id="storage-sources-heading" className="text-[0.9375rem] font-semibold">
            {bt("bloem.admin.storage.panel.storageSources")}
          </h2>
          <p className="text-muted-foreground text-[0.8125rem]">
            {bt("bloem.admin.storage.panel.whereALibraryCanRead")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {upgradable.length > 0 ? (
            <Button
              variant="outline"
              size="sm"
              className="min-h-11 sm:min-h-8"
              disabled={batchUpgrade !== null || upgrade.isPending}
              onClick={upgradeAll}
            >
              <ArrowUpCircle className="h-3.5 w-3.5" />
              {batchUpgrade
                ? bt("bloem.admin.storage.panel.upgradingAll", {
                    done: batchUpgrade.done,
                    total: batchUpgrade.total,
                  })
                : bt("bloem.admin.storage.panel.upgradeAll", { count: upgradable.length })}
            </Button>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-8"
            onClick={() => setAdding(true)}
          >
            <Plus className="h-3.5 w-3.5" />
            {bt("bloem.admin.storage.panel.addSource")}
          </Button>
        </div>
      </div>

      {sources.isError || artifacts.isError ? (
        <p role="alert" className="text-destructive mt-3 text-sm">
          {bt("bloem.admin.storage.panel.failedToLoadStorageSources")}
        </p>
      ) : null}
      <AddStorageSourceDialog
        artifacts={artifacts.data}
        sources={sources.data ?? []}
        open={adding}
        onOpenChange={setAdding}
        error={artifacts.isError ? artifacts.error : undefined}
        onRetry={() => void artifacts.refetch()}
        isRetrying={artifacts.isFetching}
      />

      {sources.isSuccess && all.length > 0 ? (
        <p className="text-muted-foreground mt-3 text-[0.8125rem]">
          {live === 1
            ? bt("bloem.admin.storage.panel.t1SourceIsLive")
            : bt("bloem.admin.storage.panel.sourcesAreLive", { live })}
        </p>
      ) : null}

      {current.length > 1 ? (
        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <div
            role="group"
            aria-label={bt("bloem.admin.storage.panel.filterLabel")}
            className="flex flex-wrap gap-1.5"
          >
            {(
              [
                {
                  id: "all" as const,
                  count: current.length,
                  key: "bloem.admin.storage.panel.filterAll" as const,
                },
                {
                  id: "live" as const,
                  count: live,
                  key: "bloem.admin.storage.panel.filterLive" as const,
                },
                {
                  id: "setup" as const,
                  count: setupCount,
                  key: "bloem.admin.storage.panel.filterSetup" as const,
                },
                {
                  id: "off" as const,
                  count: offCount,
                  key: "bloem.admin.storage.panel.filterOff" as const,
                },
              ] as const
            )
              .filter((pill) => pill.id === "all" || pill.count > 0)
              .map((pill) => (
                <Button
                  key={pill.id}
                  type="button"
                  size="sm"
                  className="min-h-11 sm:min-h-8"
                  variant={statusFilter === pill.id ? "default" : "outline"}
                  aria-pressed={statusFilter === pill.id}
                  onClick={() => setStatusFilter(pill.id)}
                >
                  {bt(pill.key, { count: pill.count })}
                </Button>
              ))}
          </div>
          <Input
            type="search"
            className="h-11 w-full sm:h-8 sm:max-w-xs md:text-sm"
            value={search}
            aria-label={bt("bloem.admin.storage.panel.searchPlaceholder")}
            placeholder={bt("bloem.admin.storage.panel.searchPlaceholder")}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
      ) : null}

      {current.length > 0 ? (
        filteredCurrent.length > 0 ? (
          <ul className="mt-1 divide-y">
            {filteredCurrent.map((source) => (
              <StorageSourceRow
                key={source.source_key}
                source={source}
                artifact={releaseFor(source, approved)}
                artifacts={approved}
              />
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground mt-3 text-[0.8125rem]">
            {bt("bloem.admin.storage.panel.noFilterMatches")}
          </p>
        )
      ) : sources.isSuccess && removed.length === 0 ? (
        <p className="text-muted-foreground mt-3 text-[0.8125rem]">
          {bt("bloem.admin.storage.panel.noStorageSourcesYet")}
        </p>
      ) : null}

      {removed.length > 0 ? (
        <details className="mt-3 border-t pt-2">
          <summary className="text-muted-foreground cursor-pointer text-[0.8125rem]">
            {bt("bloem.admin.storage.panel.removedSources", { removed: removed.length })}
          </summary>
          <ul className="divide-y">
            {removed.map((source) => (
              <StorageSourceRow
                key={source.source_key}
                source={source}
                artifact={releaseFor(source, approved)}
                artifacts={approved}
              />
            ))}
          </ul>
        </details>
      ) : null}

      <StorageHealthCard />
    </section>
  );
}
