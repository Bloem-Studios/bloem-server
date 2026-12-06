import { useState } from "react";
import { Lock } from "lucide-react";
import { useBloemT } from "@/bloem/i18n";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { formatDateTime } from "@/components/admin/policy/policyVocabulary";
import {
  useOrganizationAdultEntitlement,
  useSetOrganizationAdultEntitlement,
} from "@/hooks/queries/useBloemAdultBridge";

/** Platform admin control for an organization's Tier 2 private vault entitlement (off by default). */
export function OrganizationAdultEntitlementCard({ organizationID }: { organizationID: string }) {
  const bt = useBloemT();
  const entitlement = useOrganizationAdultEntitlement(organizationID);
  const save = useSetOrganizationAdultEntitlement(organizationID);
  const [confirmEnableOpen, setConfirmEnableOpen] = useState(false);

  const switchId = `adult-entitlement-${organizationID}`;
  const enabled = entitlement.data?.enabled ?? false;

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2">
            <Lock className="size-4" aria-hidden="true" />
            {bt("bloem.admin.adultBridge.title")}
          </CardTitle>
          {!entitlement.isLoading && !entitlement.isError ? (
            <Badge variant={enabled ? "default" : "outline"}>
              {enabled
                ? bt("bloem.admin.adultBridge.statusEnabled")
                : bt("bloem.admin.adultBridge.statusOff")}
            </Badge>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {entitlement.isLoading ? (
          <Skeleton className="h-6 w-48" />
        ) : entitlement.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {bt("bloem.admin.adultBridge.loadFailed")}
          </p>
        ) : (
          <div className="space-y-2">
            <div className="flex items-start justify-between gap-4">
              <div className="min-w-0 space-y-1">
                <Label htmlFor={switchId}>{bt("bloem.admin.adultBridge.label")}</Label>
                <p className="text-muted-foreground text-sm">
                  {bt("bloem.admin.adultBridge.description")}
                </p>
              </div>
              <Switch
                id={switchId}
                className="relative after:absolute after:-inset-x-2 after:-inset-y-3.5 after:content-[''] sm:after:hidden"
                checked={enabled}
                disabled={save.isPending}
                onCheckedChange={(nextEnabled) => {
                  if (nextEnabled) {
                    setConfirmEnableOpen(true);
                  } else {
                    save.mutate(false);
                  }
                }}
              />
            </div>
            {entitlement.data?.updated_at ? (
              <p className="text-muted-foreground text-xs">
                {bt("bloem.admin.adultBridge.lastUpdated", {
                  timestamp: formatDateTime(entitlement.data.updated_at),
                })}
              </p>
            ) : null}
          </div>
        )}

        {save.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {bt("bloem.admin.adultBridge.saveFailed")}
          </p>
        ) : null}
      </CardContent>

      <AlertDialog open={confirmEnableOpen} onOpenChange={setConfirmEnableOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{bt("bloem.admin.adultBridge.confirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {bt("bloem.admin.adultBridge.confirmDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{bt("bloem.admin.adultBridge.confirmCancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={save.isPending}
              onClick={() => {
                save.mutate(true);
                setConfirmEnableOpen(false);
              }}
            >
              {bt("bloem.admin.adultBridge.confirmEnable")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}
