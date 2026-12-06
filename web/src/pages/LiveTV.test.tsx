// @vitest-environment jsdom

import type { ReactNode } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import LiveTV from "./LiveTV";
import type { LiveTVChannel, LiveTVProgram, LiveTVRecording } from "@/api/bloemTypes";

type TestChannel = Partial<LiveTVChannel> & {
  group_title?: string;
  category?: string;
  categories?: string[];
};

const state = vi.hoisted(() => ({
  allowed: true,
  channels: [] as TestChannel[],
  programs: [] as LiveTVProgram[],
  searchPrograms: [] as LiveTVProgram[],
  recordings: [] as Partial<LiveTVRecording>[],
  blocked: false,
  pending: false,
  reload: vi.fn(),
  schedule: vi.fn(),
  cancel: vi.fn(),
  guideParams: vi.fn(),
  guideSearchParams: vi.fn(),
}));
const ruleSurface = vi.hoisted(() => vi.fn());
vi.mock("@/components/livetv/LiveTVAccessGate", () => ({
  LiveTVAccessGate: ({ children }: { children: ReactNode }) =>
    state.allowed ? children : <p>Access denied</p>,
}));
vi.mock("@/components/livetv/LiveTVSeriesRules", () => ({
  LiveTVSeriesRules: () => {
    ruleSurface();
    return <p>Recording rule workflow</p>;
  },
}));
vi.mock("@/components/livetv/LiveTVGuideGrid", () => ({
  LiveTVGuideGrid: ({
    channels,
    programs,
    recordDisabled,
    onRecord,
  }: {
    channels: LiveTVChannel[];
    programs: LiveTVProgram[];
    recordDisabled: boolean;
    onRecord: (id: string) => void;
  }) => (
    <div data-testid="guide-grid">
      <output data-testid="guide-channel-ids">{channels.map((c) => c.id).join(",")}</output>
      <output data-testid="guide-program-ids">{programs.map((p) => p.id).join(",")}</output>
      <button disabled={recordDisabled} onClick={() => onRecord("program-1")}>
        Record guide program
      </button>
    </div>
  ),
}));
vi.mock("@/components/livetv/ManualRecordingForm", () => ({ ManualRecordingForm: () => null }));
vi.mock("@/hooks/queries/useLiveTV", () => ({
  useLiveTVChannels: () => ({ data: state.channels, isLoading: false, isError: false }),
  useLiveTVGuide: (params: unknown, enabled?: boolean) => {
    state.guideParams(params, enabled);
    return { data: { programs: state.programs }, isLoading: false };
  },
  useLiveTVGuideSearch: (query: string, options?: { enabled?: boolean }) => {
    state.guideSearchParams(query, options);
    return {
      data: options?.enabled ? { programs: state.searchPrograms, query } : undefined,
      isLoading: false,
      isError: false,
    };
  },
  useLiveTVRecordings: () => ({ data: state.recordings, isLoading: false }),
  useScheduleLiveTVRecording: () => ({
    mutate: state.schedule,
    isPending: state.pending,
    isBlocked: state.blocked,
    needsReload: state.blocked,
    reloadRecordings: state.reload,
  }),
  useCancelLiveTVRecording: () => ({
    mutate: state.cancel,
    isPending: state.pending,
    isBlocked: state.blocked,
  }),
}));

function Location() {
  return <output data-testid="location">{useLocation().search}</output>;
}
function setup(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <LiveTV />
      <Location />
    </MemoryRouter>,
  );
}
beforeEach(() => {
  state.allowed = true;
  state.channels = [];
  state.programs = [];
  state.searchPrograms = [];
  state.recordings = [];
  state.blocked = false;
  state.pending = false;
  state.reload.mockReset().mockResolvedValue(undefined);
  state.schedule.mockReset();
  state.cancel.mockReset();
  state.guideParams.mockReset();
  state.guideSearchParams.mockReset();
  ruleSurface.mockClear();
});
afterEach(cleanup);

describe("Live TV recording rule navigation", () => {
  it("opens the rule deep link even when no channels remain", () => {
    setup("/livetv?tab=series-rules");
    expect(screen.getByRole("tab", { name: "Recording rules" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByText("Recording rule workflow")).toBeInTheDocument();
    expect(screen.getByText(/No channels yet/)).toBeInTheDocument();
  });

  it("allows keyboard navigation to the rules and retains other URL parameters", () => {
    setup("/livetv?channel=news");
    fireEvent.keyDown(screen.getByRole("tab", { name: "Recording rules" }), { key: "Enter" });
    expect(screen.getByText("Recording rule workflow")).toBeInTheDocument();
    expect(screen.getByTestId("location")).toHaveTextContent("channel=news&tab=series-rules");
  });

  it("links imported recordings and explains the unlinked recording boundary", () => {
    const recording = {
      id: "linked",
      channel_id: "news",
      title: "Recorded show",
      status: "completed",
      start: "2026-08-13T08:00:00Z",
      stop: "2026-08-13T09:00:00Z",
    };
    state.recordings = [
      { ...recording, library_item_id: "movie:acceptance" },
      { ...recording, id: "unlinked", title: "Unlinked show" },
    ];
    setup("/livetv?tab=recordings");
    expect(screen.getByRole("link", { name: "Open recording" })).toHaveAttribute(
      "href",
      "/item/movie%3Aacceptance",
    );
    expect(screen.getByText(/isn’t in a library yet/)).toBeInTheDocument();
  });

  it("does not mount recording rules when the access gate denies the viewer", () => {
    state.allowed = false;
    setup("/livetv?tab=series-rules");
    expect(screen.getByText("Access denied")).toBeInTheDocument();
    expect(ruleSurface).not.toHaveBeenCalled();
  });
});

it("blocks guide scheduling after failed readback and offers reload without leaving the guide", async () => {
  state.blocked = true;
  setup("/livetv");
  const record = screen.getByRole("button", { name: "Record guide program" });
  expect(record).toBeDisabled();
  expect(screen.getByText(/couldn’t confirm your last recording change/)).toBeInTheDocument();
  const reload = screen.getByRole("button", { name: "Reload recordings" });
  state.reload.mockRejectedValueOnce(new Error("Readback unavailable"));
  fireEvent.click(record);
  fireEvent.click(reload);
  await waitFor(() => expect(state.reload).toHaveBeenCalledTimes(1));
  expect(screen.getByRole("tab", { name: "Guide" })).toHaveAttribute("aria-selected", "true");
  fireEvent.click(reload);
  await waitFor(() =>
    expect(screen.getByRole("tab", { name: /My recordings/ })).toHaveAttribute(
      "aria-selected",
      "true",
    ),
  );
  expect(state.schedule).not.toHaveBeenCalled();
});

it("blocks cancellation with an actionable recovery when no request is pending", () => {
  state.blocked = true;
  state.recordings = [{ id: "recording-1", status: "scheduled", title: "News" }];
  setup("/livetv?tab=recordings");
  const cancel = screen.getByRole("button", { name: "Cancel" });
  expect(cancel).toBeDisabled();
  expect(screen.getByRole("button", { name: "Reload recordings" })).toBeEnabled();
  fireEvent.click(cancel);
  expect(state.cancel).not.toHaveBeenCalled();
});

it("omits channelIds from guide queries so large IPTV lineups do not hit 414 URI Too Long", () => {
  state.channels = Array.from({ length: 1200 }, (_, i) => ({
    id: `ch-${i + 1}`,
    number: String(i + 1),
    callsign: `CH${i + 1}`,
    name: `Channel ${i + 1}`,
    enabled: true,
    tuner_id: "tuner-1",
    logo_url: "",
    hd: true,
    stream_url: "",
    guide_station_id: "",
  }));
  setup("/livetv");
  expect(state.guideParams).toHaveBeenCalled();
  const [params, enabled] = state.guideParams.mock.calls.at(-1) as [
    { channelIds?: string[]; start?: string; end?: string },
    boolean,
  ];
  expect(enabled).toBe(true);
  expect(params.channelIds).toBeUndefined();
  expect(params.start).toBeTruthy();
  expect(params.end).toBeTruthy();
});

describe("Live TV Wave 2 guide search, category pills, quick filters, and conflicts", () => {
  it("debounces EPG search and renders Watch and Record actions for matches", async () => {
    const now = Date.now();
    const airingNow: LiveTVProgram = {
      id: "prog-now",
      channel_id: "ch-sports",
      series_id: "",
      title: "Championship Final",
      subtitle: "Live from the arena",
      description: "Final match",
      genres: ["Sports"],
      image_url: "",
      start: new Date(now - 15 * 60_000).toISOString(),
      stop: new Date(now + 45 * 60_000).toISOString(),
      is_new: false,
      is_live: true,
    };
    const upcoming: LiveTVProgram = {
      id: "prog-next",
      channel_id: "ch-news",
      series_id: "",
      title: "Championship Postgame",
      subtitle: "Highlights and interviews",
      description: "Postgame show",
      genres: ["Sports"],
      image_url: "",
      start: new Date(now + 60 * 60_000).toISOString(),
      stop: new Date(now + 120 * 60_000).toISOString(),
      is_new: true,
      is_live: false,
    };
    state.channels = [
      {
        id: "ch-sports",
        number: "10",
        callsign: "ESPN",
        name: "Sports",
        enabled: true,
        tuner_id: "t1",
        logo_url: "",
        hd: true,
        stream_url: "",
        guide_station_id: "s1",
      },
      {
        id: "ch-news",
        number: "12",
        callsign: "NEWS",
        name: "News",
        enabled: true,
        tuner_id: "t1",
        logo_url: "",
        hd: true,
        stream_url: "",
        guide_station_id: "s2",
      },
    ];
    state.searchPrograms = [airingNow, upcoming];

    setup("/livetv");
    const searchInput = screen.getByRole("searchbox", { name: "Search guide programmes" });
    fireEvent.change(searchInput, { target: { value: "Championship" } });

    await waitFor(
      () => {
        expect(screen.getByText("Championship Final")).toBeInTheDocument();
      },
      { timeout: 2000 },
    );
    expect(screen.getByText("Live from the arena")).toBeInTheDocument();
    expect(screen.getByText("Championship Postgame")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Watch" })).toBeInTheDocument();
    const recordButtons = screen.getAllByRole("button", { name: "Record" });
    expect(recordButtons).toHaveLength(2);
    fireEvent.click(recordButtons[0]!);
    expect(state.schedule).toHaveBeenCalledWith(
      { program_id: "prog-now" },
      expect.objectContaining({ onSuccess: expect.any(Function) }),
    );
  });

  it("renders counted channel category pills and filters channels across Guide and Channels tabs", () => {
    state.channels = [
      {
        id: "ch-1",
        number: "1",
        callsign: "ESPN",
        name: "Sports 1",
        enabled: true,
        group_title: "Sports",
      },
      {
        id: "ch-2",
        number: "2",
        callsign: "FS1",
        name: "Sports 2",
        enabled: true,
        category: "Sports",
      },
      {
        id: "ch-3",
        number: "3",
        callsign: "CNN",
        name: "News 1",
        enabled: true,
        categories: ["News"],
      },
    ];
    setup("/livetv");
    expect(screen.getByRole("button", { name: "All (3)" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Sports (2)" }));
    expect(screen.getByTestId("guide-channel-ids")).toHaveTextContent("ch-1,ch-2");

    fireEvent.keyDown(screen.getByRole("tab", { name: "Channels" }), { key: "Enter" });
    expect(screen.getByRole("button", { name: "Sports (2)" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(screen.getByText("ESPN")).toBeInTheDocument();
    expect(screen.queryByText("CNN")).not.toBeInTheDocument();
  });

  it("filters guide programmes with On now, New, Live, and Movies quick-filter pills", () => {
    const now = Date.now();
    state.channels = [
      { id: "ch-1", number: "1", callsign: "CH1", name: "Channel 1", enabled: true },
      { id: "ch-2", number: "2", callsign: "CH2", name: "Channel 2", enabled: true },
      { id: "ch-3", number: "3", callsign: "CH3", name: "Channel 3", enabled: true },
    ];
    state.programs = [
      {
        id: "p-live",
        channel_id: "ch-1",
        series_id: "",
        title: "Live Match",
        subtitle: "",
        description: "",
        genres: ["Sports"],
        image_url: "",
        start: new Date(now - 10 * 60_000).toISOString(),
        stop: new Date(now + 50 * 60_000).toISOString(),
        is_new: false,
        is_live: true,
      },
      {
        id: "p-new",
        channel_id: "ch-2",
        series_id: "",
        title: "New Drama",
        subtitle: "",
        description: "",
        genres: ["Drama"],
        image_url: "",
        start: new Date(now + 60 * 60_000).toISOString(),
        stop: new Date(now + 120 * 60_000).toISOString(),
        is_new: true,
        is_live: false,
      },
      {
        id: "p-movie",
        channel_id: "ch-3",
        series_id: "",
        title: "Space Odyssey",
        subtitle: "",
        description: "",
        genres: ["Movie", "Sci-Fi"],
        image_url: "",
        start: new Date(now + 30 * 60_000).toISOString(),
        stop: new Date(now + 150 * 60_000).toISOString(),
        is_new: false,
        is_live: false,
      },
    ];

    setup("/livetv");
    expect(screen.getByTestId("guide-program-ids")).toHaveTextContent("p-live,p-new,p-movie");

    fireEvent.click(screen.getByRole("button", { name: "On now" }));
    expect(screen.getByTestId("guide-program-ids")).toHaveTextContent("p-live");

    fireEvent.click(screen.getByRole("button", { name: "New" }));
    expect(screen.getByTestId("guide-program-ids")).toHaveTextContent("p-new");

    fireEvent.click(screen.getByRole("button", { name: "Live" }));
    expect(screen.getByTestId("guide-program-ids")).toHaveTextContent("p-live");

    fireEvent.click(screen.getByRole("button", { name: "Movies" }));
    expect(screen.getByTestId("guide-program-ids")).toHaveTextContent("p-movie");
  });

  it("displays and dismisses a tuner-slot conflict warning returned after scheduling", () => {
    state.channels = [
      { id: "ch-1", number: "1", callsign: "CH1", name: "Channel 1", enabled: true },
    ];
    state.schedule.mockImplementation(
      (
        _payload: unknown,
        options?: { onSuccess?: (data: { conflict_warning?: { message: string } }) => void },
      ) => {
        options?.onSuccess?.({
          conflict_warning: {
            message: "2 overlapping recordings exceed 1 tuner slot",
          },
        });
      },
    );

    setup("/livetv");
    fireEvent.click(screen.getByRole("button", { name: "Record guide program" }));
    expect(screen.getByText("Tuner slot conflict warning")).toBeInTheDocument();
    expect(screen.getByText("2 overlapping recordings exceed 1 tuner slot")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Dismiss conflict warning" }));
    expect(
      screen.queryByText("2 overlapping recordings exceed 1 tuner slot"),
    ).not.toBeInTheDocument();
  });
});
