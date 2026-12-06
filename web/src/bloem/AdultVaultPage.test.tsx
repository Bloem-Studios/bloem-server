// @vitest-environment jsdom

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiClientError } from "@/api/client";
import * as adultApi from "@/api/bloemAdultBridge";
import AdultVaultPage from "./AdultVaultPage";

vi.mock("@/api/bloemAdultBridge", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/bloemAdultBridge")>();
  return {
    ...actual,
    getAdultCapability: vi.fn(),
    updateAdultProfileAccess: vi.fn(),
    launchAdultBridge: vi.fn(),
  };
});

vi.mock("@/hooks/useAuth", () => ({
  useOptionalAuth: () => ({
    user: { id: 42, username: "viewer", role: "user", permissions: [], download_allowed: true },
    profile: { id: "profile-adult-1", name: "Viewer" },
  }),
}));

function renderVault(onNavigate = vi.fn()) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return {
    onNavigate,
    ...render(
      <QueryClientProvider client={queryClient}>
        <AdultVaultPage onNavigate={onNavigate} />
      </QueryClientProvider>,
    ),
  };
}

describe("AdultVaultPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it("shows a neutral locked state when unavailable without leaking reasons or URLs and sets noindex", async () => {
    vi.mocked(adultApi.getAdultCapability).mockResolvedValue({
      available: false,
      enabled: false,
      opted_in: false,
      pin_configured: false,
      pin_required: true,
      reason: "organization_not_entitled",
    });

    renderVault();

    expect(await screen.findByText("Vault locked")).toBeInTheDocument();
    expect(
      screen.getByText("Private vault access is not available for the current profile."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/organization_not_entitled/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Unlock & Open Vault" })).not.toBeInTheDocument();

    const robots = document.querySelector<HTMLMetaElement>('meta[name="robots"]');
    expect(robots?.getAttribute("content")).toBe("noindex, nofollow");
  });

  it("guides the viewer to configure a profile PIN before opting in", async () => {
    vi.mocked(adultApi.getAdultCapability).mockResolvedValue({
      available: true,
      enabled: false,
      opted_in: false,
      pin_configured: false,
      pin_required: true,
      reason: "pin_required",
    });

    renderVault();

    expect(
      await screen.findByText(/Set a PIN on this profile in Profile Settings/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("switch", { name: "Enable private vault for this profile" }),
    ).toBeDisabled();
  });

  it("requires 18+ confirmation before opting in and updates profile access", async () => {
    const user = userEvent.setup();
    vi.mocked(adultApi.getAdultCapability)
      .mockResolvedValueOnce({
        available: true,
        enabled: false,
        opted_in: false,
        pin_configured: true,
        pin_required: true,
        reason: "profile_not_opted_in",
      })
      .mockResolvedValueOnce({
        available: true,
        enabled: true,
        opted_in: true,
        pin_configured: true,
        pin_required: true,
      });
    vi.mocked(adultApi.updateAdultProfileAccess).mockResolvedValue({
      opted_in: true,
      age_confirmed: true,
      unlocked_rev: 2,
    });

    renderVault();

    const optInSwitch = await screen.findByRole("switch", {
      name: "Enable private vault for this profile",
    });
    await user.click(optInSwitch);
    expect(
      await screen.findByText(
        "Confirm you are at least 18 years old before enabling private vault access.",
      ),
    ).toBeInTheDocument();
    expect(adultApi.updateAdultProfileAccess).not.toHaveBeenCalled();

    await user.click(
      screen.getByRole("checkbox", {
        name: /I confirm I am at least 18 years old/i,
      }),
    );
    await user.click(optInSwitch);

    await waitFor(() =>
      expect(adultApi.updateAdultProfileAccess).toHaveBeenCalledWith({
        opted_in: true,
        confirm_age: true,
      }),
    );
    expect(await screen.findByRole("button", { name: "Unlock & Open Vault" })).toBeInTheDocument();
  });

  it("submits interactive PIN and redirects to the returned launch URL without logging it", async () => {
    const user = userEvent.setup();
    const consoleSpy = vi.spyOn(console, "log").mockImplementation(() => undefined);
    const consoleInfoSpy = vi.spyOn(console, "info").mockImplementation(() => undefined);
    const launchUrl = "https://vault.example.test/sso#ticket=secret-one-time-token";

    vi.mocked(adultApi.getAdultCapability).mockResolvedValue({
      available: true,
      enabled: true,
      opted_in: true,
      pin_configured: true,
      pin_required: true,
    });
    vi.mocked(adultApi.launchAdultBridge).mockResolvedValue({
      launch_url: launchUrl,
      expires_at: "2026-12-06T10:00:00Z",
    });

    const { onNavigate } = renderVault();

    const pinInput = await screen.findByLabelText("Profile PIN");
    const submit = screen.getByRole("button", { name: "Unlock & Open Vault" });
    expect(submit).toBeDisabled();

    await user.type(pinInput, "4829");
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() => expect(adultApi.launchAdultBridge).toHaveBeenCalledWith({ pin: "4829" }));
    expect(onNavigate).toHaveBeenCalledWith(launchUrl);
    expect(pinInput).toHaveValue("");
    expect(screen.queryByText(/secret-one-time-token/)).not.toBeInTheDocument();
    expect(consoleSpy).not.toHaveBeenCalled();
    expect(consoleInfoSpy).not.toHaveBeenCalled();

    consoleSpy.mockRestore();
    consoleInfoSpy.mockRestore();
  });

  it("reports a rate-limit error cleanly when launch returns 429", async () => {
    const user = userEvent.setup();
    vi.mocked(adultApi.getAdultCapability).mockResolvedValue({
      available: true,
      enabled: true,
      opted_in: true,
      pin_configured: true,
      pin_required: true,
    });
    vi.mocked(adultApi.launchAdultBridge).mockRejectedValue(
      new ApiClientError(429, "pin_locked", "Too many attempts"),
    );

    const { onNavigate } = renderVault();

    await user.type(await screen.findByLabelText("Profile PIN"), "1111");
    await user.click(screen.getByRole("button", { name: "Unlock & Open Vault" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Too many PIN attempts. Wait a moment and try again.",
    );
    expect(onNavigate).not.toHaveBeenCalled();
  });
});
