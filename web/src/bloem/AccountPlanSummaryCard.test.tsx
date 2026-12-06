// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nativeApi } from "@/api/bloemClient";
import type { User } from "@/api/types";
import { AccountPlanSummaryCard } from "./AccountPlanSummaryCard";

const mockAuth = vi.hoisted<{ user: User | null }>(() => ({
  user: {
    id: 11,
    username: "member",
    email: "member@example.test",
    role: "user",
    permissions: ["request_content"],
    download_allowed: true,
  },
}));

vi.mock("@/hooks/useAuth", () => ({
  useAuth: () => mockAuth,
}));

vi.mock("@/api/bloemClient", () => ({
  nativeApi: vi.fn(),
}));

function renderCard(hideWhenEmpty = false) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <AccountPlanSummaryCard hideWhenEmpty={hideWhenEmpty} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("AccountPlanSummaryCard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockAuth.user = {
      id: 11,
      username: "member",
      email: "member@example.test",
      role: "user",
      permissions: ["request_content"],
      download_allowed: true,
    };
  });

  afterEach(() => {
    cleanup();
  });

  it("shows active organization, capabilities, and Manage organization link for org admins", async () => {
    vi.mocked(nativeApi).mockResolvedValue({
      organizations: [
        {
          id: "org-1",
          slug: "north-sea",
          name: "North Sea Media",
          default: true,
          membership_id: "mem-1",
          membership_role: "admin",
          policy_revision: 3,
          security_revision: 1,
        },
        {
          id: "org-2",
          slug: "harbor",
          name: "Harbor Club",
          default: false,
          membership_id: "mem-2",
          membership_role: "user",
          policy_revision: 1,
          security_revision: 1,
        },
      ],
    });

    renderCard();

    expect(await screen.findByText("North Sea Media")).toBeInTheDocument();
    expect(screen.getByText("north-sea")).toBeInTheDocument();
    expect(screen.getByText("Organization admin")).toBeInTheDocument();
    expect(screen.getByText("+1 more organization")).toBeInTheDocument();
    expect(screen.getByText("Downloads enabled")).toBeInTheDocument();
    expect(screen.getByText("Requests enabled")).toBeInTheDocument();

    const manageLink = screen.getByRole("link", { name: "Manage organization" });
    expect(manageLink).toHaveAttribute("href", "/admin/organization");
  });

  it("hides the admin link for standard organization members", async () => {
    mockAuth.user = {
      id: 12,
      username: "viewer",
      email: "viewer@example.test",
      role: "user",
      permissions: [],
      download_allowed: false,
    };
    vi.mocked(nativeApi).mockResolvedValue({
      organizations: [
        {
          id: "org-1",
          slug: "north-sea",
          name: "North Sea Media",
          default: true,
          membership_id: "mem-1",
          membership_role: "user",
          policy_revision: 3,
          security_revision: 1,
        },
      ],
    });

    renderCard();

    expect(await screen.findByText("North Sea Media")).toBeInTheDocument();
    expect(screen.getByText("Member")).toBeInTheDocument();
    expect(screen.getByText("Streaming only")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Manage organization" })).not.toBeInTheDocument();
  });

  it("renders nothing when hideWhenEmpty is enabled and the viewer has no organizations", async () => {
    vi.mocked(nativeApi).mockResolvedValue({ organizations: [] });

    const { container } = renderCard(true);
    await vi.waitFor(() => expect(nativeApi).toHaveBeenCalledWith("/organizations"));
    expect(container).toBeEmptyDOMElement();
  });
});
