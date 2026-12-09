# How Silo backend switching works

Silo switching is a Bloem addition: Silo knows nothing about it. Its job is to keep a database
that Bloem serves readable and writable by an unmodified Silo image. The commands, database
rules and checks are in the [For developers](#for-developers) section; the plain-language tour
is [switching between Silo and Bloem](bloem-silo-switching-explained.md).

A database can be served by Silo or by Bloem, one at a time, and the person running
the server can switch between them in either direction without losing or corrupting
data. This is what lets a Silo installation try Bloem and go back. This page walks
through the one flag that makes it safe, what the database does with Silo's writes
while the flag is on, and how to switch.

## One database, one server at a time

![One database in the middle, Silo and Bloem on either side, and a switch step by step](images/silo-switching/taking-turns.svg)

Account settings live on the accounts table, where Silo keeps them, so both servers
read and write the same columns. What is left is the part of Bloem that Silo cannot
handle: several **organizations** (customers kept apart on one server). One flag in the
database, **Silo switching**, keeps the database inside what Silo can handle while it
is on. [Household logins](bloem-household-logins.md) stay: their rules live in the
database, and one step before Silo serves keeps each household within its budget
([Households](#households)).

## Switching on, and off again

![Five commands: status reports, enable checks for one organization and then sets the flag, prepare holds pooled households' logins before Silo serves, resume gives them back, disable clears the flag](images/silo-backend-switching/commands.svg)

1. **Check.** `silo silo-switching status` says whether the database is switchable,
   and counts its households: logins, shared pools, and logins held for Silo.
2. **Switch on.** `silo silo-switching enable` refuses unless the database has exactly
   one organization. Then it gives every account its place in the default
   organization and sets the flag. Running it again is safe.
3. **Hand over to Silo.** Stop Bloem on every node, run `silo silo-switching prepare`,
   then run `silo silo-switching status` and expect `0 library paths` for the fallback
   roots before you start Silo. `prepare` holds the logins of every household with a
   shared pool, which Silo does not enforce, and takes the
   [fallback roots](#fallback-roots) out of the libraries, with their files. Bloem
   gives both back when it starts (`silo silo-switching resume` does the same by
   hand).
4. **Switch off.** `silo silo-switching disable` clears the flag. From then on, Silo
   must not serve the database.

## What happens to Silo's writes

![Five things Silo writes and what the database does with each: four are fitted in, a second organization is refused](images/silo-backend-switching/silo-writes.svg)

Silo writes accounts, profiles and groups the way Silo always has. While the flag is
on, rules inside the database fit those writes into Bloem's model:

- A new profile lands in the **default organization**, with the account's group.
- A new account gets its place in the default organization when it is saved.
- An account moved to another group takes its profiles on the old group with it.
- A second organization is refused.

## Suspended members and organizations

Bloem enforces a suspended membership or organization in its tenant resolver. Silo has
none and reads only `users.enabled` and its own sessions. So while switching is on,
suspending a membership from the People page, a bulk job or the platform membership
route also switches the account off and signs it out everywhere Silo checks, as the
member lifecycle does (`tenancy.CarryMembershipSuspensionInTransaction`); resuming it
switches the account back on. `prepare` refuses while the organization is suspended or
retired, since Silo would serve every member.

## Households

A [household](bloem-household-logins.md) is a main account and its logins: accounts of
their own that follow the main account. Silo knows nothing of households, so what keeps
one safe lives in the database, where it holds whichever server writes:

- **Suspension.** When either server switches a main account off, its logins are
  switched off with it and signed out everywhere Silo checks. Switching the main
  account back on restores only those logins, never one an administrator turned off.
- **Budget.** Silo plays every account to its own limits. A household that splits its
  streams and transcodes into **shares** fits its budget account by account, and keeps
  its logins under Silo. A household with a **shared pool** gives the main account the
  whole budget, and its logins as much again, which Silo would not add up. So before
  Silo serves, `prepare` holds those logins: switched off and signed out, while the
  household plays on its main account and profiles. Bloem gives them back when it
  serves again, each as its household is then.
- **Everything else.** Silo's own writes fit: an account it creates is an ordinary
  account, moving a main account to another group carries its logins, and deleting a
  main account deletes its logins.

## Fallback roots

A fallback root (setting `bloem.fallback_roots`) is a folder Bloem adds to a library
so that its files serve as hidden second copies, played only when the main copy
can't be. Silo has no such idea: it would list every one of those files as an
ordinary version, which anyone could pick. So `prepare` takes the folders Bloem
added out of their libraries and removes their files from the catalog, and Silo
never sees them. While Silo serves there is no fallback. When Bloem serves again it
puts the folders back and scans them, so the copies return, hidden as before.

What goes with the copies:

- **Things tied to a copy's file.** Downloads made of a fallback copy, its
  thumbnails, intro and credit markers, subtitles and playback records are deleted
  with it. The main copy keeps its own.
- **A movie or episode that only has a fallback copy,** for example an episode that
  aired while the main storage was down. After `prepare` it has no file, so Silo's
  first library scan takes it out of the library, and deletes a movie or show that
  no library holds any more. What hangs off a deleted movie or show goes with it:
  its place in collections, and for other kinds of items things like ebook reading
  progress. Watch progress is not tied to the item and stays. When Bloem scans the
  copy again, the movie or episode returns under the same id, and its watch progress
  with it. `prepare` lists these titles and refuses until you pass
  `-accept-fallback-only-items`; `status` counts them.

`prepare` also refuses while any node has sent a heartbeat in the last two minutes,
because a running Bloem node puts the folders back within seconds. A node that stops
cleanly removes its heartbeat. One that crashed counts until its heartbeat is two
minutes old, or pass `-allow-running-nodes`.

A folder an administrator had already made a library path before it became a
fallback root stays one: it is the administrator's, and Silo lists its files as
ordinary versions. `status` counts these.

## What Silo doesn't see

While Silo serves, Bloem's extras do nothing, but their data stays in the database and
works again when Bloem serves: plans, Live TV and recordings, storage sources,
campaigns and seasonal packs, and organization domains and branding. Silo serves
every address with the server's own name and look. Jellyfin and Audiobookshelf apps
work with whichever server is running: both servers run Silo's own compatibility
servers.

## Who can change what

| Who | What they manage |
| --- | --- |
| The person running the server | Which server runs, the snapshot before the first switch, and switching on and off with the Bloem binary. |
| Platform administrator | Nothing extra. While switching is on, the database refuses a second organization. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Silo switching, the flag | `public.bloem_silo_switching`, read by `public.bloem_silo_switching_enabled()` |
| Switching on, off, check | `silo silo-switching enable`, `disable`, `status` (`cmd/silo/silo_switching_cmd.go`, `internal/tenancy/silo_switching.go`) |
| Handing over to Silo, and back | `silo silo-switching prepare`, `resume` (`internal/tenancy/silo_switching_households.go`) |
| Logins held for Silo | `bloem_household_silo_holds` |
| Fallback roots withdrawn for Silo, and back | `tenancy.SiloHandover`, `internal/fallbackroots/silohandover`, `internal/fallbackroots/silo.go`, `bloem_fallback_root_paths` |
| A household's rules in the database | `users_household_follow_main_enabled`, `users_household_login_enabled_written`, `users_household_delete_with_main`, `bloem_household_revoke_sign_ins` |
| Default organization | `public.bloem_default_organization_id()` |
| A place in the organization | an `organization_memberships` row |
| Refused | `bloem_silo_switching_single_organization` |
| Fitting Silo's writes in | `user_profiles_00_silo_tenancy`, `users_silo_default_membership`, `users_silo_profiles_follow_group` |
| The switch check | `make silo-switch-check`, `make silo-switch-check-all-in-one` (`cmd/bloem-silo-switch-check`) |

## For developers

- **API:** none. The switch is a database contract, not an API: neither server calls
  the other.

### The switch

Account policy lives on `users`, where Silo keeps it, so both servers read and write
the same columns. What remains is what Silo cannot honor, and one flag,
`public.bloem_silo_switching`, keeps the database inside it:

| Command | Effect |
|---|---|
| `silo silo-switching status` | Reports whether the database is switchable, and its households: main accounts with logins, logins, households with a shared pool and their logins, and logins held for Silo. Then the fallback roots (`fallbackroots.ReadSiloStatus`): those Sync added that are library paths, those withdrawn for Silo, those that are an administrator's own library paths, the fallback files `prepare` would remove (`FilesToWithdraw`: under a fallback root of their library and outside every path of that library that stays once the roots are withdrawn), the movies and episodes with only a fallback copy (`FallbackOnlyItems`), and the nodes with a heartbeat in the last 2 minutes. While switching is on and a pooled household's logins are not all held, or a fallback root or its files would reach Silo, it reminds to run `prepare` before Silo serves. |
| `silo silo-switching enable` | Refuses unless there is exactly one organization and no profile has its own login. Then gives every account its default-organization membership, reconciles membership roles from `users.role`, switches off and signs out every account whose membership is suspended, and sets the flag. Idempotent. |
| `silo silo-switching prepare [-accept-fallback-only-items] [-allow-running-nodes]` | Run with Bloem stopped, just before Silo serves. Refuses unless switching is on, and while the organization is suspended or retired or a suspended member's account is still enabled (Silo reads neither state). Holds the logins of every household whose shared pool limits streams or transcodes: each enabled login is switched off and signed out (`bloem_household_revoke_sign_ins`), and each such login, or one the household had already switched off, is listed in `bloem_household_silo_holds`. A login an administrator disabled is left alone. Then it runs each Bloem feature's handover (`tenancy.SiloHandover`); the fallback roots' (`internal/fallbackroots/silohandover`) withdraws them, below. Idempotent. |
| `silo silo-switching resume` | Releases the held logins: each comes back enabled under an enabled main account, or switched off by the household (`household_disabled`) under a suspended one. Then it runs each handover's resume, which restores the withdrawn fallback roots, below. Bloem runs it when it starts (`bloemWireCoreDependencies`). Idempotent. |
| `silo silo-switching disable` | Clears the flag, lifting the guards below. Silo must not serve the database afterwards. |

Each command takes `-env` (default `.env`) for the bootstrap file that names the
database.

`public.bloem_silo_switching_enabled()` reads the flag; every guard and placement
trigger below checks it. A database that was in the `mirrored` membership-policy phase
before migration `20261026003000_bloem_account_policy_on_users` (which moved account
policy back onto `users`) kept switching enabled through that migration.

### Fallback roots across a switch

`bloem_fallback_root_paths` tracks the library paths (`media_folder_paths` rows) that
`fallbackroots.Sync` added for filesystem entries in `bloem.fallback_roots` (origin
`added`), the administrator's paths that are also configured roots (origin `admin`),
and retired roots whose files may still be in the catalog. `bloem_fallback_storage_locations`
tracks the native storage locations (`library_storage_locations` rows, catalog prefix
`bloem-storage:<location_id>/`) added for `source_key` entries in `bloem.fallback_roots`.
Stock Silo never reads either table, and `prepare` / `resume` withdraw and restore both.

- **prepare** (`silohandover.Handover.PrepareForSilo`), after the logins are held:
  `fallbackroots.WithdrawForSilo` deletes the `media_folder_paths` row of every
  current `added` root, under Sync's advisory lock and in Sync's lock order. Its
  tracking row stays, unretired: a current root without its library path is the
  mark that Bloem adds it back. Then `fallbackroots.FilesToWithdraw` lists the
  `media_files` under a tracked root (current or retired) that no library path
  covers, and the handover deletes those that the scanner's
  `FileRepository.ListIDsOutsideRoots` also finds outside the library's remaining
  paths, through `FileRepository.DeleteByIDs`, the scanner's delete for files
  outside a library's roots, in batches of 1000. Rows that hang off a file go with
  it by `ON DELETE CASCADE`, user data included: `downloads` and
  `download_artifacts`, `marker_contributions`, trickplay, subtitle tracks and
  timings, playback attempts, storage refs. The `media_files` triggers keep the
  episode catalog, the item change feed and blob collection right; local extras left
  without a file lose their image (`catalog.ClearEmptiedExtraStillsCTE`). Items and
  their library memberships stay, as after the scanner's own delete. `admin` roots
  keep their path and their files. Running prepare again finds nothing more to do.
- **Which files.** `FilesToWithdraw` selects the files under a tracked root of their
  own library that no path of that library covers once the `added` roots are gone:
  a path covers a file at or under it, so a library path that is an ancestor of a
  root keeps the root's files, and another library's path keeps none. That is what
  `ListIDsOutsideRoots` finds after the withdrawal, and it selects the same files
  before and after, so `status` stops asking for prepare once it ran.
- **Refusals** (`silohandover.Handover.CheckPrepareForSilo`, a
  `tenancy.SiloHandoverPreflight`, run before the logins are held, so a refusal
  changes nothing). Only when there is fallback work (`SiloStatus.Pending`):
  - A node heartbeat (`node_heartbeats.updated_at`) within
    `fallbackroots.RunningNodesWindow` (2 minutes; nodes beat every 15 s and delete
    their row on a clean stop). A running Bloem node's watcher would re-add the
    withdrawn paths and queue their scans. Override: `-allow-running-nodes`.
  - Fallback-only items (`fallbackroots.FallbackOnlyItems`): a present file prepare
    deletes whose episode (by `episode_id`) or other item (by `content_id`) has no
    other present file in the library. The titles are printed (the first 50).
    Stock Silo's scan deletes the membership (`reconcileMembershipsOnce`) and then a
    movie or series no library holds (`deleteOrphanedItemsAndImageDirs`), with what
    cascades from `media_items`: collection entries (`library_collection_items`),
    `ebook_reader_progress`, `profile_title_allowances` and the item's
    metadata rows. `user_watch_progress` has no foreign key to the item and stays.
    `content_id` is deterministic (`internal/contentid`): a matched item gets
    `movie-<provider>-<id>` or `episode-<provider>-<series>-<s>-<e>`, an unmatched
    one `local-<hash of its path>`. So Bloem's rescan of the same copy recreates the
    same id once the copy is matched as before, and the progress rows connect again.
    Override: `-accept-fallback-only-items`.
- **Cost.** `status` and `prepare` read every fallback copy. `FilesToWithdraw`
  reaches the files from the tracking rows by an index range scan per root, and
  each copy's copy-only check is one probe of the partial indexes on present files
  (`idx_media_files_active_episode_folder`, `idx_media_files_active_content_folder`).
  The queries run with JIT off (`readtx.NoJIT`): compiling them cost ten times as
  long as running them.
- **Library kinds.** `Sync` rejects a fallback root of a library that is not a
  movie, TV or mixed library (`librarykind`), so only video items are affected.
- **resume** (`silohandover.Handover.ResumeAfterSilo`): when some `added` root is
  current but has no library path (`fallbackroots.WithdrawnRoots`, which reads only
  the tracking and path rows, because Bloem resumes at every start), it reads
  the setting and runs `fallbackroots.SyncResult`. Sync adds each configured root
  back and queues a subtree scan of it (`scan_runs`, trigger `fallback_root_added`).
  A root that left the setting while Silo served is retired and forgotten, its
  files being gone, and its library gets a library scan (`fallback_root_removed`).
  With nothing withdrawn, resume does nothing: Bloem's own following of the
  setting (`cmd/silo/bloem_fallback_roots.go`) starts right after.
- **Silo writes in between.** Silo may edit or delete the library; Sync reconciles
  tracking rows by `(library_id, path)` and rejects a root that now overlaps a
  library path, as at any time.

### Invariants while switchable

- **One organization.** Inserting a second organization, or a membership outside the
  default organization, raises `bloem_silo_switching_single_organization`. Silo has no
  organizations, so it cannot honor a second one. A second organization therefore also
  rules out [organization domains](bloem-organization-domains.md) for anyone but the
  default organization while switching is on.
- **Households hold under Silo.** A login's enabled state follows its main account's
  in the database (`users_household_follow_main_enabled`,
  `users_household_login_enabled_written`), so a suspension Silo writes to
  `users.enabled` switches the logins off and ends their sign-ins in Silo's tables;
  enabling a login under a disabled main account raises
  `bloem_household_main_disabled`. While switching is on, deleting a main account
  deletes its logins first (`users_household_delete_with_main`), so Silo's delete
  is not refused by the foreign key. Logins held by `prepare` stay off while Silo
  serves, even if Silo restores their main account; an administrator's write of one
  takes it out of the hold. Migration
  `20261122213808_bloem_household_logins_under_silo_switching` dropped the earlier
  guard that refused household logins while switchable
  (`users_household_login_switching_guard`; its function stays unused).
- **Group moves carry profiles; roles follow both ways.** Bloem applies a profile's own
  access group, so when Silo moves an account to another group, the account's profiles
  that were on the old group move with it (`users_silo_profiles_follow_group`, which
  also lets Silo delete a group after moving its members). `users.role` and the
  membership's `legacy_role` are kept in step (admin or user; other account roles are
  ordinary members). An ungrouped admin stays ungrouped.
- **Silo-shaped writes are placed in the default organization.** A profile inserted
  without an organization gets the default organization, the account's membership
  (created if missing) and the account's access group (`user_profiles_00_silo_tenancy`).
  An account still without a membership at commit gets one
  (`users_silo_default_membership`, a deferred trigger that exists only while
  switchable). A Bloem transaction that inserts an account and then alters the `users`
  table fails while switchable, because PostgreSQL refuses `ALTER TABLE` on a table
  with pending trigger events.
- **`auth_sessions.device_id` is Silo's nullable column.** NULL means the client
  reported no device, as in Silo, whose push retention reads NULL as "this login names
  no device". Earlier Bloem versions stored `''` there; migration
  `20261106203909_bloem_auth_session_device_id_null.sql` turned those rows back into
  NULL; it applies whether or not switching is on. Bloem's own writes use NULL too,
  and every read coalesces it to `''`.

A new NOT NULL column, constraint or trigger on a table upstream Silo writes (`users`,
`user_profiles`, `auth_sessions`, `access_groups`, ...) must accept Silo's writes while
switchable, with a test beside the existing switching tests
([BLOEM_AGENTS.md](../../BLOEM_AGENTS.md#silo-switching)).

### What Silo does not see

While Silo serves the database, Bloem-only features do nothing: organizations beyond
the default one, entitlement templates, Live TV and DVR, native
storage, promotions and ambience, and organization domains and branding
(`bloem_organization_domains`, `bloem_organization_branding`). Their rows stay in the
database and work again when Bloem serves it. Silo answers every host with the
server-wide branding and public URL.

Silo's Jellyfin and Audiobookshelf compatibility servers are shared, not Bloem-only.
Bloem runs both servers as Silo ships them, so whichever backend is serving reads and
writes their tables, the author-count view and their settings. The Jellyfin setting
`jellyfin_compat.server_id` (the server identity that Jellyfin clients recognise) also
supplies `server_id` on Silo's health probe in both backends, as in Silo. See [protocol compatibility](bloem-protocol-compatibility.md).

### Operating rules

- **Hand over with `prepare`.** Stop Bloem (every node), run
  `silo silo-switching prepare`, then run `silo silo-switching status` and expect
  `0 library paths` and `fallback files to remove: 0` before you start Silo. Without
  `prepare`, Silo serves a pooled household's logins to their own limits, beyond the
  household's budget, and lists every fallback copy as an ordinary version. `status`
  shows how many logins are held and what of the fallback roots Silo would see,
  including the items with only a fallback copy and the running nodes.

- **One backend at a time.** Stop one before starting the other. Running both at once
  is not supported (background jobs, caches and scheduled work assume one owner).
- **Separate caches.** Each backend has its own Redis, flushed before it starts.
- **Silo version pin.** Run a Silo image whose source revision Bloem has already merged
  (an ancestor of the deployed Bloem commit) and that has every Silo migration Bloem
  has applied to the database. A newer upstream can apply database changes Bloem has
  not adapted to; an older one can expect a schema that a later Silo migration changed.
  For example, `20261019181724_hash_api_key_verifiers.sql` replaces the raw
  `api_keys.api_key` column with sha256 verifiers in `key_hash`, which a Silo image
  from before that migration cannot read. From Silo #3319 on, a commit
  tag names Silo's all-in-one image, which runs Silo as `PUID` (911 unless set) rather
  than root. Its `<full SHA>-base` tag is the image Silo published before, which runs
  as root.
- **Rollback point.** Snapshot the database before the first switch.

### Installs on Silo's all-in-one image

Silo's Docker image now carries its own PostgreSQL and Redis, with their data in the
container's `/config` volume. That PostgreSQL listens only on a socket inside the
container (`listen_addresses = ''`), so Bloem's ordinary image cannot reach it. Bloem
wrapped in the same all-in-one layer can: `omnibus/` is Silo's, merged unchanged, and
building it on top of a Bloem image gives a container that opens the same `/config`.

```sh
docker build -f omnibus/Dockerfile --build-arg SILO_IMAGE=<bloem image> \
  -t bloem-server:all-in-one omnibus
```

To switch, stop the Silo container and start this image on the same `/config` with the
same `.env` (the same `SECRET_KEY` and `PUID`). Bloem migrates the database on its
first start. Enable switching from inside the container, as the `silo` account with the
container's environment:

```sh
docker exec -e PATH=/command:/usr/local/bin:/usr/bin:/bin <container> \
  with-contenv s6-setuidgid silo \
  sh -c 'cd /config/silo && HOME=/config/silo silo silo-switching enable'
```

`with-contenv` and `s6-setuidgid` are s6 tools under `/command`, which a `docker exec`
shell does not have on its `PATH`. The container environment holds `DATABASE_URL` and
is readable only by root, and the bundled PostgreSQL admits only the `silo` account, so
the command starts as root and drops to `silo`. `silo-switching status` works the same
way. The image's init scripts need root: since Silo #3338 a container
started as another user stops at `init-envfile`.

The bundled Redis keeps its data in `/config/redis`, which both images would share.
Delete what is in it while neither container runs, at each switch, so that each
backend starts with an empty cache. Bloem does not publish an all-in-one image; build
it from the Bloem image you deploy.

### Checking a change

`make silo-switch-check SILO_IMAGE=<silo image by digest> BLOEM_IMAGE=<tag>`
(`scripts/bloem/silo-switch-check.sh`) runs both images against one database:

1. Silo installs and creates accounts.
2. Bloem migrates the database and enables switching.
3. Bloem, Silo and Bloem again each read what the previous backend wrote and write
   something the next one must read.
4. Households: after Bloem's writes the script links two households (a login of
   shares and a login of a pooled household) and runs `silo silo-switching prepare`.
   Under Silo, the login of shares signs in, is refused once Silo suspends its main
   account through Silo's own admin API, and signs in again once Silo restores it; the
   pooled household's login is refused while held. Bloem then gives it back when it
   starts.

`make silo-switch-check-all-in-one SILO_IMAGE=<Silo all-in-one image by digest> BLOEM_IMAGE=<tag>`
(`scripts/bloem/silo-switch-check-all-in-one.sh`) runs the same three steps on one
`/config` volume: Silo's all-in-one image creates it, and Bloem wrapped in the
all-in-one layer takes it over.

The steps talk to both servers through Silo's `/api/v2` (`cmd/bloem-silo-switch-check`).
The scripts wait on Silo's readiness probe (see the
[Docker guide](../bloem/overlays/wiki/deployment/docker.md)).

Run both whenever a change touches a table that both servers write. Run them too after
merging upstream changes that add Silo writes to tables Bloem constrains, or that change
`omnibus/`. The database-level tests are in `internal/tenancy/silo_switching_test.go`,
`internal/tenancy/silo_switching_writes_test.go`,
`internal/auth/bloem_repository_switching_test.go`,
`migrations/bloem_account_policy_on_users_test.go` and
`migrations/auth_session_device_id_null_test.go` and
`internal/tenancy/bloem_pastime_removal_switching_test.go`. Households are covered by
`internal/tenancy/silo_switching_households_test.go` (prepare, resume, the
handovers they run, and stock Silo's writes to a household),
`internal/fallbackroots/silohandover/silohandover_db_test.go` (fallback roots and
their files withdrawn for Silo and restored), `internal/auth/household_stock_silo_test.go` (a suspension
written and read as stock Silo does) and `TestBloemHouseholdWhenSwitchable` (Bloem's
own household writes while switchable).

### Related pages

- [Switching between Silo and Bloem](bloem-silo-switching-explained.md): the same
  subject in plain language, with both install layouts.
- Silo's [omnibus image](omnibus-image.md): how the all-in-one container starts and
  where it keeps its data.
- [How organizations work](bloem-organizations.md): the default organization and why
  Silo can't keep a second one.
- [Bloem's adapters over Silo](bloem-upstream-adapters.md#migration-filesystem): the
  migration adapters a database replays before switching became one flag.

The pictures are SVG files under `images/silo-backend-switching/` and
`images/silo-switching/`, drawn by `scripts/bloem/draw-pictures.py`. Redraw them there,
not by hand.
