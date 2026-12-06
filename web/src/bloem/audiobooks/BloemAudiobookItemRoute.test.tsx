import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import type { ItemDetail } from "@/api/types";
import { V2ProblemError } from "@/api/v2/request";
import type { AudiobookFile } from "@/lib/audiobooks/types";
import {
  F1_LOCAL_ID,
  F1_NATIVE_ID,
  F1_WIRE,
  F2_WIRE,
  F4_WIRE,
  F7_CAPABILITIES,
  fixtureItem,
} from "./fixtures";
import { presentationChoiceKey } from "./presentationChoice";

const mocks = vi.hoisted(() => ({
  query: {} as {
    data?: ItemDetail;
    isLoading?: boolean;
    isFetching?: boolean;
    error?: unknown;
  },
  capabilityCalls: [] as boolean[],
  capabilities: { data: undefined as { feature_tokens: string[] } | undefined, isPending: false },
  profileId: "profile-a",
  downloadAllowed: false,
  controller: null as null | {
    active: null;
    activeRequest: null | { contentId: string; files: AudiobookFile[] };
    isBackgroundBarVisible: boolean;
    startPlayback: ReturnType<typeof vi.fn>;
    stopPlayback: ReturnType<typeof vi.fn>;
    toggleActivePlayback: ReturnType<typeof vi.fn>;
  },
}));

vi.mock("@/hooks/queries/catalogRead", () => ({
  useCatalogItemDetail: () => ({
    isLoading: false,
    isFetching: false,
    error: null,
    refetch: vi.fn(),
    ...mocks.query,
  }),
}));
vi.mock("@/hooks/queries/useBloemCapabilities", () => ({
  useBloemCapabilities: (enabled: boolean) => {
    mocks.capabilityCalls.push(enabled);
    return enabled ? mocks.capabilities : { data: undefined, isPending: true };
  },
}));
vi.mock("@/hooks/useCurrentProfile", () => ({
  useCurrentProfile: () => ({ profile: { id: mocks.profileId } }),
}));
// Silo's AudiobookContent offers curation actions (Silo #4026); the listener here
// is no curator, and the actions' query and dialogs stay out of these tests.
vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => ({ user: { role: "user", download_allowed: mocks.downloadAllowed } }),
}));
vi.mock("@/hooks/queries/items", () => ({
  useRefreshItemMetadata: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock("@/components/EditMetadataDialog", () => ({ default: () => null }));
vi.mock("@/components/MatchItemDialog", () => ({ default: () => null }));
vi.mock("@/components/RefreshMetadataDialog", () => ({ default: () => null }));
vi.mock("@/pages/audiobooks/player/audiobookPlaybackContext", () => ({
  useAudiobookPlaybackController: () => mocks.controller,
}));
vi.mock("@/pages/ItemDetail/useThemeMusic", () => ({ useThemeMusic: () => undefined }));
vi.mock("@/components/AddToCollectionDialog", () => ({ default: () => null }));
vi.mock("@/pages/audiobooks/components/NarratorPicker", () => ({ NarratorPicker: () => null }));
vi.mock("@/pages/audiobooks/components/RelatedRail", () => ({ RelatedRail: () => null }));
vi.mock("@/pages/audiobooks/components/ChaptersSection", () => ({
  ChaptersSection: ({ files }: { files: AudiobookFile[] }) => (
    <ol aria-label="Chapters">
      {files.flatMap((file) =>
        (file.chapters ?? []).map((chapter) => (
          <li key={`${file.id}:${chapter.index}`}>{chapter.title}</li>
        )),
      )}
    </ol>
  ),
}));

import BloemAudiobookItemRoute from "./BloemAudiobookItemRoute";

function renderRoute(path = "/item/7301928374650001") {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route
          path="/item/:id"
          element={<BloemAudiobookItemRoute itemDetail={<div data-testid="silo-item-detail" />} />}
        />
      </Routes>
    </MemoryRouter>,
  );
}

// The book's length, as Silo's page lists it among the book's facts.
function shownLength() {
  return screen.getByText("Length").nextElementSibling?.textContent;
}

function startedFileIds() {
  const input = mocks.controller!.startPlayback.mock.lastCall?.[0] as {
    files: AudiobookFile[];
    initialPositionSeconds: number;
  };
  return { ids: input.files.map((file) => file.id), at: input.initialPositionSeconds };
}

beforeEach(() => {
  localStorage.clear();
  // Cold resume would otherwise back up ten seconds.
  localStorage.setItem("audiobook-smart-rewind", "false");
  mocks.query = { data: fixtureItem(F1_WIRE) };
  mocks.capabilityCalls = [];
  mocks.capabilities = { data: F7_CAPABILITIES, isPending: false };
  mocks.profileId = "profile-a";
  mocks.downloadAllowed = false;
  mocks.controller = {
    active: null,
    activeRequest: null,
    isBackgroundBarVisible: false,
    startPlayback: vi.fn(),
    stopPlayback: vi.fn(),
    toggleActivePlayback: vi.fn(),
  };
});

afterEach(() => {
  localStorage.clear();
});

describe("BloemAudiobookItemRoute", () => {
  it("resumes the chosen presentation only, at the book position", async () => {
    renderRoute();

    expect(screen.queryByTestId("silo-item-detail")).toBeNull();
    const picker = screen.getByRole("radiogroup", { name: "Recording" });
    expect(within(picker).getByRole("radio", { name: /Remote copy \(beta\)/ })).toHaveAttribute(
      "data-state",
      "checked",
    );
    expect(shownLength()).toBe("3 min");

    await userEvent.click(screen.getByRole("button", { name: /Resume/ }));
    expect(startedFileIds()).toEqual({ ids: [601, 602], at: 100 });
  });

  it("plays only the local pair once the listener picks it, and remembers the pick", async () => {
    renderRoute();

    await userEvent.click(screen.getByRole("radio", { name: /Local copy/ }));
    expect(shownLength()).toBe("4 min");
    expect(
      within(screen.getByRole("list", { name: "Chapters" }))
        .getAllByRole("listitem")
        .map((entry) => entry.textContent),
    ).toEqual(["01 - Opening", "02 - Middle"]);

    await userEvent.click(screen.getByRole("button", { name: /Resume/ }));
    expect(startedFileIds()).toEqual({ ids: [501, 502], at: 100 });
    expect(
      localStorage.getItem(
        presentationChoiceKey({
          server: window.location.origin,
          profileId: "profile-a",
          contentId: "7301928374650001",
        }),
      ),
    ).toBe(F1_LOCAL_ID);
  });

  it("keeps the remembered choice per profile", () => {
    localStorage.setItem(
      presentationChoiceKey({
        server: window.location.origin,
        profileId: "profile-b",
        contentId: "7301928374650001",
      }),
      F1_LOCAL_ID,
    );
    const view = renderRoute();
    expect(screen.getByRole("radio", { name: /Remote copy/ })).toHaveAttribute(
      "data-state",
      "checked",
    );

    mocks.profileId = "profile-b";
    view.rerender(
      <MemoryRouter initialEntries={["/item/7301928374650001"]}>
        <Routes>
          <Route
            path="/item/:id"
            element={
              <BloemAudiobookItemRoute itemDetail={<div data-testid="silo-item-detail" />} />
            }
          />
        </Routes>
      </MemoryRouter>,
    );
    expect(screen.getByRole("radio", { name: /Local copy/ })).toHaveAttribute(
      "data-state",
      "checked",
    );
  });

  it("auto-starts ?play=1 with the chosen presentation", () => {
    renderRoute("/item/7301928374650001?play=1");
    expect(startedFileIds()).toEqual({ ids: [601, 602], at: 100 });
  });

  it("marks native unavailable without the capability token and defaults to local", () => {
    mocks.capabilities = { data: { feature_tokens: [] }, isPending: false };
    renderRoute();

    const native = screen.getByRole("radio", { name: /Remote copy \(beta\)/ });
    expect(native).toBeDisabled();
    expect(native).toHaveTextContent(/Not available on this server/);
    expect(screen.getByRole("radio", { name: /Local copy/ })).toHaveAttribute(
      "data-state",
      "checked",
    );
  });

  it("waits for the capability answer before choosing, so ?play=1 never starts the wrong copy", () => {
    mocks.capabilities = { data: undefined, isPending: true };
    renderRoute("/item/7301928374650001?play=1");

    expect(mocks.controller!.startPlayback).not.toHaveBeenCalled();
    expect(screen.queryByRole("radiogroup")).toBeNull();
    expect(screen.queryByTestId("silo-item-detail")).toBeNull();
  });

  it("stops this book's playback when the listener switches recordings", async () => {
    const item = fixtureItem(F1_WIRE);
    mocks.controller!.activeRequest = {
      contentId: item.content_id,
      files: [601, 602].map((id) => ({ id, duration_seconds: 1 })),
    };
    renderRoute();

    expect(screen.getByRole("radio", { name: /Remote copy/ })).toHaveAttribute(
      "data-state",
      "checked",
    );
    await userEvent.click(screen.getByRole("radio", { name: /Local copy/ }));
    expect(mocks.controller!.stopPlayback).toHaveBeenCalledTimes(1);
  });

  it("shows single-track presentations and their own length (F2)", async () => {
    mocks.query = { data: fixtureItem(F2_WIRE) };
    renderRoute("/item/7301928374650002");

    expect(screen.getByRole("radio", { name: /Local copy/ })).toHaveAttribute(
      "data-state",
      "checked",
    );
    // Silo's page rounds to minutes, so the 2 s recording and the 4 s item
    // both read "1 min"; the files Listen starts prove which tracks it uses.
    expect(shownLength()).toBe("1 min");
    await userEvent.click(screen.getByRole("button", { name: /Listen/ }));
    expect(startedFileIds().ids).toEqual([701]);
  });

  it("hides download when the account cannot download, and lists only the chosen presentation's tracks when allowed", async () => {
    const first = renderRoute();
    expect(screen.queryByRole("button", { name: /download/i })).toBeNull();
    expect(screen.queryByRole("link", { name: /download/i })).toBeNull();
    first.unmount();

    mocks.downloadAllowed = true;
    renderRoute();
    await userEvent.click(screen.getByRole("button", { name: "Download" }));

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/Part 1/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Part 2/)).toBeInTheDocument();
    expect(dialog.textContent).not.toContain("bloem-storage:");
    expect(within(dialog).getAllByRole("button", { name: /Part / })).toHaveLength(2);
  });

  it("never shows a native file name", () => {
    renderRoute();
    expect(document.body.textContent).not.toContain("bloem-storage:");
  });

  it("delegates movies with multipart alternatives to the Silo page (F4)", () => {
    mocks.query = { data: fixtureItem(F4_WIRE) };
    renderRoute("/item/m-1");
    expect(screen.getByTestId("silo-item-detail")).toBeInTheDocument();
    expect(mocks.capabilityCalls.every((enabled) => !enabled)).toBe(true);
  });

  it("delegates an ordinary local audiobook to the Silo page", () => {
    const item = fixtureItem(F1_WIRE);
    mocks.query = { data: { ...item, versions: item.versions.slice(0, 2) } };
    renderRoute();
    expect(screen.getByTestId("silo-item-detail")).toBeInTheDocument();
  });

  it.each([
    ["loading", { data: undefined, isLoading: true }],
    [
      "not found",
      {
        data: fixtureItem(F1_WIRE),
        error: new V2ProblemError("getCatalogItem", {
          type: "https://silo.dev/problems/not_found",
          title: "Not found",
          status: 404,
          detail: "Item not found",
          instance: "/api/v2/catalog/items/7301928374650001",
        }),
      },
    ],
    ["failed", { data: undefined, error: new Error("boom") }],
  ])("delegates the %s state to the Silo page", (_, query) => {
    mocks.query = query as typeof mocks.query;
    renderRoute();
    expect(screen.getByTestId("silo-item-detail")).toBeInTheDocument();
  });

  it("does not mutate the cached detail payload", async () => {
    // fixtureItem is deeply frozen: a write anywhere would throw in strict mode.
    const item = fixtureItem(F1_WIRE);
    const before = JSON.stringify(item);
    mocks.query = { data: item };
    renderRoute();
    await act(async () => {
      await userEvent.click(screen.getByRole("radio", { name: /Local copy/ }));
    });
    expect(JSON.stringify(item)).toBe(before);
    expect(F1_NATIVE_ID).toContain("bloem-storage:");
  });
});
