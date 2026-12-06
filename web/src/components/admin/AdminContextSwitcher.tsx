import { useMemo, useState } from "react";
import { Building2, Search, ShieldCheck } from "lucide-react";
import { useBloemT } from "@/bloem/i18n";
import { useAdminContext, useOptionalAdminContext } from "@/contexts/AdminContextProvider";

/** The context chooser; nothing outside an AdminContextProvider (Silo's own sidebar tests). */
export default function AdminContextSwitcher(props: { onSwitchSuccess?: () => void }) {
  return useOptionalAdminContext() ? <ContextSwitcher {...props} /> : null;
}

function ContextSwitcher({ onSwitchSuccess }: { onSwitchSuccess?: () => void }) {
  const bt = useBloemT();
  const { active, available, switching, switchContext, failure } = useAdminContext();
  const [search, setSearch] = useState("");

  const organizationCount = useMemo(
    () => available.filter((context) => context.scope === "organization").length,
    [available],
  );
  const showSearch = organizationCount > 1;
  const trimmedSearch = search.trim().toLowerCase();

  const visibleContexts = useMemo(() => {
    if (!showSearch || !trimmedSearch) return available;
    return available.filter((context) => {
      const nameMatch = context.name.toLowerCase().includes(trimmedSearch);
      const slugMatch = context.slug?.toLowerCase().includes(trimmedSearch) ?? false;
      return nameMatch || slugMatch;
    });
  }, [available, showSearch, trimmedSearch]);

  const activeVisible = visibleContexts.some((context) => context.key === active?.key);
  const selectValue = active && activeVisible ? active.key : "";

  return (
    <div className="border-sidebar-border/70 bg-sidebar-accent/35 mx-3 mb-4 rounded-xl border p-3">
      <div className="flex items-start gap-2.5">
        <div className="text-primary bg-primary/10 mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg">
          {active?.scope === "organization" ? (
            <Building2 className="h-4 w-4" aria-hidden="true" />
          ) : (
            <ShieldCheck className="h-4 w-4" aria-hidden="true" />
          )}
        </div>
        <div className="min-w-0 flex-1">
          <div className="text-sidebar-foreground truncate text-sm font-semibold">
            {active?.name ??
              (switching
                ? bt("bloem.adminNav.contextSwitcher.loadingContext")
                : bt("bloem.adminNav.contextSwitcher.chooseContext"))}
          </div>
          {active ? (
            <>
              <div className="text-muted-foreground mt-0.5 text-[0.6875rem] capitalize">
                {bt("bloem.adminNav.contextSwitcher.scopeStatus", {
                  scope: bt("bloem.adminNav.contextSwitcher.scopeName", { scope: active.scope }),
                  status: bt("bloem.adminNav.contextSwitcher.statusName", {
                    status: active.status,
                  }),
                })}
              </div>
              <div className="text-muted-foreground text-[0.6875rem]">
                {active.authority === "platform_admin"
                  ? bt("bloem.adminNav.contextSwitcher.platformAdministrator")
                  : bt("bloem.adminNav.contextSwitcher.organizationAdministrator")}
              </div>
            </>
          ) : null}
        </div>
      </div>

      {showSearch ? (
        <div className="relative mt-3">
          <Search
            className="text-muted-foreground pointer-events-none absolute start-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
            aria-hidden="true"
          />
          <input
            type="search"
            value={search}
            disabled={switching}
            aria-label={bt("bloem.adminNav.contextSwitcher.searchOrganizations")}
            placeholder={bt("bloem.adminNav.contextSwitcher.searchPlaceholder")}
            onChange={(event) => setSearch(event.target.value)}
            className="border-sidebar-border bg-sidebar text-sidebar-foreground placeholder:text-muted-foreground focus:ring-ring/50 h-11 w-full rounded-lg border ps-8 pe-2 text-base focus:ring-2 focus:outline-none lg:h-8 lg:text-xs"
          />
        </div>
      ) : null}

      <label
        className={`text-muted-foreground ${showSearch ? "mt-2" : "mt-3"} block text-[0.625rem] font-semibold tracking-[0.14em] uppercase`}
      >
        <span className="sr-only">
          {bt("bloem.adminNav.contextSwitcher.administrativeContext")}
        </span>
        <select
          aria-label={bt("bloem.adminNav.contextSwitcher.administrativeContext")}
          value={selectValue}
          disabled={switching || visibleContexts.length === 0}
          onChange={(event) => {
            const nextKey = event.target.value as (typeof available)[number]["key"];
            if (!nextKey) return;
            setSearch("");
            void switchContext(nextKey, onSwitchSuccess);
          }}
          className="border-sidebar-border bg-sidebar text-sidebar-foreground focus:ring-ring/50 mt-1 h-11 w-full rounded-lg border px-2 text-base font-medium normal-case focus:ring-2 focus:outline-none lg:h-10 lg:text-xs"
        >
          {!active ? (
            <option value="">{bt("bloem.adminNav.contextSwitcher.selectContext")}</option>
          ) : !activeVisible ? (
            <option value="" disabled>
              {visibleContexts.length === 0
                ? bt("bloem.adminNav.contextSwitcher.noMatchingContexts")
                : bt("bloem.adminNav.contextSwitcher.matchingContexts", {
                    count: visibleContexts.length,
                  })}
            </option>
          ) : null}
          {visibleContexts.map((context) => (
            <option key={context.key} value={context.key}>
              {context.name}
            </option>
          ))}
        </select>
      </label>
      <div className="sr-only" role="status" aria-live="polite">
        {failure?.message ??
          (active
            ? bt("bloem.adminNav.contextSwitcher.administrativeContextChangedTo", {
                name: active.name,
              })
            : "")}
      </div>
    </div>
  );
}
