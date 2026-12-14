package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOutputPath(t *testing.T) {
	for _, tt := range []struct{ in, outDir, want string }{
		{"a/Font.ttf", "", filepath.Join("a", "Font.woff2")},
		{"a/Font.ttf", "dist", filepath.Join("dist", "Font.woff2")},
		{"Font.woff", "", "Font.woff2"},
		{"x/y/Cool-Regular.otf", "out", filepath.Join("out", "Cool-Regular.woff2")},
	} {
		if got := outputPath(tt.in, tt.outDir); got != tt.want {
			t.Errorf("outputPath(%q,%q) = %q, want %q", tt.in, tt.outDir, got, tt.want)
		}
	}
}

func TestCollect(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.ttf", "b.woff", "note.txt", "sub/c.otf"} { // note.txt: not a font
		writeFile(t, filepath.Join(dir, name), []byte("x"))
	}
	a := filepath.Join(dir, "a.ttf")
	for _, tt := range []struct {
		name      string
		args      []string
		recursive bool
		want      int
	}{
		{"non-recursive", []string{dir}, false, 2},
		{"recursive", []string{dir}, true, 3},
		// The same file reached twice (listed, and under a listed directory,
		// via a non-canonical path) is kept once.
		{"duplicates", []string{dir, a, dir + "/./a.ttf"}, false, 2},
	} {
		if got, err := collect(tt.args, tt.recursive); err != nil || len(got) != tt.want {
			t.Errorf("%s: got %v, %v; want %d files", tt.name, got, err, tt.want)
		}
	}
	if _, err := collect([]string{filepath.Join(dir, "nope.ttf")}, false); err == nil {
		t.Error("missing path should error")
	}
}

// TestRunOutputCollision verifies that two inputs mapping to the same output are
// skipped with a failure, the unique input is still converted, and no temp file
// is left behind (atomic write).
func TestRunOutputCollision(t *testing.T) {
	woff, src, out := fixture(t), t.TempDir(), t.TempDir()
	for _, name := range []string{"a/Font.woff", "b/Font.woff", "Unique.woff"} {
		writeFile(t, filepath.Join(src, name), woff)
	}
	inputs, err := collect([]string{src}, true)
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "err")
	if err != nil {
		t.Fatal(err)
	}
	defer errFile.Close()

	if failed := run(inputs, out, 2, true, subsetOptions{}, errFile); failed != 2 {
		t.Errorf("expected 2 failures for the colliding group, got %d", failed)
	}
	// Only Unique.woff2: no Font.woff2, no leftover temp file.
	var names []string
	entries, _ := os.ReadDir(out)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !reflect.DeepEqual(names, []string{"Unique.woff2"}) {
		t.Errorf("output directory holds %v, want only Unique.woff2", names)
	}
}

// panicReader panics on its first read, standing in for a panic anywhere in
// the pipe-mode pipeline.
type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("boom") }

func TestConvertStreamRecoversPanic(t *testing.T) {
	var out bytes.Buffer
	if err := convertStream(panicReader{}, &out, subsetOptions{}); err == nil || err.Error() != "panic: boom" {
		t.Fatalf("want the panic as an error, got %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout must stay empty after a panic, got %d bytes", out.Len())
	}
}
