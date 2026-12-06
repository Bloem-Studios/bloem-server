// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { adminV2Api, AdminV2ClientError } from "@/api/adminV2Client";
import { setAccessToken } from "@/api/client";
import type { User } from "@/api/types";
import { AdminContextProvider, useAdminContext } from "@/contexts/AdminContextProvider";
import OrganizationsPage from "./OrganizationsPage";

vi.mock("@/components/admin/policy/AccountPicker", () => ({
  AccountPicker: () => null,
}));

vi.mock("@/api/adminV2Client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/adminV2Client")>();
  return { ...actual, adminV2Api: vi.fn() };
});

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/admin/platform/organizations"]}>
        <Routes>
          <Route path="/admin/platform/organizations" element={<OrganizationsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("OrganizationsPage", () => {
  afterEach(() => {
    cleanup();
    setAccessToken(null);
    vi.unstubAllGlobals();
    vi.clearAllMocks();
    vi.useRealTimers();
  });

  it("debounces server search and advances with the returned cursor", async () => {
    vi.mocked(adminV2Api).mockImplementation(async (path) => {
      const url = String(path);
      if (url.includes("cursor=next-page")) {
        return {
          organizations: [
            {
              id: "2",
              name: "Zuider",
              slug: "zuider",
              status: "active",
              owner_account_id: 9,
              policy_revision: 1,
              membership_count: 1,
              profile_count: 0,
              library_count: 0,
              entitlement_count: 0,
            },
          ],
        } as never;
      }
      return {
        organizations: [
          {
            id: "1",
            name: "North Sea",
            slug: "north-sea",
            status: "active",
            owner_account_id: 7,
            policy_revision: 3,
            membership_count: 5,
            profile_count: 8,
            library_count: 2,
            entitlement_count: 1,
          },
        ],
        next_cursor: "next-page",
      } as never;
    });

    renderPage();
    expect(await screen.findByRole("link", { name: /North Sea/ })).toBeInTheDocument();

    fireEvent.change(screen.getByRole("searchbox", { name: "Search organizations" }), {
      target: { value: "north" },
    });
    await waitFor(() =>
      expect(
        vi.mocked(adminV2Api).mock.calls.some(([path]) => String(path).includes("query=north")),
      ).toBe(true),
    );

    fireEvent.click(screen.getByRole("button", { name: "Next page" }));
    expect(await screen.findByRole("link", { name: /Zuider/ })).toBeInTheDocument();
    expect(
      vi.mocked(adminV2Api).mock.calls.some(([path]) => String(path).includes("cursor=next-page")),
    ).toBe(true);
  });

  it("validates organization creation before sending it", async () => {
    vi.mocked(adminV2Api).mockResolvedValue({ organizations: [] } as never);
    renderPage();
    await screen.findByText("No organizations match these filters.");

    fireEvent.click(screen.getByRole("button", { name: "Create organization" }));
    fireEvent.change(screen.getByLabelText("Organization name"), {
      target: { value: "North Sea" },
    });
    fireEvent.change(screen.getByLabelText("Short name"), { target: { value: "Not Valid" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create$/ }));

    expect(await screen.findByText(/lowercase letters, numbers and hyphens/)).toBeInTheDocument();
    expect(vi.mocked(adminV2Api)).toHaveBeenCalledTimes(1);
  });

  it("renders server validation beside the matching creation field", async () => {
    vi.mocked(adminV2Api).mockImplementation(async (_path, init) => {
      if (init?.method === "POST") {
        throw new AdminV2ClientError(422, "validation_failed", "Invalid fields", {
          slug: "Slug is already in use.",
        });
      }
      return { organizations: [] } as never;
    });
    renderPage();
    await screen.findByText("No organizations match these filters.");
    fireEvent.click(screen.getByRole("button", { name: "Create organization" }));
    fireEvent.change(screen.getByLabelText("Organization name"), { target: { value: "North" } });
    fireEvent.change(screen.getByLabelText("Short name"), { target: { value: "north" } });
    fireEvent.change(screen.getByLabelText("Owner account number"), { target: { value: "7" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create$/ }));
    expect(await screen.findByText("Slug is already in use.")).toBeInTheDocument();
  });

  it("refreshes AdminContextProvider contexts after creating an organization so Manage works without reload", async () => {
    const platformAdmin: User = {
      id: 1,
      username: "admin",
      email: "admin@example.test",
      role: "admin",
      permissions: [],
      download_allowed: true,
    };
    window.localStorage.setItem("silo-admin-context", "platform");
    setAccessToken("account-token");

    let created = false;
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        if (url === "/api/bloem/v2/organizations") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                organizations: created
                  ? [
                      {
                        id: "org-new",
                        slug: "north-sea",
                        name: "North Sea",
                        default: false,
                        membership_id: "m-new",
                        membership_role: "admin",
                        policy_revision: 1,
                        security_revision: 1,
                      },
                    ]
                  : [],
              }),
              { status: 200, headers: { "Content-Type": "application/json" } },
            ),
          );
        }
        if (url === "/api/bloem/v2/admin/session") {
          const body = JSON.parse(String(init?.body ?? "{}")) as {
            scope?: string;
            organization_id?: string;
          };
          const isOrg = body.organization_id === "org-new";
          return Promise.resolve(
            new Response(
              JSON.stringify({
                access_token: isOrg ? "token-org-new" : "token-platform",
                expires_at: "2026-08-13T12:15:00Z",
                context: isOrg
                  ? {
                      key: "organization:org-new",
                      scope: "organization",
                      organization_id: "org-new",
                      name: "North Sea",
                      status: "active",
                      authority: "platform_admin",
                      policy_revision: 1,
                      security_revision: 1,
                    }
                  : {
                      key: "platform",
                      scope: "platform",
                      name: "Platform",
                      status: "active",
                      authority: "platform_admin",
                      policy_revision: 0,
                      security_revision: 0,
                    },
              }),
              { status: 200, headers: { "Content-Type": "application/json" } },
            ),
          );
        }
        return Promise.reject(new Error(`unexpected fetch ${url}`));
      }),
    );

    vi.mocked(adminV2Api).mockImplementation(async (path, init) => {
      if (path === "/platform/organizations" && init?.method === "POST") {
        created = true;
        return {
          organization: {
            id: "org-new",
            name: "North Sea",
            slug: "north-sea",
            status: "active",
            owner_account_id: 7,
            policy_revision: 1,
          },
        } as never;
      }
      return {
        organizations: created
          ? [
              {
                id: "org-new",
                name: "North Sea",
                slug: "north-sea",
                status: "active",
                owner_account_id: 7,
                policy_revision: 1,
                membership_count: 1,
                profile_count: 0,
                library_count: 0,
              },
            ]
          : [],
      } as never;
    });

    function DetailProbe() {
      const ctx = useAdminContext();
      const target = ctx.available.find((entry) => entry.key === "organization:org-new");
      return (
        <div>
          <p data-testid="switcher-contexts">{ctx.available.map((entry) => entry.key).join(",")}</p>
          {target ? (
            <button type="button" onClick={() => void ctx.switchContext(target.key)}>
              Manage North Sea
            </button>
          ) : null}
        </div>
      );
    }

    function OrgOverviewProbe() {
      const ctx = useAdminContext();
      return <h1>{`Managing ${ctx.active?.name}`}</h1>;
    }

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/admin/platform/organizations"]}>
          <AdminContextProvider user={platformAdmin}>
            <Routes>
              <Route path="/admin/platform/organizations" element={<OrganizationsPage />} />
              <Route path="/admin/platform/organizations/:id" element={<DetailProbe />} />
              <Route path="/admin/organization" element={<OrgOverviewProbe />} />
            </Routes>
          </AdminContextProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    await screen.findByText("No organizations match these filters.");
    fireEvent.click(screen.getByRole("button", { name: "Create organization" }));
    fireEvent.change(screen.getByLabelText("Organization name"), {
      target: { value: "North Sea" },
    });
    fireEvent.change(screen.getByLabelText("Owner account number"), { target: { value: "7" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create$/ }));

    expect(await screen.findByTestId("switcher-contexts")).toHaveTextContent(
      "platform,organization:org-new",
    );
    fireEvent.click(screen.getByRole("button", { name: "Manage North Sea" }));
    expect(await screen.findByRole("heading", { name: "Managing North Sea" })).toBeInTheDocument();
  });
});
