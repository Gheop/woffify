package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"runtime"
	"strings"
	"testing"
)

func TestDecodeWOFF(t *testing.T) {
	tables := parseSFNTTables(t, fixtureSFNT(t))
	// The head magic number at offset 12 proves the zlib inflate and the
	// offset reconstruction are right.
	if head := tables["head"]; len(head) < 16 || binary.BigEndian.Uint32(head[12:]) != 0x5F0F3CF5 {
		t.Errorf("head table missing or without its magic number: %x", head)
	}
	for _, tag := range []string{"glyf", "loca", "cmap", "hmtx"} {
		if _, ok := tables[tag]; !ok {
			t.Errorf("expected table %q missing", tag)
		}
	}
}

// parseSFNTTables reads the SFNT header and returns each table's data. It also
// checks the invariants: known SFNT version, in-bounds and 4-byte-aligned
// offsets, tags in ascending order.
func parseSFNTTables(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	if len(b) < 12 {
		t.Fatal("SFNT too short")
	}
	switch v := string(b[:4]); v {
	case "\x00\x01\x00\x00", "OTTO", "true", "ttcf":
	default:
		t.Fatalf("unknown SFNT version: %q", v)
	}
	tables := map[string][]byte{}
	prevTag := ""
	for i := range int(binary.BigEndian.Uint16(b[4:])) {
		rec := 12 + 16*i
		if rec+16 > len(b) {
			t.Fatalf("table record %d out of bounds", i)
		}
		tag := string(b[rec : rec+4])
		offset, length := binary.BigEndian.Uint32(b[rec+8:]), binary.BigEndian.Uint32(b[rec+12:])
		if tag <= prevTag || offset%4 != 0 {
			t.Errorf("table %q after %q at offset %d: tags must ascend, offsets be 4-aligned", tag, prevTag, offset)
		}
		if int(offset)+int(length) > len(b) {
			t.Fatalf("table %q out of bounds: offset=%d length=%d size=%d", tag, offset, length, len(b))
		}
		prevTag, tables[tag] = tag, b[offset:offset+length]
	}
	return tables
}

// BenchmarkDecodeWOFF measures the isolated cost of WOFF-to-SFNT decoding, the
// only extra work woffify does compared to a plain woff2 encode.
func BenchmarkDecodeWOFF(b *testing.B) {
	data := fixture(b)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := decodeWOFF(data); err != nil {
			b.Fatal(err)
		}
	}
}

// deflate compresses data with zlib at level.
func deflate(data []byte, level int) []byte {
	var comp bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&comp, level)
	zw.Write(data)
	zw.Close()
	return comp.Bytes()
}

// makeWOFF builds a one-table WOFF 1.0 file whose table stores comp and
// declares origLen decompressed bytes.
func makeWOFF(comp []byte, origLen uint32) []byte {
	const hdr, dirEntry = 44, 20
	b := make([]byte, hdr+dirEntry, hdr+dirEntry+len(comp))
	binary.BigEndian.PutUint32(b[0:], woffSignature)
	binary.BigEndian.PutUint32(b[4:], 0x00010000)
	binary.BigEndian.PutUint16(b[12:], 1) // numTables
	copy(b[hdr:], "glyf")
	binary.BigEndian.PutUint32(b[hdr+4:], hdr+dirEntry) // offset
	binary.BigEndian.PutUint32(b[hdr+8:], uint32(len(comp)))
	binary.BigEndian.PutUint32(b[hdr+12:], origLen)
	b = append(b, comp...)
	binary.BigEndian.PutUint32(b[8:], uint32(len(b))) // total length
	return b
}

func TestDecodeWOFFRejects(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":         {},
		"too short":     {0x77, 0x4F},
		"TTF signature": append([]byte{0x00, 0x01, 0x00, 0x00}, make([]byte, 60)...),
		// A tiny table declaring 4 GiB is rejected without allocating it.
		"huge declared size": makeWOFF(deflate([]byte("x"), zlib.DefaultCompression), 0xFFFFFFFF),
	} {
		if _, err := decodeWOFF(data); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestDecodeWOFFRejectsZlibBomb feeds a table that inflates to 16 MiB but
// declares barely more than its compressed size: it must be rejected without
// inflating the whole stream.
func TestDecodeWOFFRejectsZlibBomb(t *testing.T) {
	comp := deflate(make([]byte, 16<<20), zlib.BestCompression)
	bomb := makeWOFF(comp, uint32(len(comp))+16)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := decodeWOFF(bomb)
	runtime.ReadMemStats(&after)

	if err == nil || !strings.Contains(err.Error(), "declared size") {
		t.Fatalf("want a declared-size error, got %v", err)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 8<<20 {
		t.Fatalf("decoding the bomb allocated %d bytes, want < 8 MiB", alloc)
	}
}
