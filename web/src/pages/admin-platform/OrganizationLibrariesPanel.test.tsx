// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { adminV2Api } from "@/api/adminV2Client";
import { OrganizationLibrariesPanel } from "./OrganizationLibrariesPanel";

vi.mock("@/api/adminV2Client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/adminV2Client")>();
  return { ...actual, adminV2Api: vi.fn() };
});

const orgId = "22222222-2222-2222-2222-222222222222";

function renderPanel() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <OrganizationLibrariesPanel organizationID={orgId} />
    </QueryClientProvider>,
  );
}

describe("OrganizationLibrariesPanel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it("lists platform libraries, filters by search, and toggles grant/revoke", async () => {
    const user = userEvent.setup();
    let grantedIds = new Set<number>([10]);

    vi.mocked(adminV2Api).mockImplementation(async (path, init) => {
      const url = String(path);
      if (url === `/platform/organizations/${orgId}/libraries` && !init?.method) {
        return {
          libraries: [
            { folder_id: 10, name: "Cinema Classics", type: "movies", granted: grantedIds.has(10) },
            { folder_id: 20, name: "Audio Shelf", type: "audiobooks", granted: grantedIds.has(20) },
          ],
        } as never;
      }
      if (url === `/platform/organizations/${orgId}/libraries/20` && init?.method === "PUT") {
        grantedIds = new Set([...grantedIds, 20]);
        return {
          library: { folder_id: 20, name: "Audio Shelf", type: "audiobooks", granted: true },
          policy_revision: 5,
        } as never;
      }
      if (url === `/platform/organizations/${orgId}/libraries/10` && init?.method === "DELETE") {
        grantedIds = new Set([...grantedIds].filter((id) => id !== 10));
        return {
          folder_id: 10,
          revoked: true,
          access_groups_pruned: 0,
          users_pruned: 0,
          invitations_pruned: 0,
          policy_revision: 6,
        } as never;
      }
      return {} as never;
    });

    renderPanel();

    expect(await screen.findByText("Cinema Classics")).toBeInTheDocument();
    expect(screen.getByText("Audio Shelf")).toBeInTheDocument();
    expect(screen.getByText("1 of 2 granted")).toBeInTheDocument();
    expect(screen.getByText("Movies")).toBeInTheDocument();
    expect(screen.getByText("Audiobooks")).toBeInTheDocument();
    expect(screen.getByText("Granted")).toBeInTheDocument();
    expect(screen.getByText("Not granted")).toBeInTheDocument();

    // Grant Audio Shelf
    await user.click(screen.getByRole("button", { name: "Grant Audio Shelf" }));
    await waitFor(() =>
      expect(vi.mocked(adminV2Api)).toHaveBeenCalledWith(
        `/platform/organizations/${orgId}/libraries/20`,
        { method: "PUT" },
      ),
    );
    expect(await screen.findByText("2 of 2 granted")).toBeInTheDocument();

    // Search filters rows
    await user.type(screen.getByRole("searchbox", { name: "Filter platform libraries" }), "cinema");
    expect(screen.getByText("Cinema Classics")).toBeInTheDocument();
    expect(screen.queryByText("Audio Shelf")).not.toBeInTheDocument();

    // Revoke Cinema Classics
    await user.click(screen.getByRole("button", { name: "Revoke Cinema Classics" }));
    await waitFor(() =>
      expect(vi.mocked(adminV2Api)).toHaveBeenCalledWith(
        `/platform/organizations/${orgId}/libraries/10`,
        { method: "DELETE" },
      ),
    );
    expect(await screen.findByText("1 of 2 granted")).toBeInTheDocument();
  });

  it("renders an empty message when no platform libraries exist", async () => {
    vi.mocked(adminV2Api).mockResolvedValue({ libraries: [] } as never);

    renderPanel();

    expect(
      await screen.findByText("No platform-owned libraries are available to grant."),
    ).toBeInTheDocument();
  });
});
