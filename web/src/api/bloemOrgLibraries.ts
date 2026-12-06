import { adminV2Api } from "@/api/adminV2Client";

export interface PlatformOrganizationLibraryEntitlement {
  id: string;
  organization_id?: string;
  folder_id?: number;
  status: "active" | "suspended" | "revoked";
  security_revision?: number;
}

export interface PlatformOrganizationLibrary {
  folder_id: number;
  name: string;
  type: string;
  granted: boolean;
  entitlement?: PlatformOrganizationLibraryEntitlement;
}

export interface PlatformOrganizationLibrariesResponse {
  libraries: PlatformOrganizationLibrary[];
}

export interface PlatformLibraryGrantResult {
  library: PlatformOrganizationLibrary;
  policy_revision: number;
}

export interface PlatformLibraryRevokeResult {
  folder_id: number;
  revoked: boolean;
  access_groups_pruned: number;
  users_pruned: number;
  invitations_pruned: number;
  policy_revision: number;
}

function organizationLibrariesPath(organizationId: string, folderId?: number): string {
  const base = `/platform/organizations/${encodeURIComponent(organizationId)}/libraries`;
  return folderId === undefined ? base : `${base}/${encodeURIComponent(String(folderId))}`;
}

export function listPlatformOrganizationLibraries(
  organizationId: string,
): Promise<PlatformOrganizationLibrary[]> {
  return adminV2Api<PlatformOrganizationLibrariesResponse>(
    organizationLibrariesPath(organizationId),
  ).then((response) => response.libraries ?? []);
}

export function grantPlatformOrganizationLibrary(
  organizationId: string,
  folderId: number,
): Promise<PlatformLibraryGrantResult> {
  return adminV2Api<PlatformLibraryGrantResult>(
    organizationLibrariesPath(organizationId, folderId),
    { method: "PUT" },
  );
}

export function revokePlatformOrganizationLibrary(
  organizationId: string,
  folderId: number,
): Promise<PlatformLibraryRevokeResult> {
  return adminV2Api<PlatformLibraryRevokeResult>(
    organizationLibrariesPath(organizationId, folderId),
    { method: "DELETE" },
  );
}
