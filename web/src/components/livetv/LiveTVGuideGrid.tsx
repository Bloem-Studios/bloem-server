import { useMemo } from "react";
import type { LiveTVChannel, LiveTVProgram } from "@/api/bloemTypes";
import { useBloemT } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  buildGuideWindow,
  channelDisplayNumber,
  formatGuideTime,
  guideTimeTicks,
  layoutProgramsForChannel,
} from "@/lib/liveTVGuide";
import { cn } from "@/lib/utils";
import { Circle, Play } from "lucide-react";

const MOVIE_GENRE_RE = /\b(movie|movies|film|films)\b/i;

export type GuideQuickFilter = "all" | "now" | "new" | "live" | "movies";

function matchesQuickFilter(
  program: LiveTVProgram,
  filter: GuideQuickFilter,
  nowMs: number,
): boolean {
  if (filter === "all") return true;
  if (filter === "now") {
    const startMs = Date.parse(program.start);
    const stopMs = Date.parse(program.stop);
    return !Number.isNaN(startMs) && !Number.isNaN(stopMs) && startMs <= nowMs && stopMs > nowMs;
  }
  if (filter === "new") return Boolean(program.is_new);
  if (filter === "live") return Boolean(program.is_live);
  if (filter === "movies") {
    return (program.genres ?? []).some((genre) => MOVIE_GENRE_RE.test(genre));
  }
  return true;
}

type LiveTVGuideGridProps = {
  channels: LiveTVChannel[];
  programs: LiveTVProgram[];
  selectedChannelId: string | null;
  now?: Date;
  quickFilter?: GuideQuickFilter;
  onSelectChannel: (channelId: string) => void;
  onWatch: (channelId: string) => void;
  onRecord: (programId: string) => void;
  onRecordSeries?: (program: LiveTVProgram) => void;
  recordDisabled?: boolean;
  /** Channel currently starting a watch session; only that row's Play is disabled. */
  startingChannelId?: string | null;
};

export function LiveTVGuideGrid({
  channels,
  programs,
  selectedChannelId,
  now = new Date(),
  quickFilter = "all",
  onSelectChannel,
  onWatch,
  onRecord,
  onRecordSeries,
  recordDisabled,
  startingChannelId = null,
}: LiveTVGuideGridProps) {
  const bt = useBloemT();
  const nowMs = now.getTime();
  const visiblePrograms = useMemo(
    () =>
      quickFilter === "all"
        ? programs
        : programs.filter((program) => matchesQuickFilter(program, quickFilter, nowMs)),
    [programs, quickFilter, nowMs],
  );
  const programById = useMemo(
    () => new Map(visiblePrograms.map((program) => [program.id, program])),
    [visiblePrograms],
  );
  const window = buildGuideWindow(now);
  const ticks = guideTimeTicks(window);
  const gridWidth = (window.endMs - window.startMs) * window.pxPerMs;
  const nowOffset = Math.min(
    gridWidth,
    Math.max(0, (now.getTime() - window.startMs) * window.pxPerMs),
  );

  return (
    <div className="border-border overflow-hidden rounded-xl border">
      <div className="max-h-[calc(100dvh-10rem)] overflow-auto overscroll-x-contain">
        <div className="sticky top-0 z-20 flex border-b bg-[color-mix(in_srgb,var(--background)_92%,transparent)] backdrop-blur-sm">
          <div
            // eslint-disable-next-line silo/no-physical-direction -- the guide is a time axis, which runs left to right in every language (as Silo's media timeline)
            className="border-border text-muted-foreground sticky left-0 z-30 flex w-28 shrink-0 items-end border-r px-2.5 py-2.5 text-[0.625rem] font-semibold tracking-[0.18em] uppercase sm:w-44 sm:px-3 md:w-[220px]"
          >
            {bt("bloem.liveTv.guide.channelColumn")}
          </div>
          <div className="relative" style={{ width: gridWidth, minWidth: gridWidth }}>
            {ticks.map((tick) => (
              <div
                key={tick}
                // eslint-disable-next-line silo/no-physical-direction -- the guide is a time axis, which runs left to right in every language (as Silo's media timeline)
                className="border-border text-muted-foreground absolute top-0 bottom-0 border-l px-2.5 py-2.5 text-xs"
                style={{ left: (tick - window.startMs) * window.pxPerMs }}
              >
                {formatGuideTime(new Date(tick).toISOString())}
              </div>
            ))}
            <div className="h-10" />
          </div>
        </div>

        {channels.map((channel) => {
          const laid = layoutProgramsForChannel(visiblePrograms, channel.id, window, now);
          const selected = selectedChannelId === channel.id;
          return (
            <div
              key={channel.id}
              className={cn(
                "border-border flex border-b last:border-b-0",
                selected && "bg-muted/40",
              )}
            >
              <button
                type="button"
                onClick={() => onSelectChannel(channel.id)}
                // eslint-disable-next-line silo/no-physical-direction -- the guide is a time axis, which runs left to right in every language (as Silo's media timeline)
                className="border-border hover:bg-muted/60 sticky left-0 z-10 flex h-28 w-28 shrink-0 flex-col justify-center gap-1 border-r bg-[color-mix(in_srgb,var(--background)_96%,transparent)] px-2.5 text-left sm:h-[88px] sm:w-44 sm:px-3.5 md:w-[220px]"
              >
                <span className="flex items-center gap-1.5 text-xs font-medium sm:gap-2 sm:text-sm">
                  <span className="text-muted-foreground shrink-0 tabular-nums">
                    {channelDisplayNumber(channel)}
                  </span>
                  <span className="truncate">{channel.callsign || channel.name}</span>
                </span>
                <span className="text-muted-foreground truncate text-xs">
                  {laid.find((p) => p.isNow)?.title ?? bt("bloem.liveTv.noGuideData")}
                </span>
              </button>
              <div
                className="relative h-28 sm:h-[88px]"
                style={{ width: gridWidth, minWidth: gridWidth }}
              >
                <div
                  className="bg-primary/70 absolute top-1.5 bottom-1.5 z-10 w-px"
                  style={{ left: nowOffset }}
                  aria-hidden
                />
                {laid.map((program) => {
                  const sourceProgram = programById.get(program.id);
                  return (
                    <div
                      key={program.id}
                      className={cn(
                        "border-border absolute top-1.5 bottom-1.5 overflow-clip rounded-md border px-2 py-1.5 sm:top-2 sm:bottom-2 sm:px-2.5",
                        program.isNow
                          ? "bg-primary/15 border-primary/40"
                          : "bg-muted/50 hover:bg-muted",
                      )}
                      style={{ left: program.leftPx, width: program.widthPx }}
                      title={bt("bloem.liveTv.guide.programTooltip", {
                        title: program.title,
                        start: formatGuideTime(program.start),
                        stop: formatGuideTime(program.stop),
                      })}
                    >
                      <div
                        // eslint-disable-next-line silo/no-physical-direction -- sticky offset tracks the physical left-to-right guide time axis
                        className="sticky left-28 flex h-full w-fit max-w-[min(100%,calc(100vw-9.5rem))] flex-col justify-between gap-1 sm:left-44 sm:max-w-[min(100%,30rem)] sm:flex-row sm:items-center sm:gap-2 md:left-[220px]"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <p className="truncate text-xs font-medium sm:text-sm">
                              {program.title}
                            </p>
                            {sourceProgram?.is_live ? (
                              <Badge
                                variant="destructive"
                                className="h-4 shrink-0 px-1.5 text-[0.6875rem]"
                              >
                                {bt("bloem.liveTv.guide.badgeLive")}
                              </Badge>
                            ) : null}
                            {sourceProgram?.is_new ? (
                              <Badge
                                variant="secondary"
                                className="h-4 shrink-0 px-1.5 text-[0.6875rem]"
                              >
                                {bt("bloem.liveTv.guide.badgeNew")}
                              </Badge>
                            ) : null}
                          </div>
                          <p className="text-muted-foreground truncate text-[0.6875rem]">
                            {bt("bloem.liveTv.timeRange", {
                              start: formatGuideTime(program.start),
                              stop: formatGuideTime(program.stop),
                            })}
                          </p>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                          {program.isNow ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="secondary"
                              className="min-h-11 min-w-11 px-2.5 sm:h-8 sm:min-h-8 sm:min-w-0"
                              disabled={startingChannelId === channel.id}
                              aria-label={bt("bloem.liveTv.guide.watchChannel", {
                                channel: channel.callsign || channel.name,
                              })}
                              onClick={(e) => {
                                e.stopPropagation();
                                onSelectChannel(channel.id);
                                onWatch(channel.id);
                              }}
                            >
                              <Play />
                            </Button>
                          ) : null}
                          {sourceProgram?.series_id && onRecordSeries && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="min-h-11 px-2.5 sm:h-8 sm:min-h-8 sm:px-2"
                              aria-label={bt("bloem.liveTv.guide.recordSeriesLabel", {
                                title: program.title,
                              })}
                              onClick={() => {
                                onRecordSeries(sourceProgram);
                              }}
                            >
                              {bt("bloem.liveTv.guide.series")}
                            </Button>
                          )}
                          {program.canRecord ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              className="min-h-11 min-w-11 px-2.5 sm:h-8 sm:min-h-8 sm:min-w-0"
                              disabled={recordDisabled}
                              onClick={(e) => {
                                e.stopPropagation();
                                onRecord(program.id);
                              }}
                              aria-label={bt("bloem.liveTv.guide.recordProgramLabel", {
                                title: program.title,
                              })}
                            >
                              <Circle />
                            </Button>
                          ) : null}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
