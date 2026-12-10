import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { BookOpen } from "lucide-react";
import { fetchAdminCoverBlob, fetchCoverBlob } from "@/api/bloemBookCatalog";
import type { AdminRequestContext } from "@/api/adminV2Client";
import { captureProfileRequestContext, type ProfileRequestContextSnapshot } from "@/api/client";
import { cn } from "@/lib/utils";

/**
 * Where a cover comes from. Covers are served by Bloem, never by an outside
 * host, and every cover route wants the viewer's bearer token, which an <img>
 * tag cannot send, so the bytes are fetched and shown from a data URL.
 */
export type BookCoverSource =
  | { kind: "profile"; url: string }
  | { kind: "admin"; path: string; context: AdminRequestContext | null };

function sourceKey(source: BookCoverSource, profile: ProfileRequestContextSnapshot | null) {
  if (source.kind === "admin") {
    return ["admin", source.path, source.context?.key, source.context?.generation] as const;
  }
  return [
    "profile",
    source.url,
    profile?.serverOrigin,
    profile?.authContextVersion,
    profile?.profileId,
    profile?.profileTokenGeneration,
  ] as const;
}

// A data URL needs no revoking, so a cached cover never leaks an object URL.
function blobToDataUrl(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error ?? new Error("Cover could not be read."));
    reader.readAsDataURL(blob);
  });
}

/** A cover thumbnail with a neutral placeholder while loading, on error and when there is none. */
export function BookCover({
  source,
  square = false,
  className,
}: {
  source: BookCoverSource | null;
  square?: boolean;
  className?: string;
}) {
  const holder = useRef<HTMLDivElement | null>(null);
  // Without IntersectionObserver the cover loads at once.
  const [visible, setVisible] = useState(() => typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const node = holder.current;
    if (visible || !node) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { rootMargin: "200px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [visible]);

  const profile = captureProfileRequestContext();
  const cover = useQuery({
    queryKey: ["bloem-book-cover", ...(source ? sourceKey(source, profile) : [])],
    queryFn: async ({ signal }) =>
      blobToDataUrl(
        source?.kind === "admin"
          ? await fetchAdminCoverBlob(source.path, source.context, signal)
          : await fetchCoverBlob(source?.url ?? "", profile, signal),
      ),
    enabled: visible && source !== null,
    retry: false,
    staleTime: 10 * 60_000,
  });
  const dataUrl = cover.data ?? null;
  // A failed image is remembered per source, so a new source gets a fresh try.
  const sourceId = JSON.stringify(source ? sourceKey(source, profile) : null);
  const [brokenSource, setBrokenSource] = useState<string | null>(null);
  const broken = brokenSource === sourceId;
  return (
    <div
      ref={holder}
      className={cn(
        "bg-muted text-muted-foreground relative w-full shrink-0 overflow-hidden rounded-md",
        square ? "aspect-square" : "aspect-[2/3]",
        className,
      )}
    >
      {dataUrl && !broken ? (
        <img
          src={dataUrl}
          alt=""
          loading="lazy"
          decoding="async"
          className="absolute inset-0 h-full w-full object-cover"
          onError={() => setBrokenSource(sourceId)}
        />
      ) : (
        <span
          aria-hidden="true"
          data-testid="book-cover-placeholder"
          className="absolute inset-0 flex items-center justify-center"
        >
          <BookOpen className="size-1/3" />
        </span>
      )}
    </div>
  );
}
