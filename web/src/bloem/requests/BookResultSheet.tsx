import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { useBloemT } from "@/bloem/i18n";
import { bookCatalogApi, type BookCatalogResult } from "@/api/bloemBookCatalog";
import { captureProfileRequestContext } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { BookCover } from "./BookCover";

export interface BookSheetRequest {
  result: BookCatalogResult;
  note: string;
  alsoOther: boolean;
}

/**
 * The detail sheet for a picked result: it resolves the book first, so the
 * identifier shown is the one the server will file the request with. Full
 * screen on a phone, a dialog from `sm` up.
 */
export function BookResultSheet({
  result,
  ebook,
  canRequest,
  otherSupported,
  pending,
  scope,
  onClose,
  onRequest,
  onNeedsManual,
  onExpired,
}: {
  result: BookCatalogResult;
  ebook: boolean;
  canRequest: boolean;
  otherSupported: boolean;
  pending: boolean;
  scope: readonly unknown[];
  onClose: () => void;
  onRequest: (request: BookSheetRequest) => void;
  /** An ebook whose resolution found no ISBN: the manual form takes over. */
  onNeedsManual: (result: BookCatalogResult) => void;
  /** The result id is no longer known; search again. */
  onExpired: () => void;
}) {
  const bt = useBloemT();
  const context = captureProfileRequestContext();
  const resolved = useQuery({
    queryKey: [...scope, "resolve", result.result_id],
    queryFn: ({ signal }) => bookCatalogApi.resolve(result.result_id, context, signal),
    retry: false,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
  });
  const [note, setNote] = useState("");
  const [alsoOther, setAlsoOther] = useState(false);
  const detail = resolved.data ?? result;
  // An ebook result carries no ISBN until it is resolved: the server picks the edition.
  const isbn = (resolved.data ? resolved.data.isbn : ebook ? undefined : result.isbn) ?? "";
  const asin = resolved.data?.asin ?? result.asin ?? "";
  const expired =
    resolved.error && "code" in resolved.error && resolved.error.code === "catalog_result_expired";
  const handled = useRef(false);
  useEffect(() => {
    if (handled.current) return;
    if (expired) {
      handled.current = true;
      onExpired();
    } else if (ebook && resolved.data && !resolved.data.isbn) {
      handled.current = true;
      onNeedsManual(resolved.data);
    }
  }, [expired, ebook, resolved.data, onExpired, onNeedsManual]);

  const canRequestCompanion = otherSupported && (ebook || isbn.length > 0);
  const { marks } = detail;
  // An audiobook can be requested without an ASIN; an ebook needs its ISBN.
  const ready = ebook ? !!resolved.data && isbn !== "" : !resolved.isPending && !resolved.isError;
  const authors = detail.authors.join(", ");
  const narrators = (detail.narrators ?? []).join(", ");
  const narratedBy = narrators ? bt("bloem.requests.catalog.narratedBy", { narrators }) : "";
  // The description always names something: the authors, else the narrators,
  // else the kind of book.
  const byline =
    authors ||
    narratedBy ||
    bt(
      detail.kind === "audiobook"
        ? "bloem.requests.catalog.kindAudiobook"
        : "bloem.requests.catalog.kindEbook",
    );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 content-start rounded-none sm:inset-auto sm:top-[50%] sm:left-[50%] sm:h-auto sm:max-h-[calc(100dvh-4rem)] sm:w-full sm:max-w-lg sm:translate-x-[-50%] sm:translate-y-[-50%] sm:rounded-lg">
        <DialogHeader className="text-start max-sm:*:data-[slot=dialog-title]:ps-0">
          <DialogTitle>{detail.title}</DialogTitle>
          <DialogDescription>{byline}</DialogDescription>
        </DialogHeader>
        <div className="flex min-w-0 gap-4">
          <BookCover
            square={detail.kind === "audiobook"}
            className="w-28 sm:w-32"
            source={result.cover_url ? { kind: "profile", url: result.cover_url } : null}
          />
          <div className="min-w-0 space-y-2 text-sm">
            {detail.kind === "audiobook" && narratedBy && byline !== narratedBy && (
              <p className="text-muted-foreground">{narratedBy}</p>
            )}
            <div className="flex flex-wrap gap-1.5">
              {marks.in_library && (
                <Badge variant="secondary">{bt("bloem.requests.catalog.markInLibrary")}</Badge>
              )}
              {marks.requested_by_you ? (
                <Badge variant="outline">{bt("bloem.requests.catalog.markRequestedByYou")}</Badge>
              ) : (
                marks.requested_here && (
                  <Badge variant="outline">{bt("bloem.requests.catalog.markRequestedHere")}</Badge>
                )
              )}
            </div>
            <p className="text-muted-foreground" role="status">
              {resolved.isPending
                ? bt("bloem.requests.catalog.resolving")
                : resolved.isError
                  ? bt("bloem.requests.catalog.resolveFailed")
                  : [
                      isbn ? bt("bloem.requests.isbnValue", { isbn }) : "",
                      asin ? bt("bloem.requests.catalog.asinValue", { asin }) : "",
                    ]
                      .filter(Boolean)
                      .join(" · ") || bt("bloem.requests.catalog.noIdentifier")}
            </p>
          </div>
        </div>
        {detail.description && (
          <p className="text-muted-foreground max-h-48 overflow-y-auto text-sm whitespace-pre-line">
            {detail.description}
          </p>
        )}
        {marks.in_library && marks.library_item_id ? (
          <Button asChild className="min-h-11 sm:min-h-9">
            <Link to={`/item/${encodeURIComponent(marks.library_item_id)}`}>
              {bt("bloem.requests.catalog.open")}
            </Link>
          </Button>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              if (ready && canRequest && !marks.requested_by_you && !pending) {
                onRequest({ result: detail, note, alsoOther: alsoOther && canRequestCompanion });
              }
            }}
          >
            <label className="space-y-2 text-sm font-medium">
              {bt("bloem.requests.field.noteOptional")}
              <textarea
                className="border-input focus-visible:border-ring focus-visible:ring-ring/50 min-h-20 w-full rounded-md border bg-transparent px-3 py-2 text-base shadow-xs outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 md:text-sm"
                value={note}
                maxLength={2000}
                disabled={pending}
                onChange={(event) => setNote(event.target.value)}
              />
            </label>
            {canRequestCompanion && (
              <label className="flex min-h-11 items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  className="border-input accent-primary h-4 w-4 shrink-0 rounded"
                  checked={alsoOther}
                  disabled={pending}
                  onChange={(event) => setAlsoOther(event.target.checked)}
                />
                {bt(
                  ebook ? "bloem.requests.alsoRequestAudiobook" : "bloem.requests.alsoRequestEbook",
                )}
              </label>
            )}
            {marks.requested_by_you && (
              <p className="text-muted-foreground text-sm" role="status">
                {bt("bloem.requests.catalog.alreadyRequested")}
              </p>
            )}
            <Button
              type="submit"
              className="min-h-11 sm:min-h-9"
              disabled={!ready || !canRequest || marks.requested_by_you || pending}
            >
              {pending
                ? bt("bloem.requests.submitting")
                : bt(ebook ? "bloem.requests.ebook.submit" : "bloem.requests.audiobook.submit")}
            </Button>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
