package text

import (
	"strings"

	"github.com/oxforge/diago/internal/cells"
)

// artWidth is the widest line of art in display cells, trailing blanks
// excluded.
func artWidth(art string) int {
	width := 0
	for _, l := range strings.Split(art, "\n") {
		if n := cells.Width(strings.TrimRight(l, " ")); n > width {
			width = n
		}
	}
	return width
}

// withTitle prepends the title, one row per line, each centered by display
// width over the art's width, and one blank line, the zero-width runes that
// open a line dropped (cells.TrimMarks). An empty title returns art
// unchanged. The second return value is the number of lines prepended (the
// title's rows plus the blank one, 0 for none), which the caller must
// subtract from its TopRow so grid-row math stays correct.
func withTitle(art, title string) (string, int) {
	if strings.TrimSpace(cells.TrimMarks(title)) == "" {
		return art, 0
	}
	lines := strings.Split(title, "\n")
	width := artWidth(art)
	var b strings.Builder
	for _, l := range lines {
		l = cells.TrimMarks(l)
		b.WriteString(strings.Repeat(" ", max(0, (width-cells.Width(l))/2)) + l + "\n")
	}
	return b.String() + "\n" + art, len(lines) + 1
}
