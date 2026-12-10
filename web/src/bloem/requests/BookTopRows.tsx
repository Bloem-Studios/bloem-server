import { useBloemT, type BloemMessageKey } from "@/bloem/i18n";
import type { BookCatalogKind, BookCatalogResult } from "@/api/bloemBookCatalog";
import { BookResultCard } from "./BookResultCard";

const SECTION_ORDER = ["charts", "trending", "popular_here"] as const;

function sectionTitle(id: string, kind: BookCatalogKind): BloemMessageKey {
  if (id === "charts") {
    return kind === "ebook"
      ? "bloem.requests.catalog.topChartsEbook"
      : "bloem.requests.catalog.topChartsAudiobook";
  }
  if (id === "trending") return "bloem.requests.catalog.topTrending";
  return "bloem.requests.catalog.topPopular";
}

/** Top books by section, in the order charts, trending, popular here; empty sections are hidden. */
export function BookTopRows({
  kind,
  sections,
  onPick,
}: {
  kind: BookCatalogKind;
  sections: { id: string; results: BookCatalogResult[] }[];
  onPick: (result: BookCatalogResult) => void;
}) {
  const bt = useBloemT();
  const ordered = SECTION_ORDER.flatMap((id) =>
    sections.filter((section) => section.id === id && section.results.length > 0),
  );
  return (
    <div className="space-y-5">
      {ordered.map((section) => (
        <section key={section.id} aria-labelledby={`book-top-${section.id}`} className="space-y-2">
          <h2 id={`book-top-${section.id}`} className="text-lg font-semibold">
            {bt(sectionTitle(section.id, kind))}
          </h2>
          <ul className="-mx-4 flex snap-x scroll-px-4 gap-3 overflow-x-auto px-4 pb-2 sm:mx-0 sm:px-0">
            {section.results.map((result) => (
              <li key={result.result_id} className="flex">
                <BookResultCard compact result={result} onPick={onPick} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
