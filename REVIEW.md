# Review instructions

woffify converts untrusted fonts to WOFF2. Output is deterministic, and
byte-identical to `woff2_compress` for TTF/OTF input without subsetting
(README, "How it works" and "Benchmarks"). Review every change against
that first.

## What Important means here

Important is reserved for a change that can:

- change the bytes of an unsubsetted TTF/OTF conversion, make EOT input
  encode differently from the same font as TTF, or lose or alter table
  data when decoding WOFF;
- make output vary between runs, with `-j`, or across a parallel batch;
- let a crafted font or flag value panic, read out of bounds, or use
  memory or time not bounded by the input size;
- convert an unsupported input (collection, WOFF2, compressed or XOR EOT)
  instead of rejecting it with an error;
- leave a partial or overwritten output file, exit 0 after a failed
  conversion, change an exit code (2 usage, 1 conversion), or remove,
  rename or change the default of a flag.

Naming, style and refactoring suggestions are Nit at most. Report at most
five Nits per review. `gofmt` is not run in CI: a formatting diff is a Nit.

## Do not report

- What CI already enforces: `go vet`, `go test` and `go build` on the
  `go.mod` minimum and on stable Go, and the static image build on pull
  requests.
- Suggestions to speed up the Go side: Brotli quality 11 is nearly all
  of the run time. A change that lowers the quality or window, moves
  woff2 past v1.0.2 or replaces the `calloc` in `woff2enc.cc` alters the
  output bytes: that is Important.
- Case-insensitive output collisions and non-Linux stderr: the release
  binary targets Linux only.
- A missing `## Release history` entry in `README.md`: entries are added
  in a separate commit at release time.

## Always check

- cgo: a size guard before each `C.int` or `C.uint` cast, an empty check
  before `&b[0]`, every `hb_*` object destroyed on all paths,
  `HB_MEMORY_MODE_DUPLICATE` kept so C never holds a Go pointer, and the
  encode buffer freed with `C.free`.
- Build pairs define the same symbols: `cgo_static.go` and
  `cgo_dynamic.go` (`noisyCLibs`), `stderr_mute.go` and `stderr_other.go`
  (`quietCStderr`). `go test` never runs with `-tags static`, so
  static-only code is compiled but not tested.
- The Dockerfile copies `*.go *.cc *.h` only: a source file of another
  type is missing from the image.
- The woff2 recipe (tag, SHA, sources, `g++` flags, patch) is repeated in
  `Dockerfile`, `.github/workflows/ci.yml` and `.gitlab-ci.yml`; all three
  change together. A flag change also updates the `ci.yml` cache key,
  which hardcodes `-O2-cstdint`. A patch in `patches/` carries one
  upstream fix and leaves valid fonts byte-identical.
- C dependencies are pinned by tag and verified SHA, the Dockerfile and
  GitLab test images by digest, actions by SHA with a tag comment.
  Dependabot skips `.gitlab-ci.yml`: a Go bump in the Dockerfile needs
  the GitLab test image bumped by hand.
- After `quietCStderr()`, messages go to `errOut`: in dynamic builds
  `os.Stderr` points at `/dev/null`. In pipe mode stdout carries only the
  WOFF2 bytes, and stderr stays empty on success.
- Subsetting: the `-subset-unicodes`, `-subset-text` and `-subset-scan`
  sets are unioned; a scan that finds nothing is an error, never an empty
  or full font; `-drop-hints` and `-retain-gids` require a subset; code
  points above U+10FFFF are refused in `parseCodePoint` and
  `extractCSSCodepoints`.
- A new input path rejects `ttcf` with `errCollection`, and bounds every
  allocation by the bytes actually present, not by a header field.
- A fix for hostile input ships a test that builds the input in code, as
  `woff_test.go` does, and fails without the fix. A new decoder gets a
  fuzz target in `fuzz_test.go`.
- `go.mod` stays free of requirements unless the change states why.

## Evidence

A claim that output bytes change names the font and flags and shows the
diff against `woff2_compress` or the previous release. A claim about
hostile input gives the crafted bytes, or `file:line` and the header
field read. A claim about HarfBuzz or woff2 behaviour without a
reproduction is a question, not a finding.
