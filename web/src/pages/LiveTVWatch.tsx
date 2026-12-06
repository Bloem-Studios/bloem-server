import { useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router";
import { ArrowLeft, Radio } from "lucide-react";
import { captureProfileRequestContext } from "@/api/client";
import type { LiveTVSessionStartResponse } from "@/api/bloemTypes";
import { useBloemT } from "@/bloem/i18n";
import { LiveTVAccessGate } from "@/components/livetv/LiveTVAccessGate";
import { LiveTVPlayer } from "@/components/livetv/LiveTVPlayer";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { useCodecDetection } from "@/player/hooks/useCodecDetection";
import { buildLiveTVCapabilities } from "@/lib/liveTVCapabilities";
import { recordRecentChannel } from "@/lib/liveTVPreferences";
import { startLiveTVPlayback } from "@/lib/liveTVSession";

const MAX_AUTO_RECONNECTS = 3;
const RECONNECT_BACKOFF_SECONDS = [2, 4, 8];

export default function LiveTVWatch() {
  const { profile } = useAuth();
  const { channelId } = useParams<{ channelId: string }>();
  return (
    <div className="fixed inset-0 z-50 bg-black text-white">
      <LiveTVAccessGate>
        <LiveTVWatchContent key={`${profile?.id}:${channelId}`} channelId={channelId ?? ""} />
      </LiveTVAccessGate>
    </div>
  );
}

function LiveTVWatchContent({ channelId }: { channelId: string }) {
  const { profile } = useAuth();
  const probe = useCodecDetection();
  const [attempt, setAttempt] = useState(0);
  const [autoReconnectAttempt, setAutoReconnectAttempt] = useState(0);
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
  capabilities,
  autoReconnectAttempt,
  onAutoReconnect,
  onConnected,
  onRetry,
}: {
  channelId: string;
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

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center gap-4 border-b border-white/10 px-5 py-4">
        <Button
          asChild
          variant="ghost"
          size="icon"
          aria-label={bt("bloem.liveTv.watch.backToLiveTv")}
        >
          <Link to="/livetv">
            <ArrowLeft aria-hidden />
          </Link>
        </Button>
        <Radio className="h-5 w-5 text-orange-400" aria-hidden />
        <h1 className="text-lg font-medium">{bt("bloem.liveTv.title")}</h1>
      </header>
      <main className="relative flex min-h-0 flex-1 items-center justify-center">
        {session ? (
          <LiveTVPlayer
            streamUrl={session.hls_url || session.stream_url!}
            transport={session.transport}
            title={bt("bloem.liveTv.title")}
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
