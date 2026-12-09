package keyframes

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Silo-Server/silo-server/internal/matroska"
)

// paddedSegment is an EBML header and an unknown-size segment holding only
// two-byte Void elements: no cluster ever ends the top-level walk.
func paddedSegment(voids int) []byte {
	f := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x80, 0x18, 0x53, 0x80, 0x67, 0xFF}
	return append(f, bytes.Repeat([]byte{0xEC, 0x80}, voids)...)
}

// A segment padded with tiny elements must not cost one read per element:
// the walk gives up after maxSegmentElements.
func TestReadMatroskaBoundsThePaddedSegmentWalk(t *testing.T) {
	r := &readCounter{r: bytes.NewReader(paddedSegment(64 * maxSegmentElements))}
	if _, err := readPlanIndex(r, r.r.Size()); !errors.Is(err, ErrNoIndex) {
		t.Fatalf("err = %v, want ErrNoIndex", err)
	}
	if r.reads > maxSegmentElements+8 {
		t.Fatalf("reads = %d, want at most about %d", r.reads, maxSegmentElements)
	}
}

// A BlockGroup padded with elements is refused rather than walked.
func TestBlockGroupWalksAreBounded(t *testing.T) {
	children := bytes.Repeat([]byte{0xEC, 0x80}, 16*maxBlockGroupChildren)
	group := el(idBlockGroup, children)
	r := &readCounter{r: bytes.NewReader(group)}
	_, size, headerLen, err := matroska.ReadElementHeader(r, 0)
	if err != nil {
		t.Fatal(err)
	}
	r.reads = 0
	if _, _, _, _, err := readBlockGroup(r, headerLen, size); err == nil {
		t.Fatal("readBlockGroup accepted a padded block group")
	}
	if r.reads > maxBlockGroupChildren+1 {
		t.Fatalf("readBlockGroup reads = %d, want at most %d", r.reads, maxBlockGroupChildren+1)
	}
	r.reads = 0
	if _, _, err := cueBlockData(r, 0); err == nil {
		t.Fatal("cueBlockData accepted a padded block group")
	}
	if r.reads > maxBlockGroupChildren+1 {
		t.Fatalf("cueBlockData reads = %d, want at most %d", r.reads, maxBlockGroupChildren+1)
	}
}

// cancelAfterOpen is a context that ends right after Load opens the file, so
// only the reads see it cancelled.
type cancelAfterOpen struct {
	context.Context //nolint:containedctx // it is a context, ending after Load's open
	checks          int
}

func (c *cancelAfterOpen) Err() error {
	c.checks++
	if c.checks > 1 {
		return context.Canceled
	}
	return nil
}

// A Load cancelled while it reads stops reading and does not cache the
// cancellation as the file's lasting result.
func TestLoadStopsWhenCancelledAndDoesNotCacheIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.mkv")
	if err := os.WriteFile(path, file(layout{}), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(&cancelAfterOpen{Context: t.Context()}, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Load err = %v, want context.Canceled", err)
	}
	got, err := Load(t.Context(), path)
	wantIndex(t, got, err)
}
