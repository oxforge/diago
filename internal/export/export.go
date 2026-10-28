// Package export holds what the draw.io and Excalidraw exporters
// (internal/export/drawio, internal/export/excalidraw) draw alike.
package export

import (
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// LegendInset is how far a class legend sits in from the diagram's left
// side and below its bottom, in px.
const LegendInset = 20.0

// LegendText is a class legend as plain text: one "<kind>: <label>" line
// per entry, a hidden entry (an empty label) left out, as in the SVG; ""
// when no entry shows.
func LegendText(entries []model.LegendEntry) string {
	var lines []string
	for _, e := range entries {
		if e.Label != "" {
			lines = append(lines, e.Kind+": "+e.Label)
		}
	}
	return strings.Join(lines, "\n")
}

// Diff is what a diff export draws beyond its diagram. The exporters take
// nil for a plain export. It carries nothing yet.
type Diff struct{}
