# How the federated adult bridge works

The federated adult bridge is a Bloem addition: Silo has no adult sidecar or bridge protocol.
This page explains it in plain language; the technical rules, wire protocol, schema and tests
are in the [For developers](#for-developers) section.

Bloem keeps adult media out of `bloem-server` by running it in an optional, separate
**adult sidecar** service and gating every launch and live session through four independent
default-deny tiers. This page walks through why the sidecar is isolated, what all four gates
require, how a profile opens the sidecar with a single-use launch ticket, how sessions stay
checked and lock out at once, and how backups and profile moves stay fail-closed.

## Why it runs separately

Adult media stays in its own process, storage and licence boundary, outside `bloem-server`:

- **`bloem-server` holds no adult media.** It stores only whether an organization is entitled
  and whether an individual adult profile has opted in, confirmed its age, or locked its
  sessions.
- **Process and licence isolation.** The sidecar runs as a separate service on its own origin
  and never links into `bloem-server`'s binary or database. Deployments that do not configure
  the bridge never expose it.
- **Bloem remains the authority.** The sidecar never signs people in on its own. It accepts
  identities only from short-lived tickets Bloem issues, and checks back with Bloem to make
  sure access still holds.

## Four gates, all closed by default

Every gate starts closed, and Bloem evaluates them in strict order. Failing any gate refuses
access, regardless of what lower tiers say:

1. **The platform.** All three bridge settings must be set on the server: the sidecar's
   internal address, its public origin and a shared **bridge secret** at least 32 characters
   long. With any one missing or invalid, the bridge stays off for the whole server.
2. **The organization.** A **platform administrator** must explicitly entitle the organization.
   Every organization starts unentitled.
3. **The account and its plan.** The account's effective policy must include the `access_adult`
   permission, and the account must not be on a **preview** or **browse-only** plan. New
   accounts and built-in default permissions never include `access_adult`.
4. **The profile.** The viewer must use their own interactive sign-in (never an API key, an
   impersonated session or a remote-playback session) on a profile that:
   - is not a child profile;
   - has no content-rating limit and no advisory-age limit;
   - has a PIN configured;
   - proves that PIN interactively;
   - has explicitly opted in; and
   - has confirmed they are of legal age.

A child profile, a maturity-capped profile or a profile with no PIN is always refused, even
when the platform, organization and account plan all allow access.

## How a profile opens the sidecar

1. **Check availability.** The app asks Bloem whether the active profile can use the bridge.
   Bloem answers with the profile's state (`available`, `enabled`, `opted_in`,
   `pin_configured`) and never reveals internal addresses or bridge secrets.
2. **Opt in and confirm age.** An eligible adult profile with a PIN opts in and confirms age
   after proving its PIN.
3. **Request a launch ticket.** When the viewer chooses to open the sidecar, the app sends
   the profile's PIN (or an active interactive PIN proof from the same sign-in). Bloem checks
   all four gates again and creates a single-use **launch ticket** valid for 30 seconds.
4. **Follow the fragment link.** Bloem returns a launch address with the ticket in the URL
   fragment (`#ticket=`). Because browsers never send URL fragments to web servers, the
   ticket stays out of HTTP request lines and reverse-proxy query logs.
5. **Exchange server-to-server.** The sidecar reads the ticket from the fragment and posts it
   directly to Bloem's internal exchange route, authenticating with the shared bridge secret.
   Bloem consumes the ticket atomically so it can never be reused, re-checks all four gates
   live, and returns the verified organization, account, profile, display name and **unlock
   revision**.

## Staying authorized and locking out at once

Access does not end at launch:

- **Live re-checks.** The sidecar periodically asks Bloem's internal introspection route
  whether a session is still active. Bloem re-evaluates all four gates and compares the
  session's unlock revision against the profile's current one.
- **Instant lock.** When a viewer opts out or uses "Lock & Return to Bloem" (which calls the
  internal revoke route), Bloem increments the profile's unlock revision. Any open sidecar
  session fails its next check immediately.
- **Any upstream change cuts access.** Turning off the platform bridge, removing the
  organization's entitlement, removing `access_adult` from the plan or account, disabling the
  account, suspending the organization or the account's membership, enabling a child flag or
  maturity limit, or removing the profile's PIN also fails the next check immediately. The
  exchange and introspection routes apply the same organization and membership rule as the
  launch path, and refuse when Bloem cannot check it.

## Backups and moving a profile

Adult access never silently comes back or travels across accounts:

- **Restoring a backup stays stricter.** If an organization's entitlement or a profile's
  opt-in was switched off or removed after a backup was taken, restoring that backup keeps it
  off.
- **Exports and selective restores leave it out.** Profile exports and selective user restores
  never copy profile adult opt-in state.
- **Moving a profile ends its opt-in.** Moving a profile to another account inside a household
  deletes its adult access record under the old account; the person must opt in again under
  the new account if eligible.

## Example: an entitled club with a household account

This example is made up.

Harbour Club is a reseller organization. The server operator configures the isolated adult
sidecar, and a platform administrator turns on Harbour Club's adult entitlement.

- **Sam (adult profile with a PIN).** Sam's plan includes `access_adult`, and Sam's profile
  has a PIN and no maturity cap. Sam proves the PIN, opts in and confirms age. When Sam
  launches the sidecar, Bloem mints a 30-second `#ticket=` launch URL; the sidecar exchanges
  it once over the internal channel and opens Sam's session.
- **Kids and Teen profiles on Sam's account.** The Kids profile (child flag) and the Teen
  profile (content-rating limit) are refused at tier 4, and a Guest profile with no PIN is
  refused until a PIN is set.
- **Locking out.** When Sam chooses "Lock & Return to Bloem", Bloem bumps Sam's unlock
  revision. Another tab still pointing at the sidecar is rejected on its next check.
- **Riverside Club (not entitled).** Members of Riverside Club have the bridge denied at
  tier 2 even if an account carries `access_adult`.

## Who can change what

| Who | What they manage |
| --- | --- |
| Server operator | Configuring `BLOEM_ADULT_INTERNAL_URL`, `BLOEM_ADULT_PUBLIC_ORIGIN` and `BLOEM_ADULT_BRIDGE_SECRET`, and operating the isolated sidecar process. |
| Platform administrator | Enabling or disabling an organization's adult entitlement (`/api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`), and including or omitting `access_adult` in plans and platform-managed groups. |
| Organization administrator | Assigning `access_adult` to groups or members inside their own organization (effective only when both the platform and the organization are entitled). |
| Adult profile viewer | With an interactive sign-in and verified PIN: opting their own profile in or out, confirming age, launching the sidecar, and locking active sessions. |
| Preview/browse-only visitor, child/maturity-capped/PIN-less profile, API key, impersonated or remote-playback session | Always refused. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Bridge settings | `BLOEM_ADULT_INTERNAL_URL`, `BLOEM_ADULT_PUBLIC_ORIGIN`, `BLOEM_ADULT_BRIDGE_SECRET` (`internal/adultbridge/config.go`) |
| Four-tier gatekeeper | `adultbridge.EvaluateAccess` (`internal/adultbridge/gate.go`) |
| Organization entitlement | `bloem_organization_adult_entitlements` (migration `20261209000000_bloem_adult_bridge.sql`), `GET/PUT /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement` |
| `access_adult` permission | `permissioncatalog.AccessAdult` (`internal/permissioncatalog/catalog.go`), `adultbridge.PermissionAccessAdult` |
| Profile opt-in and age confirmation | `bloem_profile_adult_access` (`opted_in`, `age_confirmed_at`), `PUT /api/bloem/v2/adult/profile-access` |
| Unlock revision | `bloem_profile_adult_access.unlocked_rev` (`>= 1`), incremented by `UpsertProfileAccess` on opt-out and `BumpProfileUnlockedRev` on revoke |
| Launch ticket | `adultbridge.LaunchTicket` in `MemoryTicketStore` (`internal/adultbridge/tickets.go`), minted by `POST /api/bloem/v2/adult/launch` |
| Fragment link | `adultbridge.BuildLaunchURL` (`{public_origin}/sso#ticket=<token>`) |
| Bridge secret header | `X-Bloem-Adult-Bridge-Secret`, checked in constant time by `Config.ValidateBridgeSecret` |
| Internal sidecar routes | `POST /api/bloem/v2/adult/internal/{exchange,introspect,revoke}` (`internal/api/handlers/bloem_adult_bridge.go`) |
| Backup fail-closed rules | `internal/backup/bloem_classification.go` (`bloemStricterFlags`, `bloemExcludedUserTables`) |
| Profile-move fail-closed rule | `bloem_profile_adult_access: moveEnd(...)` in `internal/userstore/pgstore/bloem_profile_move.go` |

## For developers

- **API:** viewer and internal bridge operations are documented on
  [apps and clients](../bloem/api/apps.md)
  ([capability](../bloem/api/apps.md#get-apibloemv2adultcapability),
  [profile access](../bloem/api/apps.md#put-apibloemv2adultprofile-access),
  [launch](../bloem/api/apps.md#post-apibloemv2adultlaunch),
  [internal exchange](../bloem/api/apps.md#post-apibloemv2adultinternalexchange),
  [internal introspect](../bloem/api/apps.md#post-apibloemv2adultinternalintrospect),
  [internal revoke](../bloem/api/apps.md#post-apibloemv2adultinternalrevoke)).
  Platform organization entitlement routes are documented on
  [organizations and administration](../bloem/api/organizations.md)
  ([get](../bloem/api/organizations.md#get-apibloemv2adminplatformorganizationsidadult-entitlement)
  and
  [set](../bloem/api/organizations.md#put-apibloemv2adminplatformorganizationsidadult-entitlement)).
- **Wiring:** `internal/api/bloem_adult_bridge_wiring.go` and `internal/api/router_bloem.go`.

### Tier 1: platform configuration

`adultbridge.LoadConfigFromEnv` (`internal/adultbridge/config.go`) reads three environment
variables:

- `BLOEM_ADULT_INTERNAL_URL`: internal `http://` or `https://` base URL of the sidecar (no
  userinfo, query string, or fragment).
- `BLOEM_ADULT_PUBLIC_ORIGIN`: public origin of the sidecar. Must use `https://` (or
  `http://localhost` / `http://127.0.0.1` for local development), with no path other than
  empty or `/`, and no userinfo, query string, or fragment.
- `BLOEM_ADULT_BRIDGE_SECRET`: shared server-to-server secret, at least
  `MinBridgeSecretLen` (32) bytes with no leading or trailing whitespace.

`Config.Enabled()` returns `true` only when all three pass validation. Any missing or
malformed value disables the entire bridge cleanly. Default lifetimes are
`DefaultTicketTTL = 30s` (clamped to `MaxTicketTTL = 60s`) and
`DefaultIntrospectTTL = 30s`.

### Tier 2, Tier 3 and Tier 4 evaluation order

`adultbridge.EvaluateAccess` (`internal/adultbridge/gate.go`) enforces all four tiers in
strict precedence order and returns a machine-readable `DenyReason`:

| Order | Tier | Condition required | Deny reason on failure |
| --- | --- | --- | --- |
| 1 | Tier 1 (Platform) | `PlatformEnabled` | `platform_disabled` |
| 2 | Tier 2 (Organization) | `OrgEntitled` (`bloem_organization_adult_entitlements.enabled = true`) | `organization_not_entitled` |
| 3 | Tier 3 (Plan / account) | Not `PreviewOnly` and `PlaybackAllowed` | `preview_forbidden` |
| 4 | Tier 3 (Plan / account) | `access_adult` present in effective policy permissions | `permission_denied` |
| 5 | Tier 4 (Profile) | `!IsChildProfile` | `child_profile_forbidden` |
| 6 | Tier 4 (Profile) | `MaxContentRating == ""` and `MaxAdvisoryAge <= 0` | `maturity_limit_active` |
| 7 | Tier 4 (Profile) | `HasPIN` (`profile.PINHash != ""`) | `pin_required` |
| 8 | Tier 4 (Profile) | `InteractivePINVerified` | `pin_verification_required` |
| 9 | Tier 4 (Profile) | `ProfileOptedIn` (`bloem_profile_adult_access.opted_in = true`) | `profile_not_opted_in` |
| 10 | Tier 4 (Profile) | `AgeConfirmed` (`age_confirmed_at IS NOT NULL`) | `age_confirmation_required` |

Handler-level guard reasons (`internal/api/handlers/bloem_adult_bridge.go`) cover session and
subject failures: `interactive_session_required`, `profile_required`, `account_disabled`,
`profile_not_found`, `organization_mismatch`, `session_revoked`, and `evaluation_error`.

### Permission catalog and exclusions

`permissioncatalog.AccessAdult` (`"access_adult"`, `internal/permissioncatalog/catalog.go`)
is registered in `Assignable()` / `auth.AssignablePermissions()` so administrators can assign
it deliberately to accounts, access groups, or entitlement templates. It is excluded from
`auth.DefaultUserPermissions()`, and `access.ApplyGroupPolicy` strips or denies it for
`PreviewOnly` and browse-only (`PlaybackAllowed = false`) policies
(`TestAccessAdultPermissionAssignableButNotDefault`,
`TestAccessAdultExcludedFromPreviewAndBrowseOnlyPolicies`,
`TestAssignableIncludesAccessAdultInStableOrder`).

### Viewer routes, interactive session and PIN proof

Viewer routes mount under `RequireAuth`, `ResolveNative`, the rate limiter,
`RequireViewerAccess`, and `RequireProfile`, and every response sets
`Cache-Control: private, no-store`:

- **Interactive login session required:** `isInteractiveLoginSession` requires
  `claims.TokenType == auth.TokenTypeAccess` and `claims.IsOwnLoginSession()`. API keys,
  impersonated sessions, and remote-playback sessions are refused
  (`interactive_session_required`).
- **Interactive PIN proof:** `hasInteractiveProfileProof` accepts either a valid
  `X-Profile-Token` matching the caller's `UserID`, `SessionID`, `ProfileID`, and current
  `profile.PINRevision`, or a request access scope with `ProfileVerified && !PINVerificationSkipped`
  matching the profile's `PINRevision`. On `POST /api/bloem/v2/adult/launch`, callers may
  alternatively supply `{"pin": "..."}` (at most 72 bytes), which is rate-limited by
  `ratelimit.ProfilePINKey(userID, profile.ID)` (answering `429` with `Retry-After` when
  locked) and verified through `passwordhash.AdmitAhead`.
- **`GET /api/bloem/v2/adult/capability`:** evaluates the viewer's state without exposing
  `InternalURL`, `PublicOrigin`, or `BridgeSecret`. When Tiers 1–3 and profile eligibility
  pass and only `pin_required`, `profile_not_opted_in`, or `age_confirmation_required`
  remains, it returns `available: true, enabled: false` with the specific `reason` so the UI
  can guide setup; otherwise `available: false, enabled: false`.
- **`PUT /api/bloem/v2/adult/profile-access`:** strict JSON (`opted_in` required, optional
  `confirm_age`). Opting in validates all four tiers plus interactive PIN proof and
  age confirmation. Opting out (`opted_in: false`) requires interactive PIN proof when the
  profile has a PIN and atomically increments `unlocked_rev` even if the platform bridge is
  currently disabled.
- **`POST /api/bloem/v2/adult/launch`:** re-evaluates all four tiers with interactive PIN
  proof, issues a 32-byte cryptographically random base64url ticket in `MemoryTicketStore`
  (bounded to `defaultMaxTickets = 4096` live entries with expired-entry pruning), and returns
  `launch_url` formatted as `{public_origin}/sso#ticket=<escaped_token>` alongside
  `expires_at`.

### Server-to-server protocol and instant revocation

The three internal endpoints authenticate exclusively via constant-time comparison of the
`X-Bloem-Adult-Bridge-Secret` header (`Config.ValidateBridgeSecret` using
`subtle.ConstantTimeCompare`), returning `401 unauthorized` whenever the bridge is disabled
or the secret does not match. All responses set `Cache-Control: private, no-store`:

- **`POST /api/bloem/v2/adult/internal/exchange`:** atomically consumes `ticket` from
  `MemoryTicketStore.Consume` (returning `401 invalid_ticket` if unknown, already consumed,
  or expired), then runs `evaluateLiveSubject` across all four tiers plus account standing,
  profile organization match, and `unlocked_rev` match (returning `403 <reason>` if
  authorization lapsed between launch and exchange). On success, returns
  `organization_id`, `user_id`, `profile_id`, `display_name`, `unlocked_rev`, and `issued_at`.
- **`POST /api/bloem/v2/adult/internal/introspect`:** accepts
  `{organization_id, user_id, profile_id, unlocked_rev}` and returns
  `{active: true}` only when all four tiers pass, the account is enabled, the profile matches
  `organization_id`, and `state.profileAccess.UnlockedRev == req.UnlockedRev`. Any mismatch
  or invalid input returns `{active: false, reason: "<reason>"}` (for example
  `session_revoked`).
- **`POST /api/bloem/v2/adult/internal/revoke`:** accepts `{user_id, profile_id}` and calls
  `BumpProfileUnlockedRev`, atomically incrementing `unlocked_rev` (or inserting a
  fail-closed `opted_in = false, unlocked_rev = 2` row if absent) and returning
  `{revoked: true, unlocked_rev: <new_rev>}`.

### Platform administration and database schema

Platform administrators manage Tier 2 entitlements under the Platform administrative context:

- `GET /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`
- `PUT /api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement` with `{"enabled": true|false}`

In Bloem Web, platform administrators toggle Tier 2 per organization from
`OrganizationAdultEntitlementCard` (`web/src/pages/admin-platform/OrganizationAdultEntitlementCard.tsx`,
mounted on `OrganizationDetailPage.tsx`) with an explicit default-off confirmation dialog.
Eligible viewers manage Tier 4 opt-in, age confirmation and interactive PIN-verified
launch from the discreet `noindex, nofollow` route `/vault` (`web/src/bloem/AdultVaultPage.tsx`,
using `web/src/api/bloemAdultBridge.ts` and `web/src/hooks/queries/useBloemAdultBridge.ts`).

Migration `migrations/sql/20261209000000_bloem_adult_bridge.sql` creates two default-deny
tables (`internal/adultbridge/store.go`):

- `public.bloem_organization_adult_entitlements (organization_id PK FK -> organizations ON DELETE CASCADE, enabled boolean DEFAULT false, updated_by_user_id FK -> users ON DELETE SET NULL, updated_at)`. Missing rows read as `Enabled: false`.
- `public.bloem_profile_adult_access ((user_id, profile_id) PK FK -> user_profiles(user_id, id) ON DELETE CASCADE, opted_in boolean DEFAULT false, age_confirmed_at timestamptz, unlocked_rev bigint DEFAULT 1 CHECK (unlocked_rev >= 1), updated_at)`. Missing rows read as `OptedIn: false`.

### Backup, restore and profile-move fail-closed rules

- **Backup and restore (`internal/backup/bloem_classification.go`):**
  - Both `bloem_organization_adult_entitlements` and `bloem_profile_adult_access` are
    registered in `bloemRestoredDataTables`.
  - Both `bloem_organization_adult_entitlements.enabled` and
    `bloem_profile_adult_access.opted_in` are registered in `bloemStricterFlags()` with
    `stricter: false` and `absentOff: true`, so a full restore keeps the stricter (off) value
    whenever an entitlement or opt-in was disabled or removed after the backup.
  - `bloem_profile_adult_access` is listed in `bloemExcludedUserTables`, so profile exports
    and selective user restores never copy adult opt-in or unlock state.
- **Profile moves (`internal/userstore/pgstore/bloem_profile_move.go`):**
  - `bloem_profile_adult_access` is classified as `moveEnd`, so moving a profile between
    accounts deletes its adult access row under the source account rather than carrying
    opt-in state to the target account.

### Process and licence isolation

`bloem-server` contains only the default-deny gatekeeper, ticket engine, entitlement tables,
and bridge HTTP handlers (`internal/adultbridge`, `internal/api/handlers/bloem_adult_bridge.go`).
The adult media server itself runs as a separate process over HTTP using the contract above,
maintaining strict runtime, storage, and licence isolation from `bloem-server`.

### Tests

- Gate, config, URL builder, and ticket store: `TestEvaluateAccess_AllTiersAndDenyReasons`,
  `TestEvaluateAccess_StrictTierPrecedence`, `TestConfig_Enabled`,
  `TestConfig_LoadFromEnvAndSecretValidation`, `TestBuildLaunchURL`,
  `TestMemoryTicketStore_SingleUseAndExpiry`,
  `TestMemoryTicketStore_TTLClampingAndBoundedPruning`,
  `TestMemoryTicketStore_ConcurrentDoubleConsume` (`internal/adultbridge/bridge_test.go`).
- PostgreSQL store: `TestPGStoreValidationAndNilPoolFailClosed`,
  `TestPGStoreMissingRowsDefaultDenyAndFKMapping`, `TestPGStoreRoundTripWithStubRows`,
  `TestPGStoreDB` (`internal/adultbridge/store_test.go`).
- HTTP handlers: `TestBloemAdultBridgeCapabilityTiersAndNoSecretLeak`,
  `TestBloemAdultBridgeUpdateProfileAccessOptInAndOptOut`,
  `TestBloemAdultBridgeLaunchRejectsNonInteractiveAndRestrictedProfiles`,
  `TestBloemAdultBridgeLaunchAndSingleUseExchange`,
  `TestBloemAdultBridgeInternalIntrospectAndRevoke`,
  `TestBloemAdultBridgeAdminOrgEntitlement` (`internal/api/handlers/bloem_adult_bridge_test.go`).
- Permission catalog and exclusions: `TestAssignableIncludesAccessAdultInStableOrder`
  (`internal/permissioncatalog/catalog_test.go`),
  `TestAccessAdultPermissionAssignableButNotDefault`,
  `TestAccessAdultExcludedFromPreviewAndBrowseOnlyPolicies`
  (`internal/auth/bloem_adult_permission_test.go`).

Technical pages:

- [How organizations work](bloem-organizations.md): the four tiers and organization ceilings.
- [How Bloem's security foundation works](bloem-security-foundation.md): sessions, sign-ins
  and security invariants.
- [How plans, previews and upgrades work](bloem-plans.md) and
  [How browse-only access and the preview work](bloem-browse-only-content-policy.md).
- [How backups work in Bloem](bloem-backup.md): stricter flags and excluded per-user tables.
- [How household logins work](bloem-household-logins.md): moving a profile between accounts.
