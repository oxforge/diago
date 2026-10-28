package schema

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/cells"
)

// singleLine returns s with every control character written as its escape:
// \n, \t, \r, or \uXXXX for the rest. A field drawn on one line never breaks
// its row, and no character XML forbids reaches an SVG.
func singleLine(s string) string { return escapeControls(s, false) }

// escaped reports whether r is a character no id may hold and a text field
// writes as its escape: a C0 control character, DEL, or one of the
// noncharacters U+FFFE and U+FFFF, which XML forbids.
func escaped(r rune) bool { return r < 0x20 || r == 0x7f || r == 0xfffe || r == 0xffff }

// hasControl reports whether s holds a character escaped reports.
func hasControl(s string) bool { return strings.ContainsFunc(s, escaped) }

// multiLine is singleLine for a field whose "\n" (or "\r\n") breaks it into
// lines: a node's, an edge's or a group's label, a relation's label and its
// cardinalities, a package's label, a sequence actor's or message's label or
// a section's guard, a diagram title. Every line is kept, a blank or a
// trailing one included.
func multiLine(s string) string {
	return escapeControls(strings.ReplaceAll(s, "\r\n", "\n"), true)
}

// optionalLines is multiLine for a field whose empty value stands for
// none: an edge's, a relation's or a message's label, a cardinality, a
// group's or a package's title, a guard, a diagram title. A text whose
// every line has no display width once its spaces are trimmed (blank
// lines, newlines alone, zero-width runes alone) draws nothing, so it is
// none too, and no stage sees a box with nothing in it. A node's and an
// actor's label, which their own boxes hold whatever it reads, keep
// multiLine.
func optionalLines(s string) string {
	s = multiLine(s)
	for l := range strings.SplitSeq(s, "\n") {
		if cells.Width(strings.TrimSpace(l)) > 0 {
			return s
		}
	}
	return ""
}

// escapeControls returns s with every character escaped reports written
// as its escape: \n, \t, \r, or \uXXXX for the rest. When keepNewline,
// a "\n" stays a line break. s comes back as it is when it holds none.
func escapeControls(s string, keepNewline bool) string {
	needs := func(r rune) bool {
		if r == '\n' {
			return !keepNewline
		}
		return escaped(r)
	}
	if !strings.ContainsFunc(s, needs) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case !needs(r):
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// singleLines is singleLine over each of ss; nil stays nil.
func singleLines(ss []string) []string {
	if ss == nil {
		return nil
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = singleLine(s)
	}
	return out
}
