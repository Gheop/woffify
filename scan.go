package main

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// textExts are the markup/template extensions scanned in text mode.
var textExts = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".xml": true, ".svg": true,
	".txt": true, ".md": true, ".vue": true, ".hbs": true, ".ejs": true,
	".njk": true, ".twig": true, ".liquid": true, ".mustache": true,
}

var (
	// cssContentDecl matches the value of a CSS `content` declaration, and
	// cssEscape a CSS unicode escape: a backslash then 1-6 hex digits.
	cssContentDecl = regexp.MustCompile(`(?i)content\s*:\s*([^;{}]*)`)
	cssEscape      = regexp.MustCompile(`\\([0-9a-fA-F]{1,6})`)
	// htmlComment and htmlTag strip markup so text mode keeps only visible text.
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
)

// extractCSSCodepoints pulls the code points of `\fXXX`-style escapes found in
// `content` declarations. This is the icon-font case (Font Awesome, icomoon):
// each `content: "\f015"` maps to one glyph the page actually uses.
func extractCSSCodepoints(css string) []rune {
	var cps []rune
	for _, decl := range cssContentDecl.FindAllStringSubmatch(css, -1) {
		for _, esc := range cssEscape.FindAllStringSubmatch(decl[1], -1) {
			if v, err := strconv.ParseInt(esc[1], 16, 32); err == nil && v > 0 && v <= unicode.MaxRune {
				cps = append(cps, rune(v))
			}
		}
	}
	return cps
}

// extractTextCodepoints strips tags and comments, decodes HTML entities, and
// returns the code points of the remaining visible characters. It covers text
// fonts (literal characters in templates); runtime-injected text is not seen.
func extractTextCodepoints(s string) []rune {
	s = htmlComment.ReplaceAllString(s, "")
	s = htmlTag.ReplaceAllString(s, "")
	var cps []rune
	for _, r := range html.UnescapeString(s) {
		if r >= 0x20 && r != 0x7F { // skip control characters
			cps = append(cps, r)
		}
	}
	return cps
}

// extractor returns how a file with extension ext is scanned in mode, or nil
// to skip it.
func extractor(mode, ext string) func(string) []rune {
	switch {
	case ext == ".css" && mode != "text":
		return extractCSSCodepoints
	case textExts[ext] && mode != "css":
		return extractTextCodepoints
	}
	return nil
}

// scanCodepoints walks the given files and directories, extracts code points
// from matching source files, and returns them in first-seen order along with
// the file each was first seen in (for -subset-scan-report).
func scanCodepoints(paths []string, mode string) ([]rune, map[rune]string, error) {
	switch mode {
	case "css", "text", "auto":
	default:
		return nil, nil, fmt.Errorf("unsupported -subset-scan-mode %q (css, text or auto)", mode)
	}
	origin := map[rune]string{}
	var order []rune
	err := walkFiles(paths, true, func(path string, _ bool) error {
		extract := extractor(mode, strings.ToLower(filepath.Ext(path)))
		if extract == nil {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, r := range extract(string(data)) {
			if _, ok := origin[r]; !ok {
				origin[r] = path
				order = append(order, r)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return order, origin, nil
}

func reportScan(cps []rune, origin map[rune]string) {
	fmt.Fprintf(os.Stderr, "woffify: -subset-scan kept %d code point(s):\n", len(cps))
	for _, r := range cps {
		fmt.Fprintf(os.Stderr, "  U+%04X  %s\n", r, origin[r])
	}
}
