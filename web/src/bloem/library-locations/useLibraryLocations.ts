import { QueryClientContext } from "@tanstack/react-query";
import { adminKeys } from "@/hooks/queries/keys";
import { adminV2QueryKey } from "@/api/adminV2Client";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { AdminV2ClientError, captureAdminRequestContext } from "@/api/adminV2Client";
import type { CreateLibraryRequest, Library } from "@/api/types";
import { bloemT } from "@/bloem/i18n";
import { useOptionalAdminContext } from "@/contexts/AdminContextProvider";
import { locationApi } from "./api";
import {
  supportsSource,
  type LocationCapabilities,
  type MixedLibraryLocations,
  type RootSelection,
  type StorageSource,
} from "./types";
// Only match retained GET references by labels when the match is unambiguous.
// New drafts keep their opaque selection references as identity.
function identity(root: RootSelection) {
  return JSON.stringify([root.source_key, root.name, root.logical_path]);
}
export function useLibraryLocations(
  id: number | null,
  type: string,
  onPaths?: (paths: string[]) => void,
) {
  const queryClient = useContext(QueryClientContext);
  const initialType = useRef(type);
  const active = useOptionalAdminContext()?.active;
  const captured = active ? captureAdminRequestContext(active.key) : null;
  const key = captured?.key;
  const generation = captured?.generation;
  const scope = active?.scope;
  const context = useMemo(
    () => (key !== undefined && generation !== undefined ? { key, generation } : null),
    [key, generation],
  );
  const api = useMemo(
    () => (scope && context ? locationApi(scope, context) : null),
    [scope, context],
  );
  const [caps, setCaps] = useState<LocationCapabilities | null>(null);
  const [sources, setSources] = useState<StorageSource[]>([]);
  const [original, setOriginal] = useState<MixedLibraryLocations | null>(null);
  const [createdLibrary, setCreatedLibrary] = useState<Library | null>(null);
  const createdContext = useRef<typeof context>(null);
  const createdLibraryID = useRef<number | null>(null);
  const [selections, setSelections] = useState<RootSelection[]>([]);
  const [error, setError] = useState("");
  const [uncertainCreate, setUncertainCreate] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [pending, setPending] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [reloadVersion, setReloadVersion] = useState(0);
  const epoch = useRef(0);
  const busy = useRef(false);
  const loadedContext = useRef<typeof context>(null);
  useEffect(() => {
    const request = ++epoch.current;
    const abort = new AbortController();
    setCaps(null);
    setSources([]);
    setOriginal(null);
    setSelections([]);
    setLoaded(false);
    setError("");
    setConflict(false);
    setPending(false);
    busy.current = false;
    loadedContext.current = null;
    const savedID = id ?? (createdContext.current === context ? createdLibraryID.current : null);
    if (createdContext.current !== context) setCreatedLibrary(null);
    if (api)
      void (async () => {
        try {
          const capabilities = await api.capabilities(abort.signal);
          if (request !== epoch.current || abort.signal.aborted) return;
          setCaps(capabilities);
          if (
            !capabilities.library_location_browsing ||
            !capabilities.library_location_atomic_editing
          ) {
            setLoaded(true);
            return;
          }
          // Source availability must not prevent reading/removing saved roots.
          const sourceLoad = api
            .sources(abort.signal)
            .then((value) => {
              if (request === epoch.current && !abort.signal.aborted) setSources(value);
            })
            .catch((e) => {
              if (request === epoch.current && !abort.signal.aborted) setError(e.message);
            });
          const value = savedID ? await api.read(savedID, abort.signal) : null;
          if (request !== epoch.current || abort.signal.aborted) return;
          setOriginal(value);
          if (value) onPaths?.(value.paths);
          setSelections(value?.selections ?? []);
          setLoaded(true);
          loadedContext.current = context;
          await sourceLoad;
        } catch (e) {
          if (request === epoch.current && !abort.signal.aborted) {
            setError(
              e instanceof Error
                ? e.message
                : bloemT("bloem.admin.libraries.locations.errors.couldNotLoad"),
            );
            setLoaded(true);
          }
        }
      })();
    return () => {
      abort.abort();
      invalidate();
    };
  }, [api, context, id, reloadVersion, onPaths]);
  function invalidate() {
    epoch.current++;
  }
  const enabled =
    !!api && !!caps?.library_location_atomic_editing && !!caps.library_location_browsing;
  const ready =
    enabled &&
    loaded &&
    (!id || original !== null) &&
    !conflict &&
    !uncertainCreate &&
    loadedContext.current === context;
  function contextCurrent() {
    if (!context) return !active;
    const now = captureAdminRequestContext(context.key);
    return !!now && now.generation === context.generation;
  }
  function isCurrent() {
    const now = context && captureAdminRequestContext(context.key);
    return !!now && now.generation === context?.generation && loadedContext.current === context;
  }
  function shapeError(paths: string[]) {
    if (!caps?.library_location_mixing) {
      const keys = new Set([
        ...(original?.locations.map((l) => l.source_key) ?? []),
        ...selections.map((s) => s.source_key),
      ]);
      if (keys.size > 1 || (paths.some((p) => p.trim()) && keys.size > 0))
        return bloemT("bloem.admin.libraries.locations.errors.mixedNotReady");
      if (id && original?.paths.length && selections.length)
        return bloemT("bloem.admin.libraries.locations.errors.keepsFilesystem");
    }
    if (
      selections.some(
        (s) =>
          (type !== initialType.current || !original?.selections.includes(s)) &&
          !sources.some(
            (source) =>
              source.source_key === s.source_key && caps && supportsSource(caps, source, type),
          ),
      )
    )
      return bloemT("bloem.admin.libraries.locations.errors.unsupportedType");
    return "";
  }
  async function save(
    body: CreateLibraryRequest,
  ): Promise<{ library?: Library; locations: MixedLibraryLocations } | null> {
    if (!ready || !api || !isCurrent() || busy.current) return null;
    busy.current = true;
    setPending(true);
    setError("");
    const request = epoch.current;
    // Creation may succeed before a later options/provider-chain write fails.
    // Preserve that known identity so retrying the form cannot create again.
    const savedID = id ?? createdLibrary?.id;
    let writeStarted = false;
    try {
      const invalid = shapeError(body.paths);
      if (invalid) throw new Error(invalid);
      let fresh: MixedLibraryLocations | null = null;
      if (savedID && original) {
        fresh = await api.read(savedID);
        if (
          fresh.revision !== original.revision ||
          JSON.stringify(fresh.paths) !== JSON.stringify(original.paths) ||
          JSON.stringify(fresh.selections.map(identity)) !==
            JSON.stringify(original.selections.map(identity))
        )
          throw new AdminV2ClientError(
            409,
            "revision_conflict",
            bloemT("bloem.admin.libraries.locations.errors.locationsChanged"),
          );
      }
      const refreshed: RootSelection[] = [];
      for (const root of selections) {
        // Object provenance distinguishes retained roots from new opaque folders,
        // even when a provider gives both directories identical display labels.
        if (original?.selections.includes(root)) {
          const matches =
            fresh?.selections.filter((next) => identity(next) === identity(root)) ?? [];
          if (
            matches.length === 1 &&
            matches[0]!.configuration_revision !== root.configuration_revision
          )
            throw new AdminV2ClientError(
              409,
              "revision_conflict",
              bloemT("bloem.admin.libraries.locations.errors.sourceChanged"),
            );
          if (matches.length !== 1 || !matches[0]!.selection_ref)
            throw new Error(bloemT("bloem.admin.libraries.locations.errors.retainedUnavailable"));
          refreshed.push(matches[0]!);
        } else {
          const page = await api.browse(root.source_key, root.selection_ref);
          refreshed.push({ ...root, ...page.current });
        }
      }
      if (!isCurrent() || request !== epoch.current) return null;
      writeStarted = true;
      const value =
        savedID && original
          ? {
              library: createdLibrary ?? undefined,
              locations: await api.replace(savedID, body.paths, refreshed, original),
            }
          : await api.create(body, refreshed);
      if (!isCurrent() || request !== epoch.current) return null;
      setOriginal(value.locations);
      if (!id && value.library) {
        createdContext.current = context;
        createdLibraryID.current = value.library.id;
        setCreatedLibrary(value.library);
      }
      onPaths?.(value.locations.paths);
      setSelections(value.locations.selections);
      void queryClient?.invalidateQueries({ queryKey: adminKeys.libraries() });
      if (context) void queryClient?.invalidateQueries({ queryKey: adminV2QueryKey(context.key) });
      return value;
    } catch (e) {
      if (isCurrent() && request === epoch.current) {
        setError(
          e instanceof Error
            ? e.message
            : bloemT("bloem.admin.libraries.locations.errors.saveFailed"),
        );
        if (
          !savedID &&
          writeStarted &&
          (!(e instanceof AdminV2ClientError) || e.code === "mutation_outcome_unknown")
        ) {
          setUncertainCreate(true);
        }
        if (
          e instanceof AdminV2ClientError &&
          // An overlap is fixed by choosing other folders, not by reloading.
          ((e.status === 409 && e.code !== "selection_overlap") ||
            e.code === "mutation_outcome_unknown")
        )
          setConflict(true);
      }
      return null;
    } finally {
      if (request === epoch.current) {
        busy.current = false;
        setPending(false);
      }
    }
  }
  return {
    enabled,
    ready,
    pending,
    error: uncertainCreate
      ? bloemT("bloem.admin.libraries.locations.errors.creationUnknown")
      : error,
    uncertainCreate,
    conflict,
    caps,
    sources,
    selections,
    original,
    createdLibrary,
    api,
    scope,
    context,
    isCurrent,
    contextCurrent,
    save,
    shapeError,
    loading: !!active && !loaded,
    blocked: !!active && loaded && !caps,
    reset: () => {
      setOriginal(null);
      setCreatedLibrary(null);
      createdLibraryID.current = null;
      setSelections([]);
    },
    reload: async () => {
      if (uncertainCreate || busy.current) return;
      setReloadVersion((v) => v + 1);
    },
    removeSelection: (index: number) =>
      setSelections((current) => current.filter((_, i) => i !== index)),
    addSelections: (roots: RootSelection[]) =>
      setSelections((current) => [
        ...current,
        ...roots.filter(
          (root) =>
            !current.some(
              (old) =>
                old.source_key === root.source_key && old.selection_ref === root.selection_ref,
            ),
        ),
      ]),
  };
}
export type LibraryLocationsController = ReturnType<typeof useLibraryLocations>;
