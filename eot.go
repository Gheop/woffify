package main

import (
	"encoding/binary"
	"fmt"
)

const (
	eotMagic      = 0x504C     // stored little-endian at offset 34
	eotCompressed = 0x00000004 // TTEMBED_TTCOMPRESSED: MicroType Express
	eotXOR        = 0x10000000 // TTEMBED_XORENCRYPTDATA
)

// isEOT reports whether data looks like an EOT (Embedded OpenType) file. EOT has
// no leading magic, so we key off the magic number at offset 34 plus a known
// header version.
func isEOT(data []byte) bool {
	if len(data) < 36 || binary.LittleEndian.Uint16(data[34:]) != eotMagic {
		return false
	}
	switch binary.LittleEndian.Uint32(data[8:]) { // Version
	case 0x00010000, 0x00020001, 0x00020002:
		return true
	}
	return false
}

// decodeEOT extracts the SFNT (TTF/OTF) bytes embedded in an EOT file. EOT is a
// container: a header followed by the font data, which is the trailing
// FontDataSize bytes. Only uncompressed EOT is supported — the case every modern
// generator emits; MicroType Express compression is a dead Microsoft format and
// is rejected with a clear message.
func decodeEOT(data []byte) ([]byte, error) {
	if len(data) < 36 {
		return nil, fmt.Errorf("file too short for an EOT header")
	}
	flags := binary.LittleEndian.Uint32(data[12:])
	if flags&eotCompressed != 0 {
		return nil, fmt.Errorf("EOT MicroType Express compression not supported; regenerate from the original TTF/OTF")
	}
	if flags&eotXOR != 0 {
		return nil, fmt.Errorf("XOR-encrypted EOT not supported")
	}
	fontDataSize := binary.LittleEndian.Uint32(data[4:])
	if fontDataSize == 0 || int(fontDataSize) > len(data) {
		return nil, fmt.Errorf("EOT font data size out of range")
	}
	sfnt := data[len(data)-int(fontDataSize):]
	if len(sfnt) >= 4 {
		switch binary.BigEndian.Uint32(sfnt) {
		case ttcfSignature:
			return nil, errCollection
		case 0x00010000, 0x4F54544F, 0x74727565: // 1.0, OTTO, "true"
			return sfnt, nil
		}
	}
	return nil, fmt.Errorf("EOT payload is not a valid SFNT font")
}
