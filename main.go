// Command woffify converts WOFF, TTF and OTF fonts to WOFF2, with optional
// glyph subsetting. It is a single self-contained binary: WOFF decoding is done
// in pure Go, subsetting uses HarfBuzz (hb-subset) and WOFF2 encoding uses the
// woff2 reference encoder (Brotli 11), both linked in via cgo.
package main

import (
	"cmp"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

var inputExts = map[string]bool{
	".woff": true, ".ttf": true, ".otf": true, ".eot": true,
}

func main() {
	outDir := flag.String("o", "", "output directory (default: next to each source)")
	recursive := flag.Bool("r", false, "recurse into directories")
	quiet := flag.Bool("q", false, "only print errors")
	jobs := flag.Int("j", runtime.NumCPU(), "number of parallel workers")
	unicodes := flag.String("subset-unicodes", "", "subset to these code point ranges, e.g. 0-FF,20AC,2000-206F")
	text := flag.String("subset-text", "", "subset to the glyphs covering these characters")
	dropHints := flag.Bool("drop-hints", false, "drop hinting when subsetting")
	retainGids := flag.Bool("retain-gids", false, "keep original glyph IDs when subsetting")
	var scanPaths []string
	flag.Func("subset-scan", "derive the subset from code points used in these files/dirs (repeatable)", func(s string) error {
		scanPaths = append(scanPaths, s)
		return nil
	})
	scanMode := flag.String("subset-scan-mode", "auto", "scan mode: auto, css (\\fXXX escapes) or text (literal characters)")
	scanReport := flag.Bool("subset-scan-report", false, "print the code points kept by -subset-scan")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, "usage: woffify [options] <file|dir>...\n",
			"       woffify [options] -   (read font from stdin, write WOFF2 to stdout)\n\n",
			"Convert WOFF/TTF/OTF to WOFF2, with optional subsetting.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	var scanCps []rune
	if len(scanPaths) > 0 {
		cps, origin, err := scanCodepoints(scanPaths, *scanMode)
		if err == nil && len(cps) == 0 {
			err = errors.New("-subset-scan found no code points; refusing to build an empty subset")
		}
		exitOn(os.Stderr, 2, err)
		if *scanReport {
			reportScan(cps, origin)
		}
		scanCps = cps
	}

	opts, err := buildSubsetOptions(*unicodes, *text, scanCps, *dropHints, *retainGids)
	exitOn(os.Stderr, 2, err)

	// Pipe mode: `woffify -` reads a font from stdin and writes WOFF2 to stdout.
	if flag.NArg() == 1 && flag.Arg(0) == "-" {
		errOut := quietCStderr()
		exitOn(errOut, 1, convertStream(os.Stdin, os.Stdout, opts))
		return
	}

	inputs, err := collect(flag.Args(), *recursive)
	exitOn(os.Stderr, 1, err)
	errOut := quietCStderr()
	if failed := run(inputs, *outDir, *jobs, *quiet, opts, errOut); failed > 0 {
		exitOn(errOut, 1, fmt.Errorf("%d/%d conversion(s) failed", failed, len(inputs)))
	}
}

// exitOn prints a non-nil err to w and exits with code: 2 for usage, 1 for a
// conversion.
func exitOn(w io.Writer, code int, err error) {
	if err != nil {
		fmt.Fprintf(w, "woffify: %v\n", err)
		os.Exit(code)
	}
}

// run converts every input with a pool of workers and returns the failure count.
func run(inputs []string, outDir string, jobs int, quiet bool, opts subsetOptions, errOut *os.File) int32 {
	var (
		failed int32
		mu     sync.Mutex // guards failed and the output lines
		wg     sync.WaitGroup
	)

	// Distinct inputs that would write the same file (e.g. same basename in
	// different directories under -r) are all skipped with an error, instead of
	// one silently overwriting another.
	byOut := map[string][]string{}
	for _, in := range inputs {
		out := outputPath(in, outDir)
		byOut[out] = append(byOut[out], in)
	}
	for out, ins := range byOut {
		if len(ins) > 1 {
			fmt.Fprintf(errOut, "woffify: %d inputs map to the same output %q, skipped: %s\n",
				len(ins), out, strings.Join(ins, ", "))
			failed += int32(len(ins))
		}
	}

	queue := make(chan string)
	for range max(jobs, 1) {
		wg.Go(func() {
			for in := range queue {
				line, err := convert(in, outputPath(in, outDir), opts)
				mu.Lock()
				if err != nil {
					fmt.Fprintf(errOut, "woffify: %s: %v\n", in, err)
					failed++
				} else if !quiet {
					fmt.Println(line)
				}
				mu.Unlock()
			}
		})
	}
	for _, in := range inputs {
		if len(byOut[outputPath(in, outDir)]) == 1 {
			queue <- in
		}
	}
	close(queue)
	wg.Wait()
	return failed
}

// transform runs the decode -> subset -> encode pipeline on font bytes and
// returns the WOFF2 bytes.
func transform(data []byte, opts subsetOptions) ([]byte, error) {
	sfnt, err := toSFNT(data)
	if err == nil && opts.active() {
		sfnt, err = subsetSFNT(sfnt, opts)
	}
	if err != nil {
		return nil, err
	}
	return encodeWOFF2(sfnt)
}

// recoverError, deferred, turns a Go panic into an error: a hostile font then
// fails only its own conversion, with a message instead of a stack trace. A
// C-level crash in cgo is not recoverable this way; the fuzzed decoders make Go
// panics unlikely, this is a safety net.
func recoverError(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("panic: %v", p)
	}
}

// convert reads one font file, transforms it and writes the WOFF2 output. It
// returns a one-line size report on success.
func convert(in, out string, opts subsetOptions) (line string, err error) {
	defer recoverError(&err)
	data, err := os.ReadFile(in)
	if err != nil {
		return "", err
	}
	woff2, err := transform(data, opts)
	if err == nil {
		err = writeAtomic(out, woff2)
	}
	if err != nil {
		return "", err
	}
	return sizeReport(in, out, len(data), len(woff2)), nil
}

// writeAtomic writes data to a temp file in the destination directory, then
// renames it into place. The rename is atomic, so a reader never sees a partial
// file and two workers racing on the same path cannot corrupt it (last wins).
func writeAtomic(out string, data []byte) (err error) {
	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".woffify-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), out)
	}
	return err
}

// ttcfSignature starts a font collection (.ttc).
const ttcfSignature = 0x74746366 // "ttcf"

// errCollection rejects font collections, whether bare or wrapped in an EOT.
// The woff2 encoder would take them, but subsetting keeps only the first face,
// and woffify is meant for single web fonts.
var errCollection = errors.New("font collections (.ttc) are not supported; extract a single font first")

// maxStreamBytes bounds the pipe-mode input; far above any real font, it just
// stops an unbounded stdin from exhausting memory.
const maxStreamBytes = 512 << 20 // 512 MiB

// convertStream reads a font from r, transforms it and writes WOFF2 to w. This
// backs the `woffify -` pipe mode (no temp files).
func convertStream(r io.Reader, w io.Writer, opts subsetOptions) (err error) {
	defer recoverError(&err)
	data, err := io.ReadAll(io.LimitReader(r, maxStreamBytes+1))
	if err == nil && len(data) > maxStreamBytes {
		err = fmt.Errorf("input exceeds %d bytes", maxStreamBytes)
	}
	if err != nil {
		return err
	}
	woff2, err := transform(data, opts)
	if err == nil {
		_, err = w.Write(woff2)
	}
	return err
}

// toSFNT returns the SFNT bytes of a font. WOFF 1.0 and EOT are decoded;
// TTF/OTF are returned unchanged; WOFF2 is rejected as it is already the target
// format.
func toSFNT(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("file too short")
	}
	if isEOT(data) { // EOT has no leading magic, detect it first
		return decodeEOT(data)
	}
	switch binary.BigEndian.Uint32(data) {
	case woffSignature:
		return decodeWOFF(data)
	case 0x774F4632: // "wOF2"
		return nil, fmt.Errorf("already WOFF2")
	case ttcfSignature:
		return nil, errCollection
	}
	return data, nil // "OTTO", 0x00010000, "true"
}

// walkFiles calls fn for each file argument (listed is true) and for each file
// under a directory argument, descending into subdirectories only if recursive.
func walkFiles(args []string, recursive bool, fn func(path string, listed bool) error) error {
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if err := fn(arg, true); err != nil {
				return err
			}
			continue
		}
		err = filepath.WalkDir(arg, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case !d.IsDir():
				return fn(path, false)
			case path != arg && !recursive:
				return filepath.SkipDir
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// collect expands the arguments into a list of font files. A file reached
// twice (listed and also under a listed directory) is kept once, so it is not
// mistaken for two inputs colliding on the same output.
func collect(args []string, recursive bool) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	err := walkFiles(args, recursive, func(path string, listed bool) error {
		if !listed && !inputExts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		key := filepath.Clean(path)
		if abs, err := filepath.Abs(path); err == nil {
			key = abs
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func outputPath(in, outDir string) string {
	base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in)) + ".woff2"
	if outDir == "" {
		return filepath.Join(filepath.Dir(in), base)
	}
	return filepath.Join(outDir, base)
}

// buildSubsetOptions turns the CLI subset flags into a subsetOptions value.
// scanCps holds code points already derived by -subset-scan; they are unioned
// with -subset-unicodes and -subset-text.
func buildSubsetOptions(unicodes, text string, scanCps []rune, dropHints, retainGids bool) (subsetOptions, error) {
	opts := subsetOptions{dropHints: dropHints, retainGids: retainGids}
	if unicodes != "" {
		ranges, err := parseUnicodeRanges(unicodes)
		if err != nil {
			return opts, err
		}
		opts.unicodes = ranges
	}
	for _, r := range append([]rune(text), scanCps...) {
		opts.unicodes = append(opts.unicodes, unicodeRange{r, r})
	}
	if (dropHints || retainGids) && !opts.active() {
		return opts, fmt.Errorf("-drop-hints/-retain-gids require a subset (-subset-unicodes, -subset-text or -subset-scan)")
	}
	return opts, nil
}

// parseUnicodeRanges parses "0-FF,20AC,2000-206F" into ranges. Values are hex,
// with an optional U+ prefix.
func parseUnicodeRanges(s string) ([]unicodeRange, error) {
	var ranges []unicodeRange
	for tok := range strings.SplitSeq(s, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		lo, hi, found := strings.Cut(tok, "-")
		if !found {
			hi = lo
		}
		first, errFirst := parseCodePoint(lo)
		last, errLast := parseCodePoint(hi)
		if err := cmp.Or(errFirst, errLast); err != nil {
			return nil, err
		}
		if last < first {
			return nil, fmt.Errorf("invalid range %q", tok)
		}
		ranges = append(ranges, unicodeRange{first, last})
	}
	if len(ranges) == 0 {
		return nil, fmt.Errorf("no code points in %q", s)
	}
	return ranges, nil
}

func parseCodePoint(s string) (rune, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "U+"), "u+")
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid code point %q", s)
	}
	// Beyond U+10FFFF is not Unicode; HarfBuzz would still walk the whole range
	// (0-7FFFFFFF costs ~660 MB), and above 7FFFFFFF the rune turns negative.
	if v > unicode.MaxRune {
		return 0, fmt.Errorf("code point %q is beyond U+10FFFF", s)
	}
	return rune(v), nil
}

func sizeReport(in, out string, srcLen, dstLen int) string {
	var pct float64
	if srcLen > 0 {
		pct = 100 * float64(srcLen-dstLen) / float64(srcLen)
	}
	return fmt.Sprintf("%s -> %s  (%s -> %s, %+.0f%%)",
		in, out, human(srcLen), human(dstLen), -pct)
}

func human(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	size, exp := float64(n)/1024, 0
	for ; size >= 1024; exp++ {
		size /= 1024
	}
	return fmt.Sprintf("%.1f %cB", size, "KMGT"[exp])
}
