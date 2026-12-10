import { Link } from "react-router";
import { useBloemT } from "@/bloem/i18n";
import type { BookCatalogResult } from "@/api/bloemBookCatalog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { BookCover } from "./BookCover";

function useDuration() {
  const bt = useBloemT();
  return (minutes: number) =>
    minutes >= 60
      ? bt("bloem.requests.catalog.durationHours", {
          hours: Math.floor(minutes / 60),
          minutes: minutes % 60,
        })
      : bt("bloem.requests.catalog.durationMinutes", { minutes });
}

function Marks({ result }: { result: BookCatalogResult }) {
  const bt = useBloemT();
  const { marks } = result;
  return (
    <div className="flex flex-wrap items-center gap-1.5">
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
      {marks.in_library && marks.library_item_id && (
        <Button asChild size="sm" variant="outline" className="min-h-11 sm:min-h-8">
          <Link
            to={`/item/${encodeURIComponent(marks.library_item_id)}`}
            aria-label={bt("bloem.requests.catalog.openLabel", { title: result.title })}
          >
            {bt("bloem.requests.catalog.open")}
          </Link>
        </Button>
      )}
    </div>
  );
}

/**
 * One catalog result: a grid card in search results, or a compact tile in a
 * top-books row. A book already in the library is not pickable; it shows Open.
 */
export function BookResultCard({
  result,
  compact = false,
  onPick,
}: {
  result: BookCatalogResult;
  compact?: boolean;
  onPick: (result: BookCatalogResult) => void;
}) {
  const bt = useBloemT();
  const duration = useDuration();
  const audio = result.kind === "audiobook";
  const authors = result.authors.join(", ");
  const narrators = (result.narrators ?? []).join(", ");
  const cover = (
    <BookCover
      square={audio}
      className={compact ? "w-full" : "w-20 sm:w-24"}
      source={result.cover_url ? { kind: "profile", url: result.cover_url } : null}
    />
  );
  const text = (
    <span className="block min-w-0 space-y-0.5 text-start">
      <span className={compact ? "line-clamp-2 block text-sm font-medium" : "block font-medium"}>
        {result.title}
      </span>
      {authors && (
        <span
          className={`text-muted-foreground block text-sm ${compact ? "line-clamp-1" : ""}`.trim()}
        >
          {authors}
        </span>
      )}
      {!compact && audio && narrators && (
        <span className="text-muted-foreground block text-xs">
          {bt("bloem.requests.catalog.narratedBy", { narrators })}
        </span>
      )}
      {!compact && (result.year || (audio && result.duration_minutes)) && (
        <span className="text-muted-foreground block text-xs">
          {[
            result.year ? String(result.year) : "",
            audio && result.duration_minutes ? duration(result.duration_minutes) : "",
          ]
            .filter(Boolean)
            .join(" · ")}
        </span>
      )}
    </span>
  );
  const body = (
    <>
      {cover}
      {text}
    </>
  );
  const layout = compact ? "flex flex-col gap-2" : "flex items-start gap-3";
  return (
    <div
      className={
        compact
          ? "flex w-32 shrink-0 snap-start flex-col gap-2 sm:w-36"
          : "flex min-w-0 flex-col gap-2 rounded-xl border p-3"
      }
    >
      {result.marks.in_library ? (
        <div className={layout}>{body}</div>
      ) : (
        <button
          type="button"
          className={`${layout} focus-visible:ring-ring/50 min-h-11 w-full min-w-0 rounded-md text-start outline-none focus-visible:ring-[3px]`}
          onClick={() => onPick(result)}
        >
          {body}
        </button>
      )}
      <Marks result={result} />
    </div>
  );
}
