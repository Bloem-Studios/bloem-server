// Bloem administrative-context shell components mounted by the Silo-owned App.tsx.
import { useBloemAdminMessages, useBloemT } from "@/bloem/i18n";
import type { ReactNode } from "react";
import { Navigate, Outlet, useLocation } from "react-router";
import { useAuth } from "@/hooks/useAuth";
import { useIsActingAdmin } from "@/hooks/useIsActingAdmin";
import {
  AdminContextProvider,
  PlatformContextGuard,
  useAdminContext,
  useOptionalAdminContext,
} from "@/contexts/AdminContextProvider";
import { canRenderAdminShell } from "@/contexts/adminContextAccess";
import { guardRedirectTarget } from "@/lib/authRedirect";
import { adminPathRequiresPlatform } from "./adminScope";

function AdminContextRoot({ children }: { children: ReactNode }) {
  const { user } = useAuth();
  const actingAdmin = useIsActingAdmin();
  return (
    <AdminContextProvider user={user} platformAuthority={actingAdmin}>
      {children}
    </AdminContextProvider>
  );
}

function RequireAdminContext({ children }: { children: ReactNode }) {
  const bt = useBloemT();
  const { active, available, switching } = useAdminContext();
  if (switching && !active) {
    return (
      <div className="p-8" role="status" aria-live="polite">
        {bt("bloem.adminShell.loadingContext")}
      </div>
    );
  }
  if (!canRenderAdminShell(active, available, switching)) return <Navigate to="/" replace />;
  return <>{children}</>;
}

/** Replaces Silo's RequireAdmin: admin routes render inside an administrative context. */
export function RequireAdmin({ children }: { children: ReactNode }) {
  const { profile } = useAuth();
  const location = useLocation();
  // The server keeps admin powers for a session with no profile only while no
  // profile on the account has a PIN or an access limit, so choose the
  // profile first rather than open the admin area onto refusals.
  if (!profile) return <Navigate to={guardRedirectTarget("/profiles", location)} replace />;
  return (
    <AdminContextRoot>
      <RequireAdminContext>{children}</RequireAdminContext>
    </AdminContextRoot>
  );
}

export function AdminContextSelection() {
  const bt = useBloemT();
  const { failure } = useAdminContext();
  return (
    <section className="admin-page max-w-2xl">
      <h1 className="page-title text-[clamp(2rem,4vw,3rem)]" tabIndex={-1}>
        {bt("bloem.adminShell.chooseContext.title")}
      </h1>
      <p className="text-muted-foreground mt-3">{bt("bloem.adminShell.chooseContext.body")}</p>
      {failure ? (
        <p
          className="border-destructive/30 bg-destructive/10 text-destructive mt-6 rounded-xl border p-4 text-sm"
          role="alert"
        >
          {failure.message}
        </p>
      ) : null}
    </section>
  );
}

export function AdminContextRedirect() {
  const { active, switching } = useAdminContext();
  if (switching) return null;
  return (
    <Navigate to={active?.scope === "organization" ? "/admin/organization" : "/admin"} replace />
  );
}

/**
 * AdminLayout's outlet: platform pages render only in the platform context,
 * so Silo's admin route table needs no wrapping guard route of its own.
 */
export function AdminScopedOutlet() {
  const { pathname, search } = useLocation();
  const admin = useOptionalAdminContext();
  // Admin pages show Bloem's admin text too: wait for it, as Silo's layout waits for Silo's.
  const messagesReady = useBloemAdminMessages();
  if (!messagesReady) return null;
  if (!admin || !adminPathRequiresPlatform(pathname, search)) return <Outlet />;
  return <PlatformContextGuard />;
}
