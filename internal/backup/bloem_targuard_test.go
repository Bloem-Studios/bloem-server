package backup

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"testing"
)

func buildRawTarHeader(name string, typeflag byte, size int64) []byte {
	hdr := make([]byte, 512)
	copy(hdr[0:100], name)
	copy(hdr[100:108], "0000644\x00")
	copy(hdr[108:116], "0000000\x00")
	copy(hdr[116:124], "0000000\x00")
	copy(hdr[124:136], fmt.Sprintf("%011o\x00", size))
	copy(hdr[136:148], "00000000000\x00")
	for i := 148; i < 156; i++ {
		hdr[i] = ' '
	}
	hdr[156] = typeflag
	copy(hdr[257:263], "ustar\x00")
	copy(hdr[263:265], "00")
	var sum int64
	for _, b := range hdr {
		sum += int64(b)
	}
	copy(hdr[148:156], fmt.Sprintf("%06o\x00 ", sum))
	return hdr
}

func buildPAXRecord(key, value string) []byte {
	body := fmt.Sprintf("%s=%s\n", key, value)
	n := len(body) + 1
	for {
		rec := fmt.Sprintf("%d %s", n, body)
		if len(rec) == n {
			return []byte(rec)
		}
		n = len(rec)
	}
}

func padTarBlock(data []byte) []byte {
	rem := len(data) % 512
	if rem == 0 {
		return data
	}
	out := make([]byte, len(data)+(512-rem))
	copy(out, data)
	return out
}

func TestTarGuardRejectsRepeatedPAXRecords(t *testing.T) {
	pax1 := buildPAXRecord("path", "file-one.txt")
	pax2 := buildPAXRecord("size", "4")

	var buf bytes.Buffer
	buf.Write(buildRawTarHeader("pax1", 'x', int64(len(pax1))))
	buf.Write(padTarBlock(pax1))
	buf.Write(buildRawTarHeader("pax2", 'x', int64(len(pax2))))
	buf.Write(padTarBlock(pax2))
	buf.Write(buildRawTarHeader("file-one.txt", '0', 4))
	buf.Write(padTarBlock([]byte("data")))
	buf.Write(make([]byte, 1024))

	tr := tar.NewReader(newTarGuard(&buf))
	_, err := tr.Next()
	if !errors.Is(err, errTarShape) {
		t.Fatalf("Next() error = %v, want %v", err, errTarShape)
	}
}

func TestTarGuardAllowsSeparatePAXRecordPerRegularFile(t *testing.T) {
	pax1 := buildPAXRecord("path", "first-file.txt")
	pax2 := buildPAXRecord("path", "second-file.txt")

	var buf bytes.Buffer
	buf.Write(buildRawTarHeader("pax1", 'x', int64(len(pax1))))
	buf.Write(padTarBlock(pax1))
	buf.Write(buildRawTarHeader("first-file.txt", '0', 3))
	buf.Write(padTarBlock([]byte("one")))
	buf.Write(buildRawTarHeader("pax2", 'x', int64(len(pax2))))
	buf.Write(padTarBlock(pax2))
	buf.Write(buildRawTarHeader("second-file.txt", '0', 3))
	buf.Write(padTarBlock([]byte("two")))
	buf.Write(make([]byte, 1024))

	guard := newTarGuard(&buf)
	tr := tar.NewReader(guard)

	for _, want := range []struct {
		name string
		body string
	}{
		{"first-file.txt", "one"},
		{"second-file.txt", "two"},
	} {
		hdr, err := tr.Next()
		if err != nil {
			t.Fatalf("Next(%s) error = %v", want.name, err)
		}
		if err := guard.checkEntry(hdr.Size); err != nil {
			t.Fatalf("checkEntry(%s) error = %v", want.name, err)
		}
		got, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("ReadAll(%s) error = %v", want.name, err)
		}
		if hdr.Name != want.name || string(got) != want.body {
			t.Fatalf("entry = (%q, %q), want (%q, %q)", hdr.Name, string(got), want.name, want.body)
		}
	}
	if _, err := tr.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("final Next() error = %v, want io.EOF", err)
	}
}

func TestTarGuardRejectsPAXSizePaddingOverflow(t *testing.T) {
	for _, size := range []int64{math.MaxInt64, math.MaxInt64 - 510} {
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			pax := buildPAXRecord("size", fmt.Sprintf("%d", size))

			var buf bytes.Buffer
			buf.Write(buildRawTarHeader("pax", 'x', int64(len(pax))))
			buf.Write(padTarBlock(pax))
			buf.Write(buildRawTarHeader("huge.bin", '0', 0))
			buf.Write(make([]byte, 1024))

			tr := tar.NewReader(newTarGuard(&buf))
			_, err := tr.Next()
			if !errors.Is(err, errTarShape) {
				t.Fatalf("Next() error = %v, want %v", err, errTarShape)
			}
		})
	}
}
