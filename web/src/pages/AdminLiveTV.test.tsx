// @vitest-environment jsdom

import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AdminLiveTV from "./AdminLiveTV";
import type { LiveTVChannel } from "@/api/bloemTypes";
import type { LiveTVChannelHealth, LiveTVChannelProbeResult } from "@/hooks/queries/useLiveTV";

const state = vi.hoisted(() => ({
  channels: [] as LiveTVChannel[],
  health: {} as Record<string, LiveTVChannelHealth>,
  probeMutate: vi.fn(),
  patchMutate: vi.fn(),
}));

vi.mock("@/pages/livetv/LiveTVTranscodingTab", () => ({
  LiveTVTranscodingTab: () => null,
}));
vi.mock("@/components/livetv/XtreamProviderForm", () => ({
  XtreamProviderForm: () => null,
}));
vi.mock("@/components/livetv/XtreamGuideSourceForm", () => ({
  XtreamGuideSourceForm: () => null,
}));
vi.mock("@/components/livetv/XtreamRemoveButton", () => ({
  XtreamRemoveButton: () => null,
}));
vi.mock("@/hooks/queries/useLiveTV", () => ({
  useLiveTVTuners: () => ({ data: [], isLoading: false }),
  useAddLiveTVTuner: () => ({ mutate: vi.fn(), isPending: false }),
  useDiscoverLiveTVTuners: () => ({ mutate: vi.fn(), isPending: false }),
  useScanLiveTVTuner: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteLiveTVTuner: () => ({ mutate: vi.fn(), isPending: false }),
  useLiveTVChannels: () => ({ data: state.channels, isLoading: false }),
  useAdminLiveTVChannelHealth: () => ({ data: state.health, isLoading: false }),
  useProbeLiveTVChannel: () => ({ mutate: state.probeMutate, isPending: false }),
  usePatchLiveTVChannel: () => ({ mutate: state.patchMutate, isPending: false }),
  useLiveTVGuideSources: () => ({ data: [], isLoading: false }),
  useCreateLiveTVGuideSource: () => ({ mutate: vi.fn(), isPending: false }),
  useUpdateLiveTVGuideSource: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteLiveTVGuideSource: () => ({ mutate: vi.fn(), isPending: false }),
  useSyncLiveTVGuideSource: () => ({ mutate: vi.fn(), isPending: false }),
  useLookupSchedulesDirectLineups: () => ({ mutate: vi.fn(), isPending: false }),
  useLookupXMLSyncLineups: () => ({ mutate: vi.fn(), isPending: false }),
  useLiveTVRecordings: () => ({ data: [], isLoading: false }),
  useCancelLiveTVRecording: () => ({ mutate: vi.fn(), isPending: false, isBlocked: false }),
}));

function makeChannel(overrides: Partial<LiveTVChannel> & { id: string }): LiveTVChannel {
  return {
    tuner_id: "tuner-1",
    number: "1",
    callsign: "CH1",
    name: "Channel 1",
    logo_url: "",
    hd: true,
    enabled: true,
    stream_url: "",
    guide_station_id: "st-1",
    ...overrides,
  };
}

describe("AdminLiveTV channel health badges and 1-click probe", () => {
  beforeEach(() => {
    state.channels = [
      makeChannel({ id: "ch-healthy", number: "2.1", callsign: "CBS" }),
      makeChannel({ id: "ch-degraded", number: "4.1", callsign: "NBC" }),
      makeChannel({ id: "ch-offline", number: "7.1", callsign: "ABC" }),
    ];
    state.health = {
      "ch-healthy": {
        channel_id: "ch-healthy",
        status: "healthy",
        consecutive_failures: 0,
        last_probe_latency_ms: 42,
      },
      "ch-degraded": {
        channel_id: "ch-degraded",
        status: "degraded",
        consecutive_failures: 1,
        last_error: "upstream returned HTTP 503",
        last_probe_latency_ms: 215,
      },
      "ch-offline": {
        channel_id: "ch-offline",
        status: "offline",
        consecutive_failures: 3,
        last_error: "upstream probe timed out",
      },
    };
    state.probeMutate.mockReset();
    state.patchMutate.mockReset();
  });

  afterEach(cleanup);

  it("renders Healthy, Degraded, and Offline badges with latency when available", () => {
    render(
      <MemoryRouter initialEntries={["/admin/livetv?tab=channels"]}>
        <AdminLiveTV />
      </MemoryRouter>,
    );

    expect(screen.getByText("Healthy · 42 ms")).toBeInTheDocument();
    expect(screen.getByText("Degraded · 215 ms")).toBeInTheDocument();
    expect(screen.getByText("Offline")).toBeInTheDocument();
    expect(screen.getByText("Last problem: upstream probe timed out")).toBeInTheDocument();

    const tabList = screen.getByRole("tablist");
    expect(tabList).toHaveClass("overflow-x-auto", "max-w-full");
    for (const tab of screen.getAllByRole("tab")) {
      expect(tab).toHaveClass("shrink-0", "min-h-11");
    }
  });

  it("probes a channel on click and shows inline ok and error feedback with latency", () => {
    state.probeMutate.mockImplementation(
      (
        channelId: string,
        callbacks?: {
          onSuccess?: (result: LiveTVChannelProbeResult) => void;
          onSettled?: () => void;
        },
      ) => {
        if (channelId === "ch-healthy") {
          callbacks?.onSuccess?.({
            channel_id: "ch-healthy",
            ok: true,
            status: "healthy",
            latency_ms: 37,
          });
        } else {
          callbacks?.onSuccess?.({
            channel_id: channelId,
            ok: false,
            status: "offline",
            latency_ms: 180,
            error: "upstream returned HTTP 502",
          });
        }
        callbacks?.onSettled?.();
      },
    );

    render(
      <MemoryRouter initialEntries={["/admin/livetv?tab=channels"]}>
        <AdminLiveTV />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Test CBS" }));
    expect(state.probeMutate).toHaveBeenCalledWith("ch-healthy", expect.any(Object));
    expect(screen.getByText("Stream test passed (37 ms)")).toBeInTheDocument();
    expect(screen.getByText("Healthy · 37 ms")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Test NBC" }));
    expect(state.probeMutate).toHaveBeenCalledWith("ch-degraded", expect.any(Object));
    expect(
      screen.getByText("Stream test failed (180 ms): upstream returned HTTP 502"),
    ).toBeInTheDocument();
    expect(screen.getByText("Offline · 180 ms")).toBeInTheDocument();
  });
});
