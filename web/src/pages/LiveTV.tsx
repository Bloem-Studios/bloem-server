import { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { AlertTriangle, Circle, Play, Radio, Search, Star, X } from "lucide-react";
import type { LiveTVChannel, LiveTVProgram, LiveTVRecording } from "@/api/bloemTypes";
import { useBloemT, type BloemMessageKey } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { LiveTVAccessGate } from "@/components/livetv/LiveTVAccessGate";
import { LiveTVGuideGrid, type GuideQuickFilter } from "@/components/livetv/LiveTVGuideGrid";
import { LiveTVSeriesRules } from "@/components/livetv/LiveTVSeriesRules";
import { ManualRecordingForm } from "@/components/livetv/ManualRecordingForm";
import { captureProfileRequestContext } from "@/api/client";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { numberText } from "@/i18n";
import {
  useCancelLiveTVRecording,
  useLiveTVChannels,
  useLiveTVGuide,
  useLiveTVGuideSearch,
  useLiveTVRecordings,
  useScheduleLiveTVRecording,
  type LiveTVScheduleRecordingResponse,
} from "@/hooks/queries/useLiveTV";
import {
  buildGuideWindow,
  channelDisplayNumber,
  channelLabel,
  formatGuideTime,
  pickNowNext,
  progressFraction,
} from "@/lib/liveTVGuide";
import {
  readFavoriteChannels,
  readRecentChannels,
  recordRecentChannel,
  toggleFavoriteChannel,
} from "@/lib/liveTVPreferences";
import { buildLiveWatchHref } from "@/lib/liveTVWatch";
import { cn } from "@/lib/utils";

const LIVETV_TABS = ["guide", "channels", "recordings", "series-rules"] as const;
type LiveTVTab = (typeof LIVETV_TABS)[number];

const GUIDE_SEARCH_DEBOUNCE_MS = 250;
const MAX_CATEGORY_PILLS = 12;
const MOVIE_GENRE_RE = /\b(movie|movies|film|films)\b/i;

const GUIDE_QUICK_FILTERS: Array<[GuideQuickFilter, BloemMessageKey]> = [
  ["all", "bloem.liveTv.guide.quickFilter.all"],
  ["now", "bloem.liveTv.guide.quickFilter.now"],
  ["new", "bloem.liveTv.guide.quickFilter.new"],
  ["live", "bloem.liveTv.guide.quickFilter.live"],
  ["movies", "bloem.liveTv.guide.quickFilter.movies"],
];

type LiveTVChannelWithGroups = LiveTVChannel & {
  group_title?: string | null;
  category?: string | null;
  categories?: string[] | null;
};

function extractChannelCategories(channel: LiveTVChannelWithGroups): string[] {
  const seen = new Set<string>();
  const add = (raw?: string | null) => {
    const trimmed = raw?.trim();
    if (trimmed) seen.add(trimmed);
  };
  add(channel.group_title);
  add(channel.category);
  if (Array.isArray(channel.categories)) {
    for (const item of channel.categories) add(item);
  }
  return [...seen];
}

function matchesGuideQuickFilter(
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

function normalizeTab(value: string | null): LiveTVTab {
  return LIVETV_TABS.includes(value as LiveTVTab) ? (value as LiveTVTab) : "guide";
}

export default function LiveTV() {
  return (
    <LiveTVAccessGate>
      <LiveTVContent />
    </LiveTVAccessGate>
  );
}

function LiveTVContent() {
  const bt = useBloemT();
  useDocumentTitle(bt("bloem.liveTv.title"));
  const profileId = captureProfileRequestContext()?.profileId ?? null;
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab = normalizeTab(searchParams.get("tab"));
  const channelFromUrl = searchParams.get("channel");
  const shouldAutoWatch = searchParams.get("watch") === "1";
  const channelsQuery = useLiveTVChannels();
  const channels = useMemo(
    () => (channelsQuery.data ?? []).filter((ch) => ch.enabled),
    [channelsQuery.data],
  );
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [channelFilter, setChannelFilter] = useState("");
  const [favoritesOnly, setFavoritesOnly] = useState(false);
  const [selectedCategory, setSelectedCategory] = useState<string | null>(null);
  const [guideQuickFilter, setGuideQuickFilter] = useState<GuideQuickFilter>("all");
  const [guideSearch, setGuideSearch] = useState("");
  const [debouncedGuideSearch, setDebouncedGuideSearch] = useState("");
  const [scheduleConflictWarning, setScheduleConflictWarning] = useState<string | null>(null);
  const [dismissedConflictWarning, setDismissedConflictWarning] = useState<string | null>(null);
  const [favoriteIds, setFavoriteIds] = useState<string[]>(() => readFavoriteChannels(profileId));
  const [recentIds, setRecentIds] = useState<string[]>(() => readRecentChannels(profileId));
  const [ruleProgram, setRuleProgram] = useState<LiveTVProgram | null>(null);
  const selected = channels.find((ch) => ch.id === selectedId) ?? channels[0] ?? null;

  useEffect(() => {
    const trimmed = guideSearch.trim();
    if (trimmed.length < 2) {
      setDebouncedGuideSearch("");
      return;
    }
    const timer = window.setTimeout(() => {
      setDebouncedGuideSearch(trimmed);
    }, GUIDE_SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [guideSearch]);

  useEffect(() => {
    setFavoriteIds(readFavoriteChannels(profileId));
    setRecentIds(readRecentChannels(profileId));
  }, [profileId]);

  useEffect(() => {
    if (channelFromUrl && channels.some((ch) => ch.id === channelFromUrl)) {
      setSelectedId(channelFromUrl);
      return;
    }
    if (!selectedId && channels[0]) {
      setSelectedId(channels[0].id);
    }
  }, [channels, selectedId, channelFromUrl]);

  // Legacy deep-link from older On now cards: send straight into the watch player.
  useEffect(() => {
    if (!shouldAutoWatch || !channelFromUrl) return;
    if (channels.length > 0 && !channels.some((ch) => ch.id === channelFromUrl)) return;
    void navigate(buildLiveWatchHref(channelFromUrl, "/livetv"), { replace: true });
  }, [shouldAutoWatch, channelFromUrl, channels, navigate]);

  // Refresh the guide window periodically so "now" stays accurate.
  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 60_000);
    return () => window.clearInterval(id);
  }, []);
  const now = useMemo(() => new Date(nowMs), [nowMs]);

  const guideWindow = useMemo(() => {
    const win = buildGuideWindow(new Date(nowMs));
    return {
      start: new Date(win.startMs).toISOString(),
      end: new Date(win.endMs).toISOString(),
    };
  }, [nowMs]);

  // Request the guide for all enabled channels without serializing every ID
  // into `?channels=`, which hits HTTP 414 URI Too Long on large IPTV lineups.
  const guide = useLiveTVGuide(
    {
      start: guideWindow.start,
      end: guideWindow.end,
    },
    channels.length > 0,
  );
  const programs = useMemo(() => guide.data?.programs ?? [], [guide.data?.programs]);
  const guideSearchActive = debouncedGuideSearch.trim().length >= 2;
  const guideSearchQuery = useLiveTVGuideSearch(debouncedGuideSearch, {
    enabled: activeTab === "guide" && guideSearchActive,
  });
  const recordings = useLiveTVRecordings();
  const scheduleRecording = useScheduleLiveTVRecording();
  const cancelRecording = useCancelLiveTVRecording();

  const channelById = useMemo(() => {
    const map = new Map<string, LiveTVChannel>();
    for (const ch of channels) map.set(ch.id, ch);
    return map;
  }, [channels]);

  const categoryOptions = useMemo(() => {
    const counts = new Map<string, number>();
    for (const ch of channels) {
      for (const cat of extractChannelCategories(ch as LiveTVChannelWithGroups)) {
        counts.set(cat, (counts.get(cat) ?? 0) + 1);
      }
    }
    return [...counts.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .slice(0, MAX_CATEGORY_PILLS)
      .map(([name, count]) => ({ name, count }));
  }, [channels]);

  const activeCategory = useMemo(() => {
    if (!selectedCategory) return null;
    return categoryOptions.some((option) => option.name === selectedCategory)
      ? selectedCategory
      : null;
  }, [categoryOptions, selectedCategory]);

  const favoriteSet = useMemo(() => new Set(favoriteIds), [favoriteIds]);

  const recentChannels = useMemo(
    () =>
      recentIds
        .map((id) => channels.find((ch) => ch.id === id))
        .filter((ch): ch is LiveTVChannel => Boolean(ch)),
    [recentIds, channels],
  );

  const matchingProgramByChannel = useMemo(() => {
    const q = channelFilter.trim().toLowerCase();
    const map = new Map<string, string>();
    if (!q) return map;
    for (const p of programs) {
      if (map.has(p.channel_id)) continue;
      if (
        p.title.toLowerCase().includes(q) ||
        (p.description?.toLowerCase().includes(q) ?? false)
      ) {
        map.set(p.channel_id, p.title);
      }
    }
    return map;
  }, [channelFilter, programs]);

  const filteredChannels = useMemo(() => {
    const q = channelFilter.trim().toLowerCase();
    let base = favoritesOnly ? channels.filter((ch) => favoriteSet.has(ch.id)) : channels;
    if (activeCategory) {
      base = base.filter((ch) =>
        extractChannelCategories(ch as LiveTVChannelWithGroups).includes(activeCategory),
      );
    }
    const matched = q
      ? base.filter((ch) => {
          const hay = `${channelDisplayNumber(ch)} ${ch.callsign} ${ch.name}`.toLowerCase();
          return hay.includes(q) || matchingProgramByChannel.has(ch.id);
        })
      : base;
    if (favoriteSet.size === 0) return matched;
    return [...matched].sort(
      (a, b) => Number(favoriteSet.has(b.id)) - Number(favoriteSet.has(a.id)),
    );
  }, [
    activeCategory,
    channelFilter,
    channels,
    favoritesOnly,
    favoriteSet,
    matchingProgramByChannel,
  ]);

  const guidePrograms = useMemo(() => {
    if (guideQuickFilter === "all") return programs;
    return programs.filter((program) => matchesGuideQuickFilter(program, guideQuickFilter, nowMs));
  }, [programs, guideQuickFilter, nowMs]);

  const guideChannels = useMemo(() => {
    if (guideQuickFilter === "all") return filteredChannels;
    const activeIds = new Set<string>();
    for (const program of guidePrograms) {
      const stopMs = Date.parse(program.stop);
      if (!Number.isNaN(stopMs) && stopMs > nowMs) {
        activeIds.add(program.channel_id);
      }
    }
    return filteredChannels.filter((ch) => activeIds.has(ch.id));
  }, [filteredChannels, guidePrograms, guideQuickFilter, nowMs]);

  const hasActiveChannelFilter = Boolean(
    channelFilter.trim() || favoritesOnly || activeCategory !== null,
  );

  const mutationConflictWarning =
    (
      scheduleRecording.data as LiveTVScheduleRecordingResponse | undefined
    )?.conflict_warning?.message?.trim() ?? null;
  const activeConflictWarning = useMemo(() => {
    const message = scheduleConflictWarning ?? mutationConflictWarning;
    if (!message || message === dismissedConflictWarning) return null;
    return message;
  }, [scheduleConflictWarning, mutationConflictWarning, dismissedConflictWarning]);

  const handleScheduleProgram = useCallback(
    (programId: string) => {
      setScheduleConflictWarning(null);
      setDismissedConflictWarning(null);
      scheduleRecording.mutate(
        { program_id: programId },
        {
          onSuccess: (created) => {
            const warning = created?.conflict_warning?.message?.trim();
            if (warning) setScheduleConflictWarning(warning);
          },
        },
      );
    },
    [scheduleRecording],
  );

  function onToggleFavorite(channelId: string) {
    setFavoriteIds(toggleFavoriteChannel(profileId, channelId));
  }

  function setTab(tab: string) {
    const next = normalizeTab(tab);
    const params = new URLSearchParams(searchParams);
    if (next === "guide") params.delete("tab");
    else params.set("tab", next);
    setSearchParams(params, { replace: true });
  }

  function onWatch(channelId?: string) {
    const targetId = channelId ?? selected?.id;
    if (!targetId) return;
    setRecentIds(recordRecentChannel(profileId, targetId));
    void navigate(buildLiveWatchHref(targetId, "/livetv"));
  }

  const scheduled = (recordings.data ?? []).filter((r) =>
    ["scheduled", "recording"].includes(r.status),
  );
  const history = (recordings.data ?? []).filter(
    (r) => !["scheduled", "recording"].includes(r.status),
  );

  return (
    <div className="mx-auto flex w-full max-w-[100rem] flex-col gap-6 py-2 sm:py-6">
      <header className="space-y-1">
        <div className="flex flex-wrap items-center gap-3">
          <Radio className="text-primary h-7 w-7" aria-hidden />
          <h1 className="text-3xl font-semibold tracking-tight sm:text-4xl">
            {bt("bloem.liveTv.title")}
          </h1>
          <Badge variant="secondary">
            {bt("bloem.liveTv.page.channelCount", { count: channels.length })}
          </Badge>
        </div>
        <p className="text-muted-foreground max-w-2xl text-sm leading-6">
          {bt("bloem.liveTv.page.intro")}
        </p>
      </header>

      {channelsQuery.isLoading && (
        <p className="text-muted-foreground text-sm">{bt("bloem.liveTv.page.loadingChannels")}</p>
      )}
      {channelsQuery.isError ? (
        <div role="alert" className="space-y-2">
          <p className="text-destructive text-sm">{channelsQuery.error.message}</p>
          <Button variant="outline" onClick={() => void channelsQuery.refetch()}>
            {bt("bloem.liveTv.page.reloadChannels")}
          </Button>
        </div>
      ) : !channelsQuery.isLoading && channels.length === 0 ? (
        <p className="text-muted-foreground text-sm">{bt("bloem.liveTv.page.noChannels")}</p>
      ) : null}
      {scheduleRecording.needsReload && (
        <div role="alert" className="space-y-2">
          <p>{bt("bloem.liveTv.page.recordingChangeUnconfirmed")}</p>
          <Button
            variant="outline"
            disabled={scheduleRecording.isPending}
            onClick={() =>
              void scheduleRecording.reloadRecordings().then(
                () => setTab("recordings"),
                () => {},
              )
            }
          >
            {scheduleRecording.isPending
              ? bt("bloem.liveTv.reloadingRecordings")
              : bt("bloem.liveTv.reloadRecordings")}
          </Button>
        </div>
      )}
      {activeConflictWarning ? (
        <div
          role="status"
          className="flex items-start justify-between gap-3 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-sm text-amber-950 dark:text-amber-100"
        >
          <div className="flex items-start gap-2.5">
            <AlertTriangle
              className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
              aria-hidden
            />
            <div className="space-y-0.5">
              <p className="font-medium">{bt("bloem.liveTv.page.conflictWarningTitle")}</p>
              <p className="text-xs opacity-90">{activeConflictWarning}</p>
            </div>
          </div>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="min-h-11 min-w-11 shrink-0 sm:h-8 sm:min-h-8 sm:w-8 sm:min-w-8"
            aria-label={bt("bloem.liveTv.page.dismissConflictWarning")}
            onClick={() => {
              setDismissedConflictWarning(activeConflictWarning);
              setScheduleConflictWarning(null);
            }}
          >
            <X className="h-4 w-4" aria-hidden />
          </Button>
        </div>
      ) : null}
      {recentChannels.length > 0 && (
        <section aria-label={bt("bloem.liveTv.page.recentlyWatched")} className="space-y-2">
          <h2 className="text-muted-foreground text-xs font-semibold tracking-wide uppercase">
            {bt("bloem.liveTv.page.recentlyWatched")}
          </h2>
          <div className="flex flex-wrap gap-2">
            {recentChannels.map((ch) => (
              <Button
                key={ch.id}
                type="button"
                size="sm"
                variant="outline"
                onClick={() => onWatch(ch.id)}
              >
                <Play className="h-3.5 w-3.5" aria-hidden />
                <span className="text-muted-foreground tabular-nums">
                  {channelDisplayNumber(ch)}
                </span>
                <span>{ch.callsign || ch.name}</span>
              </Button>
            ))}
          </div>
        </section>
      )}
      <Tabs value={activeTab} onValueChange={setTab} className="gap-5">
        <TabsList
          variant="line"
          className="border-border w-full max-w-full justify-start overflow-x-auto overflow-y-hidden border-b pb-1.5"
        >
          <TabsTrigger value="guide" className="min-h-11 shrink-0 sm:min-h-9">
            {bt("bloem.liveTv.page.tabGuide")}
          </TabsTrigger>
          <TabsTrigger value="channels" className="min-h-11 shrink-0 sm:min-h-9">
            {bt("bloem.liveTv.page.tabChannels")}
          </TabsTrigger>
          <TabsTrigger value="recordings" className="min-h-11 shrink-0 sm:min-h-9">
            {bt("bloem.liveTv.page.tabRecordings")}
            {scheduled.length > 0 ? (
              <Badge variant="secondary" className="ms-1.5">
                {numberText(scheduled.length)}
              </Badge>
            ) : null}
          </TabsTrigger>
          <TabsTrigger value="series-rules" className="min-h-11 shrink-0 sm:min-h-9">
            {bt("bloem.liveTv.page.tabRules")}
          </TabsTrigger>
        </TabsList>

        <TabsContent value="guide" className="space-y-4">
          {channels.length > 0 && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-3">
                <div className="relative flex w-full items-center sm:max-w-sm">
                  <Search
                    className="text-muted-foreground pointer-events-none absolute start-3 h-4 w-4"
                    aria-hidden
                  />
                  <Input
                    type="search"
                    value={guideSearch}
                    onChange={(e) => setGuideSearch(e.target.value)}
                    aria-label={bt("bloem.liveTv.guide.searchLabel")}
                    placeholder={bt("bloem.liveTv.guide.searchPlaceholder")}
                    className="h-11 ps-9 text-base sm:h-9 md:text-sm"
                  />
                </div>
                {guideSearch.trim() ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="min-h-11 sm:min-h-8"
                    onClick={() => {
                      setGuideSearch("");
                      setDebouncedGuideSearch("");
                    }}
                  >
                    <X className="h-3.5 w-3.5" aria-hidden />
                    {bt("bloem.liveTv.guide.searchClear")}
                  </Button>
                ) : null}
                <Input
                  value={channelFilter}
                  onChange={(e) => setChannelFilter(e.target.value)}
                  placeholder={bt("bloem.liveTv.page.filterChannelsOrPrograms")}
                  className="h-11 w-full text-base sm:h-9 sm:max-w-xs md:text-sm"
                />
                <Button
                  type="button"
                  size="sm"
                  variant={favoritesOnly ? "default" : "outline"}
                  aria-pressed={favoritesOnly}
                  className="min-h-11 sm:min-h-8"
                  onClick={() => setFavoritesOnly((prev) => !prev)}
                >
                  <Star
                    className={cn("h-3.5 w-3.5", favoritesOnly && "fill-current")}
                    aria-hidden
                  />
                  {bt("bloem.liveTv.page.favoritesOnly")}
                </Button>
                {hasActiveChannelFilter && (
                  <p className="text-muted-foreground text-xs">
                    {bt("bloem.liveTv.page.filterCount", {
                      shown: filteredChannels.length,
                      total: channels.length,
                    })}
                  </p>
                )}
              </div>
              <div
                role="group"
                aria-label={bt("bloem.liveTv.guide.quickFilter.label")}
                className="flex flex-nowrap gap-1.5 overflow-x-auto pb-1 sm:flex-wrap"
              >
                {GUIDE_QUICK_FILTERS.map(([kind, labelKey]) => (
                  <Button
                    key={kind}
                    type="button"
                    size="sm"
                    variant={guideQuickFilter === kind ? "default" : "outline"}
                    aria-pressed={guideQuickFilter === kind}
                    className="min-h-11 shrink-0 sm:min-h-8"
                    onClick={() => setGuideQuickFilter(kind)}
                  >
                    {bt(labelKey)}
                  </Button>
                ))}
              </div>
              {categoryOptions.length > 0 ? (
                <CategoryFilterPills
                  totalChannels={channels.length}
                  categories={categoryOptions}
                  selected={activeCategory}
                  onSelect={setSelectedCategory}
                />
              ) : null}
            </div>
          )}
          {guideSearchActive ? (
            <section
              aria-label={bt("bloem.liveTv.guide.searchResultsLabel")}
              className="border-border bg-card space-y-3 rounded-xl border p-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-medium">
                  {guideSearchQuery.isLoading
                    ? bt("bloem.liveTv.guide.searchLoading")
                    : bt("bloem.liveTv.guide.searchCount", {
                        count: guideSearchQuery.data?.programs.length ?? 0,
                        query: guideSearchQuery.data?.query || debouncedGuideSearch,
                      })}
                </h2>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setGuideSearch("");
                    setDebouncedGuideSearch("");
                  }}
                >
                  <X className="h-3.5 w-3.5" aria-hidden />
                  {bt("bloem.liveTv.guide.searchClear")}
                </Button>
              </div>
              {guideSearchQuery.isError ? (
                <p role="alert" className="text-destructive text-sm">
                  {bt("bloem.liveTv.guide.searchError")}
                </p>
              ) : guideSearchQuery.isLoading ? null : (guideSearchQuery.data?.programs.length ??
                  0) === 0 ? (
                <p className="text-muted-foreground text-sm">
                  {bt("bloem.liveTv.guide.searchEmpty", {
                    query: guideSearchQuery.data?.query || debouncedGuideSearch,
                  })}
                </p>
              ) : (
                <ul className="divide-border divide-y border-t">
                  {(guideSearchQuery.data?.programs ?? []).map((program) => {
                    const channel = channelById.get(program.channel_id);
                    const startMs = Date.parse(program.start);
                    const stopMs = Date.parse(program.stop);
                    const isAiringNow =
                      !Number.isNaN(startMs) &&
                      !Number.isNaN(stopMs) &&
                      startMs <= nowMs &&
                      stopMs > nowMs;
                    const canRecord = !Number.isNaN(stopMs) && stopMs > nowMs;
                    return (
                      <li
                        key={program.id}
                        className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between"
                      >
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="truncate text-sm font-medium">{program.title}</span>
                            {program.is_live ? (
                              <Badge variant="destructive" className="h-5 px-1.5 text-[0.6875rem]">
                                {bt("bloem.liveTv.guide.badgeLive")}
                              </Badge>
                            ) : null}
                            {program.is_new ? (
                              <Badge variant="secondary" className="h-5 px-1.5 text-[0.6875rem]">
                                {bt("bloem.liveTv.guide.badgeNew")}
                              </Badge>
                            ) : null}
                          </div>
                          {program.subtitle ? (
                            <p className="text-muted-foreground truncate text-xs">
                              {program.subtitle}
                            </p>
                          ) : null}
                          <p className="text-muted-foreground text-xs">
                            {bt("bloem.liveTv.guide.searchChannelTime", {
                              channel: channel ? channelLabel(channel) : program.channel_id,
                              start: formatGuideTime(program.start),
                              stop: formatGuideTime(program.stop),
                            })}
                          </p>
                        </div>
                        <div className="flex shrink-0 flex-wrap gap-2">
                          {isAiringNow ? (
                            <Button
                              type="button"
                              size="sm"
                              onClick={() => onWatch(program.channel_id)}
                            >
                              <Play className="h-3.5 w-3.5" aria-hidden />
                              {bt("bloem.liveTv.page.watch")}
                            </Button>
                          ) : null}
                          {canRecord ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={scheduleRecording.isBlocked}
                              onClick={() => handleScheduleProgram(program.id)}
                            >
                              <Circle className="h-3.5 w-3.5" aria-hidden />
                              {bt("bloem.liveTv.guide.record")}
                            </Button>
                          ) : null}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          ) : null}
          {guide.isLoading ? (
            <p className="text-muted-foreground text-sm">{bt("bloem.liveTv.page.loadingGuide")}</p>
          ) : hasActiveChannelFilter && filteredChannels.length === 0 ? (
            <p className="text-muted-foreground py-6 text-sm">
              {bt("bloem.liveTv.page.noFilterMatches")}
            </p>
          ) : guideQuickFilter !== "all" && guideChannels.length === 0 ? (
            <p className="text-muted-foreground py-6 text-sm">
              {bt("bloem.liveTv.guide.quickFilter.noMatches")}
            </p>
          ) : (
            <LiveTVGuideGrid
              channels={guideChannels}
              programs={guidePrograms}
              selectedChannelId={selected?.id ?? null}
              now={now}
              quickFilter={guideQuickFilter}
              onSelectChannel={setSelectedId}
              onWatch={(id) => onWatch(id)}
              onRecord={handleScheduleProgram}
              onRecordSeries={(program) => {
                setRuleProgram(program);
                setTab("series-rules");
              }}
              recordDisabled={scheduleRecording.isBlocked}
              startingChannelId={null}
            />
          )}
        </TabsContent>

        <TabsContent value="channels" className="space-y-4">
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-3">
              <Input
                value={channelFilter}
                onChange={(e) => setChannelFilter(e.target.value)}
                placeholder={bt("bloem.liveTv.page.filterChannelsOrPrograms")}
                className="h-11 w-full text-base sm:h-9 sm:max-w-xs md:text-sm"
              />
              <Button
                type="button"
                size="sm"
                variant={favoritesOnly ? "default" : "outline"}
                aria-pressed={favoritesOnly}
                className="min-h-11 sm:min-h-8"
                onClick={() => setFavoritesOnly((prev) => !prev)}
              >
                <Star className={cn("h-3.5 w-3.5", favoritesOnly && "fill-current")} aria-hidden />
                {bt("bloem.liveTv.page.favoritesOnly")}
              </Button>
              <p className="text-muted-foreground text-xs">
                {bt("bloem.liveTv.page.filterCount", {
                  shown: filteredChannels.length,
                  total: channels.length,
                })}
              </p>
            </div>
            {categoryOptions.length > 0 ? (
              <CategoryFilterPills
                totalChannels={channels.length}
                categories={categoryOptions}
                selected={activeCategory}
                onSelect={setSelectedCategory}
              />
            ) : null}
          </div>
          <ul className="divide-border divide-y border-y">
            {filteredChannels.map((channel) => (
              <ChannelListRow
                key={channel.id}
                channel={channel}
                programs={programs}
                now={now}
                active={selected?.id === channel.id}
                favorite={favoriteSet.has(channel.id)}
                matchedProgramTitle={matchingProgramByChannel.get(channel.id)}
                recordBusy={scheduleRecording.isBlocked}
                onSelect={() => setSelectedId(channel.id)}
                onToggleFavorite={() => onToggleFavorite(channel.id)}
                onWatch={() => onWatch(channel.id)}
                onRecordNow={handleScheduleProgram}
                onRecordNext={handleScheduleProgram}
              />
            ))}
            {filteredChannels.length === 0 ? (
              <li className="text-muted-foreground py-6 text-sm">
                {bt("bloem.liveTv.page.noFilterMatches")}
              </li>
            ) : null}
          </ul>
        </TabsContent>

        <TabsContent value="recordings" className="space-y-8">
          <ManualRecordingForm channels={channels} />
          {recordings.isError && !scheduleRecording.needsReload && (
            <div role="alert">
              <p className="text-destructive">{recordings.error.message}</p>
              <Button
                variant="outline"
                disabled={scheduleRecording.isPending}
                onClick={() => void scheduleRecording.reloadRecordings().catch(() => {})}
              >
                {bt("bloem.liveTv.reloadRecordings")}
              </Button>
            </div>
          )}
          <RecordingsSection
            title={bt("bloem.liveTv.page.scheduledTitle")}
            empty={bt("bloem.liveTv.page.scheduledEmpty")}
            recordings={scheduled}
            loading={recordings.isLoading}
            channels={channels}
            cancelRecording={cancelRecording}
          />
          <RecordingsSection
            title={bt("bloem.liveTv.page.historyTitle")}
            empty={bt("bloem.liveTv.page.historyEmpty")}
            recordings={history}
            loading={false}
            channels={channels}
            cancelRecording={cancelRecording}
          />
        </TabsContent>
        <TabsContent value="series-rules">
          <LiveTVSeriesRules
            channels={channels}
            programs={programs}
            selectedProgram={ruleProgram}
          />
        </TabsContent>
      </Tabs>
    </div>
  );
}

function CategoryFilterPills({
  totalChannels,
  categories,
  selected,
  onSelect,
}: {
  totalChannels: number;
  categories: Array<{ name: string; count: number }>;
  selected: string | null;
  onSelect: (category: string | null) => void;
}) {
  const bt = useBloemT();
  return (
    <div
      role="group"
      aria-label={bt("bloem.liveTv.page.categoryFilterLabel")}
      className="flex flex-nowrap gap-1.5 overflow-x-auto pb-1 sm:flex-wrap"
    >
      <Button
        type="button"
        size="sm"
        variant={selected === null ? "default" : "outline"}
        aria-pressed={selected === null}
        className="min-h-11 shrink-0 sm:min-h-8"
        onClick={() => onSelect(null)}
      >
        {bt("bloem.liveTv.page.categoryAll", { count: totalChannels })}
      </Button>
      {categories.map((option) => (
        <Button
          key={option.name}
          type="button"
          size="sm"
          variant={selected === option.name ? "default" : "outline"}
          aria-pressed={selected === option.name}
          className="min-h-11 shrink-0 sm:min-h-8"
          onClick={() => onSelect(option.name)}
        >
          {bt("bloem.liveTv.page.categoryOption", {
            category: option.name,
            count: option.count,
          })}
        </Button>
      ))}
    </div>
  );
}

function ChannelListRow({
  channel,
  programs,
  now,
  active,
  favorite,
  matchedProgramTitle,
  recordBusy,
  onSelect,
  onToggleFavorite,
  onWatch,
  onRecordNow,
  onRecordNext,
}: {
  channel: LiveTVChannel;
  programs: Array<{
    id: string;
    channel_id: string;
    title: string;
    start: string;
    stop: string;
  }>;
  now: Date;
  active: boolean;
  favorite: boolean;
  matchedProgramTitle?: string;
  recordBusy: boolean;
  onSelect: () => void;
  onToggleFavorite: () => void;
  onWatch: () => void;
  onRecordNow: (programId: string) => void;
  onRecordNext: (programId: string) => void;
}) {
  const bt = useBloemT();
  const slot = pickNowNext(programs, channel.id, now);
  const progress = slot.now ? progressFraction(slot.now.start, slot.now.stop, now) : 0;
  const nowTitle = slot.now?.title ?? bt("bloem.liveTv.noGuideData");

  return (
    <li>
      <div
        className={cn(
          "flex flex-col gap-3 py-3 sm:flex-row sm:items-center sm:justify-between",
          active && "bg-muted/40 -mx-2 rounded-lg px-2",
        )}
      >
        <button type="button" onClick={onSelect} className="min-w-0 flex-1 text-start">
          <div className="flex items-center gap-3">
            {channel.logo_url ? (
              <img
                src={channel.logo_url}
                alt=""
                className="bg-muted h-10 w-10 shrink-0 rounded object-contain"
              />
            ) : (
              <div className="bg-muted text-muted-foreground flex h-10 w-10 shrink-0 items-center justify-center rounded text-xs font-semibold">
                {channelDisplayNumber(channel)}
              </div>
            )}
            <div className="min-w-0 flex-1">
              <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                <span className="text-muted-foreground tabular-nums">
                  {channelDisplayNumber(channel)}
                </span>
                <span className="truncate">{channel.callsign || channel.name}</span>
                {channel.hd ? <Badge variant="outline">{bt("bloem.liveTv.page.hd")}</Badge> : null}
              </p>
              <p className="text-muted-foreground truncate text-xs">
                {slot.next
                  ? bt("bloem.liveTv.page.nowAndNext", { now: nowTitle, next: slot.next.title })
                  : nowTitle}
              </p>
              {matchedProgramTitle ? (
                <p className="text-primary truncate text-xs font-medium">
                  {bt("bloem.liveTv.page.matchingProgram", { title: matchedProgramTitle })}
                </p>
              ) : null}
              {slot.now ? (
                <div className="bg-muted mt-1.5 h-1 w-full max-w-xs overflow-hidden rounded-full">
                  <div className="bg-primary h-full" style={{ width: `${progress * 100}%` }} />
                </div>
              ) : null}
            </div>
          </div>
        </button>
        <div className="flex flex-wrap gap-2 sm:shrink-0">
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="min-h-11 min-w-11 sm:h-8 sm:min-h-8 sm:w-8 sm:min-w-8"
            aria-label={bt(
              favorite ? "bloem.liveTv.page.unpinFavorite" : "bloem.liveTv.page.pinFavorite",
              { channel: channelLabel(channel) },
            )}
            aria-pressed={favorite}
            onClick={onToggleFavorite}
          >
            <Star
              className={cn(
                "h-4 w-4",
                favorite ? "fill-amber-400 text-amber-400" : "text-muted-foreground",
              )}
              aria-hidden
            />
          </Button>
          <Button type="button" size="sm" className="min-h-11 sm:min-h-8" onClick={onWatch}>
            <Play />
            {bt("bloem.liveTv.page.watch")}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="min-h-11 sm:min-h-8"
            disabled={!slot.now || recordBusy}
            onClick={() => slot.now && onRecordNow(slot.now.id)}
          >
            <Circle />
            {bt("bloem.liveTv.page.recordNow")}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="min-h-11 sm:min-h-8"
            disabled={!slot.next || recordBusy}
            onClick={() => slot.next && onRecordNext(slot.next.id)}
          >
            <Circle />
            {bt("bloem.liveTv.page.recordNext")}
          </Button>
        </div>
      </div>
    </li>
  );
}

function RecordingsSection({
  title,
  empty,
  recordings,
  loading,
  channels,
  cancelRecording,
}: {
  title: string;
  empty: string;
  recordings: LiveTVRecording[];
  loading: boolean;
  channels: LiveTVChannel[];
  cancelRecording: ReturnType<typeof useCancelLiveTVRecording>;
}) {
  const bt = useBloemT();
  const channelById = useMemo(() => {
    const map = new Map<string, LiveTVChannel>();
    for (const ch of channels) map.set(ch.id, ch);
    return map;
  }, [channels]);

  return (
    <div className="space-y-3">
      <h2 className="text-lg font-medium">{title}</h2>
      {loading ? (
        <p className="text-muted-foreground text-sm">{bt("bloem.liveTv.page.loadingRecordings")}</p>
      ) : recordings.length === 0 ? (
        <p className="text-muted-foreground text-sm">{empty}</p>
      ) : (
        <ul className="divide-border divide-y border-y">
          {recordings.map((rec) => {
            const channel = channelById.get(rec.channel_id);
            return (
              <li key={rec.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">
                      {rec.title || bt("bloem.liveTv.page.untitled")}
                    </span>
                    <Badge variant="secondary">
                      {bt("bloem.liveTv.page.recordingStatus", { status: rec.status })}
                    </Badge>
                  </div>
                  <p className="text-muted-foreground text-xs">
                    {bt("bloem.liveTv.page.recordingDetails", {
                      channel: channel ? channelLabel(channel) : rec.channel_id,
                      start: formatGuideTime(rec.start),
                      stop: formatGuideTime(rec.stop),
                    })}
                  </p>
                  {rec.last_error ? (
                    <p className="text-destructive mt-1 text-xs">{rec.last_error}</p>
                  ) : null}
                  {rec.library_item_id ? (
                    <Button variant="link" size="sm" asChild className="mt-1 h-auto px-0">
                      <Link to={`/item/${encodeURIComponent(rec.library_item_id)}`}>
                        {bt("bloem.liveTv.page.openRecording")}
                      </Link>
                    </Button>
                  ) : rec.status === "completed" ? (
                    <p className="text-muted-foreground mt-1 text-xs">
                      {bt("bloem.liveTv.page.notInLibrary")}
                    </p>
                  ) : null}
                </div>
                {rec.status === "scheduled" ? (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={cancelRecording.isBlocked}
                    onClick={() => cancelRecording.mutate(rec.id)}
                  >
                    <X />
                    {bt("bloem.liveTv.page.cancelRecording")}
                  </Button>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
