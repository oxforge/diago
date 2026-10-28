// Package export holds what the draw.io and Excalidraw exporters
// (internal/export/drawio, internal/export/excalidraw) draw alike: a class
// legend's text, and a diff's statuses, their paint and its change list.
package export

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// LegendInset is how far a class legend sits in from the diagram's left
// side and below its bottom, in px: model.ListInset, where the SVG starts
// a legend row.
const LegendInset = model.ListInset

// LegendText is a class legend as plain text, a line per entry: the kind
// alone when the label is the kind (the default label, in any case),
// "<kind>: <label>" otherwise, and a hidden entry (an empty label) left
// out, as in the SVG; "" when no entry shows.
func LegendText(entries []model.LegendEntry) string {
	var lines []string
	for _, e := range entries {
		switch {
		case e.Label == "":
		case strings.EqualFold(e.Label, e.Kind):
			lines = append(lines, e.Kind)
		default:
			lines = append(lines, e.Kind+": "+e.Label)
		}
	}
	return strings.Join(lines, "\n")
}

// Diff is what a diff export draws beyond its diagram: each element's
// status, which the pipeline reads from the union as it does for the SVG,
// and the change list under the diagram. The exporters take nil for a
// plain export, and its lookups give every element no status ("").
type Diff struct {
	// Nodes, Edges, Groups and Actors are keyed by id; an edge by its
	// union id, which is <id>__removed for a removed edge whose id the
	// new side took.
	Nodes, Edges, Groups, Actors map[string]diff.Status
	// Members is keyed by MemberKey. A line it does not list follows no
	// status of its own: an unchanged member of a changed class.
	Members map[string]diff.Status
	// Interactions and Fragments are by index, Sections by fragment and
	// section index.
	Interactions []diff.Status
	Fragments    []diff.Status
	Sections     [][]diff.Status
	// Changes is the change list, a row each, and Caption its first row,
	// naming the two sides ("" for none).
	Changes []diff.Change
	Caption string
}

// MemberKey is the Members key of line i of a class's compartment,
// "attributes" or "methods": "<node>/<compartment>/<i>", the SVG's member
// id.
func MemberKey(node, compartment string, i int) string {
	return node + "/" + compartment + "/" + strconv.Itoa(i)
}

// listed is the status a diff lists for id in m, Same when it lists none.
func listed(m map[string]diff.Status, id string) diff.Status {
	if s := m[id]; s != "" {
		return s
	}
	return diff.Same
}

// indexed is listed for an element by index.
func indexed(s []diff.Status, i int) diff.Status {
	if i >= 0 && i < len(s) && s[i] != "" {
		return s[i]
	}
	return diff.Same
}

// Node is node id's status.
func (d *Diff) Node(id string) diff.Status {
	if d == nil {
		return ""
	}
	return listed(d.Nodes, id)
}

// Edge is the status of the edge whose union id is id.
func (d *Diff) Edge(id string) diff.Status {
	if d == nil {
		return ""
	}
	return listed(d.Edges, id)
}

// Group is group id's status.
func (d *Diff) Group(id string) diff.Status {
	if d == nil {
		return ""
	}
	return listed(d.Groups, id)
}

// Actor is actor id's status, which its lifeline and activation bars share.
func (d *Diff) Actor(id string) diff.Status {
	if d == nil {
		return ""
	}
	return listed(d.Actors, id)
}

// Interaction is interaction i's status.
func (d *Diff) Interaction(i int) diff.Status {
	if d == nil {
		return ""
	}
	return indexed(d.Interactions, i)
}

// Fragment is fragment i's status.
func (d *Diff) Fragment(i int) diff.Status {
	if d == nil {
		return ""
	}
	return indexed(d.Fragments, i)
}

// Member is the status of line i of node's compartment ("attributes" or
// "methods"): "" for a line the diff does not list, which follows no
// status of its own.
func (d *Diff) Member(node, compartment string, i int) diff.Status {
	if d == nil {
		return ""
	}
	return d.Members[MemberKey(node, compartment, i)]
}

// Section is section k of fragment i's own status, "" when the diff does
// not list it.
func (d *Diff) Section(i, k int) diff.Status {
	if d == nil || i < 0 || i >= len(d.Sections) || k < 0 || k >= len(d.Sections[i]) {
		return ""
	}
	return d.Sections[i][k]
}

// SectionInFrame is the status section k of fragment i is drawn in: its
// own when it is added, changed or removed, else its fragment's, as the
// SVG draws a same section in its frame's style.
func (d *Diff) SectionInFrame(i, k int) diff.Status {
	if s := d.Section(i, k); s != "" && s != diff.Same {
		return s
	}
	return d.Fragment(i)
}

// StatusColor is a status's color in the theme's diff palette, "" for an
// unchanged element or none.
func StatusColor(s diff.Status, th theme.Theme) string {
	switch s {
	case diff.Added:
		return th.Diff.Added
	case diff.Changed:
		return th.Diff.Changed
	case diff.Removed:
		return th.Diff.Removed
	}
	return ""
}

// Paint is how an element of a status is drawn in a diff export, as the
// SVG's diff styles draw it: an added or changed element stroked and
// lettered in its color, theme.DiffStrokeWidth wide; a removed one in its
// color, dashed, faded and struck through; an unchanged one faded, in its
// own colors.
type Paint struct {
	Color   string  // the stroke and text color; "" keeps the element's own
	Width   float64 // the stroke width; 0 keeps the element's own
	Dash    string  // the stroke's dash pattern, as an SVG stroke-dasharray; "" keeps the element's own
	Opacity int     // in percent: 100 unless the status fades the element
	Strike  bool    // the text struck through
}

// StatusPaint is the Paint of status s under th; an element of no status,
// a plain export's, keeps all of its own.
func StatusPaint(s diff.Status, th theme.Theme) Paint {
	switch s {
	case diff.Added, diff.Changed:
		return Paint{Color: StatusColor(s, th), Width: theme.DiffStrokeWidth, Opacity: 100}
	case diff.Removed:
		return Paint{Color: th.Diff.Removed, Dash: theme.DiffRemovedDash, Opacity: percent(theme.DiffRemovedOpacity), Strike: true}
	case diff.Same:
		return Paint{Opacity: percent(theme.DiffSameOpacity)}
	}
	return Paint{Opacity: 100}
}

// percent is an opacity from 0 to 1 in whole percent.
func percent(opacity float64) int { return int(math.Round(opacity * 100)) }

// Strongest is the one status a text of several lines is drawn in, where a
// format cannot mark each line (an Excalidraw compartment): the lines'
// status when they all share one beside unchanged ones, Changed when they
// mix added, changed or removed, Same when every line is unchanged, and ""
// when no line has a status.
func Strongest(statuses ...diff.Status) diff.Status {
	var out diff.Status
	for _, s := range statuses {
		switch {
		case s == "":
		case s == diff.Same:
			if out == "" {
				out = diff.Same
			}
		case out == "" || out == diff.Same || out == s:
			out = s
		default:
			out = diff.Changed
		}
	}
	return out
}

// Row is one row of a diff export's change list: its element id ("caption",
// or ch#<i> for change i), its text, its color ("" for the caption, which
// has none), and where it sits: from X, its line's middle at Y.
type Row struct {
	ID, Text, Color string
	X, Y            float64
}

// Rows lays the change list out as the SVG does, below a diagram height
// tall and its legend's rows: the caption first, when there is one, then a
// row per change, model.ListRow apart, each text the change's own and its
// color its status's. None for no diff, or a diff with nothing to list.
func (d *Diff) Rows(height float64, legend []model.LegendEntry, th theme.Theme) []Row {
	if d == nil {
		return nil
	}
	top := height
	if len(legend) > 0 {
		top += model.ListHeight(len(legend))
	}
	var rows []Row
	if d.Caption != "" {
		rows = append(rows, Row{ID: "caption", Text: d.Caption, X: model.ListInset, Y: model.ListRowMiddle(top, 0)})
	}
	for i, c := range d.Changes {
		rows = append(rows, Row{ID: fmt.Sprintf("ch#%d", i), Text: c.Text, Color: StatusColor(c.Status, th),
			X: model.ListInset, Y: model.ListRowMiddle(top, len(rows))})
	}
	return rows
}
