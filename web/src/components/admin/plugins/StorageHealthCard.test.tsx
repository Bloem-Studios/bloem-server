import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { BloemStorageStatus } from "@/hooks/queries/admin/storageSources";

import { StorageHealthCard } from "./StorageHealthCard";

let scopeValue: "platform" | "organization" = "platform";
let statusData: BloemStorageStatus | undefined;
const refetch = vi.fn();
const adminV2Api = vi.fn();
const captureAdminRequestContext = vi.fn();
const toastSuccess = vi.fn();
const toastError = vi.fn();

vi.mock("@/api/adminV2Client", () => ({
  adminV2Api: (...args: unknown[]) => adminV2Api(...args),
  captureAdminRequestContext: (...args: unknown[]) => captureAdminRequestContext(...args),
}));

vi.mock("sonner", () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccess(...args),
    error: (...args: unknown[]) => toastError(...args),
  },
}));

vi.mock("@/hooks/queries/admin/storageSources", () => ({
  useStorageScope: () => ({ active: {}, scope: scopeValue, key: scopeValue }),
  useStorageStatus: () => ({
    data: statusData,
    isFetching: false,
    refetch,
  }),
}));

describe("StorageHealthCard", () => {
  beforeEach(() => {
    scopeValue = "platform";
    refetch.mockReset();
    adminV2Api.mockReset();
    captureAdminRequestContext.mockReset().mockReturnValue({ key: "platform", generation: 1 });
    toastSuccess.mockReset();
    toastError.mockReset();
    statusData = {
      healthy: true,
      folders_in_trouble: [],
      files_in_trouble: 0,
      fallback_roots: [{ library_id: 4, path: "/mirror/movies" }],
    };
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders healthy status, fallback roots, and refreshes on click in platform scope", () => {
    render(<StorageHealthCard />);
    expect(screen.getByText("Storage & fallback health")).toBeInTheDocument();
    expect(screen.getByText("Healthy")).toBeInTheDocument();
    expect(
      screen.getByText("No folders in trouble · no files in trouble · 1 fallback root"),
    ).toBeInTheDocument();
    expect(screen.getByText("Configured fallback roots (1)")).toBeInTheDocument();
    expect(screen.getByText("Library #4: /mirror/movies")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(refetch).toHaveBeenCalledTimes(1);
  });

  it("downloads a pretty-printed support bundle JSON file and revokes its object URL", async () => {
    const bundlePayload = { generated_at: "2026-12-06T04:00:00Z", healthy: true };
    adminV2Api.mockResolvedValue(bundlePayload);

    const originalCreateObjectURL = URL.createObjectURL;
    const originalRevokeObjectURL = URL.revokeObjectURL;
    const createObjectURL = vi.fn<(obj: Blob | MediaSource) => string>(
      () => "blob:bloem-support-bundle",
    );
    const revokeObjectURL = vi.fn<(url: string) => void>();
    URL.createObjectURL = createObjectURL;
    URL.revokeObjectURL = revokeObjectURL;

    let clickedDownload: string | undefined;
    let clickedHref: string | undefined;
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      clickedDownload = this.download;
      clickedHref = this.href;
    });

    try {
      render(<StorageHealthCard />);
      fireEvent.click(screen.getByRole("button", { name: "Download support bundle" }));

      await waitFor(() =>
        expect(adminV2Api).toHaveBeenCalledWith("/platform/storage/support-bundle", {}, "safe", {
          key: "platform",
          generation: 1,
        }),
      );
      await waitFor(() => expect(toastSuccess).toHaveBeenCalledWith("Support bundle downloaded."));

      expect(captureAdminRequestContext).toHaveBeenCalledWith("platform");
      expect(createObjectURL).toHaveBeenCalledTimes(1);
      const blob = createObjectURL.mock.calls[0]?.[0] as Blob;
      expect(blob).toBeInstanceOf(Blob);
      expect(blob.type).toBe("application/json");
      expect(await blob.text()).toBe(JSON.stringify(bundlePayload, null, 2));
      expect(clickSpy).toHaveBeenCalledTimes(1);
      expect(clickedDownload).toBe("bloem-support-bundle.json");
      expect(clickedHref).toBe("blob:bloem-support-bundle");
      expect(revokeObjectURL).toHaveBeenCalledWith("blob:bloem-support-bundle");
      expect(toastError).not.toHaveBeenCalled();
    } finally {
      URL.createObjectURL = originalCreateObjectURL;
      URL.revokeObjectURL = originalRevokeObjectURL;
    }
  });

  it("shows an error toast when downloading the support bundle fails", async () => {
    adminV2Api.mockRejectedValue(new Error("Service unavailable"));
    render(<StorageHealthCard />);
    const button = screen.getByRole("button", { name: "Download support bundle" });
    fireEvent.click(button);

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith("Could not download support bundle."),
    );
    expect(toastSuccess).not.toHaveBeenCalled();
    expect(button).toBeEnabled();
  });

  it("surfaces troubled folders with an attention badge", () => {
    statusData = {
      healthy: false,
      folders_in_trouble: [
        {
          library_id: 12,
          root: "/mnt/library",
          reason: "io_timeout",
          since: "2026-12-06T03:00:00Z",
          last_check: "2026-12-06T03:05:00Z",
        },
      ],
      files_in_trouble: 2,
      fallback_roots: [],
    };
    render(<StorageHealthCard />);
    expect(screen.getByText("Attention needed")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Library #12: /mnt/library");
    expect(screen.getByRole("alert")).toHaveTextContent("Reason: io_timeout");
  });

  it("stays hidden in organization scope", () => {
    scopeValue = "organization";
    const { container } = render(<StorageHealthCard />);
    expect(container).toBeEmptyDOMElement();
  });
});
