// Package size measures every node (S1).
package size

import (
	"context"
	"math"
	"strings"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// MeasureFunc measures text in a font at a size in px: its width and its
// height, one line height per line.
type MeasureFunc func(text string, sizePx float64, family string) (w, h float64)

// Font is a font family and a size in px.
type Font struct {
	Family string
	Size   float64
}

// Options carries S1's values from the Config (S14), and for a diff's
// union the line counts of its versions (Counts). With Cells set, every
// length is in character cells and text is measured by its terminal
// display width (cells.Width); Measure and the fonts are then unused.
type Options struct {
	Cells            bool
	Measure          MeasureFunc
	NodeFont         Font
	MemberFont       Font
	LabelFont        Font    // edge labels and cardinalities (S10)
	GroupFont        Font    // group titles (S9)
	WrapWidth        float64 // a label line wraps where it would grow wider
	PadX, PadY       float64 // label padding inside a node, on each side
	MinW, MinH       float64 // the smallest node box
	CylinderCap      float64 // screen: the height a cylinder adds for its caps
	ParallelogramPad float64 // screen: the width a parallelogram adds beside its slant
	DiamondPad       float64 // cells: the width a diamond adds for its decoration
	ClassPadX        float64 // screen: record-box padding beside the text
	ClassPadY        float64 // screen: record-box padding above and below a compartment
	ClassMinW        float64 // screen: the narrowest record-box text

	// Counts sizes a diff's union (S13, Diff; S1, Parallel labels in a
	// diff): per node id, the line count its own version's layout gives
	// its label. Set, the graph forms no parallel group of its own and a
	// compact label it lists takes that count; nil outside a diff.
	Counts map[string]int
}

// Size is a node's measured box in the output frame: W is horizontal.
type Size struct {
	W, H    float64
	Lines   []string                 // wrapped label lines; nil for one line without "\n"
	Members *model.PositionedMembers // a class node's record box; nil otherwise
}

// Unit-free shape ratios and counts (S1).
const (
	diamondScale   = 1.5 // a diamond's allowance for its text
	explicitAspect = 2.5 // the width-to-height floor of a box with explicit lines
	moreLines      = 3   // the line counts a compact label tries past its wrap's
)

// noise is S1's float tolerance, a millionth of a unit: a compact label's
// splits and counts within it of each other tie.
const noise = 1e-6

// Measure sizes every node of g, in order (S1). On screen, a compact
// label whose node has siblings in g wraps with them (Parallel labels),
// which is all S1 reads g's edges and groups for; in a diff's union
// (o.Counts set) it takes its own version's line count instead. Each
// node's node_sized record logs its box and its lines: a label's, or a
// record box's header, attributes and methods.
func Measure(ctx context.Context, g model.Graph, o Options) []Size {
	nodes := g.Nodes
	out := make([]Size, len(nodes))
	labels := make([]screenLabel, len(nodes)) // on screen, per node with a label box
	for i, n := range nodes {
		switch {
		case n.Members != nil:
			out[i] = record(n, o)
		case o.Cells:
			out[i] = cellBox(n, o)
		default:
			labels[i] = screenLabelOf(ctx, n, o)
		}
	}
	if !o.Cells {
		if o.Counts != nil {
			for i, n := range nodes {
				versioned(ctx, n.ID, &labels[i], o.Counts)
			}
		} else {
			for _, members := range parallelGroups(g, labels) {
				wrapAlike(ctx, nodes, members, labels)
			}
		}
		for i, n := range nodes {
			if n.Members == nil {
				w, h := labels[i].box(labels[i].lines)
				out[i] = Size{W: w, H: h, Lines: lineList(labels[i].lines, n.Label)}
			}
		}
	}
	for i, n := range nodes {
		lines := max(1, len(out[i].Lines))
		if m := out[i].Members; m != nil {
			lines = len(m.Header) + len(m.Attributes) + len(m.Methods)
		}
		layoutdbg.Decision(ctx, "node_sized",
			"phase", "size", "module", "diago", "spec_ref", "S1",
			"node", n.ID, "width", out[i].W, "height", out[i].H,
			"lines", lines, "record", n.Members != nil)
	}
	return out
}

// screenLabel is a node's label on screen as S1 sizes it: its lines, the
// box that measures a set of its lines, and, for a compact label, every
// line count it tried (Compact labels).
type screenLabel struct {
	lines []string
	box   func(lines []string) (w, h float64)
	tried *tried // nil unless the label compacts
}

// tried is a compact label's trials (S1, Compact labels): from its wrap's
// own line count, first, on, each count's balanced wrap and its box's
// width, and own, the index of the count the label keeps alone.
type tried struct {
	first  int
	lines  [][]string
	widths []float64
	own    int
}

func screenLabelOf(ctx context.Context, n model.Node, o Options) screenLabel {
	// a compact label measures the same runs of words for every line count
	// it tries, so each text is measured once
	measured := map[string]float64{}
	width := func(s string) float64 {
		w, ok := measured[s]
		if !ok {
			w, _ = o.Measure(s, o.NodeFont.Size, o.NodeFont.Family)
			measured[s] = w
		}
		return w
	}
	_, lineH := o.Measure("X", o.NodeFont.Size, o.NodeFont.Family)
	explicit := strings.Contains(n.Label, "\n")
	box := func(lines []string) (w, h float64) {
		widest := 0.0
		for _, l := range lines {
			widest = max(widest, width(l))
		}
		w = widest + 2*o.PadX
		h = lineH*float64(len(lines)) + 2*o.PadY
		w, h = max(w, o.MinW), max(h, o.MinH)
		w = max(w, h)
		if explicit && !fixedRatio(n.Shape) {
			w = max(w, explicitAspect*h)
		}
		switch n.Shape {
		case model.ShapeDiamond:
			w, h = w*diamondScale, h*diamondScale
			w = max(w, h*math.Sqrt(3))
			h = max(h, w/math.Sqrt(3))
		case model.ShapeCircle:
			d := max(w, h)
			w, h = d, d
		case model.ShapeCylinder:
			h += o.CylinderCap
		case model.ShapeHexagon:
			h = max(h, w*math.Sqrt(3)/2)
			w = max(w, h*2/math.Sqrt(3))
		case model.ShapeParallelogram:
			w += o.ParallelogramPad + ports.Slant*h
		}
		return w, h
	}
	l := screenLabel{lines: wrap(n.Label, o.WrapWidth, width), box: box}
	if fixedRatio(n.Shape) && !explicit {
		if l.tried = compact(ctx, n.ID, l.lines, strings.Fields(n.Label), box, width); l.tried != nil {
			l.lines = l.tried.lines[l.tried.own]
		}
	}
	return l
}

// compact is S1's Compact labels: a fixed-ratio shape's label of two or
// more words tries the balanced wrap of every line count from its wrap's
// own up to moreLines more, never more lines than words, and keeps the
// count whose box is narrowest, which the shape rule makes its larger
// extent; a tie keeps fewer lines. It returns every count it tried, the
// one kept as own; a label of one word compacts not at all (nil) and keeps
// its wrap.
func compact(ctx context.Context, id string, wrapped, words []string, box func([]string) (w, h float64), width func(string) float64) *tried {
	if len(words) < 2 {
		return nil
	}
	bestW := math.Inf(1)
	first, last := len(wrapped), min(len(wrapped)+moreLines, len(words))
	// the wrap's lines, split further, give every count from its own on
	// with no line wider than its widest, so no balanced line is wider
	bound := 0.0
	for _, l := range wrapped {
		bound = max(bound, width(l))
	}
	t := &tried{first: first, lines: make([][]string, 0, last-first+1), widths: make([]float64, 0, last-first+1)}
	for count := first; count <= last; count++ {
		lines := balanced(words, count, bound, width)
		w, _ := box(lines)
		t.lines = append(t.lines, lines)
		t.widths = append(t.widths, w)
		if w < bestW-noise {
			t.own, bestW = count-first, w
		}
	}
	layoutdbg.Decision(ctx, "label_compacted",
		"phase", "size", "module", "diago", "spec_ref", "S1",
		"node", id, "wrap_lines", first, "lines", first+t.own, "widths", t.widths)
	return t
}

func cellBox(n model.Node, o Options) Size {
	lines := wrap(n.Label, o.WrapWidth, cellWidth)
	widest := 0.0
	for _, l := range lines {
		widest = max(widest, cellWidth(l))
	}
	w := widest + 2*o.PadX
	h := float64(len(lines)) + 2*o.PadY
	if n.Shape == model.ShapeDiamond {
		w += o.DiamondPad
	}
	w, h = max(w, o.MinW), max(h, o.MinH)
	return Size{W: even(w), H: h, Lines: lineList(lines, n.Label)}
}

func fixedRatio(s model.Shape) bool {
	return s == model.ShapeDiamond || s == model.ShapeCircle || s == model.ShapeHexagon
}

// lineList drops the line list of a label that stayed a single line
// identical to the label as written; otherwise the caller keeps it (S1: a
// wrapped, explicit or space-collapsed label carries a list that differs
// from the raw label, so a renderer draws what was measured).
func lineList(lines []string, label string) []string {
	if len(lines) == 1 && lines[0] == label {
		return nil
	}
	return lines
}

// Label measures an edge label or a cardinality as the block of lines its
// "\n" break it into, a blank line included (S10): on screen in the label
// font, the widest line by one line height per line (Measure's block); in
// cells, the widest line's display width by one row per line.
func Label(text string, o Options) (w, h float64) {
	if o.Cells {
		return cellBlock(text)
	}
	return o.Measure(text, o.LabelFont.Size, o.LabelFont.Family)
}

// Title measures a group title as the block of lines its "\n" break it
// into, never wrapped (S1, S9): on screen in the group font, the widest
// line by one line height per line (Measure's block); in cells, the
// widest line's display width by one row per line.
func Title(text string, o Options) (w, h float64) {
	if o.Cells {
		return cellBlock(text)
	}
	return o.Measure(text, o.GroupFont.Size, o.GroupFont.Family)
}

// cellWidth is s's terminal display width in cells (S1 Text box): two for
// a wide rune, none for a zero-width one.
func cellWidth(s string) float64 { return float64(cells.Width(s)) }

// cellBlock measures text in cells as the block of lines its "\n" break it
// into: its widest line's display width by one row per line.
func cellBlock(text string) (w, h float64) {
	width, lines := cells.Block(text)
	return float64(width), float64(lines)
}

// even rounds a cell count up to an even number, which puts the center on
// a cell boundary.
func even(cells float64) float64 { return math.Ceil(cells/2) * 2 }

// TextGrowth is how many times its label-driven extent across the flow a
// text box may grow to for its ports (S1, Text box; S8, Shape ports and
// Room): its cap, a unit-free ratio (S0).
const TextGrowth = 2.0

// TextCap is the cap of a text box w cells across the flow, as S1
// measures it (TextGrowth): whole cells, even where widths stay even.
func TextCap(w float64, even bool) float64 {
	c := math.Floor(TextGrowth * w)
	if even {
		c -= math.Mod(c, 2)
	}
	return max(c, w)
}
