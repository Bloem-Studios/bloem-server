import { useMemo, useState } from "react";
import { Library, ShieldCheck } from "lucide-react";

import type { AdminContextSummary } from "@/api/bloemTypes";
import { useBloemT } from "@/bloem/i18n";
import { libraryTypeLabel } from "@/components/admin/libraries/libraryTypes";
import { LibraryEntitlementActions } from "@/components/admin/organizations/LibraryEntitlementActions";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useAdminContext } from "@/contexts/AdminContextProvider";
import { useOrganizationLibraries } from "@/hooks/queries/admin/organizationLibraries";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export default function LibrariesEntitlementsPage() {
  const bt = useBloemT();
  const { active } = useAdminContext();
  useDocumentTitle(bt("bloem.admin.organization.libraries.title"));
  if (active?.scope !== "organization") {
    return <p role="alert">{bt("bloem.admin.organization.libraries.selectOrganization")}</p>;
  }
  return <OrganizationLibraries key={active.key} active={active} />;
}

function OrganizationLibraries({ active }: { active: AdminContextSummary }) {
  const bt = useBloemT();
  const libraries = useOrganizationLibraries(active.key);
  const [ownershipFilter, setOwnershipFilter] = useState<"all" | "owned" | "shared">("all");
  const [search, setSearch] = useState("");
  const allLibraries = useMemo(() => libraries.data ?? [], [libraries.data]);
  const ownedCount = allLibraries.filter((item) => item.access_kind === "owned").length;
  const sharedCount = allLibraries.length - ownedCount;
  const filteredLibraries = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allLibraries.filter((item) => {
      if (ownershipFilter === "owned" && item.access_kind !== "owned") return false;
      if (ownershipFilter === "shared" && item.access_kind === "owned") return false;
      if (!q) return true;
      return (
        item.name.toLowerCase().includes(q) ||
        item.type.toLowerCase().includes(q) ||
        libraryTypeLabel(item.type).toLowerCase().includes(q)
      );
    });
  }, [allLibraries, ownershipFilter, search]);
  return (
    <section className="admin-page space-y-6">
      <div className="page-header">
        <div className="space-y-2">
          <h1 className="page-title text-[clamp(2rem,4vw,3rem)]" tabIndex={-1}>
            {bt("bloem.admin.organization.libraries.title")}
          </h1>
          <p className="page-subtitle">
            {bt("bloem.admin.organization.libraries.subtitle", {
              organization: active.name ?? bt("bloem.admin.organization.thisOrganization"),
            })}
          </p>
        </div>
      </div>

      <div className="border-border bg-muted/30 rounded-xl border p-4 text-sm">
        {bt("bloem.admin.organization.libraries.ceilingNote", {
          b: (chunks) => <span className="font-medium">{chunks}</span>,
          muted: (chunks) => <span className="text-muted-foreground">{chunks}</span>,
        })}
      </div>

      {libraries.isLoading && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Skeleton className="h-32" />
          <Skeleton className="h-32" />
        </div>
      )}
      {libraries.isError && (
        <div
          className="border-destructive/30 bg-destructive/10 text-destructive rounded-xl border p-4"
          role="alert"
        >
          <p>{bt("bloem.admin.organization.libraries.loadFailed")}</p>
          <Button variant="outline" className="mt-3" onClick={() => void libraries.refetch()}>
            {bt("bloem.admin.organization.libraries.tryAgain")}
          </Button>
        </div>
      )}
      {libraries.data?.length === 0 && (
        <p className="text-muted-foreground py-8 text-center text-sm">
          {bt("bloem.admin.organization.libraries.empty")}
        </p>
      )}
      {allLibraries.length > 1 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div
            role="group"
            aria-label={bt("bloem.admin.organization.libraries.filterLabel")}
            className="flex flex-wrap gap-1.5"
          >
            {(
              [
                {
                  id: "all" as const,
                  count: allLibraries.length,
                  key: "bloem.admin.organization.libraries.filterAll" as const,
                },
                {
                  id: "owned" as const,
                  count: ownedCount,
                  key: "bloem.admin.organization.libraries.filterOwned" as const,
                },
                {
                  id: "shared" as const,
                  count: sharedCount,
                  key: "bloem.admin.organization.libraries.filterShared" as const,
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
                  variant={ownershipFilter === pill.id ? "default" : "outline"}
                  aria-pressed={ownershipFilter === pill.id}
                  onClick={() => setOwnershipFilter(pill.id)}
                >
                  {bt(pill.key, { count: pill.count })}
                </Button>
              ))}
          </div>
          <Input
            type="search"
            className="h-11 w-full sm:h-8 sm:max-w-xs md:text-sm"
            value={search}
            aria-label={bt("bloem.admin.organization.libraries.searchPlaceholder")}
            placeholder={bt("bloem.admin.organization.libraries.searchPlaceholder")}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
      )}
      {allLibraries.length > 0 && filteredLibraries.length === 0 && (
        <p className="text-muted-foreground py-4 text-sm">
          {bt("bloem.admin.organization.libraries.noFilterMatches")}
        </p>
      )}
      {filteredLibraries.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {filteredLibraries.map((item) => (
            <article key={item.folder_id} className="surface-panel rounded-2xl p-5">
              <div className="flex items-start justify-between gap-3">
                {item.access_kind === "owned" ? (
                  <Library className="text-muted-foreground size-5" aria-hidden />
                ) : (
                  <ShieldCheck className="text-muted-foreground size-5" aria-hidden />
                )}
                <Badge variant={item.access_kind === "owned" ? "secondary" : "outline"}>
                  {item.access_kind !== "owned"
                    ? bt("bloem.admin.organization.libraries.sharedByServer")
                    : typeof active.name === "string"
                      ? bt("bloem.admin.organization.libraries.ownedBy", {
                          organization: active.name,
                        })
                      : bt("bloem.admin.organization.libraries.ownedByUnnamed")}
                </Badge>
              </div>
              <h2 className="mt-5 text-lg font-medium">{item.name}</h2>
              <p className="text-muted-foreground mt-1 text-sm capitalize">
                {libraryTypeLabel(item.type)}
              </p>
              {item.entitlement && (
                <p className="text-muted-foreground mt-3 text-xs">
                  {item.entitlement.status === "active"
                    ? bt("bloem.admin.organization.libraries.statusActive")
                    : item.entitlement.status === "suspended"
                      ? bt("bloem.admin.organization.libraries.statusSuspended")
                      : bt("bloem.admin.organization.libraries.statusRevoked")}
                </p>
              )}
              <LibraryEntitlementActions
                library={item}
                contextKey={active.key}
                disabled={libraries.isFetching || libraries.isError}
              />
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
