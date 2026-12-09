# How library ownership and grants work

Resource tenancy is a Bloem addition: Silo has no resource owners, organizations or grants, and
every library belongs to the whole server. This page explains it in plain language; the technical
rules, the checking queries and the rollback boundary are in the [For developers](#for-developers)
section.

Every library and plugin in Bloem has an owner, and an organization may only use
the libraries it owns or the platform has granted it. Plugins are different for now:
every enabled plugin serves the whole server, whatever grants say (see
[Plugins are server-wide](#plugins-are-server-wide)). This page walks through who owns
what, how grants work, the starting set a new organization receives, what happens
to a library added later, what a member may change on a platform library, and why
rolling back is limited once an organization owns something.

## Who owns a library

![The platform owns Movies, Series and Kids; the default organization, Riverside Club and Harbour Hotel each hold grants to some of them; Riverside Club also owns Club matches, which no one else can be granted](images/resource-tenancy-foundation/owners.svg)

1. **Every library has exactly one owner**: the platform, or one organization. The
   same goes for every installed plugin.
2. **A platform library** is added by a platform administrator. No organization sees
   it until it holds a **grant** for it.
3. **An organization's own library** is visible only to that organization. It is
   never granted to anyone else.
4. **A grant** is active, suspended or revoked. Only an active grant lets the
   organization use the library. A revoked grant stays on record as history, and an
   organization holds at most one live grant per library. A platform administrator
   can list all platform libraries with each organization's grant state, grant a
   platform library to an organization, or revoke one from it. Revoking a grant
   also clears stale references to that library from that organization's groups,
   member overrides, invitations and profiles without widening anyone's access.

The libraries an organization owns plus the platform libraries it holds active
grants for are its **ceiling**. A plan, a group or a profile can narrow it but never
reach past it ([how organizations work](bloem-organizations.md)). When a plan that
selects "all libraries" dynamically is applied to an organization, Bloem resolves it
only to that organization's own enabled libraries and the enabled platform libraries
it is entitled to, never another organization's private libraries.

Organizations come by their own libraries through native storage: an organization
administrator adds a storage source and creates a library there, and the library
belongs to that organization ([native storage](bloem-native-storage.md)).

## The starting set

![Version 1 of the starting set held Movies, Series and Audiobooks; version 2, now active, holds Movies and Series, and Documentaries joined it when it was added. Riverside Club, created under version 1, keeps all three of its libraries; Harbour Hotel, created after Documentaries was added, gets it](images/resource-tenancy-foundation/starting-set.svg)

1. The platform keeps a **starting set**: a list of platform libraries and plugins
   that every new organization receives.
2. The starting set has **versions**. One version is active at a time.
3. When an organization is created, whether by a platform administrator or by the
   storefront, Bloem grants it everything in the active version, in the same step.
4. A platform library added later **joins the active version**. A deleted library
   **leaves every version**. Nothing else changes a version once it exists.
5. Moving to a newer version changes only what later organizations receive. Grants
   already made stay as they are.

Version 1 of the starting set holds every library and plugin the server had when
organizations were introduced, and the default organization is granted all of them. The
platform libraries added since then are in the active version too.

## Libraries added later

Silo's API, which the admin web app and apps built for Silo use, adds libraries and
plugins without naming an owner. A new library is handled like this:

1. it is owned by the platform;
2. the default organization is granted it straight away;
3. it joins the active version of the starting set, so organizations created
   afterwards get it too. Organizations that already exist, other than the default
   one, get it only if someone grants it.

A new plugin is granted to the default organization but does not join the starting
set. Nobody can use Silo's API to make an organization own something, and an
organization's own library, made through native storage, never joins the starting
set.

## Plugins are server-wide

Plugins have owners and grants in the database, but nothing checks the grants yet.
Every member of every organization can reach an enabled plugin's pages, settings and
events, whether or not their organization holds a grant for it. The grants are a
record kept for later, not a boundary: don't rely on withholding a plugin from an
organization. A plugin that must not serve some organizations has to check the
viewer itself, or stay disabled.

## What a member may change on a platform library

Some things belong to a file itself, not to whoever watches it: the manual skip
markers (intro, credits, recap, preview), the subtitle tracks stored for the file,
and subtitle timing corrections. A platform library is one set of files shared by
every organization granted it, so a change there reaches all of them.

On a platform library only a platform administrator may set or clear manual skip
markers, upload or delete a stored subtitle track, correct a subtitle's timing, or
align a subtitle to the audio. Everyone else gets "permission denied". Members keep
all of these on their own organization's libraries, as on a plain Silo server.
Asking for an AI subtitle stays open to members on any library they can watch;
a daily limit per account bounds AI translation.

## Checking and rolling back

Read-only database queries confirm the rules: one platform owner, an owner for every
library and plugin, and a grant to the default organization for every platform
library. They are listed in the [For developers](#for-developers) section.

Before any organization owns a library, the change that introduced owners can be
undone with an ordinary schema rollback. Once one does, it cannot: rolling back
would lose who owns what. The only way back then is the previous application image
together with the database snapshot taken before the deployment.

## Who can change what

| Who | What they manage |
| --- | --- |
| Platform administrator | Platform libraries and plugins, and granting or revoking platform libraries for any organization. Manual skip markers, stored subtitle tracks and subtitle timing on platform libraries. |
| Organization administrator | Their organization's own libraries, through native storage. Suspending, restoring or withdrawing grants already made to their organization. |
| Bloem itself | Granting the starting set to a new organization. Granting a new platform library to the default organization and adding it to the active version of the starting set. Taking a deleted library out of every version. |
| Whoever runs the database | A new version of the starting set, and making it active. Taking a library out of the starting set without deleting it. There is no console screen for either. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Owner | a `resource_owners` row, of kind `platform` or `organization` |
| Library, plugin | `media_folders`, `plugin_installations` (each a "root"), with `owner_id` |
| Grant | an `organization_entitlements` row: `active`, `suspended` or `revoked` |
| Platform grant and revoke | `ListPlatformLibrariesForOrganization`, `GrantPlatformLibrary`, `RevokePlatformLibrary` (`internal/resourcetenancy/platform_org_libraries.go`), served on `/api/bloem/v2/admin/platform/organizations/{id}/libraries` and `/{folder_id}` |
| Starting set | the organization-creation default bundle, `entitlement_bundles` with `is_organization_creation_default`, named `default-platform-catalog` |
| Version of the starting set | a bundle revision: `entitlement_bundle_versions`, members in `entitlement_bundle_members`, `active_revision` |
| Granting the starting set | `tenancy.GrantDefaultBundleInTransaction`; `resourcetenancy.Materializer.MaterializeDefaultBundle` for an existing organization |
| Dynamic plan libraries | `resolveMaterializedPolicyForOrganization` (`internal/entitlements/template_store.go`), scoped to the target organization's owned and entitled enabled libraries |
| Added through Silo's API | a compatibility-created root, granted by trigger with `granted_by_service='resource-root-compatibility'` |
| Joining the starting set | the deferred constraint trigger `media_folders_join_starting_set` (`bloem_add_media_folder_to_starting_set()`) |
| Leaving it on deletion | `entitlement_bundle_members_media_folder_fkey`, `ON DELETE CASCADE` |
| Code | `internal/resourcetenancy`, `internal/tenancy` |

## For developers

- **API:** organizations' libraries and grants are on the
  [organizations and administration](../bloem/api/organizations.md) page
  (`/api/bloem/v2/admin/organization/libraries`, `/entitlements/{folder_id}`, and
  the platform grant/revoke routes
  `/api/bloem/v2/admin/platform/organizations/{id}/libraries` and `/{folder_id}`).
  The policy side is in [OPA tenant authorization](opa-tenant-authorization.md).

Migration `20260813090000_resource_tenancy_roots.sql` establishes Bloem's first
resource-isolation boundary. The migration itself does not enable
organization-private resource creation, add public API fields, or activate row-level
security.

### Invariants

- `resource_owners` contains exactly one `platform` owner.
- Each organization has at most one `organization` owner (created by the
  `organizations_create_resource_owner` trigger).
- `media_folders.owner_id` and `plugin_installations.owner_id` are non-null and
  reference a typed owner.
- Roots that existed before the migration are platform-owned.
- An organization-owned root can be accessed only by that exact organization.
- A platform-owned root is visible to an organization only through an active, typed
  row in `organization_entitlements` (`entitlement_kind` `library_access` or
  `plugin_availability`; `root_kind` `media_folder` or `plugin_installation`).
- An entitlement cannot target an organization-owned root because its
  `(root_owner_id, root_owner_kind)` foreign key requires owner kind `platform`.
- Composite foreign keys prevent a media-folder or plugin entitlement from naming a
  root whose stored owner differs from `root_owner_id`.
- Only one active or suspended entitlement may exist for an organization/root.
  Revoked rows remain as history.

Repository checks enforce these invariants for libraries (`media_folder` roots)
before OPA. OPA may narrow access, but it cannot manufacture an owner or entitlement.
Plugin roots are the exception: nothing calls `RequireAccess` with
`RootPluginInstallation`, and plugin settings, plugin-content pages and assets, event
dispatch and notification channels select installations without an organization
predicate. `plugin_availability` rows are bookkeeping, not an enforced boundary.

### Shared per-file writes on platform libraries

The v2 services that write per-file state are wrapped in `wireBloemV2`
(`internal/api/bloem_shared_file_writes.go`): `Markers` (`SetMarkers`, `ClearMarker`),
`SubtitleUploads`, `ViewerSubtitleDelete` and `SubtitleSync`
(`RequestStoredSubtitleSync`, `SetStoredSubtitleTiming`, `StartSubtitleSync`,
`SetSubtitleSyncTiming`). When the request has an organization and the target file's
`media_folders.owner_id` is the platform owner
(`resourcetenancy.Store.MediaFilePlatformOwned` / `StoredSubtitlePlatformOwned`), the
write proceeds only for an acting admin whose account is a platform admin
(`auth.PlatformAdminAuthorizer`); anyone else gets `403 permission_denied`. An item
target is resolved to its file through the service's own read. Requests without an
organization, and files of organization-owned libraries, are not checked. Provider
subtitle downloads, AI subtitle jobs and cancelling an AI job are not wrapped.

### Default platform catalog

The migration creates the active organization-creation bundle
`default-platform-catalog` at revision 1. Revision 1 contains every root found
during the migration. The default organization receives one explicit active
entitlement per member, with `granted_by_service` set to
`resource-tenancy-migration`.

A bundle revision changes in two ways only, both since
migration `20261110123408_bloem_library_starting_set.sql`:

- A platform-owned `media_folders` row joins the active revision of the
  creation-default bundle when its creating transaction commits. The
  `media_folders_join_starting_set` constraint trigger is `DEFERRABLE INITIALLY
  DEFERRED` and reads the row again at commit, so a library the same transaction
  hands to an organization (`nativestorage.LibraryLocations.AttachCreationTx`) stays
  out, as does one deleted in that transaction. Plugin installations never join on
  their own.
- A deleted library's rows go from every revision:
  `entitlement_bundle_members_media_folder_fkey` is `ON DELETE CASCADE`.

The migration adds every platform library missing from the active revision.
A revision therefore does not record exactly what an organization received when it
was created; that record is the organization's `organization_entitlements` rows and
their `source_bundle_revision`. Changing `active_revision` does not rewrite
entitlements previously materialized from an older revision. Creating an
organization applies the active creation-default bundle in the creating transaction
(`tenancy.GrantDefaultBundleInTransaction`, called by platform organization creation
in `internal/tenancy/admin_store.go` and by tenant provisioning in
`internal/tenancy/tenant_provisioning.go`), so a new organization starts with the
bundle's platform libraries and plugins. The grantor is the creating administrator's
account, or the service `organization-creation` when no account made it. A tenant
that provisioning adopts again is left as it stands, and creation proceeds without a
grant when no active creation-default bundle exists. Rows the organization already
holds are left as they are; a coverage shortfall afterwards is an error that rolls
the transaction back. `Materializer.MaterializeDefaultBundle` applies the same grant
to an existing active organization: it locks the organization and the active bundle,
applies the active revision transactionally, and leaves existing live entitlements
unchanged. Production code does not call it; applied to an older organization, it
would also grant the libraries that joined the revision since.

No Go code writes bundle revisions or changes `active_revision`; a new revision and
its activation are a reviewed database change.

### Platform library grant and revoke

Platform administrators manage per-organization grants of platform-owned libraries
through `/api/bloem/v2/admin/platform/organizations/{id}/libraries` and
`/{folder_id}` (`internal/api/handlers/bloem_platform_org_libraries.go`), backed by
`internal/resourcetenancy/platform_org_libraries.go`:

- `ListPlatformLibrariesForOrganization` (`GET .../libraries`) verifies the
  organization exists and lists every platform-owned media folder
  (`resource_owners.kind = 'platform'`) alongside any live (`active` or
  `suspended`) `organization_entitlements` row for that organization.
  Organization-owned private libraries are never returned.
- `GrantPlatformLibrary` (`PUT .../libraries/{folder_id}`) locks the organization
  (`FOR UPDATE`) and the media folder (`FOR KEY SHARE`), rejects non-platform
  libraries with `ErrNotPlatformLibrary` (422 validation error on `folder_id`),
  returns an already-active grant idempotently without changing revisions,
  reactivates a `suspended` grant (bumping the entitlement's `security_revision`),
  or inserts a new `active` `library_access` entitlement, and increments
  `organizations.policy_revision`.
- `RevokePlatformLibrary` (`DELETE .../libraries/{folder_id}`) locks the
  organization and folder, rejects non-platform libraries with
  `ErrNotPlatformLibrary`, marks any live (`active` or `suspended`) entitlement
  `revoked` (recording `revoked_at` and incrementing the entitlement's
  `security_revision`), prunes `folder_id` strictly within that organization from
  `access_groups.library_ids`, member `users.library_ids`,
  `invitations.library_ids`, and `user_profile_allowed_libraries`, and increments
  `organizations.policy_revision`. Array pruning uses `array_remove`, which turns a
  single-element array into `'{}'` rather than `NULL` so revoking a library never
  widens access to "all libraries". Calling revoke when no live grant exists is an
  idempotent no-op (`revoked: false`). The response reports `access_groups_pruned`,
  `users_pruned`, `invitations_pruned`, and `policy_revision`.

Tests: `TestPlatformLibraryListAndValidationUnit`, `TestGrantPlatformLibraryInTxUnit`,
`TestRevokePlatformLibraryInTxUnit`, `TestPlatformLibraryGrantAndRevokeLifecycleDB`.

### Organization-scoped dynamic library materialization

When an entitlement template leaves `LibraryIDs` as `nil` (dynamic selection) and
is materialized into an organization's managed access group,
`resolveMaterializedPolicyForOrganization`
(`internal/entitlements/template_store.go`) resolves the library list strictly to
enabled `media_folders` that either:

1. are owned by that exact organization
   (`resource_owners.kind = 'organization' AND resource_owners.organization_id = $1`); or
2. are platform-owned (`resource_owners.kind = 'platform'`) and either have an
   `active` `organization_entitlements` row for that organization or belong to the
   active organization-creation default bundle when no `organization_entitlements`
   row exists yet for `(organization_id, media_folder_id)`.

When no target organization is supplied, `resolveMaterializedPolicy` resolves
dynamic `LibraryIDs` exclusively to enabled platform-owned folders. Private
libraries belonging to another organization never enter a materialized access
group. `GetOrganizationEntitlement` and `applyTemplateInTx` operate on any
organization (`WHERE id = $1`), whether or not it carries a reseller
`external_service_id`.

### Compatibility-created roots

Silo's create inputs (on `/api/v2`)
do not contain ownership fields and remain unchanged.
During this expand phase:

- omitted root ownership defaults to the protected platform owner; and
- typed `AFTER INSERT` triggers (`media_folders_entitle_default_organization`,
  `plugin_installations_entitle_default_organization`) grant the default
  organization direct active access to a newly created platform root.

These direct compatibility grants use
`granted_by_service='resource-root-compatibility'`. A new platform library also joins
the active creation-default revision at commit (see above); a new plugin installation
does not, and adding it for future organizations needs a new bundle version.

No caller can use these compatibility paths to select an organization owner.
Organization-private library and plugin creation exists only through the
native-storage administration paths: native-storage library creation assigns the
creating organization as owner (`internal/nativestorage/library_mutations.go`), and organization administrators can add
organization-owned S3 sources. Those paths remove the
compatibility grant from the new row before they assign the organization owner.

### Verification queries

The following queries are read-only.

Exactly one platform owner:

```sql
SELECT count(*) AS platform_owner_count
FROM resource_owners
WHERE kind = 'platform';
```

Expected: `1`.

No root without an owner, and no missing owner reference:

```sql
SELECT 'media_folder' AS root_kind, count(*) AS invalid_count
FROM media_folders AS roots
LEFT JOIN resource_owners AS owners ON owners.id = roots.owner_id
WHERE roots.owner_id IS NULL OR owners.id IS NULL
UNION ALL
SELECT 'plugin_installation', count(*)
FROM plugin_installations AS roots
LEFT JOIN resource_owners AS owners ON owners.id = roots.owner_id
WHERE roots.owner_id IS NULL OR owners.id IS NULL;
```

Expected: both counts are `0`.

Migration coverage for revision 1 and the default organization:

```sql
WITH root_counts AS (
    SELECT
        (SELECT count(*) FROM media_folders) +
        (SELECT count(*) FROM plugin_installations) AS roots
), bundle_counts AS (
    SELECT count(*) AS members
    FROM entitlement_bundle_members AS members
    JOIN entitlement_bundles AS bundles
      ON bundles.id = members.bundle_id
     AND bundles.active_revision = members.bundle_revision
    WHERE bundles.is_organization_creation_default
), entitlement_counts AS (
    SELECT count(*) AS entitlements
    FROM organization_entitlements AS entitlements
    JOIN organizations AS organizations
      ON organizations.id = entitlements.organization_id
    WHERE organizations.is_default
      AND entitlements.status = 'active'
      AND entitlements.source_bundle_revision = 1
)
SELECT roots, members, entitlements
FROM root_counts, bundle_counts, entitlement_counts;
```

Immediately after migration, all three values must match. Later
compatibility-created roots receive direct entitlements but are intentionally absent
from frozen revision 1; use the following ongoing visibility check:

```sql
SELECT 'media_folder' AS root_kind, count(*) AS unentitled
FROM media_folders AS roots
JOIN resource_owners AS owners ON owners.id = roots.owner_id AND owners.kind = 'platform'
WHERE NOT EXISTS (
    SELECT 1
    FROM organization_entitlements AS entitlements
    JOIN organizations AS organizations
      ON organizations.id = entitlements.organization_id AND organizations.is_default
    WHERE entitlements.media_folder_id = roots.id
      AND entitlements.root_owner_id = roots.owner_id
      AND entitlements.status = 'active'
)
UNION ALL
SELECT 'plugin_installation', count(*)
FROM plugin_installations AS roots
JOIN resource_owners AS owners ON owners.id = roots.owner_id AND owners.kind = 'platform'
WHERE NOT EXISTS (
    SELECT 1
    FROM organization_entitlements AS entitlements
    JOIN organizations AS organizations
      ON organizations.id = entitlements.organization_id AND organizations.is_default
    WHERE entitlements.plugin_installation_id = roots.id
      AND entitlements.root_owner_id = roots.owner_id
      AND entitlements.status = 'active'
);
```

Expected: both counts are `0`.

Ledger failures or quarantine:

```sql
SELECT phase, root_kind, status, count(*)
FROM resource_tenancy_migration_ledger
GROUP BY phase, root_kind, status
ORDER BY phase, root_kind, status;
```

Every migration row should be `complete` (the other states are `pending` and
`quarantined`).

### Rollback boundary

Before any organization-private root exists, stop the application and migrate to the
immediate predecessor:

```bash
make migrate-down-to VERSION=20260812190000
```

The Down migration removes only resource-tenancy functions, triggers, tables,
constraints, indexes, and root `owner_id` columns. It preserves all prior
media-folder and plugin-installation rows and columns.

Organization-private resources now exist (see
[compatibility-created roots](#compatibility-created-roots)), so on any database that
has used them, schema Down is not a valid rollback. Roll back the application image
and restore the database snapshot taken before the deployment; never discard ownership rows
to force the old schema to accept private resources.

### Row-level security

Row-level security is not enabled (no migration enables it). Tenant scope is applied by the
policy engine and SQL predicates (see
[delivery boundary enforcement](delivery-boundary-enforcement.md)).

Technical pages:

- [How organizations work](bloem-organizations.md): the tiers and the funnel from
  server to profile.
- [OPA tenant authorization](opa-tenant-authorization.md): how ownership and grants
  reach the policy engine.
- [Native storage](bloem-native-storage.md): organization-owned sources and
  libraries.
- [Lifecycle safety](bloem-lifecycle-safety.md): deleting a library, which takes it
  out of the starting set.
- [Delivery boundary enforcement](delivery-boundary-enforcement.md).

The pictures are SVG files under `images/resource-tenancy-foundation/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
