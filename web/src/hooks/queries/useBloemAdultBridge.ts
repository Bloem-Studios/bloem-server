import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminV2QueryKey } from "@/api/adminV2Client";
import {
  getAdultCapability,
  getOrganizationAdultEntitlement,
  launchAdultBridge,
  setOrganizationAdultEntitlement,
  updateAdultProfileAccess,
  type AdultLaunchInput,
  type AdultProfileAccessInput,
} from "@/api/bloemAdultBridge";

export const adultBridgeKeys = {
  all: ["bloem-adult-bridge"] as const,
  capability: (profileId?: string | null) =>
    ["bloem-adult-bridge", "capability", profileId ?? ""] as const,
  organizationEntitlement: (organizationId: string) =>
    [...adminV2QueryKey("platform"), "organizations", organizationId, "adult-entitlement"] as const,
};

export function useAdultCapability(profileId?: string | null) {
  return useQuery({
    queryKey: adultBridgeKeys.capability(profileId),
    queryFn: getAdultCapability,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });
}

export function useUpdateAdultProfileAccess(profileId?: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: AdultProfileAccessInput) => updateAdultProfileAccess(input),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: adultBridgeKeys.capability(profileId) });
    },
  });
}

export function useLaunchAdultBridge() {
  return useMutation({
    mutationFn: (input: AdultLaunchInput = {}) => launchAdultBridge(input),
  });
}

export function useOrganizationAdultEntitlement(organizationId: string) {
  return useQuery({
    queryKey: adultBridgeKeys.organizationEntitlement(organizationId),
    queryFn: () => getOrganizationAdultEntitlement(organizationId),
    enabled: Boolean(organizationId),
    retry: false,
  });
}

export function useSetOrganizationAdultEntitlement(organizationId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) => setOrganizationAdultEntitlement(organizationId, enabled),
    onSuccess: (saved) => {
      queryClient.setQueryData(adultBridgeKeys.organizationEntitlement(organizationId), saved);
    },
  });
}
