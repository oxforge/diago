// Package cells measures text in terminal display cells, the unit text art is
// drawn in: a combining mark, a joiner or a variation selector takes none, a
// wide or fullwidth rune (CJK, most emoji) takes two, and every other rune one.
package cells

import (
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

// Width is the sum of RuneWidth over s's runes. It measures one line: a
// newline is not its concern.
func Width(s string) int {
	n := 0
	for _, r := range s {
		n += RuneWidth(r)
	}
	return n
}
