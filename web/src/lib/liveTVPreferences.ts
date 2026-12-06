const FAVORITES_PREFIX = "bloem.livetv.favorites.";
const RECENT_PREFIX = "bloem.livetv.recent.";
const MAX_RECENT_CHANNELS = 6;

function safeReadIds(key: string): string[] {
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is string => typeof item === "string" && item.length > 0);
  } catch {
    return [];
  }
}

function safeWriteIds(key: string, ids: string[]): void {
  try {
    window.localStorage.setItem(key, JSON.stringify(ids));
  } catch {
    // Ignore storage quota or private browsing errors.
  }
}

function scopeKey(prefix: string, profileId?: string | null): string {
  return `${prefix}${profileId || "default"}`;
}

export function readFavoriteChannels(profileId?: string | null): string[] {
  return safeReadIds(scopeKey(FAVORITES_PREFIX, profileId));
}

export function toggleFavoriteChannel(
  profileId: string | null | undefined,
  channelId: string,
): string[] {
  const current = readFavoriteChannels(profileId);
  const next = current.includes(channelId)
    ? current.filter((id) => id !== channelId)
    : [channelId, ...current];
  safeWriteIds(scopeKey(FAVORITES_PREFIX, profileId), next);
  return next;
}

export function readRecentChannels(profileId?: string | null): string[] {
  return safeReadIds(scopeKey(RECENT_PREFIX, profileId));
}

export function recordRecentChannel(
  profileId: string | null | undefined,
  channelId: string,
): string[] {
  if (!channelId) return readRecentChannels(profileId);
  const current = readRecentChannels(profileId).filter((id) => id !== channelId);
  const next = [channelId, ...current].slice(0, MAX_RECENT_CHANNELS);
  safeWriteIds(scopeKey(RECENT_PREFIX, profileId), next);
  return next;
}
