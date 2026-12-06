# How Bloem's security foundation works

The tenant foundation (organizations, memberships, platform ownership, administrator passes
and the native `/api/bloem/v2` namespace) is a Bloem addition: Silo has one set of accounts,
profiles and sign-ins per server. The technical rules are in the
[For developers](#for-developers) section.

Bloem keeps each organization's people, libraries and settings apart, on one server. This
page walks through the kinds of sign-in and what each may do, what Bloem checks on every
request, what happens to a sign-in after an organization revokes it, how signing in works on
an organization's own web address, and how a server gets its first owner.

## Kinds of sign-in

![A grid of three kinds of sign-in against four kinds of request, showing which sign-in opens which door](images/security-foundation/passes.svg)

- **An account sign-in** is what an app gets from an email address and password, the same
  sign-in Silo's apps use. It acts for the account. The app names a **profile** on each
  request, and enters the profile's PIN where it has one. A profile has no sign-in of its
  own: every profile on an account is reached through the account's sign-in.
- **An administrator pass** is a separate key for running things. An administrator swaps an
  account sign-in for one, and it lasts at most 15 minutes. It is signed with its own key
  separate from account sign-ins, can be renewed while live, and can be cleared on sign-out.
  A **platform pass** runs the whole platform; an **organization pass** runs one
  organization. A pass is never both, and it ends as soon as the sign-in it came from ends.
  Impersonated ("view-as") and remote-playback sessions cannot open, renew or clear a pass.
  The browser keeps it in memory only.
- **An API key** is for programs such as the storefront (Bloem HQ). A key owned by a
  platform administrator opens the storefront's platform routes. It cannot sign in or out,
  and it never opens an organization's administration.

Signing in tells Bloem nothing about organizations. Bloem works out the organization from the
account itself, so apps built for Silo work unchanged. What the sign-in answer says the account
may do, such as downloading, comes from the account's own organization and access group. When
Bloem cannot work out that organization, the answer offers nothing, and the sign-in still works.

## What Bloem checks on every request

![Four checks before Bloem answers: whose sign-in, which organization, which profile and what it may see, each with its refusal](images/security-foundation/checks.svg)

1. **Whose sign-in is this?** The sign-in must still be live, and it must belong to the
   account its token names. A token pointing at another account's sign-in is refused.
2. **Which organization?** Every account belongs to exactly one organization. Bloem takes it
   from the account, never from a header the app sends or from the web address. The
   organization must be active and the membership unchanged since the token was issued.
3. **Which profile?** The profile must belong to this account and this organization, and its
   PIN must have been entered.
4. **What may it see?** Bloem limits the catalog before it searches it: libraries the
   organization owns, plus platform libraries granted to it, narrowed by the plan and the
   profile. Nothing further down can widen that.

**Anything missing, stale or unclear is a no.** A refusal never says whether a hidden
organization, profile or title exists. A playing profile also owns its own playback: another
profile on the same account cannot stop it or move its position.

## The federated adult bridge boundary

Bloem supports an optional, separately run sidecar for adult media. It stays off by default
and sits behind four independent default-deny tiers: platform bridge configuration, an
explicit organization entitlement, the `access_adult` account/plan permission (excluded from
defaults, preview and browse-only plans), and per-profile opt-in with age confirmation and
interactive PIN proof. Child profiles, maturity-capped profiles, PIN-less profiles, API keys,
impersonated sessions and remote-playback sessions are always refused. Launch tickets last 30
seconds, work once, travel only in a URL fragment (`#ticket=`), and are exchanged and
re-checked server-to-server using a shared bridge secret. See
[How the federated adult bridge works](bloem-adult-bridge.md).

## When an organization revokes a sign-in

An organization administrator can sign a member out of every app at once
(`DELETE /api/bloem/v2/admin/organization/people/{account_id}/sessions`, see
[How organization support works](bloem-organization-support.md)). Some other changes
to a member's standing in the organization have the same effect. An app that signed in before
that moment can no longer pick any of the organization's profiles. Because an account belongs
to one organization, that sign-in is useless, so Bloem ends it and tells the app the sign-in
is no longer valid. The app then asks the person to sign in again, instead of showing a
broken home screen.

## Signing in on an organization's own address

Each organization can be served on its own web addresses (**domains**), under its own name,
logo and colours. Its emails link to its **primary domain**.

- A person signing in on another organization's address is refused before anything is
  created, and told where to sign in instead.
- An organization without a domain signs in at the server's public address.
- Signing in or out through the sign-in provider (Authentik) stays on the address it started
  on. The provider must therefore know each address's two return addresses and its sign-in
  page.
- **An address decides how Bloem looks, never what an account can reach.** Access always
  comes from the account's organization.

A server with no reseller organizations has only the default one, with the server's public
address registered as its primary domain. See
[organization domains and branding](bloem-organization-domains.md).

## How a server gets its first owner

![A new server creates its first owner in one all-or-nothing step; an upgraded server picks its owner by itself only when it has one administrator](images/security-foundation/first-owner.svg)

The first owner runs both the platform and the default organization.

**On a new server**, the first person to finish setup becomes the owner. Five steps happen
together, all or nothing:

1. The administrator account is created.
2. It becomes a member of the default organization.
3. Its first profile is added, if one was asked for.
4. It becomes owner of the platform and the default organization, which becomes active.
5. It is signed in.

A second person finishing setup at the same moment waits, then finds setup already done.

**On a server upgraded from Silo**, every account joins the default organization and keeps its
profiles, settings and libraries. With exactly one enabled administrator, that account becomes
the owner by itself. With several, Bloem does not guess: ownership waits, apps can still sign
in and pick profiles, and organization administration waits until an operator picks the owner.

## Example: a club on its own address

This example is made up.

Riverside Club is a reseller organization served on its own address, `watch.riverside.example`.

- **Coach signs in at the club's address.** Coach's account belongs to Riverside Club, so the
  sign-in works and the page shows the club's name and logo.
- **Jan, a direct customer, tries the same address.** Jan's account belongs to the default
  organization. The sign-in is refused, and the message names the server's public address,
  where Jan signs in as usual.
- **The club signs a member out.** Coach uses "sign out everywhere" for Sam. Sam's TV app,
  signed in last week, makes its next request and is told its sign-in is no longer valid. The
  TV asks Sam to sign in again.
- **Coach opens the club's administration.** Coach's account sign-in is swapped for an
  organization pass. After 15 minutes, or as soon as Coach signs out, the pass stops working.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | With a platform pass: every organization, its owner (with their own password), memberships, domains and branding. The server Owner can also open a customer's organization with a stated reason, for at most four hours, shown to that organization's administrators ([break-glass access](bloem-organization-support.md#when-the-administrator-is-the-one-who-is-stuck)). |
| Organization administrator | With an organization pass: their own organization only. Ordinary members: reset links (the administrator never sees a password), signing out everywhere, one session or one device, adding, renaming and removing profiles, clearing a forgotten PIN, stopping streams. The organization owner may also do this for the organization's other administrators; nobody does it to themselves ([who may act on whom](bloem-organization-support.md#who-may-do-it-to-whom)). |
| The storefront (Bloem HQ) | Reseller organizations, accounts, domains and branding, using a platform administrator's API key. |
| An account's main profile | The household's profiles and PINs. |
| The server's operator | Picking the owner of an upgraded server with several administrators, directly in the database. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Account sign-in | an account login session (`auth_sessions` row) and its access token |
| Administrator pass | an administrative context token (`auth.AdminContextClaims`, `internal/auth/admin_context.go`), domain-separated HMAC-SHA256 key (`bloem:admin-context:v1`), from `POST /api/bloem/v2/admin/session` and `/session/refresh`, cleared by `DELETE /api/bloem/v2/admin/session` |
| Platform pass, organization pass | scope `platform` (`AdminScopePlatform`) or `organization` (`AdminScopeOrganization`) |
| API key | an `sa_` bearer key |
| Membership unchanged | the membership's `security_revision` (checked on every pass request in one joined SQL query; coarse `organizations.policy_revision` is checked per mutation) |
| Owner | `platform_security.owner_account_id` and `organizations.owner_account_id` |
| Ownership waits | `platform_security.ownership_resolution_required` |
| Signing members out everywhere | a `security_revision` bump, recorded by migration `20260923160000_bloem_org_session_revocations` |
| Organization's own address | `bloem_organization_domains` (`internal/orgdomains`) |
| Federated adult bridge | `internal/adultbridge`, `X-Bloem-Adult-Bridge-Secret`, `access_adult` (`internal/permissioncatalog/catalog.go`), `bloem_organization_adult_entitlements`, `bloem_profile_adult_access` |
| Capabilities | `GET /api/bloem/v2/capabilities` |

## For developers

- **API:** [organizations and administration](../bloem/api/organizations.md) (the
  administrator-pass exchange, organization and platform administration, domains and
  branding) and [apps and clients](../bloem/api/apps.md) (capabilities and identity). The behaviour that does not fit a schema is in the
  [wire reference](../bloem-api-reference.md#auth-model-account-viewer-and-administrative-authority).
  Silo's own authentication model is in [API contract](api-contract.md) and
  [external sign-in](external-sign-in.md).

### Signing an account out withdraws its device sign-ins

A device sign-in the account approved but no device has collected yet would
otherwise give that device a fresh session after the account was signed out.
Silo withdraws such approvals in every revocation (Silo #5327), and so does
every Bloem path that signs an account out everywhere:

- tenant member suspend, password reset and username or email change
  (`SessionRepository.RevokeAllByUserInTransaction`);
- the platform and organization "revoke every session" routes
  (`DELETE …/auth-sessions`, `BloemRevokeAllByUser`, `revokeOrganizationMemberAccess`);
- organization support's sign out everywhere (`adminpeople.Service.RevokeSessions`);
- an account becoming the shared preview account.

Each locks the account row, then takes the account's identities and withdraws
the approvals with Silo's own statement (`auth.BloemWithdrawDeviceSignIns`), then
revokes the sessions: the order Silo's revocation and a plugin uninstall take
them, which `TestEverySignInRowWriterKeepsTheLockOrder` lists. Household logins
reach Silo's own revocation through the account service, and disabling a main
account withdraws its logins' approvals in `bloem_household_revoke_sign_ins`.
Deleting an account or moving a profile away clears the approvals made by it or for
it. The tests use `internal/bloemtestdevice`.

### The native namespace and capabilities

Bloem keeps Silo's own `/api/v2` account login, profile picker, PIN unlock, token
refresh and administration. The native `/api/bloem/v2` namespace is a separate
additive boundary. Its discovery and administration surface exposes:

- public `GET /api/bloem/v2/capabilities`;
- public `GET /api/bloem/v2/server/identity`;
- authenticated `GET /api/bloem/v2/organizations`;
- administrative context exchange and management routes under `/api/bloem/v2/admin`;
- the native client surface in [how Bloem's native API is organized](bloem-client-surface.md).

The capability response is the source of truth. It advertises organization membership discovery and tenant-bounded media scope, beside the media types this
build serves and the feature tokens clients match against. This is an illustrative subset,
not an exhaustive token list; consult the runtime response and the
[wire reference](../bloem-api-reference.md#get-apibloemv2capabilities):

```json
{
  "api": "bloem/v2",
  "identity_schema": 1,
  "features": {
    "organization_memberships": true,
    "tenant_bounded_media_scope": true,
    "shared_device_pairing": false,
    "delegated_admin_roles": false
  },
  "media_types": ["movie", "series", "episode", "audiobook", "ebook", "manga"],
  "feature_tokens": [
    "playback_plan_v3",
    "neutral_playback_v3_contract_v1",
    "layout_aware_passthrough",
    "playback_route_diagnostics",
    "device_quirks_v1",
    "seek_reanchor_v1",
    "output_change_v1",
    "direct_stream_resume_v1",
    "plan_source_duration_v1",
    "declared_event_channels",
    "watch_document_v1",
    "device_pairing_v1",
    "progress_sync_v1"
  ]
}
```

`features` and `feature_tokens` are not two spellings of one list. `features` is the fixed
object of identity-model booleans this document has always published; `feature_tokens` is the
open, versioned allowlist a client matches against, and every later capability lands there.
Both grow additively. `organization_domains_v1` is one of the conditional tokens: it is
advertised when the domain and branding routes are mounted with both an account and an
administrator gate.
`organization_support_v1` is another: it is advertised when the organization support routes are
mounted with both gates, and `GET /api/bloem/v2/admin/organization/support-capabilities` says
which of them this server can serve.

Shared-device pairing and delegated administrative roles remain unimplemented and their
booleans remain false. The initial organization authority is the broad, structured
`organization_admin` role; organization administrators cannot upload, edit or activate Rego.
Clients must not infer features from version strings. `/api/v10/*` is not an alias and returns
404.

### Security invariants

- Account JWTs carry no organization authority.
- Legacy account requests ignore organization-selection headers and project into the account's
  own organization: its one active membership, which is the default organization for upgraded
  accounts.
- Administrative context JWTs live separately from account sessions, expire within 15 minutes
  (`auth.AdminContextTokenLifetime`), and bind exactly one Platform or Organization authority.
  They are signed with a domain-separated HS256 key derived from the base JWT secret using
  HMAC-SHA256 over `"bloem:admin-context:v1"` (`DeriveAdminContextSigningKey` in
  `internal/auth/admin_context.go`), so an account JWT can never validate as an administrative
  context token (or vice versa) while rotating the base JWT secret invalidates both.
  Browsers retain the token in memory only; persistent storage contains at most the selected
  non-secret context key. All three session lifecycle routes (`POST /api/bloem/v2/admin/session`,
  `POST /api/bloem/v2/admin/session/refresh`, and `DELETE /api/bloem/v2/admin/session` in
  `internal/api/handlers/bloem_admin_session.go`) require the caller's own live login session:
  API keys or sessionless credentials receive `401`, impersonated ("view-as") sessions receive
  `403 impersonation_forbidden`, and remote-playback handoff sessions receive
  `403 session_purpose_forbidden`. On each request, `AdminContextMiddleware.Authorize`
  (`internal/api/middleware/admin_context.go`) revalidates the login session, account standing
  and incarnation, live platform authority, active organization and membership status, and
  membership `security_revision` in one joined SQL round-trip (`Store.AuthorizeAdminContext` in
  `internal/tenancy/admin_auth.go`); a token without a login session is
  `401 tenant_session_required`, and a session that is revoked, expired, impersonated, another
  account's, or a remote-playback handoff is `401 authorization_state_stale`. Coarse
  `organizations.policy_revision` is decoupled from pass staleness so routine organization edits
  do not churn active passes, while `organization_memberships.security_revision` revokes passes
  immediately.
- Session checks are bound to the account the credential names. Since Silo #3140,
  Silo's `ActiveSession` takes that account, and so do
  Bloem's preview-aware lookups (`ActivePreviewSession`, `ActiveSessionAuthority` in
  `internal/auth/bloem_preview_principal.go`), which the auth middleware and the plugin router
  use, the administrative context middleware (`internal/api/middleware/admin_context.go`) and
  native video's login-session check (`internal/api/bloem_native_video.go`). A token whose
  login session belongs to another account is refused.
- Playback progress and stop belong to the acting profile, not just the account. Silo's
  `ownsPlaybackSession` (#3133) guards progress and stop, and Bloem's durable stop
  (`internal/api/handlers/bloem_playback_stop.go`) applies the same rule, so a sibling profile
  on the same account cannot stop another profile's playback
  (`TestBloemBridgeStopRefusesASiblingProfile`).
- Native organization-bound middleware takes selection only from validated session claims,
  then rechecks the current organization, membership, and security revision (plus policy
  revision where bound) before attaching tenant context.
- Missing, suspended, hidden, ambiguous, foreign or stale tenant state fails closed without
  disclosing whether a hidden organization exists.
- Organization listing occurs before selection. It returns only the account's active
  memberships in active organizations and omits owners, member counts and other
  organizations.
- Legacy account sign-in keeps the account ceiling for profile-less default-organization requests. A
  selected profile resolves its canonical access group from the profile's required
  organization-qualified assignment; a group from another organization never resolves.
  Deleting a non-default group reassigns its profiles to that organization's default group in
  the deletion transaction.
- Media visibility is bounded before catalog SQL runs. An organization may see its own folders
  and platform-owned folders with an active explicit entitlement. Ownership and entitlement
  establish availability only; access groups, profile restrictions, disabled-library settings
  and custom policy may narrow that set but cannot widen it.
- Missing tenant facts, stale revisions, unavailable entitlement state, policy errors,
  malformed or undefined decisions, and evaluation timeouts fail closed. Hidden, foreign and
  non-entitled resources are not disclosed.

### Clean setup

On a database with no users, migrations create one initializing default organization and an
unassigned platform security row. Initial setup performs one protected sequence:

1. create the account;
2. provision its active default-organization membership;
3. create the optional default profile with its organization identity;
4. atomically assign platform and organization ownership and activate the organization; and
5. create the session and tokens.

Setup runs inside Silo's `UserRepository.ClaimInitialSetup` transaction, which takes the
deployment-wide `InitialSetupAdvisoryLock` and re-counts accounts after acquiring it, so a
waiting contender finds the winner's account and gets `ErrSetupAlreadyComplete`. Silo's
`SetupInitialUser` then creates the account (marked `is_owner` and `break_glass`, with its
default-organization membership from Bloem's hook in `createUser`), the optional profile and the
login session in that one transaction. Two Bloem lines in it (`internal/auth/bloem_service.go`)
refuse a default profile on a store that cannot join the transaction and activate the first
account's ownership. A failure before commit rolls all of it back. The Bloem ownership
adapter and notification-decorated user store must preserve the transactional extensions;
unsupported backing stores fail closed, never emulate a separate commit. When a default
profile is requested, both account transaction entrypoints check the provider's
transactional capability before any account or membership insert or user-store lookup. This
prevents filesystem side effects from opening an unsupported SQLite store before the
PostgreSQL transaction rejects the request. The returned store's transactional writer is
still checked independently. Requests without a default profile keep their existing
provisioning behavior. Verify:

```sql
SELECT owner_account_id, policy_revision, ownership_resolution_required
FROM platform_security;

SELECT id, slug, status, owner_account_id, policy_revision, is_default
FROM organizations;

SELECT organization_id, account_id, status, legacy_role, security_revision
FROM organization_memberships
ORDER BY organization_id, account_id;
```

Exactly one default organization must exist. Its owner and the platform owner must be the
setup account; both organization and membership must be active. Protected activation accepts
only an enabled account whose legacy account role and organization membership role are both
`admin`; ordinary, disabled, invited or suspended accounts cannot win an ownership race.

### Account provisioning and login policy

Organization-specific account creation creates the membership and assigns the account a
default access group only in the selected organization. It must not silently add a
default-organization membership; an account holds at most one membership
(`organization_memberships_one_per_account`). The membership provisioner
can adopt the exact active, same-role row seeded by identity creation in the same transaction;
it cannot reactivate an invited or suspended row, change its role, or increment its revisions
as a side effect. Organization provisioning uses `FOR NO KEY UPDATE`
(`internal/auth/bloem_account_provisioner.go`): concurrent seeded memberships already hold
foreign-key `KEY SHARE` locks, so upgrading both to `FOR UPDATE` would deadlock. Provisioning
does not change organization keys, and competing organization updates remain serialized. No
transaction retry substitutes for that lock compatibility.

Password-login responses resolve the authenticated account's own organization viewer
policy (its active organization, or the initializing default organization under legacy
compatibility) before reporting `download_allowed` and the group-masked permissions (v2
`Account.permissions`), which Silo's `effectiveAccountPolicy` computes.
The login request cannot select a tenant through headers or an ambient profile context: two
Bloem lines in Silo's `AuthHandler.Login` bind the account's own tenant
(`bloemLoginPolicyContext`, `internal/api/handlers/bloem_login_policy.go`) before Silo's line
runs. Missing viewer authority marks the context with `access.RequireTenantPolicy`, so
`access.EffectivePolicyForUser` fails closed instead of falling back to the no-group policy:
the response reports no downloads and no permissions, without preventing account login for
administrative-context selection. This response is informational: later resource requests
still enforce their own authority. `TestBloemLoginReportsTheAccountGroupPolicyDB` drives the
real login against Postgres; `TestBloemLoginPolicyUsesAuthenticatedAccountTenant` covers each
way the tenant can be refused.

The account-password capability and mutation routes preserve profileless account
administration. A selected profile first resolves tenant authority, then passes the shared
ownership/PIN viewer guard.

Logout revokes a login session, not an API key. The shared handler refuses API-key or
sessionless claims before invoking session revocation; a valid account session keeps
self-logout. Invitation acceptance hides unknown, expired,
revoked and consumed invitations behind `404 not_found`; a pending invitation's
duplicate-account conflict remains `409 already_used`.

### Sessions an organization revoked

An organization administrator's "revoke all sessions"
(`internal/api/handlers/bloem_org_session_revocation.go`) bumps the membership's
`security_revision`, which stales every membership-bound token (administrative contexts,
tenant-bound v2 sessions) at its next check, and revokes the
account's login sessions too. An account that is not a member of that organization is left
alone: one tenant's administrator must not sign another tenant's member out.

An account-login session that started before its organization revoked the account can no
longer select that organization's profiles. The trigger on `organization_memberships` (from
migration `20260923160000_bloem_org_session_revocations`) records the revocation time per
account and organization whenever `security_revision` rises and status and role stay the same.
That covers an administrator's "revoke all sessions", initial ownership activation and some
access edits. An account belongs to one organization, so such a session cannot load any
profile. The viewer-access gate ends the session and answers `401` with reason
`session_invalid` (`apimw.ErrSessionRevokedByOrganization`,
`internal/api/middleware/bloem_viewer_session.go`), which `/api/v2` answers as
`session_expired`. Its refresh is then refused because the session is revoked, and the client
signs in again. Callers that resolve a viewer outside the gate still see
`access.ErrProfileNotFound`, because the refusal wraps it. Only sessions are checked: an API
key has no `auth_sessions` row. See `internal/api/bloem_org_session_revocation.go`.

### Organization domains at sign-in

A sign-in on a domain registered to another organization is refused before a session exists
(`409 wrong_organization_domain`, "This account signs in at https://<primary domain>."). The
address falls back to the server's public address when the account's organization has no
primary domain, and an organization without a domain is let in on the public address's host
even when that host is registered to the default organization, so the refusal never names the
address that refused. It is 409, not 403, because `/api/v2` renders a 403 at sign-in as
`permission_denied`, which the sign-in page reports as a disabled account. Requests on
unregistered hosts (IP addresses, LAN names) and impersonation sessions are not refused. A
sign-in or sign-out through the OAuth provider stays on the domain it started on, so each
domain's callback (`/api/v2/auth/oauth/<installation>/callback`) and its `/login` (post-logout redirect) must be
registered at the provider. A domain never grants or narrows access: the tenant middleware
takes the organization from the account or session whatever host the request arrived on. The
platform routes are `/api/bloem/v2/admin/platform/tenants/{id}/domains` and
`/api/bloem/v2/admin/platform/tenants/{id}/branding`, advertised by `organization_domains_v1`
([organization domains and branding](bloem-organization-domains.md)).

### Upgrade behavior

An upgrade with exactly one enabled legacy administrator automatically assigns that account
as platform and default-organization owner. Disabled admins do not create ambiguity. Existing
users receive active memberships, profiles keep their IDs and policy fields, and existing
access groups and profiles attach to the default organization. Unassigned profiles are
backfilled to their organization's default group, after which every profile has exactly one
canonical group. Existing media folders become platform-owned and the default platform catalog
is materialized as active default-organization entitlements, so upgraded users keep their
prior library visibility.

When several enabled legacy administrators exist, migrations deliberately set
`ownership_resolution_required=true`, leave both owners null, and keep the default
organization initializing (`20260812190000_tenant_identity_foundation`). Account login and profile
switching remain available; native organization-bound requests do not.

#### Resolve multiple-admin ambiguity

Back up the database, stop write traffic, and choose one enabled legacy admin after
out-of-band identity verification. In one `psql` transaction, substitute the chosen integer
account ID for `CHOSEN_ACCOUNT_ID`:

```sql
BEGIN;

SELECT id, username, email, enabled, role
FROM users
WHERE id = CHOSEN_ACCOUNT_ID
FOR UPDATE;

SELECT singleton, owner_account_id, ownership_resolution_required
FROM platform_security
FOR UPDATE;

SELECT id, owner_account_id, status, is_default
FROM organizations
WHERE is_default
FOR UPDATE;

UPDATE platform_security
SET owner_account_id = CHOSEN_ACCOUNT_ID,
    ownership_resolution_required = false,
    policy_revision = policy_revision + 1,
    updated_at = now()
WHERE singleton
  AND owner_account_id IS NULL
  AND ownership_resolution_required;

UPDATE organizations
SET owner_account_id = CHOSEN_ACCOUNT_ID,
    status = 'active',
    policy_revision = policy_revision + 1,
    updated_at = now()
WHERE is_default
  AND owner_account_id IS NULL
  AND status = 'initializing';

UPDATE organization_memberships AS membership
SET status = 'active',
    legacy_role = 'admin',
    security_revision = security_revision + 1,
    updated_at = now()
FROM organizations
WHERE organizations.is_default
  AND membership.organization_id = organizations.id
  AND membership.account_id = CHOSEN_ACCOUNT_ID;

COMMIT;
```

Abort rather than commit unless the chosen user is enabled, has legacy role `admin`, both
protected updates affect exactly one row, and the membership update affects exactly one row.
Re-run the verification queries afterward.

### Rollback

> Several Bloem migrations are forward-only and refuse `Down` (for example
> `20261026003000_bloem_account_policy_on_users.sql`), so a deployment rolls back by
> restoring a backup taken before the migration.

Rollback is allowed only before operators or later phases start writing non-default
organizations, organization-specific profile group assignments, resource ownership, or
entitlements that the earlier schema cannot represent. Take a tested backup, stop Bloem, and roll back
the application binary and schema together. Keeping a new binary against the old schema is
unsupported.

From a matching source checkout with the deployment environment file:

```sh
make migrate-status ENV_FILE=/path/to/deployment.env
make migrate-down-to VERSION=20260812163547 ENV_FILE=/path/to/deployment.env
```

The complete rollback crosses the access-group and resource-tenancy migrations before
removing `platform_security`, `organizations`, `organization_memberships`, and the additive
organization/profile group columns. It restores the global access-group name constraint. It
does not change legacy users, profiles, account-level access-group assignments, passwords,
sessions or watch state. Verify those legacy counts and sampled rows before starting the
previous binary. Do not use this rollback after the representability boundary above has been
crossed; restore the tested backup instead.

### Release gate

Before enabling native tenant administration in an environment:

1. run migration up/down/up tests on a disposable database;
2. run the account-login compatibility suite for setup, login, profile list, PIN unlock, admin
   projection and refresh;
3. confirm legacy account login tokens do not acquire administrative-context authority;
4. confirm every native organization/platform administrative route requires the matching
   short-lived context and advertises only implemented features;
5. resolve ownership ambiguity, if present; and
6. keep the pre-migration backup until the rollback window is explicitly closed.

The OPA composition, database acceptance, exact local commands and failure response guidance
are in [OPA tenant authorization](opa-tenant-authorization.md).

### Federated adult bridge boundary

The federated adult bridge (`internal/adultbridge`, `internal/api/handlers/bloem_adult_bridge.go`,
migration `20261209000000_bloem_adult_bridge.sql`) enforces a strict four-tier default-deny
boundary in order (`EvaluateAccess` in `internal/adultbridge/gate.go`):

1. **Tier 1 (platform):** `BLOEM_ADULT_INTERNAL_URL`, `BLOEM_ADULT_PUBLIC_ORIGIN` (`https://`,
   or `http://localhost` / `http://127.0.0.1` for local development, with no path, query,
   fragment or credentials), and `BLOEM_ADULT_BRIDGE_SECRET` (at least 32 bytes) must all be
   valid.
2. **Tier 2 (organization):** `bloem_organization_adult_entitlements.enabled = true`, managed
   exclusively by platform administrators on
   `/api/bloem/v2/admin/platform/organizations/{id}/adult-entitlement`. Absent rows fail closed.
3. **Tier 3 (account/plan):** the account's effective policy must include `access_adult`
   (`internal/permissioncatalog/catalog.go`, excluded from `DefaultUserPermissions`, preview
   policies, and browse-only policies) and must not be preview-only or playback-denied.
4. **Tier 4 (profile):** the caller must hold an interactive account access token
   (`TokenTypeAccess` and `IsOwnLoginSession()`, rejecting API keys, impersonation and
   remote-playback sessions), on a non-child profile with no `MaxContentRating` or
   `MaxAdvisoryAge`, with a PIN configured, interactive PIN proof (`X-Profile-Token`, verified
   non-skipped PIN scope, or rate-limited PIN submission on launch), explicit opt-in, and
   recorded age confirmation in `bloem_profile_adult_access`.

Launches issue a single-use 30-second (max 60-second) 32-byte base64url ticket in a URL
fragment (`{public_origin}/sso#ticket=<token>`) so tickets stay out of query strings and proxy
logs. Server-to-server routes `/api/bloem/v2/adult/internal/{exchange,introspect,revoke}`
authenticate exclusively via constant-time `X-Bloem-Adult-Bridge-Secret` verification,
re-evaluate all four tiers live, and enforce `unlocked_rev` matching for instant revocation on
opt-out or explicit lock. Both database tables carry fail-closed backup/restore rules
(`internal/backup/bloem_classification.go`), and profile moves delete
`bloem_profile_adult_access` (`internal/userstore/pgstore/bloem_profile_move.go`). See
[How the federated adult bridge works](bloem-adult-bridge.md) for the complete protocol and
test matrix.

### Native Live TV and Xtream authority

Live TV administration is distinct from organization/platform administrative context. It
requires authenticated account authority, the acting-administrator gate, the account's
selected primary profile and any required PIN proof. General profileless account
administration does not imply profileless Live TV access. Signed delivery proofs cannot
create providers or manage guides.

[Xtream integration](xtream-live-tv.md) keeps provider credentials encrypted with
tuner/origin binding and no plaintext fallback. Only fixed live/XMLTV endpoints are
requested; redirects and provider-supplied alternate source/artwork URLs are refused. The
server keeps opaque channel references and feeds encoders through owned pipes, not
credential-bearing URLs. UI writes capture account/profile/PIN identity and require explicit
reconciliation after uncertain outcomes, never replay. `xtream_supported` is installed
support, not a grant or proof of encryption readiness.

Mounted authority, storage and encoder regressions are tests of the server's own rules.
They do not certify actual provider playback or every browser. No authorization or
secret-disclosure rule was relaxed for CI.

### Native seasonal delivery and events authority

`seasonal_viewer_v1` identifies the authenticated native `/ambience` route only when all
required resolvers are mounted. It requires a verified profile in the current active tenant.
A verified legacy viewer in the initializing default organization may receive public packs
during Silo-compatible switching; this does not activate that organization or permit
organization-targeted packs. Public packs and current-organization packs are filtered with
active membership in the same database read as their contents. Public login branding and the
public `GET /api/bloem/v2/ambience/public` (the deployment-wide packs that the web app's
signed-out seasonal layer reads) never include organization-targeted packs.

The Bloem v2 events adapter captures the original authenticated principal and resolved tenant
in the ticket store's optional, server-owned `SocketIdentity.AuthorityBinding`
(`internal/api/handlers/bloem_socket_authority.go`). The contextless upgrade and periodic
checks revalidate that same session, account incarnation, organization, membership,
revisions, profile ownership, role, device and impersonator. They cannot choose a new tenant.
Shared single-use consumption, origin, protocol, expiry, PIN, access fingerprint and
revocation checks remain in force. Ordinary Silo-compatible account/OAuth JWTs omit device
identity. When such a legacy session delegates a ticket, the adapter captures the stored
session device once and compares it on every later check. Explicit tenant or device claims
never use this fallback, and client headers cannot change the captured device. Unbound older
tickets fail closed. The binding is not accepted from or exposed to clients.

Playback-control v2 tickets use the same Bloem authority adapter. Authenticated ticket
creation captures the original tenant; the public WebSocket upgrade restores and revalidates
that binding before the shared handler checks playback session, profile and installation
ownership. The shared handler's periodic checks use the same validator. Resolving a fresh
tenant from only the account and profile could retarget authority; accepting the request
without tenant context instead rejects otherwise valid control tickets. Neither is permitted.
The wire protocol, one-use ticket consumption, Origin checks, PIN verification, access
fingerprint, ownership and revocation rules remain unchanged.

Disposable rebuilt-browser acceptance received a real v2 events `hello` and kept the socket
healthy for 18 seconds, beyond its 15-second authority recheck. The same run completed
home/seasonal HTTP reads without runtime errors. Current-organization seasonal delivery and
exclusion from public branding also passed; foreign-tenant and concurrent retargeting
exclusion are covered separately by database regressions.

Technical pages:

- [Multitenant administration](multitenant-administration.md): the Platform and Organization
  admin contexts, and how Silo clients resolve an organization.
- [OPA tenant authorization](opa-tenant-authorization.md): tenant facts, the policy engine
  and SQL scope reads.
- [Resource tenancy foundation](resource-tenancy-foundation.md): resource owners, grants and
  the starting set.
- [Delivery boundary enforcement](delivery-boundary-enforcement.md): access rechecked when
  video and rows leave the server.
- [Organization domains and branding](bloem-organization-domains.md).
- [How organizations work](bloem-organizations.md) and
  [how Bloem's native API is organized](bloem-client-surface.md).
- [How the federated adult bridge works](bloem-adult-bridge.md): the four-tier
  default-deny gatekeeper, `#ticket=` SSO launch, and `unlocked_rev` revocation.

The pictures are SVG files under `images/security-foundation/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
