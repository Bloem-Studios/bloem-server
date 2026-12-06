import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, fireEvent, cleanup } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { setAccessToken, setProfileId, setProfileToken } from "@/api/client";
import type { LiveTVChannel, LiveTVProgram } from "@/api/bloemTypes";
import type { LiveTVPlayerChannelHud } from "@/components/livetv/LiveTVPlayer";
import { buildLiveWatchHref } from "@/lib/liveTVWatch";
import LiveTVWatch from "./LiveTVWatch";

const guideMock = vi.hoisted(() => ({
  channels: [] as LiveTVChannel[],
  programs: [] as LiveTVProgram[],
}));

vi.mock("@/hooks/useAuth", () => ({ useAuth: () => ({ profile: { id: "viewer-a" } }) }));
vi.mock("@/hooks/queries/useLiveTV", () => ({
  useLiveTVChannels: () => ({ data: guideMock.channels, isLoading: false }),
  useLiveTVGuide: () => ({ data: { programs: guideMock.programs }, isLoading: false }),
}));
vi.mock("@/components/livetv/LiveTVAccessGate", () => ({
  LiveTVAccessGate: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/player/hooks/useCodecDetection", () => ({
  useCodecDetection: () => ({
    settled: true,
    codecsVideo: ["h264"],
    codecsAudio: ["aac", "ac3", "eac3"],
    maxResolution: "1080p",
  }),
}));
vi.mock("@/components/livetv/LiveTVPlayer", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/components/livetv/LiveTVPlayer")>();
  return {
    ...actual,
    LiveTVPlayer: ({
      streamUrl,
      hud,
      hideHudZapOnMobile,
      onPrevChannel,
      onNextChannel,
      onErrorChange,
    }: {
      streamUrl: string;
      hud?: LiveTVPlayerChannelHud;
      hideHudZapOnMobile?: boolean;
      onPrevChannel?: () => void;
      onNextChannel?: () => void;
      onErrorChange: (message: string) => void;
    }) => (
      <div data-hide-hud-zap-on-mobile={String(Boolean(hideHudZapOnMobile))}>
        <video src={streamUrl} aria-label="Live video" />
        {hud ? (
          <div data-testid="player-hud">
            <span>{hud.number}</span>
            <span>{hud.name}</span>
            <span>{hud.now?.title ?? "No guide"}</span>
            <span>{hud.next?.title ?? ""}</span>
          </div>
        ) : null}
        {onPrevChannel ? (
          <button type="button" onClick={onPrevChannel}>
            Player Prev
          </button>
        ) : null}
        {onNextChannel ? (
          <button type="button" onClick={onNextChannel}>
            Player Next
          </button>
        ) : null}
        <button onClick={() => onErrorChange("Stream disconnected")}>Fail player</button>
      </div>
    ),
  };
});
afterEach(() => {
  cleanup();
  guideMock.channels = [];
  guideMock.programs = [];
  vi.unstubAllGlobals();
});
it("opens a guide watch link and releases the tuner after a fatal player error", async () => {
  setAccessToken("viewer-token");
  setProfileId("viewer-a");
  setProfileToken("pin-a");
  const requests: Array<{ url: string; method?: string; body?: BodyInit | null }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      requests.push({ url: String(input), method: init?.method, body: init?.body });
      if (init?.method === "DELETE") return new Response(null, { status: 204 });
      return Response.json({ session_id: "lease-1", hls_url: "/live.m3u8", transport: "hls" });
    }),
  );
  render(
    <MemoryRouter initialEntries={[buildLiveWatchHref("channel-1")]}>
      <Routes>
        <Route path="/watch/live/:channelId" element={<LiveTVWatch />} />
      </Routes>
    </MemoryRouter>,
  );
  await screen.findByLabelText("Live video");
  expect(requests[0]?.url).toBe("/api/bloem/v2/livetv/channels/channel-1/session");
  expect(JSON.parse(String(requests[0]?.body))).toEqual({
    codecs_video: ["h264"],
    codecs_audio: ["aac"],
    max_resolution: "1080p",
  });
  fireEvent.click(screen.getByText("Fail player"));
  await screen.findByText("Stream disconnected");
  expect(screen.queryByLabelText("Live video")).toBeNull();
  await waitFor(() =>
    expect(
      requests.some(
        (request) =>
          request.url === "/api/bloem/v2/livetv/sessions/lease-1" && request.method === "DELETE",
      ),
    ).toBe(true),
  );
  expect(screen.getByRole("link", { name: "Back to Live TV" }).getAttribute("href")).toBe(
    "/livetv",
  );
  expect(screen.getByText(/Reconnecting in 2s \(attempt 1 of 3\)/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(screen.queryByText(/Reconnecting in/)).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
});

function PathDisplay() {
  return <output data-testid="watch-path">{useLocation().pathname}</output>;
}

it("renders Now/Next HUD and zaps smoothly via Prev/Next controls and keyboard shortcuts", async () => {
  setAccessToken("viewer-token");
  setProfileId("viewer-a");
  setProfileToken("pin-a");
  const now = Date.now();
  const iso = (offsetMinutes: number) => new Date(now + offsetMinutes * 60_000).toISOString();

  guideMock.channels = [
    {
      id: "ch-1",
      tuner_id: "t1",
      number: "2.1",
      callsign: "KTVU",
      name: "Fox 2",
      logo_url: "",
      hd: true,
      enabled: true,
      stream_url: "",
      guide_station_id: "",
    },
    {
      id: "ch-disabled",
      tuner_id: "t1",
      number: "3.1",
      callsign: "OFF",
      name: "Disabled",
      logo_url: "",
      hd: false,
      enabled: false,
      stream_url: "",
      guide_station_id: "",
    },
    {
      id: "ch-2",
      tuner_id: "t1",
      number: "4.1",
      callsign: "KRON",
      name: "News 4",
      logo_url: "",
      hd: true,
      enabled: true,
      stream_url: "",
      guide_station_id: "",
    },
  ];
  guideMock.programs = [
    {
      id: "p-now",
      channel_id: "ch-1",
      series_id: "",
      title: "Morning Live",
      subtitle: "",
      description: "",
      genres: [],
      image_url: "",
      start: iso(-15),
      stop: iso(45),
      is_new: false,
      is_live: true,
    },
    {
      id: "p-next",
      channel_id: "ch-1",
      series_id: "",
      title: "Noon Special",
      subtitle: "",
      description: "",
      genres: [],
      image_url: "",
      start: iso(45),
      stop: iso(105),
      is_new: false,
      is_live: false,
    },
  ];

  const requests: Array<{ url: string; method?: string }> = [];
  let sessionSeq = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      requests.push({ url: String(input), method: init?.method });
      if (init?.method === "DELETE") return new Response(null, { status: 204 });
      sessionSeq += 1;
      return Response.json({
        session_id: `lease-${sessionSeq}`,
        hls_url: `/live-${sessionSeq}.m3u8`,
        transport: "hls",
      });
    }),
  );

  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[buildLiveWatchHref("ch-1")]}>
        <input aria-label="Chat input" />
        <Routes>
          <Route
            path="/watch/live/:channelId"
            element={
              <>
                <LiveTVWatch />
                <PathDisplay />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

  await screen.findByTestId("player-hud");
  expect(
    screen.getByTestId("player-hud").parentElement?.getAttribute("data-hide-hud-zap-on-mobile"),
  ).toBe("true");
  expect(screen.getByTestId("player-hud")).toHaveTextContent("2.1");
  expect(screen.getByTestId("player-hud")).toHaveTextContent("KTVU");
  expect(screen.getByTestId("player-hud")).toHaveTextContent("Morning Live");
  expect(screen.getByTestId("player-hud")).toHaveTextContent("Noon Special");

  // Button zap skips disabled ch-disabled and moves to ch-2.
  fireEvent.click(screen.getByRole("button", { name: "Player Next" }));
  await waitFor(() =>
    expect(screen.getByTestId("watch-path")).toHaveTextContent("/watch/live/ch-2"),
  );
  await waitFor(() =>
    expect(requests.some((r) => r.url === "/api/bloem/v2/livetv/channels/ch-2/session")).toBe(true),
  );

  // Typing in an input does NOT zap.
  fireEvent.keyDown(screen.getByLabelText("Chat input"), { key: "ArrowDown" });
  expect(screen.getByTestId("watch-path")).toHaveTextContent("/watch/live/ch-2");

  // Keyboard ArrowDown zaps back to ch-1.
  fireEvent.keyDown(window, { key: "ArrowDown" });
  await waitFor(() =>
    expect(screen.getByTestId("watch-path")).toHaveTextContent("/watch/live/ch-1"),
  );

  // Keyboard PageUp zaps forward to ch-2 again.
  fireEvent.keyDown(window, { key: "PageUp" });
  await waitFor(() =>
    expect(screen.getByTestId("watch-path")).toHaveTextContent("/watch/live/ch-2"),
  );
});
