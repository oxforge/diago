package contract

import (
	"math"

	"github.com/oxforge/diago/internal/model"
)

// kind is an edge's direction relative to the flow (C0).
type kind int

const (
	forward kind = iota // the target lies wholly downstream of the source
	back                // the target lies wholly upstream of the source
	lateral             // the two overlap on the flow axis
)

// edgeKind classifies an edge by its endpoint boxes along the flow axis of
// dir.
func edgeKind(from, to model.PositionedNode, dir model.Direction) kind {
	f, t := nodeBox(from), nodeBox(to)
	// Map each box to its extent in downstream coordinates u.
	span := func(b box) (lo, hi float64) {
		switch dir {
		case model.Up:
			return -b.bottom, -b.top
		case model.Right:
			return b.left, b.right
		case model.Left:
			return -b.right, -b.left
		default: // Down
			return b.top, b.bottom
		}
	}
	fLo, fHi := span(f)
	tLo, tHi := span(t)
	switch {
	case tLo >= fHi-slack:
		return forward
	case tHi <= fLo+slack:
		return back
	}
	return lateral
}

// Forward reports whether an edge from from to to is forward under dir
// (C0): the target's box lies wholly downstream of the source's, within
// the distance-floor tolerance. The metrics count fans by it (Q4).
func Forward(from, to model.PositionedNode, dir model.Direction) bool {
	return edgeKind(from, to, dir) == forward
}

// inVertex is the vertex that faces upstream: where forward edges enter.
func inVertex(dir model.Direction) side {
	switch dir {
	case model.Up:
		return bottom
	case model.Right:
		return left
	case model.Left:
		return right
	default:
		return top
	}
}

// crossVertex reports whether s is a vertex on the cross axis of dir.
func crossVertex(s side, dir model.Direction) bool {
	if dir == model.Right || dir == model.Left {
		return s == top || s == bottom
	}
	return s == left || s == right
}

func pinned(n model.PositionedNode) bool {
	return n.Shape == model.ShapeDiamond || n.Shape == model.ShapeCircle
}

// checkShapePorts verifies C8: diamonds and circles connect only at their
// four vertices (C8.1); forward edges enter at the in-vertex (C8.2); no edge
// leaves from it (C8.3); back edges use a cross-axis vertex (C8.4); up to
// three outgoing forward edges each leave from their own vertex, except a
// circle's fan-out that all heads to one side, while back edges keep to C8.4
// alone (C8.5); an edge leaving off every vertex counts toward the three
// but shares none. Self-loops are exempt from C8.2–C8.5. A check without
// a direction, which knows no forward edge, skips C8.2–C8.5 and reports
// each of them once when the layout has an edge other than a self-loop
// for them to check.
func (c *checker) checkShapePorts() {
	oriented := c.dir != model.Auto
	unchecked := false // an edge C8.2–C8.5 would have checked, skipped
	// out[node] collects the start of each outgoing forward edge, for C8.5:
	// its vertex, or none when it leaves off every vertex (C8.1).
	type start struct {
		edge   string
		at     side
		vertex bool
	}
	out := make(map[string][]start)
	for _, e := range c.pg.Edges {
		if !routed(e) {
			continue
		}
		from, okF := c.nodes[e.From]
		to, okT := c.nodes[e.To]
		if !okF || !okT {
			continue // C2.2 reports the unknown node
		}
		self := e.From == e.To
		unchecked = unchecked || !oriented && !self
		k := lateral
		if oriented {
			k = edgeKind(from, to, c.dir)
		}
		ends := []struct {
			n        model.PositionedNode
			p        model.Point
			outgoing bool
		}{
			{from, e.Points[0], true},
			{to, e.Points[len(e.Points)-1], false},
		}
		for _, end := range ends {
			if !pinned(end.n) {
				continue
			}
			v, d := nearestVertex(end.n, end.p)
			onVertex := d <= attachTol
			if !onVertex {
				c.add("C8.1", e.ID, "endpoint (%.2f,%.2f) on %s %s is %.2f px from its nearest vertex",
					end.p.X, end.p.Y, end.n.Shape, end.n.ID, d)
			}
			if self {
				continue
			}
			if end.outgoing && k == forward {
				out[end.n.ID] = append(out[end.n.ID], start{e.ID, v, onVertex})
			}
			if !onVertex || !oriented {
				continue
			}
			in := inVertex(c.dir)
			if !end.outgoing && k == forward && v != in {
				c.add("C8.2", e.ID, "forward edge enters %s %s at its %v vertex, not the %v in-vertex",
					end.n.Shape, end.n.ID, v, in)
			}
			if end.outgoing && v == in {
				c.add("C8.3", e.ID, "edge leaves %s %s from its %v in-vertex", end.n.Shape, end.n.ID, v)
			}
			if k == back && !crossVertex(v, c.dir) {
				c.add("C8.4", e.ID, "back edge attaches to %s %s at its %v vertex, not a cross-axis vertex",
					end.n.Shape, end.n.ID, v)
			}
		}
	}
	if unchecked {
		for _, s := range []struct{ rule, needs string }{
			{"C8.2", "the in-vertex and the forward edges"},
			{"C8.3", "the in-vertex"},
			{"C8.4", "the back edges and the cross axis"},
			{"C8.5", "the forward edges"},
		} {
			c.add(s.rule, layoutSubject, "skipped: no direction, from the caller or the layout, to find %s", s.needs)
		}
	}
	for _, n := range c.pg.Nodes {
		starts := out[n.ID]
		if len(starts) < 2 || len(starts) > 3 {
			continue
		}
		if n.Shape == model.ShapeCircle {
			same := true
			for _, s := range starts {
				same = same && s.vertex && s.at == starts[0].at
			}
			if same {
				continue // a circle's merged fan-out
			}
		}
		for i := range starts {
			for j := i + 1; j < len(starts); j++ {
				if starts[i].vertex && starts[j].vertex && starts[i].at == starts[j].at {
					c.add("C8.5", starts[j].edge, "leaves %s %s from the %v vertex that edge %s already uses",
						n.Shape, n.ID, starts[j].at, starts[i].edge)
				}
			}
		}
	}
}

// checkCornerEnds verifies C8.6: in the text profile, with the Limits'
// cell set, no wire end lies on a corner cell of its node's box, where the
// wire would meet the box at its corner: an end whose terminal segment is
// vertical, on the top or bottom side, on the box's first or last column,
// and one whose terminal segment is horizontal, on the left or right
// side, on its first or last row, a point on a cell boundary lying in the
// cell right of it or below it (C6.2). Exempt: a merged end (merged), and
// every end on a node marked crowded, whose face its cap kept from
// growing.
func (c *checker) checkCornerEnds() {
	if !c.opts.Text || c.lim.CellW <= 0 || c.lim.CellH <= 0 {
		return
	}
	cell := func(v, size float64) float64 { return math.Floor(v/size + 1e-9) }
	merged := c.mergedEnds()
	for _, e := range c.pg.Edges {
		if !routed(e) {
			continue
		}
		first, last := stubRuns(e.Points)
		for _, end := range []struct {
			node   string
			p, nxt model.Point
			name   string
			target bool
		}{
			{e.From, e.Points[0], first.end, "source", false},
			{e.To, e.Points[len(e.Points)-1], last.end, "target", true},
		} {
			n, ok := c.nodes[end.node]
			if !ok || n.Crowded || end.target && merged[e.ID] {
				continue
			}
			b := nodeBox(n)
			at, lo, hi, axis := cell(end.p.Y, c.lim.CellH), cell(b.top, c.lim.CellH), cell(b.bottom, c.lim.CellH)-1, "row"
			if math.Abs(end.p.Y-end.nxt.Y) > orthoTol {
				at, lo, hi, axis = cell(end.p.X, c.lim.CellW), cell(b.left, c.lim.CellW), cell(b.right, c.lim.CellW)-1, "column"
			}
			if at <= lo || at >= hi {
				c.add("C8.6", e.ID, "%s end (%.2f,%.2f) on %s %s lies on a corner cell, %s %.0f of %.0f to %.0f",
					end.name, end.p.X, end.p.Y, n.Shape, n.ID, axis, at, lo, hi)
			}
		}
	}
}

// mergedEnds returns, in the text profile, the edges whose end at their
// target is merged: it lies at one point of its node with another edge's
// end at its target, the two alike in style, color, arrowhead and class
// relation (S8, Merged ends).
func (c *checker) mergedEnds() map[string]bool {
	out := map[string]bool{}
	if !c.opts.Text {
		return out
	}
	edges := c.pg.Edges
	for i, a := range edges {
		for _, b := range edges[i+1:] {
			if routed(a) && routed(b) && mergedPair(a, b) {
				out[a.ID], out[b.ID] = true, true
			}
		}
	}
	return out
}

// mergedPair reports whether a and b end at their targets at one point
// of one node and are alike (S8, Merged ends).
func mergedPair(a, b model.PositionedEdge) bool {
	return a.To == b.To && a.From != a.To && b.From != b.To && dist(a.Points[len(a.Points)-1], b.Points[len(b.Points)-1]) <= attachTol &&
		a.Style == b.Style && a.Color == b.Color && a.Direction == b.Direction && a.Relation == b.Relation && a.Directed == b.Directed
}
