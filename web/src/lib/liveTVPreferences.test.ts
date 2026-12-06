import { beforeEach, describe, expect, it } from "vitest";
import {
  readFavoriteChannels,
  readRecentChannels,
  recordRecentChannel,
  toggleFavoriteChannel,
} from "./liveTVPreferences";

describe("liveTVPreferences", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("toggles favorite channels per profile", () => {
    expect(readFavoriteChannels("p1")).toEqual([]);
    expect(toggleFavoriteChannel("p1", "ch-1")).toEqual(["ch-1"]);
    expect(toggleFavoriteChannel("p1", "ch-2")).toEqual(["ch-2", "ch-1"]);
    expect(readFavoriteChannels("p2")).toEqual([]);
    expect(toggleFavoriteChannel("p1", "ch-1")).toEqual(["ch-2"]);
  });

  it("records recent channels newest-first capped at 6", () => {
    for (let i = 1; i <= 8; i++) {
      recordRecentChannel("p1", `ch-${i}`);
    }
    expect(readRecentChannels("p1")).toEqual(["ch-8", "ch-7", "ch-6", "ch-5", "ch-4", "ch-3"]);
    recordRecentChannel("p1", "ch-5");
    expect(readRecentChannels("p1")).toEqual(["ch-5", "ch-8", "ch-7", "ch-6", "ch-4", "ch-3"]);
  });
});
