package tasks

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/taskmanager"
)

type stubWatchProviderSyncer struct{ calls int }

func (s *stubWatchProviderSyncer) SyncDueConnections(context.Context) error {
	s.calls++
	return nil
}

func TestBloemSyncWatchProvidersTaskDefaults(t *testing.T) {
	syncer := &stubWatchProviderSyncer{}
	task := NewBloemSyncWatchProvidersTask(syncer)

	if task.Key() != "sync_watch_providers" {
		t.Fatalf("Key() = %q, want sync_watch_providers", task.Key())
	}
	if !task.FollowsDefaultTriggers() {
		t.Fatal("FollowsDefaultTriggers() = false, want true")
	}
	triggers := task.DefaultTriggers()
	if len(triggers) != 1 || triggers[0].Type != taskmanager.TriggerTypeInterval || triggers[0].IntervalMs != 15*60*1000 {
		t.Fatalf("DefaultTriggers() = %+v, want 15m interval", triggers)
	}
	if err := task.Execute(t.Context(), noopProgressReporter{}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if syncer.calls != 1 {
		t.Fatalf("SyncDueConnections calls = %d, want 1", syncer.calls)
	}
}
