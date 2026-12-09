package livetv

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const (
	ChannelHealthStatusUnknown  = "unknown"
	ChannelHealthStatusHealthy  = "healthy"
	ChannelHealthStatusDegraded = "degraded"
	ChannelHealthStatusOffline  = "offline"

	defaultChannelHealthCapacity  = 4096
	channelHealthOfflineThreshold = 3
	channelProbeTimeout           = 8 * time.Second
	maxHealthErrorLen             = 256
)

// ChannelHealth captures in-memory runtime health telemetry for one channel.
type ChannelHealth struct {
	ChannelID           string     `json:"channel_id"`
	Status              string     `json:"status"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastFailureAt       *time.Time `json:"last_failure_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastError           string     `json:"last_error,omitempty"`
	LastProbeLatencyMs  *int64     `json:"last_probe_latency_ms,omitempty"`
}

// ChannelProbeResult is the outcome of an admin on-demand upstream channel test.
type ChannelProbeResult struct {
	ChannelID   string `json:"channel_id"`
	OK          bool   `json:"ok"`
	Status      string `json:"status"`
	LatencyMs   int64  `json:"latency_ms"`
	ContentType string `json:"content_type,omitempty"`
	Error       string `json:"error,omitempty"`
}

type channelHealthNode struct {
	channelID string
	state     ChannelHealth
}

// ChannelHealthTracker is a thread-safe, bounded LRU store of per-channel
// runtime health observations. It never blocks on external I/O or writes to DB.
type ChannelHealthTracker struct {
	mu      sync.Mutex
	maxSize int
	now     func() time.Time
	order   *list.List
	entries map[string]*list.Element
}

// NewChannelHealthTracker constructs a bounded ChannelHealthTracker.
func NewChannelHealthTracker(maxEntries int) *ChannelHealthTracker {
	if maxEntries <= 0 {
		maxEntries = defaultChannelHealthCapacity
	}
	return &ChannelHealthTracker{
		maxSize: maxEntries,
		now:     time.Now,
		order:   list.New(),
		entries: make(map[string]*list.Element),
	}
}

// RecordSuccess updates the channel as healthy, resetting consecutive failures.
func (t *ChannelHealthTracker) RecordSuccess(channelID string, latencyMs *int64) ChannelHealth {
	channelID = strings.TrimSpace(channelID)
	if t == nil || channelID == "" {
		return ChannelHealth{ChannelID: channelID, Status: ChannelHealthStatusUnknown}
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.clock()
	node := t.touchLocked(channelID)
	node.state.LastSuccessAt = &now
	node.state.ConsecutiveFailures = 0
	node.state.LastError = ""
	if latencyMs != nil {
		v := *latencyMs
		node.state.LastProbeLatencyMs = &v
	}
	node.state.Status = ChannelHealthStatusHealthy
	return cloneChannelHealth(node.state)
}

// RecordFailure increments consecutive failures and updates the derived status.
func (t *ChannelHealthTracker) RecordFailure(channelID, errMsg string, latencyMs *int64) ChannelHealth {
	channelID = strings.TrimSpace(channelID)
	if t == nil || channelID == "" {
		return ChannelHealth{ChannelID: channelID, Status: ChannelHealthStatusUnknown}
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.clock()
	node := t.touchLocked(channelID)
	node.state.LastFailureAt = &now
	node.state.ConsecutiveFailures++
	node.state.LastError = sanitizeHealthError(errMsg)
	if latencyMs != nil {
		v := *latencyMs
		node.state.LastProbeLatencyMs = &v
	}
	node.state.Status = deriveChannelHealthStatus(node.state.LastSuccessAt != nil, node.state.ConsecutiveFailures)
	return cloneChannelHealth(node.state)
}

// Get returns a defensive copy of one channel's health state.
func (t *ChannelHealthTracker) Get(channelID string) ChannelHealth {
	channelID = strings.TrimSpace(channelID)
	if t == nil || channelID == "" {
		return ChannelHealth{ChannelID: channelID, Status: ChannelHealthStatusUnknown}
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	if elem, ok := t.entries[channelID]; ok {
		if node, ok := elem.Value.(*channelHealthNode); ok {
			return cloneChannelHealth(node.state)
		}
	}
	return ChannelHealth{ChannelID: channelID, Status: ChannelHealthStatusUnknown}
}

// Snapshot returns a defensive copy of all tracked channel health entries.
func (t *ChannelHealthTracker) Snapshot() map[string]ChannelHealth {
	out := map[string]ChannelHealth{}
	if t == nil {
		return out
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	out = make(map[string]ChannelHealth, len(t.entries))
	for id, elem := range t.entries {
		if node, ok := elem.Value.(*channelHealthNode); ok {
			out[id] = cloneChannelHealth(node.state)
		}
	}
	return out
}

// Len returns the number of currently tracked channels.
func (t *ChannelHealthTracker) Len() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

func (t *ChannelHealthTracker) clock() time.Time {
	if t.now != nil {
		return t.now().UTC()
	}
	return time.Now().UTC()
}

func (t *ChannelHealthTracker) touchLocked(channelID string) *channelHealthNode {
	if elem, ok := t.entries[channelID]; ok {
		if node, ok := elem.Value.(*channelHealthNode); ok {
			t.order.MoveToFront(elem)
			return node
		}
	}
	for len(t.entries) >= t.maxSize {
		oldest := t.order.Back()
		if oldest == nil {
			break
		}
		t.order.Remove(oldest)
		if node, ok := oldest.Value.(*channelHealthNode); ok {
			delete(t.entries, node.channelID)
		}
	}
	node := &channelHealthNode{
		channelID: channelID,
		state: ChannelHealth{
			ChannelID: channelID,
			Status:    ChannelHealthStatusUnknown,
		},
	}
	elem := t.order.PushFront(node)
	t.entries[channelID] = elem
	return node
}

func cloneChannelHealth(h ChannelHealth) ChannelHealth {
	out := h
	if h.LastSuccessAt != nil {
		ts := *h.LastSuccessAt
		out.LastSuccessAt = &ts
	}
	if h.LastFailureAt != nil {
		ts := *h.LastFailureAt
		out.LastFailureAt = &ts
	}
	if h.LastProbeLatencyMs != nil {
		ms := *h.LastProbeLatencyMs
		out.LastProbeLatencyMs = &ms
	}
	return out
}

func deriveChannelHealthStatus(hasSuccess bool, consecutiveFailures int) string {
	switch {
	case consecutiveFailures >= channelHealthOfflineThreshold:
		return ChannelHealthStatusOffline
	case consecutiveFailures > 0:
		return ChannelHealthStatusDegraded
	case hasSuccess:
		return ChannelHealthStatusHealthy
	default:
		return ChannelHealthStatusUnknown
	}
}

func sanitizeHealthError(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(raw))
	clean = strings.Join(strings.Fields(clean), " ")
	if len(clean) > maxHealthErrorLen {
		clean = clean[:maxHealthErrorLen]
	}
	return clean
}

// ChannelHealthSnapshot returns a snapshot of in-memory channel health states.
func (s *Service) ChannelHealthSnapshot() map[string]ChannelHealth {
	if s == nil || s.health == nil {
		return map[string]ChannelHealth{}
	}
	return s.health.Snapshot()
}

func (s *Service) recordChannelTuneSuccess(channelID string) {
	if s == nil || s.health == nil || strings.TrimSpace(channelID) == "" {
		return
	}
	s.health.RecordSuccess(channelID, nil)
}

func (s *Service) recordChannelTuneFailure(channelID string, err error) {
	if s == nil || s.health == nil || strings.TrimSpace(channelID) == "" || err == nil {
		return
	}
	s.health.RecordFailure(channelID, classifyTuneHealthError(err), nil)
}

func classifyTuneHealthError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "channel tune timed out"
	case errors.Is(err, context.Canceled):
		return "channel tune canceled"
	case errors.Is(err, ErrInvalidArgument):
		return "channel source is invalid"
	case strings.Contains(strings.ToLower(err.Error()), "xtream"):
		return sanitizeHealthError(err.Error())
	default:
		return "channel stream failed to start"
	}
}

// ProbeChannel runs a bounded 8-second upstream connectivity and HTTP header
// check for an HDHomeRun or Xtream channel, updates the in-memory health
// tracker, and returns the probe result without leaking credentials or internal URLs.
func (s *Service) ProbeChannel(ctx context.Context, channelID string) (ChannelProbeResult, error) {
	if err := s.requireStore(); err != nil {
		return ChannelProbeResult{}, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return ChannelProbeResult{}, fmt.Errorf("%w: channel id is required", ErrInvalidArgument)
	}
	channel, err := s.store.GetChannel(ctx, channelID)
	if err != nil {
		return ChannelProbeResult{}, err
	}
	if channel == nil {
		return ChannelProbeResult{}, ErrNotFound
	}
	tuner, err := s.store.GetTuner(ctx, channel.TunerID)
	if err != nil {
		return ChannelProbeResult{}, err
	}
	if tuner == nil {
		return ChannelProbeResult{}, ErrNotFound
	}

	probeCtx, cancel := context.WithTimeout(ctx, channelProbeTimeout)
	defer cancel()
	started := time.Now()

	var contentType, failureMsg string
	if tuner.Type == TunerTypeXtream || strings.HasPrefix(channel.StreamURL, "xtream:") {
		var fatalErr error
		contentType, failureMsg, fatalErr = s.probeXtreamChannel(probeCtx, channel, tuner)
		if fatalErr != nil {
			return ChannelProbeResult{}, fatalErr
		}
	} else {
		contentType, failureMsg = s.probeHDHomeRunChannel(probeCtx, channel.StreamURL)
	}

	latencyMs := time.Since(started).Milliseconds()
	if failureMsg != "" {
		health := s.health.RecordFailure(channel.ID, failureMsg, &latencyMs)
		return ChannelProbeResult{
			ChannelID:   channel.ID,
			OK:          false,
			Status:      health.Status,
			LatencyMs:   latencyMs,
			ContentType: contentType,
			Error:       failureMsg,
		}, nil
	}
	health := s.health.RecordSuccess(channel.ID, &latencyMs)
	return ChannelProbeResult{
		ChannelID:   channel.ID,
		OK:          true,
		Status:      health.Status,
		LatencyMs:   latencyMs,
		ContentType: contentType,
	}, nil
}

func (s *Service) acquireXtreamProbeClient(ctx context.Context, tuner *Tuner) (*xtreamClient, func(), string, error) {
	if s.xtreamProbeClientFn != nil {
		client, err := s.xtreamProbeClientFn(ctx, tuner)
		if err != nil {
			return nil, nil, classifyProbeError(ctx, err), nil
		}
		return client, func() {}, "", nil
	}
	store, storeErr := s.xtreamStore()
	if storeErr != nil {
		return nil, nil, "", storeErr
	}
	leaseID := uuid.NewString()
	claimCtx, cancelClaim := context.WithTimeout(ctx, 5*time.Second)
	claimErr := store.claimXtreamLease(claimCtx, tuner.ID, leaseID)
	cancelClaim()
	if claimErr != nil {
		cleanupCtx, stopCleanup := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = store.releaseXtreamLease(cleanupCtx, tuner.ID, leaseID)
		stopCleanup()
		if errors.Is(claimErr, ErrLimitExceeded) {
			return nil, nil, "", claimErr
		}
		return nil, nil, "xtream provider lease failed", nil
	}
	release := func() {
		cleanupCtx, stopCleanup := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stopCleanup()
		_ = store.releaseXtreamLease(cleanupCtx, tuner.ID, leaseID)
	}
	client, err := s.xtreamClientForTuner(ctx, tuner)
	if err != nil {
		release()
		return nil, nil, "xtream provider credentials unavailable", nil
	}
	return client, release, "", nil
}

func (s *Service) probeXtreamChannel(ctx context.Context, channel *Channel, tuner *Tuner) (string, string, error) {
	streamID, err := xtreamStreamID(channel)
	if err != nil {
		return "", "invalid Xtream channel source", nil
	}
	client, release, probeErr, err := s.acquireXtreamProbeClient(ctx, tuner)
	if err != nil || probeErr != "" {
		return "", probeErr, err
	}
	defer release()
	contentType, err := client.probeLive(ctx, streamID)
	if err != nil {
		return contentType, classifyProbeError(ctx, err), nil
	}
	return contentType, "", nil
}

func (s *Service) probeHDHomeRunChannel(ctx context.Context, rawURL string) (string, string) {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return "", "channel has no stream URL"
	}
	if err := ValidateMediaFetchURL(target); err != nil {
		return "", "upstream address is not allowed"
	}
	client := s.newProbeHTTPClient()
	defer client.CloseIdleConnections()
	contentType, statusCode, err := probeHTTPHeaders(ctx, client, http.MethodHead, target)
	if err == nil && (statusCode == http.StatusMethodNotAllowed || statusCode == http.StatusNotImplemented) {
		contentType, statusCode, err = probeHTTPHeaders(ctx, client, http.MethodGet, target)
	}
	if err != nil {
		return contentType, classifyProbeError(ctx, err)
	}
	if statusCode < 200 || statusCode >= 300 {
		return contentType, fmt.Sprintf("upstream returned HTTP %d", statusCode)
	}
	return contentType, ""
}

func probeHTTPHeaders(ctx context.Context, client *http.Client, method, target string) (string, int, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, target, nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	statusCode := resp.StatusCode
	cancel()
	_ = resp.Body.Close()
	return contentType, statusCode, nil
}

// newProbeHTTPClient builds a client with its own connection pool. The
// service's shared client also talks to LAN tuners, and a pooled connection to
// a LAN host would let a cross-host redirect skip the dial-time private-address
// check that probeCheckRedirect asks for. Callers close its idle connections.
func (s *Service) newProbeHTTPClient() *http.Client {
	return &http.Client{
		Transport:     newMediaTransport(),
		CheckRedirect: probeCheckRedirect,
	}
}

func probeCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= mediaFetchRedirects {
		return errors.New("too many redirects")
	}
	var origin *url.URL
	if len(via) > 0 {
		origin = via[0].URL
	}
	if err := ValidateMediaRedirectURL(req.URL.String(), origin); err != nil {
		return err
	}
	markCrossHostHop(req, origin)
	return nil
}

func classifyProbeError(ctx context.Context, err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "upstream probe timed out"
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return "upstream probe canceled"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case errors.Is(err, ErrInvalidArgument) || strings.Contains(lower, "not allowed"):
		return "upstream address is not allowed"
	case strings.Contains(lower, "too many redirects"):
		return "upstream exceeded redirect limit"
	case strings.HasPrefix(lower, "xtream provider"):
		return sanitizeHealthError(msg)
	default:
		return "upstream stream unreachable"
	}
}
