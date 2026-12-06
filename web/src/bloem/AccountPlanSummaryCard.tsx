import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Building2 } from "lucide-react";
import { Link } from "react-router";
import { nativeApi } from "@/api/bloemClient";
import { useBloemT } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/hooks/useAuth";
import { cn } from "@/lib/utils";

export interface ViewerOrganizationMembership {
  id: string;
  slug: string;
  name: string;
  default: boolean;
  membership_id: string;
  membership_role: string;
  policy_revision: number;
  security_revision: number;
}

interface ViewerOrganizationsResponse {
  organizations?: ViewerOrganizationMembership[];
}

export interface AccountPlanSummaryCardProps {
  /** When true, renders nothing if the viewer has no organizations or the read fails. */
  hideWhenEmpty?: boolean;
  className?: string;
}

/**
 * Reusable Bloem viewer card showing the signed-in member's active organization,
 * account capabilities, and a direct link to `/admin/organization` when they hold
 * organization administrator authority.
 */
export function AccountPlanSummaryCard({
  hideWhenEmpty = false,
  className,
}: AccountPlanSummaryCardProps = {}) {
  const bt = useBloemT();
  const { user } = useAuth();

  const organizationsQuery = useQuery({
    queryKey: ["bloem-viewer-organizations", user?.id ?? null],
    queryFn: () =>
      nativeApi<ViewerOrganizationsResponse>("/organizations").then((res) =>
        Array.isArray(res?.organizations) ? res.organizations : [],
      ),
    enabled: Boolean(user),
    retry: false,
  });

  if (!user) return null;

  if (organizationsQuery.isLoading) {
    if (hideWhenEmpty) return null;
    return (
      <Card className={cn(className)}>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Building2 className="size-4" aria-hidden="true" />
            {bt("bloem.accountPlan.title")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <Skeleton className="h-10 w-full" />
        </CardContent>
      </Card>
    );
  }

  if (organizationsQuery.isError) {
    if (hideWhenEmpty) return null;
    return (
      <Card className={cn(className)}>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Building2 className="size-4" aria-hidden="true" />
            {bt("bloem.accountPlan.title")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-destructive text-sm" role="alert">
            {bt("bloem.accountPlan.loadFailed")}
          </p>
        </CardContent>
      </Card>
    );
  }

  const organizations = organizationsQuery.data ?? [];
  const activeOrg = organizations.find((org) => org.default) ?? organizations[0];

  if (!activeOrg) {
    if (hideWhenEmpty) return null;
    return (
      <Card className={cn(className)}>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Building2 className="size-4" aria-hidden="true" />
            {bt("bloem.accountPlan.title")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-muted-foreground text-sm">{bt("bloem.accountPlan.noOrganization")}</p>
        </CardContent>
      </Card>
    );
  }

  const isOrgAdmin =
    activeOrg.membership_role === "admin" ||
    organizations.some((org) => org.membership_role === "admin");
  const extraCount = organizations.length - 1;
  const permissions = Array.isArray(user.permissions) ? user.permissions : [];
  const canRequest = permissions.includes("request_content") || user.role === "admin";
  const hasDownloadFlag = typeof user.download_allowed === "boolean";

  return (
    <Card className={cn(className)}>
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            <Building2 className="size-4" aria-hidden="true" />
            {bt("bloem.accountPlan.title")}
          </CardTitle>
          {isOrgAdmin ? (
            <Button variant="outline" size="sm" className="min-h-11 sm:min-h-8" asChild>
              <Link to="/admin/organization">
                {bt("bloem.accountPlan.manageOrganization")}
                <ArrowRight className="ms-1.5 size-3.5" aria-hidden="true" />
              </Link>
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="min-w-0 text-sm font-semibold break-words">{activeOrg.name}</span>
          <span className="text-muted-foreground min-w-0 font-mono text-xs break-all">
            {activeOrg.slug}
          </span>
          <Badge variant="secondary">{bt("bloem.accountPlan.statusActive")}</Badge>
          <Badge variant="outline">
            {activeOrg.membership_role === "admin"
              ? bt("bloem.accountPlan.roleAdmin")
              : bt("bloem.accountPlan.roleMember")}
          </Badge>
          {extraCount > 0 ? (
            <span className="text-muted-foreground text-xs">
              {bt("bloem.accountPlan.moreOrganizations", { count: extraCount })}
            </span>
          ) : null}
        </div>
        {hasDownloadFlag || canRequest ? (
          <div className="flex flex-wrap gap-1.5">
            {hasDownloadFlag ? (
              <Badge variant="outline">
                {user.download_allowed
                  ? bt("bloem.accountPlan.downloadsAllowed")
                  : bt("bloem.accountPlan.downloadsDisabled")}
              </Badge>
            ) : null}
            {canRequest ? (
              <Badge variant="outline">{bt("bloem.accountPlan.requestsAllowed")}</Badge>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  );
}
