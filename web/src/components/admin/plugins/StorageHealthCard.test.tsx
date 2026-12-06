import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { BloemStorageStatus } from "@/hooks/queries/admin/storageSources";

import { StorageHealthCard } from "./StorageHealthCard";

let scopeValue: "platform" | "organization" = "platform";
let statusData: BloemStorageStatus | undefined;
const refetch = vi.fn();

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
    statusData = {
      healthy: true,
      folders_in_trouble: [],
      files_in_trouble: 0,
      fallback_roots: [{ library_id: 4, path: "/mirror/movies" }],
    };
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
