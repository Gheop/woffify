package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary act as the woffify command when
// WOFFIFY_TEST_MAIN=1, so the CLI tests below run the real main(): flag
// parsing, exit codes, and messages written past the muted C stderr.
func TestMain(m *testing.M) {
	if os.Getenv("WOFFIFY_TEST_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fixture returns the test font, a WOFF 1.0 file.
func fixture(t testing.TB) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/DejaVuSerif.woff")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixtureSFNT returns the test font decoded to SFNT.
func fixtureSFNT(t testing.TB) []byte {
	t.Helper()
	sfnt, err := decodeWOFF(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	return sfnt
}

// writeFile writes data to path, creating its parent directories.
func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func isWOFF2(b []byte) bool { return bytes.HasPrefix(b, []byte("wOF2")) }

// runCLI runs woffify with args and stdin, and returns its exit code, stdout
// and stderr.
func runCLI(t *testing.T, stdin []byte, args ...string) (int, []byte, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "WOFFIFY_TEST_MAIN=1")
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if exitErr := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("run woffify: %v", err)
	}
	return cmd.ProcessState.ExitCode(), stdout, stderr.String()
}

func TestCLI(t *testing.T) {
	font := fixture(t)
	dir := t.TempDir()
	junk, emptyScan, src, out := filepath.Join(dir, "junk.ttf"), filepath.Join(dir, "scan"),
		filepath.Join(dir, "Serif.woff"), filepath.Join(dir, "out")
	writeFile(t, junk, []byte("not a font at all"))
	writeFile(t, filepath.Join(emptyScan, "a.css"), []byte("p { color: red }"))
	writeFile(t, src, font)
	ttc := append([]byte("ttcf"), make([]byte, 60)...)
	// A small subset keeps the Brotli step fast.
	subset := []string{"-subset-unicodes", "41-5A"}

	for _, tt := range []struct {
		name     string
		stdin    []byte
		args     []string
		code     int
		inStderr string
	}{
		{"no arguments", nil, nil, 2, "usage: woffify"},
		{"hint flag without subset", nil, []string{"-drop-hints", "x.ttf"}, 2, "require a subset"},
		{"code point beyond Unicode", nil, []string{"-subset-unicodes", "110000", "x.ttf"}, 2, "beyond U+10FFFF"},
		{"scan finds nothing", nil, []string{"-subset-scan", emptyScan, "x.ttf"}, 2, "found no code points"},
		{"missing input", nil, []string{filepath.Join(dir, "nope.ttf")}, 1, "nope.ttf"},
		{"invalid font", nil, []string{"-o", dir, junk}, 1, "1/1 conversion(s) failed"},
		{"collection on stdin", ttc, []string{"-"}, 1, errCollection.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, tt.stdin, tt.args...)
			if code != tt.code || !strings.Contains(stderr, tt.inStderr) {
				t.Errorf("exit code %d, stderr %q; want %d and %q", code, stderr, tt.code, tt.inStderr)
			}
		})
	}

	t.Run("convert a file", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, nil, append(subset, "-o", out, src)...)
		b, _ := os.ReadFile(filepath.Join(out, "Serif.woff2"))
		if code != 0 || !strings.Contains(string(stdout), "Serif.woff2") || !isWOFF2(b) {
			t.Errorf("exit code %d, stdout %q, stderr %q, output is WOFF2: %v", code, stdout, stderr, isWOFF2(b))
		}
	})
	t.Run("pipe mode", func(t *testing.T) {
		code, stdout, stderr := runCLI(t, font, append(subset, "-")...)
		if code != 0 || !isWOFF2(stdout) || stderr != "" {
			t.Errorf("exit code %d, stdout is WOFF2: %v, stderr %q (want silent)", code, isWOFF2(stdout), stderr)
		}
	})
}
