package embeddedsub

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/matroska"
)

// overlappingClustersFixture has n subtitle cues without a relative
// position, each on its own unknown-size cluster. Every cluster holds a
// Timestamp and a Void that jumps to one shared run of chain two-byte Void
// elements, so each cluster walk would walk the same bytes again.
func overlappingClustersFixture(n, chain int) []byte {
	info := el(matroska.IDInfo, uintEl(matroska.IDTimestampScale, 1_000_000))
	tracks := el(matroska.IDTracks, el(matroska.IDTrackEntry,
		uintEl(matroska.IDTrackNumber, 1), uintEl(matroska.IDTrackUID, 7),
		uintEl(matroska.IDTrackType, matroska.TrackTypeSubtitle), strEl(matroska.IDCodecID, "S_TEXT/UTF8")))
	cues := func(pos []uint64) []byte {
		var points [][]byte
		for i, p := range pos {
			points = append(points, el(matroska.IDCuePoint, uintEl(matroska.IDCueTime, uint64(i)),
				el(matroska.IDCueTrackPositions, uintEl(matroska.IDCueTrack, 1), uintEl(matroska.IDCueClusterPosition, p))))
		}
		return el(matroska.IDCues, points...)
	}
	// uintEl writes fixed-width values, so the Cues' length doesn't depend
	// on the positions.
	prefix := len(info) + len(tracks) + len(cues(make([]uint64, n)))
	const head = 4 + 8 + 17 + 9 // cluster ID, unknown size, Timestamp, Void header
	chainStart := prefix + n*head
	pos := make([]uint64, n)
	var clusters []byte
	for i := range n {
		at := prefix + i*head
		pos[i] = uint64(at)
		c := matroska.AppendID(nil, matroska.IDCluster)
		c = matroska.AppendUnknownSize(c)
		c = append(c, uintEl(matroska.IDClusterTimestamp, 0)...)
		c = matroska.AppendID(c, matroska.IDVoid)
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(chainStart-(at+head)))
		size[0] = 0x01
		clusters = append(clusters, append(c, size[:]...)...)
	}
	clusters = append(clusters, bytes.Repeat([]byte{matroska.IDVoid, 0x80}, chain)...)
	segment := bytes.Join([][]byte{info, tracks, cues(pos), clusters}, nil)
	out := el(matroska.IDEBML, strEl(matroska.IDDocType, "matroska"))
	out = matroska.AppendID(out, matroska.IDSegment)
	out = matroska.AppendUnknownSize(out)
	return append(out, segment...)
}

// Cues that send many cluster walks over one shared run of elements must
// not make one window read walk and read far more than the file holds.
func TestReadPacketsBoundsOverlappingClusterWalks(t *testing.T) {
	data := overlappingClustersFixture(1000, maxClusterChildren)
	path := writeFixture(t, data)
	idx, err := ReadIndex(t.Context(), path)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	res, err := ReadPackets(ctx, path, idx, 1, 0, time.Hour, ReadOptions{MaxBytes: WindowMaxBytes})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed once the read passes its work limit", err)
	}
	if res != nil && res.Stats.Bytes > readByteLimit(int64(len(data))) {
		t.Fatalf("read %d bytes of a %d-byte file", res.Stats.Bytes, len(data))
	}
}

func TestFileReaderRefusesReadsPastItsByteLimit(t *testing.T) {
	fr := newFileReader(t.Context(), bytes.NewReader(make([]byte, 64)), 1)
	fr.limitBytes(48)
	buf := make([]byte, 32)
	if _, err := fr.ReadAt(buf, 0); err != nil {
		t.Fatalf("first read: %v", err)
	}
	if _, err := fr.ReadAt(buf, 32); !errors.Is(err, ErrMalformed) {
		t.Fatalf("second read err = %v, want ErrMalformed", err)
	}
}
