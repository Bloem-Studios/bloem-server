import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import { toast } from "sonner";
import { useBloemT, type BloemMessageKey } from "@/bloem/i18n";
import Requests from "@/pages/Requests";
import { useAuth } from "@/hooks/useAuth";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { captureProfileRequestContext, captureSessionIdentity } from "@/api/client";
import { nativeApi } from "@/api/bloemClient";
import {
  bookRequestsApi,
  downloadEbookExport,
  ebookRequestsApi,
  bookRequestStateLabel,
  bookRequestStateHint,
  type BookRequest,
  type BookRequestInput,
} from "@/api/bloemBookRequests";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { randomUUID } from "@/lib/uuid";
import { RequestMediaTabs } from "./RequestMediaTabs";
import { BookRequestProgress } from "./BookRequestProgress";
import { AccountPlanSummaryCard } from "./AccountPlanSummaryCard";
import { BOOK_CATALOG_FEATURE, requestCoverUrl } from "@/api/bloemBookCatalog";
import { BookCatalogSearch } from "./requests/BookCatalogSearch";
import { BookCover } from "./requests/BookCover";

export default function BloemRequests() {
  const bt = useBloemT();
  const [params] = useSearchParams();
  const { user, profile } = useAuth();
  const identity = captureSessionIdentity();
  const context = captureProfileRequestContext();
  const capabilities = useQuery({
    queryKey: ["bloem-capabilities", identity.serverOrigin, identity.authContextVersion],
    queryFn: () => nativeApi<{ feature_tokens: string[] }>("/capabilities"),
  });
  const audioSupported =
    capabilities.data?.feature_tokens.includes("audiobook_requests_v1") ?? false;
  const ebookSupported = capabilities.data?.feature_tokens.includes("ebook_requests_v1") ?? false;
  const catalogSupported =
    capabilities.data?.feature_tokens.includes(BOOK_CATALOG_FEATURE) ?? false;
  const ebook = params.get("kind") === "ebook";
  const audio = params.get("kind") === "audiobook";
  return (
    <>
      <AccountPlanSummaryCard hideWhenEmpty className="mx-4 mt-4 sm:mx-6" />
      {(audioSupported || ebookSupported) && (
        <RequestMediaTabs audiobooks={audioSupported} ebooks={ebookSupported} />
      )}
      {ebook && !ebookSupported ? (
        <section className="mx-auto max-w-4xl space-y-4 px-4 py-6 sm:px-6">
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
        <BookRequests
          ebook={ebook}
          otherSupported={ebook ? audioSupported : ebookSupported}
          catalogSupported={catalogSupported}
          key={JSON.stringify([
            ebook,
            user?.id,
            profile?.id,
            context?.serverOrigin,
            context?.authContextVersion,
            context?.profileId,
            context?.profileTokenGeneration,
          ])}
        />
      ) : (
        <Requests />
      )}
    </>
  );
}

const emptyInput: BookRequestInput = { title: "", author: "", isbn: "", asin: "", note: "" };
type UserRequestFilter = "all" | "active" | "ready" | "failed";
const userRequestFilters: [UserRequestFilter, BloemMessageKey][] = [
  ["all", "bloem.requests.filter.all"],
  ["active", "bloem.requests.filter.active"],
  ["ready", "bloem.requests.filter.ready"],
  ["failed", "bloem.requests.filter.failed"],
];

function matchesUserFilter(row: BookRequest, filter: UserRequestFilter, query: string): boolean {
  const isReady =
    row.status === "completed" &&
    row.outcome === "active" &&
    (row.media_type !== "book" || (row.fulfilment === "library" && !!row.library_content_id));
  const isFailed =
    row.outcome === "declined" ||
    row.outcome === "cancelled" ||
    (row.outcome === "active" && row.status === "approved" && row.fulfilment === "failed");
  if (filter === "ready" && !isReady) return false;
  if (filter === "failed" && !isFailed) return false;
  if (filter === "active" && (isReady || isFailed)) return false;
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return (
    row.title.toLowerCase().includes(q) ||
    row.author.toLowerCase().includes(q) ||
    (row.isbn?.toLowerCase().includes(q) ?? false) ||
    (row.asin?.toLowerCase().includes(q) ?? false)
  );
}

function canEditAndResubmit(row: BookRequest): boolean {
  return (
    row.outcome === "declined" ||
    row.outcome === "cancelled" ||
    (row.outcome === "active" && row.status === "approved" && row.fulfilment === "failed")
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

function BookRequests({
  ebook,
  otherSupported,
  catalogSupported,
}: {
  ebook: boolean;
  otherSupported: boolean;
  catalogSupported: boolean;
}) {
  const bt = useBloemT();
  const api = ebook ? ebookRequestsApi : bookRequestsApi;
  const cache = ebook ? "bloem-ebook-requests" : "bloem-book-requests";
  const title = bt(ebook ? "bloem.requests.ebook.title" : "bloem.requests.audiobook.title");
  useDocumentTitle(title);
  const { user, profile } = useAuth();
  const qc = useQueryClient();
  const context = captureProfileRequestContext();
  const scope = [
    cache,
    user?.id,
    profile?.id,
    context?.authContextVersion,
    context?.serverOrigin,
    context?.profileTokenGeneration,
  ] as const;
  const capability = useQuery({
    queryKey: [...scope, "capability"],
    queryFn: () => api.capability(context),
    enabled: !!context,
  });
  const [offset, setOffset] = useState(0);
  const mine = useQuery({
    queryKey: [...scope, "mine", offset],
    queryFn: () => api.mine(context, offset),
    enabled: !!context,
    refetchInterval: (query) => (hasInFlightRequests(query.state.data?.requests) ? 15_000 : false),
  });
  const [input, setInput] = useState<BookRequestInput>(emptyInput);
  const [alsoOther, setAlsoOther] = useState(false);
  const [filter, setFilter] = useState<UserRequestFilter>("all");
  const [search, setSearch] = useState("");
  const [downloadingId, setDownloadingId] = useState<string | null>(null);
  const titleInputRef = useRef<HTMLInputElement | null>(null);
  // With the catalog on, the manual form sits behind "Can't find it?".
  const [manualOpen, setManualOpen] = useState(false);
  const [manualNotice, setManualNotice] = useState(false);
  const [focusTitle, setFocusTitle] = useState(false);
  const key = useRef<{ input: string; key: string; companionKey: string } | null>(null);
  const canRequestCompanion = otherSupported && (ebook || input.isbn.trim().length > 0);
  const create = useMutation({
    mutationFn: async () => {
      const encoded = JSON.stringify({ input, alsoOther: alsoOther && canRequestCompanion });
      if (key.current?.input !== encoded) {
        key.current = { input: encoded, key: randomUUID(), companionKey: randomUUID() };
      }
      const primary = ebook
        ? await ebookRequestsApi.create(
            { title: input.title, author: input.author, isbn: input.isbn, note: input.note },
            key.current.key,
            context,
          )
        : await bookRequestsApi.create(input, key.current.key, context);
      if (alsoOther && canRequestCompanion) {
        try {
          if (ebook) {
            await bookRequestsApi.create(
              {
                title: input.title,
                author: input.author,
                isbn: input.isbn,
                asin: "",
                note: input.note,
              },
              key.current.companionKey,
              context,
            );
          } else {
            await ebookRequestsApi.create(
              { title: input.title, author: input.author, isbn: input.isbn, note: input.note },
              key.current.companionKey,
              context,
            );
          }
          return { primary, companion: "ok" as const };
        } catch (err) {
          return {
            primary,
            companion: "error" as const,
            companionError: err instanceof Error ? err.message : String(err),
          };
        }
      }
      return { primary, companion: "none" as const };
    },
    onSuccess: (result) => {
      setInput(emptyInput);
      setAlsoOther(false);
      key.current = null;
      if (result.companion === "ok") {
        toast.success(bt("bloem.requests.bothRequested"));
        void qc.invalidateQueries({ queryKey: ["bloem-ebook-requests"] });
        void qc.invalidateQueries({ queryKey: ["bloem-book-requests"] });
      } else if (result.companion === "error") {
        toast.warning(
          bt("bloem.requests.alsoRequestFailed", { error: result.companionError ?? "" }),
        );
        void qc.invalidateQueries({ queryKey: [cache] });
      } else {
        toast.success(
          bt(ebook ? "bloem.requests.ebook.requested" : "bloem.requests.audiobook.requested"),
        );
        void qc.invalidateQueries({ queryKey: [cache] });
      }
    },
    onError: (err) => toast.error(err.message),
  });
  const cancel = useMutation({
    mutationFn: (row: BookRequest) => api.cancel(row, context),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: [cache] });
    },
    onError: (err) => {
      toast.error(err.message);
      void qc.invalidateQueries({ queryKey: [cache] });
    },
  });
  const policy = capability.data;
  const filingEnabled = policy?.available && policy.enabled && policy.can_request;
  const canRequest = filingEnabled && (policy.unlimited || policy.remaining > 0);
  const policyLine = policy && filingEnabled && (
    <p className="text-muted-foreground text-sm sm:col-span-2">
      {policy.unlimited
        ? bt("bloem.requests.policy.unlimited", {
            approval: policy.auto_approve ? "automatic" : "review",
          })
        : bt("bloem.requests.policy.limited", {
            remaining: policy.remaining,
            limit: policy.limit,
            days: policy.window_days,
            approval: policy.auto_approve ? "automatic" : "review",
          })}
    </p>
  );
  const loadedRequests = mine.data?.requests ?? [];
  const hasInFlight = hasInFlightRequests(loadedRequests);
  const filteredRequests = loadedRequests.filter((row) => matchesUserFilter(row, filter, search));
  const catalogOn = catalogSupported && !!filingEnabled;
  const showForm = !!filingEnabled && (!catalogOn || manualOpen);
  useEffect(() => {
    if (!focusTitle || !titleInputRef.current) return;
    titleInputRef.current.focus();
    titleInputRef.current.scrollIntoView?.({ behavior: "smooth", block: "center" });
    setFocusTitle(false);
  }, [focusTitle, showForm]);
  const openManual = (prefill?: { title: string; author: string }) => {
    if (prefill) {
      setInput({ ...emptyInput, title: prefill.title, author: prefill.author });
      key.current = null;
    }
    setManualNotice(!!prefill);
    setManualOpen(true);
    setFocusTitle(true);
  };
  const handleEditAndResubmit = (row: BookRequest) => {
    setInput({
      title: row.title,
      author: row.author,
      isbn: row.isbn ?? "",
      asin: ebook ? "" : (row.asin ?? ""),
      note: row.note ?? "",
    });
    key.current = null;
    setManualNotice(false);
    setManualOpen(true);
    setFocusTitle(true);
  };
  const handleCopyOpdsUrl = async () => {
    const url = `${window.location.origin}/api/bloem/v2/opds`;
    try {
      await navigator.clipboard.writeText(url);
      toast.success(bt("bloem.requests.ebook.opdsCopied"));
    } catch {
      toast.error(bt("bloem.requests.ebook.opdsCopyFailed"));
    }
  };
  const handleDownloadCopy = async (row: BookRequest) => {
    if (!row.library_content_id || downloadingId) return;
    setDownloadingId(row.id);
    try {
      await downloadEbookExport(row.library_content_id, row.title, context);
    } catch {
      toast.error(bt("bloem.requests.ebook.downloadFailed"));
    } finally {
      setDownloadingId(null);
    }
  };
  return (
    <section className="mx-auto max-w-4xl space-y-6 px-4 py-6 sm:px-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-2">
          <h1 className="text-3xl font-semibold">{title}</h1>
          <p className="text-muted-foreground text-sm">
            {bt(ebook ? "bloem.requests.ebook.intro" : "bloem.requests.audiobook.intro")}
          </p>
        </div>
        {ebook && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="min-h-11 sm:min-h-8"
            onClick={() => void handleCopyOpdsUrl()}
          >
            {bt("bloem.requests.ebook.copyOpdsUrl")}
          </Button>
        )}
      </header>
      {capability.isError && <p role="alert">{capability.error.message}</p>}
      {policy && !filingEnabled && (
        <p role="status">
          {ebook && policy.available && !policy.enabled
            ? bt("bloem.requests.ebook.turnedOff")
            : bt(
                ebook
                  ? "bloem.requests.ebook.unavailableForProfile"
                  : "bloem.requests.audiobook.unavailableForProfile",
              )}
        </p>
      )}
      {catalogOn && policyLine}
      {catalogOn && (
        <BookCatalogSearch
          ebook={ebook}
          otherSupported={otherSupported}
          canRequest={!!canRequest}
          cache={cache}
          scope={scope}
          onManual={() => openManual()}
          onNeedsManual={(prefill) => openManual(prefill)}
        />
      )}
      {showForm && policy && (
        <form
          className="grid gap-4 rounded-xl border p-5 sm:grid-cols-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (canRequest && (!ebook || input.isbn.trim())) create.mutate();
          }}
        >
          {manualNotice && (
            <p role="status" className="text-sm sm:col-span-2">
              {bt("bloem.requests.catalog.manualPrefilled")}
            </p>
          )}
          {!catalogOn && policyLine}
          {[
            { key: "title", label: bt("bloem.requests.field.title"), required: true, max: 500 },
            {
              key: "author",
              label: bt(
                ebook ? "bloem.requests.field.authorOptional" : "bloem.requests.field.author",
              ),
              required: !ebook && !input.isbn && !input.asin,
              max: 500,
            },
            {
              key: "isbn",
              label: bt(ebook ? "bloem.requests.field.isbn" : "bloem.requests.field.isbnOptional"),
              required: ebook,
              max: 32,
            },
            ...(!ebook
              ? [
                  {
                    key: "asin",
                    label: bt("bloem.requests.field.asinOptional"),
                    required: false,
                    max: 10,
                  },
                ]
              : []),
          ].map((field) => (
            <label key={field.key} className="space-y-2 text-sm font-medium">
              {field.label}
              <Input
                ref={field.key === "title" ? titleInputRef : undefined}
                value={input[field.key as keyof BookRequestInput]}
                required={field.required}
                maxLength={field.max}
                autoCapitalize={
                  field.key === "isbn" || field.key === "asin" ? "characters" : undefined
                }
                spellCheck={field.key === "isbn" || field.key === "asin" ? false : undefined}
                disabled={create.isPending}
                onChange={(event) => setInput({ ...input, [field.key]: event.target.value })}
              />
            </label>
          ))}
          <label className="space-y-2 text-sm font-medium sm:col-span-2">
            {bt("bloem.requests.field.noteOptional")}
            <textarea
              className="border-input focus-visible:border-ring focus-visible:ring-ring/50 min-h-24 w-full rounded-md border bg-transparent px-3 py-2 text-base shadow-xs outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 md:text-sm"
              value={input.note}
              maxLength={2000}
              disabled={create.isPending}
              onChange={(event) => setInput({ ...input, note: event.target.value })}
            />
          </label>
          <p className="text-muted-foreground text-xs sm:col-span-2">
            {bt(
              ebook
                ? "bloem.requests.ebook.identifierHint"
                : "bloem.requests.audiobook.identifierHint",
            )}
          </p>
          {ebook && policy.fulfilment_backend === "unconfigured" && (
            <p role="status" className="text-muted-foreground text-sm sm:col-span-2">
              {bt("bloem.requests.ebook.fulfilmentUnconfigured")}
            </p>
          )}
          {canRequestCompanion && (
            <label className="flex min-h-11 items-center gap-2 text-sm sm:col-span-2">
              <input
                type="checkbox"
                className="border-input accent-primary h-4 w-4 shrink-0 rounded"
                checked={alsoOther}
                disabled={create.isPending}
                onChange={(event) => setAlsoOther(event.target.checked)}
              />
              {bt(
                ebook ? "bloem.requests.alsoRequestAudiobook" : "bloem.requests.alsoRequestEbook",
              )}
            </label>
          )}
          <Button type="submit" disabled={!canRequest || create.isPending}>
            {create.isPending
              ? bt("bloem.requests.submitting")
              : bt(ebook ? "bloem.requests.ebook.submit" : "bloem.requests.audiobook.submit")}
          </Button>
        </form>
      )}
      <div className="flex flex-wrap items-center gap-2.5">
        <h2 className="text-xl font-semibold">
          {bt(ebook ? "bloem.requests.ebook.mineHeading" : "bloem.requests.audiobook.mineHeading")}
        </h2>
        {hasInFlight && (
          <span
            role="status"
            className="text-muted-foreground inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium"
          >
            <span
              aria-hidden="true"
              className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500"
            />
            {bt("bloem.requests.autoRefreshing")}
          </span>
        )}
      </div>
      {ebook && (
        <p className="text-muted-foreground text-sm">
          {bt("bloem.requests.ebook.cancellationNote")}
        </p>
      )}
      {mine.isLoading && <p role="status">{bt("bloem.requests.loading")}</p>}
      {mine.isError && <p role="alert">{mine.error.message}</p>}
      {mine.data?.requests.length === 0 && (
        <p className="text-muted-foreground">
          {bt(ebook ? "bloem.requests.ebook.mineEmpty" : "bloem.requests.audiobook.mineEmpty")}
        </p>
      )}
      {loadedRequests.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div
            role="group"
            aria-label={bt("bloem.requests.filter.label")}
            className="flex flex-wrap gap-1.5"
          >
            {userRequestFilters.map(([kind, labelKey]) => (
              <Button
                key={kind}
                type="button"
                size="sm"
                variant={filter === kind ? "default" : "outline"}
                className="min-h-11 sm:min-h-8"
                aria-pressed={filter === kind}
                onClick={() => setFilter(kind)}
              >
                {bt(labelKey)}
              </Button>
            ))}
          </div>
          <Input
            type="search"
            className="w-full sm:max-w-xs"
            value={search}
            aria-label={bt("bloem.requests.searchPlaceholder")}
            placeholder={bt("bloem.requests.searchPlaceholder")}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
      )}
      {loadedRequests.length > 0 && filteredRequests.length === 0 && (
        <p className="text-muted-foreground text-sm">{bt("bloem.requests.filter.noMatches")}</p>
      )}
      <ul className="divide-y rounded-xl border">
        {filteredRequests.map((row) => {
          const hint = bookRequestStateHint(row, bt);
          return (
            <li key={row.id} className="flex flex-wrap items-center justify-between gap-4 p-4">
              {row.has_cover && (
                <BookCover
                  square={!ebook}
                  className="w-12"
                  source={{ kind: "profile", url: requestCoverUrl(ebook, row.id) }}
                />
              )}
              <div className="min-w-0 flex-1 space-y-1">
                <p className="font-medium">{row.title}</p>
                <p className="text-muted-foreground text-sm">{row.author}</p>
                {ebook && row.isbn && (
                  <p className="text-muted-foreground text-xs">
                    {bt("bloem.requests.isbnValue", { isbn: row.isbn })}
                  </p>
                )}
                <p className="text-sm">{bookRequestStateLabel(row, bt)}</p>
                <BookRequestProgress row={row} />
                {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
                {row.outcome_reason && (
                  <p className="text-muted-foreground text-sm">{row.outcome_reason}</p>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {row.status === "completed" &&
                row.library_content_id &&
                (!ebook || row.fulfilment === "library") ? (
                  <>
                    <Button asChild size="sm" variant="outline" className="min-h-11 sm:min-h-8">
                      <Link to={`/item/${encodeURIComponent(row.library_content_id)}`}>
                        {bt(ebook ? "bloem.requests.ebook.open" : "bloem.requests.audiobook.open")}
                      </Link>
                    </Button>
                    {ebook && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="min-h-11 sm:min-h-8"
                        disabled={downloadingId === row.id}
                        onClick={() => void handleDownloadCopy(row)}
                      >
                        {downloadingId === row.id
                          ? bt("bloem.requests.ebook.downloading")
                          : bt("bloem.requests.ebook.downloadCopy")}
                      </Button>
                    )}
                  </>
                ) : (
                  row.outcome === "active" &&
                  row.status !== "completed" && (
                    <Button
                      size="sm"
                      variant="outline"
                      className="min-h-11 sm:min-h-8"
                      disabled={cancel.isPending}
                      onClick={() => cancel.mutate(row)}
                    >
                      {bt("bloem.requests.cancel")}
                    </Button>
                  )
                )}
                {filingEnabled && canEditAndResubmit(row) && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="min-h-11 sm:min-h-8"
                    onClick={() => handleEditAndResubmit(row)}
                  >
                    {bt("bloem.requests.editAndResubmit")}
                  </Button>
                )}
              </div>
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button
          variant="outline"
          disabled={offset === 0 || mine.isFetching}
          onClick={() => setOffset(Math.max(0, offset - 100))}
        >
          {bt("bloem.requests.previousPage")}
        </Button>
        <Button
          variant="outline"
          disabled={mine.data?.requests.length !== 100 || mine.isFetching}
          onClick={() => setOffset(offset + 100)}
        >
          {bt("bloem.requests.nextPage")}
        </Button>
      </div>
    </section>
  );
}
