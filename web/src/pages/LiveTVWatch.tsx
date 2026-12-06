import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { QueryClientContext } from "@tanstack/react-query";
import { ArrowLeft, ChevronDown, ChevronUp, Radio } from "lucide-react";
import { captureProfileRequestContext } from "@/api/client";
import type { LiveTVChannel, LiveTVProgram, LiveTVSessionStartResponse } from "@/api/bloemTypes";
import { useBloemT } from "@/bloem/i18n";
import { LiveTVAccessGate } from "@/components/livetv/LiveTVAccessGate";
import {
  isEditableKeyboardTarget,
  LiveTVPlayer,
  type LiveTVPlayerChannelHud,
} from "@/components/livetv/LiveTVPlayer";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { useLiveTVChannels, useLiveTVGuide } from "@/hooks/queries/useLiveTV";
import { useCodecDetection } from "@/player/hooks/useCodecDetection";
import { buildLiveTVCapabilities } from "@/lib/liveTVCapabilities";
import {
  buildGuideWindow,
  channelDisplayNumber,
  channelLabel,
  pickNowNext,
} from "@/lib/liveTVGuide";
import { recordRecentChannel } from "@/lib/liveTVPreferences";
import { startLiveTVPlayback } from "@/lib/liveTVSession";
import { buildLiveWatchHref } from "@/lib/liveTVWatch";
import { cn } from "@/lib/utils";

const MAX_AUTO_RECONNECTS = 3;
const RECONNECT_BACKOFF_SECONDS = [2, 4, 8];
const EMPTY_CHANNELS: LiveTVChannel[] = [];
const EMPTY_PROGRAMS: LiveTVProgram[] = [];

export default function LiveTVWatch() {
  const { profile } = useAuth();
  const { channelId } = useParams<{ channelId: string }>();
  const queryClient = useContext(QueryClientContext);
  const resolvedChannelId = channelId ?? "";
  return (
    <div className="fixed inset-0 z-50 h-dvh overflow-y-auto bg-black ps-[env(safe-area-inset-left)] pe-[env(safe-area-inset-right)] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] text-white">
      <LiveTVAccessGate>
        {queryClient ? (
          <LiveTVWatchWithGuide profileKey={profile?.id ?? ""} channelId={resolvedChannelId} />
        ) : (
          <LiveTVWatchContent
            key={`${profile?.id}:${resolvedChannelId}`}
            channelId={resolvedChannelId}
            channels={EMPTY_CHANNELS}
            programs={EMPTY_PROGRAMS}
          />
        )}
      </LiveTVAccessGate>
    </div>
  );
}

function LiveTVWatchWithGuide({
  profileKey,
  channelId,
}: {
  profileKey: string;
  channelId: string;
}) {
  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 30_000);
    return () => window.clearInterval(id);
  }, []);
  const guideWindow = useMemo(() => {
    const win = buildGuideWindow(new Date(nowMs), 0, 4);
    return {
      start: new Date(win.startMs).toISOString(),
      end: new Date(win.endMs).toISOString(),
    };
  }, [nowMs]);
  const channelsQuery = useLiveTVChannels();
  const guideQuery = useLiveTVGuide(
    {
      channelIds: channelId ? [channelId] : undefined,
      start: guideWindow.start,
      end: guideWindow.end,
    },
    Boolean(channelId),
  );
  const channels = channelsQuery.data ?? EMPTY_CHANNELS;
  const programs = guideQuery.data?.programs ?? EMPTY_PROGRAMS;

  return (
    <LiveTVWatchContent
      key={`${profileKey}:${channelId}`}
      channelId={channelId}
      channels={channels}
      programs={programs}
      nowMs={nowMs}
    />
  );
}

function LiveTVWatchContent({
  channelId,
  channels,
  programs,
  nowMs,
}: {
  channelId: string;
  channels: LiveTVChannel[];
  programs: LiveTVProgram[];
  nowMs?: number;
}) {
  const { profile } = useAuth();
  const navigate = useNavigate();
  const probe = useCodecDetection();
  const [attempt, setAttempt] = useState(0);
  const [autoReconnectAttempt, setAutoReconnectAttempt] = useState(0);

  const enabledChannels = useMemo(() => channels.filter((ch) => ch.enabled), [channels]);
  const currentIndex = useMemo(
    () => enabledChannels.findIndex((ch) => ch.id === channelId),
    [enabledChannels, channelId],
  );
  const currentChannel = currentIndex >= 0 ? (enabledChannels[currentIndex] ?? null) : null;
  const canZap = enabledChannels.length > 1 && currentIndex >= 0;
  const prevChannel = canZap
    ? (enabledChannels[(currentIndex - 1 + enabledChannels.length) % enabledChannels.length] ??
      null)
    : null;
  const nextChannel = canZap
    ? (enabledChannels[(currentIndex + 1) % enabledChannels.length] ?? null)
    : null;

  const zapToPrev = useMemo(
    () =>
      prevChannel
        ? () => {
            void navigate(buildLiveWatchHref(prevChannel.id, "/livetv"), { replace: true });
          }
        : undefined,
    [navigate, prevChannel],
  );
  const zapToNext = useMemo(
    () =>
      nextChannel
        ? () => {
            void navigate(buildLiveWatchHref(nextChannel.id, "/livetv"), { replace: true });
          }
        : undefined,
    [navigate, nextChannel],
  );

  useEffect(() => {
    if (!zapToPrev && !zapToNext) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
      if (isEditableKeyboardTarget(event.target)) return;
      if (event.key === "ArrowUp" || event.key === "PageUp") {
        if (!zapToNext) return;
        event.preventDefault();
        zapToNext();
      } else if (event.key === "ArrowDown" || event.key === "PageDown") {
        if (!zapToPrev) return;
        event.preventDefault();
        zapToPrev();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [zapToPrev, zapToNext]);

  const hud = useMemo<LiveTVPlayerChannelHud | undefined>(() => {
    if (!currentChannel) return undefined;
    const nowDate = nowMs !== undefined ? new Date(nowMs) : new Date();
    const slot = pickNowNext(programs, currentChannel.id, nowDate);
    return {
      number: channelDisplayNumber(currentChannel),
      name: currentChannel.callsign || currentChannel.name,
      now: slot.now,
      next: slot.next,
      nowMs,
    };
  }, [currentChannel, programs, nowMs]);

  useEffect(() => {
    if (channelId) {
      recordRecentChannel(profile?.id ?? null, channelId);
    }
  }, [profile?.id, channelId]);
  const capabilities = probe.settled
    ? JSON.stringify(
        buildLiveTVCapabilities({
          codecs_video: probe.codecsVideo,
          codecs_audio: probe.codecsAudio,
          max_resolution: probe.maxResolution,
          containers: probe.containers,
          hdr: probe.hdr,
        }),
      )
    : null;
  return (
    <LiveTVWatchAttempt
      key={`${capabilities}:${attempt}`}
      channelId={channelId}
      currentChannel={currentChannel}
      hud={hud}
      onPrevChannel={zapToPrev}
      onNextChannel={zapToNext}
      prevChannelLabel={prevChannel ? channelLabel(prevChannel) : undefined}
      nextChannelLabel={nextChannel ? channelLabel(nextChannel) : undefined}
      capabilities={capabilities}
      autoReconnectAttempt={autoReconnectAttempt}
      onAutoReconnect={() => {
        setAutoReconnectAttempt((value) => value + 1);
        setAttempt((value) => value + 1);
      }}
      onConnected={() => setAutoReconnectAttempt(0)}
      onRetry={() => {
        setAutoReconnectAttempt(0);
        setAttempt((value) => value + 1);
      }}
    />
  );
}

function LiveTVWatchAttempt({
  channelId,
  currentChannel,
  hud,
  onPrevChannel,
  onNextChannel,
  prevChannelLabel,
  nextChannelLabel,
  capabilities,
  autoReconnectAttempt,
  onAutoReconnect,
  onConnected,
  onRetry,
}: {
  channelId: string;
  currentChannel: LiveTVChannel | null;
  hud?: LiveTVPlayerChannelHud;
  onPrevChannel?: () => void;
  onNextChannel?: () => void;
  prevChannelLabel?: string;
  nextChannelLabel?: string;
  capabilities: string | null;
  autoReconnectAttempt: number;
  onAutoReconnect: () => void;
  onConnected: () => void;
  onRetry: () => void;
}) {
  const bt = useBloemT();
  const [authority] = useState(captureProfileRequestContext);
  const [session, setSession] = useState<LiveTVSessionStartResponse | null>(null);
  const [playbackError, setPlaybackError] = useState<string | null>(null);
  const [reconnectSeconds, setReconnectSeconds] = useState<number | null>(null);
  const error =
    playbackError ??
    (!authority || !channelId ? bt("bloem.liveTv.watch.selectProfileAndChannel") : null);
  const stopPlayback = useRef<(() => void) | null>(null);
  useEffect(() => {
    if (!capabilities || !authority || !channelId) return;
    const stop = startLiveTVPlayback(
      channelId,
      authority,
      JSON.parse(capabilities),
      (started) => {
        setSession(started);
        setReconnectSeconds(null);
      },
      (failure) => {
        setSession(null);
        setPlaybackError(failure.message);
      },
    );
    stopPlayback.current = stop;
    return stop;
  }, [channelId, capabilities, authority]);

  useEffect(() => {
    if (!session) return;
    const stableTimer = window.setTimeout(onConnected, 15_000);
    return () => window.clearTimeout(stableTimer);
  }, [session, onConnected]);

  useEffect(() => {
    if (reconnectSeconds === null) return;
    if (reconnectSeconds <= 0) {
      onAutoReconnect();
      return;
    }
    const timer = window.setTimeout(
      () => setReconnectSeconds((prev) => (prev === null ? null : prev - 1)),
      1_000,
    );
    return () => window.clearTimeout(timer);
  }, [reconnectSeconds, onAutoReconnect]);

  const headingTitle = currentChannel ? channelLabel(currentChannel) : bt("bloem.liveTv.title");

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center justify-between gap-2 border-b border-white/10 px-3 py-2 sm:gap-4 sm:px-5 sm:py-4">
        <div className="flex min-w-0 items-center gap-2 sm:gap-4">
          <Button
            asChild
            variant="ghost"
            size="icon"
            className="min-h-11 min-w-11 sm:min-h-9 sm:min-w-9"
            aria-label={bt("bloem.liveTv.watch.backToLiveTv")}
          >
            <Link to="/livetv">
              <ArrowLeft aria-hidden />
            </Link>
          </Button>
          <Radio className="h-5 w-5 shrink-0 text-orange-400" aria-hidden />
          <h1 className="truncate text-base font-medium sm:text-lg">{headingTitle}</h1>
        </div>
        {onPrevChannel || onNextChannel ? (
          <div className="flex shrink-0 items-center gap-1.5">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="min-h-11 min-w-11 sm:min-h-9 sm:min-w-9"
              onClick={onPrevChannel}
              disabled={!onPrevChannel}
              aria-label={
                prevChannelLabel
                  ? bt("bloem.liveTv.player.prevChannelNamed", { channel: prevChannelLabel })
                  : bt("bloem.liveTv.player.prevChannel")
              }
            >
              <ChevronDown className="h-4 w-4" aria-hidden />
              <span className="hidden sm:inline">{bt("bloem.liveTv.player.prevShort")}</span>
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="min-h-11 min-w-11 sm:min-h-9 sm:min-w-9"
              onClick={onNextChannel}
              disabled={!onNextChannel}
              aria-label={
                nextChannelLabel
                  ? bt("bloem.liveTv.player.nextChannelNamed", { channel: nextChannelLabel })
                  : bt("bloem.liveTv.player.nextChannel")
              }
            >
              <span className="hidden sm:inline">{bt("bloem.liveTv.player.nextShort")}</span>
              <ChevronUp className="h-4 w-4" aria-hidden />
            </Button>
          </div>
        ) : null}
      </header>
      <main
        className={cn(
          "relative flex min-h-0 flex-1 items-center justify-center",
          !session && "overflow-y-auto",
        )}
      >
        {session ? (
          <LiveTVPlayer
            streamUrl={session.hls_url || session.stream_url!}
            transport={session.transport}
            title={headingTitle}
            hud={hud}
            onPrevChannel={onPrevChannel}
            onNextChannel={onNextChannel}
            prevChannelLabel={prevChannelLabel}
            nextChannelLabel={nextChannelLabel}
            disableKeyboardZapping
            hideHudZapOnMobile
            className="h-full w-full"
            onErrorChange={(message) => {
              if (!message) return;
              stopPlayback.current?.();
              setSession(null);
              setPlaybackError(message);
              if (autoReconnectAttempt < MAX_AUTO_RECONNECTS) {
                const delay = RECONNECT_BACKOFF_SECONDS[autoReconnectAttempt] ?? 8;
                setReconnectSeconds(delay);
              }
            }}
          />
        ) : (
          <div className="flex max-w-lg flex-col items-center gap-5 px-6 text-center" role="status">
            <p className="text-white/75">{error ?? bt("bloem.liveTv.watch.connecting")}</p>
            {reconnectSeconds !== null && (
              <p className="text-sm text-orange-300">
                {bt("bloem.liveTv.watch.reconnecting", {
                  seconds: reconnectSeconds,
                  attempt: autoReconnectAttempt + 1,
                  max: MAX_AUTO_RECONNECTS,
                })}
              </p>
            )}
            {error && (
              <div className="flex flex-wrap items-center justify-center gap-2">
                <Button onClick={onRetry}>
                  {reconnectSeconds !== null
                    ? bt("bloem.liveTv.watch.retryNow")
                    : bt("bloem.liveTv.tryAgain")}
                </Button>
                {reconnectSeconds !== null && (
                  <Button variant="outline" onClick={() => setReconnectSeconds(null)}>
                    {bt("bloem.liveTv.watch.cancelReconnect")}
                  </Button>
                )}
              </div>
            )}
          </div>
        )}
      </main>
    </div>
  );
}
