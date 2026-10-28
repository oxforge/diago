package svg

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/theme"
)

// Title band. A non-empty title is drawn centered in a band
// above the content, in the node (or actor) font at the size
// font.TitleBand gives it, at weight 600. The band grows the canvas; the
// content is shifted down by it. An empty title emits nothing, so plain
// renders are byte-identical.
const titleFontWeight = "600" // semibold, one step above the node label weight

// titleBand returns the title's font size, the band height and the canvas
// width the title needs (font.TitleBand); all three are 0 for an empty
// title.
func titleBand(title string, f theme.FontStyle) (size, height, width float64) {
	return font.TitleBand(title, f.Size, f.Family)
}

// withTitleBand inserts the title element, size large, after the
// background rect (children[0], already sized to the grown canvas) and
// wraps every other child in a group translated down by band. A zero band
// returns children unchanged.
func withTitleBand(children []Element, title string, w, band, size float64, f theme.FontStyle) []Element {
	if band == 0 {
		return children
	}
	label := Text{
		X: w / 2, Y: band / 2,
		Content:          title,
		FontFamily:       f.Family,
		FontSize:         ff(size),
		FontWeight:       titleFontWeight,
		Fill:             f.Color,
		Anchor:           "middle",
		DominantBaseline: "middle",
	}
	if lines := strings.Split(title, "\n"); len(lines) > 1 {
		label.Lines, label.LineHeight, label.Content = lines, font.LineHeight(size), ""
	}
	content := SVGGroup{Transform: fmt.Sprintf("translate(0,%s)", ff(band)), Children: children[1:]}
	return []Element{children[0], label, content}
}
