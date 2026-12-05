import { expect, it } from "vitest";
import { supportsSource, type LocationCapabilities, type StorageSource } from "./types";
const source = { plugin_id: "bloem.storage.s3", enabled: true, configured: true } as StorageSource;
const caps = {
  supported_source_media: [{ source_kind: "s3", media_kinds: ["movies", "ebooks", "audiobooks"] }],
  native_audio_libraries: false,
  native_audio_playback: false,
} as LocationCapabilities;
it("offers advertised movie and ebook sources, including singular aliases", () => {
  expect(supportsSource(caps, source, "movies")).toBe(true);
  expect(supportsSource(caps, source, "ebook")).toBe(true);
  expect(supportsSource(caps, source, "series")).toBe(false);
});
it("offers audio only after both actual readiness flags are enabled", () => {
  expect(supportsSource(caps, source, "audiobooks")).toBe(false);
  expect(supportsSource({ ...caps, native_audio_libraries: true }, source, "audiobooks")).toBe(
    false,
  );
  expect(
    supportsSource(
      { ...caps, native_audio_libraries: true, native_audio_playback: true },
      source,
      "audiobooks",
    ),
  ).toBe(true);
});
it("does not assume an unknown plugin kind or offer disabled sources", () => {
  expect(supportsSource(caps, { ...source, plugin_id: "other" }, "movies")).toBe(false);
  expect(supportsSource(caps, { ...source, enabled: false }, "movies")).toBe(false);
});
it("offers a Bookwarehouse source only to libraries of its own feed", () => {
  const ready = {
    supported_source_media: [
      { source_kind: "bookwarehouse", media_kinds: ["ebooks", "audiobooks", "manga"] },
    ],
    native_audio_libraries: true,
    native_audio_playback: true,
  } as LocationCapabilities;
  const ebooks = { ...source, plugin_id: "bloem.storage.bookwarehouse", root_entry_id: "root" };
  const audio = { ...ebooks, root_entry_id: "audio-root" };
  expect(supportsSource(ready, ebooks, "ebooks")).toBe(true);
  expect(supportsSource(ready, ebooks, "audiobooks")).toBe(false);
  expect(supportsSource(ready, audio, "audiobooks")).toBe(true);
  expect(supportsSource(ready, audio, "ebooks")).toBe(false);
  // Manga and comics feeds both fill manga libraries, and only those.
  for (const root of ["manga-root", "comics-root"]) {
    const feed = { ...ebooks, root_entry_id: root };
    expect(supportsSource(ready, feed, "manga")).toBe(true);
    expect(supportsSource(ready, feed, "ebooks")).toBe(false);
  }
  expect(supportsSource(ready, ebooks, "manga")).toBe(false);
});
it("offers an Infinidysk source to advertised movie and series libraries only", () => {
  const ready = {
    supported_source_media: [{ source_kind: "infinidysk", media_kinds: ["movies", "series"] }],
    native_audio_libraries: true,
    native_audio_playback: true,
  } as LocationCapabilities;
  const inf = { ...source, plugin_id: "bloem.storage.infinidysk", root_entry_id: "root" };
  expect(supportsSource(ready, inf, "movies")).toBe(true);
  expect(supportsSource(ready, inf, "series")).toBe(true);
  expect(supportsSource(ready, inf, "ebooks")).toBe(false);
  expect(supportsSource(ready, inf, "audiobooks")).toBe(false);
});
