package livetv

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestChannelHealthTrackerTransitionsAndBounds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	tracker := NewChannelHealthTracker(2)
	tracker.now = func() time.Time { return now }

	if got := tracker.Get("ch1"); got.Status != ChannelHealthStatusUnknown {
		t.Fatalf("unseen status = %q, want unknown", got.Status)
	}

	lat := int64(42)
	h := tracker.RecordSuccess("ch1", &lat)
	if h.Status != ChannelHealthStatusHealthy || h.ConsecutiveFailures != 0 || h.LastSuccessAt == nil || h.LastProbeLatencyMs == nil || *h.LastProbeLatencyMs != 42 {
		t.Fatalf("after success = %+v", h)
	}

	now = now.Add(time.Minute)
	h = tracker.RecordFailure("ch1", "upstream returned HTTP 503", nil)
	if h.Status != ChannelHealthStatusDegraded || h.ConsecutiveFailures != 1 || h.LastError != "upstream returned HTTP 503" {
		t.Fatalf("after 1 failure = %+v", h)
	}

	now = now.Add(time.Minute)
	h = tracker.RecordFailure("ch1", "upstream returned HTTP 503", nil)
	if h.Status != ChannelHealthStatusDegraded || h.ConsecutiveFailures != 2 {
		t.Fatalf("after 2 failures = %+v", h)
	}

	now = now.Add(time.Minute)
	h = tracker.RecordFailure("ch1", "upstream stream unreachable", nil)
	if h.Status != ChannelHealthStatusOffline || h.ConsecutiveFailures != 3 {
		t.Fatalf("after 3 failures = %+v", h)
	}

	// Recovery resets consecutive failures and clears last_error.
	now = now.Add(time.Minute)
	h = tracker.RecordSuccess("ch1", nil)
	if h.Status != ChannelHealthStatusHealthy || h.ConsecutiveFailures != 0 || h.LastError != "" {
		t.Fatalf("after recovery = %+v", h)
	}

	// Bounded LRU eviction: maxSize=2 evicts oldest untouched key.
	tracker.RecordSuccess("ch2", nil)
	tracker.RecordSuccess("ch1", nil) // ch1 is now MRU, ch2 is LRU
	tracker.RecordSuccess("ch3", nil) // evicts ch2
	if tracker.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", tracker.Len())
	}
	if got := tracker.Get("ch2"); got.Status != ChannelHealthStatusUnknown {
		t.Fatalf("evicted ch2 status = %q, want unknown", got.Status)
	}
	snap := tracker.Snapshot()
	if _, ok := snap["ch1"]; !ok {
		t.Fatalf("expected ch1 in snapshot: %+v", snap)
	}
	if _, ok := snap["ch3"]; !ok {
		t.Fatalf("expected ch3 in snapshot: %+v", snap)
	}
}

func TestChannelHealthTrackerConcurrentAccess(t *testing.T) {
	t.Parallel()
	tracker := NewChannelHealthTracker(16)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				id := fmt.Sprintf("ch-%d", (worker*10+i)%32)
				lat := int64(i)
				if i%2 == 0 {
					tracker.RecordSuccess(id, &lat)
				} else {
					tracker.RecordFailure(id, "upstream timeout", &lat)
				}
				_ = tracker.Get(id)
				if i%10 == 0 {
					_ = tracker.Snapshot()
				}
			}
		}(g)
	}
	wg.Wait()
	if tracker.Len() > 16 {
		t.Fatalf("bounded tracker exceeded capacity: %d", tracker.Len())
	}
}

type healthTestBridge struct {
	startFn func(context.Context, LiveStreamRequest) (string, string, error)
}

func (b *healthTestBridge) StartLiveStream(ctx context.Context, req LiveStreamRequest) (string, string, error) {
	return b.startFn(ctx, req)
}

func TestStartChannelSessionRecordsHealthTelemetry(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	store.tuners["t1"] = Tuner{ID: "t1", Type: TunerTypeHDHomeRun, TunerCount: 2}
	store.channels["ch-ok"] = Channel{ID: "ch-ok", TunerID: "t1", Number: "2.1", Enabled: true, StreamURL: "http://192.168.1.50:5004/auto/v2.1"}
	store.channels["ch-fail"] = Channel{ID: "ch-fail", TunerID: "t1", Number: "4.1", Enabled: true, StreamURL: "http://192.168.1.50:5004/auto/v4.1"}

	svc := NewServiceWithStore(store)
	svc.SetPlaybackBridge(&healthTestBridge{
		startFn: func(_ context.Context, req LiveStreamRequest) (string, string, error) {
			if req.ChannelID == "ch-fail" {
				return "", "", errors.New("ffmpeg exited unexpectedly")
			}
			return "pb-1", "/api/bloem/v2/livetv/live-hls/pb-1/index.m3u8", nil
		},
	})

	if _, err := svc.StartChannelSession(context.Background(), "ch-ok", 1, "p1", ClientCapabilities{}); err != nil {
		t.Fatalf("StartChannelSession ch-ok: %v", err)
	}
	if _, err := svc.StartChannelSession(context.Background(), "ch-fail", 1, "p1", ClientCapabilities{}); err == nil {
		t.Fatalf("expected bridge failure for ch-fail")
	}

	snap := svc.ChannelHealthSnapshot()
	if snap["ch-ok"].Status != ChannelHealthStatusHealthy || snap["ch-ok"].LastSuccessAt == nil {
		t.Fatalf("ch-ok health = %+v, want healthy", snap["ch-ok"])
	}
	if snap["ch-fail"].Status != ChannelHealthStatusDegraded || snap["ch-fail"].ConsecutiveFailures != 1 {
		t.Fatalf("ch-fail health = %+v, want degraded/1", snap["ch-fail"])
	}
}

func TestProbeChannelHDHomeRunHeadAndGetFallback(t *testing.T) {
	allowLoopbackMediaFetch(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/head-ok":
			w.Header().Set("Content-Type", "video/mp2t")
			w.WriteHeader(http.StatusOK)
		case "/get-only":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "video/mpeg")
			w.WriteHeader(http.StatusOK)
		case "/down":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	store := newMemoryStore()
	store.tuners["t1"] = Tuner{ID: "t1", Type: TunerTypeHDHomeRun, TunerCount: 2}
	store.channels["ch-head"] = Channel{ID: "ch-head", TunerID: "t1", Enabled: true, StreamURL: srv.URL + "/head-ok"}
	store.channels["ch-get"] = Channel{ID: "ch-get", TunerID: "t1", Enabled: true, StreamURL: srv.URL + "/get-only"}
	store.channels["ch-down"] = Channel{ID: "ch-down", TunerID: "t1", Enabled: true, StreamURL: srv.URL + "/down"}
	svc := NewServiceWithStore(store)

	res, err := svc.ProbeChannel(context.Background(), "ch-head")
	if err != nil {
		t.Fatalf("ProbeChannel ch-head: %v", err)
	}
	if !res.OK || res.Status != ChannelHealthStatusHealthy || res.ContentType != "video/mp2t" || res.Error != "" {
		t.Fatalf("ch-head result = %+v", res)
	}

	res2, err := svc.ProbeChannel(context.Background(), "ch-get")
	if err != nil {
		t.Fatalf("ProbeChannel ch-get: %v", err)
	}
	if !res2.OK || res2.Status != ChannelHealthStatusHealthy || res2.ContentType != "video/mpeg" {
		t.Fatalf("ch-get result = %+v", res2)
	}

	res3, err := svc.ProbeChannel(context.Background(), "ch-down")
	if err != nil {
		t.Fatalf("ProbeChannel ch-down: %v", err)
	}
	if res3.OK || res3.Status != ChannelHealthStatusDegraded || !strings.Contains(res3.Error, "503") {
		t.Fatalf("ch-down result = %+v", res3)
	}
	if strings.Contains(res3.Error, "127.0.0.1") || strings.Contains(res3.Error, srv.URL) {
		t.Fatalf("probe error leaked upstream URL: %q", res3.Error)
	}
}

func TestProbeChannelSSRFBlocksMetadataAndLoopback(t *testing.T) {
	store := newMemoryStore()
	store.tuners["t1"] = Tuner{ID: "t1", Type: TunerTypeHDHomeRun, TunerCount: 1}
	store.channels["ch-meta"] = Channel{ID: "ch-meta", TunerID: "t1", Enabled: true, StreamURL: "http://169.254.169.254/latest/meta-data/"}
	store.channels["ch-loop"] = Channel{ID: "ch-loop", TunerID: "t1", Enabled: true, StreamURL: "http://127.0.0.1:8080/internal"}
	svc := NewServiceWithStore(store)

	for _, id := range []string{"ch-meta", "ch-loop"} {
		res, err := svc.ProbeChannel(context.Background(), id)
		if err != nil {
			t.Fatalf("ProbeChannel(%s) unexpected err: %v", id, err)
		}
		if res.OK || res.Error != "upstream address is not allowed" {
			t.Fatalf("ProbeChannel(%s) = %+v, want blocked error", id, res)
		}
		if strings.Contains(res.Error, "169.254") || strings.Contains(res.Error, "127.0.0.1") {
			t.Fatalf("ProbeChannel(%s) leaked IP: %q", id, res.Error)
		}
	}
}

func TestProbeChannelXtreamSuccessAndNoCredentialLeak(t *testing.T) {
	allowLoopbackMediaFetch(t)
	secretUser := "xtream-user-secret"
	secretPass := "xtream-pass-topsecret"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live/"+secretUser+"/"+secretPass+"/101.ts" {
			w.Header().Set("Content-Type", "video/mp2t")
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == "/live/"+secretUser+"/"+secretPass+"/202.ts" {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("invalid credentials for " + secretUser + ":" + secretPass))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	store := newMemoryStore()
	store.tuners["xt1"] = Tuner{ID: "xt1", Type: TunerTypeXtream, BaseURL: srv.URL, TunerCount: 2}
	store.channels["ch-ok"] = Channel{ID: "ch-ok", TunerID: "xt1", Enabled: true, StreamURL: "xtream://xt1/101"}
	store.channels["ch-html"] = Channel{ID: "ch-html", TunerID: "xt1", Enabled: true, StreamURL: "xtream://xt1/202"}
	store.channels["ch-403"] = Channel{ID: "ch-403", TunerID: "xt1", Enabled: true, StreamURL: "xtream://xt1/303"}

	svc := NewServiceWithStore(store)
	svc.xtreamProbeClientFn = func(_ context.Context, tuner *Tuner) (*xtreamClient, error) {
		return svc.newXtreamClient(tuner.BaseURL, xtreamCredentials{
			Username: secretUser,
			Password: secretPass,
		})
	}

	okRes, err := svc.ProbeChannel(context.Background(), "ch-ok")
	if err != nil {
		t.Fatalf("ProbeChannel xtream ok: %v", err)
	}
	if !okRes.OK || okRes.Status != ChannelHealthStatusHealthy || okRes.ContentType != "video/mp2t" {
		t.Fatalf("xtream ok result = %+v", okRes)
	}

	for _, id := range []string{"ch-html", "ch-403"} {
		res, err := svc.ProbeChannel(context.Background(), id)
		if err != nil {
			t.Fatalf("ProbeChannel(%s): %v", id, err)
		}
		if res.OK {
			t.Fatalf("ProbeChannel(%s) unexpectedly succeeded: %+v", id, res)
		}
		for _, leak := range []string{secretUser, secretPass, srv.URL} {
			if strings.Contains(res.Error, leak) {
				t.Fatalf("ProbeChannel(%s) leaked %q in error %q", id, leak, res.Error)
			}
		}
	}
}
