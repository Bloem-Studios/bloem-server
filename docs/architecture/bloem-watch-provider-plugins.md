# Bloem watch provider plugin extensions

See [watch-provider-plugins.md](watch-provider-plugins.md) for the upstream
watch provider plugin architecture.

## Bloem sync schedule and dropped history backfill

Bloem registers `tasks.NewBloemSyncWatchProvidersTask`
(`internal/taskmanager/tasks/bloem_sync_watch_providers.go`) so scheduled watch
provider syncs run every **15 minutes** (instead of stock Silo's hourly interval).
Before `ExportWatched` runs on a connection, Bloem also calls
`requeueBackfillExports` (`internal/watchsync/bloem_history_backfill.go`) to
requeue stale `not_found` and `exhausted` outbound history export rows so
previously dropped watch history plays are retried cleanly on subsequent syncs.
