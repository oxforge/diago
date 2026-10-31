package labels

import (
	"math"

	"github.com/oxforge/diago/internal/model"
)

// sideways reports whether a label's row runs along the engine's y, as
// under RIGHT and LEFT, where the frame turns y into the output's x.
func (p *placer) sideways() bool { return p.o.Dir == model.Right || p.o.Dir == model.Left }

// cell is the whole cell a coordinate v of the engine's frame is drawn in
// along an axis: the cell after v, or, on an axis the frame turns over
// (the engine's y under UP and LEFT), the cell before it, since the text
// renderer draws a point on a cell boundary in the cell right of it or
// below it in the output frame.
func cell(v float64, turned bool) float64 {
	if turned {
		return math.Ceil(v-noise) - 1
	}
	return math.Floor(v + noise)
}

// drawCells notes, for the text profile, the cells of every group frame's
// sides, those along a label's row apart from those that cross it, and of
// every wire segment (S10).
func (p *placer) drawCells(groups []Rect) {
	for _, g := range groups {
		along := []Rect{{g.X, g.Y, g.W, 1}, {g.X, g.Y + g.H - 1, g.W, 1}}
		cross := []Rect{{g.X, g.Y, 1, g.H}, {g.X + g.W - 1, g.Y, 1, g.H}}
		if p.sideways() {
			along, cross = cross, along
		}
		p.along = append(p.along, along...)
		p.cross = append(p.cross, cross...)
	}
	turned := p.o.Dir == model.Up || p.o.Dir == model.Left
	for _, e := range p.edges {
		for k := 0; k+1 < len(e.Points); k++ {
			a, b := e.Points[k], e.Points[k+1]
			x0, x1 := cell(math.Min(a.X, b.X), false), cell(math.Max(a.X, b.X), false)
			y0, y1 := cell(math.Min(a.Y, b.Y), turned), cell(math.Max(a.Y, b.Y), turned)
			p.drawn = append(p.drawn, Rect{x0, y0, x1 - x0 + 1, y1 - y0 + 1})
		}
	}
}

// lineCells is the cells the text renderer draws the lines of box s in,
// in the engine's frame (S10 Text cells): each line's on its own row in
// the output frame, from the box's top row, as wide as the line's display
// width (lines) and centered in the box with half the slack, rounded
// down, on its left; a blank line has none. Without lines, or with none
// of any width, it is the whole box. The list is the placer's own and
// holds until the next call.
func (p *placer) lineCells(s Rect, lines []float64) []Rect {
	p.lineBuf = p.lineBuf[:0]
	wide := s.W
	if p.sideways() {
		wide = s.H
	}
	for i, n := range lines {
		if n <= 0 {
			continue
		}
		off, row := math.Floor((wide-n)/2), float64(i)
		switch p.o.Dir {
		case model.Up: // the frame turns the engine's y over: the top row is its last
			p.lineBuf = append(p.lineBuf, Rect{s.X + off, s.Y + s.H - 1 - row, n, 1})
		case model.Right: // a row is the engine's x, a column its y
			p.lineBuf = append(p.lineBuf, Rect{s.X + row, s.Y + off, 1, n})
		case model.Left: // and the output's left is the engine's greatest y
			p.lineBuf = append(p.lineBuf, Rect{s.X + row, s.Y + s.H - off - n, 1, n})
		default:
			p.lineBuf = append(p.lineBuf, Rect{s.X + off, s.Y + row, n, 1})
		}
	}
	if len(p.lineBuf) == 0 {
		p.lineBuf = append(p.lineBuf, s)
	}
	return p.lineBuf
}

// cellGap is how far apart the cells a and b lie in the text profile
// (S10 Text cells): hypot(dc, 2·dr), dc and dr the blank columns and rows
// between them in the output frame, 0 where they touch or overlap, since
// a row is twice as tall as a column is wide.
func (p *placer) cellGap(a, b Rect) float64 {
	dx := max(a.X-(b.X+b.W), b.X-(a.X+a.W), 0)
	dy := max(a.Y-(b.Y+b.H), b.Y-(a.Y+a.H), 0)
	if p.sideways() {
		dx, dy = dy, dx
	}
	return math.Hypot(dx, 2*dy)
}

// misreadCells is misread in the text profile, on the cells the art draws
// (S10 Text cells): a wire's distance from box s is the least cellGap
// between the cells of the box's lines (lineCells) and those a segment of
// the wire is drawn in. It measures only the segments whose cells lie
// within the own wire's distance of the box along each axis, and that
// grown by a negative slack (grid): a gap is at least its blank columns
// and twice its blank rows, so every segment nearer than the own wire is
// among them. With stop it stops as nearer does.
func (p *placer) misreadCells(s Rect, lines []float64, e int, stop bool) float64 {
	cells := p.lineCells(s, lines)
	gap := func(d Rect) float64 {
		g := math.Inf(1)
		for _, c := range cells {
			g = min(g, p.cellGap(c, d))
		}
		return g
	}
	lo, hi := p.first[e], p.first[e+1]
	own, other := math.Inf(1), math.Inf(1)
	for _, d := range p.drawn[lo:hi] {
		own = min(own, gap(d))
	}
	r := own + max(0, -p.o.OwnSlack)
	for _, i := range p.drawnGrid.touching(s.X-r, s.Y-r, s.X+s.W+r, s.Y+s.H+r) {
		if i < lo || i >= hi {
			other = min(other, gap(p.drawn[i]))
			if stop && own-other-p.o.OwnSlack > noise {
				break
			}
		}
	}
	if x := own - other - p.o.OwnSlack; x > noise {
		return x
	}
	return 0
}

// slack is box s grown by the blank a text label keeps before and after
// it along its row, Pad (zero on screen).
func (p *placer) slack(s Rect) Rect {
	if p.sideways() {
		return Rect{s.X, s.Y - p.o.Pad, s.W, s.H + 2*p.o.Pad}
	}
	return Rect{s.X - p.o.Pad, s.Y, s.W + 2*p.o.Pad, s.H}
}

// ink counts, for spot s in the text profile, the cells the text
// renderer draws where s needs blanks (S10): in s and in the cell before
// and after it along its row, the cells of node boxes, group frames' sides
// along its row (their corners included), placed labels and wires, its own
// included; of a side that crosses its row, only a cell where s needs a
// blank, the cell before or after it, since s may cover the side itself
// (border).
func (p *placer) ink(s Rect) float64 {
	g := p.slack(s)
	c := 0.0
	for _, i := range p.nodeGrid.nearBox(g) {
		c += area(g, p.nodes[i])
	}
	for _, r := range p.along {
		c += area(g, r)
	}
	for _, r := range p.cross {
		c += area(g, r) - area(s, r)
	}
	for _, i := range p.placedGrid.nearBox(g) {
		c += area(g, p.placed[i])
	}
	for _, i := range p.drawnGrid.nearBox(g) {
		c += area(g, p.drawn[i])
	}
	return c
}

// away is how much of spot s, with the blank before and after it along its
// row, lies outside the frame of edge e's home group in the text profile:
// zero when the box and its blanks lie inside the frame, when e has no
// home group or the ladder runs without it (homeless), and always on
// screen (S10).
func (p *placer) away(s Rect, e int) float64 {
	h := p.edges[e].Home
	if !p.o.Text || h == nil || p.homeless {
		return 0
	}
	g := p.slack(s)
	return g.W*g.H - area(g, Rect{h.X + 1, h.Y + 1, h.W - 2, h.H - 2})
}

// snap rounds box r to whole cells in the text profile, each coordinate up
// or down as spot s says; r itself on screen.
func (p *placer) snap(r Rect, s spot) Rect {
	if !p.o.Text {
		return r
	}
	round := func(v float64, up bool) float64 {
		if up {
			return math.Ceil(v - noise)
		}
		return math.Floor(v + noise)
	}
	return Rect{round(r.X, s.upX), round(r.Y, s.upY), r.W, r.H}
}
