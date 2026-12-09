package embeddedsub

import (
	"fmt"
	"sync/atomic"
)

// One ReadPackets call's work is bounded by the size of the file it reads,
// not only by the bytes it holds at once (ReadOptions.MaxBytes). Cues that
// point many clusters at one shared run of elements, or many cues at one
// block, would otherwise make a small file cost gigabytes of reads and
// minutes of CPU while the call holds a process-wide packet-read slot. An
// honest file reads each cluster's elements about once.
const (
	// readSlackBytes is what any read may use beyond twice the file's size:
	// cluster heads, scan windows past the end of a block, and block reads
	// near each other.
	readSlackBytes = 64 << 20
)

// readByteLimit is the most bytes one ReadPackets call reads from a file of
// size bytes.
func readByteLimit(size int64) int64 {
	return 2*max(size, 0) + readSlackBytes
}

// scanStepLimit is the most cluster elements one ReadPackets call walks in
// a file of size bytes: every element takes at least two bytes.
func scanStepLimit(size int64) int64 {
	return max(size, 0)/2 + maxClusterChildren
}

// errReadWork reports a read that would pass its work limit. It is
// ErrMalformed: an honest file never needs that much.
func errReadWork(what string, limit int64) error {
	return fmt.Errorf("%w: the read would take more than %d %s", ErrMalformed, limit, what)
}

// workLimit counts one read's work against its limit.
type workLimit struct {
	used  atomic.Int64
	limit int64
}

// take counts n units, reporting false once the total passes the limit. A
// zero limit is unlimited.
func (w *workLimit) take(n int64) bool {
	if w == nil || w.limit <= 0 {
		return true
	}
	return w.used.Add(n) <= w.limit
}

// limitBytes makes fr refuse reads, with ErrMalformed, once they would read
// more than limit bytes in total.
func (fr *fileReader) limitBytes(limit int64) {
	fr.work = &workLimit{limit: limit}
}

// countScanStep counts one cluster element walked by this read.
func (m *matroskaRead) countScanStep() error {
	if !m.scanSteps.take(1) {
		return errReadWork("cluster elements", m.scanSteps.limit)
	}
	return nil
}
