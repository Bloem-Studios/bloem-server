import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Navigate, Outlet, useLocation, useNavigate } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AdminV2ClientError,
  activateAdminV2Context,
  clearAdminV2Context,
  fetchAdminOrganizations,
  mintAdminContextSession,
  onAdminV2ContextFailure,
} from "@/api/adminV2Client";
import { getAccessToken } from "@/api/client";
import type { User } from "@/api/types";
import type {
  AdminContextFailure,
  AdminContextKey,
  AdminContextSummary,
  AdminContextValue,
} from "@/api/bloemTypes";
import { useOptionalAuth } from "@/hooks/useAuth";
import { useIsActingAdmin } from "@/hooks/useIsActingAdmin";

const ADMIN_CONTEXT_STORAGE_KEY = "silo-admin-context";
export const ADMIN_CONTEXTS_QUERY_KEY = ["admin-contexts"] as const;
const EMPTY_ADMIN_CONTEXTS: AdminContextSummary[] = [];

export interface AdminContextController extends AdminContextValue {
  refreshContexts(): Promise<void>;
}

const AdminContext = createContext<AdminContextController | null>(null);

function buildAdminContexts(
  organizations: Awaited<ReturnType<typeof fetchAdminOrganizations>>,
  canUsePlatform: boolean,
): AdminContextSummary[] {
  const contexts: AdminContextSummary[] = [];
  if (canUsePlatform) {
    contexts.push({
      key: "platform",
      scope: "platform",
      name: "Platform",
      status: "active",
      authority: "platform_admin",
      policyRevision: 0,
      securityRevision: 0,
    });
  }
  for (const organization of organizations) {
    if (!canUsePlatform && organization.membership_role !== "admin") continue;
    contexts.push({
      key: `organization:${organization.id}`,
      scope: "organization",
      organizationId: organization.id,
      slug: organization.slug,
      name: organization.name,
      status: "active",
      authority: canUsePlatform ? "platform_admin" : "organization_admin",
      policyRevision: organization.policy_revision,
      securityRevision: organization.security_revision,
    });
  }
  return contexts;
}

function storedContextKey(): AdminContextKey | null {
  try {
    const value = window.localStorage.getItem(ADMIN_CONTEXT_STORAGE_KEY);
    return value === "platform" || value?.startsWith("organization:")
      ? (value as AdminContextKey)
      : null;
  } catch {
    return null;
  }
}

function persistContextKey(key: AdminContextKey | null): void {
  try {
    if (key) window.localStorage.setItem(ADMIN_CONTEXT_STORAGE_KEY, key);
    else window.localStorage.removeItem(ADMIN_CONTEXT_STORAGE_KEY);
  } catch {
    // Context selection remains usable when storage is unavailable.
  }
}

const PRESERVABLE_ORGANIZATION_SUBROUTES = new Set([
  "/admin/organization",
  "/admin/organization/people",
  "/admin/organization/policy-cohorts",
  "/admin/organization/access-groups",
  "/admin/organization/libraries",
  "/admin/organization/invitations",
  "/admin/organization/policy-decisions",
  "/admin/organization/storage",
  "/admin/organization/activity",
]);

function overviewFor(context: AdminContextSummary): string {
  return context.scope === "platform" ? "/admin" : "/admin/organization";
}

/**
 * Resolves the navigation target after switching admin contexts.
 * Preserves compatible static organization sub-routes when moving between
 * two organizations, and falls back to the target scope's overview otherwise.
 */
export function resolveContextSwitchTarget(
  previous: AdminContextSummary | null,
  next: AdminContextSummary,
  currentPathname: string,
): string {
  if (previous?.scope === "organization" && next.scope === "organization") {
    const normalized =
      currentPathname.length > 1 && currentPathname.endsWith("/")
        ? currentPathname.slice(0, -1)
        : currentPathname;
    if (PRESERVABLE_ORGANIZATION_SUBROUTES.has(normalized)) {
      return normalized;
    }
  }
  return overviewFor(next);
}

function focusPageHeading(): void {
  requestAnimationFrame(() => {
    const heading = document.querySelector<HTMLElement>("#main-content h1, main h1, h1");
    heading?.focus({ preventScroll: true });
  });
}

function failureFrom(error: unknown): AdminContextFailure {
  if (error instanceof AdminV2ClientError) return { code: error.code, message: error.message };
  return { code: "tenant_unavailable", message: "Administrative context is unavailable." };
}

export function AdminContextProvider({
  children,
  user,
  platformAuthority,
}: {
  children: ReactNode;
  user?: Pick<User, "id" | "role"> | null;
  platformAuthority?: boolean;
}) {
  const authUser = useOptionalAuth()?.user;
  const actingAdmin = useIsActingAdmin();
  const currentUser = user === undefined ? authUser : user;
  const canUsePlatform =
    platformAuthority ?? (user === undefined ? actingAdmin : user?.role === "admin");
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  const pathnameRef = useRef(location.pathname);
  const [available, setAvailable] = useState<AdminContextSummary[]>([]);
  const [active, setActive] = useState<AdminContextSummary | null>(null);
  const [switching, setSwitching] = useState(true);
  const [failure, setFailure] = useState<AdminContextFailure | null>(null);
  const activeRef = useRef<AdminContextSummary | null>(null);
  // The contexts as of the latest change, not of the latest render: an
  // administrative request can be refused before React renders the update
  // that set them, and its failure handler must still recover from them.
  const availableRef = useRef<AdminContextSummary[]>([]);
  const transitionRef = useRef(0);
  const controllerRef = useRef<AbortController | null>(null);
  const refreshControllerRef = useRef<AbortController | null>(null);
  const refreshPromiseRef = useRef<Promise<void> | null>(null);

  useEffect(() => {
    pathnameRef.current = location.pathname;
  }, [location.pathname]);

  useEffect(() => {
    activeRef.current = active;
  }, [active]);

  const refreshContexts = useCallback(async () => {
    if (refreshPromiseRef.current) return refreshPromiseRef.current;
    const transition = transitionRef.current;
    refreshControllerRef.current?.abort();
    const controller = new AbortController();
    refreshControllerRef.current = controller;

    const run = fetchAdminOrganizations(getAccessToken(), controller.signal)
      .then((organizations) => {
        if (controller.signal.aborted || transition !== transitionRef.current) return;
        const contexts = buildAdminContexts(organizations, canUsePlatform);
        availableRef.current = contexts;
        setAvailable(contexts);
        const currentActive = activeRef.current;
        if (currentActive) {
          const matched = contexts.find((context) => context.key === currentActive.key);
          if (
            matched &&
            (matched.name !== currentActive.name ||
              matched.status !== currentActive.status ||
              matched.policyRevision !== currentActive.policyRevision ||
              matched.securityRevision !== currentActive.securityRevision)
          ) {
            const nextActive: AdminContextSummary = {
              ...currentActive,
              name: matched.name,
              slug: matched.slug ?? currentActive.slug,
              status: matched.status,
              policyRevision: matched.policyRevision,
              securityRevision: matched.securityRevision,
            };
            activeRef.current = nextActive;
            setActive(nextActive);
          }
        }
      })
      .catch(() => {
        // Background refresh failures must not disrupt an active administrative context.
      })
      .finally(() => {
        if (refreshControllerRef.current === controller) {
          refreshControllerRef.current = null;
        }
        if (refreshPromiseRef.current === run) {
          refreshPromiseRef.current = null;
        }
      });

    refreshPromiseRef.current = run;
    return run;
  }, [canUsePlatform]);

  useQuery({
    queryKey: ADMIN_CONTEXTS_QUERY_KEY,
    queryFn: async () => {
      await refreshContexts();
      return availableRef.current;
    },
    staleTime: Infinity,
    refetchOnMount: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    initialData: EMPTY_ADMIN_CONTEXTS,
    initialDataUpdatedAt: 1,
    retry: false,
  });

  const clearContext = useCallback(
    (reason?: AdminContextFailure) => {
      transitionRef.current += 1;
      controllerRef.current?.abort();
      refreshControllerRef.current?.abort();
      const previous = activeRef.current;
      clearAdminV2Context();
      setActive(null);
      activeRef.current = null;
      setSwitching(false);
      setFailure(reason ?? null);
      persistContextKey(null);
      if (previous) {
        void queryClient.cancelQueries({ queryKey: ["admin-v2", previous.key] });
        queryClient.removeQueries({ queryKey: ["admin-v2", previous.key] });
      }
      if (reason) navigate("/admin/context", { replace: true });
    },
    [navigate, queryClient],
  );

  const switchContext = useCallback(
    async (key: AdminContextKey, beforeNavigate?: () => void) => {
      const target = availableRef.current.find((candidate) => candidate.key === key);
      if (!target) {
        const reason = { code: "context_unavailable", message: "That context is unavailable." };
        setFailure(reason);
        throw new AdminV2ClientError(403, reason.code, reason.message);
      }

      const transition = ++transitionRef.current;
      controllerRef.current?.abort();
      refreshControllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      const previous = activeRef.current;
      setSwitching(true);
      setFailure(null);
      if (previous) {
        await queryClient.cancelQueries({ queryKey: ["admin-v2", previous.key] });
        queryClient.removeQueries({ queryKey: ["admin-v2", previous.key] });
      }
      clearAdminV2Context();
      setActive(null);
      activeRef.current = null;

      try {
        const session = await mintAdminContextSession(key, getAccessToken(), controller.signal);
        if (transition !== transitionRef.current || controller.signal.aborted) return;
        const resolvedContext: AdminContextSummary = {
          ...session.context,
          slug: session.context.slug ?? target.slug,
        };
        activateAdminV2Context(session.accessToken, resolvedContext.key);
        setActive(resolvedContext);
        activeRef.current = resolvedContext;
        persistContextKey(resolvedContext.key);
        setSwitching(false);
        beforeNavigate?.();
        navigate(resolveContextSwitchTarget(previous, resolvedContext, pathnameRef.current), {
          replace: true,
        });
        focusPageHeading();
      } catch (error) {
        if (controller.signal.aborted || transition !== transitionRef.current) return;
        const reason = failureFrom(error);
        setSwitching(false);
        setFailure(reason);
        persistContextKey(null);
        navigate("/admin/context", { replace: true });
        throw error;
      }
    },
    [navigate, queryClient],
  );

  const handleContextFailure = useCallback(
    (reason: AdminContextFailure) => {
      const previous = activeRef.current;
      const transition = ++transitionRef.current;
      controllerRef.current?.abort();
      refreshControllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      clearAdminV2Context();
      setActive(null);
      activeRef.current = null;
      setFailure(reason);
      persistContextKey(null);
      if (previous) {
        void queryClient.cancelQueries({ queryKey: ["admin-v2", previous.key] });
        queryClient.removeQueries({ queryKey: ["admin-v2", previous.key] });
      }

      let nextAvailable = availableRef.current;
      if (reason.code === "insufficient_platform_authority") {
        nextAvailable = nextAvailable.filter((context) => context.scope !== "platform");
      } else if (reason.code === "organization_suspended" && previous) {
        nextAvailable = nextAvailable.filter((context) => context.key !== previous.key);
      }
      availableRef.current = nextAvailable;
      setAvailable(nextAvailable);

      const recovery =
        reason.code === "tenant_session_required"
          ? nextAvailable.find((context) => context.key === previous?.key)
          : reason.code === "insufficient_platform_authority"
            ? nextAvailable.find((context) => context.scope === "organization")
            : reason.code === "organization_suspended"
              ? nextAvailable[0]
              : undefined;
      if (!recovery) {
        setSwitching(false);
        navigate("/admin/context", { replace: true });
        return;
      }

      setSwitching(true);
      void mintAdminContextSession(recovery.key, getAccessToken(), controller.signal)
        .then((session) => {
          if (controller.signal.aborted || transition !== transitionRef.current) return;
          activateAdminV2Context(session.accessToken, session.context.key);
          setActive(session.context);
          activeRef.current = session.context;
          persistContextKey(session.context.key);
          setFailure(null);
          setSwitching(false);
          navigate(overviewFor(session.context), { replace: true });
          focusPageHeading();
        })
        .catch((error: unknown) => {
          if (controller.signal.aborted || transition !== transitionRef.current) return;
          setFailure(failureFrom(error));
          setSwitching(false);
          navigate("/admin/context", { replace: true });
        });
    },
    [navigate, queryClient],
  );

  useEffect(() => {
    onAdminV2ContextFailure(handleContextFailure);
    return () => onAdminV2ContextFailure(null);
  }, [handleContextFailure]);

  useEffect(
    () => () => {
      controllerRef.current?.abort();
      refreshControllerRef.current?.abort();
      clearAdminV2Context();
    },
    [],
  );

  useEffect(() => {
    const transition = ++transitionRef.current;
    const controller = new AbortController();
    controllerRef.current?.abort();
    refreshControllerRef.current?.abort();
    controllerRef.current = controller;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- an account change starts a new context transition
    setSwitching(true);
    setActive(null);
    activeRef.current = null;
    clearAdminV2Context();

    void fetchAdminOrganizations(getAccessToken(), controller.signal)
      .then(async (organizations) => {
        if (controller.signal.aborted || transition !== transitionRef.current) return;
        const contexts = buildAdminContexts(organizations, canUsePlatform);
        availableRef.current = contexts;
        setAvailable(contexts);
        const stored = storedContextKey();
        const initial = contexts.find((context) => context.key === stored) ?? contexts[0];
        if (!initial) {
          setSwitching(false);
          return;
        }
        const session = await mintAdminContextSession(
          initial.key,
          getAccessToken(),
          controller.signal,
        );
        if (controller.signal.aborted || transition !== transitionRef.current) return;
        const resolvedContext: AdminContextSummary = {
          ...session.context,
          slug: session.context.slug ?? initial.slug,
        };
        activateAdminV2Context(session.accessToken, resolvedContext.key);
        setActive(resolvedContext);
        activeRef.current = resolvedContext;
        persistContextKey(resolvedContext.key);
        setFailure(null);
        setSwitching(false);
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted || transition !== transitionRef.current) return;
        setFailure(failureFrom(error));
        setSwitching(false);
      });

    return () => controller.abort();
  }, [canUsePlatform, currentUser?.id, currentUser?.role]);

  const value = useMemo<AdminContextController>(
    () => ({ available, active, switching, failure, switchContext, clearContext, refreshContexts }),
    [active, available, clearContext, failure, refreshContexts, switchContext, switching],
  );
  return <AdminContext.Provider value={value}>{children}</AdminContext.Provider>;
}

export function useAdminContext(): AdminContextController {
  const value = useContext(AdminContext);
  if (!value) throw new Error("useAdminContext must be used inside AdminContextProvider");
  return value;
}

/** The administrative context, or null outside an AdminContextProvider. */
export function useOptionalAdminContext(): AdminContextController | null {
  return useContext(AdminContext);
}

function ContextGuard({ scope }: { scope: "platform" | "organization" }) {
  const { active, switching, failure } = useAdminContext();
  if (switching) return null;
  if (!active && failure) return <Navigate to="/admin/context" replace />;
  if (active?.scope !== scope) {
    return (
      <Navigate to={active?.scope === "organization" ? "/admin/organization" : "/admin"} replace />
    );
  }
  return <Outlet />;
}

export function PlatformContextGuard() {
  return <ContextGuard scope="platform" />;
}

export function OrganizationContextGuard() {
  return <ContextGuard scope="organization" />;
}
