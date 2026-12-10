import { nativeApiWithProfileRequestContext } from "./bloemClient";
import {
  captureProfileRequestContext,
  fetchWithSession,
  type ProfileRequestContextSnapshot,
} from "./client";
import { adminV2Api, type AdminRequestContext } from "./adminV2Client";
import type { BloemMessageKey } from "@/bloem/i18n";

export interface BookRequest {
  id: string;
  organization_id: string;
  media_type: "audiobook" | "book";
  title: string;
  author: string;
  isbn?: string;
  asin?: string;
  note?: string;
  status: "pending" | "approved" | "completed";
  outcome: "active" | "declined" | "cancelled";
  outcome_reason?: string;
  requested_by_user_id: number;
  requested_by_profile_id: string;
  library_content_id?: string;
  fulfilment: string;
  /** True when the request kept the cover of the catalog result it was filed from. */
  has_cover?: boolean;
  revision: number;
  created_at: string;
  updated_at: string;
}
export interface BookRequestInput {
  title: string;
  author: string;
  isbn: string;
  asin: string;
  note: string;
  /** A result_id from the book catalog; the server then fills the book's fields itself. */
  catalog_result_id?: string;
}
export interface BookRequestCapability {
  available: boolean;
  enabled: boolean;
  can_request: boolean;
  auto_approve: boolean;
  unlimited: boolean;
  limit: number;
  used: number;
  remaining: number;
  window_days: number;
  fulfilment_backend: string;
  media_types?: string[];
  manual_fulfilment?: boolean;
}
export type EbookRequestInput = Omit<BookRequestInput, "asin">;
export type EbookRequestAction = "approve" | "decline" | "retry";
export interface EbookRequestIntegrations {
  available: boolean;
  enabled: boolean;
  integrations: { id: string; name: string; library_id?: number; storage_backed?: boolean }[];
  libraries: { id: number; name: string }[];
  installations: { id: number; name: string; capability_id: string; storage_backed?: boolean }[];
}
/** A request plugin's connection test verdict; a failed test is not an HTTP error. */
export interface RequestIntegrationTestResult {
  ok: boolean;
  message: string;
}
export interface EbookRequestIntegrationInput {
  name: string;
  base_url?: string;
  api_key?: string;
  installation_id: number;
  capability_id: string;
  allow_http?: boolean;
}
export type BookRequestAction = "approve" | "decline" | "fulfil" | "cancel";
export type BloemTranslator = (
  key: BloemMessageKey,
  values?: Record<string, string | number>,
) => string;

export function bookRequestStateLabel(row: BookRequest, bt: BloemTranslator): string {
  if (row.outcome === "declined") return bt("bloem.requests.state.declined");
  if (row.outcome === "cancelled") return bt("bloem.requests.state.cancelled");
  if (row.status === "pending") return bt("bloem.requests.state.awaitingApproval");
  if (row.status === "approved") {
    const stageKeys: Record<string, BloemMessageKey> = {
      queued: "bloem.requests.state.queued",
      searching:
        row.media_type === "book"
          ? "bloem.requests.state.searchingEbook"
          : "bloem.requests.state.searchingAudiobook",
      downloading: "bloem.requests.state.downloading",
      retrying: "bloem.requests.state.retrying",
      review: "bloem.requests.state.review",
      awaiting_library: "bloem.requests.state.awaitingLibrary",
      failed: "bloem.requests.state.failed",
    };
    const stageKey: BloemMessageKey =
      (Object.hasOwn(stageKeys, row.fulfilment) ? stageKeys[row.fulfilment] : undefined) ??
      "bloem.requests.state.awaitingFulfilment";
    return bt("bloem.requests.state.approvedStage", { stage: bt(stageKey) });
  }
  if (row.media_type === "book") {
    return row.fulfilment === "library" && row.library_content_id
      ? bt("bloem.requests.state.inLibrary")
      : bt("bloem.requests.state.awaitingLibraryStandalone");
  }
  return row.fulfilment === "manual"
    ? bt("bloem.requests.state.fulfilledManual")
    : bt("bloem.requests.state.inLibrary");
}

export function bookRequestStateHint(row: BookRequest, bt: BloemTranslator): string | null {
  if (row.outcome !== "active" || row.status !== "approved") return null;
  if (row.fulfilment === "awaiting_library") return bt("bloem.requests.state.awaitingLibraryHint");
  if (row.fulfilment === "review") return bt("bloem.requests.state.reviewHint");
  return null;
}

export function bookRequestState(row: BookRequest): string {
  if (row.outcome === "declined") return "Declined";
  if (row.outcome === "cancelled") return "Cancelled";
  if (row.status === "pending") return "Awaiting approval";
  if (row.status === "approved") {
    const stages: Record<string, string> = {
      queued: "queued for fulfilment",
      searching: row.media_type === "book" ? "searching for ebook" : "searching for audiobook",
      downloading: "downloading",
      retrying: "retrying fulfilment",
      review: "waiting for admin review",
      awaiting_library: "awaiting library availability",
      failed: "fulfilment failed",
    };
    const stage = Object.hasOwn(stages, row.fulfilment)
      ? stages[row.fulfilment]
      : "awaiting fulfilment";
    return `Approved · ${stage}`;
  }
  if (row.media_type === "book") {
    return row.fulfilment === "library" && row.library_content_id
      ? "In your library"
      : "Awaiting library availability";
  }
  return row.fulfilment === "manual" ? "Fulfilled by an admin" : "In your library";
}
function profileAuthority(context: ProfileRequestContextSnapshot | null) {
  if (!context) throw new Error("Select a profile before opening requests.");
  return context;
}
export const bookRequestsApi = {
  capability: (context = captureProfileRequestContext()) =>
    nativeApiWithProfileRequestContext<BookRequestCapability>(
      "/book-requests/capability",
      profileAuthority(context),
    ),
  mine: (context = captureProfileRequestContext(), offset = 0) =>
    nativeApiWithProfileRequestContext<{ requests: BookRequest[] }>(
      `/book-requests/mine?limit=100&offset=${offset}`,
      profileAuthority(context),
    ),
  create: (input: BookRequestInput, key: string, context: ProfileRequestContextSnapshot | null) =>
    nativeApiWithProfileRequestContext<BookRequest>(
      "/book-requests",
      profileAuthority(context),
      { method: "POST", headers: { "Idempotency-Key": key }, body: JSON.stringify(input) },
      "idempotentLifecycle",
    ),
  cancel: (row: BookRequest, context: ProfileRequestContextSnapshot | null) =>
    nativeApiWithProfileRequestContext<BookRequest>(
      `/book-requests/${encodeURIComponent(row.id)}/cancel`,
      profileAuthority(context),
      { method: "POST", body: JSON.stringify({ expected_revision: row.revision }) },
      "none",
    ),
  adminList: (context: AdminRequestContext | null, offset = 0) =>
    adminV2Api<{ requests: BookRequest[] }>(
      `/organization/book-requests?limit=100&offset=${offset}`,
      {},
      "safe",
      context,
    ),
  adminAction: (
    row: BookRequest,
    action: BookRequestAction,
    reason: string,
    context: AdminRequestContext | null,
  ) =>
    adminV2Api<BookRequest>(
      `/organization/book-requests/${encodeURIComponent(row.id)}/${action}`,
      { method: "POST", body: JSON.stringify({ expected_revision: row.revision, reason }) },
      "none",
      context,
    ),
};

export const ebookRequestsApi = {
  capability: (context = captureProfileRequestContext()) =>
    nativeApiWithProfileRequestContext<BookRequestCapability>(
      "/ebook-requests/capability",
      profileAuthority(context),
    ),
  mine: (context = captureProfileRequestContext(), offset = 0) =>
    nativeApiWithProfileRequestContext<{ requests: BookRequest[] }>(
      `/ebook-requests/mine?limit=100&offset=${offset}`,
      profileAuthority(context),
    ),
  get: (id: string, context = captureProfileRequestContext()) =>
    nativeApiWithProfileRequestContext<BookRequest>(
      `/ebook-requests/${encodeURIComponent(id)}`,
      profileAuthority(context),
    ),
  create: (input: EbookRequestInput, key: string, context: ProfileRequestContextSnapshot | null) =>
    nativeApiWithProfileRequestContext<BookRequest>(
      "/ebook-requests",
      profileAuthority(context),
      { method: "POST", headers: { "Idempotency-Key": key }, body: JSON.stringify(input) },
      "idempotentLifecycle",
    ),
  cancel: (row: BookRequest, context: ProfileRequestContextSnapshot | null) =>
    nativeApiWithProfileRequestContext<BookRequest>(
      `/ebook-requests/${encodeURIComponent(row.id)}/cancel`,
      profileAuthority(context),
      { method: "POST", body: JSON.stringify({ expected_revision: row.revision }) },
      "none",
    ),
  adminList: (context: AdminRequestContext | null, offset = 0) =>
    adminV2Api<{ requests: BookRequest[] }>(
      `/organization/ebook-requests?limit=100&offset=${offset}`,
      {},
      "safe",
      context,
    ),
  adminAction: (
    row: BookRequest,
    action: EbookRequestAction,
    reason: string,
    context: AdminRequestContext | null,
  ) =>
    adminV2Api<BookRequest>(
      `/organization/ebook-requests/${encodeURIComponent(row.id)}/${action}`,
      { method: "POST", body: JSON.stringify({ expected_revision: row.revision, reason }) },
      "none",
      context,
    ),
  integrations: (context: AdminRequestContext | null) =>
    adminV2Api<EbookRequestIntegrations>(
      "/organization/ebook-request-integrations",
      {},
      "safe",
      context,
    ),
  setPolicy: (enabled: boolean, context: AdminRequestContext | null) =>
    adminV2Api<{ enabled: boolean }>(
      "/organization/ebook-request-policy",
      { method: "PUT", body: JSON.stringify({ enabled }) },
      "none",
      context,
    ),
  createIntegration: (input: EbookRequestIntegrationInput, context: AdminRequestContext | null) =>
    adminV2Api<EbookRequestIntegrations["integrations"][number]>(
      "/organization/ebook-request-integrations",
      { method: "POST", body: JSON.stringify(input) },
      "none",
      context,
    ),
  setLibrary: (id: string, libraryId: number, context: AdminRequestContext | null) =>
    adminV2Api<void>(
      `/organization/ebook-request-integrations/${encodeURIComponent(id)}/library`,
      { method: "PUT", body: JSON.stringify({ library_id: libraryId }) },
      "none",
      context,
    ),
  testIntegration: (id: string, context: AdminRequestContext | null) =>
    adminV2Api<RequestIntegrationTestResult>(
      `/organization/ebook-request-integrations/${encodeURIComponent(id)}/test`,
      { method: "POST" },
      "none",
      context,
    ),
};

function filenameFromContentDisposition(header: string | null, fallback: string): string {
  if (header) {
    const starMatch = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(header);
    if (starMatch?.[1]) {
      try {
        return decodeURIComponent(starMatch[1].trim());
      } catch {
        // Fall through to plain filename parsing.
      }
    }
    const plainMatch = /filename\s*=\s*"([^"]+)"|filename\s*=\s*([^;]+)/i.exec(header);
    const raw = (plainMatch?.[1] ?? plainMatch?.[2] ?? "").trim();
    if (raw) return raw;
  }
  const safe = fallback.replace(/[\\/:*?"<>|]+/g, " ").trim() || "ebook";
  return `${safe}.epub`;
}

export async function downloadEbookExport(
  contentId: string,
  fallbackTitle: string,
  context: ProfileRequestContextSnapshot | null,
): Promise<void> {
  const snapshot = profileAuthority(context);
  const { res } = await fetchWithSession(
    `/api/bloem/v2/ebooks/${encodeURIComponent(contentId)}/export`,
    {
      method: "GET",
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
  if (!res.ok) {
    throw new Error(`Export failed (${res.status})`);
  }
  const blob = await res.blob();
  const filename = filenameFromContentDisposition(
    res.headers.get("Content-Disposition"),
    fallbackTitle,
  );
  const objectUrl = URL.createObjectURL(blob);
  try {
    const link = document.createElement("a");
    link.href = objectUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}
