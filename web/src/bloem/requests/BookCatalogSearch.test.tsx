import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiClientError, setAccessToken, setProfileId, setProfileToken } from "@/api/client";
import { catalogResult, renderWithProviders } from "./testSupport";

const mocks = vi.hoisted(() => ({
  search: vi.fn(),
  top: vi.fn(),
  resolve: vi.fn(),
  cover: vi.fn(),
  create: vi.fn(),
  ebookCreate: vi.fn(),
}));
vi.mock("@/api/bloemBookCatalog", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/bloemBookCatalog")>("@/api/bloemBookCatalog");
  return {
    ...actual,
    bookCatalogApi: { search: mocks.search, top: mocks.top, resolve: mocks.resolve },
    fetchCoverBlob: mocks.cover,
  };
});
vi.mock("@/api/bloemBookRequests", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/bloemBookRequests")>("@/api/bloemBookRequests");
  return {
    ...actual,
    bookRequestsApi: { create: mocks.create },
    ebookRequestsApi: { create: mocks.ebookCreate },
  };
});
import { BookCatalogSearch } from "./BookCatalogSearch";

function mount(options: { ebook?: boolean; canRequest?: boolean } = {}) {
  const onManual = vi.fn();
  const onNeedsManual = vi.fn();
  renderWithProviders(
    <BookCatalogSearch
      ebook={options.ebook ?? false}
      otherSupported={false}
      canRequest={options.canRequest ?? true}
      cache="bloem-book-requests"
      scope={["test"]}
      onManual={onManual}
      onNeedsManual={onNeedsManual}
    />,
  );
  return { onManual, onNeedsManual };
}
const box = () => screen.getByRole("searchbox");
function type(value: string) {
  fireEvent.change(box(), { target: { value } });
}

beforeEach(() => {
  setAccessToken("account-a");
  setProfileId("viewer");
  setProfileToken(null);
  mocks.search.mockReset().mockResolvedValue({ results: [], sources_failed: false });
  mocks.top.mockReset().mockResolvedValue({ sections: [] });
  mocks.resolve.mockReset();
  mocks.cover.mockReset().mockRejectedValue(new Error("no cover in tests"));
  mocks.create.mockReset().mockResolvedValue({});
  mocks.ebookCreate.mockReset().mockResolvedValue({});
});
afterEach(() => vi.useRealTimers());

describe("search timing", () => {
  it("searches on Enter and never under 3 characters", async () => {
    mount();
    type("du");
    fireEvent.submit(box().closest("form")!);
    expect(mocks.search).not.toHaveBeenCalled();
    type("  dune ");
    fireEvent.submit(box().closest("form")!);
    await waitFor(() => expect(mocks.search).toHaveBeenCalledTimes(1));
    expect(mocks.search.mock.calls[0]?.slice(0, 2)).toEqual(["audiobook", "dune"]);
  });

  it("searches after 600 ms of idle time, not before", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    mount();
    type("dune");
    await act(async () => {
      vi.advanceTimersByTime(599);
    });
    expect(mocks.search).not.toHaveBeenCalled();
    await act(async () => {
      vi.advanceTimersByTime(1);
    });
    vi.useRealTimers();
    await waitFor(() => expect(mocks.search).toHaveBeenCalledTimes(1));
  });

  it("does not search for two characters after the idle time", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    mount();
    type("du");
    await act(async () => {
      vi.advanceTimersByTime(2000);
    });
    vi.useRealTimers();
    expect(mocks.search).not.toHaveBeenCalled();
  });

  it("shows only the newest query's results", async () => {
    let finishOld: (value: unknown) => void = () => {};
    mocks.search.mockImplementation((_kind: string, q: string) =>
      q === "old query"
        ? new Promise((resolve) => (finishOld = resolve))
        : Promise.resolve({ results: [catalogResult("New book")], sources_failed: false }),
    );
    mount();
    type("old query");
    fireEvent.submit(box().closest("form")!);
    await waitFor(() => expect(mocks.search).toHaveBeenCalledTimes(1));
    type("new query");
    fireEvent.submit(box().closest("form")!);
    expect(await screen.findByText("New book")).toBeInTheDocument();
    await act(async () =>
      finishOld({ results: [catalogResult("Old book")], sources_failed: false }),
    );
    expect(screen.queryByText("Old book")).not.toBeInTheDocument();
    expect(screen.getByText("New book")).toBeInTheDocument();
  });

  it("loads the next page of results with Show more", async () => {
    mocks.search.mockImplementation((_kind: string, _q: string, page: number) =>
      Promise.resolve(
        page === 1
          ? { results: [catalogResult("First page")], sources_failed: false, has_more: true }
          : { results: [catalogResult("Second page")], sources_failed: false, has_more: false },
      ),
    );
    mount();
    type("dune");
    fireEvent.submit(box().closest("form")!);
    fireEvent.click(await screen.findByRole("button", { name: "Show more" }));
    expect(await screen.findByText("Second page")).toBeInTheDocument();
    expect(screen.getByText("First page")).toBeInTheDocument();
    expect(mocks.search.mock.calls.map((call) => call.slice(1, 3))).toEqual([
      ["dune", 1],
      ["dune", 2],
    ]);
    expect(screen.queryByRole("button", { name: "Show more" })).not.toBeInTheDocument();
  });

  it("tells the viewer to wait on 429 and does not retry", async () => {
    mocks.search.mockRejectedValue(
      Object.assign(new ApiClientError(429, "rate_limit_exceeded", "slow down"), {
        body: { retry_after: 17 },
      }),
    );
    mount();
    type("dune");
    fireEvent.submit(box().closest("form")!);
    expect(await screen.findByRole("alert")).toHaveTextContent("17");
    expect(mocks.search).toHaveBeenCalledTimes(1);
  });
});

describe("results", () => {
  it("shows cover slot, title, authors, narrator and length, and marks", async () => {
    mocks.search.mockResolvedValue({
      sources_failed: false,
      results: [
        catalogResult("Dune", {
          narrators: ["Scott Brick"],
          duration_minutes: 1275,
          year: 2007,
          cover_url: "/api/bloem/v2/book-catalog/covers/abc",
          marks: { in_library: false, requested_by_you: false, requested_here: true },
        }),
        catalogResult("Emma", {
          marks: {
            in_library: true,
            library_item_id: "item-9",
            requested_by_you: false,
            requested_here: false,
          },
        }),
        catalogResult("Persuasion", {
          marks: { in_library: false, requested_by_you: true, requested_here: true },
        }),
      ],
    });
    mount();
    type("dune");
    fireEvent.submit(box().closest("form")!);
    expect(await screen.findByText("Dune")).toBeInTheDocument();
    expect(screen.getAllByText("Frank Herbert")).toHaveLength(3);
    expect(screen.getByText("Narrated by Scott Brick")).toBeInTheDocument();
    expect(screen.getByText(/21 h 15 min/)).toBeInTheDocument();
    expect(screen.getByText("Requested here")).toBeInTheDocument();
    expect(screen.getByText("Requested by you")).toBeInTheDocument();
    await waitFor(() =>
      expect(mocks.cover.mock.calls[0]?.[0]).toBe("/api/bloem/v2/book-catalog/covers/abc"),
    );
    const open = screen.getByRole("link", { name: "Open Emma" });
    expect(open).toHaveAttribute("href", "/item/item-9");
    expect(screen.getByText("In library")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Emma/ })).not.toBeInTheDocument();
  });

  it("shows the sources-down message with the manual form link", async () => {
    mocks.search.mockResolvedValue({ results: [], sources_failed: true });
    const { onManual } = mount();
    type("dune");
    fireEvent.submit(box().closest("form")!);
    expect(await screen.findByText(/Book search is unavailable right now/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Can’t find it/ }));
    expect(onManual).toHaveBeenCalled();
  });
});

describe("top books", () => {
  it("lists charts, trending and popular here in order and hides empty sections", async () => {
    mocks.top.mockResolvedValue({
      sections: [
        { id: "popular_here", results: [catalogResult("Pop")] },
        { id: "trending", results: [] },
        { id: "charts", results: [catalogResult("Chart")] },
      ],
    });
    mount();
    const headings = await screen.findAllByRole("heading", { level: 2 });
    expect(headings.map((h) => h.textContent)).toEqual([
      "Top audiobooks this week",
      "Popular here",
    ]);
    expect(screen.queryByText("Trending on Open Library")).not.toBeInTheDocument();
    expect(mocks.top).toHaveBeenCalledWith("audiobook", expect.anything(), expect.anything());
  });
});

describe("picking a result", () => {
  const audiobook = catalogResult("Dune", { asin: "B002V0QK4C" });

  async function pickDune() {
    mocks.search.mockResolvedValue({ results: [audiobook], sources_failed: false });
    mocks.resolve.mockResolvedValue({ ...audiobook, isbn: "9780441172719" });
    const handlers = mount();
    type("dune");
    fireEvent.submit(box().closest("form")!);
    fireEvent.click(await screen.findByRole("button", { name: /Dune/ }));
    return { ...handlers, dialog: await screen.findByRole("dialog") };
  }

  it("shows the identifier that will be sent and files with catalog_result_id and a key", async () => {
    const { dialog } = await pickDune();
    expect(await within(dialog).findByText(/ISBN 9780441172719/)).toBeInTheDocument();
    expect(within(dialog).getByText(/ASIN B002V0QK4C/)).toBeInTheDocument();
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "please" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Request audiobook" }));
    await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(1));
    const [input, key] = mocks.create.mock.calls[0] as [Record<string, string>, string];
    expect(input.catalog_result_id).toBe("id-Dune");
    expect(input.note).toBe("please");
    expect(key).toMatch(/^[0-9a-f-]{16,}$/);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("re-runs the search and says to pick again on catalog_result_expired", async () => {
    mocks.create.mockRejectedValue(
      new ApiClientError(409, "catalog_result_expired", "search again"),
    );
    const { dialog } = await pickDune();
    await within(dialog).findByText(/ISBN 9780441172719/);
    fireEvent.click(within(dialog).getByRole("button", { name: "Request audiobook" }));
    expect(await screen.findByText(/That result has expired/)).toBeInTheDocument();
    await waitFor(() => expect(mocks.search).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("opens the manual form prefilled when an ebook has no ISBN", async () => {
    const ebook = catalogResult("Dune", { kind: "ebook", authors: ["Frank Herbert", "Brian"] });
    mocks.search.mockResolvedValue({ results: [ebook], sources_failed: false });
    mocks.resolve.mockResolvedValue(ebook);
    const { onNeedsManual } = mount({ ebook: true });
    type("dune");
    fireEvent.submit(box().closest("form")!);
    fireEvent.click(await screen.findByRole("button", { name: /Dune/ }));
    await waitFor(() =>
      expect(onNeedsManual).toHaveBeenCalledWith({ title: "Dune", author: "Frank Herbert, Brian" }),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(mocks.ebookCreate).not.toHaveBeenCalled();
  });
});
