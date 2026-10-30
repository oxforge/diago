package route

import (
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// columns settles every side column once every end has attached and every
// self-loop has its side (S8, Side attachments): each column first runs
// Reach out; then, in edge order, an edge's head before its tail, each
// moves out over the x it aims at (columnAim) when that column keeps the
// row clear. So an end attached early never takes a column that a later
// end's column, Reach out, leaves no room for. The ends of a side rail
// land Reach out and move only as one: onto the trunk it lands beside,
// where it may (joinTrunk). Last, in edge order, every column that has
// landed beside another edge's vertical in its channel gives way (S8,
// Ports).
func (r *router) columns(ctx context.Context) {
	for e := range r.attach {
		for which, a := range r.attach[e] {
			if a != nil {
				a.vx = r.vertexX(r.end(e, which), a.side) + sign(a.side)*r.reach()
				r.port[e][which] = a.vx
			}
		}
	}
	for e := range r.attach {
		for which, a := range r.attach[e] {
			if a != nil {
				r.moveOut(ctx, e, which)
			}
		}
	}
	for e := range r.attach {
		for which, a := range r.attach[e] {
			if a != nil {
				r.joinTrunk(ctx, e, which)
			}
		}
	}
	for e := range r.attach {
		for which, a := range r.attach[e] {
			if a != nil {
				r.giveWay(ctx, e, which)
			}
		}
	}
}

// moveOut moves edge e's side column over the x it aims at, when that is
// farther out than its column and keeps the row clear. An end on a side
// rail never moves out on its own. A column that the row keeps from moving
// out falls back to Reach out, and is logged.
//
// A head on a node with faces whose tail, on a pinned node, attached first
// aims over the tail's column before that column moves out, and lands
// where it would over the column landed: the tail's column moves out only
// over the head node's center, which lies inside the head's own column
// Reach out. This holds because a one-hop head attached after its tail
// takes the tail's side (rectSide), and a replay keeps both recorded sides.
func (r *router) moveOut(ctx context.Context, e, which int) {
	a := r.attach[e][which]
	v := r.end(e, which)
	vx := r.column(v, a.side, r.columnAim(e, which))
	if r.railed(e, which) || sign(a.side)*(vx-a.vx) <= 0 {
		return
	}
	if !r.rowClearOut(e, which, vx) {
		layoutdbg.Decision(ctx, "column_fell_back",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"edge", r.g.Level.Edges[e].ID, "end", endName(which), "node", r.node(v).ID, "side", vertexName(a.side), "face", a.rect,
			"aim", vx, "column", a.vx)
		return
	}
	a.vx = vx
	r.port[e][which] = vx
}

// railed reports whether edge e's side attachment is on a side rail (S8):
// it shares its pinned node's side vertex with another end, a self-loop's
// among them. Those ends land on one column Reach out, which C9.1 lets
// them share, and move only as one.
func (r *router) railed(e, which int) bool {
	ends, loop := r.onColumn(e, which)
	return len(ends) > 1 || loop
}

// onColumn returns the ends on edge e's side column: that end and, at a
// pinned node's side vertex, every other end attached there, in edge
// order; loop reports whether a self-loop leaves that vertex too.
func (r *router) onColumn(e, which int) (ends []endRef, loop bool) {
	v := r.end(e, which)
	ends = []endRef{{e, which}}
	if !r.pinned(v) {
		return ends, false
	}
	rail := r.rails[v][slot(r.attach[e][which].side)]
	for _, en := range rail.ends {
		if en.edge != e {
			ends = append(ends, en)
		}
	}
	return ends, rail.loop
}

// indexRails records what leaves each side vertex of every pinned node
// (S8): the ends attached there, in edge order, and whether a self-loop
// leaves it too. It runs once every end has attached and every self-loop
// has its side; no end attaches or changes side after.
func (r *router) indexRails() {
	r.rails = make([][2]sideRail, len(r.g.Level.Nodes))
	for e, ends := range r.attach {
		for which, a := range ends {
			if a == nil {
				continue
			}
			if v := r.end(e, which); r.pinned(v) {
				rail := &r.rails[v][slot(a.side)]
				rail.ends = append(rail.ends, endRef{e, which})
			}
		}
	}
	for _, lj := range r.loopAt {
		if lj.side != ports.Bottom {
			r.rails[lj.node][slot(lj.side)].loop = true
		}
	}
}

// joinTrunk moves the side rail whose first end is edge e's onto the
// trunk it lands beside (S8, Ports): the x of the pinned in-vertex that
// the first of its ends, in edge order, that is a forward one-hop edge's
// into a pinned node's in-vertex ends on, where that x lies outward of the
// rail's column within Span, the row stays clear there and no other
// edge's port or dummy column in a channel its ends enter lies within
// InLaneGap of it, the in-ports on that trunk aside (hemmed). Its wires
// into the vertex then run straight on the trunk instead of stepping onto
// it beside the wires converging there (C9.2), and the move is logged.
func (r *router) joinTrunk(ctx context.Context, e, which int) {
	a := r.attach[e][which]
	v := r.end(e, which)
	if !r.pinned(v) {
		return
	}
	rail := r.rails[v][slot(a.side)]
	if len(rail.ends) < 2 || rail.loop || rail.ends[0] != (endRef{e, which}) {
		return
	}
	conv, x, ok := r.railTrunk(rail.ends, a)
	if !ok || !r.rowClear(e, which, x) || r.hemmed(rail.ends, x, true) || r.leavesBeside(rail.ends, x) {
		return
	}
	for _, en := range rail.ends {
		r.attach[en.edge][en.which].vx = x
		r.port[en.edge][en.which] = x
	}
	r.trunkJoined(ctx, conv, "rail", x, len(rail.ends))
}

// railTrunk is the trunk a side rail of ends, at attachment a, lands
// beside (joinTrunk), and the end that converges on it: the in-vertex x
// of the first of its ends, in edge order, that is a forward one-hop
// edge's head into a pinned node's in-vertex (not a side attachment
// there), whose x lies outward of the rail's column, beyond float noise,
// within Span.
func (r *router) railTrunk(ends []endRef, a *attachment) (edge int, x float64, ok bool) {
	for _, en := range ends {
		chain := r.g.Chains[en.edge]
		if en.which != ports.Head || len(chain) != 2 || r.reversed(en.edge) || !r.pinnedEnd(en.edge, ports.Tail) {
			continue
		}
		x := r.x[chain[1]]
		if d := sign(a.side) * (x - a.vx); d > noise && d <= r.o.Span {
			return en.edge, x, true
		}
	}
	return -1, 0, false
}

// leavesBeside reports whether, with a side rail of ends on the trunk x,
// an end of it that goes elsewhere would leave the trunk for a column
// within InLaneGap of the entry column of another wire that converges on
// that trunk, in the channel below (S8, Ports): the stop that wire holds
// in the rail's row, a port (a pinned node's out-vertex among them), a
// side column or a dummy column. The two would swap columns: the end must
// take its lane above the converging jog, which leaves the trunk's run to
// it, and the jog's column comes down beside the end's, so that either
// lane order runs two verticals on one column (C9.1) or side by side
// (C9.2). An end goes elsewhere unless its edge is one hop into the
// pinned in-vertex on x; it leaves the trunk for its next stop, its
// in-port or its first dummy. A wire converges on the trunk when its
// chain ends in the row below on a pinned in-vertex on x.
func (r *router) leavesBeside(ends []endRef, x float64) bool {
	g := r.g
	for _, en := range ends {
		chain := g.Chains[en.edge]
		if en.which != ports.Head || len(chain) < 2 {
			continue
		}
		next := r.x[chain[1]]
		if len(chain) == 2 {
			if r.pinnedEnd(en.edge, ports.Tail) && math.Abs(r.port[en.edge][ports.Tail]-x) <= noise {
				continue // it converges on the trunk
			}
			next = r.port[en.edge][ports.Tail]
		}
		c := g.Vertices[chain[0]].Layer
		for f, other := range g.Chains {
			if len(other) < 2 || slices.ContainsFunc(ends, func(o endRef) bool { return o.edge == f }) {
				continue
			}
			top := g.Vertices[other[0]].Layer
			if top+len(other)-1 != c+1 || c < top || !r.pinnedEnd(f, ports.Tail) || math.Abs(r.port[f][ports.Tail]-x) > noise {
				continue // the chain does not converge on the trunk in channel c
			}
			entry := r.x[other[c-top]]
			if c == top {
				entry = r.port[f][ports.Head]
			}
			if math.Abs(entry-next) < r.o.InLaneGap {
				return true
			}
		}
	}
	return false
}

// giveWay moves edge e's side column outward when it lies within
// InLaneGap of another edge's port or dummy column in the channel it
// enters (S8, Ports): by InLaneGap, up to four times, to the first spot
// clear of them that keeps its row clear, and nowhere when there is none.
// A side rail moves as one, clear of them in every channel its ends
// enter, and not at all when a self-loop rises along it, Reach out. A
// column that gives way is logged, found or not, and so is one that
// stays on its trunk where it would have given way (trunkJoined).
func (r *router) giveWay(ctx context.Context, e, which int) {
	a := r.attach[e][which]
	ends, loop := r.onColumn(e, which)
	if loop {
		return
	}
	if !r.hemmed(ends, a.vx, true) {
		if layoutdbg.Armed(ctx) && r.hemmed(ends, a.vx, false) {
			r.trunkJoined(ctx, e, "column", a.vx, 0)
		}
		return
	}
	from := a.vx
	for k := 1; k <= 4; k++ {
		x := a.vx + sign(a.side)*float64(k)*r.o.InLaneGap
		if r.rowClear(e, which, x) && !r.hemmed(ends, x, true) {
			for _, en := range ends {
				r.attach[en.edge][en.which].vx = x
				r.port[en.edge][en.which] = x
			}
			r.columnGaveWay(ctx, e, which, from, x, true)
			return
		}
	}
	r.columnGaveWay(ctx, e, which, from, from, false)
}

// columnGaveWay logs edge e's side column giving way (giveWay): from its
// x to the spot it found, or staying where it found none.
func (r *router) columnGaveWay(ctx context.Context, e, which int, from, to float64, found bool) {
	a := r.attach[e][which]
	layoutdbg.Decision(ctx, "column_gave_way",
		"phase", "route", "module", "diago", "spec_ref", "S8",
		"edge", r.g.Level.Edges[e].ID, "end", endName(which), "node", r.node(r.end(e, which)).ID, "side", vertexName(a.side),
		"from", from, "to", to, "found", found)
}

// hemmed reports whether x lies within InLaneGap of another edge's port or
// dummy column in a channel one of ends enters (S8, Ports): the channel
// below the end's node for a chain's head, above it for its tail. Those
// are another chain's stops in the two layers the channel joins: its port
// where the chain ends, unless that end is a side attachment, which holds
// none, and its dummy's column elsewhere. On a side rail, a stop within
// Snap of x on the wire of another of ends is the rail's own run, not
// another edge's; nor, with trunks, does the in-port of a wire that ends
// on the pinned in-vertex one of ends' edges ends on hold x, that
// vertex's trunk (trunkFor): for no end of a side rail, which keeps
// whole, unless an end of it that goes elsewhere would leave the trunk
// beside another wire's entry column.
func (r *router) hemmed(ends []endRef, x float64, trunks bool) bool {
	g := r.g
	onRail := func(f int) bool {
		return slices.ContainsFunc(ends, func(en endRef) bool { return en.edge == f })
	}
	for _, en := range ends {
		c := g.Vertices[r.end(en.edge, en.which)].Layer
		if en.which == ports.Tail {
			c--
		}
		for f, chain := range g.Chains {
			if f == en.edge || len(chain) < 2 {
				continue
			}
			top := g.Vertices[chain[0]].Layer
			if c < top || c >= top+len(chain)-1 {
				continue // the chain does not run through channel c
			}
			for i := c - top; i <= c-top+1; i++ {
				stop, fw := r.x[chain[i]], -1
				switch i {
				case 0:
					fw = ports.Head
				case len(chain) - 1:
					fw = ports.Tail
				}
				if fw >= 0 {
					if r.attach[f][fw] != nil {
						continue
					}
					stop = r.port[f][fw]
				}
				if onRail(f) && math.Abs(stop-x) <= r.o.Snap {
					continue
				}
				if trunks && fw == ports.Tail && r.trunkFor(ends, en, f, stop, x) {
					continue
				}
				if math.Abs(stop-x) < r.o.InLaneGap {
					return true
				}
			}
		}
	}
	return false
}

// trunkFor reports whether edge f's in-port at fx, in the channel end en
// of ends enters, is a trunk at x that holds nothing against en (hemmed,
// S8 Ports): the trunk of the pinned in-vertex en's edge ends on (trunk),
// or, on a side rail, that of the vertex another of its ends ends on,
// unless an end of the rail that goes elsewhere would leave that trunk
// beside another wire's entry column (leavesBeside).
func (r *router) trunkFor(ends []endRef, en endRef, f int, fx, x float64) bool {
	if r.trunk(en.edge, f, fx, x) {
		return true
	}
	return len(ends) > 1 && slices.ContainsFunc(ends, func(o endRef) bool { return r.trunk(o.edge, f, fx, x) }) && !r.leavesBeside(ends, x)
}

// rowClear reports whether edge e's side column at vx and its stub keep
// the row clear (S8): the node clearance from every other vertex of the
// row, and InLaneGap from every side column and stub of the row's other
// nodes, crossing none.
func (r *router) rowClear(e, which int, vx float64) bool {
	v := r.end(e, which)
	vertex := r.vertexX(v, r.attach[e][which].side)
	return !r.blocked(v, vx, vertex, 0) && !r.crowded(v, vx, vertex)
}

// rowClearOut is rowClear for a column moving out over the x it aims at,
// where a vertex exactly at the node clearance, within noise, keeps the
// row clear: a room S7 kept is solved to exactly the clearance (S8, Side
// attachments).
func (r *router) rowClearOut(e, which int, vx float64) bool {
	v := r.end(e, which)
	vertex := r.vertexX(v, r.attach[e][which].side)
	return !r.blocked(v, vx, vertex, noise) && !r.crowded(v, vx, vertex)
}

// crowded reports whether a side attachment of node v, its stub from
// vertex to the column vx and the column, would come within InLaneGap of
// the stub or the column of a side attachment of another node of v's row,
// or cross it. Two attachments meet only between two neighbors, facing
// each other, so it is enough that their stubs keep InLaneGap apart.
func (r *router) crowded(v int, vx, vertex float64) bool {
	lo, hi := math.Min(vx, vertex), math.Max(vx, vertex)
	layer := r.g.Vertices[v].Layer
	for e, ends := range r.attach {
		for which, a := range ends {
			if a == nil {
				continue
			}
			o := r.end(e, which)
			if o == v || r.g.Vertices[o].Layer != layer {
				continue
			}
			ov := r.vertexX(o, a.side)
			if lo < math.Max(a.vx, ov)+r.o.InLaneGap && hi > math.Min(a.vx, ov)-r.o.InLaneGap {
				return true
			}
		}
	}
	return false
}

// usable reports whether a side attachment may take node v's side: no
// other end holds it, and it is not the right face of a node whose
// self-loop runs there.
func (r *router) usable(v int, side ports.Vertex) bool {
	return r.taken[v][slot(side)] == 0 && (side != ports.Right || len(r.loops[v]) == 0)
}

// vertexX is the x of node v's side vertex or side face.
func (r *router) vertexX(v int, side ports.Vertex) float64 {
	return r.x[v] + sign(side)*r.node(v).W/2
}

// reach is how far a side column sits outside its side (S8).
func (r *router) reach() float64 { return ports.Reach(r.o.Reach, r.o.Text) }

// columnFor is where an end attached at node v's side first puts its
// column: over aim (column), or the column Reach out when that one and its
// stub would not keep the node clearance from the row's other vertices;
// blocked reports that fallback.
func (r *router) columnFor(v int, side ports.Vertex, aim float64) (vx float64, blocked bool) {
	vertex := r.vertexX(v, side)
	vx = r.column(v, side, aim)
	if r.blocked(v, vx, vertex, 0) {
		return vertex + sign(side)*r.reach(), true
	}
	return vx, false
}

// column is the approach column on node v's side toward aim: reach outside
// the side, or at aim when that is farther out.
func (r *router) column(v int, side ports.Vertex, aim float64) float64 {
	clear := r.vertexX(v, side) + sign(side)*r.reach()
	if side == ports.Right {
		return math.Max(aim, clear)
	}
	return math.Min(aim, clear)
}

// blocked reports whether a side attachment of node v, a stub from vertex
// to the column vx at mid-height and the column itself, would come within
// the node clearance of another vertex of v's row by more than slack (the
// stub ends on the column, so its stretch holds the column's x): 0
// takes the clearance as computed, noise lets a vertex exactly at it,
// where S7 solves a room to, keep the row clear. A node with self-loops
// reaches as far out as its outermost loop leg: a node with faces that
// far right of its right face (ports.LoopOut), a pinned node as far
// beyond each side vertex as its loops' columns rise there (S8,
// ports.Loops): Reach beside a side vertex a loop leaves, a step
// (ports.LoopStep) farther for each loop nested outside another or
// leaving its out-vertex. At a pinned node, whose side attachments
// always happen, and for a dummy's own column (dummyRoom), a dummy of the
// row is a wire: the stub and the column keep InLaneGap from its column,
// not the node clearance from its box.
func (r *router) blocked(v int, vx, vertex, slack float64) bool {
	g := r.g
	lo, hi := math.Min(vx, vertex), math.Max(vx, vertex)
	wires := r.pinned(v) || g.Dummy(v)
	for _, o := range g.Layers[g.Vertices[v].Layer] {
		if o == v {
			continue
		}
		half := g.Vertices[o].W / 2
		left, right := r.x[o]-half-r.o.Clearance, r.x[o]+half+r.o.Clearance
		switch {
		case wires && g.Dummy(o):
			left, right = r.x[o]-r.o.InLaneGap, r.x[o]+r.o.InLaneGap
		case r.pinned(o):
			right += r.loopReach[o][slot(ports.Right)]
			left -= r.loopReach[o][slot(ports.Left)]
		case !g.Dummy(o) && len(r.loops[o]) > 0:
			right += ports.LoopOut(r.o.Reach, r.o.InLaneGap, 0, r.rooms[o], r.o.Text)
		}
		if lo < right-slack && hi > left+slack {
			return true
		}
	}
	return false
}
