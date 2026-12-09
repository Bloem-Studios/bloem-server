import type { AdminSettingsPageImport } from "./adminSettingsRoutes";

/** Bloem's own admin settings pages, merged into Silo's page imports. */
export const BLOEM_ADMIN_SETTINGS_IMPORTS: Record<string, AdminSettingsPageImport> = {
  announcements: () => import("./AnnouncementsAdminSettings"),
  strm: () => import("./BloemStrmSettings"),
};
