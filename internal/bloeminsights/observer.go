package bloeminsights

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Silo-Server/silo-server/internal/bloemgeo"
	evt "github.com/Silo-Server/silo-server/internal/events"
)

// Observer keeps a stream record for every playback session from the
// events hub's lifecycle events, as AdminPushService.WatchEvents follows the
// same hub.
type Observer struct {
	store   *Store
	geo     *bloemgeo.Resolver
	facts   FactsStore
	logger  *slog.Logger
	applied atomic.Int64
	// ready, when set, is closed once Run has subscribed (for tests).
	ready chan struct{}

	// planMu guards planPending: the class of the latest media request of
	// each session that served one since the last plan flush.
	planMu      sync.Mutex
	planPending map[string]Transport
}

// planPendingLimit bounds the sessions waiting for a plan flush; a request
// for another session while it is full waits for that session's next one.
const planPendingLimit = 4096

// NewObserver builds an observer. geo and facts may be nil.
func NewObserver(store *Store, geo *bloemgeo.Resolver, facts FactsStore, logger *slog.Logger) *Observer {
	if logger == nil {
		logger = slog.Default()
	}
	return &Observer{store: store, geo: geo, facts: facts, logger: logger}
}

// Applied counts the lifecycle events the observer wrote.
func (o *Observer) Applied() int64 { return o.applied.Load() }

func lifecycleEvent(name string) bool {
	switch name {
	case "session.started", "session.paused", "session.resumed", "session.stopped":
		return true
	}
	return false
}

// Run follows hub until ctx ends.
func (o *Observer) Run(ctx context.Context, hub *evt.Hub) {
	if o == nil || o.store == nil || hub == nil {
		return
	}
	events, cancel := hub.Subscribe()
	defer cancel()
	if o.ready != nil {
		close(o.ready)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case env, ok := <-events:
			if !ok {
				return
			}
			if env.Channel != evt.ChannelSessions || !lifecycleEvent(env.Event) {
				continue
			}
			ev, err := DecodeLifecycleEvent(env.Data)
			if err != nil {
				o.logger.WarnContext(ctx, "stream insights could not read a lifecycle event", "event", env.Event, "error", err)
				continue
			}
			o.apply(ctx, ev)
		}
	}
}

func (o *Observer) apply(ctx context.Context, ev LifecycleEvent) {
	geo := o.geo.Lookup(ev.ClientIP())
	var summary *FactsSummary
	if o.facts != nil {
		s, ok, err := o.facts.Summary(ctx, ev.SessionID)
		if err != nil {
			o.logger.WarnContext(ctx, "stream insights could not read request facts", "session", ev.SessionID, "error", err)
		} else if ok {
			summary = &s
		}
	}
	media := ""
	if ev.Session != nil && ev.State != "stopped" {
		plans, err := o.store.PlanTransports(ctx, []string{ev.SessionID})
		if err != nil {
			o.logger.WarnContext(ctx, "stream insights could not read a playback plan", "session", ev.SessionID, "error", err)
		}
		media = plans[ev.SessionID]
	}
	if err := o.store.ApplyLifecycleWithPlan(ctx, ev, geo, summary, media); err != nil {
		if ctx.Err() == nil {
			o.logger.WarnContext(ctx, "stream insights could not record a lifecycle event", "session", ev.SessionID, "error", err)
		}
		return
	}
	o.applied.Add(1)
}

// NoteMediaRequest notes that sessionID served a media request with facts
// f, so the next plan flush brings its record up to its current plan. A
// replan, which publishes no lifecycle event, is seen this way: the client
// fetches the new plan's media. It never blocks on the database.
func (o *Observer) NoteMediaRequest(sessionID string, f RequestFacts) {
	if o == nil || sessionID == "" {
		return
	}
	class := ClassifyViewerLeg(f)
	o.planMu.Lock()
	defer o.planMu.Unlock()
	if o.planPending == nil {
		o.planPending = map[string]Transport{}
	}
	if _, ok := o.planPending[sessionID]; !ok && len(o.planPending) >= planPendingLimit {
		return
	}
	o.planPending[sessionID] = class
}

// flushPlans applies the current plan of every session noted since the
// last flush, in one statement.
func (o *Observer) flushPlans(ctx context.Context) {
	o.planMu.Lock()
	pending := o.planPending
	o.planPending = nil
	o.planMu.Unlock()
	if len(pending) == 0 {
		return
	}
	if err := o.store.ApplyPlanTransports(ctx, pending); err != nil && ctx.Err() == nil {
		o.logger.WarnContext(ctx, "stream insights could not apply playback plans", "sessions", len(pending), "error", err)
	}
}

// PlanLoop flushes the noted sessions' plans every period until ctx ends,
// so a live record follows its plan's media_transport within one period
// of a media request, with at most one query per period.
func (o *Observer) PlanLoop(ctx context.Context, every time.Duration) {
	if o == nil || o.store == nil {
		return
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.flushPlans(ctx)
		}
	}
}

// PruneLoop deletes rows older than keep now and every period until ctx
// ends.
func (o *Observer) PruneLoop(ctx context.Context, every, keep time.Duration) {
	if o == nil || o.store == nil {
		return
	}
	prune := func() {
		if deleted, err := o.store.Prune(ctx, time.Now().Add(-keep)); err != nil {
			if ctx.Err() == nil {
				o.logger.WarnContext(ctx, "stream insights prune failed", "error", err)
			}
		} else if deleted > 0 {
			o.logger.InfoContext(ctx, "stream insights pruned old rows", "rows", deleted)
		}
	}
	prune()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}
