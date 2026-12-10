import { nativeApiWithProfileRequestContext } from "./bloemClient";
import { adminV2Blob, type AdminRequestContext } from "./adminV2Client";
import { fetchWithSession, type ProfileRequestContextSnapshot } from "./client";

export type BookCatalogKind = "ebook" | "audiobook";

export interface BookCatalogMarks {
  in_library: boolean;
  library_item_id?: string;
  requested_by_you: boolean;
  requested_here: boolean;
}
export interface BookCatalogResult {
  result_id: string;
  kind: string;
  title: string;
  authors: string[];
  narrators?: string[];
  description?: string;
  year?: number;
  duration_minutes?: number;
  isbn?: string;
  asin?: string;
  cover_url?: string;
  marks: BookCatalogMarks;
}
export interface BookCatalogSearchResponse {
  results: BookCatalogResult[];
  sources_failed: boolean;
  /** The next page has results. */
  has_more?: boolean;
}
export type BookCatalogSectionId = "charts" | "trending" | "popular_here";
export interface BookCatalogTopResponse {
  sections: { id: string; results: BookCatalogResult[] }[];
}

/** The feature token the server advertises when the catalog is on. */
export const BOOK_CATALOG_FEATURE = "book_catalog_search_v1";
export const MIN_CATALOG_QUERY = 3;

const API_PREFIX = "/api/bloem/v2";

function authority(context: ProfileRequestContextSnapshot | null): ProfileRequestContextSnapshot {
  if (!context) throw new Error("Select a profile before opening requests.");
  return context;
}

export const bookCatalogApi = {
  /** One page of 20 results; page 1 is the first. */
  search: (
    kind: BookCatalogKind,
    q: string,
    page: number,
    context: ProfileRequestContextSnapshot | null,
    signal?: AbortSignal,
  ) =>
    nativeApiWithProfileRequestContext<BookCatalogSearchResponse>(
      `/book-catalog/search?kind=${kind}&q=${encodeURIComponent(q)}${page > 1 ? `&page=${page}` : ""}`,
      authority(context),
      { signal },
      // A 429 is a rate limit the viewer waits out; never replay it.
      "none",
    ),
  top: (
    kind: BookCatalogKind,
    context: ProfileRequestContextSnapshot | null,
    signal?: AbortSignal,
  ) =>
    nativeApiWithProfileRequestContext<BookCatalogTopResponse>(
      `/book-catalog/top?kind=${kind}`,
      authority(context),
      { signal },
      "none",
    ),
  resolve: (
    resultId: string,
    context: ProfileRequestContextSnapshot | null,
    signal?: AbortSignal,
  ) =>
    nativeApiWithProfileRequestContext<BookCatalogResult>(
      "/book-catalog/resolve",
      authority(context),
      { method: "POST", body: JSON.stringify({ result_id: resultId }), signal },
      "none",
    ),
};

/** The relative cover URL of the cover a request kept (profile routes). */
export function requestCoverUrl(ebook: boolean, id: string): string {
  return `${API_PREFIX}/${ebook ? "ebook" : "book"}-requests/${encodeURIComponent(id)}/cover`;
}

/** The admin-context path of the cover a request kept. */
export function adminRequestCoverPath(ebook: boolean, id: string): string {
  return `/organization/${ebook ? "ebook" : "book"}-requests/${encodeURIComponent(id)}/cover`;
}

/**
 * Fetches a cover the server serves, with the viewer's bearer token and
 * profile headers: the cover routes need an Authorization header, which an
 * <img> tag cannot send, so the bytes are read as a blob.
 */
export async function fetchCoverBlob(
  url: string,
  context: ProfileRequestContextSnapshot | null,
  signal?: AbortSignal,
): Promise<Blob> {
  const snapshot = authority(context);
  // Only Bloem's own cover routes: the browser never loads an outside address.
  if (!url.startsWith(`${API_PREFIX}/`)) throw new Error("Unsupported cover address.");
  const { res } = await fetchWithSession(
    url,
    {
      method: "GET",
      signal,
      headers: {
        Authorization: `Bearer ${snapshot.accessToken}`,
        "X-Profile-Id": snapshot.profileId,
        "X-Profile-Token": snapshot.profileToken ?? "",
      },
    },
    snapshot,
    true,
    "safe",
  );
  if (!res.ok) throw new Error(`Cover failed (${res.status})`);
  return res.blob();
}

export function fetchAdminCoverBlob(
  path: string,
  context: AdminRequestContext | null,
  signal?: AbortSignal,
): Promise<Blob> {
  return adminV2Blob(path, context, signal);
}
