package route

import (
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// straighten closes the jogs a wire does not need (S8): a reversed edge
// whose end attaches at a pinned node's side vertex runs straight on that
// vertex's column, however wide its stops spread, when every other stop
// may move there, a dummy stop only where its row stays clear (dummyRoom);
// a wire whose stops spread no wider than Span runs straight on its
// in-port's x, or else on its out-port's, when every other stop may move
// there: a dummy stop when it is free to, a side column (shifts), a port
// that slides along its face (slides). In the text profile a one-hop wire
// wider than Span with an end anchored on a group's face (anchoredHop)
// runs straight on its in-port's x, or else on its out-port's, where its
// other end slides there however far: an anchored port within its
// anchor's slide, a port on a cell inside its box's corners, and failing
// both, onto its face's corner cell where its node may grow there
// (ontoCorner); and a wire with dummies runs straight on its run where its
// port slides there (portOffRun). Each runs straight through unify.
// Otherwise, walking up from the in-port, each dummy stop moves onto the
// stop below it when that is within Span and free (walkUp). Each wire
// that runs straight, and each walk that moves a stop, is logged.
func (r *router) straighten(ctx context.Context) {
	for e, chain := range r.g.Chains {
		if len(chain) < 2 {
			continue
		}
		w := r.wires[e]
		stops := w.stops
		lo, hi := slices.Min(stops), slices.Max(stops)
		if hi-lo <= r.o.Snap {
			continue
		}
		if column, ok := r.backColumn(e); ok && r.straightOn(ctx, e, w, column, "column", farColumn) {
			continue
		}
		if hi-lo <= r.o.Span && (r.straightOn(ctx, e, w, stops[len(stops)-1], "in_port", onFace) || r.straightOn(ctx, e, w, stops[0], "out_port", onFace)) {
			continue
		}
		if r.anchoredHop(e, w) && (r.straightOn(ctx, e, w, stops[len(stops)-1], "in_port", onFace) || r.straightOn(ctx, e, w, stops[0], "out_port", onFace) ||
			r.straightOn(ctx, e, w, stops[len(stops)-1], "in_port", ontoCorner) || r.straightOn(ctx, e, w, stops[0], "out_port", ontoCorner)) {
			continue
		}
		if run, ok := r.portOffRun(e, w); ok && r.straightOn(ctx, e, w, run, "run", ontoCorner) {
			continue
		}
		if walked, joined := r.walkUp(ctx, e, w); walked > 0 {
			layoutdbg.Decision(ctx, "stops_walked",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"edge", r.g.Level.Edges[e].ID, "stops", walked)
			if joined > 0 {
				r.trunkJoined(ctx, e, "stops", w.stops[len(w.stops)-1], joined)
			}
		}
	}
}

// reach is where the stops of a wire that runs straight on an x may move
// to get there (straighten, S8 Stops); how far they may lie from it is the
// caller's: within Span, or however far for a back edge's column, a run and
// a one-hop wire at a group's port.
type reach int

const (
	onFace     reach = iota // a port slides on a cell inside its box's corners, an anchored one within its anchor's slide
	farColumn               // a back edge's pinned column: a dummy stop only where its row stays clear (dummyRoom)
	ontoCorner              // text: as onFace, or a port onto its face's corner cell where its node may grow there (grows): onto its run, or onto the other end's x of a one-hop wire at a group's port
)

// anchoredHop reports, in the text profile, whether edge e's wire w is one
// hop whose stops spread wider than Span with an end anchored on a group's
// face (S9) and no end attached at a side: a wire whose other end may
// slide however far to run it straight (S8, Stops), an anchored port
// within its anchor's slide.
func (r *router) anchoredHop(e int, w wire) bool {
	stops := w.stops
	if !r.o.Text || len(stops) != 2 || math.Abs(stops[1]-stops[0]) <= r.o.Span {
		return false
	}
	if r.attach[e][ports.Head] != nil || r.attach[e][ports.Tail] != nil {
		return false
	}
	return r.ranks[e][ports.Head].Anchored || r.ranks[e][ports.Tail].Anchored
}

// portOffRun reports, in the text profile, the x of edge e's wire w when
// every stop of it lies on that x, within Snap, but one end's port, which
// lies farther than Span from it and holds no side attachment: a wire
// with dummies whose run placement left beside its port (S8, Stops; S7,
// Face links). The head is tried before the tail.
func (r *router) portOffRun(e int, w wire) (float64, bool) {
	stops := w.stops
	last := len(stops) - 1
	if !r.o.Text || last < 2 {
		return 0, false
	}
	for _, k := range [2][3]int{{0, 1, last}, {last, 0, last - 1}} {
		port, lo, hi := k[0], k[1], k[2]
		which := ports.Head
		if port == last {
			which = ports.Tail
		}
		if r.attach[e][which] != nil {
			continue
		}
		run := stops[lo]
		on := true
		for j := lo; j <= hi; j++ {
			if math.Abs(stops[j]-run) > r.o.Snap {
				on = false
				break
			}
		}
		if on && math.Abs(stops[port]-run) > r.o.Span {
			return run, true
		}
	}
	return 0, false
}

// straightOn runs edge e's wire w straight on target, which on names (a
// back edge's pinned column, its in-port's x, its out-port's or its run's),
// when unify can, how far its stops may lie from it (reach); it logs how
// each end got there, and reports whether it did.
func (r *router) straightOn(ctx context.Context, e int, w wire, target float64, on string, how reach) bool {
	var was []float64
	if layoutdbg.Armed(ctx) {
		was = slices.Clone(w.stops)
	}
	ends, ok := r.unify(e, w, target, how)
	if ok {
		layoutdbg.Decision(ctx, "wire_straightened",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"edge", r.g.Level.Edges[e].ID, "on", on, "x", target, "head", ends[ports.Head], "tail", ends[ports.Tail])
		if was != nil {
			n := 0
			for i, x := range was {
				if math.Abs(x-target) > r.o.Snap && r.trunkHeld(w.channels(i), e, target) {
					n++
				}
			}
			if n > 0 {
				r.trunkJoined(ctx, e, "stops", target, n)
			}
		}
	}
	return ok
}

// unify runs edge e's wire w straight on target when every stop may move
// there (straighten), and reports whether it did and how each end got
// there: slid (a port along its face), shifted (a side column), snapped (a
// port within Snap) or stayed (on target already). Each end moves as
// endMoves allows, onto its face's corner cell too where how allows it
// (ontoCorner), and each dummy stop farther than Snap from target when it
// is free to; for a back edge's column (farColumn), where target may lie
// beyond Span, a dummy stop only where its row stays clear at target too
// (dummyRoom).
func (r *router) unify(e int, w wire, target float64, how reach) ([2]string, bool) {
	stops, last := w.stops, len(w.stops)-1
	var moved [2]bool
	var ends [2]string
	for which, i := range [2]int{0, last} {
		moves, ok := r.endMoves(e, w, which, i, target, how == ontoCorner)
		if !ok {
			return ends, false
		}
		moved[which] = moves
		switch {
		case moves && r.attach[e][which] != nil:
			ends[which] = "shifted"
		case moves:
			ends[which] = "slid"
		case stops[i] != target:
			ends[which] = "snapped"
		default:
			ends[which] = "stayed"
		}
	}
	chain := r.g.Chains[e]
	for i := 1; i < last; i++ {
		if math.Abs(stops[i]-target) > r.o.Snap && !r.free(w, i, target, e) {
			return ends, false
		}
		if how == farColumn && !r.dummyRoom(chain[i], target) {
			return ends, false
		}
	}
	for which, i := range [2]int{0, last} {
		if moved[which] && r.attach[e][which] == nil {
			r.move(w.channels(i)[0], e, i, target)
		} else if a := r.attach[e][which]; a != nil {
			a.vx = target
		}
	}
	for i := range stops {
		stops[i] = target
		r.hold(e, i, target)
	}
	return ends, true
}

// endMoves reports whether end stop i of edge e's wire w (which, its head
// or its tail) may run on target (unify), and whether it moves to get
// there rather than snap: a side column moves only where it shifts,
// however close the x, never inward of Reach nor into its row's
// clearance; a port farther than Snap from target moves only where it
// slides along its face, onto its face's corner cell too where corner
// (slidesOnto); and a port within Snap snaps where target lies over the
// middle nine tenths of its face's usable span (onSpan), an anchored one
// only when it lies on target already.
func (r *router) endMoves(e int, w wire, which, i int, target float64, corner bool) (moves, ok bool) {
	stops := w.stops
	switch {
	case r.attach[e][which] != nil:
		if stops[i] == target {
			return false, true
		}
		return true, r.shifts(w, e, i, which, target)
	case math.Abs(stops[i]-target) > r.o.Snap:
		return true, r.slidesOnto(w, e, i, which, target, corner)
	case !r.onSpan(r.end(e, which), which, target):
		return false, false
	case r.ranks[e][which].Anchored && stops[i] != target:
		return false, false
	}
	return false, true
}

// walkUp walks edge e's wire w up from its in-port (straighten): each
// dummy stop moves onto the stop below it when that lies more than Snap
// and no more than Span away and the stop is free to move there. It
// returns how many stops moved and, when ctx is armed, how many of them
// joined the trunk of e's pinned in-vertex (trunkHeld).
func (r *router) walkUp(ctx context.Context, e int, w wire) (walked, joined int) {
	stops := w.stops
	for i := len(stops) - 2; i >= 1; i-- {
		next := stops[i+1]
		d := math.Abs(stops[i] - next)
		if d <= r.o.Snap || d > r.o.Span || !r.free(w, i, next, e) {
			continue
		}
		if layoutdbg.Armed(ctx) && r.trunkHeld(w.channels(i), e, next) {
			joined++
		}
		stops[i] = next
		r.hold(e, i, next)
		walked++
	}
	return walked, joined
}

// backColumn is the column reversed edge e runs along beside the pinned
// node whose side vertex one of its ends attaches at (S8, Stops), if any.
func (r *router) backColumn(e int) (float64, bool) {
	if !r.reversed(e) {
		return 0, false
	}
	for which, a := range r.attach[e] {
		if a != nil && r.pinned(r.end(e, which)) {
			return a.vx, true
		}
	}
	return 0, false
}

// dummyRoom reports whether dummy d's column may move to x beyond Span
// (S8, Stops): at x it keeps the node clearance from every node box of its
// row and InLaneGap from every other dummy of the row (blocked), a pinned
// node's loop column and the loop legs of a node with faces included, and
// InLaneGap from the side columns and stubs of the row's nodes (crowded).
// What lies between its column and x does not matter.
func (r *router) dummyRoom(d int, x float64) bool {
	return !r.blocked(d, x, x, 0) && !r.crowded(d, x, x)
}

// shifts reports whether end stop i of edge e's wire w (which, its head
// or its tail) is a side column that may move to x (S8, Stops): where it
// stays Reach outside its side, keeps its row clear and is free to move,
// and not on a side rail, whose ends share their column.
func (r *router) shifts(w wire, e, i, which int, x float64) bool {
	a := r.attach[e][which]
	if a == nil || r.railed(e, which) {
		return false
	}
	vertex := r.vertexX(r.end(e, which), a.side)
	return sign(a.side)*(x-vertex) >= r.o.Reach && r.rowClear(e, which, x) && r.free(w, i, x, e)
}

// slides reports whether end stop i of edge e's wire w (which, its head or
// its tail) is a port that may slide along its face to x (S8, Stops): x
// lies over the middle nine tenths of the face's usable span, in the text
// profile on a cell inside the box's corners (Span.Inside); the port
// passes no other end of its node and keeps InLaneGap / 2 from each; and
// no other node's port or side column, nor a dummy column, holds an x
// within InLaneGap of it in its channel. A pinned node's vertex and a
// terminal's port (where the parent level anchors the wire, S9) never
// slide, nor does a side column, nor an anchored port but within its
// anchor's slide (anchorSlides).
func (r *router) slides(w wire, e, i, which int, x float64) bool {
	return r.slidesOnto(w, e, i, which, x, false)
}

// slidesOnto is slides, and where corner holds, in the text profile, onto
// its face's corner cell too, however wide the face, the middle nine
// tenths no bound to it, where the node may grow there for room where it
// stands (grows; S8, Stops and Room): a port onto its wire's run, or onto
// the other end's x of a one-hop wire at a group's port (anchoredHop).
// Neither bounds how far the port slides: the caller does.
func (r *router) slidesOnto(w wire, e, i, which int, x float64, corner bool) bool {
	v := r.end(e, which)
	if a := r.g.Level.End(e, which, r.g.Reversed); a.On && a.Slide != [2]float64{} {
		return r.anchorSlides(w, e, i, v, a, x)
	}
	if r.fixedEnd(e, which) || r.g.IsTerminal(v) {
		return false
	}
	lo, hi := r.span(v, which).Inside()
	if off := x - r.x[v]; corner && (off < lo || off > hi) {
		// a corner cell, where the node then grows for room (S8, Room)
		sp := r.span(v, which)
		if off < sp.Lo || off > sp.Hi || !r.grows(v, off > hi) {
			return false
		}
		lo, hi = sp.Lo, sp.Hi
	}
	if off := x - r.x[v]; off < lo || off > hi {
		return false
	}
	c := w.channels(i)[0]
	return !r.passes(c, e, v, w.stops[i], x) && r.clear(c, x, e, v, r.o.InLaneGap/2)
}

// grows reports whether node v, in the text profile, may grow for a corner
// end at its high end (hi) or its low end where it stands (S8, Room): by
// its room there (ports.CornerRoom), where it takes no side attachment
// and no self-loop on that side, sends no congruence's fan-out (S12, Rule
// C), and every other node of its row keeps the node gap from the grown
// box, and every dummy, terminal and side column of the row the node
// clearance.
func (r *router) grows(v int, hi bool) bool {
	side := ports.Left
	if hi {
		side = ports.Right
	}
	if !r.usable(v, side) || r.fanSource(v) {
		return false
	}
	lo, up := r.x[v]-r.node(v).W/2, r.x[v]+r.node(v).W/2
	if room := ports.CornerRoom(r.o.Dir); hi {
		up += room
	} else {
		lo -= room
	}
	c := r.o.Clearance
	near := func(x float64) bool { return x > lo-c+noise && x < up+c-noise }
	layer := r.g.Vertices[v].Layer
	for _, u := range r.g.Layers[layer] {
		switch {
		case u == v:
		case r.g.Dummy(u) || r.g.IsTerminal(u):
			if near(r.x[u]) {
				return false
			}
		default:
			w := r.node(u).W / 2
			if r.x[u]-w < up+r.o.Gap-noise && r.x[u]+w > lo-r.o.Gap+noise {
				return false
			}
		}
	}
	for e, ends := range r.attach {
		for which, a := range ends {
			if a == nil {
				continue
			}
			if u := r.end(e, which); u != v && r.g.Vertices[u].Layer == layer && near(a.vx) {
				return false
			}
		}
	}
	return true
}

// fanSource reports whether node v sends a congruence's fan-out (S12,
// Rule C).
func (r *router) fanSource(v int) bool {
	for _, fan := range r.o.Fans {
		for _, e := range fan {
			if r.g.Level.Edges[e].From == v {
				return true
			}
		}
	}
	return false
}

// anchorSlides reports whether end stop i of edge e's wire w, anchored at
// a on group v's face (S9), may slide to x along with its wire inside the
// group (S8, Stops): x lies within the anchor's slide, the port passes no
// other end of v, and no other edge holds an x within InLaneGap of it in
// its channel, another end of v included.
func (r *router) anchorSlides(w wire, e, i, v int, a lgraph.Anchor, x float64) bool {
	off := x - (r.x[v] + a.At)
	if off < a.Slide[0]-noise || off > a.Slide[1]+noise {
		return false
	}
	c := w.channels(i)[0]
	return !r.passes(c, e, v, w.stops[i], x) && r.clear(c, x, e, v, r.o.InLaneGap)
}

// slideEnds closes a jog within Span next to a side attachment by sliding
// its column onto the adjacent stop, when that stays at least Reach
// outside the side, keeps the row clear and is free to move there (S8): a
// column's distance from its side is a floor, not a position. A side
// rail's column never slides: its ends share it. When the column may not
// slide, the run of dummy stops next to it, on one x, moves onto the
// column instead, when each is free to and the stop past the run lies
// more than Span from the column. Each column that slides and each run
// that moves is logged.
func (r *router) slideEnds(ctx context.Context) {
	g := r.g
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		w := r.wires[e]
		stops := w.stops
		last := len(stops) - 1
		for _, end := range [2][3]int{{0, 1, ports.Head}, {last, last - 1, ports.Tail}} {
			i, j, which := end[0], end[1], end[2]
			a := r.attach[e][which]
			if a == nil {
				continue
			}
			target := stops[j]
			d := math.Abs(target - stops[i])
			if d <= r.o.Snap || d > r.o.Span {
				continue
			}
			if r.shifts(w, e, i, which, target) {
				if layoutdbg.Armed(ctx) && r.trunkHeld(w.channels(i), e, target) {
					r.trunkJoined(ctx, e, "stops", target, 1)
				}
				from := stops[i]
				stops[i] = target
				r.hold(e, i, target)
				a.vx = target
				r.port[e][which] = target
				layoutdbg.Decision(ctx, "column_slid",
					"phase", "route", "module", "diago", "spec_ref", "S8",
					"edge", g.Level.Edges[e].ID, "end", endName(which), "from", from, "to", target)
				continue
			}
			from := stops[j]
			switch n, room, off := r.pullRun(w, e, i, j); {
			case n > 0 && off:
				layoutdbg.Decision(ctx, "run_moved_off",
					"phase", "route", "module", "diago", "spec_ref", "S8",
					"edge", g.Level.Edges[e].ID, "end", endName(which), "stops", n, "from", from, "to", stops[j], "column", stops[i])
			case n > 0:
				gave := ""
				if room >= 0 {
					gave = g.Level.Edges[room].ID
				}
				layoutdbg.Decision(ctx, "run_pulled",
					"phase", "route", "module", "diago", "spec_ref", "S8",
					"edge", g.Level.Edges[e].ID, "end", endName(which), "stops", n, "from", from, "to", stops[i], "gave_way", gave)
				if layoutdbg.Armed(ctx) {
					joined := 0
					for m, k := j, 0; k < n; m, k = m+j-i, k+1 {
						if r.trunkHeld(w.channels(m), e, stops[i]) {
							joined++
						}
					}
					if joined > 0 {
						r.trunkJoined(ctx, e, "stops", stops[i], joined)
					}
				}
			}
		}
	}
}

// pullRun moves the run of dummy stops of edge e's wire w that starts at
// stop j, next to end stop i, and holds one x onto stop i's x, when the
// stop past the run lies more than Span from it and each stop of the run
// is free to move there, or is once the one wire that holds it off gives
// way (giveRoom) (S8, Stops). A run held off where no wire gives way moves
// off the column instead, where it may (moveOff). It returns how many
// stops moved, the edge that gave way (-1 for none), and whether the run
// moved off.
func (r *router) pullRun(w wire, e, i, j int) (moved, room int, off bool) {
	stops, last := w.stops, len(w.stops)-1
	step := 1
	if j < i {
		step = -1
	}
	k := j
	for k > 0 && k < last && stops[k] == stops[j] {
		k += step
	}
	x := stops[i]
	if k == j || math.Abs(stops[k]-x) <= r.o.Span {
		return 0, -1, false
	}
	room = -1
	for m := j; m != k; m += step {
		if !r.free(w, m, x, e) {
			var ok bool
			if room, ok = r.giveRoom(w, e, j, k, step, x); !ok {
				if r.moveOff(w, e, j, k, step, x) {
					return (k - j) * step, -1, true
				}
				return 0, -1, false
			}
			break
		}
	}
	for m := j; m != k; m += step {
		stops[m] = x
		r.hold(e, m, x)
	}
	return (k - j) * step, room, false
}

// jogFloor is Q2's floor in the router's units: an interior segment
// shorter than it is a micro-jog. It is the node clearance, as for S9's
// flat Z: 12 px on screen, and in the text profile a whole number of
// cells (two across the flow under DOWN and UP, one row under RIGHT and
// LEFT) the art draws 16 px long.
func (r *router) jogFloor() float64 { return r.o.Clearance }

// moveOff moves the run of dummy stops j up to k (k excluded, in direction
// step) of edge e's wire w off the side column x it meets, away from it,
// where the run is held off the column and no wire gives way (pullRun;
// S8, Stops) and its jog is shorter than Q2's floor (jogFloor): onto the x
// that floor off the column, or onto the stop past the run where that lies
// beyond the column on the run's side less than the floor past that x, so
// that the jog there is none or at least the floor, when each stop of the
// run may move there (free) and keeps its row clear there as a back
// edge's dummy on its column does (dummyRoom). It reports whether the run
// moved; nothing moves where one may not, where another edge holds an x
// between the run and that x in the run's channels (sweeps), since the
// run would cross its wire and a crossing (Q1) outweighs a micro-jog, nor
// where the stop past the run lies within the floor of the column on the
// run's side.
func (r *router) moveOff(w wire, e, j, k, step int, x float64) bool {
	stops, floor := w.stops, r.jogFloor()
	off := stops[j] - x
	if math.Abs(off) >= floor-noise {
		return false
	}
	to := x + math.Copysign(floor, off)
	if past := stops[k]; (past-x)*off > 0 && math.Abs(past-to) < floor {
		if math.Abs(past-x) < floor {
			return false
		}
		to = past
	}
	chain := r.g.Chains[e]
	for m := j; m != k; m += step {
		if !r.free(w, m, to, e) || !r.dummyRoom(chain[m], to) || r.sweeps(w, m, e, to) {
			return false
		}
	}
	for m := j; m != k; m += step {
		stops[m] = to
		r.hold(e, m, to)
	}
	return true
}

// sweeps reports whether another edge holds an x strictly between stop i
// of edge e's wire w and x in the stop's channels: moving there, the stop
// would cross that edge's wire (moveOff; S8, Stops).
func (r *router) sweeps(w wire, i, e int, x float64) bool {
	lo, hi := min(w.stops[i], x), max(w.stops[i], x)
	for _, c := range w.channels(i) {
		for _, cl := range r.claims[c] {
			if cl.edge != e && cl.x > lo && cl.x < hi {
				return true
			}
		}
	}
	return false
}

// giveRoom makes room on x, a side column, for the held run of dummy stops
// j up to k (k excluded, in direction step) of edge e's wire w (pullRun;
// S8, Stops): where no self-loop leg holds the run off x and only one
// other edge's stops do, all on one x within InLaneGap of it but not on
// it, every stop of that edge's wire on that x in the run's channels
// moves to InLaneGap from x, on its side of x, each as it may: a dummy
// stop where it is free to (free), a port where it slides (slides), a
// side column where it shifts (shifts). No other stop of that wire may lie
// on that x beside them, so that the wire gains no jog, nor on another x
// beside them that would leave a jog shorter than Q2's floor (jogFloor)
// against the stop moved. It returns the edge that gave way, and false,
// moving nothing, where none may.
func (r *router) giveRoom(w wire, e, j, k, step int, x float64) (int, bool) {
	var channels []int
	for m := j; m != k; m += step {
		if r.nearLoop(w.start+m, x) {
			return -1, false
		}
		for _, c := range w.channels(m) {
			if !slices.Contains(channels, c) {
				channels = append(channels, c)
			}
		}
	}
	f, at := -1, 0.0
	for _, c := range channels {
		for _, cl := range r.claims[c] {
			if cl.edge == e || math.Abs(cl.x-x) >= r.o.InLaneGap {
				continue
			}
			if f >= 0 && (cl.edge != f || cl.x != at) {
				return -1, false
			}
			f, at = cl.edge, cl.x
		}
	}
	if f < 0 || at == x {
		return -1, false
	}
	to := x + math.Copysign(r.o.InLaneGap, at-x)
	wf := r.wires[f]
	last := len(wf.stops) - 1
	end := func(q int) (which int, ok bool) {
		switch q {
		case 0:
			return ports.Head, true
		case last:
			return ports.Tail, true
		}
		return 0, false
	}
	var moving []int
	for q, sx := range wf.stops {
		if sx == at && slices.ContainsFunc(wf.channels(q), func(c int) bool { return slices.Contains(channels, c) }) {
			moving = append(moving, q)
		}
	}
	for _, q := range moving {
		for _, n := range [2]int{q - 1, q + 1} {
			if n < 0 || n > last || slices.Contains(moving, n) {
				continue
			}
			if d := math.Abs(wf.stops[n] - to); wf.stops[n] == at || (d > noise && d < r.jogFloor()) {
				return -1, false
			}
		}
		var ok bool
		switch which, isEnd := end(q); {
		case !isEnd:
			ok = r.free(wf, q, to, f)
		case r.attach[f][which] != nil:
			ok = r.shifts(wf, f, q, which, to)
		default:
			ok = r.slides(wf, f, q, which, to)
		}
		if !ok {
			return -1, false
		}
	}
	for _, q := range moving {
		wf.stops[q] = to
		r.hold(f, q, to)
		if which, isEnd := end(q); isEnd {
			if a := r.attach[f][which]; a != nil {
				a.vx = to
				r.port[f][which] = to
			}
		}
	}
	return f, true
}
