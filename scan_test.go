package main

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func runeSet(r []rune) map[rune]bool {
	m := make(map[rune]bool, len(r))
	for _, x := range r {
		m[x] = true
	}
	return m
}

func TestExtractCSSCodepoints(t *testing.T) {
	css := `
.fa-house::before { content: "\f015"; }
.fa-user::before  { content: '\f007'; }
.emoji::after     { content: "\1F600"; }
.bogus::after     { content: "\FFFFFF"; }
.plain            { color: #fff; }
.text::before     { content: "Chapter "; }
`
	got := extractCSSCodepoints(css)
	slices.Sort(got)
	if want := []rune{0xF007, 0xF015, 0x1F600}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestExtractTextCodepoints(t *testing.T) {
	set := runeSet(extractTextCodepoints(`<div class="ZZZ">Café &#8594;</div><!-- Ω --><span>5&nbsp;&euro;</span>`))
	// Visible text and decoded entities are kept; the attribute value ('Z')
	// and the comment ('Ω') are stripped with the markup.
	for r, want := range map[rune]bool{'C': true, 'a': true, 'f': true, 'é': true, '→': true, '5': true, '€': true, 'Z': false, 'Ω': false} {
		if set[r] != want {
			t.Errorf("%q (U+%04X) in text code points: %v, want %v", r, r, set[r], want)
		}
	}
}

func TestScanCodepoints(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "icons.css"), []byte(`.i::before { content: "\f015"; }`))
	writeFile(t, filepath.Join(dir, "page.html"), []byte(`<p>Zoé</p>`))
	writeFile(t, filepath.Join(dir, "data.bin"), []byte(`\f099 ignored`)) // unknown extension, skipped

	// auto: CSS escapes + HTML text; css: only .css; text: only markup.
	for mode, want := range map[string]map[rune]bool{
		"auto": {0xF015: true, 'Z': true, 'o': true, 'é': true, 0xF099: false},
		"css":  {0xF015: true, 'Z': false},
		"text": {0xF015: false, 'Z': true},
	} {
		cps, origin, err := scanCodepoints([]string{dir}, mode)
		if err != nil {
			t.Fatalf("scanCodepoints %s: %v", mode, err)
		}
		set := runeSet(cps)
		for r, in := range want {
			if set[r] != in {
				t.Errorf("%s: U+%04X found %v, want %v", mode, r, set[r], in)
			}
		}
		if set[0xF015] && origin[0xF015] == "" {
			t.Errorf("%s: origin should point at the source file", mode)
		}
	}
	if _, _, err := scanCodepoints([]string{dir}, "xyz"); err == nil {
		t.Error("invalid mode should error")
	}
}
