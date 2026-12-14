package main

import (
	"bytes"
	"reflect"
	"sync"
	"testing"
)

func TestParseUnicodeRanges(t *testing.T) {
	for in, want := range map[string][]unicodeRange{
		"0-FF":               {{0x00, 0xFF}},
		"20AC":               {{0x20AC, 0x20AC}},
		"U+0000-00FF,U+20AC": {{0x00, 0xFF}, {0x20AC, 0x20AC}},
		"0-FF, 2000-206F ":   {{0x00, 0xFF}, {0x2000, 0x206F}},
	} {
		if got, err := parseUnicodeRanges(in); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseUnicodeRanges(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "xyz", "FF-0", "0-", "-FF", "110000", "0-7FFFFFFF", "80000000", "0-FFFFFFFF"} {
		if _, err := parseUnicodeRanges(bad); err == nil {
			t.Errorf("parseUnicodeRanges(%q): expected an error", bad)
		}
	}
}

func TestBuildSubsetOptions(t *testing.T) {
	for _, tt := range []struct {
		unicodes, text string
		scanned        []rune
		active         bool
	}{
		{"", "", nil, false},
		{"0-FF", "", nil, true},
		{"", "", []rune{0xF015}, true},
	} {
		if o, _ := buildSubsetOptions(tt.unicodes, tt.text, tt.scanned, false, false); o.active() != tt.active {
			t.Errorf("%+v: active() = %v", tt, !tt.active)
		}
	}
	if o, err := buildSubsetOptions("", "AZ", nil, false, false); err != nil || len(o.unicodes) != 2 {
		t.Errorf("text %q should yield 2 ranges, got %v, %v", "AZ", o.unicodes, err)
	}
	if _, err := buildSubsetOptions("", "", nil, true, false); err == nil {
		t.Error("-drop-hints without a subset set should error")
	}
}

// TestPipeline runs the cgo path end to end (WOFF -> SFNT -> subset -> WOFF2)
// and checks the output is deterministic.
func TestPipeline(t *testing.T) {
	sfnt := fixtureSFNT(t)
	full, err := encodeWOFF2(sfnt)
	if err != nil || !isWOFF2(full) {
		t.Fatalf("encodeWOFF2 did not give a WOFF2 file: %v", err)
	}
	sub, err := subsetSFNT(sfnt, subsetOptions{unicodes: []unicodeRange{{0x41, 0x5A}}}) // A-Z
	if err != nil || len(sub) >= len(sfnt) {
		t.Fatalf("subsetSFNT: %d bytes from %d, %v", len(sub), len(sfnt), err)
	}
	if subW, err := encodeWOFF2(sub); err != nil || len(subW) >= len(full) {
		t.Errorf("subset WOFF2 (%d) should be smaller than full WOFF2 (%d): %v", len(subW), len(full), err)
	}

	// The pipe path gives the same bytes.
	var out bytes.Buffer
	if err := convertStream(bytes.NewReader(fixture(t)), &out, subsetOptions{}); err != nil || !bytes.Equal(out.Bytes(), full) {
		t.Errorf("convertStream differs from encodeWOFF2: %v", err)
	}

	// Concurrent encodes, like a batch run, each after encoding another font
	// to dirty the C heap. The v0.2.2 bug (uninitialized encode buffer, random
	// padding bytes) only showed up in batches: re-encoding the same font
	// reuses a buffer holding the same bytes, which hides it.
	outs := make([][]byte, 8)
	errs := make([]error, len(outs))
	var wg sync.WaitGroup
	for i := range outs {
		wg.Go(func() {
			if _, errs[i] = encodeWOFF2(sub); errs[i] == nil {
				outs[i], errs[i] = encodeWOFF2(sfnt)
			}
		})
	}
	wg.Wait()
	for i, next := range outs {
		if errs[i] != nil || !bytes.Equal(full, next) {
			t.Fatalf("encodeWOFF2 is not deterministic (run %d differs: %v)", i, errs[i])
		}
	}
}
