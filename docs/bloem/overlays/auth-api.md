# Bloem overlay: Authentication API

This overlay covers Silo's [`docs/auth-api.md`](../../auth-api.md), which stays exactly as Silo wrote it.

Silo's authentication page explains how people sign in, how passwords and login
sessions work, and how the server protects them. Bloem signs people in the same
way: a person signs in to the account, then picks a profile, and a profile has no
sign-in of its own. Bloem differs where it has something Silo does not:
organizations.

![Three things Bloem adds to signing in: the domain check that refuses a sign-in on another organization's domain and names where to sign in, a provider sign-in that stays on the domain it started on, and a sign-in its organization revoked, which ends so the app asks to sign in again](../../architecture/images/overlay-auth/sign-in-additions.svg)

## What Bloem changes

- **Every account belongs to one organization.** Creating an account also makes it
  a member of an organization.
- **Each organization signs in on its own address.** An organization can be served
  on its own domain. Signing in on another organization's domain is refused, and
  the message says where to sign in instead. An organization without a domain
  signs in at the server's public address. A sign-in or sign-out through the
  sign-in provider (Authentik) stays on the domain it started on. A domain decides
  how Bloem looks, never what someone may see.
- **A sign-in its organization revoked ends.** When an organization revokes an
  account, a sign-in that started before that is ended, and the app asks the
  person to sign in again.
- **Provider group rules stay inside one organization.** Silo's group mapping
  (`getAdminPluginGroupMapping` and its siblings) is a platform administrator's
  setting, and it names access groups by ID. In Bloem every access group belongs
  to an organization, and the database refuses to put an account in another
  organization's group. A rule that names such a group leaves the account where it
  is: the sign-in still succeeds, and the account is marked pending and retried by
  the hourly pass. An account the provider creates while the rules are on joins
  the organization of their fallback group, unless the sign-in names an
  organization. Leave the mapping off unless one organization owns every account
  the provider signs in.
- **Bloem's own password work waits its turn.** When the server is too busy to
  check or store a password, Bloem's own account routes answer "try again
  shortly", as Silo's do.

## Words used in the code

| On this page | In the code and API |
| --- | --- |
| The domain check | `auth.SignInDomainCheck`, `orgdomains.Directory.SignInCheck`, refusal `409 wrong_organization_domain` |
| A provider sign-in staying on its domain | `orgdomains.Directory.OAuthBaseURL`, `auth.OAuthHandler.SetRequestBaseURL` |
| A sign-in its organization revoked | `apimw.ErrSessionRevokedByOrganization`, answered `401 session_invalid` (`session_expired` on `/api/v2`) |
| Waiting their turn | Silo's admission limit, `internal/auth/passwordhash` |
| A rule naming another organization's group | trigger `users_access_group_organization`, `users.access_group_assignment_pending` |

## For developers

### Section by section

---

**Location:** section “Login sessions on v2”, subsection “Access tokens after a role
change”, at its end. **Bloem adds:**

#### A sign-in its organization revoked

An organization-scoped session revocation bumps the membership's
`security_revision`, which stales every token carrying that revision. An
account-login session (`auth_sessions.profile_id IS NULL`) carries none and picks
its profile per request with `X-Profile-Id`. The trigger from migration
`20260923160000_bloem_org_session_revocations` records the revocation time per
account and organization, and the viewer resolver
(`internal/api/bloem_org_session_revocation.go`) refuses a profile selection by a
session created before it.

That refusal ends the session and the viewer-access
gate answers `401 session_invalid` (`session_expired` on `/api/v2`), the answer of
any ended session (`internal/api/middleware/bloem_viewer_session.go`). The
session's refresh is then refused as revoked, which is the answer clients sign
out on; answering `404 "Profile not found"` instead would leave the session alive, and
the web app would keep refreshing it and show a broken home page with no sign-in
prompt. The refusal, `apimw.ErrSessionRevokedByOrganization`, still wraps
`access.ErrProfileNotFound`, so callers outside the gate keep refusing the
profile. Only sessions are checked: an API key has no `auth_sessions` row.

---

**Location:** section “Sign-in rate limits”, subsection “When the server is too
busy to check a password”, after the paragraph beginning “The refusal is `503`
with `Retry-After: 1`…”. **Bloem adds:**

Bloem's own password hashing and checks run under Silo's admission limit
(`internal/auth/passwordhash`). Creating a member account in an organization
(`internal/api/handlers/admin_tenant_members.go`) and creating an account through
the storefront's platform routes (`bloem_platform_accounts.go`) answer a busy
refusal with Silo's `503 service_unavailable` and `Retry-After`. The
account-password re-check before an organization ownership transfer also runs
under the limit, but any failure there, busy included, answers
`503 tenant_unavailable` without `Retry-After`. Setup,
signup and invitation acceptance run Silo's handlers unchanged, on `/api/v2`, and
answer as described above.

---

**Location:** section “External sign-in”, subsection “OAuth sign-in flows”, after
the last paragraph of the subsection. **Bloem adds:**

#### Organization domains at sign-in

Each organization can be served on its own domains
([organization domains](../../architecture/bloem-organization-domains.md);
`internal/orgdomains`, migration `20261101055208_bloem_organization_domains`,
capability `organization_domains_v1`). A domain decides presentation, never
access: an account belongs to one organization, and the tenant middleware takes
that organization from the account or session, whatever domain the request
arrived on.

**The domain check.** Every sign-in ends by creating a session, and
`Service.SetSignInDomainCheck` puts `Directory.SignInCheck` in front of the
session repository (`internal/auth/bloem_sign_in_domain.go`). When the request's
domain is registered to another organization than the account's, the sign-in is
refused before a session exists with `auth.OrganizationDomainError`. Password
sign-in (`/api/v2` `login`) answers
`409 wrong_organization_domain`, "This account signs in at
https://<primary domain>." (`internal/api/handlers/bloem_sign_in_domain.go`); the
address is the server public URL when the account's organization has no primary
domain. `/api/v2` renders it as `conflict`, and the sign-in page shows the detail.
It is 409, not 403, because v2 renders a 403 at sign-in as `permission_denied`,
which the sign-in page reports as a disabled account. An organization without a
domain signs in at the server public URL, and its accounts are let in on that
URL's host even when the host is registered to another organization. Requests on
unregistered hosts (IP addresses, LAN names) and impersonation sessions are never
refused.

**Provider sign-in and sign-out.** A web sign-in through an OAuth provider
(Authentik) stays on the organization domain it started on: the provider sends the
browser back to that domain's callback, and the browser finishes on that domain's
completion page, where its cookies are (`Directory.OAuthBaseURL`, installed with
`auth.OAuthHandler.SetRequestBaseURL`). A provider sign-out started on an
organization domain returns the browser to that domain's `/login`. So each domain
needs, at the provider, its callback
`https://<domain>/api/v2/auth/oauth/<installation>/callback` and, when provider
sign-out is on, `https://<domain>/login` as a post-logout redirect URI. On any
other host the flow keeps the public URL and bounces there, as Silo's text above
describes. `internal/auth/oauth_handler.go` is a declared seam for this: one field
and five call sites (the public-origin check, the callback address, the completion
page twice, and the sign-out's return address).

Limits: an app's (native) sign-in through a provider keeps the public URL; a
provider sign-in refused on another organization's domain gets the OAuth handler's
generic failure, not the address message; and a device-code sign-in creates its
session through the device login service, so the domain check does not see it.

---

**Location:** section “Ordinary v2 authentication”, the paragraph beginning “Invited
signup commits invite consumption…”. **Bloem replaces** it with:

Invited signup commits invite consumption and account creation together. With the
PostgreSQL profile provider, the optional default profile joins that transaction.
The transaction rechecks public-signup and local-password policy while holding
the settings mutation lock. If disabling signup commits first, the in-flight
signup is refused without creating an account or spending the invite.
Both transactional account entrypoints check provider support before inserting an
account, provisioning membership or opening a profile store. Nil, unsupported and
SQLite providers cannot create a default profile through those transactions
(`ErrTransactionalProfileUnavailable`); rejection does not create SQLite files.
PostgreSQL and the notification decorator preserve transactional support. Profileless requests
keep their existing behavior; no cross-store transaction or backend conversion is implied.

---

**Location:** section “Ordinary v2 authentication”, after the paragraph beginning
“Apple and Android adoption must be verified against each client's…”. **Bloem adds:**

#### Password resets and account policy

Upstream account password-reset links and temporary-password flows are described
in [password resets](../../architecture/password-resets.md). The setup owner flag
belongs to the account; it does not replace Bloem organization ownership or
primary-profile authority. Account policy lives on `users`, as in Silo; an organization membership only links the account to
its one organization. Bloem keeps its organization-scoped session revocation and
carries those Silo account fields through its own service integration. See
[adapter boundaries](../../architecture/bloem-upstream-adapters.md).

#### Tokens bound to their session's account

Silo (#3140) binds a
token to its session's account: `ActiveSession` takes the account the
credential names. Bloem's own session lookups pass that account too:
the preview-aware `ActivePreviewSession` and `ActiveSessionAuthority`, the
middleware's `sessionAuthority`, the native-video session check
(`ActiveSessionRole`) and the tenant administrative context. So the
plugin router, preview, tenant-admin and native-video paths keep Silo's
binding.

#### Credential checks and network identity

Linking a network-only identity provider, such as the Tailscale provider,
retains the account's local password. A confirmed refusal by an enabled network
provider can still block local sign-in except for a break-glass account; a
later positive provider check clears that refusal. An installation with OIDC
or LDAP bindings follows the external-provider password policy instead.
See [external sign-in](../../architecture/external-sign-in.md) for the upstream
policy and [native auth authority](../../bloem-api-reference.md#auth-model-account-viewer-and-administrative-authority)
for Bloem's account, viewer and administrative boundaries.

Native-storage management requires the existing signed administrative context
and rechecks current session/resource authority. Source ownership is separate
from organization membership and source-use entitlement. Read the
[storage architecture](../../architecture/bloem-native-storage.md) for the
tenancy checks; successful deployment probes are not proof of provider
admission.

### Related pages

- [Organization domains](../../architecture/bloem-organization-domains.md): how a
  domain picks its organization, branding and email links, and how to add one.
- [How organizations work](../../architecture/bloem-organizations.md).
- [Security foundation](../../architecture/bloem-security-foundation.md): session
  revocation.
- [Writing Bloem documentation](../documentation-workflow.md#overlays): how an
  overlay is written and kept up to date.
- Index: [Bloem documentation](../README.md).

The picture is drawn by `scripts/bloem/pictures/overlay_auth.py` into
`docs/architecture/images/overlay-auth/`. Redraw it there, not by hand.
