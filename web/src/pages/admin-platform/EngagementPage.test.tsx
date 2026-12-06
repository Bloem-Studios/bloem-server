// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { adminV2Api } from "@/api/adminV2Client";
import EngagementPage from "./EngagementPage";

vi.mock("@/api/adminV2Client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/adminV2Client")>();
  return {
    ...actual,
    adminV2Api: vi.fn(),
    captureAdminRequestContext: () => ({ key: "platform", generation: 1 }),
  };
});

vi.mock("@/contexts/AdminContextProvider", () => ({
  useAdminContext: () => ({
    active: { key: "platform", scope: "platform", name: "Platform" },
  }),
}));

vi.mock("@/hooks/queries/useBloemCapabilities", () => ({
  useBloemCapabilities: () => ({
    isPending: false,
    isError: false,
    data: { feature_tokens: ["platform_engagement_authoring_v1"] },
    refetch: vi.fn(),
  }),
}));

describe("EngagementPage", () => {
  beforeEach(() => {
    vi.mocked(adminV2Api).mockImplementation(async (path) => {
      if (path === "/platform/promotions") {
        return {
          promotions: [
            {
              id: "camp-active",
              headline: "Winter Reading Challenge",
              surfaces: ["home"],
              starts_at: "2020-01-01T00:00:00Z",
              ends_at: "2099-01-01T00:00:00Z",
            },
            {
              id: "camp-ended",
              headline: "Autumn Sale",
              surfaces: ["detail"],
              starts_at: "2020-01-01T00:00:00Z",
              ends_at: "2021-01-01T00:00:00Z",
            },
          ],
        } as never;
      }
      return { packs: [], storage_available: false } as never;
    });
  });

  afterEach(() => {
    cleanup();
    vi.mocked(adminV2Api).mockReset();
  });

  it("badges campaign schedule state and filters by status and search", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <EngagementPage />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Winter Reading Challenge")).toBeInTheDocument();
    expect(screen.getByText("Autumn Sale")).toBeInTheDocument();
    expect(screen.getByText("Active")).toBeInTheDocument();
    expect(screen.getByText("Ended")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Active (1)" }));
    expect(screen.getByText("Winter Reading Challenge")).toBeInTheDocument();
    expect(screen.queryByText("Autumn Sale")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "All (2)" }));
    fireEvent.change(screen.getByRole("searchbox", { name: "Search campaigns…" }), {
      target: { value: "autumn" },
    });
    expect(screen.getByText("Autumn Sale")).toBeInTheDocument();
    expect(screen.queryByText("Winter Reading Challenge")).not.toBeInTheDocument();
  });
});
