package layered

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// reportedFan is congruence cg's fan-out as the layout reports it (C17,
// S12), in the engine's frame: the source's edges into the members, in
// cross-axis order of their last point, when fanOut finds one fan and it
// takes Rule C's shape (fanShape); else nil, with a
// congruence_fanout_skipped decision giving the reason.
func (n *nesting) reportedFan(ctx context.Context, pg *model.PositionedGraph, cg congruence) []int {
	why := n.fanOut(cg)
	var fan []int
	if why == "" {
		fan = n.fanEdges(cg, cg.groups()...)
		slices.SortStableFunc(fan, func(a, b int) int {
			pa, pb := pg.Edges[a].Points, pg.Edges[b].Points
			return cmp.Compare(pa[len(pa)-1].X, pb[len(pb)-1].X)
		})
		why = fanShape(pg, n.index, fan)
	}
	if why != "" {
		layoutdbg.Decision(ctx, "congruence_fanout_skipped",
			"phase", "congruence", "module", "diago", "spec_ref", "S12",
			"source", n.g.Nodes[cg.source].ID, "representative", n.name(cg.rep), "reason", why)
		return nil
	}
	return fan
}

// fanOut says why congruence cg reports no fan-out (S12), or "": its
// source is a node of the members' level, they sit in one of its layers,
// and every member's edges from the source are the counterparts of the
// representative's.
func (n *nesting) fanOut(cg congruence) string {
	if n.tree.In[cg.source] != cg.parent {
		return "source_outside"
	}
	l := n.levels[cg.parent]
	layer := l.out.Layers[l.groupAt[cg.rep]]
	own := n.fanEdges(cg, cg.rep)
	for i, k := range cg.members {
		if l.out.Layers[l.groupAt[k]] != layer {
			return "layers"
		}
		if len(n.fanEdges(cg, k)) != len(own) {
			return "fan_edges"
		}
		for _, e := range own {
			if n.index[n.g.Edges[cg.maps[i].edges[e]].From] != cg.source {
				return "fan_edges"
			}
		}
	}
	return ""
}

// fanEdges lists the edges from cg's source into groups ks, in edge order.
func (n *nesting) fanEdges(cg congruence, ks ...int) []int {
	var out []int
	for e, ed := range n.g.Edges {
		if n.index[ed.From] != cg.source {
			continue
		}
		for _, k := range ks {
			if n.tree.Within(n.index[ed.To], k) {
				out = append(out, e)
			}
		}
	}
	return out
}

// fans lists, per congruence whose members are container c's children
// and whose source is a node of c's level, the level edges from the
// source into the members (S12, Rule C).
func (n *nesting) fans(c int) [][]int {
	l := n.levels[c]
	var out [][]int
	for _, cg := range n.cgs {
		if cg.parent != c || n.tree.In[cg.source] != c {
			continue
		}
		var fan []int
		for _, e := range n.fanEdges(cg, cg.groups()...) {
			fan = append(fan, l.edgeAt[e])
		}
		out = append(out, fan)
	}
	return out
}

// fanShape says why a fan, its edges in row order, does not take Rule C's
// shape (S12), or "": the shape contract C17.3 checks, the two edges of
// every rank from both ends of the row spread on one track, and no two of
// its edges cross. An edge's spread run is its first segment across the
// flow axis beyond its source's box on the flow axis, by more than C17's
// tolerance (congruentTol), as C17.3 finds it: in the engine's frame a
// horizontal one above or below the box.
func fanShape(pg *model.PositionedGraph, index map[string]int, fan []int) string {
	spread := func(e int) (float64, bool) {
		ed := pg.Edges[e]
		src := pg.Nodes[index[ed.From]]
		for i := 0; i+1 < len(ed.Points); i++ {
			p, q := ed.Points[i], ed.Points[i+1]
			if math.Abs(p.Y-q.Y) <= noise && math.Abs(p.X-q.X) > noise &&
				(p.Y < src.Y-src.Height/2-congruentTol || p.Y > src.Y+src.Height/2+congruentTol) {
				return p.Y, true
			}
		}
		return 0, false
	}
	for i := 0; i < len(fan)/2; i++ {
		a, okA := spread(fan[i])
		b, okB := spread(fan[len(fan)-1-i])
		if okA && okB && math.Abs(a-b) > noise {
			return "lanes"
		}
	}
	routes := make([][]model.Point, len(fan))
	for i, e := range fan {
		routes[i] = pg.Edges[e].Points
	}
	for _, cs := range route.Crossings(routes, 0) {
		if len(cs) > 0 {
			return "crossing"
		}
	}
	return ""
}
