package svg

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/theme"
)

// ClassDimmed is the class of an unchanged element in a diff render.
const ClassDimmed = "dimmed"

// RenderOptions parameterizes a status-aware render, a diff's. A nil
// *RenderOptions is the plain render, byte for byte.
type RenderOptions struct {
	// Class returns the CSS class for an element: kind is "node", "edge",
	// "group" or "member" for a flow or class render, or "actor", "lifeline",
	// "interaction", "fragment" or "section" for a sequence render; id is the
	// node id, the logical edge id, the group id, "<node id>/<attributes|
	// methods>/<index>" for a member line, the actor id, the interaction
	// index, the fragment index, or "<fragment>/<section>". "" means no class
	// attribute.
	Class func(kind, id string) string
	// Styles is an extra <style> block emitted after the font faces.
	Styles string
	// MarkerFills maps a class to the arrowhead fill it gets. A marker pair
	// diago-arrow-<class> / diago-arrow-thick-<class> is emitted for a flow
	// render, or diago-arrow-<class> / diago-arrow-open-<class> for a
	// sequence render, per class an edge or interaction actually uses.
	MarkerFills map[string]string
	// StatusPaint makes status the only color on strokes, wires and text:
	// an element's own color sets its fill and nothing else, and an edge,
	// relation or interaction ignores its color. A diff render sets it.
	StatusPaint bool
	// Changes is the change list drawn under the diagram, one row each;
	// none for a plain render or a diff with nothing changed.
	Changes []ChangeLine
	// Caption names the diff's two sides: the change list's first row, with
	// no sample, in the label color; "" for none.
	Caption string
}

func (o *RenderOptions) class(kind, id string) string {
	if o == nil || o.Class == nil {
		return ""
	}
	return o.Class(kind, id)
}

// ownStrokes reports whether an element's own color reaches its strokes,
// wires and text: always, except in a status-paint render.
func (o *RenderOptions) ownStrokes() bool { return o == nil || !o.StatusPaint }

// changes returns the change list to draw; nil for a plain render.
func (o *RenderOptions) changes() []ChangeLine {
	if o == nil {
		return nil
	}
	return o.Changes
}

// caption returns the change list's caption; "" for a plain render.
func (o *RenderOptions) caption() string {
	if o == nil {
		return ""
	}
	return o.Caption
}

// statusMarkerID names the marker an edge of the given class references.
func statusMarkerID(class string, thick bool) string {
	if thick {
		return "diago-arrow-thick-" + class
	}
	return "diago-arrow-" + class
}

// removedDash is the removed elements' dash pattern as a CSS
// stroke-dasharray: theme.DiffRemovedDash, its lengths apart by spaces.
var removedDash = strings.ReplaceAll(theme.DiffRemovedDash, ",", " ")

// DiffStyles is the style block of a diff render, parameterized by the
// theme's diff colors, with the stroke width, dashes and opacities every
// theme shares (theme.DiffStrokeWidth and the rest). Selectors go by
// element type under a classed group because diago's shapes are groups of
// primitives; a label's backing is no shape and takes no status stroke. A
// removed element is dashed, faded and struck through in the removed
// color.
func DiffStyles(th theme.Theme) string {
	shapes := func(class string) string {
		return fmt.Sprintf(".%[1]s rect, .%[1]s polygon, .%[1]s circle, .%[1]s ellipse, .%[1]s path, .%[1]s polyline", class)
	}
	return fmt.Sprintf(`
.dimmed { opacity: %[7]g; }
%[1]s { stroke: %[2]s; stroke-width: %[8]g; }
.added text { fill: %[2]s; font-weight: 600; }
%[3]s { stroke: %[4]s; stroke-width: %[8]g; }
.changed text { fill: %[4]s; font-weight: 600; }
.removed { opacity: %[9]g; }
%[5]s { stroke: %[6]s; stroke-dasharray: %[10]s; }
.removed text { fill: %[6]s; text-decoration: line-through; }
.added rect.backing, .changed rect.backing, .removed rect.backing { stroke: none; }
`, shapes("added"), th.Diff.Added,
		shapes("changed"), th.Diff.Changed,
		shapes("removed"), th.Diff.Removed,
		theme.DiffSameOpacity, theme.DiffStrokeWidth, theme.DiffRemovedOpacity, removedDash)
}

// ClassDiffStyles is DiffStyles plus the per-member rules of a class diff;
// a removed member line takes its fading from .removed.
func ClassDiffStyles(th theme.Theme) string {
	return DiffStyles(th) + fmt.Sprintf(`text.member.added { fill: %s; font-weight: 600; }
text.member.changed { fill: %s; font-weight: 600; }
text.member.removed { fill: %s; text-decoration: line-through; }
`, th.Diff.Added, th.Diff.Changed, th.Diff.Removed)
}

// openStatusMarkerID names the open (async) marker an interaction of the
// given class references.
func openStatusMarkerID(class string) string { return "diago-arrow-open-" + class }

// SequenceDiffStyles is DiffStyles plus the selectors sequence renders
// need: lifelines, dividers and self-loops are <line> elements. A
// section's group sits inside its fragment's, where .changed and .added
// (or .removed) tie on specificity; the nested rules let an added or
// removed section of a changed fragment keep its own color.
func SequenceDiffStyles(th theme.Theme) string {
	return DiffStyles(th) + fmt.Sprintf(`.added line { stroke: %[1]s; stroke-width: %[4]g; }
.changed line { stroke: %[2]s; stroke-width: %[4]g; }
.removed line { stroke: %[3]s; stroke-dasharray: %[5]s; }
.changed .added line { stroke: %[1]s; }
.changed .added text { fill: %[1]s; }
.changed .removed line { stroke: %[3]s; }
.changed .removed text { fill: %[3]s; }
`, th.Diff.Added, th.Diff.Changed, th.Diff.Removed, theme.DiffStrokeWidth, removedDash)
}
