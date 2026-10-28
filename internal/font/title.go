package font

import "strings"

// Title band metrics, shared by the SVG renderer and the exporters.
const (
	titleSizeDelta = 3.0  // added to the base font size
	titleBandPad   = 16.0 // vertical padding, 8 above and 8 below the text
	titleSidePad   = 20.0 // width reserved around the measured title
)

// TitleBand returns the font size, the band height and the width a diagram
// title needs when drawn above the diagram: the base font size plus 3, a
// height of one size plus 16 px of padding and one LineHeight per further
// line, and the widest line plus 20 px. All three are 0 for an empty title.
func TitleBand(title string, baseSize float64, family string) (size, height, width float64) {
	if title == "" {
		return 0, 0, 0
	}
	size = baseSize + titleSizeDelta
	w, _ := MeasureText(title, size, family)
	extra := float64(strings.Count(title, "\n")) * LineHeight(size)
	return size, size + titleBandPad + extra, w + titleSidePad
}
