import { beforeEach, describe, expect, it, vi } from "vitest";

const mockUseQuery = vi.fn();
const mockUseMutation = vi.fn();
const mockInvalidateQueries = vi.fn();
const mockSetQueryData = vi.fn();
const mockApi = vi.fn();

vi.mock("@tanstack/react-query", async () => {
  const actual =
    await vi.importActual<typeof import("@tanstack/react-query")>("@tanstack/react-query");
  return {
    ...actual,
    useQuery: (...args: unknown[]) => mockUseQuery(...args),
    useMutation: (...args: unknown[]) => mockUseMutation(...args),
    useQueryClient: () => ({
      invalidateQueries: mockInvalidateQueries,
      setQueryData: mockSetQueryData,
    }),
  };
});

vi.mock("@/api/client", async (original) => ({
  ...(await original<typeof import("@/api/client")>()),
}));
vi.mock("@/api/bloemClient", async (original) => ({
  ...(await original<typeof import("@/api/bloemClient")>()),
  nativeApi: (...args: unknown[]) => mockApi(...args),
}));

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn(), message: vi.fn() },
}));

import {
  ADMIN_LIVETV_CHANNEL_HEALTH_KEY,
  MAX_GUIDE_CHANNEL_QUERY_IDS,
  useAdminLiveTVChannelHealth,
  useLiveTVGuide,
  useLiveTVGuideSearch,
  useLiveTVRecordingConflicts,
  useLiveTVRecordings,
  useProbeLiveTVChannel,
} from "./useLiveTV";

describe("useLiveTV guide and recordings", () => {
  beforeEach(() => {
    mockUseQuery.mockReset();
    mockUseMutation.mockReset();
    mockInvalidateQueries.mockReset();
    mockSetQueryData.mockReset();
    mockApi.mockReset();
    mockUseQuery.mockImplementation((options: unknown) => options);
    mockUseMutation.mockImplementation((options: unknown) => options);
    mockApi.mockResolvedValue({ programs: [], recordings: [], channels: {} });
  });

  it("requests guide with channel and window params", async () => {
    useLiveTVGuide({
      channelIds: ["ch1", "ch2"],
      start: "2026-07-25T18:00:00Z",
      end: "2026-07-26T00:00:00Z",
    });
    const queryOptions = mockUseQuery.mock.calls[0]?.[0] as { queryFn: () => Promise<unknown> };
    await queryOptions.queryFn();
    expect(mockApi).toHaveBeenCalledWith(
      "/livetv/guide?channels=ch1%2Cch2&start=2026-07-25T18%3A00%3A00Z&end=2026-07-26T00%3A00%3A00Z",
    );
  });

  it("omits channels query param when channel count exceeds URI-safe threshold", async () => {
    const many = Array.from({ length: MAX_GUIDE_CHANNEL_QUERY_IDS + 1 }, (_, i) => `ch-${i}`);
    useLiveTVGuide({
      channelIds: many,
      start: "2026-07-25T18:00:00Z",
      end: "2026-07-26T00:00:00Z",
    });
    const queryOptions = mockUseQuery.mock.calls[0]?.[0] as { queryFn: () => Promise<unknown> };
    await queryOptions.queryFn();
    expect(mockApi).toHaveBeenCalledWith(
      "/livetv/guide?start=2026-07-25T18%3A00%3A00Z&end=2026-07-26T00%3A00%3A00Z",
    );
  });

  it("requests recordings with optional status", async () => {
    useLiveTVRecordings("scheduled");
    const queryOptions = mockUseQuery.mock.calls[0]?.[0] as {
      queryFn: (context: { signal: AbortSignal }) => Promise<unknown>;
    };
    const signal = new AbortController().signal;
    await queryOptions.queryFn({ signal });
    expect(mockApi).toHaveBeenCalledWith("/livetv/recordings?status=scheduled", { signal }, "safe");
  });

  it("searches guide programmes when query has at least 2 trimmed characters", async () => {
    mockApi.mockResolvedValueOnce({
      programs: [{ id: "p1", channel_id: "ch1", title: "Sports Tonight" }],
      query: "sports",
    });
    const shortQuery = useLiveTVGuideSearch(" a ") as unknown as { enabled: boolean };
    expect(shortQuery.enabled).toBe(false);

    useLiveTVGuideSearch("  sports  ");
    const queryOptions = mockUseQuery.mock.calls[1]?.[0] as {
      enabled: boolean;
      queryFn: () => Promise<{ programs: unknown[]; query: string }>;
    };
    expect(queryOptions.enabled).toBe(true);
    const result = await queryOptions.queryFn();
    expect(mockApi).toHaveBeenCalledWith("/livetv/guide/search?q=sports");
    expect(result).toEqual({
      programs: [{ id: "p1", channel_id: "ch1", title: "Sports Tonight" }],
      query: "sports",
    });
  });

  it("loads admin channel health snapshot", async () => {
    mockApi.mockResolvedValueOnce({
      channels: {
        ch1: { channel_id: "ch1", status: "healthy", consecutive_failures: 0 },
      },
    });
    useAdminLiveTVChannelHealth();
    const queryOptions = mockUseQuery.mock.calls[0]?.[0] as {
      queryKey: readonly string[];
      queryFn: () => Promise<Record<string, unknown>>;
    };
    expect(queryOptions.queryKey).toEqual(ADMIN_LIVETV_CHANNEL_HEALTH_KEY);
    const data = await queryOptions.queryFn();
    expect(mockApi).toHaveBeenCalledWith("/livetv/admin/channels/health");
    expect(data).toEqual({
      ch1: { channel_id: "ch1", status: "healthy", consecutive_failures: 0 },
    });
  });

  it("probes a channel and refreshes admin channel health cache", async () => {
    const probeResult = {
      channel_id: "ch/1",
      ok: true,
      status: "healthy",
      latency_ms: 48,
    };
    mockApi.mockResolvedValueOnce(probeResult);
    useProbeLiveTVChannel();
    const mutationOptions = mockUseMutation.mock.calls[0]?.[0] as {
      mutationFn: (channelId: string) => Promise<typeof probeResult>;
      onSuccess: (result: typeof probeResult) => void;
    };
    const result = await mutationOptions.mutationFn("ch/1");
    expect(mockApi).toHaveBeenCalledWith("/livetv/admin/channels/ch%2F1/test", {
      method: "POST",
    });
    expect(result).toEqual(probeResult);
    mutationOptions.onSuccess(result);
    expect(mockSetQueryData).toHaveBeenCalledWith(
      ADMIN_LIVETV_CHANNEL_HEALTH_KEY,
      expect.any(Function),
    );
    expect(mockInvalidateQueries).toHaveBeenCalledWith({
      queryKey: ADMIN_LIVETV_CHANNEL_HEALTH_KEY,
    });
  });

  it("checks DVR recording conflicts only when channel and window are complete", async () => {
    const incomplete = useLiveTVRecordingConflicts({ channelId: "ch1" }) as unknown as {
      enabled: boolean;
    };
    expect(incomplete.enabled).toBe(false);

    mockApi.mockResolvedValueOnce({
      channel_id: "ch2",
      tuner_id: "t1",
      has_conflict: true,
      slot_limit: 1,
      overlapping_count: 1,
      overlapping_ids: ["rec1"],
      message: "Tuner limit reached",
    });
    useLiveTVRecordingConflicts({
      channelId: "ch2",
      start: "2026-12-06T20:30:00Z",
      stop: "2026-12-06T21:30:00Z",
    });
    const queryOptions = mockUseQuery.mock.calls[1]?.[0] as {
      enabled: boolean;
      queryFn: () => Promise<unknown>;
    };
    expect(queryOptions.enabled).toBe(true);
    await queryOptions.queryFn();
    expect(mockApi).toHaveBeenCalledWith(
      "/livetv/recordings/conflicts?channel_id=ch2&start=2026-12-06T20%3A30%3A00Z&stop=2026-12-06T21%3A30%3A00Z",
    );
  });
});
