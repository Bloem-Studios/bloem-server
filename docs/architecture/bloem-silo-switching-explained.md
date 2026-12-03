# Switching between Silo and Bloem

Silo switching is a Bloem addition: Silo knows nothing about it. This page explains it in plain
language; the technical page, [Silo backend switching](silo-backend-switching.md), holds the
commands and invariants.

A Silo installation can try Bloem on the same database and go back to Silo
later, without losing or corrupting anything. This is what lets someone move to
Bloem without burning a bridge.

## Taking turns

![One database in the middle, Silo and Bloem on either side, and a switch step by step](images/silo-switching/taking-turns.svg)

Silo and Bloem never run at the same time. Each has its own cache, emptied
before it starts, and each reads what the other wrote:

1. **Silo serves.** An ordinary Silo installation, with its accounts and
   libraries.
2. **Bloem takes over.** Stop Silo and start Bloem. Bloem adds its own tables on
   its first start. Then switch on Silo switching (`silo silo-switching enable`),
   which checks the database is safe for Silo and keeps it that way.
3. **Bloem serves,** with everything still there and Bloem's features on top.
4. **Silo again.** Stop Bloem, run `silo silo-switching prepare` (see
   [Households](#households)), empty the cache, start Silo. It reads what Bloem
   wrote. When Bloem starts again, it undoes what `prepare` did.
5. **And back,** either way, as often as needed.

Before the first switch, take a snapshot of the database. Run the Silo version
Bloem has merged: a newer Silo may change the database in ways Bloem hasn't
adapted to, and a much older one may not understand a later Silo change.

## What each server sees

![Shared data on the left, Bloem-only data on the right, and two rules while switching is on](images/silo-switching/what-each-sees.svg)

Both servers read and change the same accounts, passwords, profiles, libraries,
watch history, access groups, account settings, movie and series requests, and
Jellyfin and Audiobookshelf app data.

Bloem's extras stay in the database while Silo serves, untouched, and work again
when Bloem serves: plans, Live TV and recordings, libraries on storage sources,
audiobook and ebook requests, campaigns and seasonal packs, and organization domains
and branding. While Silo serves, every address shows the server's own name and look.

While switching is on, two rules keep the database inside what Silo can
handle:

- **One organization.** Silo has no organizations, so a second one is refused.
- **Silo's writes fit in.** A new account or profile that Silo creates lands in
  the default organization, in the right group.

Because of the first rule, only the default organization can have
[its own domains](bloem-organization-domains.md) while switching is on. A second
organization, with or without a domain, means switching off first.

Switching off (`silo silo-switching disable`) lifts the rules; after that, Silo
must not serve the database again.

## Households

A household is a customer's main account plus logins of its own for the people
in it, so nobody has to share the account holder's password. Silo has never
heard of households, so their rules sit in the database, where both servers obey
them:

- **Suspend the main account, and its logins stop too.** Whichever server
  switches the main account off, its logins are switched off with it and signed
  out of every app. Switching the main account back on brings back only those
  logins, never one an administrator turned off on purpose.
- **Silo doesn't add up a shared pool.** Some households share their streams
  and transcodes between everyone as they play. Silo would let each login play
  as much as the whole household on its own. So, just before Silo serves,
  `silo silo-switching prepare` pauses those logins: the household carries on
  with the main account and its profiles, within what it pays for. When Bloem
  serves again it gives the logins back. Households that split their streams
  into fixed shares keep their logins under Silo, because each share already
  holds there.

`silo silo-switching status` counts the households, the shared pools and the
logins paused for Silo.

- **Silo doesn't know fallback copies.** Bloem can keep a second copy of a
  movie or episode in a fallback folder, hidden until the main copy can't play.
  Silo would show every one as an ordinary version. So `prepare` also takes
  the fallback folders Bloem added out of their libraries, with their files.
  While Silo serves there is no fallback; when Bloem serves again it puts them
  back and scans them. Downloads made of a fallback copy go with it. A movie or
  episode that only has a fallback copy (one that arrived while the main storage
  was down) has nothing left for Silo to play, and Silo's first scan removes it,
  with its place in collections. Watch progress stays, and comes back with the
  movie or episode when Bloem scans the copy again and matches it to the same
  movie or episode as before. `prepare` lists these titles
  and asks you to confirm with `-accept-fallback-only-items`. Stop Bloem on every
  node first: `prepare` refuses while one is running, because it would put the
  folders back. Before starting Silo, `status` should show `0 library paths` for
  the fallback roots.

## Two ways Silo is installed

![Separate containers on the left, Silo's all-in-one container on the right](images/silo-switching/two-layouts.svg)

- **Separate containers.** Silo, PostgreSQL and Redis each run in their own
  container, as in Silo's multi-container Compose layout. Stop the Silo container and
  start Bloem's ordinary image with the same database address and secret key.
- **Silo's all-in-one container.** Silo's image carries its own PostgreSQL
  and Redis, with their data in one `/config` folder that only that container
  can open. To switch, build Bloem in the same all-in-one layer, using Silo's own
  recipe that Bloem carries unchanged, and start it on the same `/config`. Empty
  `/config/redis` at each switch. Bloem doesn't publish an all-in-one image; build
  it from the Bloem image you run.

Both layouts are tested end to end: Silo creates the accounts, Bloem takes over
and switches on Silo switching, then Bloem, Silo and Bloem again each read what
the one before wrote and write something for the next one to read.

## Who can change what

| Who | What they manage |
| --- | --- |
| The person running the server | Which server runs, the snapshot, switching on and off, and `prepare` before Silo serves. |
| Platform administrator | Nothing extra. While switching is on, Bloem refuses a second organization. |

## Words used in the code

| On this page | In the code and database |
| --- | --- |
| Silo switching | the flag `public.bloem_silo_switching` |
| Switching on, off | `silo silo-switching enable`, `silo silo-switching disable` |
| Pausing pooled households' logins for Silo, and giving them back | `silo silo-switching prepare`, `silo silo-switching resume` (Bloem runs it when it starts) |
| A household's rules | database triggers on `users` (`users_household_follow_main_enabled` and its neighbours) |
| The two rules | database triggers that refuse `bloem_silo_switching_single_organization` and place Silo's writes in the default organization |
| Silo's all-in-one container | Silo's omnibus image, built from `omnibus/` |
| The switch check | `make silo-switch-check`, `make silo-switch-check-all-in-one` |

## For developers

- [Silo backend switching](silo-backend-switching.md): the commands, the database
  rules and what they do with each of Silo's writes, the all-in-one procedure, and the
  database tests.
- `make silo-switch-check SILO_IMAGE=<Silo base image by digest> BLOEM_IMAGE=<tag>`
  and `make silo-switch-check-all-in-one SILO_IMAGE=<Silo all-in-one image by digest> BLOEM_IMAGE=<tag>`
  run the switch end to end (`scripts/bloem/silo-switch-check*.sh`, driven by
  `cmd/bloem-silo-switch-check`).
- Silo's [omnibus image](omnibus-image.md): how the all-in-one container starts
  and where it keeps its data.
- The switch is a database contract, not an API: neither server calls the other.
- The switch check drives both servers through Silo's `/api/v2`.

The pictures are SVG files under `images/silo-switching/`, drawn by
`scripts/bloem/draw-pictures.py`. Redraw them there, not by hand.
