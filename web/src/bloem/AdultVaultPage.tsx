import { useCallback, useEffect, useState, type FormEvent } from "react";
import { KeyRound, Lock, ShieldCheck } from "lucide-react";
import { ApiClientError } from "@/api/client";
import { isSafeAdultLaunchUrl } from "@/api/bloemAdultBridge";
import { useBloemT } from "@/bloem/i18n";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  useAdultCapability,
  useLaunchAdultBridge,
  useUpdateAdultProfileAccess,
} from "@/hooks/queries/useBloemAdultBridge";
import { useOptionalAuth } from "@/hooks/useAuth";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export interface AdultVaultPageProps {
  /** Overrides browser redirection during launch (primarily for tests). */
  onNavigate?: (url: string) => void;
}

function defaultNavigate(url: string): void {
  window.location.assign(url);
}

export default function AdultVaultPage({ onNavigate = defaultNavigate }: AdultVaultPageProps = {}) {
  const bt = useBloemT();
  const auth = useOptionalAuth();
  const profileId = auth?.profile?.id ?? null;

  useDocumentTitle(bt("bloem.adultVault.pageTitle"));

  // Mark this viewer route non-indexed while mounted.
  useEffect(() => {
    const existing = document.querySelector<HTMLMetaElement>('meta[name="robots"]');
    const previousContent = existing?.getAttribute("content") ?? null;
    const meta = existing ?? document.createElement("meta");
    meta.setAttribute("name", "robots");
    meta.setAttribute("content", "noindex, nofollow");
    if (!existing) document.head.appendChild(meta);
    return () => {
      if (!existing) {
        meta.remove();
      } else if (previousContent !== null) {
        existing.setAttribute("content", previousContent);
      } else {
        existing.removeAttribute("content");
      }
    };
  }, []);

  const capability = useAdultCapability(profileId);
  const updateProfileAccess = useUpdateAdultProfileAccess(profileId);
  const launch = useLaunchAdultBridge();

  const [ageConfirmed, setAgeConfirmed] = useState(false);
  const [optInError, setOptInError] = useState<string | null>(null);
  const [pin, setPin] = useState("");
  const [launchError, setLaunchError] = useState<string | null>(null);

  const handleOptInToggle = useCallback(
    (nextOptedIn: boolean) => {
      setOptInError(null);
      setLaunchError(null);
      if (nextOptedIn && !ageConfirmed) {
        setOptInError(bt("bloem.adultVault.ageConfirmRequired"));
        return;
      }
      void updateProfileAccess
        .mutateAsync({
          opted_in: nextOptedIn,
          ...(nextOptedIn ? { confirm_age: true } : {}),
        })
        .catch(() => {
          setOptInError(bt("bloem.adultVault.profileUpdateFailed"));
        });
    },
    [ageConfirmed, bt, updateProfileAccess],
  );

  const handleConfirmAge = useCallback(() => {
    setOptInError(null);
    if (!ageConfirmed) {
      setOptInError(bt("bloem.adultVault.ageConfirmRequired"));
      return;
    }
    void updateProfileAccess.mutateAsync({ opted_in: true, confirm_age: true }).catch(() => {
      setOptInError(bt("bloem.adultVault.profileUpdateFailed"));
    });
  }, [ageConfirmed, bt, updateProfileAccess]);

  const handleLaunch = useCallback(
    async (event: FormEvent<HTMLFormElement>) => {
      event.preventDefault();
      setLaunchError(null);
      const submittedPin = pin.trim();
      setPin("");
      try {
        const response = await launch.mutateAsync(submittedPin ? { pin: submittedPin } : {});
        if (!isSafeAdultLaunchUrl(response.launch_url)) {
          setLaunchError(bt("bloem.adultVault.launchErrorGeneric"));
          return;
        }
        onNavigate(response.launch_url);
      } catch (cause: unknown) {
        if (cause instanceof ApiClientError) {
          if (cause.status === 429) {
            setLaunchError(bt("bloem.adultVault.launchErrorRateLimit"));
            return;
          }
          if (cause.status === 401 || cause.status === 403) {
            setLaunchError(bt("bloem.adultVault.launchErrorPin"));
            return;
          }
        }
        setLaunchError(bt("bloem.adultVault.launchErrorGeneric"));
      }
    },
    [bt, launch, onNavigate, pin],
  );

  if (capability.isLoading) {
    return (
      <section className="mx-auto max-w-2xl space-y-4 px-4 py-8 sm:px-6" role="status">
        <span className="sr-only">{bt("bloem.adultVault.loading")}</span>
        <Skeleton className="h-9 w-48" />
        <Skeleton className="h-44 w-full" />
      </section>
    );
  }

  const data = capability.data;
  if (capability.isError || !data || !data.available) {
    return (
      <section className="mx-auto max-w-xl px-4 py-12 sm:px-6">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Lock className="size-4" aria-hidden="true" />
              {bt("bloem.adultVault.lockedTitle")}
            </CardTitle>
            <CardDescription>{bt("bloem.adultVault.lockedBody")}</CardDescription>
          </CardHeader>
        </Card>
      </section>
    );
  }

  const needsAgeConfirmationOnly = data.opted_in && !data.enabled && data.pin_configured;

  return (
    <section className="mx-auto max-w-2xl space-y-6 px-4 py-8 sm:px-6">
      <div className="space-y-2">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-2xl font-semibold tracking-tight sm:text-3xl" tabIndex={-1}>
            {bt("bloem.adultVault.pageTitle")}
          </h1>
          <Badge variant={data.enabled ? "default" : "outline"}>
            {data.enabled
              ? bt("bloem.adultVault.statusEnabled")
              : bt("bloem.adultVault.statusDisabled")}
          </Badge>
        </div>
        <p className="text-muted-foreground text-sm">{bt("bloem.adultVault.description")}</p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="size-4" aria-hidden="true" />
            {bt("bloem.adultVault.optInSectionTitle")}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {!data.pin_configured ? (
            <p
              className="border-border bg-muted/40 text-muted-foreground rounded-lg border p-3 text-sm"
              role="status"
            >
              {bt("bloem.adultVault.pinSetupRequired")}
            </p>
          ) : null}

          <div className="flex min-h-11 items-start justify-between gap-4">
            <div className="min-w-0 space-y-1">
              <Label htmlFor="adult-vault-opt-in">{bt("bloem.adultVault.optInLabel")}</Label>
              <p className="text-muted-foreground text-sm">
                {bt("bloem.adultVault.optInDescription")}
              </p>
            </div>
            <div className="flex min-h-11 shrink-0 items-center">
              <Switch
                id="adult-vault-opt-in"
                className="shrink-0"
                checked={data.opted_in}
                disabled={updateProfileAccess.isPending || (!data.opted_in && !data.pin_configured)}
                onCheckedChange={handleOptInToggle}
              />
            </div>
          </div>

          {!data.enabled && data.pin_configured ? (
            <div className="space-y-3 border-t pt-4">
              <div className="flex min-h-11 items-start gap-3">
                <div className="flex min-h-11 shrink-0 items-center">
                  <Checkbox
                    id="adult-vault-age-confirm"
                    className="shrink-0"
                    checked={ageConfirmed}
                    disabled={updateProfileAccess.isPending}
                    onCheckedChange={(checked) => {
                      setAgeConfirmed(checked === true);
                      setOptInError(null);
                    }}
                  />
                </div>
                <Label
                  htmlFor="adult-vault-age-confirm"
                  className="flex min-h-11 min-w-0 items-center text-sm leading-snug font-normal"
                >
                  {bt("bloem.adultVault.ageConfirmLabel")}
                </Label>
              </div>
              {needsAgeConfirmationOnly ? (
                <Button
                  type="button"
                  size="sm"
                  className="min-h-11 sm:min-h-8"
                  disabled={!ageConfirmed || updateProfileAccess.isPending}
                  onClick={handleConfirmAge}
                >
                  {bt("bloem.adultVault.confirmAgeAction")}
                </Button>
              ) : null}
            </div>
          ) : null}

          {optInError ? (
            <p className="text-destructive text-sm" role="alert">
              {optInError}
            </p>
          ) : null}
        </CardContent>
      </Card>

      {data.enabled ? (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <KeyRound className="size-4" aria-hidden="true" />
              {bt("bloem.adultVault.launchSectionTitle")}
            </CardTitle>
            <CardDescription>{bt("bloem.adultVault.launchHint")}</CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={(event) => void handleLaunch(event)} className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="adult-vault-pin">{bt("bloem.adultVault.pinLabel")}</Label>
                <Input
                  id="adult-vault-pin"
                  name="vault-pin"
                  type="password"
                  inputMode="numeric"
                  autoComplete="off"
                  className="sm:max-w-xs"
                  placeholder={bt("bloem.adultVault.pinPlaceholder")}
                  value={pin}
                  disabled={launch.isPending}
                  onChange={(event) => {
                    setPin(event.target.value);
                    setLaunchError(null);
                  }}
                />
              </div>

              {launchError ? (
                <p className="text-destructive text-sm" role="alert">
                  {launchError}
                </p>
              ) : null}

              <Button
                type="submit"
                className="min-h-11 sm:min-h-8"
                disabled={launch.isPending || !pin.trim()}
              >
                {launch.isPending
                  ? bt("bloem.adultVault.unlocking")
                  : bt("bloem.adultVault.unlockAndOpen")}
              </Button>
            </form>
          </CardContent>
        </Card>
      ) : null}
    </section>
  );
}
