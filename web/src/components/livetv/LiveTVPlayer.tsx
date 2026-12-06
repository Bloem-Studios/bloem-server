import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent,
} from "react";
import Hls from "hls.js";
import mpegts from "mpegts.js";
import { ChevronDown, ChevronUp } from "lucide-react";
import { getAccessToken, getProfileToken } from "@/api/client";
import { getProfileId } from "@/api/bloemClient";
import { bloemT, useBloemT } from "@/bloem/i18n";
import { formatGuideTime, progressFraction } from "@/lib/liveTVGuide";
import { cn } from "@/lib/utils";

export type LiveTVPlayerProgram = {
  title: string;
  start: string;
  stop: string;
};

export type LiveTVPlayerChannelHud = {
  number?: string;
  name: string;
  now?: LiveTVPlayerProgram | null;
  next?: LiveTVPlayerProgram | null;
  /** Optional epoch ms for deterministic progress bar calculation. */
  nowMs?: number;
};

type LiveTVPlayerProps = {
  streamUrl: string;
  /** Defaults to mpegts when omitted. */
  transport?: "mpegts" | "hls";
  title?: string;
  className?: string;
  /** Hide native controls when the host draws its own chrome (fullscreen watch). */
  hideNativeControls?: boolean;
  /** Compact Now & Next channel/program HUD overlay. */
  hud?: LiveTVPlayerChannelHud;
  /** Zap to previous channel. */
  onPrevChannel?: () => void;
  /** Zap to next channel. */
  onNextChannel?: () => void;
  prevChannelLabel?: string;
  nextChannelLabel?: string;
  /** Set when a parent page already handles global keyboard channel zapping. */
  disableKeyboardZapping?: boolean;
  /** Hide HUD prev/next buttons on narrow viewports when the parent header already renders them. */
  hideHudZapOnMobile?: boolean;
  onPlayingChange?: (playing: boolean) => void;
  onErrorChange?: (error: string | null) => void;
  onStartingChange?: (starting: boolean) => void;
};

export function isEditableKeyboardTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return true;
  return target.isContentEditable || target.closest("[contenteditable='true']") !== null;
}

function authHeaders(): Record<string, string> {
  const headers: Record<string, string> = {};
  const token = getAccessToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  const profileId = getProfileId();
  if (profileId) headers["X-Profile-Id"] = profileId;
  const profileToken = getProfileToken();
  if (profileToken) headers["X-Profile-Token"] = profileToken;
  return headers;
}

function resolveStreamUrl(streamUrl: string): string {
  if (streamUrl.startsWith("http://") || streamUrl.startsWith("https://")) {
    return streamUrl;
  }
  if (typeof window === "undefined") return streamUrl;
  return new URL(streamUrl, window.location.origin).toString();
}

/** Match VideoPlayer's load policy so cold HLS remuxes can retry through 404s. */
const retryingLoadPolicy = {
  maxTimeToFirstByteMs: 45000,
  maxLoadTimeMs: 45000,
  timeoutRetry: { maxNumRetry: 6, retryDelayMs: 400, maxRetryDelayMs: 2000 },
  errorRetry: { maxNumRetry: 6, retryDelayMs: 400, maxRetryDelayMs: 2000 },
};

/**
 * Plays a Live TV stream. Uses hls.js for remuxed HLS (`transport=hls`) and
 * mpegts.js for the MPEG-TS session proxy.
 */
export function LiveTVPlayer({
  streamUrl,
  transport = "mpegts",
  title,
  className,
  hideNativeControls = false,
  hud,
  onPrevChannel,
  onNextChannel,
  prevChannelLabel,
  nextChannelLabel,
  disableKeyboardZapping = false,
  hideHudZapOnMobile = false,
  onPlayingChange,
  onErrorChange,
  onStartingChange,
}: LiveTVPlayerProps) {
  const bt = useBloemT();
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const mpegtsRef = useRef<ReturnType<typeof mpegts.createPlayer> | null>(null);
  const hlsRef = useRef<Hls | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [starting, setStarting] = useState(true);
  const [hudState, setHudState] = useState({ active: true, seq: 0 });
  const hudActive = hudState.active;
  const showOverlay = Boolean(hud || onPrevChannel || onNextChannel);
  const networkRecoveryRef = useRef(0);
  const lastRecoveryAtRef = useRef(0);

  const revealHud = useCallback(() => {
    setHudState((prev) => ({ active: true, seq: prev.seq + 1 }));
  }, []);

  const toggleHud = useCallback(() => {
    setHudState((prev) => ({ active: !prev.active, seq: prev.seq + 1 }));
  }, []);

  const handleWrapperPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      if (!showOverlay) return;
      const target = event.target;
      if (
        target instanceof Element &&
        target.closest('[data-testid="livetv-zapping-hud"]') !== null
      ) {
        revealHud();
        return;
      }
      if (event.pointerType === "mouse") {
        revealHud();
        return;
      }
      toggleHud();
    },
    [showOverlay, revealHud, toggleHud],
  );

  const handleWrapperPointerMove = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      if (!showOverlay || event.pointerType !== "mouse") return;
      revealHud();
    },
    [showOverlay, revealHud],
  );

  useEffect(() => {
    if (!showOverlay || !hudState.active) return;
    const hideTimer = window.setTimeout(() => {
      setHudState((prev) => (prev.active ? { ...prev, active: false } : prev));
    }, 6_000);
    return () => window.clearTimeout(hideTimer);
  }, [showOverlay, hudState.active, hudState.seq, hud?.number, hud?.name]);

  useEffect(() => {
    if (disableKeyboardZapping || (!onPrevChannel && !onNextChannel)) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
      if (isEditableKeyboardTarget(event.target)) return;
      if (event.key === "ArrowUp" || event.key === "PageUp") {
        if (!onNextChannel) return;
        event.preventDefault();
        revealHud();
        onNextChannel();
      } else if (event.key === "ArrowDown" || event.key === "PageDown") {
        if (!onPrevChannel) return;
        event.preventDefault();
        revealHud();
        onPrevChannel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [disableKeyboardZapping, onPrevChannel, onNextChannel, revealHud]);

  useEffect(() => {
    onErrorChange?.(error);
  }, [error, onErrorChange]);

  useEffect(() => {
    onStartingChange?.(starting);
  }, [starting, onStartingChange]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || !streamUrl) return;

    // eslint-disable-next-line react-hooks/set-state-in-effect -- a new stream URL starts a fresh attachment
    setError(null);
    setStarting(true);
    networkRecoveryRef.current = 0;
    lastRecoveryAtRef.current = 0;

    let parsed: URL;
    try {
      parsed = new URL(resolveStreamUrl(streamUrl));
    } catch {
      setError(bloemT("bloem.liveTv.player.couldNotStart"));
      setStarting(false);
      return;
    }
    const url = parsed.href;
    if (parsed.origin !== window.location.origin || parsed.username || parsed.password) {
      setError(bloemT("bloem.liveTv.player.unsupportedAddress"));
      setStarting(false);
      return;
    }
    const isHLS = transport === "hls" || parsed.pathname.endsWith(".m3u8");

    if (isHLS) {
      // Server-issued delivery tokens are bound to the active stream and viewer.
      // Never add account credentials to URLs, including native media requests.
      const playUrl = url;
      if (!Hls.isSupported()) {
        if (!video.canPlayType("application/vnd.apple.mpegurl") || !parsed.searchParams.get("st")) {
          setError(bloemT("bloem.liveTv.player.browserCannotPlay"));
          setStarting(false);
          return;
        }
        let disposed = false;
        const ready = () => {
          setStarting(false);
          void video.play().catch(() => {
            if (!disposed) onPlayingChange?.(false);
          });
        };
        const failed = () => {
          setError(bloemT("bloem.liveTv.player.stopped"));
          setStarting(false);
          onPlayingChange?.(false);
        };
        const playing = () => onPlayingChange?.(true);
        const paused = () => onPlayingChange?.(false);
        video.addEventListener("loadedmetadata", ready);
        video.addEventListener("error", failed);
        video.addEventListener("playing", playing);
        video.addEventListener("pause", paused);
        video.src = playUrl;
        video.load();
        return () => {
          disposed = true;
          video.removeEventListener("loadedmetadata", ready);
          video.removeEventListener("error", failed);
          video.removeEventListener("playing", playing);
          video.removeEventListener("pause", paused);
          video.pause();
          video.removeAttribute("src");
          video.load();
        };
      }
      const hls = new Hls({
        enableWorker: true,
        // The live bridge emits standard HLS: 1s MPEG-TS segments, no
        // #EXT-X-PART and no #EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD. Low-latency
        // mode plus a tight max-latency ceiling made hls.js chase a live edge
        // that briefly outruns it at startup (the encoder bursts above realtime
        // draining the tuner buffer), forcing an edge seek into an unbuffered
        // gap → bufferStalledError → teardown after ~3 segments.
        lowLatencyMode: false,
        liveSyncDurationCount: 3,
        backBufferLength: 30,
        manifestLoadPolicy: { default: retryingLoadPolicy },
        playlistLoadPolicy: { default: retryingLoadPolicy },
        fragLoadPolicy: { default: retryingLoadPolicy },
        xhrSetup: (xhr, requestUrl) => {
          if (new URL(requestUrl, url).origin !== parsed.origin) {
            throw new Error("Cross-origin Live TV media requests are not supported.");
          }
          const headers = authHeaders();
          for (const [key, value] of Object.entries(headers)) {
            xhr.setRequestHeader(key, value);
          }
        },
      });
      hlsRef.current = hls;
      hls.loadSource(playUrl);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        void video.play().then(
          () => {
            setStarting(false);
            onPlayingChange?.(true);
          },
          () => {
            setStarting(false);
            onPlayingChange?.(false);
          },
        );
      });
      hls.on(Hls.Events.ERROR, (_event, data) => {
        if (!data.fatal) return;
        // Surface the real cause: the handler used to swallow details, which hid
        // whether a stall was a network, media, or buffer problem.
        const frag = data.frag as { sn?: number | string; url?: string } | undefined;
        console.warn("livetv hls fatal error", {
          type: data.type,
          details: data.details,
          sourceBufferName: (data as { sourceBufferName?: string }).sourceBufferName,
          fragSn: frag?.sn,
          mediaErrorCode: video.error?.code ?? null,
        });
        const now = Date.now();
        if (now - lastRecoveryAtRef.current < 1500) return;
        lastRecoveryAtRef.current = now;

        if (data.type === Hls.ErrorTypes.NETWORK_ERROR && networkRecoveryRef.current < 8) {
          networkRecoveryRef.current += 1;
          // Playlist often 404s for a beat while ffmpeg writes the first segment.
          hls.startLoad();
          return;
        }
        // A live encode can briefly outrun the player; a stall means the buffer
        // drained, not that the media is undecodable. Jump back to the live edge
        // and resume loading instead of the disruptive full-MSE reset that
        // recoverMediaError() performs (which tore the session down on startup).
        if (
          data.details === Hls.ErrorDetails.BUFFER_STALLED_ERROR &&
          networkRecoveryRef.current < 8
        ) {
          networkRecoveryRef.current += 1;
          if (hls.liveSyncPosition != null) {
            video.currentTime = hls.liveSyncPosition;
          }
          hls.startLoad();
          return;
        }
        // bufferAppendError is usually a bad fragment (video-only first segment,
        // corrupt TS, track layout change). recoverMediaError alone re-appends
        // the same frag; skip forward to the live edge so the sliding window can
        // age the offender out before we reset MSE.
        if (
          data.details === Hls.ErrorDetails.BUFFER_APPEND_ERROR &&
          networkRecoveryRef.current < 5
        ) {
          networkRecoveryRef.current += 1;
          if (hls.liveSyncPosition != null) {
            video.currentTime = hls.liveSyncPosition;
          }
          hls.recoverMediaError();
          hls.startLoad();
          return;
        }
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && networkRecoveryRef.current < 3) {
          networkRecoveryRef.current += 1;
          hls.recoverMediaError();
          return;
        }
        const detail = data.details;
        const friendly =
          detail === "manifestLoadError"
            ? bloemT("bloem.liveTv.player.didNotStart")
            : detail === "bufferAppendError"
              ? bloemT("bloem.liveTv.player.browserCouldNotPlay")
              : detail || bloemT("bloem.liveTv.player.hlsPlaybackError");
        setError(friendly);
        setStarting(false);
      });
      return () => {
        hls.destroy();
        if (hlsRef.current === hls) hlsRef.current = null;
      };
    }

    if (!mpegts.isSupported() || !mpegts.getFeatureList().mseLivePlayback) {
      setError(bloemT("bloem.liveTv.player.browserCannotPlay"));
      setStarting(false);
      return;
    }

    const player = mpegts.createPlayer(
      {
        type: "mpegts",
        isLive: true,
        url,
      },
      {
        enableStashBuffer: false,
        liveBufferLatencyChasing: true,
        liveSync: true,
        headers: authHeaders(),
      },
    );
    mpegtsRef.current = player;
    player.attachMediaElement(video);
    player.on(mpegts.Events.ERROR, (_type: string, _detail: string, info: unknown) => {
      const message =
        typeof info === "object" && info && "msg" in info
          ? String((info as { msg?: string }).msg ?? bloemT("bloem.liveTv.player.playbackError"))
          : bloemT("bloem.liveTv.player.playbackError");
      setError(message);
      setStarting(false);
    });
    player.load();
    const playResult = player.play();
    if (playResult && typeof playResult.then === "function") {
      void playResult.then(
        () => {
          setStarting(false);
          onPlayingChange?.(true);
        },
        () => {
          setStarting(false);
          onPlayingChange?.(false);
        },
      );
    } else {
      setStarting(false);
    }

    return () => {
      try {
        player.pause();
        player.unload();
        player.detachMediaElement();
        player.destroy();
      } catch {
        // Best-effort teardown when the session URL changes.
      }
      if (mpegtsRef.current === player) mpegtsRef.current = null;
    };
  }, [streamUrl, transport, onPlayingChange]);

  const nowDate = hud?.nowMs !== undefined ? new Date(hud.nowMs) : new Date();
  const progress = hud?.now ? progressFraction(hud.now.start, hud.now.stop, nowDate) : 0;
  const progressPct = Math.round(progress * 100);

  return (
    <div
      className={cn("group relative overflow-hidden bg-black", className)}
      onPointerDown={showOverlay ? handleWrapperPointerDown : undefined}
      onPointerMove={showOverlay ? handleWrapperPointerMove : undefined}
    >
      <video
        ref={videoRef}
        className="h-full w-full object-contain"
        controls={!hideNativeControls}
        playsInline
        autoPlay
        aria-label={
          title
            ? bt("bloem.liveTv.player.labelWithTitle", { title })
            : bt("bloem.liveTv.player.label")
        }
      />
      {showOverlay ? (
        <div
          data-testid="livetv-zapping-hud"
          onFocus={revealHud}
          className={cn(
            "pointer-events-none absolute inset-x-4 top-4 z-10 flex flex-wrap items-start justify-between gap-3 transition-opacity duration-300",
            hudActive ? "opacity-100" : "opacity-0 group-focus-within:opacity-100",
          )}
        >
          {hud ? (
            <section
              aria-label={bt("bloem.liveTv.player.guideOverlayLabel")}
              className={cn(
                "max-w-md min-w-0 rounded-xl border border-white/15 bg-black/75 px-4 py-3 text-white shadow-lg backdrop-blur-md",
                hudActive ? "pointer-events-auto" : "pointer-events-none",
              )}
            >
              <div className="flex items-center gap-2">
                {hud.number ? (
                  <span className="rounded bg-orange-500/20 px-2 py-0.5 text-xs font-semibold text-orange-300 tabular-nums">
                    {hud.number}
                  </span>
                ) : null}
                <p className="truncate text-sm font-semibold">{hud.name}</p>
              </div>
              <div className="mt-2 space-y-1.5">
                <div className="flex items-baseline justify-between gap-3 text-xs">
                  <span className="truncate font-medium text-white">
                    <span className="me-1.5 text-[0.625rem] font-semibold tracking-wide text-orange-300 uppercase">
                      {bt("bloem.liveTv.player.nowBadge")}
                    </span>
                    {hud.now ? hud.now.title : bt("bloem.liveTv.noGuideData")}
                  </span>
                  {hud.now ? (
                    <span className="shrink-0 text-[0.6875rem] text-white/70 tabular-nums">
                      {bt("bloem.liveTv.timeRange", {
                        start: formatGuideTime(hud.now.start),
                        stop: formatGuideTime(hud.now.stop),
                      })}
                    </span>
                  ) : null}
                </div>
                {hud.now ? (
                  <div
                    role="progressbar"
                    aria-label={bt("bloem.liveTv.player.programProgress")}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    aria-valuenow={progressPct}
                    className="h-1.5 w-full overflow-hidden rounded-full bg-white/15"
                  >
                    <div
                      className="h-full rounded-full bg-orange-400 transition-[width] duration-300"
                      style={{ width: `${progressPct}%` }}
                    />
                  </div>
                ) : null}
                {hud.next ? (
                  <div className="flex items-baseline justify-between gap-3 text-xs text-white/75">
                    <span className="truncate">
                      <span className="me-1.5 text-[0.625rem] font-semibold tracking-wide text-white/55 uppercase">
                        {bt("bloem.liveTv.player.nextBadge")}
                      </span>
                      {hud.next.title}
                    </span>
                    <span className="shrink-0 text-[0.6875rem] text-white/60 tabular-nums">
                      {formatGuideTime(hud.next.start)}
                    </span>
                  </div>
                ) : null}
              </div>
            </section>
          ) : (
            <div />
          )}
          {onPrevChannel || onNextChannel ? (
            <div
              className={cn(
                "items-center gap-1 rounded-xl border border-white/15 bg-black/75 p-1 shadow-lg backdrop-blur-md",
                hideHudZapOnMobile ? "hidden sm:flex" : "flex",
                hudActive ? "pointer-events-auto" : "pointer-events-none",
              )}
            >
              <button
                type="button"
                onClick={onPrevChannel}
                disabled={!onPrevChannel}
                aria-label={
                  prevChannelLabel
                    ? bt("bloem.liveTv.player.prevChannelNamed", { channel: prevChannelLabel })
                    : bt("bloem.liveTv.player.prevChannel")
                }
                title={bt("bloem.liveTv.player.prevChannelTitle")}
                className="inline-flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-white transition hover:bg-white/15 focus-visible:ring-2 focus-visible:ring-orange-400 focus-visible:outline-none disabled:opacity-40 sm:min-h-8 sm:min-w-8"
              >
                <ChevronDown className="h-4 w-4" aria-hidden />
                <span>{bt("bloem.liveTv.player.prevShort")}</span>
              </button>
              <button
                type="button"
                onClick={onNextChannel}
                disabled={!onNextChannel}
                aria-label={
                  nextChannelLabel
                    ? bt("bloem.liveTv.player.nextChannelNamed", { channel: nextChannelLabel })
                    : bt("bloem.liveTv.player.nextChannel")
                }
                title={bt("bloem.liveTv.player.nextChannelTitle")}
                className="inline-flex min-h-11 min-w-11 items-center justify-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-white transition hover:bg-white/15 focus-visible:ring-2 focus-visible:ring-orange-400 focus-visible:outline-none disabled:opacity-40 sm:min-h-8 sm:min-w-8"
              >
                <span>{bt("bloem.liveTv.player.nextShort")}</span>
                <ChevronUp className="h-4 w-4" aria-hidden />
              </button>
            </div>
          ) : null}
        </div>
      ) : null}
      {starting && !hideNativeControls ? (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/40">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-white/20 border-t-white" />
        </div>
      ) : null}
      {error && !hideNativeControls ? (
        <div className="absolute inset-x-0 bottom-0 bg-black/80 px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] text-sm text-white">
          {error}
        </div>
      ) : null}
    </div>
  );
}
