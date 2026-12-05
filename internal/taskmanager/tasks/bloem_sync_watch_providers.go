package tasks

// Bloem-owned wrapper around SyncWatchProvidersTask that shortens the default
// scheduled sweep interval from 60 minutes to 15 minutes so missed scrobbles
// and queued watch-history backfills recover faster without modifying Silo's
// task file.

import "github.com/Silo-Server/silo-server/internal/taskmanager"

const bloemWatchProviderSyncIntervalMs int64 = 15 * 60 * 1000

// BloemSyncWatchProvidersTask runs watch-provider synchronization on a 15-minute
// default interval while keeping the canonical sync_watch_providers task key.
type BloemSyncWatchProvidersTask struct {
	*SyncWatchProvidersTask
}

// NewBloemSyncWatchProvidersTask wraps SyncWatchProvidersTask with Bloem's
// 15-minute default schedule.
func NewBloemSyncWatchProvidersTask(syncer WatchProviderSyncer) *BloemSyncWatchProvidersTask {
	return &BloemSyncWatchProvidersTask{
		SyncWatchProvidersTask: NewSyncWatchProvidersTask(syncer),
	}
}

func (t *BloemSyncWatchProvidersTask) DefaultTriggers() []taskmanager.TriggerConfig {
	return []taskmanager.TriggerConfig{
		{Type: taskmanager.TriggerTypeInterval, IntervalMs: bloemWatchProviderSyncIntervalMs},
	}
}

func (t *BloemSyncWatchProvidersTask) FollowsDefaultTriggers() bool { return true }
