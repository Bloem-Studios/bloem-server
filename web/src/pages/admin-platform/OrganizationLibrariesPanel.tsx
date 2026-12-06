import { useCallback, useMemo, useState } from "react";
import { Library } from "lucide-react";
import { useBloemT } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  useGrantPlatformOrganizationLibrary,
  usePlatformOrganizationLibraries,
  useRevokePlatformOrganizationLibrary,
  type PlatformOrganizationLibrary,
} from "@/hooks/queries/admin/organizations";
import { useMediaQuery } from "@/hooks/useMediaQuery";

/** Platform-admin panel to grant or revoke platform-owned libraries for an organization. */
export function OrganizationLibrariesPanel({ organizationID }: { organizationID: string }) {
  const bt = useBloemT();
  const isDesktop = useMediaQuery("(min-width: 48rem)", true);
  const libraries = usePlatformOrganizationLibraries(organizationID);
  const grant = useGrantPlatformOrganizationLibrary(organizationID);
  const revoke = useRevokePlatformOrganizationLibrary(organizationID);
  const [search, setSearch] = useState("");
  const [pendingFolderId, setPendingFolderId] = useState<number | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const allLibraries = useMemo(() => libraries.data ?? [], [libraries.data]);
  const grantedCount = useMemo(
    () => allLibraries.filter((item) => item.granted).length,
    [allLibraries],
  );

  const filteredLibraries = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) return allLibraries;
    return allLibraries.filter(
      (item) => item.name.toLowerCase().includes(query) || item.type.toLowerCase().includes(query),
    );
  }, [allLibraries, search]);

  const handleToggle = useCallback(
    async (item: PlatformOrganizationLibrary) => {
      setActionError(null);
      setPendingFolderId(item.folder_id);
      try {
        if (item.granted) {
          await revoke.mutateAsync(item.folder_id);
        } else {
          await grant.mutateAsync(item.folder_id);
        }
      } catch (cause: unknown) {
        setActionError(
          cause instanceof Error
            ? cause.message
            : bt("bloem.admin.platformOrganizations.libraries.updateFailed"),
        );
      } finally {
        setPendingFolderId((current) => (current === item.folder_id ? null : current));
      }
    },
    [bt, grant, revoke],
  );

  return (
    <Card>
      <CardHeader className="border-b">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <CardTitle className="flex items-center gap-2">
              <Library className="size-4" aria-hidden="true" />
              {bt("bloem.admin.platformOrganizations.libraries.title")}
            </CardTitle>
            <CardDescription>
              {bt("bloem.admin.platformOrganizations.libraries.description")}
            </CardDescription>
          </div>
          {!libraries.isLoading && !libraries.isError && allLibraries.length > 0 ? (
            <Badge variant="secondary">
              {bt("bloem.admin.platformOrganizations.libraries.countSummary", {
                granted: grantedCount,
                total: allLibraries.length,
              })}
            </Badge>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="space-y-4 pt-4">
        {libraries.isLoading ? (
          <div className="space-y-2" role="status">
            <Skeleton className="h-9 w-64" />
            <Skeleton className="h-24 w-full" />
          </div>
        ) : libraries.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {libraries.error?.message ||
              bt("bloem.admin.platformOrganizations.libraries.loadFailed")}
          </p>
        ) : allLibraries.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {bt("bloem.admin.platformOrganizations.libraries.empty")}
          </p>
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <Input
                type="search"
                className="h-11 w-full sm:h-8 sm:max-w-xs md:text-sm"
                value={search}
                aria-label={bt("bloem.admin.platformOrganizations.libraries.searchLabel")}
                placeholder={bt("bloem.admin.platformOrganizations.libraries.searchPlaceholder")}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>

            {actionError ? (
              <p className="text-destructive text-sm" role="alert">
                {actionError}
              </p>
            ) : null}

            {filteredLibraries.length === 0 ? (
              <p className="text-muted-foreground text-sm">
                {bt("bloem.admin.platformOrganizations.libraries.noMatches")}
              </p>
            ) : isDesktop ? (
              <div className="hidden overflow-x-auto md:block">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>
                        {bt("bloem.admin.platformOrganizations.libraries.libraryColumn")}
                      </TableHead>
                      <TableHead>
                        {bt("bloem.admin.platformOrganizations.libraries.typeColumn")}
                      </TableHead>
                      <TableHead>
                        {bt("bloem.admin.platformOrganizations.libraries.statusColumn")}
                      </TableHead>
                      <TableHead>
                        <span className="sr-only">
                          {bt("bloem.admin.platformOrganizations.libraries.actionColumn")}
                        </span>
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredLibraries.map((item) => {
                      const isRowPending = pendingFolderId === item.folder_id;
                      return (
                        <TableRow key={item.folder_id}>
                          <TableCell className="font-medium">{item.name}</TableCell>
                          <TableCell>
                            <Badge variant="outline">
                              {bt("bloem.admin.platformOrganizations.libraries.typeLabel", {
                                type: item.type.toLowerCase(),
                              })}
                            </Badge>
                          </TableCell>
                          <TableCell>
                            <Badge variant={item.granted ? "secondary" : "outline"}>
                              {item.granted
                                ? bt("bloem.admin.platformOrganizations.libraries.granted")
                                : bt("bloem.admin.platformOrganizations.libraries.notGranted")}
                            </Badge>
                          </TableCell>
                          <TableCell className="text-end">
                            <Button
                              type="button"
                              size="sm"
                              className="min-h-11 sm:min-h-8"
                              variant={item.granted ? "outline" : "default"}
                              disabled={pendingFolderId !== null}
                              aria-label={
                                item.granted
                                  ? bt(
                                      "bloem.admin.platformOrganizations.libraries.revokeAriaLabel",
                                      {
                                        name: item.name,
                                      },
                                    )
                                  : bt(
                                      "bloem.admin.platformOrganizations.libraries.grantAriaLabel",
                                      {
                                        name: item.name,
                                      },
                                    )
                              }
                              onClick={() => void handleToggle(item)}
                            >
                              {isRowPending
                                ? item.granted
                                  ? bt("bloem.admin.platformOrganizations.libraries.revoking")
                                  : bt("bloem.admin.platformOrganizations.libraries.granting")
                                : item.granted
                                  ? bt("bloem.admin.platformOrganizations.libraries.revoke")
                                  : bt("bloem.admin.platformOrganizations.libraries.grant")}
                            </Button>
                          </TableCell>
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </div>
            ) : (
              <ul
                className="space-y-3 md:hidden"
                aria-label={bt("bloem.admin.platformOrganizations.libraries.title")}
              >
                {filteredLibraries.map((item) => {
                  const isRowPending = pendingFolderId === item.folder_id;
                  return (
                    <li
                      key={item.folder_id}
                      className="border-border space-y-3 rounded-xl border p-4"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <div className="font-medium break-words">{item.name}</div>
                          <div className="mt-1.5 flex flex-wrap gap-1.5">
                            <Badge variant="outline">
                              {bt("bloem.admin.platformOrganizations.libraries.typeLabel", {
                                type: item.type.toLowerCase(),
                              })}
                            </Badge>
                            <Badge variant={item.granted ? "secondary" : "outline"}>
                              {item.granted
                                ? bt("bloem.admin.platformOrganizations.libraries.granted")
                                : bt("bloem.admin.platformOrganizations.libraries.notGranted")}
                            </Badge>
                          </div>
                        </div>
                      </div>
                      <div className="flex justify-end">
                        <Button
                          type="button"
                          size="sm"
                          className="min-h-11 w-full sm:min-h-8 sm:w-auto"
                          variant={item.granted ? "outline" : "default"}
                          disabled={pendingFolderId !== null}
                          aria-label={
                            item.granted
                              ? bt("bloem.admin.platformOrganizations.libraries.revokeAriaLabel", {
                                  name: item.name,
                                })
                              : bt("bloem.admin.platformOrganizations.libraries.grantAriaLabel", {
                                  name: item.name,
                                })
                          }
                          onClick={() => void handleToggle(item)}
                        >
                          {isRowPending
                            ? item.granted
                              ? bt("bloem.admin.platformOrganizations.libraries.revoking")
                              : bt("bloem.admin.platformOrganizations.libraries.granting")
                            : item.granted
                              ? bt("bloem.admin.platformOrganizations.libraries.revoke")
                              : bt("bloem.admin.platformOrganizations.libraries.grant")}
                        </Button>
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
