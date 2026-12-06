import type { BookRequest } from "@/api/bloemBookRequests";
import { useBloemT, type BloemMessageKey } from "@/bloem/i18n";
import { cn } from "@/lib/utils";

const STEPS: { id: string; label: BloemMessageKey }[] = [
  { id: "submitted", label: "bloem.requests.progress.submitted" },
  { id: "approved", label: "bloem.requests.progress.approved" },
  { id: "fulfilling", label: "bloem.requests.progress.fulfilling" },
  { id: "indexing", label: "bloem.requests.progress.indexing" },
  { id: "ready", label: "bloem.requests.progress.ready" },
];

function progressIndex(row: BookRequest): number {
  if (row.status === "completed") {
    if (row.media_type === "book" && (row.fulfilment !== "library" || !row.library_content_id)) {
      return 3;
    }
    return 4;
  }
  if (row.status === "pending") return 0;
  switch (row.fulfilment) {
    case "awaiting_library":
      return 3;
    case "queued":
    case "searching":
    case "downloading":
    case "retrying":
    case "review":
    case "failed":
      return 2;
    default:
      return 1;
  }
}

export function BookRequestProgress({ row }: { row: BookRequest }) {
  const bt = useBloemT();
  if (row.outcome !== "active") return null;
  const activeIndex = progressIndex(row);
  const isFailed = row.status === "approved" && row.fulfilment === "failed";
  const isReview = row.status === "approved" && row.fulfilment === "review";

  return (
    <ol
      aria-label={bt("bloem.requests.progress.label")}
      className="flex flex-wrap items-center gap-1.5 pt-1 text-xs"
    >
      {STEPS.map((step, index) => {
        const done = index < activeIndex || (index === 4 && activeIndex === 4);
        const current = index === activeIndex && activeIndex < 4;
        return (
          <li
            key={step.id}
            aria-current={current ? "step" : undefined}
            className={cn(
              "inline-flex items-center gap-1 rounded-full border px-2 py-0.5",
              done &&
                "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
              current &&
                !isFailed &&
                !isReview &&
                "border-primary/40 bg-primary/10 text-primary font-medium",
              current &&
                isReview &&
                "border-amber-500/40 bg-amber-500/10 font-medium text-amber-700 dark:text-amber-300",
              current &&
                isFailed &&
                "border-destructive/40 bg-destructive/10 text-destructive font-medium",
              !done && !current && "text-muted-foreground border-border/60",
            )}
          >
            <span>{bt(step.label)}</span>
          </li>
        );
      })}
    </ol>
  );
}
