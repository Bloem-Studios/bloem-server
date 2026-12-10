import { useEffect, useRef, useState } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { toast } from "sonner";
import { useBloemT } from "@/bloem/i18n";
import {
  bookCatalogApi,
  MIN_CATALOG_QUERY,
  type BookCatalogKind,
  type BookCatalogResult,
} from "@/api/bloemBookCatalog";
import { bookRequestsApi, ebookRequestsApi } from "@/api/bloemBookRequests";
import { ApiClientError, captureProfileRequestContext } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { randomUUID } from "@/lib/uuid";
import { BookResultCard } from "./BookResultCard";
import { BookResultSheet, type BookSheetRequest } from "./BookResultSheet";
import { BookTopRows } from "./BookTopRows";

const SEARCH_IDLE_MS = 600;

function isErrorCode(err: unknown, code: string): boolean {
  return err instanceof ApiClientError && err.code === code;
}

function retryAfterSeconds(err: ApiClientError): number {
  const body = err.body as { retry_after?: unknown } | undefined;
  const seconds = Number(body?.retry_after);
  return Number.isFinite(seconds) && seconds > 0 ? Math.ceil(seconds) : 60;
}

/**
 * The search-first part of a request page: a search box (Enter, or 600 ms of
 * idle time, at least 3 characters), top books while the box is empty, the
 * results, and the detail sheet that files the request with `catalog_result_id`.
 */
export function BookCatalogSearch({
  ebook,
  otherSupported,
  canRequest,
  cache,
  scope,
  onManual,
  onNeedsManual,
}: {
  ebook: boolean;
  otherSupported: boolean;
  canRequest: boolean;
  /** Query-key prefix of the request lists, refreshed after a request is filed. */
  cache: string;
  scope: readonly unknown[];
  /** The "Can't find it?" link. */
  onManual: () => void;
  /** An ebook with no ISBN found: open the manual form with the title and author filled in. */
  onNeedsManual: (prefill: { title: string; author: string }) => void;
}) {
  const bt = useBloemT();
  const qc = useQueryClient();
  const kind: BookCatalogKind = ebook ? "ebook" : "audiobook";
  const context = captureProfileRequestContext();
  const catalogScope = [...scope, "catalog", kind] as const;
  const [draft, setDraft] = useState("");
  const [submitted, setSubmitted] = useState("");
  const [picked, setPicked] = useState<BookCatalogResult | null>(null);
  const [pickAgain, setPickAgain] = useState(false);
  const trimmed = draft.trim();
  const searchable = trimmed.length >= MIN_CATALOG_QUERY;

  useEffect(() => {
    const timer = setTimeout(() => setSubmitted(searchable ? trimmed : ""), SEARCH_IDLE_MS);
    return () => clearTimeout(timer);
  }, [trimmed, searchable]);

  const search = useInfiniteQuery({
    queryKey: [...catalogScope, "search", submitted],
    queryFn: ({ pageParam, signal }) =>
      bookCatalogApi.search(kind, submitted, pageParam, context, signal),
    initialPageParam: 1,
    getNextPageParam: (last, pages) => (last.has_more ? pages.length + 1 : undefined),
    enabled: submitted !== "" && !!context,
    retry: false,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });
  const top = useQuery({
    queryKey: [...catalogScope, "top"],
    queryFn: ({ signal }) => bookCatalogApi.top(kind, context, signal),
    enabled: submitted === "" && !!context,
    retry: false,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
  });

  const key = useRef<{ input: string; key: string; companionKey: string } | null>(null);
  const create = useMutation({
    mutationFn: async ({ result, note, alsoOther }: BookSheetRequest) => {
      const encoded = JSON.stringify({ id: result.result_id, note, alsoOther });
      if (key.current?.input !== encoded) {
        key.current = { input: encoded, key: randomUUID(), companionKey: randomUUID() };
      }
      const input = {
        title: result.title,
        author: result.authors.join(", "),
        isbn: result.isbn ?? "",
        note,
        catalog_result_id: result.result_id,
      };
      const primary = ebook
        ? await ebookRequestsApi.create(input, key.current.key, context)
        : await bookRequestsApi.create(
            { ...input, asin: result.asin ?? "" },
            key.current.key,
            context,
          );
      if (!alsoOther) return { primary, companion: "none" as const };
      const companion = {
        title: result.title,
        author: result.authors.join(", "),
        isbn: result.isbn ?? "",
        note,
      };
      try {
        if (ebook) {
          await bookRequestsApi.create(
            { ...companion, asin: "" },
            key.current.companionKey,
            context,
          );
        } else {
          await ebookRequestsApi.create(companion, key.current.companionKey, context);
        }
        return { primary, companion: "ok" as const };
      } catch (err) {
        return {
          primary,
          companion: "error" as const,
          companionError: err instanceof Error ? err.message : String(err),
        };
      }
    },
    onSuccess: (outcome) => {
      key.current = null;
      setPicked(null);
      if (outcome.companion === "ok") {
        toast.success(bt("bloem.requests.bothRequested"));
        void qc.invalidateQueries({ queryKey: ["bloem-ebook-requests"] });
        void qc.invalidateQueries({ queryKey: ["bloem-book-requests"] });
      } else if (outcome.companion === "error") {
        toast.warning(
          bt("bloem.requests.alsoRequestFailed", { error: outcome.companionError ?? "" }),
        );
        void qc.invalidateQueries({ queryKey: [cache] });
      } else {
        toast.success(
          bt(ebook ? "bloem.requests.ebook.requested" : "bloem.requests.audiobook.requested"),
        );
        void qc.invalidateQueries({ queryKey: [cache] });
      }
    },
    onError: (err) => {
      if (isErrorCode(err, "catalog_result_expired")) {
        handleExpired();
        return;
      }
      toast.error(err.message);
    },
  });

  function handleExpired() {
    key.current = null;
    setPicked(null);
    setPickAgain(true);
    // The old result ids are gone; fetch the current list again.
    if (submitted !== "") void search.refetch();
    else void top.refetch();
  }

  function pick(result: BookCatalogResult) {
    setPickAgain(false);
    setPicked(result);
  }

  const firstPage = search.data?.pages[0];
  const results = search.data?.pages.flatMap((page) => page.results) ?? [];
  const rateLimited =
    search.error instanceof ApiClientError && search.error.status === 429 ? search.error : null;
  const searching = submitted !== "";
  const manualLink = (
    <Button
      type="button"
      variant="link"
      className="min-h-11 px-0 text-start whitespace-normal sm:min-h-8"
      onClick={onManual}
    >
      {bt("bloem.requests.catalog.manualOpen")}
    </Button>
  );
  return (
    <div className="min-w-0 space-y-4">
      <form
        className="flex flex-col gap-2 sm:flex-row"
        role="search"
        onSubmit={(event) => {
          event.preventDefault();
          if (searchable && trimmed === submitted && search.isError) void search.refetch();
          else setSubmitted(searchable ? trimmed : "");
        }}
      >
        <Input
          type="search"
          enterKeyHint="search"
          value={draft}
          maxLength={200}
          autoComplete="off"
          aria-label={bt("bloem.requests.catalog.searchLabel")}
          placeholder={bt("bloem.requests.catalog.searchLabel")}
          onChange={(event) => {
            setDraft(event.target.value);
            setPickAgain(false);
          }}
        />
        <Button type="submit" className="min-h-11 sm:min-h-9">
          <Search aria-hidden="true" />
          {bt("bloem.requests.catalog.searchButton")}
        </Button>
      </form>
      {trimmed !== "" && !searchable && (
        <p className="text-muted-foreground text-sm">{bt("bloem.requests.catalog.minChars")}</p>
      )}
      <div>{manualLink}</div>
      {pickAgain && (
        <p role="status" className="text-sm">
          {bt("bloem.requests.catalog.pickAgain")}
        </p>
      )}
      {searching ? (
        <section className="space-y-3" aria-live="polite">
          {search.isFetching && !search.data && (
            <p role="status" className="text-muted-foreground text-sm">
              {bt("bloem.requests.catalog.searching")}
            </p>
          )}
          {rateLimited ? (
            <p role="alert" className="text-sm">
              {bt("bloem.requests.catalog.tooManySearches", {
                seconds: retryAfterSeconds(rateLimited),
              })}
            </p>
          ) : (
            search.isError && (
              <p role="alert" className="text-sm">
                {bt("bloem.requests.catalog.searchFailed")}
              </p>
            )
          )}
          {firstPage?.sources_failed && results.length === 0 && (
            <p role="status" className="text-sm">
              {bt("bloem.requests.catalog.sourcesDown")}
            </p>
          )}
          {firstPage && !firstPage.sources_failed && results.length === 0 && !search.isFetching && (
            <p role="status" className="text-muted-foreground text-sm">
              {bt("bloem.requests.catalog.noResults")}
            </p>
          )}
          {results.length > 0 && (
            <>
              <h2 className="text-lg font-semibold">
                {bt("bloem.requests.catalog.resultsHeading")}
              </h2>
              <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {results.map((result) => (
                  <li key={result.result_id} className="flex min-w-0 flex-col">
                    <BookResultCard result={result} onPick={pick} />
                  </li>
                ))}
              </ul>
              {search.hasNextPage && (
                <Button
                  type="button"
                  variant="outline"
                  className="min-h-11 w-full sm:min-h-9 sm:w-auto"
                  disabled={search.isFetchingNextPage}
                  aria-busy={search.isFetchingNextPage}
                  onClick={() => void search.fetchNextPage()}
                >
                  {bt("bloem.requests.catalog.showMore")}
                </Button>
              )}
            </>
          )}
        </section>
      ) : (
        <>
          {top.isPending && top.fetchStatus !== "idle" && (
            <p role="status" className="text-muted-foreground text-sm">
              {bt("bloem.requests.catalog.topLoading")}
            </p>
          )}
          {top.data && <BookTopRows kind={kind} sections={top.data.sections} onPick={pick} />}
        </>
      )}
      {picked && (
        <BookResultSheet
          key={picked.result_id}
          result={picked}
          ebook={ebook}
          canRequest={canRequest}
          otherSupported={otherSupported}
          pending={create.isPending}
          scope={catalogScope}
          onClose={() => setPicked(null)}
          onRequest={(request) => create.mutate(request)}
          onNeedsManual={(result) => {
            setPicked(null);
            onNeedsManual({ title: result.title, author: result.authors.join(", ") });
          }}
          onExpired={handleExpired}
        />
      )}
    </div>
  );
}
