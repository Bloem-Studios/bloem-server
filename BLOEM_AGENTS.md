# Bloem Server — agent instructions (fork overrides)

`AGENTS.md` (and `CLAUDE.md`, a symlink to it) is Silo's upstream file, kept as Silo wrote it
so upstream merges stay clean, apart from a one-line pointer to this file at its top (a declared
seam in `contracts/seams.txt`). This file carries Bloem's additions and overrides. **Where the
two disagree, this file wins.** Fork policy: [FORK.md](FORK.md). Bloem's
documentation index: [docs/bloem/README.md](docs/bloem/README.md).

## Shared implementation follows Silo

Silo wins in shared code. Keep Bloem's footprint as small as possible: change shared
files only where a Bloem extension needs an integration point. Retain the integration
points needed for Bloem plugins. When a fork change breaks Silo behavior, restore
the upstream implementation before adding an adapter.

In an upstream merge, take Silo's side of every conflict that Bloem can adapt
around. Bloem's native clients are unreleased, so keeping them on an older wire
shape is not a reason to keep a Bloem difference.

A security problem in Silo's code that stock Silo has too is not fixed in Bloem's copy;
Bloem takes Silo's fix in a merge if Silo makes one. Report such a problem to Silo only when the
project owner asks, and only privately (GitHub private vulnerability reporting), never in a
public issue, pull request or comment. Bloem fixes a problem itself only when Bloem's own features expose it: one
organization reaching another's data, Bloem's playback policy, `.strm`, native storage.
That fix goes in Bloem-owned files with at most a hook line in Silo's file, never a
rewritten Silo line. Project owner decision, 2026-12-09; see
[Problems Bloem leaves for Silo to fix](docs/architecture/bloem-silo-fixes-pending-upstream.md#problems-bloem-leaves-for-silo-to-fix).

## Jellyfin and Audiobookshelf compatibility

Bloem runs Silo's Jellyfin and Audiobookshelf compatibility servers as Silo ships them.
Take upstream's code in merges.
Bloem's tenant wiring lives in `cmd/silo/main.go`, `cmd/silo/bloem_compat.go` and the
tenant-aware resolver in `cmd/silo/bloem_main.go`.
Companion-application enrollment and a compatibility gateway on the public port are not part of
Bloem; do not add them. See [protocol compatibility](docs/architecture/bloem-protocol-compatibility.md).

## Naming

Read "Silo" in `AGENTS.md` as **Bloem** wherever it names this product: this repository is
Bloem Server, the Go backend for Bloem. Compatibility identifiers (module path, `cmd/silo`,
`SILO_*` environment variables, `X-Silo-*` headers, protocol fields) keep their Silo names;
see [FORK.md](FORK.md).

## API posture

Other people's clients use Silo's native API, `/api/v2`; Bloem's own native extensions live
under `/api/bloem/v2` ([docs/bloem-api-reference.md](docs/bloem-api-reference.md)). Read the
upstream "API contract rules" section with that in mind: a client-visible change must fit the
current `/api/v2` posture, and new features still expose a capability endpoint.

- Silo's features use Silo's `/api/v2`. A Bloem feature gets a typed route under `/api/bloem/v2` with an
  OpenAPI declaration (`internal/apiv2/bloem_*_document.go`), which the
  [API by topic](docs/bloem/api/README.md) pages are generated from.
- Bloem's own callers (the storefront, the web app's Bloem pages, Bloem's apps) use Silo's
  `/api/v2` for Silo's features and `/api/bloem/v2` for Bloem's. Where Silo's `/api/v2` lacks
  something Bloem needs, add a native route. Prefer that over changing Silo's `/api/v2` code.
- `/api/bloem/v2` is Bloem's own version and does not follow Silo's: it stays `v2`, grows by
  adding fields and routes behind `feature_tokens`, and gets a `v3` only for a breaking change to
  Bloem's own contract.

## Live TV and `.strm` are in scope (overrides the Non-goals section)

**Live TV is a maintained Bloem feature**: HDHomeRun-compatible tuners, authenticated
Xtream live providers, guides, channel playback, DVR rules and recordings are in scope.
Xtream is live-only and uses fixed reviewed endpoints with encrypted credentials; it is
not VOD/series ingestion or an Xtream server API
([docs/architecture/xtream-live-tv.md](docs/architecture/xtream-live-tv.md)).

**`.strm` remote-URL items are a Bloem feature**: a `.strm` file in a library folder or a storage source may point at any web
address, and Bloem catalogs, probes and plays it like the video it names. Bloem never
filters content. It keeps one security default, which limits no content:

- only `http` and `https` addresses;
- by default, Bloem refuses an address that resolves to loopback, link-local, private
  (RFC 1918, IPv6 ULA), CGNAT or cloud-metadata ranges, so a library file cannot make the
  server reach internal infrastructure (SSRF);
- the check runs at every fetch, after DNS resolution and on every redirect hop;
- the platform setting `bloem.strm.allow_private_addresses` allows private addresses.

Bloem proxies the bytes: clients never see the remote address. See
[Bloem's edition of docs/non-goals.md](docs/bloem/overlays/non-goals.md).

## Silo switching

A database with `public.bloem_silo_switching` enabled can be served by upstream
Silo too, one server at a time
([docs/architecture/silo-backend-switching.md](docs/architecture/silo-backend-switching.md)).
Account policy lives on `users`, as in Silo; a membership only links an account
to its one organization. Keep it working:

- A new NOT NULL column, constraint or trigger on a table upstream Silo writes
  (`users`, `user_profiles`, `auth_sessions`, `access_groups`, ...) must accept Silo's
  writes while switchable, with a test beside the existing switching tests.
- Run `make silo-switch-check SILO_IMAGE=ghcr.io/silo-server/silo-server@sha256:<digest>
  BLOEM_IMAGE=<image under test>` when a change touches those tables or merges upstream
  writes to them. Pin Silo by digest to a revision Bloem has merged; the check switches
  Silo → Bloem → Silo → Bloem on one database (`scripts/bloem/silo-switch-check.sh`).

## Docs hygiene (replaces the upstream paragraph)

Implementation plans and specs are ephemeral working artifacts, not maintained documentation.
`docs/superpowers/` is gitignored: write plans there (or in scratch space), but do not add them to a
change. Before a branch merges, distill durable invariants, protocols, and security rules into
`docs/architecture/`. The code is the source of truth; a doc that disagrees with the code is wrong.
Any committed doc must not contain local absolute filesystem paths or transient worktree IDs — use
repository-relative paths and wording like "Commands assume the repository root is the cwd."
`make verify-local-paths` enforces this. Public docs also carry no private hostnames, addresses or
account details.

Keep Bloem-specific documentation out of Silo-owned files: add it to a Bloem-owned doc (for a
change to an upstream doc, its overlay under `docs/bloem/overlays/`) and list it in
[docs/bloem/README.md](docs/bloem/README.md). `contracts/seams.txt` lists the Silo-owned files
Bloem may edit, and `make verify-seams` fails on an undeclared one; the count may only go down.

## Upstream contribution direction

The goal is eventual small PRs to Silo as well as a small Bloem merge surface.
Separate reusable host extension hooks from Bloem feature, branding, tenant-schema
and deployment code. Prepare upstream contributions on clean Silo-based branches,
with neutral types and tests proving ordinary Silo behavior is unchanged when no
extension is installed. A Bloem-only use case or restoration to upstream bytes
is not itself an upstream change to submit.

Presentation-hook proposals operate on host-authorized existing catalog content.
Keep identity, profile/PIN, library and quota authority in the host. IPTV/Xtream
extraction remains shelved. Record proposed candidates and their prerequisites
before implementation; do not treat a candidate as accepted by the maintainer.
Follow upstream contribution and AI-disclosure requirements. Opening upstream
issues or PRs requires an explicit request; an eventual-contribution goal does
not authorize publishing the complete Bloem branch.

## Multi-repo

Bloem's clients are `bloem-android` (Android phone and TV) and `bloem-apple` (iOS, tvOS, and
macOS) — clean-room projects, not forks of `silo-android` / `silo-apple`. Where `AGENTS.md`
names `silo-android` or `silo-apple` (sibling repos, the client-visible change checklist, API
coordination), read `bloem-android` and `bloem-apple`: follow-up work is done or filed for both,
preferring coordinated multi-repo changes over leaving a platform behind.

## Session efficiency

- Keep each agent task bounded to one coherent milestone. Move unrelated follow-up work to a fresh task with a concise handoff.
- Inspect only relevant files, keep tool output focused, and combine safe related operations into one turn.
- Do not spawn subagents unless the user explicitly requests delegation or parallel agent work.
- Avoid repeated polling; use one appropriately bounded wait only when genuinely necessary.
- Run focused verification during implementation and full suites only at an integration or release gate.
- After a major milestone, start a fresh session instead of repeatedly compacting. A handoff covers the objective,
  repository and branch, dirty state, completed work, verification, risks, and the exact next step.
- Keep this file concise; move detailed discoveries into on-demand topic files.
