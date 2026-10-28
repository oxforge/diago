// Package cells measures text in terminal display cells, the unit text art is
// drawn in: a combining mark, a joiner or a variation selector takes none, a
// wide or fullwidth rune (CJK, most emoji) takes two, and every other rune one.
package cells

import (
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

// RuneWidth is the number of display cells r takes: 0, 1 or 2.
func RuneWidth(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// TrimMarks is s without the zero-width runes it starts with. Before its
// first rune they have nothing to mark, and text art, which writes a text
// after a pad, a bracket or a prefix of its own, would put them on that.
func TrimMarks(s string) string {
	return strings.TrimLeftFunc(s, func(r rune) bool { return RuneWidth(r) == 0 })
}

// Width is the sum of RuneWidth over s's runes. It measures one line: a
// newline is not its concern.
func Width(s string) int {
	n := 0
	for _, r := range s {
		n += RuneWidth(r)
	}
	return n
}

// Block measures s as the block of lines its "\n" break it into, a blank
// or a trailing line included: the width of its widest line, and the
// number of lines.
func Block(s string) (width, lines int) {
	for l := range strings.SplitSeq(s, "\n") {
		width = max(width, Width(l))
		lines++
	}
	return width, lines
}
