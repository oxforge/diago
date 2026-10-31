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
// takes Rule C's shape beyond the source's box or its stand-in's
// (fanShape, spreadBeyond); else nil, with a congruence_fanout_skipped
// decision giving the reason.
func (n *nesting) reportedFan(ctx context.Context, pg *model.PositionedGraph, cg congruence) []int {
	why := n.fanOut(cg)
	var fan []int
	if why == "" {
		fan = n.fanEdges(cg, cg.groups()...)
		slices.SortStableFunc(fan, func(a, b int) int {
			pa, pb := pg.Edges[a].Points, pg.Edges[b].Points
			return cmp.Compare(pa[len(pa)-1].X, pb[len(pb)-1].X)
		})
		why = fanShape(pg, fan, n.spreadBeyond(pg, cg))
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
// source is a node of the members' level or has a stand-in there
// (standIn), they sit in one of its layers, and every member's edges from
// the source are the counterparts of the representative's.
func (n *nesting) fanOut(cg congruence) string {
	if n.tree.In[cg.source] != cg.parent && n.standIn(cg) < 0 {
		return "source_outside"
	}
	l := n.levels[cg.parent]
	layer := l.out.Layers[l.groupAt[cg.rep]]
	own := n.fanEdges(cg, cg.rep)
	for i, k := range cg.members {
		if l.out.Layers[l.groupAt[k]] != layer {
			return "layers"
		}
		if !n.sameFan(cg, i, own) {
			return "fan_edges"
		}
	}
	return ""
}

// sameFan reports whether member i of congruence cg holds as many edges
// from the source as the representative, own, and they are own's
// counterparts (S12); else fanOut rejects the fan as fan_edges.
func (n *nesting) sameFan(cg congruence, i int, own []int) bool {
	if len(n.fanEdges(cg, cg.members[i])) != len(own) {
		return false
	}
	for _, e := range own {
		if n.index[n.g.Edges[cg.maps[i].edges[e]].From] != cg.source {
			return false
		}
	}
	return true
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

// levelFan is a congruence's fan at the members' level (S12, Rule C): the
// level edges from the source, or from its stand-in, into the members,
// and the level nodes of the congruence's groups.
type levelFan struct {
	edges, groups []int
}

// fans lists the fans of container c's level that may be one fan (S12,
// Rule C): those of the congruences whose members are c's children and
// whose source lies on c's level or has a stand-in there (standIn), but
// for those fanOut rejects as fan_edges (sameFan). Those it rejects as
// layers are left out once the level is ranked (oneLayer).
func (n *nesting) fans(c int) []levelFan {
	l := n.levels[c]
	var out []levelFan
	for _, cg := range n.cgs {
		if cg.parent != c || (n.tree.In[cg.source] != c && n.standIn(cg) < 0) {
			continue
		}
		own := n.fanEdges(cg, cg.rep)
		one := true
		for i := range cg.members {
			one = one && n.sameFan(cg, i, own)
		}
		if !one {
			continue
		}
		var fan levelFan
		for _, e := range n.fanEdges(cg, cg.groups()...) {
			fan.edges = append(fan.edges, l.edgeAt[e])
		}
		for _, k := range cg.groups() {
			fan.groups = append(fan.groups, l.groupAt[k])
		}
		out = append(out, fan)
	}
	return out
}

// oneLayer lists the edges of each of fans whose groups all sit in one
// layer of layers (S3), the fans whose spread runs route pairs (S8; S12,
// Rule C): a fan whose members sit in two or more is not one fan, and
// fanOut rejects it as layers.
func oneLayer(fans []levelFan, layers []int) [][]int {
	var out [][]int
	for _, f := range fans {
		if !slices.ContainsFunc(f.groups, func(v int) bool { return layers[v] != layers[f.groups[0]] }) {
			out = append(out, f.edges)
		}
	}
	return out
}

// fanShape says why a fan, its edges in row order, does not take Rule C's
// shape (S12), or "": the shape C17.3 checks, the two edges of every rank
// from both ends of the row spread on one track, and no two of its edges
// cross. It shares C17.3's spread run, an edge's first segment across the
// flow axis that lies above or below box by more than C17's tolerance
// (congruentTol), and its box: the source's or its stand-in's
// (spreadBeyond), which for every fan fanOut accepts is C17.3's outermost
// group that holds the source and not the edge's other end. It differs
// in being stricter: it works in the engine's frame, takes a segment as
// across the flow only when it is level within float noise, where C17.3
// allows its tolerance, and pairs two tracks only within that noise, so
// it may skip as lanes a fan C17.3 would pass, never the other way round,
// on routes whose segments are level or upright within noise, as the
// router's are.
func fanShape(pg *model.PositionedGraph, fan []int, box [2]float64) string {
	spread := func(e int) (float64, bool) {
		ed := pg.Edges[e]
		for i := 0; i+1 < len(ed.Points); i++ {
			p, q := ed.Points[i], ed.Points[i+1]
			if math.Abs(p.Y-q.Y) <= noise && math.Abs(p.X-q.X) > noise &&
				(p.Y < box[0]-congruentTol || p.Y > box[1]+congruentTol) {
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

// spreadBeyond is the box a fan's spread runs lie beyond (C17.3), its
// top and bottom in the engine's frame: congruence cg's source's, or its
// stand-in's (standIn).
func (n *nesting) spreadBeyond(pg *model.PositionedGraph, cg congruence) [2]float64 {
	if k := n.standIn(cg); k >= 0 {
		b := pg.Groups[n.tree.Containers[k].Group]
		return [2]float64{b.Y, b.Y + b.Height}
	}
	src := pg.Nodes[cg.source]
	return [2]float64{src.Y - src.Height/2, src.Y + src.Height/2}
}

// standIn is the group that stands in for set cg's source at the members'
// level (S12, Rule C), a congruence's or a degraded set's, or -1: the
// group the source lies in, when that group is a child of the members'
// parent, is no congruence's group and copies no level (Rule A). A source
// deeper inside, outside the members' parent, or in a congruence's group
// or a copy has none.
func (n *nesting) standIn(cg congruence) int {
	k := n.tree.In[cg.source]
	if k == cg.parent || n.tree.Containers[k].Parent != cg.parent {
		return -1
	}
	if _, ok := n.copies[k]; ok {
		return -1
	}
	for _, o := range n.cgs {
		if slices.Contains(o.groups(), k) {
			return -1
		}
	}
	return k
}

// sourceFans lists, per set whose source container c stands in for
// (standIn), a congruence or a set that degraded (n.degraded), the level
// edges from the source into the set's groups, whose terminals S7 keeps on
// the source's ports (Separation; S12, Rule C).
func (n *nesting) sourceFans(c int) [][]int {
	l := n.levels[c]
	var out [][]int
	for _, cg := range slices.Concat(n.cgs, n.degraded) {
		if n.standIn(cg) != c {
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
