import { Flag } from "lucide-react";
import { useBloemT } from "@/bloem/i18n";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  useOrganizationIssueReporting,
  useSetOrganizationIssueReporting,
} from "@/hooks/queries/admin/organizationIssueReporting";

/** Whether this organization's viewers may report problems with titles. */
export function OrganizationIssueReportingPanel({ organizationID }: { organizationID: string }) {
  const bt = useBloemT();
  const setting = useOrganizationIssueReporting(organizationID);
  const save = useSetOrganizationIssueReporting(organizationID);
  const switchId = `issue-reporting-${organizationID}`;
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Flag className="size-4" aria-hidden />
          {bt("bloem.admin.platformOrganizations.issueReporting.title")}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {setting.isLoading ? (
          <Skeleton className="h-6 w-48" />
        ) : setting.isError ? (
          <p className="text-destructive text-sm">
            {bt("bloem.admin.platformOrganizations.issueReporting.loadFailed")}
          </p>
        ) : (
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0 space-y-1">
              <Label htmlFor={switchId}>
                {bt("bloem.admin.platformOrganizations.issueReporting.label")}
              </Label>
              <p className="text-muted-foreground text-sm">
                {bt("bloem.admin.platformOrganizations.issueReporting.description")}
              </p>
            </div>
            <Switch
              id={switchId}
              className="relative after:absolute after:-inset-x-2 after:-inset-y-3.5 after:content-[''] sm:after:hidden"
              checked={setting.data?.enabled ?? true}
              disabled={save.isPending}
              onCheckedChange={(enabled) => save.mutate(enabled)}
            />
          </div>
        )}
        {save.isError && (
          <p className="text-destructive text-sm" role="alert">
            {bt("bloem.admin.platformOrganizations.issueReporting.saveFailed")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
