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

// withTitle prepends the title, centered by display width over the art's
// width, and one blank line, the zero-width runes that open it dropped
// (cells.TrimMarks). An empty title returns art unchanged. The
// second return value is the number of lines prepended (0 or 2), which the
// caller must subtract from its TopRow so grid-row math stays correct.
func withTitle(art, title string) (string, int) {
	if title = cells.TrimMarks(title); title == "" {
		return art, 0
	}
	pad := max(0, (artWidth(art)-cells.Width(title))/2)
	return strings.Repeat(" ", pad) + title + "\n\n" + art, 2
}
