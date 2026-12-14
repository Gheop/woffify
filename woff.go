package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math/bits"
	"sort"
)

// woffSignature is the magic number of a WOFF 1.0 file ("wOFF").
const woffSignature = 0x774F4646

var be = binary.BigEndian

// decodeWOFF rebuilds the original SFNT (TTF/OTF) bytes from a WOFF 1.0 file.
// WOFF 1.0 is just a container: each SFNT table is stored either raw or
// zlib-compressed, so the reconstruction is lossless.
//
// Reference: https://www.w3.org/TR/WOFF/ (sections 3 and 4).
func decodeWOFF(b []byte) ([]byte, error) {
	if len(b) < 44 {
		return nil, fmt.Errorf("file too short for a WOFF header")
	}
	if be.Uint32(b) != woffSignature {
		return nil, fmt.Errorf("missing WOFF signature (not a .woff file)")
	}
	numTables := int(be.Uint16(b[12:]))
	if 44+20*numTables > len(b) {
		return nil, fmt.Errorf("truncated table directory (table %d/%d)", (len(b)-44)/20, numTables)
	}

	// Directory entries are 20 bytes: tag, offset, compLength, origLength,
	// origChecksum. A valid SFNT requires the table records sorted by tag.
	dir := make([][]byte, numTables)
	for i := range dir {
		dir[i] = b[44+20*i : 64+20*i]
	}
	sort.Slice(dir, func(i, j int) bool { return be.Uint32(dir[i]) < be.Uint32(dir[j]) })

	tables := make([][]byte, numTables)
	size := 12 + 16*numTables // SFNT header + table records
	for i, e := range dir {
		offset, compLen, origLen := int(be.Uint32(e[4:])), int(be.Uint32(e[8:])), be.Uint32(e[12:])
		if offset+compLen > len(b) {
			return nil, fmt.Errorf("table data out of bounds (tag %s)", tagString(e))
		}
		data := b[offset : offset+compLen]
		if uint32(compLen) < origLen {
			var err error
			if data, err = zlibInflate(data, origLen); err != nil {
				return nil, fmt.Errorf("decompressing table %s: %w", tagString(e), err)
			}
		}
		if uint32(len(data)) != origLen {
			return nil, fmt.Errorf("table %s: got %d bytes, want %d", tagString(e), len(data), origLen)
		}
		tables[i] = data
		size += align4(len(data))
	}

	// The buffer starts zeroed, which also pads each table to 4 bytes.
	out := make([]byte, size)
	var searchRange, entrySelector uint16
	if numTables > 0 {
		entrySelector = uint16(bits.Len(uint(numTables)) - 1)
		searchRange = 16 << entrySelector
	}
	be.PutUint32(out, be.Uint32(b[4:])) // flavor
	be.PutUint16(out[4:], uint16(numTables))
	be.PutUint16(out[6:], searchRange)
	be.PutUint16(out[8:], entrySelector)
	be.PutUint16(out[10:], uint16(numTables*16)-searchRange)
	pos := 12 + 16*numTables
	for i, e := range dir {
		rec := out[12+16*i:]
		copy(rec[0:4], e[0:4])   // tag
		copy(rec[4:8], e[16:20]) // checksum
		be.PutUint32(rec[8:], uint32(pos))
		copy(rec[12:16], e[12:16]) // length
		copy(out[pos:], tables[i])
		pos += align4(len(tables[i]))
	}
	return out, nil
}

// zlibMaxRatio is the largest expansion zlib's deflate can achieve (~1032:1).
const zlibMaxRatio = 1032

// zlibInflate decompresses a zlib stream of known decompressed size. The input
// is untrusted: it inflates at most origLen+1 bytes, so a small table that
// expands to gigabytes (a zlib bomb) is rejected instead of exhausting memory.
func zlibInflate(src []byte, origLen uint32) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// origLen comes from the file too: never preallocate more than src can
	// actually inflate to.
	capHint := min(uint64(origLen), uint64(len(src))*zlibMaxRatio)
	buf := bytes.NewBuffer(make([]byte, 0, capHint))
	if _, err := io.Copy(buf, io.LimitReader(r, int64(origLen)+1)); err != nil {
		return nil, err
	}
	if uint64(buf.Len()) > uint64(origLen) {
		return nil, fmt.Errorf("inflates past its declared size of %d bytes", origLen)
	}
	return buf.Bytes(), nil
}

func align4(n int) int { return (n + 3) &^ 3 }

// tagString prints a table tag, with non-printable bytes as dots.
func tagString(tag []byte) string {
	b := []byte(string(tag[:4]))
	for i, c := range b {
		if c < 0x20 || c > 0x7e {
			b[i] = '.'
		}
	}
	return string(b)
}
