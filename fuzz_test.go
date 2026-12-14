package main

import "testing"

// FuzzToSFNT checks that the input dispatch and the WOFF and EOT decoders
// behind it never panic on arbitrary input.
func FuzzToSFNT(f *testing.F) {
	for _, seed := range [][]byte{
		fixture(f), []byte("wOFF"), {},
		append([]byte("ttcf"), make([]byte, 40)...),
		append([]byte{0, 1, 0, 0}, make([]byte, 40)...),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = toSFNT(b)
	})
}
