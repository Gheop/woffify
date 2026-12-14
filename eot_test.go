package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// makeEOT wraps an SFNT in a minimal uncompressed EOT container.
func makeEOT(sfnt []byte, flags uint32) []byte {
	header := make([]byte, 82)
	binary.LittleEndian.PutUint32(header[4:], uint32(len(sfnt))) // FontDataSize
	binary.LittleEndian.PutUint32(header[8:], 0x00020001)        // Version
	binary.LittleEndian.PutUint32(header[12:], flags)            // Flags
	binary.LittleEndian.PutUint16(header[34:], eotMagic)         // MagicNumber
	eot := append(header, sfnt...)
	binary.LittleEndian.PutUint32(eot, uint32(len(eot))) // EOTSize
	return eot
}

func TestDecodeEOT(t *testing.T) {
	sfnt := fixtureSFNT(t)
	if got, err := toSFNT(makeEOT(sfnt, 0)); err != nil || !bytes.Equal(got, sfnt) {
		t.Errorf("the SFNT extracted from an EOT does not match the original: %v", err)
	}
	// Compressed EOT (MicroType Express) must be rejected with an error.
	if _, err := decodeEOT(makeEOT(sfnt, eotCompressed)); err == nil {
		t.Error("compressed EOT should be rejected")
	}
	if isEOT(sfnt) {
		t.Error("a TTF should not look like EOT")
	}
	// WOFF2 has no collection format.
	ttc := append([]byte("ttcf"), make([]byte, 60)...)
	for name, data := range map[string][]byte{"bare": ttc, "in EOT": makeEOT(ttc, 0)} {
		if _, err := toSFNT(data); !errors.Is(err, errCollection) {
			t.Errorf("%s font collection: want errCollection, got %v", name, err)
		}
	}
}
