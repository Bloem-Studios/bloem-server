// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { adminV2Api } from "@/api/adminV2Client";
import { OrganizationAdultEntitlementCard } from "./OrganizationAdultEntitlementCard";

vi.mock("@/api/adminV2Client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/adminV2Client")>();
  return { ...actual, adminV2Api: vi.fn() };
});

const orgId = "11111111-1111-1111-1111-111111111111";

function renderCard() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <OrganizationAdultEntitlementCard organizationID={orgId} />
    </QueryClientProvider>,
  );
}

describe("OrganizationAdultEntitlementCard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it("shows off-by-default state and requires confirmation before enabling", async () => {
    const user = userEvent.setup();
    vi.mocked(adminV2Api).mockImplementation(async (_path, init) => {
      if (init?.method === "PUT") {
        return {
          organization_id: orgId,
          enabled: true,
          updated_at: "2026-12-06T09:30:00Z",
        } as never;
      }
      return { organization_id: orgId, enabled: false } as never;
    });

    renderCard();

    expect(await screen.findByText("Off by default")).toBeInTheDocument();
    const toggle = screen.getByRole("switch", {
      name: "Allow private vault access for this organization",
    });
    expect(toggle).not.toBeChecked();

    await user.click(toggle);
    expect(
      await screen.findByText("Enable private vault entitlement for this organization?"),
    ).toBeInTheDocument();
    expect(vi.mocked(adminV2Api)).toHaveBeenCalledTimes(1);

    await user.click(screen.getByRole("button", { name: "Enable entitlement" }));
    await waitFor(() =>
      expect(vi.mocked(adminV2Api)).toHaveBeenCalledWith(
        `/platform/organizations/${orgId}/adult-entitlement`,
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ enabled: true }),
        }),
      ),
    );
    expect(await screen.findByText("Enabled")).toBeInTheDocument();
  });

  it("disables entitlement directly without an extra confirmation dialog", async () => {
    const user = userEvent.setup();
    vi.mocked(adminV2Api).mockImplementation(async (_path, init) => {
      if (init?.method === "PUT") {
        return { organization_id: orgId, enabled: false } as never;
      }
      return { organization_id: orgId, enabled: true } as never;
    });

    renderCard();

    const toggle = await screen.findByRole("switch", {
      name: "Allow private vault access for this organization",
    });
    expect(toggle).toBeChecked();

    await user.click(toggle);
    await waitFor(() =>
      expect(vi.mocked(adminV2Api)).toHaveBeenCalledWith(
        `/platform/organizations/${orgId}/adult-entitlement`,
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ enabled: false }),
        }),
      ),
    );
    expect(await screen.findByText("Off by default")).toBeInTheDocument();
  });

  it("displays an error alert if loading entitlement fails", async () => {
    vi.mocked(adminV2Api).mockRejectedValue(new Error("unavailable"));

    renderCard();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not load private vault entitlement.",
    );
  });
});
