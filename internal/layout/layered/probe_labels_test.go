package layered

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/model"
	textrender "github.com/oxforge/diago/internal/render/text"
)

// The labelled probe (-probe.labels) labels its graphs, so that it lays
// labels out on random graphs (S10), and counts, beside the contract's
// violations, what becomes of the labels: those S10 left unresolved
// (C14.4), those a reader would take for another edge's (probeMisreads)
// and, in text, those the renderer drops (probeDropped). The misreads are
// measured on the layout's boxes and wires, apart from S10's own measure;
// in text an unresolved label's box is where the renderer's ladder starts,
// which may draw it elsewhere (S10 Text cells).

// labelWords are the ten words the labelled probe and the dense benchmark
// (denseLabelled) label edges with.
var labelWords = []string{"read", "write", "query", "HTTPS", "result", "publish", "subscribe", "sync state", "ack", "retry later"}

// labelledGraph is g with every edge that has no label given one to three
// distinct labelWords, joined by spaces, drawn apart from the other modes'
// draws (-probe.labels). An edge that has a label, a decision's exit,
// keeps it.
func labelledGraph(g model.Graph, seed int64) model.Graph {
	rng := rand.New(rand.NewSource(seed + (2 << 32))) // apart from randomGraph's, flatEdgesGraph's and pinnedGraph's draws
	g.Edges = slices.Clone(g.Edges)
	for i := range g.Edges {
		if g.Edges[i].Label != "" {
			continue
		}
		n := 1 + rng.Intn(3)
		var words []string
		for _, w := range rng.Perm(len(labelWords))[:n] {
			words = append(words, labelWords[w])
		}
		g.Edges[i].Label = strings.Join(words, " ")
	}
	return g
}

// probeBox is a label's or a cardinality's box in pg: its sides, left,
// top, right and bottom, its text, its edge's index and whether S10 left
// it unresolved (C14.4).
type probeBox struct {
	box        [4]float64
	text       string
	edge       int
	unresolved bool
}

// probeBoxes lists pg's label and cardinality boxes, each edge's label
// before its cardinalities, a box of no width left out.
func probeBoxes(pg *model.PositionedGraph) []probeBox {
	around := func(p model.Point, w, h float64) [4]float64 {
		return [4]float64{p.X - w/2, p.Y - h/2, p.X + w/2, p.Y + h/2}
	}
	var out []probeBox
	for i, e := range pg.Edges {
		if e.LabelPos != nil && e.LabelWidth > 0 {
			out = append(out, probeBox{around(*e.LabelPos, e.LabelWidth, e.LabelHeight), e.Label, i, e.LabelUnresolved})
		}
		for _, c := range []*model.EndLabel{e.FromCard, e.ToCard} {
			if c != nil && c.Pos != nil && c.Width > 0 {
				out = append(out, probeBox{around(*c.Pos, c.Width, c.Height), c.Text, i, c.Unresolved})
			}
		}
	}
	return out
}

// probeLineCells is the cells the text renderer draws text in, in a box
// covering the cells box (left, top, right, bottom, in cells): each line's
// on its row from the box's top row, as wide as its display width and
// centered with half the slack, rounded down, on its left; a blank line
// has none (S10 Text cells). Text with no line of any width is read as
// the whole box.
func probeLineCells(box [4]float64, text string) [][4]float64 {
	var out [][4]float64
	for i, l := range strings.Split(text, "\n") {
		n := float64(cells.Width(l))
		if n == 0 {
			continue
		}
		left := box[0] + math.Floor((box[2]-box[0]-n)/2)
		out = append(out, [4]float64{left, box[1] + float64(i), left + n, box[1] + float64(i) + 1})
	}
	if len(out) == 0 {
		return [][4]float64{box}
	}
	return out
}

// probeMisread is a label or a cardinality box a reader would take for
// another edge's (probeMisreadBoxes): its own wire's distance from it and
// the nearest other edge's, which edge that is.
type probeMisread struct {
	probeBox
	own, other float64
	by         int
}

// probeMisreadBoxes lists the label and cardinality boxes of pg, a layout
// in the text profile when text, that a reader would take for another
// edge's: those another edge's wire lies nearer to than their own wire
// does, by more than the profile's OwnSlack (S14), resolved or not
// (C14.4). On screen it measures in px, a box's distance from a wire the
// least between the box and a segment of the wire. In text it measures on
// the cells the art draws (S10 Text cells): the cells each line of the
// box's text is drawn in (probeLineCells), and the cells each segment is
// drawn in, a point on a cell boundary in the cell right of it or below
// it, as the contract's text cells are (C14.2); their distance is
// hypot(dc, 2·dr), dc and dr the columns and the rows between them, 0
// where they touch or overlap, since a row is twice as tall as a column
// is wide, and a box's distance from a wire the least over its lines and
// the wire's segments.
func probeMisreadBoxes(pg *model.PositionedGraph, text bool) []probeMisread {
	slack := screen().OwnSlack
	parts := func(l probeBox) [][4]float64 { return [][4]float64{l.box} }
	gap := func(b [4]float64, p, q model.Point) float64 {
		dx := max(b[0]-max(p.X, q.X), min(p.X, q.X)-b[2], 0)
		dy := max(b[1]-max(p.Y, q.Y), min(p.Y, q.Y)-b[3], 0)
		return math.Hypot(dx, dy)
	}
	if text {
		slack = TextConfig(pg.Direction).OwnSlack
		lim := contract.TextLimits(pg.Direction)
		w, h := lim.CellW, lim.CellH
		const tol = 0.01 // the contract's cell tolerance: float error only
		parts = func(l probeBox) [][4]float64 {
			b := l.box
			return probeLineCells([4]float64{math.Floor((b[0] + tol) / w), math.Floor((b[1] + tol) / h), math.Ceil((b[2] - tol) / w), math.Ceil((b[3] - tol) / h)}, l.text)
		}
		gap = func(c [4]float64, p, q model.Point) float64 {
			seg := [4]float64{math.Floor(min(p.X, q.X) / w), math.Floor(min(p.Y, q.Y) / h), math.Floor(max(p.X, q.X)/w) + 1, math.Floor(max(p.Y, q.Y)/h) + 1}
			dc := max(c[0]-seg[2], seg[0]-c[2], 0)
			dr := max(c[1]-seg[3], seg[1]-c[3], 0)
			return math.Hypot(dc, 2*dr)
		}
	}
	nearest := func(ps [][4]float64, route []model.Point) float64 {
		d := math.Inf(1)
		for _, b := range ps {
			for k := 0; k+1 < len(route); k++ {
				d = min(d, gap(b, route[k], route[k+1]))
			}
		}
		return d
	}
	var out []probeMisread
	for _, l := range probeBoxes(pg) {
		ps := parts(l)
		own := nearest(ps, pg.Edges[l.edge].Points)
		if math.IsInf(own, 1) {
			continue // no wire of its own to read it by
		}
		other, by := math.Inf(1), -1
		for j, e := range pg.Edges {
			if d := nearest(ps, e.Points); j != l.edge && d < other {
				other, by = d, j
			}
		}
		if own-other-slack > 1e-6 {
			out = append(out, probeMisread{l, own, other, by})
		}
	}
	return out
}

// probeMisreads counts probeMisreadBoxes, the resolved boxes apart from
// those S10 left unresolved (C14.4).
func probeMisreads(pg *model.PositionedGraph, text bool) (resolved, unresolved int) {
	for _, m := range probeMisreadBoxes(pg, text) {
		if m.unresolved {
			unresolved++
		} else {
			resolved++
		}
	}
	return resolved, unresolved
}

// probeDropped counts the labels and cardinalities of pg, a text layout,
// that the text renderer drops (DroppedLabels): those it finds no free
// cells for. When the renderer fails it draws none, so every one counts.
func probeDropped(pg *model.PositionedGraph) int {
	res, err := textrender.Render(pg)
	if err != nil {
		return len(probeBoxes(pg))
	}
	return len(res.DroppedLabels)
}

// labelTally is the labelled probe's counts over the layouts of one
// profile: the label and cardinality boxes, those S10 left unresolved
// (C14.4), the resolved and the unresolved ones a reader would take for
// another edge's (probeMisreads) and, in text, the ones the renderer drops
// (probeDropped).
type labelTally struct {
	boxes, unresolved, misread, misreadU, dropped int
}

// tallyLabels counts pg, a layout in the text profile when text.
func tallyLabels(pg *model.PositionedGraph, text bool) labelTally {
	var c labelTally
	for _, l := range probeBoxes(pg) {
		c.boxes++
		if l.unresolved {
			c.unresolved++
		}
	}
	c.misread, c.misreadU = probeMisreads(pg, text)
	if text {
		c.dropped = probeDropped(pg)
	}
	return c
}

// add adds o's counts to c's.
func (c *labelTally) add(o labelTally) {
	c.boxes += o.boxes
	c.unresolved += o.unresolved
	c.misread += o.misread
	c.misreadU += o.misreadU
	c.dropped += o.dropped
}

// columns is c as the probe's report prints it, the dropped boxes only in
// text.
func (c labelTally) columns(text bool) string {
	s := fmt.Sprintf("boxes=%d unresolved=%d misread=%d misread_u=%d", c.boxes, c.unresolved, c.misread, c.misreadU)
	if text {
		s += fmt.Sprintf(" dropped=%d", c.dropped)
	}
	return s
}

// counted lists c's nonzero counts by their columns' names, those the
// report gives the smallest layout of.
func (c labelTally) counted() []string {
	var out []string
	for _, k := range []struct {
		name string
		n    int
	}{{"unresolved", c.unresolved}, {"misread", c.misread}, {"misread_u", c.misreadU}, {"dropped", c.dropped}} {
		if k.n > 0 {
			out = append(out, k.name)
		}
	}
	return out
}

// TestProbe_LabelsAreSeeded checks the labelled probe's graphs
// (-probe.labels): labelling a graph twice from one seed gives the same
// labels and leaves the graph it labels as it was; every edge without a
// label gets one to three distinct words of the ten, joined by spaces, an
// edge that has one, a decision's exit, keeps it, and nothing else
// changes; over the seeds one, two and three words all occur.
func TestProbe_LabelsAreSeeded(t *testing.T) {
	valid := map[string]int{} // every label of one to three distinct words, by its count of words
	for i, a := range labelWords {
		valid[a] = 1
		for j, b := range labelWords {
			if j == i {
				continue
			}
			valid[a+" "+b] = 2
			for k, c := range labelWords {
				if k != i && k != j {
					valid[a+" "+b+" "+c] = 3
				}
			}
		}
	}
	require.Len(t, valid, 10+10*9+10*9*8, "no label reads as two word lists")
	words := map[int]int{}
	kept := 0
	for seed := range int64(100) {
		for name, build := range map[string]func() model.Graph{
			"plain":     func() model.Graph { return randomGraph(seed) },
			"congruent": func() model.Graph { return congruentGraph(randomGraph(seed), seed) },
			"decisions": func() model.Graph { return decisionGraph(seed) },
		} {
			at := fmt.Sprintf("seed %d, %s", seed, name)
			g := build()
			l := labelledGraph(g, seed)
			assert.Equal(t, l, labelledGraph(g, seed), at)
			assert.Equal(t, build(), g, "%s: the graph labelled is left as it was", at)
			assert.Equal(t, g.Nodes, l.Nodes, at)
			assert.Equal(t, g.Groups, l.Groups, at)
			require.Len(t, l.Edges, len(g.Edges), at)
			for i, e := range l.Edges {
				was := g.Edges[i]
				if was.Label != "" {
					assert.Equal(t, was.Label, e.Label, "%s: %s keeps its label", at, e.ID)
					kept++
					continue
				}
				n, ok := valid[e.Label]
				assert.True(t, ok, "%s: %s labelled %q", at, e.ID, e.Label)
				words[n]++
				was.Label = e.Label
				assert.Equal(t, was, e, "%s: %s changes only its label", at, e.ID)
			}
		}
	}
	assert.Positive(t, kept, "a decision's exits keep their labels")
	for n := 1; n <= 3; n++ {
		assert.Positive(t, words[n], "labels of %d words: %v", n, words)
	}
}

// TestProbeMisreads_CountsALabelNearerAnotherWire pins probeMisreads on
// hand-built layouts. On screen a and b run down 30 px apart, at x 100
// and 130: a's label is a's while b's wire lies no more than the slack,
// 2 px, nearer to it than a's, and a misread past that, counted apart
// when unresolved. In text the drawn cells decide: a's wire runs down
// column 10 and b's along a row; a label of a two columns from a's wire
// and one blank row from b's is a's, since a row counts twice a column,
// and it is b's in the row right below b's wire when that lies on a cell
// boundary, drawn in the row below it. A label of two lines is measured
// on each line's cells: a blank first line has none, so a wire along the
// row above it lies a blank row from the label, not beside it; a shorter
// first line is centered in the box, so a wire that ends beside its row
// lies two blank columns from it, as far as the label's own wire a blank
// row under the second line: a tie, which is no misread.
func TestProbeMisreads_CountsALabelNearerAnotherWire(t *testing.T) {
	type box struct{ x0, y0, x1, y1 float64 } // a's label box's sides
	layout := func(a, b []model.Point, l box, label string, unresolved bool) *model.PositionedGraph {
		ea := model.PositionedEdge{ID: "a", Points: a, Label: label, LabelPos: &model.Point{X: (l.x0 + l.x1) / 2, Y: (l.y0 + l.y1) / 2},
			LabelWidth: l.x1 - l.x0, LabelHeight: l.y1 - l.y0, LabelUnresolved: unresolved}
		return &model.PositionedGraph{Direction: model.Down, Edges: []model.PositionedEdge{ea, {ID: "b", Points: b}}}
	}
	down := func(x float64) []model.Point { return []model.Point{{X: x, Y: 0}, {X: x, Y: 200}} }
	along := func(y float64) []model.Point { return []model.Point{{X: 96, Y: y}, {X: 200, Y: y}} }
	cells := func(c0, r0, c1, r1 float64) box { return box{c0 * 8, r0 * 16, c1 * 8, r1 * 16} }
	for _, tc := range []struct {
		name       string
		text       bool
		a, b       []model.Point
		l          box
		label      string
		unresolved bool
		want       [2]int // the resolved misreads and the unresolved ones
	}{
		{"screen, beside its own wire", false, down(100), down(130), box{104, 50, 124, 66}, "read", false, [2]int{0, 0}},
		{"screen, as near both wires", false, down(100), down(130), box{114, 50, 116, 66}, "read", false, [2]int{0, 0}},
		{"screen, nearer the other wire by the slack", false, down(100), down(130), box{115, 50, 117, 66}, "read", false, [2]int{0, 0}},
		{"screen, past the slack", false, down(100), down(130), box{115.5, 50, 117, 66}, "read", false, [2]int{1, 0}},
		{"screen, beside the other wire", false, down(100), down(130), box{116, 50, 126, 66}, "read", false, [2]int{1, 0}},
		{"screen, unresolved beside the other wire", false, down(100), down(130), box{116, 50, 126, 66}, "read", true, [2]int{0, 1}},
		{"text, a row counts twice a column", true, down(84), along(7*16 + 8), cells(13, 5, 17, 6), "read", false, [2]int{0, 0}},
		{"text, a wire on a boundary is drawn below it", true, down(84), along(6 * 16), cells(13, 7, 17, 8), "read", false, [2]int{1, 0}},
		{"text, a blank row from that wire", true, down(84), along(6 * 16), cells(13, 8, 17, 9), "read", false, [2]int{0, 0}},
		{"text, unresolved below that wire", true, down(84), along(6 * 16), cells(13, 7, 17, 8), "read", true, [2]int{0, 1}},
		{"text, the box of two lines beside the row above", true, down(84), along(4*16 + 8), cells(12, 5, 16, 7), "read\nread", false, [2]int{1, 0}},
		{"text, a blank first line has no cells", true, down(84), along(4*16 + 8), cells(12, 5, 16, 7), "\nread", false, [2]int{0, 0}},
		{"text, a shorter line is centered", true, []model.Point{{X: 0, Y: 8*16 + 8}, {X: 200, Y: 8*16 + 8}}, []model.Point{{X: 92, Y: 0}, {X: 92, Y: 4*16 + 8}},
			cells(13, 5, 17, 7), "ab\nread", false, [2]int{0, 0}},
		{"text, the box as one block", true, []model.Point{{X: 0, Y: 8*16 + 8}, {X: 200, Y: 8*16 + 8}}, []model.Point{{X: 92, Y: 0}, {X: 92, Y: 4*16 + 8}},
			cells(13, 5, 17, 7), "read\nread", false, [2]int{1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolved, unresolved := probeMisreads(layout(tc.a, tc.b, tc.l, tc.label, tc.unresolved), tc.text)
			assert.Equal(t, tc.want, [2]int{resolved, unresolved})
		})
	}
}

// TestProbeDropped_CountsWhatTheRendererDrops lays a->b out in text and
// counts the labels the renderer drops: none as laid out, and the label
// once its box, still resolved, is moved onto the wire's cells, where the
// renderer draws a resolved label nowhere else (S10 Text cells).
func TestProbeDropped_CountsWhatTheRendererDrops(t *testing.T) {
	g := graph(t, nil, "a->b")
	g.Edges[0].Label = "read"
	pg, err := Layout(context.Background(), g, TextConfig(model.Down), nil)
	require.NoError(t, err)
	require.NotNil(t, pg.Edges[0].LabelPos)
	require.False(t, pg.Edges[0].LabelUnresolved)
	assert.Equal(t, 0, probeDropped(pg), "as laid out")
	pts := pg.Edges[0].Points
	pg.Edges[0].LabelPos = &model.Point{X: pts[0].X, Y: (pts[0].Y + pts[len(pts)-1].Y) / 2}
	assert.Equal(t, 1, probeDropped(pg), "on its wire")
}
