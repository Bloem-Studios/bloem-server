import type { AdminContextValue } from "@/api/bloemTypes";

/**
 * Whether an admin page needs the platform context. Every page does except
 * the organization pages, which carry their own organization guard, the
 * context chooser, and the organization-scoped ebook/audiobook request queues.
 * Matching is case-insensitive, as route matching is.
 */
export function adminPathRequiresPlatform(pathname: string, search = ""): boolean {
  const queryIndex = pathname.indexOf("?");
  const rawPath = queryIndex >= 0 ? pathname.slice(0, queryIndex) : pathname;
  const rawSearch = search || (queryIndex >= 0 ? pathname.slice(queryIndex) : "");
  const page = rawPath.replace(/^\/admin(?=\/|$)/i, "");
  if (/^\/(organization|context)(\/|$)/i.test(page)) return false;
  if (/^\/requests\/?$/i.test(page)) {
    const kind = new URLSearchParams(rawSearch).get("kind");
    if (kind === "ebook" || kind === "audiobook") return false;
  }
  return true;
}

/**
 * Whether the admin chrome shows the platform. Outside an AdminContextProvider
 * (Silo's own component tests) it is Silo's platform admin.
 */
export function platformAdminScope(context: AdminContextValue | null): boolean {
  return context === null || context.active?.scope === "platform";
}
