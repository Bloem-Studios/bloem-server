import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "react-router";
import { toast } from "sonner";
import { useBloemT, type BloemMessageKey } from "@/bloem/i18n";
import AdminRequests from "@/pages/AdminRequests";
export { REQUEST_SETTINGS_HREF } from "@/pages/AdminRequests";
import { useAdminContext } from "@/contexts/AdminContextProvider";
import { captureAdminRequestContext } from "@/api/adminV2Client";
import { captureSessionIdentity } from "@/api/client";
import { nativeApi } from "@/api/bloemClient";
import {
  bookRequestsApi,
  ebookRequestsApi,
  bookRequestStateLabel,
  bookRequestStateHint,
  type BookRequest,
  type BookRequestAction,
  type EbookRequestAction,
} from "@/api/bloemBookRequests";
import { v2, V2ProblemError } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { adminRequestCoverPath } from "@/api/bloemBookCatalog";
import { RequestMediaTabs } from "./RequestMediaTabs";
import { BookCover } from "./requests/BookCover";
import { BookRequestProgress } from "./BookRequestProgress";
import { AudiobookAcquisitionPanel } from "./AudiobookAcquisitionPanel";
import { EbookRequestIntegrationPanel } from "./EbookRequestIntegrationPanel";

export default function BloemAdminRequests() {
  const bt = useBloemT();
  const [params] = useSearchParams();
  const identity = captureSessionIdentity();
  const { active } = useAdminContext();
  const context = active ? captureAdminRequestContext(active.key) : null;
  const capabilities = useQuery({
    queryKey: ["bloem-capabilities", identity.serverOrigin, identity.authContextVersion],
    queryFn: () => nativeApi<{ feature_tokens: string[] }>("/capabilities"),
  });
  const audioSupported =
    capabilities.data?.feature_tokens.includes("audiobook_requests_v1") ?? false;
  const ebookSupported = capabilities.data?.feature_tokens.includes("ebook_requests_v1") ?? false;
  const ebook = params.get("kind") === "ebook";
  const audio = params.get("kind") === "audiobook";
  return (
    <>
      {(audioSupported || ebookSupported) && (
        <RequestMediaTabs audiobooks={audioSupported} ebooks={ebookSupported} />
      )}
      {ebook && !ebookSupported ? (
        <section className="space-y-4 py-6">
          <h1 className="text-3xl font-semibold">{bt("bloem.requests.ebook.title")}</h1>
          <p role={capabilities.isError ? "alert" : "status"}>
            {capabilities.isPending
              ? bt("bloem.requests.ebook.checkingAvailability")
              : capabilities.isError
                ? bt("bloem.requests.ebook.availabilityCheckFailed")
                : bt("bloem.requests.ebook.unavailableOnServer")}
          </p>
        </section>
      ) : (ebook && ebookSupported) || (audio && audioSupported) ? (
        <BookQueue
          ebook={ebook}
          key={JSON.stringify([
            ebook,
            context?.key,
            context?.generation,
            identity.serverOrigin,
            identity.authContextVersion,
          ])}
        />
      ) : (
        <AdminRequests />
      )}
    </>
  );
}
type AdminQueueFilter =
  | "all"
  | "attention"
  | "pending"
  | "active"
  | "awaiting_library"
  | "ready"
  | "closed";

const adminQueueFilters: [AdminQueueFilter, BloemMessageKey][] = [
  ["all", "bloem.admin.bookRequests.queue.filter.all"],
  ["attention", "bloem.admin.bookRequests.queue.filter.attention"],
  ["pending", "bloem.admin.bookRequests.queue.filter.pending"],
  ["active", "bloem.admin.bookRequests.queue.filter.active"],
  ["awaiting_library", "bloem.admin.bookRequests.queue.filter.awaitingLibrary"],
  ["ready", "bloem.admin.bookRequests.queue.filter.ready"],
  ["closed", "bloem.admin.bookRequests.queue.filter.closed"],
];

function matchesAdminQueueFilter(
  row: BookRequest,
  filter: AdminQueueFilter,
  query: string,
): boolean {
  const closed = row.outcome === "declined" || row.outcome === "cancelled";
  const ready = !closed && row.status === "completed";
  const pending = !closed && row.status === "pending";
  const attention =
    !closed &&
    row.status === "approved" &&
    (row.fulfilment === "failed" || row.fulfilment === "review");
  const awaitingLibrary =
    !closed && row.status === "approved" && row.fulfilment === "awaiting_library";
  const active = !closed && row.status === "approved" && !attention && !awaitingLibrary;
  if (filter === "attention" && !attention) return false;
  if (filter === "pending" && !pending) return false;
  if (filter === "active" && !active) return false;
  if (filter === "awaiting_library" && !awaitingLibrary) return false;
  if (filter === "ready" && !ready) return false;
  if (filter === "closed" && !closed) return false;
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return (
    row.title.toLowerCase().includes(q) ||
    row.author.toLowerCase().includes(q) ||
    (row.isbn?.toLowerCase().includes(q) ?? false) ||
    (row.asin?.toLowerCase().includes(q) ?? false) ||
    String(row.requested_by_user_id).includes(q) ||
    row.requested_by_profile_id.toLowerCase().includes(q)
  );
}

function hasInFlightRequests(rows: readonly BookRequest[] | undefined): boolean {
  return (
    rows?.some(
      (row) =>
        row.outcome === "active" &&
        (row.status === "pending" || (row.status === "approved" && row.fulfilment !== "failed")),
    ) ?? false
  );
}

function BookQueue({ ebook }: { ebook: boolean }) {
  const bt = useBloemT();
  const api = ebook ? ebookRequestsApi : bookRequestsApi;
  const cache = ebook ? "bloem-admin-ebook-requests" : "bloem-admin-book-requests";
  const { active, switching } = useAdminContext();
  const identity = captureSessionIdentity();
  const context = active ? captureAdminRequestContext(active.key) : null;
  const qc = useQueryClient();
  const [offset, setOffset] = useState(0);
  const [reason, setReason] = useState<Record<string, string>>({});
  const [openDiagnostics, setOpenDiagnostics] = useState<Record<string, boolean>>({});
  const [filter, setFilter] = useState<AdminQueueFilter>("all");
  const [search, setSearch] = useState("");
  const [batchAction, setBatchAction] = useState<{
    kind: "approve" | "retry";
    done: number;
    total: number;
  } | null>(null);
  const reconcile = useMutation({
    retry: false,
    mutationFn: () =>
      v2("POST /api/v2/admin/tasks/{key}/run", {
        path: { key: "bloem_reconcile_book_requests" },
        retryAuthentication: false,
      }),
    onSuccess: () => {
      toast.success(bt("bloem.admin.bookRequests.queue.reconcileStarted"));
      void qc.invalidateQueries({ queryKey: [cache] });
    },
    onError: (err) => {
      if (err instanceof V2ProblemError && err.status === 409) {
        toast.info(bt("bloem.admin.bookRequests.queue.reconcileAlreadyRunning"));
        return;
      }
      toast.error(bt("bloem.admin.bookRequests.queue.reconcileFailed"));
    },
  });
  const list = useQuery({
    queryKey: [
      cache,
      active?.key,
      context?.generation,
      identity.serverOrigin,
      identity.authContextVersion,
      offset,
    ],
    queryFn: () => api.adminList(context, offset),
    enabled: active?.scope === "organization" && !switching && !!context,
    refetchInterval: (query) => (hasInFlightRequests(query.state.data?.requests) ? 15_000 : false),
  });
  const action = useMutation({
    mutationFn: ({
      row,
      kind,
    }: {
      row: BookRequest;
      kind: BookRequestAction | EbookRequestAction;
    }) => {
      if (ebook && kind !== "fulfil" && kind !== "cancel") {
        return ebookRequestsApi.adminAction(row, kind, reason[row.id] ?? "", context);
      }
      if (!ebook && kind !== "retry") {
        return bookRequestsApi.adminAction(row, kind, reason[row.id] ?? "", context);
      }
      throw new Error(bt("bloem.admin.requests.actionUnavailable"));
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: [cache] });
      toast.success(bt("bloem.admin.requests.updated"));
    },
    onError: (err) => {
      toast.error(err.message);
      void qc.invalidateQueries({ queryKey: [cache] });
    },
  });
  const loadedRequests = list.data?.requests ?? [];
  const hasInFlight = hasInFlightRequests(loadedRequests);
  const filteredRequests = loadedRequests.filter((row) =>
    matchesAdminQueueFilter(row, filter, search),
  );
  const pendingApprovable = loadedRequests.filter(
    (row) => row.outcome === "active" && row.status === "pending",
  );
  const failedRetryable = ebook
    ? loadedRequests.filter(
        (row) =>
          row.outcome === "active" && row.status === "approved" && row.fulfilment === "failed",
      )
    : [];
  const runBatch = async (kind: "approve" | "retry", rows: BookRequest[]) => {
    if (batchAction || rows.length === 0) return;
    setBatchAction({ kind, done: 0, total: rows.length });
    let completed = 0;
    try {
      for (const row of rows) {
        if (ebook) {
          await ebookRequestsApi.adminAction(row, kind, reason[row.id] ?? "", context);
        } else if (kind === "approve") {
          await bookRequestsApi.adminAction(row, "approve", reason[row.id] ?? "", context);
        }
        completed += 1;
        setBatchAction({ kind, done: completed, total: rows.length });
      }
      toast.success(
        bt(
          kind === "approve"
            ? "bloem.admin.bookRequests.queue.approvedBatchToast"
            : "bloem.admin.bookRequests.queue.retriedBatchToast",
          { count: completed },
        ),
      );
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : bt("bloem.admin.requests.actionUnavailable"),
      );
    } finally {
      setBatchAction(null);
      void qc.invalidateQueries({ queryKey: [cache] });
    }
  };
  return (
    <section className="space-y-6 py-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-2">
          <h1 className="text-3xl font-semibold">
            {bt(ebook ? "bloem.requests.ebook.title" : "bloem.requests.audiobook.title")}
          </h1>
          <p className="text-muted-foreground text-sm">
            {active
              ? bt(
                  ebook
                    ? "bloem.admin.requests.ebook.intro"
                    : "bloem.admin.requests.audiobook.intro",
                  {
                    organization: active.name,
                  },
                )
              : bt(
                  ebook
                    ? "bloem.admin.requests.ebook.introNoOrganization"
                    : "bloem.admin.requests.audiobook.introNoOrganization",
                )}
          </p>
        </div>
        {active?.authority === "platform_admin" && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-8"
            disabled={reconcile.isPending || switching}
            onClick={() => reconcile.mutate()}
          >
            {reconcile.isPending
              ? bt("bloem.admin.bookRequests.queue.reconciling")
              : bt("bloem.admin.bookRequests.queue.reconcileNow")}
          </Button>
        )}
      </header>
      {ebook && active?.authority === "platform_admin" && <EbookRequestIntegrationPanel />}
      {active?.scope !== "organization" ? (
        <p role="status">
          {bt(
            ebook
              ? "bloem.admin.requests.ebook.selectOrganization"
              : "bloem.admin.requests.audiobook.selectOrganization",
          )}
        </p>
      ) : (
        <>
          {!ebook && <AudiobookAcquisitionPanel />}
          {ebook && (
            <p className="text-muted-foreground text-sm">
              {bt("bloem.admin.requests.ebook.providerNote")}
            </p>
          )}
          {list.isLoading && <p role="status">{bt("bloem.requests.loading")}</p>}
          {list.isError && <p role="alert">{list.error.message}</p>}
          {list.data?.requests.length === 0 && (
            <p className="text-muted-foreground">
              {bt(
                ebook ? "bloem.admin.requests.ebook.empty" : "bloem.admin.requests.audiobook.empty",
              )}
            </p>
          )}
          {loadedRequests.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <div
                  role="group"
                  aria-label={bt("bloem.admin.bookRequests.queue.filter.label")}
                  className="flex flex-wrap gap-1.5"
                >
                  {adminQueueFilters.map(([kind, labelKey]) => (
                    <Button
                      key={kind}
                      type="button"
                      size="sm"
                      className="min-h-11 sm:min-h-8"
                      variant={filter === kind ? "default" : "outline"}
                      aria-pressed={filter === kind}
                      onClick={() => setFilter(kind)}
                    >
                      {bt(labelKey)}
                    </Button>
                  ))}
                </div>
                {hasInFlight && (
                  <span
                    role="status"
                    className="text-muted-foreground inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium"
                  >
                    <span
                      aria-hidden="true"
                      className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500"
                    />
                    {bt("bloem.admin.bookRequests.queue.autoRefreshing")}
                  </span>
                )}
              </div>
              <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
                {pendingApprovable.length > 1 && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="min-h-11 sm:min-h-8"
                    disabled={batchAction !== null || action.isPending || switching}
                    onClick={() => void runBatch("approve", pendingApprovable)}
                  >
                    {batchAction?.kind === "approve"
                      ? bt("bloem.admin.bookRequests.queue.approvingBatch", {
                          done: batchAction.done,
                          total: batchAction.total,
                        })
                      : bt("bloem.admin.bookRequests.queue.approveAllPending", {
                          count: pendingApprovable.length,
                        })}
                  </Button>
                )}
                {failedRetryable.length > 1 && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="min-h-11 sm:min-h-8"
                    disabled={batchAction !== null || action.isPending || switching}
                    onClick={() => void runBatch("retry", failedRetryable)}
                  >
                    {batchAction?.kind === "retry"
                      ? bt("bloem.admin.bookRequests.queue.retryingBatch", {
                          done: batchAction.done,
                          total: batchAction.total,
                        })
                      : bt("bloem.admin.bookRequests.queue.retryAllFailed", {
                          count: failedRetryable.length,
                        })}
                  </Button>
                )}
                <Input
                  type="search"
                  className="h-11 w-full sm:h-9 sm:max-w-xs md:text-sm"
                  value={search}
                  aria-label={bt("bloem.admin.bookRequests.queue.searchPlaceholder")}
                  placeholder={bt("bloem.admin.bookRequests.queue.searchPlaceholder")}
                  onChange={(event) => setSearch(event.target.value)}
                />
              </div>
            </div>
          )}
          {loadedRequests.length > 0 && filteredRequests.length === 0 && (
            <p className="text-muted-foreground text-sm">
              {bt("bloem.admin.bookRequests.queue.filter.noMatches")}
            </p>
          )}
          <ul className="divide-y rounded-xl border">
            {filteredRequests.map((row) => {
              const hint = bookRequestStateHint(row, bt);
              const stageSummary = [
                row.status,
                row.outcome,
                row.fulfilment || "-",
                `r${row.revision}`,
              ].join(" / ");
              return (
                <li key={row.id} className="space-y-3 p-4">
                  <div className="flex flex-wrap justify-between gap-2">
                    <div className="flex min-w-0 gap-3">
                      {row.has_cover && (
                        <BookCover
                          square={!ebook}
                          className="w-12"
                          source={{
                            kind: "admin",
                            path: adminRequestCoverPath(ebook, row.id),
                            context,
                          }}
                        />
                      )}
                      <div className="min-w-0">
                        <p className="font-medium">{row.title}</p>
                        <p className="text-muted-foreground text-sm">{row.author}</p>
                      </div>
                    </div>
                    <div className="sm:text-end">
                      <p className="text-sm">{bookRequestStateLabel(row, bt)}</p>
                      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
                    </div>
                  </div>
                  <BookRequestProgress row={row} />
                  <p className="text-muted-foreground text-xs">
                    {bt("bloem.admin.requests.requester", {
                      // The account id is an identifier: Latin digits in every language.
                      account: String(row.requested_by_user_id),
                      profile: row.requested_by_profile_id,
                      identifiers:
                        row.isbn && row.asin
                          ? "both"
                          : row.isbn
                            ? "isbn"
                            : row.asin
                              ? "asin"
                              : "none",
                      isbn: row.isbn ?? "",
                      asin: row.asin ?? "",
                    })}
                  </p>
                  {row.note && <p className="text-sm">{row.note}</p>}
                  {row.outcome_reason && (
                    <p className="text-muted-foreground text-sm">{row.outcome_reason}</p>
                  )}
                  <div className="space-y-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="min-h-11 sm:min-h-8"
                      aria-expanded={Boolean(openDiagnostics[row.id])}
                      onClick={() =>
                        setOpenDiagnostics((current) => ({
                          ...current,
                          [row.id]: !current[row.id],
                        }))
                      }
                    >
                      {bt("bloem.admin.bookRequests.queue.diagnostics")}
                    </Button>
                    {openDiagnostics[row.id] && (
                      <div className="bg-muted/30 space-y-2 rounded-lg border px-3 py-2 text-xs">
                        <dl className="grid gap-x-4 gap-y-1 sm:grid-cols-2">
                          <div>
                            <dt className="text-muted-foreground">
                              {bt("bloem.admin.bookRequests.queue.diagnosticsId")}
                            </dt>
                            <dd className="font-mono break-all">{row.id}</dd>
                          </div>
                          <div>
                            <dt className="text-muted-foreground">
                              {bt("bloem.admin.bookRequests.queue.diagnosticsStage")}
                            </dt>
                            <dd className="font-mono">{stageSummary}</dd>
                          </div>
                          <div>
                            <dt className="text-muted-foreground">
                              {bt("bloem.admin.bookRequests.queue.diagnosticsCreated")}
                            </dt>
                            <dd className="font-mono">{row.created_at}</dd>
                          </div>
                          <div>
                            <dt className="text-muted-foreground">
                              {bt("bloem.admin.bookRequests.queue.diagnosticsUpdated")}
                            </dt>
                            <dd className="font-mono">{row.updated_at}</dd>
                          </div>
                          {row.library_content_id && (
                            <div>
                              <dt className="text-muted-foreground">
                                {bt("bloem.admin.bookRequests.queue.diagnosticsLibraryItem")}
                              </dt>
                              <dd className="font-mono break-all">{row.library_content_id}</dd>
                            </div>
                          )}
                        </dl>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="min-h-11 sm:min-h-8"
                          onClick={() => {
                            const summary = JSON.stringify(
                              {
                                id: row.id,
                                media_type: row.media_type,
                                status: row.status,
                                outcome: row.outcome,
                                fulfilment: row.fulfilment,
                                revision: row.revision,
                                isbn: row.isbn ?? null,
                                asin: row.asin ?? null,
                                library_content_id: row.library_content_id ?? null,
                                outcome_reason: row.outcome_reason ?? null,
                                created_at: row.created_at,
                                updated_at: row.updated_at,
                              },
                              null,
                              2,
                            );
                            void navigator.clipboard
                              ?.writeText(summary)
                              .then(() =>
                                toast.success(
                                  bt("bloem.admin.bookRequests.queue.diagnosticsCopied"),
                                ),
                              )
                              .catch(() =>
                                toast.error(
                                  bt("bloem.admin.bookRequests.queue.diagnosticsCopyFailed"),
                                ),
                              );
                          }}
                        >
                          {bt("bloem.admin.bookRequests.queue.diagnosticsCopy")}
                        </Button>
                      </div>
                    )}
                  </div>
                  {row.outcome === "active" &&
                    row.status !== "completed" &&
                    (!ebook || row.status === "pending" || row.fulfilment === "failed") && (
                      <>
                        <label className="block space-y-1 text-sm">
                          {bt("bloem.admin.requests.reasonOptional")}
                          <Input
                            maxLength={2000}
                            value={reason[row.id] ?? ""}
                            onChange={(event) =>
                              setReason({ ...reason, [row.id]: event.target.value })
                            }
                          />
                        </label>
                        <div className="flex flex-wrap gap-2">
                          {row.status === "pending" && (
                            <>
                              <Button
                                size="sm"
                                className="min-h-11 sm:min-h-8"
                                disabled={action.isPending || switching}
                                onClick={() => action.mutate({ row, kind: "approve" })}
                              >
                                {bt("bloem.admin.requests.approve")}
                              </Button>
                              <Button
                                size="sm"
                                variant="outline"
                                className="min-h-11 sm:min-h-8"
                                disabled={action.isPending || switching}
                                onClick={() => action.mutate({ row, kind: "decline" })}
                              >
                                {bt("bloem.admin.requests.decline")}
                              </Button>
                            </>
                          )}
                          {!ebook && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="min-h-11 sm:min-h-8"
                              disabled={action.isPending || switching}
                              onClick={() => action.mutate({ row, kind: "fulfil" })}
                            >
                              {bt("bloem.admin.requests.markFulfilled")}
                            </Button>
                          )}
                          {ebook && row.status === "approved" && row.fulfilment === "failed" && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="min-h-11 sm:min-h-8"
                              disabled={action.isPending || switching}
                              onClick={() => action.mutate({ row, kind: "retry" })}
                            >
                              {bt("bloem.admin.requests.retryFulfilment")}
                            </Button>
                          )}
                        </div>
                      </>
                    )}
                </li>
              );
            })}
          </ul>
          <div className="flex gap-2">
            <Button
              variant="outline"
              disabled={offset === 0 || list.isFetching}
              onClick={() => setOffset(Math.max(0, offset - 100))}
            >
              {bt("bloem.requests.previousPage")}
            </Button>
            <Button
              variant="outline"
              disabled={list.data?.requests.length !== 100 || list.isFetching}
              onClick={() => setOffset(offset + 100)}
            >
              {bt("bloem.requests.nextPage")}
            </Button>
          </div>
        </>
      )}
    </section>
  );
}
