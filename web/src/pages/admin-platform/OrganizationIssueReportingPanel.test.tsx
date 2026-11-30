// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { adminV2Api } from "@/api/adminV2Client";
import { OrganizationIssueReportingPanel } from "./OrganizationIssueReportingPanel";

vi.mock("@/api/adminV2Client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/adminV2Client")>();
  return { ...actual, adminV2Api: vi.fn() };
});

const organizationID = "11111111-1111-1111-1111-111111111111";
const path = `/platform/organizations/${organizationID}/issue-reporting`;

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <OrganizationIssueReportingPanel organizationID={organizationID} />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.mocked(adminV2Api).mockReset();
});

describe("OrganizationIssueReportingPanel", () => {
  it("shows the organization's switch and turns it off", async () => {
    vi.mocked(adminV2Api).mockImplementation(async (_path, init) => {
      if (init?.method === "PUT") return JSON.parse(String(init.body));
      return { enabled: true };
    });
    renderPanel();

    const toggle = await screen.findByRole("switch", { name: "Viewers can report issues" });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(toggle);

    await waitFor(() =>
      expect(adminV2Api).toHaveBeenCalledWith(path, {
        method: "PUT",
        body: JSON.stringify({ enabled: false }),
      }),
    );
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("false"));
  });

  it("says so when the save fails", async () => {
    vi.mocked(adminV2Api).mockImplementation(async (_path, init) => {
      if (init?.method === "PUT") throw new Error("down");
      return { enabled: false };
    });
    renderPanel();

    fireEvent.click(await screen.findByRole("switch", { name: "Viewers can report issues" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
  });
});
