package handlers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// bloemStorageMetricsTimeout bounds one computation of the status for a
// scrape, well under a Prometheus scrape timeout.
const bloemStorageMetricsTimeout = 5 * time.Second

var (
	bloemStorageFoldersDesc = prometheus.NewDesc("bloem_storage_folders_in_trouble",
		"Number of library roots in trouble (the storage status folders_in_trouble).", nil, nil)
	bloemStorageFilesDesc = prometheus.NewDesc("bloem_storage_files_in_trouble",
		"Number of single files in trouble (the storage status files_in_trouble).", nil, nil)
	bloemStorageRootsDesc = prometheus.NewDesc("bloem_storage_fallback_roots",
		"Number of configured fallback roots.", nil, nil)
	bloemStorageUpDesc = prometheus.NewDesc("bloem_storage_status_up",
		"1 when the storage status was computed; 0 when it failed or timed out, and the trouble gauges are then absent.", nil, nil)
	bloemStorageTimestampDesc = prometheus.NewDesc("bloem_storage_last_scrape_timestamp_seconds",
		"Unix time the storage status was computed.", nil, nil)
)

// errBloemStorageStatusBusy is a scrape that found the previous computation
// still running.
var errBloemStorageStatusBusy = errors.New("the previous storage status computation is still running")

// BloemStorageCollector serves the storage status of GET
// /admin/platform/storage/status as Prometheus gauges on the operator
// metrics listener, so monitoring reads it without an administrative
// token. It computes the status on each scrape, from the same function as
// the endpoint (bloemStorageStatusReport), which reads memory only, so
// nothing runs between scrapes and nothing is cached.
//
// It fails closed: when the status fails, panics or does not answer within
// the timeout, a scrape carries only bloem_storage_status_up 0 and the
// timestamp, never zero or stale trouble values, because a consumer must
// read a missing trouble series as "unknown". A computation still stuck
// from an earlier scrape fails the next one at once rather than starting
// another.
type bloemStorageCall struct {
	done  chan struct{}
	res   bloemStorageResult
	stuck bool // true once a caller timed out waiting on this computation
}

type BloemStorageCollector struct {
	status   func(context.Context) (BloemStorageStatus, error)
	timeout  time.Duration
	now      func() time.Time
	mu       sync.Mutex
	inflight *bloemStorageCall
}

// NewBloemStorageCollector returns the collector over the process-wide
// storage trouble tracker and fallback registry.
func NewBloemStorageCollector() *BloemStorageCollector {
	return &BloemStorageCollector{status: bloemStorageStatusReport, timeout: bloemStorageMetricsTimeout, now: time.Now}
}

// RegisterBloemStorageMetrics registers the collector with reg once; a
// second registration is a no-op.
func RegisterBloemStorageMetrics(reg prometheus.Registerer) error {
	err := reg.Register(NewBloemStorageCollector())
	if _, already := errors.AsType[prometheus.AlreadyRegisteredError](err); already {
		return nil
	}
	return err
}

// Describe implements prometheus.Collector.
func (c *BloemStorageCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{bloemStorageFoldersDesc, bloemStorageFilesDesc, bloemStorageRootsDesc, bloemStorageUpDesc, bloemStorageTimestampDesc} {
		ch <- d
	}
}

// Collect implements prometheus.Collector.
func (c *BloemStorageCollector) Collect(ch chan<- prometheus.Metric) {
	report, err := c.compute()
	computed := c.now()
	ch <- prometheus.MustNewConstMetric(bloemStorageTimestampDesc, prometheus.GaugeValue, float64(computed.UnixNano())/1e9)
	if err != nil {
		ch <- prometheus.MustNewConstMetric(bloemStorageUpDesc, prometheus.GaugeValue, 0)
		return
	}
	ch <- prometheus.MustNewConstMetric(bloemStorageUpDesc, prometheus.GaugeValue, 1)
	ch <- prometheus.MustNewConstMetric(bloemStorageFoldersDesc, prometheus.GaugeValue, float64(len(report.FoldersInTrouble)))
	ch <- prometheus.MustNewConstMetric(bloemStorageFilesDesc, prometheus.GaugeValue, float64(report.FilesInTrouble))
	ch <- prometheus.MustNewConstMetric(bloemStorageRootsDesc, prometheus.GaugeValue, float64(len(report.FallbackRoots)))
}

type bloemStorageResult struct {
	report BloemStorageStatus
	err    error
}

// compute runs the status under the timeout, off the scrape's goroutine so
// a status that blocks cannot hold the scrape past it. Benign concurrent
// scrapes coalesce onto the live in-flight call instead of emitting false
// up=0 errors; once an in-flight call has timed out (stuck), subsequent
// scrapes fail immediately with errBloemStorageStatusBusy.
func (c *BloemStorageCollector) compute() (BloemStorageStatus, error) {
	c.mu.Lock()
	if call := c.inflight; call != nil {
		if call.stuck {
			c.mu.Unlock()
			return BloemStorageStatus{}, errBloemStorageStatusBusy
		}
		c.mu.Unlock()
		timer := time.NewTimer(c.timeout)
		defer timer.Stop()
		select {
		case <-call.done:
			return call.res.report, call.res.err
		case <-timer.C:
			c.mu.Lock()
			call.stuck = true
			c.mu.Unlock()
			return BloemStorageStatus{}, fmt.Errorf("storage status: %w", context.DeadlineExceeded)
		}
	}
	call := &bloemStorageCall{done: make(chan struct{})}
	c.inflight = call
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	go func() {
		defer func() {
			c.mu.Lock()
			if c.inflight == call {
				c.inflight = nil
			}
			c.mu.Unlock()
			close(call.done)
		}()
		defer func() {
			if p := recover(); p != nil {
				call.res = bloemStorageResult{err: fmt.Errorf("storage status panicked: %v", p)}
			}
		}()
		report, err := c.status(ctx)
		call.res = bloemStorageResult{report: report, err: err}
	}()
	timer := time.NewTimer(c.timeout)
	defer timer.Stop()
	select {
	case <-call.done:
		return call.res.report, call.res.err
	case <-timer.C:
		c.mu.Lock()
		call.stuck = true
		c.mu.Unlock()
		return BloemStorageStatus{}, fmt.Errorf("storage status: %w", context.DeadlineExceeded)
	}
}
