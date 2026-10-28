package contract

import (
	"math"
	"slices"

	"github.com/oxforge/diago/internal/model"
)

// checkEdgesPresent verifies C2.1: every spec edge is in the layout with a
// polyline of at least two points, and every layout edge is a spec edge,
// once. The second half needs the spec's ids (Options.EdgeIDs): each
// layout edge id the spec lacks, and each id two layout edges share, is
// reported once, in the order the layout first lists it.
func (c *checker) checkEdgesPresent() {
	count := make(map[string]int, len(c.pg.Edges))
	var order []string // the layout's edge ids, each once
	for _, e := range c.pg.Edges {
		if count[e.ID] == 0 {
			order = append(order, e.ID)
		}
		count[e.ID]++
		if !routed(e) {
			c.add("C2.1", e.ID, "edge has %d route points, want at least 2", len(e.Points))
		}
	}
	if c.opts.EdgeIDs == nil {
		return
	}
	spec := make(map[string]bool, len(c.opts.EdgeIDs))
	for _, id := range c.opts.EdgeIDs {
		spec[id] = true
	}
	for _, id := range order {
		switch n := count[id]; {
		case !spec[id] && n > 1:
			c.add("C2.1", id, "%d layout edges under this id are not in the spec", n)
		case !spec[id]:
			c.add("C2.1", id, "layout edge is not in the spec")
		case n > 1:
			c.add("C2.1", id, "%d layout edges share this id, want 1", n)
		}
	}
	for _, id := range c.opts.EdgeIDs {
		if count[id] == 0 {
			c.add("C2.1", id, "spec edge is missing from the layout")
		}
	}
}

// checkAttachment verifies C2.2: the first point lies on the source node's
// outline and the last on the target's.
func (c *checker) checkAttachment() {
	for _, e := range c.pg.Edges {
		if !routed(e) {
			continue
		}
		for _, end := range []struct {
			node string
			p    model.Point
		}{{e.From, e.Points[0]}, {e.To, e.Points[len(e.Points)-1]}} {
			n, ok := c.nodes[end.node]
			if !ok {
				c.add("C2.2", e.ID, "endpoint references unknown node %q", end.node)
				continue
			}
			if d := outlineDist(n, end.p); d > attachTol {
				c.add("C2.2", e.ID, "endpoint (%.2f,%.2f) is %.2f px off the %s outline of node %s",
					end.p.X, end.p.Y, d, n.Shape, n.ID)
			}
		}
	}
}

// checkOrthogonal verifies C3: every segment is horizontal or vertical and
// has nonzero length, and every interior point is a bend (C0 Routes): the
// two segments that meet there are perpendicular, so the route neither
// runs straight through it nor turns back on itself. A repeated point is
// reported once, as its zero-length segment, and the bends are read on the
// route without it; a point between a diagonal segment and another is
// left to the diagonal's report.
func (c *checker) checkOrthogonal() {
	for _, e := range c.pg.Edges {
		pts := e.Points
		kept := make([]int, 0, len(pts)) // the indices of the distinct points
		for i := range pts {
			if i > 0 {
				p, q := pts[i-1], pts[i]
				switch {
				case horizontal(p, q) && vertical(p, q):
					c.add("C3", e.ID, "segment %d has zero length: point %d repeats (%.2f,%.2f)", i-1, i, p.X, p.Y)
				case !horizontal(p, q) && !vertical(p, q):
					c.add("C3", e.ID, "segment %d (%.2f,%.2f)->(%.2f,%.2f) is diagonal", i-1, p.X, p.Y, q.X, q.Y)
				}
			}
			if n := len(kept); n > 0 && horizontal(pts[kept[n-1]], pts[i]) && vertical(pts[kept[n-1]], pts[i]) {
				continue
			}
			kept = append(kept, i)
		}
		for k := 1; k+1 < len(kept); k++ {
			a, b, d := pts[kept[k-1]], pts[kept[k]], pts[kept[k+1]]
			switch collinear, onward := straightAt(a, b, d); {
			case collinear && onward:
				c.add("C3", e.ID, "point %d (%.2f,%.2f) lies in the middle of a straight run, not on a bend", kept[k], b.X, b.Y)
			case collinear:
				c.add("C3", e.ID, "the route turns back on itself at point %d (%.2f,%.2f), not on a bend", kept[k], b.X, b.Y)
			}
		}
	}
}

// straightAt reports whether segments a-b and b-d, both of nonzero length,
// lie on one horizontal or vertical line, so b is no bend (C3), and
// whether d then goes on the way b was reached rather than back. A
// diagonal segment (C3) is collinear with nothing.
func straightAt(a, b, d model.Point) (collinear, onward bool) {
	axial := func(p, q model.Point) bool { return horizontal(p, q) != vertical(p, q) }
	if !axial(a, b) || !axial(b, d) || horizontal(a, b) != horizontal(b, d) {
		return false, false
	}
	return true, (b.X-a.X)*(d.X-b.X)+(b.Y-a.Y)*(d.Y-b.Y) > 0
}

// terminals is where an edge's terminal segments lie (C4, C5, C7, C9):
// the first segment at its source and the last at its target, each read,
// on a route that breaks C3, as the straight run the route leaves its end
// by (stubRun), so that a repeated point, or a point in the middle of that
// run, is C3's alone. first and last count the segments each run takes,
// segs the route's.
type terminals struct{ first, last, segs int }

// terminalsOf returns where e's terminal segments lie.
func terminalsOf(e model.PositionedEdge) terminals {
	if !routed(e) {
		return terminals{}
	}
	first, last := stubRuns(e.Points)
	return terminals{first.segs, last.segs, len(e.Points) - 1}
}

// atSource and atTarget report whether segment i lies in the terminal
// segment at the edge's source or at its target.
func (t terminals) atSource(i int) bool { return i < t.first }
func (t terminals) atTarget(i int) bool { return i >= t.segs-t.last }

// at reports whether segment i of e lies in its terminal segment at node
// id.
func (t terminals) at(e model.PositionedEdge, i int, id string) bool {
	return (e.From == id && t.atSource(i)) || (e.To == id && t.atTarget(i))
}

// checkNodeInteriors verifies C4: no segment passes through a node box. The
// terminal segment at an edge's own endpoint node (terminals) is exempt: it
// starts on the outline, which can lie inside the box, and C7 sends it
// outward.
func (c *checker) checkNodeInteriors() {
	for _, e := range c.pg.Edges {
		t := terminalsOf(e)
		for _, n := range c.pg.Nodes {
			b := nodeBox(n).inflate(-penetrationTol)
			for i := 0; i+1 < len(e.Points); i++ {
				if t.at(e, i, n.ID) {
					continue
				}
				if pen := penetration(e.Points[i], e.Points[i+1], b); pen > penetrationTol {
					c.add("C4", e.ID, "segment %d runs %.2f px through node %s", i, pen, n.ID)
				}
			}
		}
	}
}

// checkNodeClearance verifies C5: every segment keeps the node clearance from
// every node box, but the terminal segment at the edge's own endpoint node,
// which starts on its outline (C4's exemption, read as C4 reads it:
// terminals), so a route that breaks C3 near an end is not also read as a
// wire beside its own node.
func (c *checker) checkNodeClearance() {
	for _, e := range c.pg.Edges {
		t := terminalsOf(e)
		for _, n := range c.pg.Nodes {
			b := nodeBox(n).inflate(c.lim.NodeClearance - slack)
			for i := 0; i+1 < len(e.Points); i++ {
				if t.at(e, i, n.ID) {
					continue
				}
				if pen := penetration(e.Points[i], e.Points[i+1], b); pen > penetrationTol {
					c.add("C5", e.ID, "segment %d comes within %.0f px of node %s", i, c.lim.NodeClearance, n.ID)
				}
			}
		}
	}
}

// checkGroupClearance verifies C6.1: an edge with no endpoint inside a
// group keeps the node clearance from the group's box.
func (c *checker) checkGroupClearance() {
	for _, e := range c.pg.Edges {
		for _, g := range c.pg.Groups {
			if m := c.members[g.ID]; m[e.From] || m[e.To] {
				continue
			}
			b := groupBox(g).inflate(c.lim.NodeClearance - slack)
			for i := 0; i+1 < len(e.Points); i++ {
				if pen := penetration(e.Points[i], e.Points[i+1], b); pen > penetrationTol {
					c.add("C6.1", e.ID, "segment %d comes within %.0f px of group %s", i, c.lim.NodeClearance, g.ID)
				}
			}
		}
	}
}

// checkGroupSides verifies C6.2: no segment of any edge runs along a side
// of a group's box. A segment parallel to a side keeps the track gap from
// it wherever their extents overlap; one that crosses a side is free.
func (c *checker) checkGroupSides() {
	for _, e := range c.pg.Edges {
		for _, g := range c.pg.Groups {
			for i := 0; i+1 < len(e.Points); i++ {
				if side, d, ok := c.alongSide(e.Points[i], e.Points[i+1], g); ok {
					c.add("C6.2", e.ID, "segment %d runs %.2f px from the %s side of group %s, under %.0f", i, d, side, g.ID, c.lim.TrackGap)
				}
			}
		}
	}
}

// alongSide reports the first side of group g that segment p-q runs
// parallel to within the track gap, where their extents overlap, and its
// distance from it (C6.2). In the text profile both are the cells the
// renderer draws them in: the segment's (a point on a cell boundary in the
// cell right of it or below it) and the side's, the box's edge cells.
func (c *checker) alongSide(p, q model.Point, g model.PositionedGroup) (string, float64, bool) {
	vert, horiz := vertical(p, q), horizontal(p, q)
	if vert == horiz {
		return "", 0, false // a point, or a diagonal (C3)
	}
	if c.text() {
		d, f := c.drawnCells(p, q), c.frameCells(g)
		if vert && spanOverlap(d.top, d.bottom, f.top, f.bottom) > 0 {
			return c.nearSide(d.left, f.left, f.right-1, c.lim.CellW, "left", "right")
		}
		if horiz && spanOverlap(d.left, d.right, f.left, f.right) > 0 {
			return c.nearSide(d.top, f.top, f.bottom-1, c.lim.CellH, "top", "bottom")
		}
		return "", 0, false
	}
	b := groupBox(g)
	if vert && spanOverlap(p.Y, q.Y, b.top, b.bottom) > penetrationTol {
		return c.nearSide(p.X, b.left, b.right, 1, "left", "right")
	}
	if horiz && spanOverlap(p.X, q.X, b.left, b.right) > penetrationTol {
		return c.nearSide(p.Y, b.top, b.bottom, 1, "top", "bottom")
	}
	return "", 0, false
}

// nearSide reports which of two parallel sides, at lo and hi, a segment
// on track lies within the track gap of, and how far from it, in px: unit
// px per step of the coordinates, a cell's in the text profile (C6.2).
func (c *checker) nearSide(track, lo, hi, unit float64, loName, hiName string) (string, float64, bool) {
	for _, s := range [...]struct {
		name string
		at   float64
	}{{loName, lo}, {hiName, hi}} {
		if d := math.Abs(track-s.at) * unit; d < c.lim.TrackGap-slack {
			return s.name, d, true
		}
	}
	return "", 0, false
}

// checkStubs verifies C7: the first and last segments leave their node
// perpendicular to the side the endpoint is on, outward, at least StubMin
// long. Each is read as the straight run it starts (stubRun), so a route
// that breaks C3 near an end is not also read as a short stub.
func (c *checker) checkStubs() {
	for _, e := range c.pg.Edges {
		if !routed(e) {
			continue
		}
		last := len(e.Points) - 1
		firstRun, lastRun := stubRuns(e.Points)
		for _, end := range []struct {
			node      string
			at, next  model.Point
			whichEnd  string
			segLength float64
		}{
			{e.From, e.Points[0], firstRun.end, "first", firstRun.length},
			{e.To, e.Points[last], lastRun.end, "last", lastRun.length},
		} {
			n, ok := c.nodes[end.node]
			if !ok {
				continue // C2.2 reports the unknown node
			}
			ss := sides(n, end.at)
			if len(ss) == 0 {
				continue // C2.2 reports the detached endpoint
			}
			dx, dy := end.next.X-end.at.X, end.next.Y-end.at.Y
			perpendicular := false
			for _, s := range ss {
				if s.outward(dx, dy) {
					perpendicular = true
				}
			}
			if !perpendicular {
				c.add("C7", e.ID, "%s run at node %s does not leave its %v side perpendicularly outward", end.whichEnd, n.ID, ss)
				continue
			}
			if end.segLength < c.lim.StubMin-slack {
				c.add("C7", e.ID, "%s run at node %s is %.2f px, under %.0f", end.whichEnd, n.ID, end.segLength, c.lim.StubMin)
			}
		}
	}
}

// straightRun is the straight run a route leaves an end by (stubRun):
// where it ends, its length, and how many of the route's segments it takes
// from that end.
type straightRun struct {
	end    model.Point
	length float64
	segs   int
}

// stubRuns returns the straight runs a route of at least one point leaves
// its first point by and its last point by (stubRun), the second read
// from the last point back.
func stubRuns(pts []model.Point) (first, last straightRun) {
	back := slices.Clone(pts)
	slices.Reverse(back)
	return stubRun(pts), stubRun(back)
}

// stubRun returns the straight run a route leaves pts[0] by (C7, C5): its
// first segment of nonzero length, continued through every next segment
// that goes on the same way. A repeated point and a point in the middle of
// the run (both C3) neither turn nor shorten it, and a repeated point
// before the run's first segment of nonzero length is part of it. A route
// with no segment of nonzero length returns pts[0], 0 and no segment.
func stubRun(pts []model.Point) straightRun {
	r := straightRun{end: pts[0]}
	for i, p := range pts[1:] {
		if horizontal(r.end, p) && vertical(r.end, p) {
			continue // a repeated point
		}
		if collinear, onward := straightAt(pts[0], r.end, p); r.length > 0 && (!collinear || !onward) {
			break // the run's first bend, or where it turns back
		}
		r.length += dist(r.end, p)
		r.end, r.segs = p, i+1
	}
	return r
}

// checkSelfRetrace verifies C10: an edge revisits no waypoint and no two of
// its segments overlap.
func (c *checker) checkSelfRetrace() {
	for _, e := range c.pg.Edges {
		pts := e.Points
		for i := range pts {
			for j := i + 2; j < len(pts); j++ {
				if dist(pts[i], pts[j]) <= retraceTol {
					c.add("C10", e.ID, "revisits (%.2f,%.2f) at points %d and %d", pts[i].X, pts[i].Y, i, j)
				}
			}
		}
		for i := 0; i+1 < len(pts); i++ {
			for j := i + 1; j+1 < len(pts); j++ {
				if ov := sharedRun(pts[i], pts[i+1], pts[j], pts[j+1], retraceTol); ov > retraceTol {
					c.add("C10", e.ID, "segments %d and %d retrace each other for %.2f px", i, j, ov)
				}
			}
		}
	}
}

// sharedRun returns how long two axis-parallel segments run on the same line
// (their coordinates on the constant axis within tol). Perpendicular and
// diagonal segments share nothing.
func sharedRun(a1, a2, b1, b2 model.Point, tol float64) float64 {
	switch {
	case horizontal(a1, a2) && horizontal(b1, b2) && math.Abs(a1.Y-b1.Y) <= tol:
		return spanOverlap(a1.X, a2.X, b1.X, b2.X)
	case vertical(a1, a2) && vertical(b1, b2) && math.Abs(a1.X-b1.X) <= tol:
		return spanOverlap(a1.Y, a2.Y, b1.Y, b2.Y)
	}
	return 0
}

// spanOverlap is the overlap of intervals [a1,a2] and [b1,b2], in either
// order; negative when apart.
func spanOverlap(a1, a2, b1, b2 float64) float64 {
	return math.Min(math.Max(a1, a2), math.Max(b1, b2)) - math.Max(math.Min(a1, a2), math.Min(b1, b2))
}
