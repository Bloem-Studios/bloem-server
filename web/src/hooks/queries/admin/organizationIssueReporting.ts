import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminV2Api, adminV2QueryKey } from "@/api/adminV2Client";

// Bloem: an organization's issue reporting switch, on the platform route
// /api/bloem/v2/admin/platform/organizations/{id}/issue-reporting. Silo's own
// Issues settings stay the platform switch.

export interface OrganizationIssueReporting {
  enabled: boolean;
}

const issueReportingKey = (id: string) =>
  [...adminV2QueryKey("platform"), "organizations", id, "issue-reporting"] as const;

function issueReportingPath(id: string): string {
  return `/platform/organizations/${encodeURIComponent(id)}/issue-reporting`;
}

export function useOrganizationIssueReporting(id: string) {
  return useQuery({
    queryKey: issueReportingKey(id),
    queryFn: () => adminV2Api<OrganizationIssueReporting>(issueReportingPath(id)),
    enabled: Boolean(id),
    retry: false,
  });
}

export function useSetOrganizationIssueReporting(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) =>
      adminV2Api<OrganizationIssueReporting>(issueReportingPath(id), {
        method: "PUT",
        body: JSON.stringify({ enabled }),
      }),
    onSuccess: (saved) => {
      queryClient.setQueryData(issueReportingKey(id), saved);
    },
  });
}
