import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { API_READ_TIMEOUT_MS, startRequestDeadline } from "@/api/requestDeadline";
import { getAccessToken } from "@/api/client";
import { useBloemT } from "@/bloem/i18n";
import { useAuth } from "@/hooks/useAuth";
import { useBranding } from "@/hooks/useBranding";
import { endGuestSession, guestSession, markFreePlayEnded } from "./session";
import { usePreviewMode } from "./usePreviewMode";
import { safePreviewHref, subscriptionHref } from "./routes";
import { previewEvent } from "./api";
import { Button } from "@/components/ui/button";
export default function PreviewBanner() {
  const bt = useBloemT();
  const { active, guest, ended, presentation, freePlay, requestSubscription } = usePreviewMode();
  const { logout, refreshAccount } = useAuth();
  const hadFreePlay = useRef(false);
  const playing = freePlay !== null;
  // The server meters free play; re-reading the account keeps what is left
  // current, and is how the app learns that it ran out.
  useEffect(() => {
    if (!playing) return;
    const timer = setInterval(() => void refreshAccount?.(), 30_000);
    return () => clearInterval(timer);
  }, [playing, refreshAccount]);
  useEffect(() => {
    if (playing) {
      hadFreePlay.current = true;
      return;
    }
    if (!hadFreePlay.current) return;
    hadFreePlay.current = false;
    markFreePlayEnded();
    requestSubscription(guestSession()?.item || undefined);
  }, [playing, requestSubscription]);
  const { serverName } = useBranding();
  const [now, setNow] = useState(Date.now);
  const [exiting, setExiting] = useState(false);
  const banner = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (!active || !banner.current) return;
    const element = banner.current;
    const root = document.documentElement;
    const measure = () => {
      const height = element.getBoundingClientRect().height;
      if (height > 0)
        root.style.setProperty("--bloem-preview-banner-height", `${Math.ceil(height)}px`);
    };
    measure();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(element);
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
      root.style.removeProperty("--bloem-preview-banner-height");
    };
  }, [active]);
  useEffect(() => {
    if (!active || !guest || ended) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [active, guest, ended]);
  const end = presentation?.ends_at ? Date.parse(presentation.ends_at) : null;
  useEffect(() => {
    if (guest && !ended && end !== null && now >= end) {
      previewEvent("session_ended");
      endGuestSession();
    }
  }, [guest, ended, end, now]);
  if (!active) return null;
  const remaining = end === null ? null : Math.max(0, Math.ceil((end - now) / 60000));
  const freeLeft = freePlay
    ? Math.max(0, Math.ceil((freePlay.allowance_seconds - freePlay.used_seconds) / 60))
    : null;
  const deadline = guest
    ? freeLeft !== null
      ? bt("bloem.preview.banner.freePlayLeft", { minutes: freeLeft })
      : remaining === null
        ? bt("bloem.preview.browseOnly")
        : bt("bloem.preview.banner.minutesRemaining", { minutes: remaining })
    : end === null
      ? bt("bloem.preview.banner.yourPreview")
      : bt("bloem.preview.banner.endsOn", { date: new Date(end).toLocaleDateString() });
  // Ending a guest visit frees its place; the guest then lands on the store,
  // or on the operator's subscription when they chose to subscribe.
  async function exit(destination: string | undefined) {
    const href = safePreviewHref(destination);
    const token = getAccessToken();
    setExiting(true);
    const deadline = startRequestDeadline(
      API_READ_TIMEOUT_MS,
      () => new Error(bt("bloem.preview.errors.exitTimedOut")),
    );
    try {
      if (token)
        await fetch("/api/v2/auth/logout", {
          method: "POST",
          headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
          body: "{}",
          keepalive: true,
          signal: deadline.signal,
        }).catch(() => {});
    } finally {
      deadline.dispose();
    }
    endGuestSession();
    if (href) window.location.assign(href);
  }
  // With a subscription link the banner offers it beside the trial, in place
  // of the plain exit, carrying the title the guest is currently viewing.
  const currentRouteItem =
    typeof window !== "undefined"
      ? window.location.pathname.match(/^\/item\/(.+)$/)?.[1]
      : undefined;
  const subscribeItem = currentRouteItem
    ? decodeURIComponent(currentRouteItem)
    : guestSession()?.item || undefined;
  const subscribe = guest
    ? subscriptionHref(presentation?.subscribe_url ?? "", subscribeItem, guestSession()?.ref)
    : null;
  // The operator's community (a chat server invite, say) opens beside the
  // preview: unlike the exit, following it keeps the visit going.
  const communityLabel = presentation?.community_label?.trim() ?? "";
  const community = communityLabel ? safePreviewHref(presentation?.community_url) : null;
  return (
    <div
      ref={banner}
      role="status"
      className="sticky top-0 z-50 flex flex-wrap items-center gap-3 border-b bg-[color-mix(in_srgb,var(--primary)_10%,var(--background))] px-4 pt-[max(0.5rem,env(safe-area-inset-top))] pb-2 text-sm"
    >
      <span>{deadline}</span>
      {community && (
        <Button size="sm" variant="ghost" className="ms-auto min-h-11 sm:min-h-8" asChild>
          <a href={community} target="_blank" rel="noopener noreferrer">
            {communityLabel}
          </a>
        </Button>
      )}
      <Button
        size="sm"
        className={community ? "min-h-11 sm:min-h-8" : "ms-auto min-h-11 sm:min-h-8"}
        onClick={() => requestSubscription()}
      >
        {presentation?.cta_label || bt("bloem.preview.cta.subscribeToBrand", { brand: serverName })}
      </Button>
      {subscribe ? (
        <Button
          size="sm"
          variant="outline"
          className="min-h-11 sm:min-h-8"
          disabled={exiting}
          onClick={() => void exit(subscribe)}
        >
          {presentation?.subscribe_label || bt("bloem.preview.banner.subscribe")}
        </Button>
      ) : (
        <Button
          size="sm"
          variant="ghost"
          className="min-h-11 sm:min-h-8"
          disabled={exiting}
          onClick={guest ? () => void exit(presentation?.storefront_url) : logout}
        >
          {guest ? bt("bloem.preview.banner.exitPreview") : bt("bloem.preview.banner.signOut")}
        </Button>
      )}
    </div>
  );
}
