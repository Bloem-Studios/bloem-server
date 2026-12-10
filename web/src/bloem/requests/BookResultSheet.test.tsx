import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiClientError, setAccessToken, setProfileId, setProfileToken } from "@/api/client";
import { catalogResult, renderWithProviders } from "./testSupport";

const mocks = vi.hoisted(() => ({ resolve: vi.fn(), cover: vi.fn() }));
vi.mock("@/api/bloemBookCatalog", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/bloemBookCatalog")>("@/api/bloemBookCatalog");
  return {
    ...actual,
    bookCatalogApi: { search: vi.fn(), top: vi.fn(), resolve: mocks.resolve },
    fetchCoverBlob: mocks.cover,
  };
});
import { BookResultSheet } from "./BookResultSheet";

function mount(
  props: Partial<React.ComponentProps<typeof BookResultSheet>> & {
    result?: ReturnType<typeof catalogResult>;
  },
) {
  const handlers = {
    onClose: vi.fn(),
    onRequest: vi.fn(),
    onNeedsManual: vi.fn(),
    onExpired: vi.fn(),
  };
  renderWithProviders(
    <BookResultSheet
      result={catalogResult("Dune", { kind: "ebook" })}
      ebook
      canRequest
      otherSupported={false}
      pending={false}
      scope={["test"]}
      {...handlers}
      {...props}
    />,
  );
  return handlers;
}

beforeEach(() => {
  setAccessToken("account-a");
  setProfileId("viewer");
  setProfileToken(null);
  mocks.resolve.mockReset();
  mocks.cover.mockReset().mockRejectedValue(new Error("no cover in tests"));
});

describe("BookResultSheet", () => {
  it("keeps Request off until the ISBN is resolved, then requests with the resolved book", async () => {
    mocks.resolve.mockResolvedValue(
      catalogResult("Dune", { kind: "ebook", isbn: "9780441172719" }),
    );
    const { onRequest } = mount({});
    expect(screen.getByRole("button", { name: "Request ebook" })).toBeDisabled();
    expect(await screen.findByText("ISBN 9780441172719")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Request ebook" })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Request ebook" }));
    expect(onRequest).toHaveBeenCalledWith(expect.objectContaining({ note: "", alsoOther: false }));
  });

  it("hands an ebook without an ISBN to the manual form", async () => {
    mocks.resolve.mockResolvedValue(catalogResult("Dune", { kind: "ebook" }));
    const { onNeedsManual } = mount({});
    await waitFor(() => expect(onNeedsManual).toHaveBeenCalledTimes(1));
  });

  it("reports an expired result", async () => {
    mocks.resolve.mockRejectedValue(new ApiClientError(409, "catalog_result_expired", "gone"));
    const { onExpired } = mount({});
    await waitFor(() => expect(onExpired).toHaveBeenCalledTimes(1));
  });

  it("lets an audiobook be requested without an ASIN", async () => {
    mocks.resolve.mockResolvedValue(catalogResult("Dune"));
    mount({ ebook: false, result: catalogResult("Dune") });
    expect(await screen.findByText(/No identifier found/)).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Request audiobook" })).toBeEnabled(),
    );
  });

  it("shows Open instead of Request for a book already in the library", async () => {
    const inLibrary = catalogResult("Dune", {
      marks: {
        in_library: true,
        library_item_id: "item-3",
        requested_by_you: false,
        requested_here: false,
      },
    });
    mocks.resolve.mockResolvedValue(inLibrary);
    mount({ ebook: false, result: inLibrary });
    expect(await screen.findByRole("link", { name: "Open" })).toHaveAttribute(
      "href",
      "/item/item-3",
    );
    expect(screen.queryByRole("button", { name: "Request audiobook" })).not.toBeInTheDocument();
  });

  it("never shows an ebook result's own ISBN before it is resolved", async () => {
    mocks.resolve.mockReturnValue(new Promise(() => {}));
    mount({ result: catalogResult("Dune", { kind: "ebook", isbn: "9783453523364" }) });
    expect(await screen.findByText(/Checking the book’s identifiers/)).toBeInTheDocument();
    expect(screen.queryByText(/9783453523364/)).not.toBeInTheDocument();
  });

  it("always describes the book: authors, else narrators, else its kind", async () => {
    mocks.resolve.mockReturnValue(new Promise(() => {}));
    mount({
      ebook: false,
      result: catalogResult("Dune", { authors: [], narrators: ["Scott Brick"] }),
    });
    expect(
      (await screen.findByRole("dialog")).querySelector("[data-slot=dialog-description]"),
    ).toHaveTextContent("Narrated by Scott Brick");
    // The narrator line is not repeated in the body.
    expect(screen.getAllByText("Narrated by Scott Brick")).toHaveLength(1);
  });

  it("falls back to the kind of book when there is no author or narrator", async () => {
    mocks.resolve.mockReturnValue(new Promise(() => {}));
    mount({ result: catalogResult("Dune", { kind: "ebook", authors: [] }) });
    expect(
      (await screen.findByRole("dialog")).querySelector("[data-slot=dialog-description]"),
    ).toHaveTextContent("Ebook");
  });

  it("keeps Request off when the audiobook lookup failed", async () => {
    mocks.resolve.mockRejectedValue(new Error("boom"));
    mount({ ebook: false, result: catalogResult("Dune") });
    expect(await screen.findByText(/Couldn’t check this book/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Request audiobook" })).toBeDisabled();
  });
});
