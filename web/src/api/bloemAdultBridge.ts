import { adminV2Api } from "@/api/adminV2Client";
import { nativeApi } from "@/api/bloemClient";

export interface AdultCapability {
  available: boolean;
  enabled: boolean;
  opted_in: boolean;
  pin_configured: boolean;
  pin_required: boolean;
  reason?: string;
}

export interface AdultProfileAccessInput {
  opted_in: boolean;
  confirm_age?: boolean;
}

export interface AdultProfileAccess {
  opted_in: boolean;
  age_confirmed: boolean;
  age_confirmed_at?: string;
  unlocked_rev: number;
}

export interface AdultLaunchInput {
  pin?: string;
}

export interface AdultLaunchResponse {
  launch_url: string;
  expires_at: string;
}

export interface OrganizationAdultEntitlement {
  organization_id: string;
  enabled: boolean;
  updated_by_user_id?: number;
  updated_at?: string;
}

export function getAdultCapability(): Promise<AdultCapability> {
  return nativeApi<AdultCapability>("/adult/capability");
}

export function updateAdultProfileAccess(
  input: AdultProfileAccessInput,
): Promise<AdultProfileAccess> {
  return nativeApi<AdultProfileAccess>(
    "/adult/profile-access",
    {
      method: "PUT",
      body: JSON.stringify(input),
    },
    "none",
  );
}

export function launchAdultBridge(input: AdultLaunchInput = {}): Promise<AdultLaunchResponse> {
  const payload = input.pin ? { pin: input.pin } : {};
  return nativeApi<AdultLaunchResponse>(
    "/adult/launch",
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
    "none",
  );
}

function organizationAdultEntitlementPath(organizationId: string): string {
  return `/platform/organizations/${encodeURIComponent(organizationId)}/adult-entitlement`;
}

export function getOrganizationAdultEntitlement(
  organizationId: string,
): Promise<OrganizationAdultEntitlement> {
  return adminV2Api<OrganizationAdultEntitlement>(organizationAdultEntitlementPath(organizationId));
}

export function setOrganizationAdultEntitlement(
  organizationId: string,
  enabled: boolean,
): Promise<OrganizationAdultEntitlement> {
  return adminV2Api<OrganizationAdultEntitlement>(
    organizationAdultEntitlementPath(organizationId),
    {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    },
  );
}

/** Validates that a launch URL uses an HTTP(S) scheme before browser navigation. */
export function isSafeAdultLaunchUrl(rawUrl: string): boolean {
  try {
    const parsed = new URL(rawUrl);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}
