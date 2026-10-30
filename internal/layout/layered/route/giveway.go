package route

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// deconflict moves a port that lands within InLaneGap of another node's
// port or side column, or of a dummy column, in its channel, where their
// verticals could run side by side (S8): to the spot it gives way to. The
// ports of one node, a rake, may sit closer than the in-lane gap. A spot
// that passes another end of its node inverts two ports, which no lane
// order undoes: when the port takes one, the ports of its face take their
// positions in the order they held. A pinned vertex and an anchored port
// (S9) never move, nor does a side column here: it gave way already, in
// columns, and a port moves off one that found no spot there; but the
// column of the exit whose first hop ends on the port follows it (follow).
// Where no step of the port's lands on a clear spot, it takes one exactly
// InLaneGap beside the ends it must clear (besideSpot), unless it is a
// terminal's, where the parent level anchors its wire (S9), or its wire
// runs straight from it on its x to the next stop, which a spot beside
// would give two bends (straightAt). A port of a text node at its cap
// tries the steps and the spots beside inside its face's corners before
// those on its corner cells (spans). Each port that gives way is logged,
// found or not.
func (r *router) deconflict(ctx context.Context) {
	for e, chain := range r.g.Chains {
		if len(chain) < 2 {
			continue
		}
		w := r.wires[e]
		for _, which := range [2]int{ports.Head, ports.Tail} {
			if r.fixedEnd(e, which) {
				continue
			}
			i, v := 0, r.end(e, which)
			if which == ports.Tail {
				i = len(w.stops) - 1
			}
			c, x0 := w.channels(i)[0], w.stops[i]
			if r.clear(c, x0, e, v, 0) {
				if layoutdbg.Armed(ctx) && r.trunkHeld([]int{c}, e, x0) {
					r.trunkJoined(ctx, e, "port", x0, 0)
				}
				continue
			}
			var (
				x               float64
				passes, ok      bool
				beside, refused = false, 0
			)
			for _, on := range r.spans(v) {
				if x, passes, ok = r.spot(c, e, v, which, x0, on); ok {
					break
				}
				if !r.g.IsTerminal(v) && !r.straightAt(e, which) {
					var n int
					x, n, ok = r.besideSpot(c, e, v, which, i, x0, on)
					beside, refused = ok, refused+n
					if ok {
						break
					}
				}
			}
			if !ok {
				layoutdbg.Decision(ctx, "port_gave_way",
					"phase", "route", "module", "diago", "spec_ref", "S8",
					"edge", r.g.Level.Edges[e].ID, "end", endName(which), "from", x0, "to", x0, "passes", false, "reordered", 0,
					"column_followed", false, "found", false, "beside", false, "refused", refused)
				continue
			}
			r.move(c, e, i, x)
			reordered := 0
			if passes {
				reordered = r.orderFace(c, v, which)
			}
			followed := which == ports.Tail && r.follow(c, e)
			layoutdbg.Decision(ctx, "port_gave_way",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"edge", r.g.Level.Edges[e].ID, "end", endName(which), "from", x0, "to", x, "passes", passes, "reordered", reordered,
				"column_followed", followed, "found", true, "beside", beside, "refused", refused)
		}
	}
}

// follow moves the column of edge e, a one-hop exit that leaves a pinned
// node's side vertex alone (no side rail), over its in-port, which gave
// way in channel c, or Reach out when the port lands inside Reach, when
// the column keeps its row clear there (S8, Ports):
// the column aims over the in-port its first hop ends on, where that port
// lands. It reports whether the column moved.
func (r *router) follow(c, e int) bool {
	chain := r.g.Chains[e]
	a := r.attach[e][ports.Head]
	if len(chain) != 2 || a == nil || !r.pinned(chain[0]) || r.reversed(e) || r.railed(e, ports.Head) {
		return false
	}
	w := r.wires[e]
	vx := r.column(chain[0], a.side, w.stops[len(w.stops)-1])
	if vx == a.vx || !r.rowClear(e, ports.Head, vx) {
		return false
	}
	a.vx = vx
	r.port[e][ports.Head] = vx
	r.move(c, e, 0, vx)
	return true
}

// spot returns the spot that a port of edge e on node v (which: its head
// or its tail), at x0 in channel c, gives way to (S8, Ports): of the
// spots the in-lane gap apart, up to four times, right before left, that
// lie where on lets it give way to on its face (spans), are clear of
// other nodes' ports and side columns and of dummy columns and keep half
// the in-lane gap from v's other ends, the first that passes no other end
// of v, else the first, which passes one. ok is false when no spot is
// clear.
func (r *router) spot(c, e, v, which int, x0 float64, on func(v, which int, x float64) bool) (x float64, passes, ok bool) {
	for k := 1; k <= 4; k++ {
		for _, dir := range [2]float64{1, -1} {
			at := x0 + dir*float64(k)*r.o.InLaneGap
			if !on(v, which, at) || !r.clear(c, at, e, v, r.o.InLaneGap/2) {
				continue
			}
			if !r.passes(c, e, v, x0, at) {
				return at, false, true
			}
			if !ok {
				x, passes, ok = at, true, true
			}
		}
	}
	return x, passes, ok
}

// spans lists where a port of node v may give way to, in the order
// deconflict tries them (S8, Ports): over the middle nine tenths of its
// face's usable span (onSpan), a text face's corner cells included, where
// the node then grows for room (S8, Room); but on a text node at its cap,
// which cannot grow, first on the cells inside its corners (inside), and
// only then on its corner cells too, where the end is legal (C8.6).
func (r *router) spans(v int) []func(v, which int, x float64) bool {
	if r.capped(v) {
		return []func(v, which int, x float64) bool{r.inside, r.onSpan}
	}
	return []func(v, which int, x float64) bool{r.onSpan}
}

// straightAt reports whether the wire of edge e runs straight from its
// end which (its head or its tail) on its x to the next stop, through the
// end's channel (S8, Ports).
func (r *router) straightAt(e, which int) bool {
	st := r.wires[e].stops
	if which == ports.Tail {
		return math.Abs(st[len(st)-1]-st[len(st)-2]) <= noise
	}
	return math.Abs(st[1]-st[0]) <= noise
}

// besideSpot is the spot a port of edge e on node v (which: its head or
// its tail), stop i of its wire at x0 in channel c, gives way to where no
// step of spot is clear (S8, Ports): of the spots exactly InLaneGap
// beside another node's port or side column, or a dummy column, in
// channel c, within four steps of x0, nearest first, right before left,
// each once (two within float noise one spot), the first that lies
// where on lets it give way to on its face (spans), is clear as a step's
// spot must be, passes no other end of v, leaves its wire no jog shorter
// than Q2's floor (jogFloor) against the stop next to it, and leaves the
// channel's lane order releasing no more units from a cycle than it does
// now (clean); refused counts the spots
// only that last condition turned down. Between two such ends 2 ×
// InLaneGap apart the one clear spot lies exactly InLaneGap from both,
// where a step lands only from a whole number of steps away. ok is false
// when none is.
func (r *router) besideSpot(c, e, v, which, i int, x0 float64, on func(v, which int, x float64) bool) (x float64, refused int, ok bool) {
	var spots []float64
	for _, cl := range r.claims[c] {
		if cl.edge == e || cl.node == v {
			continue
		}
		for _, dir := range [2]float64{1, -1} {
			at := cl.x + dir*r.o.InLaneGap
			for math.Abs(at-cl.x) < r.o.InLaneGap {
				at = math.Nextafter(at, at+dir)
			}
			if d := math.Abs(at - x0); d > noise && d <= 4*r.o.InLaneGap+noise {
				spots = append(spots, at)
			}
		}
	}
	slices.SortStableFunc(spots, func(a, b float64) int {
		if da, db := math.Abs(a-x0), math.Abs(b-x0); math.Abs(da-db) > noise {
			return cmp.Compare(da, db)
		}
		return cmp.Compare(b, a) // right before left
	})
	// Two ends 2 × InLaneGap apart give the spot between them twice.
	spots = slices.CompactFunc(spots, func(a, b float64) bool { return math.Abs(a-b) <= noise })
	next := r.wires[e].stops[1]
	if which == ports.Tail {
		next = r.wires[e].stops[i-1]
	}
	for _, at := range spots {
		if !on(v, which, at) || !r.clear(c, at, e, v, r.o.InLaneGap/2) || r.passes(c, e, v, x0, at) {
			continue
		}
		if d := math.Abs(next - at); d > noise && d < r.jogFloor() {
			continue
		}
		if r.clean(swapMove{e: e, s: i, step: 1, run: 1, x: at}) {
			return at, refused, true
		}
		refused++
	}
	return 0, refused, false
}

// passes reports whether a port of edge e on node v that moves from x0 to
// x in channel c passes another end of v there, or lands on one (S8,
// Stops).
func (r *router) passes(c, e, v int, x0, x float64) bool {
	for _, cl := range r.claims[c] {
		if cl.edge != e && cl.node == v && (cl.x-x0)*(cl.x-x) <= 0 {
			return true
		}
	}
	return false
}

// orderFace gives the ports on node v's face in channel c (which: its
// out-face for heads, its in-face for tails) their positions in the order
// they held before any gave way (S8, Ports): the positions sorted, handed
// out in the order of the ports' slots after the bundles, ties by edge
// order. An end attached at a side holds no port, and an anchored port
// never moves. It returns how many ports took another position.
func (r *router) orderFace(c, v, which int) int {
	type end struct {
		edge, stop int
		x          float64
	}
	var ends []end
	for _, cl := range r.claims[c] {
		if cl.node == v && !r.fixedEnd(cl.edge, which) {
			ends = append(ends, end{cl.edge, cl.stop, cl.x})
		}
	}
	xs := make([]float64, len(ends))
	for k, en := range ends {
		xs[k] = en.x
	}
	slices.Sort(xs)
	slices.SortStableFunc(ends, func(a, b end) int {
		return cmp.Or(cmp.Compare(r.port[a.edge][which], r.port[b.edge][which]), cmp.Compare(a.edge, b.edge))
	})
	moved := 0
	for k, en := range ends {
		if en.x != xs[k] {
			r.move(c, en.edge, en.stop, xs[k])
			moved++
		}
	}
	return moved
}

// clear reports whether no other edge holds an x in channel c within
// InLaneGap of x at a port or side column of a node other than v or at a
// dummy column, or within rake at another end on v; the trunk of the
// pinned in-vertex e ends on holds nothing (trunkClaim).
func (r *router) clear(c int, x float64, e, v int, rake float64) bool {
	for _, cl := range r.claims[c] {
		if cl.edge == e {
			continue
		}
		gap := r.o.InLaneGap
		if cl.node == v {
			gap = rake
		}
		if math.Abs(cl.x-x) < gap && !r.trunkClaim(e, cl, x) {
			return false
		}
	}
	return true
}

// move sets stop i of edge e, a port holding channel c, to x.
func (r *router) move(c, e, i int, x float64) {
	r.wires[e].stops[i] = x
	for k := range r.claims[c] {
		if cl := &r.claims[c][k]; cl.edge == e && cl.stop == i {
			cl.x = x
		}
	}
}

// free reports whether stop i of edge e's wire w may move to x (S8,
// Stops): no other edge holds an x within InLaneGap of it in the stop's
// channels, the trunk of the pinned in-vertex e ends on aside
// (trunkClaim), and it keeps InLaneGap from every self-loop leg of its
// row, which no claim records.
func (r *router) free(w wire, i int, x float64, e int) bool {
	for _, c := range w.channels(i) {
		for _, cl := range r.claims[c] {
			if cl.edge != e && math.Abs(cl.x-x) < r.o.InLaneGap && !r.trunkClaim(e, cl, x) {
				return false
			}
		}
	}
	return !r.nearLoop(w.start+i, x)
}

// trunk reports whether x is the trunk of the pinned in-vertex edge e
// ends on, which edge f's in-port holds at fx (S8, Ports and Stops): f
// ends on that vertex too, and fx, x and e's in-port, the vertex's x, are
// one x within float noise. The wires converge on the vertex there, a
// shared-vertex bundle (C9.1), so what f holds there holds nothing
// against e: e's port or side column on that x does not give way from it,
// and e's stops may move onto it, so that e joins the trunk instead of
// running beside it within the track gap (C9.2) and stepping onto it
// (Q2).
func (r *router) trunk(e, f int, fx, x float64) bool {
	if f == e || !r.pinnedEnd(e, ports.Tail) || !r.pinnedEnd(f, ports.Tail) || r.end(f, ports.Tail) != r.end(e, ports.Tail) {
		return false
	}
	return math.Abs(fx-x) <= noise && math.Abs(r.port[e][ports.Tail]-x) <= noise
}

// trunkClaim reports whether claim cl is another wire's in-port on the
// pinned in-vertex edge e ends on, held at x, that vertex's trunk (trunk).
func (r *router) trunkClaim(e int, cl claim, x float64) bool {
	return cl.stop == len(r.g.Chains[cl.edge])-1 && r.trunk(e, cl.edge, cl.x, x)
}

// trunkHeld reports whether, in one of channels, a trunk claim that free
// and clear skip lies within InLaneGap of x: whether edge e's port or
// stop at x is free there only by the trunk exception (trunkClaim).
func (r *router) trunkHeld(channels []int, e int, x float64) bool {
	for _, c := range channels {
		for _, cl := range r.claims[c] {
			if cl.edge != e && math.Abs(cl.x-x) < r.o.InLaneGap && r.trunkClaim(e, cl, x) {
				return true
			}
		}
	}
	return false
}

// trunkJoined logs that edge e joined its trunk at x (S8, Ports and
// Stops): by its port or its side column staying on it, where it would
// have given way, by n of its stops moving onto it, where they would have
// been held off, or by its side rail moving out onto it, n the rail's
// ends, e the rail's end that converges there (joinTrunk).
func (r *router) trunkJoined(ctx context.Context, e int, by string, x float64, n int) {
	layoutdbg.Decision(ctx, "trunk_joined",
		"phase", "route", "module", "diago", "spec_ref", "S8",
		"edge", r.g.Level.Edges[e].ID, "by", by, "x", x, "stops", n)
}

// nearLoop reports whether x lies within InLaneGap of a self-loop leg in
// layer l's row: a leg of a node with faces, ports.LoopOut right of its
// right face, or the column a pinned node's loop rises along (S8).
func (r *router) nearLoop(l int, x float64) bool {
	for _, v := range r.g.Layers[l] {
		if r.g.Dummy(v) || r.pinned(v) {
			continue
		}
		for j := range r.loops[v] {
			leg := r.vertexX(v, ports.Right) + ports.LoopOut(r.o.Reach, r.o.InLaneGap, j, r.rooms[v], r.o.Text)
			if math.Abs(leg-x) < r.o.InLaneGap {
				return true
			}
		}
	}
	for _, lj := range r.loopAt {
		if r.g.Vertices[lj.node].Layer == l && math.Abs(lj.sx-x) < r.o.InLaneGap {
			return true
		}
	}
	return false
}

// span returns the usable span (S8, Shape ports) of the face of node v
// that a chain end takes: the out-face for its head, the in-face for its
// tail.
func (r *router) span(v, which int) ports.Span {
	in, out := r.faces(v)
	if which == ports.Head {
		return out
	}
	return in
}

// onSpan reports whether x lies over the middle nine tenths of the usable
// span of the face of node v that a chain end takes (span, Span.Inner):
// off the span a port would sit on a cylinder's cap or a hexagon's or
// parallelogram's angled side, where no stub along the flow axis leaves
// its side (C7). In the text profile the nine tenths may reach a corner
// cell of the box: a port gives way (spot) or snaps (endMoves) there, its
// node then growing there for room (S8, Room), but never slides there
// (slides, Span.Inside).
func (r *router) onSpan(v, which int, x float64) bool {
	lo, hi := r.span(v, which).Inner()
	off := x - r.x[v]
	return off >= lo && off <= hi
}

// inside reports whether x lies over the middle nine tenths of the usable
// span of node v's face that a chain end takes (onSpan) and, on a text
// face, on a cell inside the box's corners (Span.Inside).
func (r *router) inside(v, which int, x float64) bool {
	if !r.onSpan(v, which, x) {
		return false
	}
	lo, hi := r.span(v, which).Inside()
	off := x - r.x[v]
	return off >= lo && off <= hi
}

// capped reports whether node v is a text-profile node with faces at its
// cap (S1): too wide to grow by its room (ports.CornerRoom) at a corner
// of its faces.
func (r *router) capped(v int) bool {
	if !r.o.Text || r.g.Dummy(v) || r.g.IsGroupOrTerminal(v) {
		return false
	}
	n := r.node(v)
	return n.W+ports.CornerRoom(r.o.Dir) > n.Cap
}
