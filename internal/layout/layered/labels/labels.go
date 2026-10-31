// Package labels places edge labels and cardinalities (S10) in the
// engine's top-to-bottom frame, clear of every node box, every adornment
// envelope, the labels placed before them and the other edges' wires, at
// least the label gap from their own wire and nearer to it than to any
// other edge's, within a slack, and off the group frames when a spot of
// their ring is. In the text profile a label's box is the whole cells the
// text renderer draws it in, clear of every cell drawn there.
package labels

import (
	"context"
	"iter"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// Options carries S10's values from the Config (S14).
type Options struct {
	Gap      float64 // the label gap: a label's distance from its own wire (C14.3)
	CardStep float64 // how far a cardinality's spot steps along its wire from the end
	EnvDepth float64 // an adornment envelope's depth along the first segment (C14)
	EnvHalf  float64 // an adornment envelope's half-width across it
	OwnSlack float64 // how much nearer than a label's own wire another edge's wire may lie to it
	Pad      float64 // the blank a text label keeps before and after it along its row
	// Text is the text profile, where a spot snaps to whole cells and is
	// tested against the cells the text renderer draws (S10).
	Text bool
	// Dir is the direction the frame turns the layout to (S11): it decides
	// the cell a wire on a cell boundary is drawn in and which of the
	// engine's axes a text label's row runs along.
	Dir model.Direction
}

// Rect is a box: its top-left corner and its extents.
type Rect struct{ X, Y, W, H float64 }

// Size is a label's extents; a zero W means there is none. In the text
// profile Lines is each line's display width, top to bottom in the output
// frame, which S10 measures the nearest wire from (S10 Text cells); nil
// reads every row of the box as a line as wide as the box.
type Size struct {
	W, H  float64
	Lines []float64
}

// Edge is one edge's route, from its From node, and what it carries.
type Edge struct {
	ID       string
	Points   []model.Point
	Label    Size
	From, To Size  // the cardinalities at the From and the To end
	Adorned  bool  // an adornment sits at its first point (C14)
	Source   int   // its From node
	Loop     bool  // a self-loop
	Copies   []int // the edges whose label and cardinalities are this edge's, moved by the offset of their first route point from this edge's (C17.1, S12)
	// Home is the box of the innermost group holding both its ends, nil
	// for none: in the text profile its label and cardinalities stay
	// inside that group's frame (S10).
	Home *Rect
	// First places its label before the labels of the edges without it:
	// the layout keeps room for it (S8, Label room).
	First bool
}

// Placed is where one edge's label and cardinalities went: nil when the
// edge has none. An unresolved one found no clear spot and took the one
// with the least overlap (C14.4).
type Placed struct {
	Label, From, To                               *Rect
	LabelUnresolved, FromUnresolved, ToUnresolved bool
}

// spot is a candidate box on a ladder, the ring of the ladder it lies in,
// and, for the text profile, the way each of its coordinates rounds to a
// whole cell: up when upX or upY, else down (S10).
type spot struct {
	Rect
	upX, upY bool
	ring     int
}

type placer struct {
	o      Options
	nodes  []Rect
	pinned []bool
	edges  []Edge
	envs   []Rect
	placed []Rect
	along  []Rect // the cells of the group frames' sides that run along a label's row, in the text profile
	cross  []Rect // the cells of the group frames' sides that cross a label's row, in the text profile
	sides  []Rect // the group frames' sides on screen, each a box with a zero extent
	segs   []Rect // every edge's segments, edge by edge in route order, each a box with a zero extent
	hollow []Rect // per edge: the box a self-loop's route encloses when another loop of its node runs inside it, which its label and cardinalities keep out of; zero for every other edge
	first  []int  // per edge, its first segment in segs, and one more entry: the end
	drawn  []Rect // per segment, the cells it is drawn in, in the text profile
	// lineBuf holds the cells of the lines of the box misread measures,
	// in the text profile: lineCells's buffer
	lineBuf []Rect
	// loops lists, per node, its self-loops with a route, in edge order:
	// the loops hollows and a loop's mouth look among
	loops [][]int
	// homeless runs a ladder again without the home groups, none of
	// whose spots was clear inside them (S10)
	homeless bool
	// the grids of the node boxes, the placed labels, the segments and
	// their cells, which spare a spot's cost the boxes far from it
	nodeGrid, placedGrid, segGrid, drawnGrid *grid
	// exact sums every term of a spot's cost, with no bound and no axis
	// skip (scoring); with the grids on, misread still visits only the
	// segments the grid returns
	exact bool
}

// scoring turns off what spares a spot's cost work, which changes no
// placement (S10): the grids, which visit only the boxes near a spot; the
// bound, past which a spot's cost stops adding terms once the spot cannot
// win (cost); and the axis skip, which passes over a segment farther along
// an axis than the nearest other wire found (misread). Place scores with
// the zero value, all of it on; only tests set a field.
type scoring struct {
	oneCell bool // the grids of one cell each: a full scan of every box
	exact   bool // no bound and no axis skip
}

// Place places every cardinality, then every edge label, in edge order
// (S10). nodes are the node boxes, pinned marks diamonds and circles,
// groups are the group boxes, whose frames a label crosses only where no
// spot of its ring is clear of them.
func Place(ctx context.Context, nodes []Rect, pinned []bool, groups []Rect, edges []Edge, o Options) []Placed {
	return placeWith(ctx, nodes, pinned, groups, edges, o, scoring{})
}

// placeWith is Place, scoring its spots as sc says: what sc turns off
// places every label as Place does.
func placeWith(ctx context.Context, nodes []Rect, pinned []bool, groups []Rect, edges []Edge, o Options, sc scoring) []Placed {
	p := newPlacer(nodes, pinned, groups, edges, o, sc)
	out := make([]Placed, len(edges))
	copied := make([]bool, len(edges))
	for _, e := range edges {
		for _, k := range e.Copies {
			copied[k] = true
		}
	}
	for i, e := range edges {
		if len(e.Points) < 2 || copied[i] {
			continue
		}
		if e.From.W > 0 {
			rects, unresolved := p.pick(ctx, i, "from_card", slices.Values(p.cardSpots(e.Points, e.From)), func(e Edge) Size { return e.From })
			for k, r := range rects {
				out[k].From, out[k].FromUnresolved = r, unresolved
			}
		}
		if e.To.W > 0 {
			back := slices.Clone(e.Points)
			slices.Reverse(back)
			rects, unresolved := p.pick(ctx, i, "to_card", slices.Values(p.cardSpots(back, e.To)), func(e Edge) Size { return e.To })
			for k, r := range rects {
				out[k].To, out[k].ToUnresolved = r, unresolved
			}
		}
	}
	for _, first := range []bool{true, false} {
		for i, e := range edges {
			if len(e.Points) < 2 || e.Label.W <= 0 || copied[i] || e.First != first {
				continue
			}
			rects, unresolved := p.pick(ctx, i, "label", p.labelSpots(i, e), func(e Edge) Size { return e.Label })
			for k, r := range rects {
				out[k].Label, out[k].LabelUnresolved = r, unresolved
			}
		}
	}
	return out
}

// newPlacer is the registry placeWith places into, before any label: the
// adornment envelopes, every edge's segments, the loops' boxes their
// labels keep out of, in the text profile the cells drawn, and the grids,
// scoring as sc says.
func newPlacer(nodes []Rect, pinned []bool, groups []Rect, edges []Edge, o Options, sc scoring) *placer {
	p := &placer{o: o, nodes: nodes, pinned: pinned, edges: edges, exact: sc.exact}
	for _, e := range edges {
		if env, ok := p.envelope(e); ok {
			p.envs = append(p.envs, env)
		}
	}
	p.first = make([]int, len(edges)+1)
	for i, e := range edges {
		p.first[i] = len(p.segs)
		for k := 0; k+1 < len(e.Points); k++ {
			a, b := e.Points[k], e.Points[k+1]
			p.segs = append(p.segs, Rect{min(a.X, b.X), min(a.Y, b.Y), math.Abs(b.X - a.X), math.Abs(b.Y - a.Y)})
		}
	}
	p.first[len(edges)] = len(p.segs)
	p.loops = make([][]int, len(nodes))
	for i, e := range edges {
		if e.Loop && len(e.Points) >= 2 {
			p.loops[e.Source] = append(p.loops[e.Source], i)
		}
	}
	p.hollows()
	if o.Text {
		p.drawCells(groups)
	} else {
		for _, g := range groups {
			p.sides = append(p.sides, Rect{g.X, g.Y, g.W, 0}, Rect{g.X, g.Y + g.H, g.W, 0}, Rect{g.X, g.Y, 0, g.H}, Rect{g.X + g.W, g.Y, 0, g.H})
		}
	}
	p.index(!sc.oneCell)
	return p
}

// hollows finds the self-loops another loop of their node runs inside
// (S10): a loop's route encloses a box beside its node, its points' bounds,
// and one that holds another loop's route there, a loop nested inside it
// (S8, Self-loops), keeps its label and cardinalities out of that box, so
// that none lies inside it, beside a loop nested there, where it would
// name that loop, or in the room S8 keeps there for that loop's label.
func (p *placer) hollows() {
	p.hollow = make([]Rect, len(p.edges))
	bounds := make([]Rect, len(p.edges))
	for _, loops := range p.loops {
		for _, i := range loops {
			bounds[i] = extent(p.edges[i].Points)
		}
	}
	for _, loops := range p.loops {
		for _, i := range loops {
			for _, j := range loops {
				if j != i && within(bounds[j], bounds[i]) {
					p.hollow[i] = bounds[i]
					break
				}
			}
		}
	}
}

// extent is the bounding box of a route's points.
func extent(pts []model.Point) Rect {
	x0, y0, x1, y1 := pts[0].X, pts[0].Y, pts[0].X, pts[0].Y
	for _, q := range pts[1:] {
		x0, y0, x1, y1 = math.Min(x0, q.X), math.Min(y0, q.Y), math.Max(x1, q.X), math.Max(y1, q.Y)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// within reports whether box a lies inside box b, within float noise.
func within(a, b Rect) bool {
	return a.X >= b.X-noise && a.Y >= b.Y-noise && a.X+a.W <= b.X+b.W+noise && a.Y+a.H <= b.Y+b.H+noise
}

// envelope is the box an adornment reserves at edge e's first point: the
// bounding box of p0 ± EnvHalf·n and p0 + EnvDepth·d ± EnvHalf·n (C14).
func (p *placer) envelope(e Edge) (Rect, bool) {
	if !e.Adorned || len(e.Points) < 2 {
		return Rect{}, false
	}
	a, b := e.Points[0], e.Points[1]
	dx, dy := sgn(b.X-a.X), sgn(b.Y-a.Y)
	x0, x1 := a.X-math.Abs(dy)*p.o.EnvHalf, a.X+math.Abs(dy)*p.o.EnvHalf
	y0, y1 := a.Y-math.Abs(dx)*p.o.EnvHalf, a.Y+math.Abs(dx)*p.o.EnvHalf
	ex, ey := a.X+dx*p.o.EnvDepth, a.Y+dy*p.o.EnvDepth
	x0, x1 = math.Min(x0, ex), math.Max(x1, ex)
	y0, y1 = math.Min(y0, ey), math.Max(y1, ey)
	return Rect{x0, y0, x1 - x0, y1 - y0}, true
}

// pick takes the spot of edge e's what, its label or a cardinality, from
// the ladder spots (climb): the first spot clear of everything, or else
// the first of its ring clear but for the group frames it covers, or else
// the fallback, marked unresolved: the one with the least overlap of
// those that read as their edges' own and cover nothing but wires and
// frames, or, with none, of all; when no spot is clear, outright or but
// for a border, and a home group (S10) holds one of the boxes, the ladder
// runs again without the home groups, and label_unresolved says so
// (homeless).
// It registers the spot: for edge e and, at its spot moved as their first
// route points are, for every copy of e (S12) with a route and a box,
// each at its own size (boxAt). It returns each edge's box by edge index.
func (p *placer) pick(ctx context.Context, e int, what string, spots iter.Seq[spot], size func(Edge) Size) (map[int]*Rect, bool) {
	all := []int{e}
	for _, k := range p.edges[e].Copies {
		if len(p.edges[k].Points) >= 2 && size(p.edges[k]).W > 0 {
			all = append(all, k)
		}
	}
	best, onBorder, bestCost, own := p.climb(spots, e, all, size)
	// a home group binds while some spot inside it is clear, outright or
	// but for a border: else the ladder runs again without it (S10)
	homeless := bestCost > 0 && onBorder == nil && slices.ContainsFunc(all, func(k int) bool { return p.edges[k].Home != nil })
	if homeless {
		p.homeless = true
		best, onBorder, bestCost, own = p.climb(spots, e, all, size)
		p.homeless = false
	}
	if onBorder != nil {
		best, bestCost = *onBorder, 0
		layoutdbg.Decision(ctx, "label_on_border", "phase", "labels", "module", "diago", "spec_ref", "S10",
			"edge", p.edges[e].ID, "what", what)
	}
	out := make(map[int]*Rect, len(all))
	for _, k := range all {
		r := p.boxAt(best, e, k, size)
		p.placedGrid.add(len(p.placed), r)
		p.placed = append(p.placed, r)
		out[k] = &r
	}
	if bestCost > 0 {
		attrs := []any{"phase", "labels", "module", "diago", "spec_ref", "S10",
			"edge", p.edges[e].ID, "what", what, "overlap", bestCost, "nearer", p.misread(*out[e], size(p.edges[e]).Lines, e), "own", own}
		if len(all) > 1 {
			attrs = append(attrs, "copies", len(all)-1)
		}
		if homeless {
			attrs = append(attrs, "homeless", true)
		}
		layoutdbg.Decision(ctx, "label_unresolved", attrs...)
	}
	return out, bestCost > 0
}

// climb draws the spots from the ladder in order and stops at the first
// clear one (pick): it returns that spot, its cost 0; or else the first
// spot of its ring clear but for the group frames it covers (border),
// onBorder, once the ring holds none clear outright; or else the
// fallback, by ownership first (S10): the spot with the least overlap of
// those every box all places at reads as its own edge's (ownAt) and
// covers nothing but wires and frames (bare), own, or, with none, the
// spot with the least overlap of all, the first of the least either way,
// and that overlap. A spot's overlap counts every box
// all places at it, e's and its copies' (spotCost). Once a spot reads as
// its own, only those that do can win, so a spot's cost is bounded by the
// least of theirs; before, by the least of all, and a spot past that bound
// still counts when it reads as its own, at its whole cost.
func (p *placer) climb(spots iter.Seq[spot], e int, all []int, size func(Edge) Size) (best spot, onBorder *spot, bestCost float64, own bool) {
	bestCost = math.Inf(1)
	ownCost := math.Inf(1)
	var ownBest spot
	ring := 0
	first := true
	for s := range spots {
		if onBorder != nil && s.ring != ring {
			break
		}
		ring = s.ring
		if first {
			best, first = s, false
		}
		if !math.IsInf(ownCost, 1) {
			// only a spot that reads as its own can win now, whose
			// overlap holds no misreading
			c, _ := p.spotCost(s, e, all, size, ownCost, false)
			if c >= ownCost || !p.ownAt(s, e, all, size) || !p.bare(s, e, all, size) {
				continue
			}
			if c > 0 {
				ownBest, ownCost = s, c
				continue
			}
		} else if c, read := p.spotCost(s, e, all, size, bestCost, true); c > 0 {
			// a cost under its bound is summed in full, every box's
			// misreading too, so it tells whether the spot reads as its own
			whole := c < bestCost
			if whole {
				best, bestCost = s, c
			}
			if (whole && read == 0 || !whole && p.ownAt(s, e, all, size)) && p.bare(s, e, all, size) {
				if !whole {
					c, _ = p.spotCost(s, e, all, size, math.Inf(1), false)
				}
				ownBest, ownCost = s, c
			}
			continue
		}
		covered := 0.0
		for _, k := range all {
			covered += p.border(p.boxAt(s, e, k, size))
		}
		if covered == 0 {
			return s, nil, 0, true
		}
		if onBorder == nil {
			b := s
			onBorder = &b
		}
	}
	if !math.IsInf(ownCost, 1) {
		return ownBest, onBorder, ownCost, true
	}
	return best, onBorder, bestCost, false
}

// boxAt is edge k's box at spot s of edge e's ladder (pick): for e, the
// spot's box snapped; for a copy of e, a box of the copy's own size
// centered where that snapped box's center moves by the offset of the
// copy's first route point from e's, snapped as the spot is. In the text
// profile each box snaps to whole cells (snap).
func (p *placer) boxAt(s spot, e, k int, size func(Edge) Size) Rect {
	lead := p.snap(s.Rect, s)
	if k == e {
		return lead
	}
	o, c := p.edges[e].Points[0], p.edges[k].Points[0]
	z := size(p.edges[k])
	cx, cy := lead.X+lead.W/2+c.X-o.X, lead.Y+lead.H/2+c.Y-o.Y
	return p.snap(Rect{X: cx - z.W/2, Y: cy - z.H/2, W: z.W, H: z.H}, s)
}

func sgn(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
