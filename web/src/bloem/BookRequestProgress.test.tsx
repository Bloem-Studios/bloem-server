import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { BookRequest } from "@/api/bloemBookRequests";
import { BookRequestProgress } from "./BookRequestProgress";

function makeRequest(overrides: Partial<BookRequest> = {}): BookRequest {
  return {
    id: "req-1",
    organization_id: "org-1",
    media_type: "book",
    title: "Meditations",
    author: "Marcus Aurelius",
    status: "approved",
    outcome: "active",
    requested_by_user_id: 1,
    requested_by_profile_id: "profile-1",
    fulfilment: "queued",
    revision: 1,
    created_at: "2026-12-06T00:00:00Z",
    updated_at: "2026-12-06T00:00:00Z",
    ...overrides,
  };
}

describe("BookRequestProgress", () => {
  it("marks Fulfilling as the active step for queued/downloading requests", () => {
    render(<BookRequestProgress row={makeRequest({ fulfilment: "downloading" })} />);
    const step = screen.getByText("Fulfilling").closest("li");
    expect(step).toHaveAttribute("aria-current", "step");
  });

  it("marks Indexing as the active step for awaiting_library requests", () => {
    render(<BookRequestProgress row={makeRequest({ fulfilment: "awaiting_library" })} />);
    const step = screen.getByText("Indexing").closest("li");
    expect(step).toHaveAttribute("aria-current", "step");
  });

  it("renders nothing for declined or cancelled requests", () => {
    const { container } = render(
      <BookRequestProgress row={makeRequest({ outcome: "declined" })} />,
    );
    expect(container).toBeEmptyDOMElement();
  });
});
