import {
  QueryClient,
  QueryClientContext,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useContext } from "react";
import { toast } from "sonner";

import { adminV2Api, adminV2QueryKey } from "@/api/adminV2Client";
import { bloemT } from "@/bloem/i18n";
import { sourceActionErrorMessage } from "@/components/admin/plugins/s3Browse";
import { useOptionalAdminContext } from "@/contexts/AdminContextProvider";
import type { PluginConfigSchema } from "@/api/types";

/** A storage source an ebook library can read its books from. */
export interface StorageSource {
  source_key: string;
  owner_kind: "platform" | "organization";
  installation_id: number | null;
  plugin_id: string;
  installed_version?: string;
  provider_source_id: string;
  root_entry_id: string;
  configuration_revision: number;
  enabled: boolean;
  state: string;
  configured: boolean;
  /** Non-secret, display-safe facts about the connection (bucket, region, endpoint, ...). */
  connection_summary: Record<string, string>;
  /** True while any library reads from the source; it can't be removed then. */
  in_use: boolean;
  /** The libraries reading from the source that this administrator can see. */
  libraries: { id: number; name: string }[];
}

/** A verified storage plugin release available for installation. */
export interface StorageArtifact {
  artifact_key: string;
  plugin_id: string;
  version: string;
  os: string;
  arch: string;
  /** True when the release comes from the verified catalog rather than an upload. */
  catalog: boolean;
  /** The configuration sections the plugin asks an administrator to fill in. */
  config_schema: PluginConfigSchema[];
}

export interface BloemStorageTroubleFolder {
  library_id: number;
  root: string;
  reason: string;
  since: string;
  last_check: string;
}

export interface BloemStorageFallbackRoot {
  library_id: number;
  path: string;
}

export interface BloemStorageStatus {
  healthy: boolean;
  folders_in_trouble: BloemStorageTroubleFolder[];
  files_in_trouble: number;
  fallback_roots: BloemStorageFallbackRoot[];
}

interface StorageSourcePage {
  sources: StorageSource[];
  next_after: string | null;
}

export function useStorageScope() {
  const active = useOptionalAdminContext()?.active ?? null;
  return { active, scope: active?.scope ?? "platform", key: active?.key ?? "platform" };
}

// Silo's own library form tests render the form without a query client; the
// read then stays disabled against a client of its own.
const detachedClient = new QueryClient();

/**
 * The storage sources visible in the active administrative context. Only
 * enabled, configured sources can back a new library. Outside an
 * administrative context (the setup wizard) there are none.
 */
export function useStorageSources(enabled: boolean) {
  const { active, scope, key } = useStorageScope();
  const queryClient = useContext(QueryClientContext);
  return useQuery(
    {
      queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      queryFn: () =>
        adminV2Api<StorageSourcePage>(`/${scope}/native-storage/sources?limit=100`).then(
          (page) => page.sources,
        ),
      enabled: enabled && active !== null && queryClient !== undefined,
      staleTime: 30_000,
    },
    queryClient ?? detachedClient,
  );
}

export function useStorageStatus(enabled: boolean) {
  const { active, scope, key } = useStorageScope();
  const queryClient = useContext(QueryClientContext);
  return useQuery(
    {
      queryKey: adminV2QueryKey(key, "storage-status"),
      queryFn: () => adminV2Api<BloemStorageStatus>("/platform/storage/status"),
      enabled: enabled && scope === "platform" && active !== null && queryClient !== undefined,
      staleTime: 30_000,
      retry: false,
    },
    queryClient ?? detachedClient,
  );
}

export function useStorageArtifacts(enabled: boolean) {
  const { active, scope, key } = useStorageScope();
  return useQuery({
    queryKey: adminV2QueryKey(key, "native-storage", "artifacts"),
    queryFn: () =>
      adminV2Api<{ artifacts: StorageArtifact[] }>(`/${scope}/native-storage/artifacts`).then(
        (page) => page.artifacts,
      ),
    enabled: enabled && active !== null,
    staleTime: 60_000,
  });
}

/** The two-part upload every storage plugin installation and upgrade takes. */
function storageUpload(request: object, binary: File): FormData {
  const body = new FormData();
  body.append("request", JSON.stringify(request));
  body.append("binary", binary);
  return body;
}

export interface InstallStorageSourceInput {
  artifactKey: string;
  providerSourceId: string;
  rootEntryId: string;
  config: Record<string, Record<string, unknown>>;
  binary?: File;
}

export function useInstallStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    // Variables can hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: (input: InstallStorageSourceInput) =>
      adminV2Api<{ source: StorageSource }>(
        `/${scope}/native-storage/${input.binary ? "installations" : "catalog/installations"}`,
        {
          method: "POST",
          body: input.binary
            ? storageUpload(
                {
                  artifact_key: input.artifactKey,
                  provider_source_id: input.providerSourceId,
                  root_entry_id: input.rootEntryId,
                  enabled: true,
                  config: input.config,
                },
                input.binary,
              )
            : JSON.stringify({
                artifact_key: input.artifactKey,
                provider_source_id: input.providerSourceId,
                root_entry_id: input.rootEntryId,
                enabled: true,
                config: input.config,
              }),
        },
      ),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.added"));
      void queryClient.invalidateQueries({ queryKey: adminV2QueryKey(key, "native-storage") });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

export interface UpgradeStorageSourceInput {
  source: StorageSource;
  artifactKey: string;
  binary?: File;
}

/** Replaces a source's plugin with another approved release, keeping its configuration and library. */
export function useUpgradeStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    mutationFn: ({ source, artifactKey, binary }: UpgradeStorageSourceInput) =>
      adminV2Api<{ source: StorageSource }>(
        `/${scope}/native-storage/${binary ? "installations" : "catalog/installations"}/${source.installation_id}/upgrade`,
        {
          method: "POST",
          body: binary
            ? storageUpload(
                {
                  artifact_key: artifactKey,
                  source_key: source.source_key,
                  expected_revision: source.configuration_revision,
                },
                binary,
              )
            : JSON.stringify({
                artifact_key: artifactKey,
                source_key: source.source_key,
                expected_revision: source.configuration_revision,
              }),
        },
      ),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.upgraded"));
      void queryClient.invalidateQueries({ queryKey: adminV2QueryKey(key, "native-storage") });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

type StorageConfig = Record<string, Record<string, unknown>>;

/** The catalog discovery request: no state path and no owner, the server decides both. */
export function discoverBody(input: {
  artifactKey: string;
  providerSourceId: string;
  config: StorageConfig;
}) {
  return {
    artifact_key: input.artifactKey,
    provider_source_id: input.providerSourceId,
    enabled: true,
    config: input.config,
  };
}

/** A credential rotation request: the revision guard and the new keys, nothing else. */
export function rotateBody(input: {
  revision: number;
  accessKey: string;
  secretKey: string;
  sessionToken: string;
}) {
  return {
    expected_revision: input.revision,
    access_key: input.accessKey,
    secret_key: input.secretKey,
    ...(input.sessionToken.trim() ? { session_token: input.sessionToken } : {}),
  };
}

function sourcePath(source: StorageSource): string {
  return `native-storage/sources/${encodeURIComponent(source.source_key)}`;
}

function installationPath(source: StorageSource): string {
  if (source.installation_id === null) {
    throw new Error(bloemT("bloem.admin.storage.toasts.noInstallation"));
  }
  return `native-storage/installations/${source.installation_id}`;
}

/** The revision-guarded body disable and remove share. */
function installationChangeBody(source: StorageSource): string {
  return JSON.stringify({
    source_key: source.source_key,
    expected_revision: source.configuration_revision,
  });
}

/*
 * Error handling for every mutation below: a failed request rejects with the
 * `AdminV2ClientError` adminV2Api throws, so `mutation.error.code` carries the
 * server's machine-readable error code (for example
 * `configuration_namespace_unverified`) alongside `.status` and `.message`.
 * Request bodies hold secrets for install, discover, replace, rotate and
 * configure, so none of them are put in query keys, toasts or logs; toasts show
 * only the server's message. Those mutations also set `gcTime: 0`: React Query
 * keeps a mutation's `variables` in the MutationCache for `gcTime` after its last
 * observer unmounts (5 minutes by default), which would retain the secrets.
 */

export interface DiscoverStorageSourceInput {
  artifactKey: string;
  providerSourceId: string;
  config: StorageConfig;
  /** The caller reports the outcome itself: no success or error toast. */
  silent?: boolean;
}

/** Adds a source from the verified catalog and discovers its root; the server picks the root entry. */
export function useDiscoverStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    // Variables can hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: (input: DiscoverStorageSourceInput) =>
      adminV2Api<{ source: StorageSource }>(
        `/${scope}/native-storage/catalog/installations/discover`,
        {
          method: "POST",
          body: JSON.stringify(discoverBody(input)),
        },
      ),
    onSuccess: (_data, variables) => {
      if (!variables.silent) toast.success(bloemT("bloem.admin.storage.toasts.added"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error, variables) => {
      if (!variables.silent) toast.error(sourceActionErrorMessage(error));
    },
  });
}

/** What the S3 browse calls need to reach a backend; never stored by the server. */
export interface S3ConnectionInput {
  endpoint: string;
  region: string;
  accessKey: string;
  secretKey: string;
  sessionToken?: string;
}

export interface ListS3FoldersInput extends S3ConnectionInput {
  bucket: string;
  /** Empty or slash-terminated. */
  prefix?: string;
  cursor?: string;
}

/** One level of child folders; `nextCursor` is empty when there are no more. */
export interface S3FolderPage {
  prefix: string;
  folders: { name: string; prefix: string }[];
  nextCursor: string;
}

/** The bucket-listing request body: snake_case, and no session token unless one was given. */
export function s3BucketsBody(input: S3ConnectionInput) {
  return {
    endpoint: input.endpoint,
    region: input.region,
    access_key: input.accessKey,
    secret_key: input.secretKey,
    ...(input.sessionToken?.trim() ? { session_token: input.sessionToken } : {}),
  };
}

/** The folder-listing request body: the bucket-listing body plus bucket, prefix and cursor when set. */
export function s3FoldersBody(input: ListS3FoldersInput) {
  return {
    ...s3BucketsBody(input),
    bucket: input.bucket,
    ...(input.prefix ? { prefix: input.prefix } : {}),
    ...(input.cursor ? { cursor: input.cursor } : {}),
  };
}

/**
 * Lists the buckets one set of S3 credentials can see. The credentials travel
 * in the request body only. Failures reject with the `AdminV2ClientError`
 * (`code`, `status`) and raise no toast: the caller words the message itself.
 */
export function useListS3Buckets() {
  const { scope } = useStorageScope();
  return useMutation({
    // Variables hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: async (input: S3ConnectionInput): Promise<string[]> => {
      const response = await adminV2Api<{ buckets?: { name: string }[] }>(
        `/${scope}/native-storage/s3/buckets`,
        { method: "POST", body: JSON.stringify(s3BucketsBody(input)) },
      );
      return (response.buckets ?? []).map((bucket) => bucket.name);
    },
  });
}

/** Lists the child folders of one bucket prefix, a page at a time. Same rules as `useListS3Buckets`. */
export function useListS3Folders() {
  const { scope } = useStorageScope();
  return useMutation({
    // Variables hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: async (input: ListS3FoldersInput): Promise<S3FolderPage> => {
      const response = await adminV2Api<{
        prefix?: string;
        folders?: { name: string; prefix: string }[];
        next_cursor?: string;
      }>(`/${scope}/native-storage/s3/folders`, {
        method: "POST",
        body: JSON.stringify(s3FoldersBody(input)),
      });
      return {
        prefix: response.prefix ?? "",
        folders: response.folders ?? [],
        nextCursor: response.next_cursor ?? "",
      };
    },
  });
}

export interface ReplaceStorageConfigurationInput {
  source: StorageSource;
  config: StorageConfig;
}

/** Replaces a source's whole configuration, guarded by the revision the editor loaded. */
export function useReplaceStorageConfiguration() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    // Variables can hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: ({ source, config }: ReplaceStorageConfigurationInput) =>
      adminV2Api<{ source: StorageSource }>(`/${scope}/${sourcePath(source)}/configuration`, {
        method: "PUT",
        body: JSON.stringify({ expected_revision: source.configuration_revision, config }),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.updated"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

export interface RotateStorageCredentialsInput {
  source: StorageSource;
  accessKey: string;
  secretKey: string;
  sessionToken?: string;
}

/** Replaces only the access keys of an in-use source without touching the rest of its configuration. */
export function useRotateStorageCredentials() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    // Variables can hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: ({ source, accessKey, secretKey, sessionToken }: RotateStorageCredentialsInput) =>
      adminV2Api<{ source: StorageSource }>(`/${scope}/${sourcePath(source)}/credentials`, {
        method: "POST",
        body: JSON.stringify(
          rotateBody({
            revision: source.configuration_revision,
            accessKey,
            secretKey,
            sessionToken: sessionToken ?? "",
          }),
        ),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.keysReplaced"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

/** Stops a source's plugin installation without removing its configuration. */
export function useDisableStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    mutationFn: ({ source }: { source: StorageSource }) =>
      adminV2Api<unknown>(`/${scope}/${installationPath(source)}/disable`, {
        method: "POST",
        body: installationChangeBody(source),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.disabled"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

/** Removes a source's plugin installation, guarded by the revision the caller saw. */
export function useRemoveStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    mutationFn: ({ source }: { source: StorageSource }) =>
      adminV2Api<unknown>(`/${scope}/${installationPath(source)}`, {
        method: "DELETE",
        body: installationChangeBody(source),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.removed"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

export interface StorageConnectionTest {
  ok: boolean;
  message: string;
}

/**
 * Checks a source by listing one entry of its root. Never rejects: a failure
 * resolves `{ok: false, message}` so the caller renders it inline, and no toast
 * is raised for a check the administrator asked for and can read.
 */
export function useTestStorageSource() {
  const { scope } = useStorageScope();
  return useMutation({
    mutationFn: async ({ source }: { source: StorageSource }): Promise<StorageConnectionTest> => {
      try {
        await adminV2Api<unknown>(`/${scope}/${sourcePath(source)}/browse?limit=1`);
        return { ok: true, message: bloemT("bloem.admin.storage.sourceRow.connectionWorks") };
      } catch (error) {
        return {
          ok: false,
          message: sourceActionErrorMessage(error),
        };
      }
    },
  });
}

/**
 * True for an S3 source that names no bucket and so covers every bucket its
 * keys can see. An unconfigured source has an empty summary and is not one.
 */
export function isAllBucketsSource(source: StorageSource): boolean {
  const summary = source.connection_summary ?? {};
  return (
    source.plugin_id === "bloem.storage.s3" &&
    !summary.bucket &&
    Boolean(summary.source_name || summary.region || summary.endpoint)
  );
}

/** How a chosen library folder is named: an all-buckets source's root is every bucket. */
export function locationRootName(
  root: { name: string; logical_path: string },
  source: StorageSource | undefined,
): string {
  if (source && isAllBucketsSource(source) && root.logical_path === "")
    return bloemT("bloem.admin.storage.labels.allBuckets");
  return root.name || bloemT("bloem.admin.storage.labels.root");
}

export function storageSourceLabel(source: StorageSource): string {
  if (source.plugin_id === "bloem.storage.bookwarehouse") {
    return source.root_entry_id === "audio-root"
      ? bloemT("bloem.admin.storage.labels.bookwarehouseAudiobooks")
      : "Bookwarehouse";
  }
  if (source.plugin_id === "bloem.storage.s3") {
    const name = source.connection_summary?.source_name || source.provider_source_id;
    return isAllBucketsSource(source)
      ? bloemT("bloem.admin.storage.labels.allBucketsSource", { name })
      : name;
  }
  if (source.plugin_id === "bloem.storage.infinidysk") {
    return source.connection_summary?.source_name || source.provider_source_id;
  }
  return `${source.provider_source_id} (${source.plugin_id})`;
}

export function useConfigureStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    // Variables can hold credentials; keep them out of the mutation cache.
    gcTime: 0,
    mutationFn: ({ source, url, apiKey }: { source: StorageSource; url: string; apiKey: string }) =>
      adminV2Api(`/${scope}/native-storage/sources/${source.source_key}/configuration`, {
        method: "PUT",
        body: JSON.stringify({
          expected_revision: source.configuration_revision,
          config: {
            connection: {
              base_url: url,
              api_key: apiKey,
              source_id: source.provider_source_id,
              source_name: "Bookwarehouse",
            },
          },
        }),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.bookwarehouseConnected"));
      void queryClient.invalidateQueries({ queryKey: adminV2QueryKey(key, "native-storage") });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}

/** Deletes a removed source that no library uses, so it leaves the list for good. */
export function useDeleteRemovedStorageSource() {
  const queryClient = useQueryClient();
  const { scope, key } = useStorageScope();
  return useMutation({
    mutationFn: ({ source }: { source: StorageSource }) =>
      adminV2Api<unknown>(`/${scope}/native-storage/sources/${source.source_key}`, {
        method: "DELETE",
        body: JSON.stringify({ expected_revision: source.configuration_revision }),
      }),
    onSuccess: () => {
      toast.success(bloemT("bloem.admin.storage.toasts.deleted"));
      void queryClient.invalidateQueries({
        queryKey: adminV2QueryKey(key, "native-storage", "sources"),
      });
    },
    onError: (error) => toast.error(sourceActionErrorMessage(error)),
  });
}
