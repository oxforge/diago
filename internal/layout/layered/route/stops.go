package route

import (
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/ports"
)

// wire is an edge's x stops, one per layer from its chain's head: the
// out-port, the dummy columns, the in-port.
type wire struct {
	start int // the layer of the chain's head
	stops []float64
}

// claim is an x that a wire's vertical holds in a channel: a port's, on
// its node, or a dummy column's (node -1).
type claim struct {
	x          float64
	edge, stop int
	node       int
}

// channels returns the channels stop i of w runs through: the one above
// it and the one below it, where they exist.
func (w wire) channels(i int) []int {
	var out []int
	if i > 0 {
		out = append(out, w.start+i-1)
	}
	if i < len(w.stops)-1 {
		out = append(out, w.start+i)
	}
	return out
}

// pinnedEnd reports whether edge e's end is a vertex of a pinned node that
// is not a side attachment, the in-vertex or the bottom, or a chain tail
// merged with others into one port of a text face (S8, Merged ends): an
// end that never moves, where the wires that share it converge.
func (r *router) pinnedEnd(e, which int) bool {
	return (r.pinned(r.end(e, which)) || r.ranks[e][which].Merged) && r.attach[e][which] == nil
}

// fixedEnd reports whether edge e's end keeps its x (S8): a pinned node's
// vertex, which never moves, a side column, which keeps Reach outside its
// side, or an anchored port on a group's face, which meets its terminal
// inside the group (S9). The stops snap toward such an end (buildWires):
// the stop within Snap that meets it moves onto it where that stop may
// (yields), and where it may not, or where two such ends meet (meetEnds),
// the end moves only where it may itself, or the jog stays. The end never
// gives way as a port (deconflict), slides along its face (slides) or
// attaches at a side face (attachRect).
func (r *router) fixedEnd(e, which int) bool {
	return r.pinnedEnd(e, which) || r.attach[e][which] != nil || r.ranks[e][which].Anchored
}

// noise is the router's float-noise tolerance, no distance. Two stops
// within a millionth of a unit are one x, whatever holds them, since two
// anchored ports on one column compute that x along different sums (S9);
// a jog that small takes no lane; and a vertex within it of the node
// clearance keeps the row clear for a column moving out over its port (S8,
// Side attachments).
const noise = 1e-6

// anchoredIn reports whether stops lo..hi of edge e's wire hold an end
// anchored on a group's face (S9), which never gives way.
func (r *router) anchoredIn(e, lo, hi, last int) bool {
	return (lo == 0 && r.ranks[e][ports.Head].Anchored) || (hi == last && r.ranks[e][ports.Tail].Anchored)
}

// anchoredJog reports, for the jog between the run of stops lo..i and the
// run i+1..hi of edge e's wire, whether each run holds an end anchored on
// a group's face (upper, lower), and whether the jog stays (S8, Stops;
// S9): beyond float noise, one run holds an anchored end and the other may
// not move onto it (yields).
func (r *router) anchoredJog(e int, stops []float64, lo, i, hi int) (upper, lower, stays bool) {
	last := len(stops) - 1
	a, b := stops[i], stops[i+1]
	upper, lower = r.anchoredIn(e, lo, i, last), r.anchoredIn(e, i+1, hi, last)
	stays = math.Abs(a-b) > noise && ((upper && !r.yields(e, stops, i+1, hi, a)) || (lower && !r.yields(e, stops, lo, i, b)))
	return upper, lower, stays
}

// buildWires lays every edge's stops and snaps consecutive stops within
// Snap onto one x, toward a fixed end (S8, Stops): the head's x runs
// forward, stop by stop, and a fixed tail's x back onto the stop before
// it. Where a one-hop edge's two fixed ends meet, the one that may move
// onto the other does so (yields), and when both may, the one without
// the arrowhead: a forward edge's head, a reversed edge's tail. A port
// moves only over the middle nine tenths of its face's usable span: where
// it may not, the stop it meets moves onto it instead, where that may.
// When neither may, the jog stays, beyond float noise: no snap moves a
// pinned node's vertex, an anchored port (S9) or a column on a side rail,
// nor a side column inward or out where its row is not clear.
func (r *router) buildWires() {
	g := r.g
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		stops := []float64{r.port[e][ports.Head]}
		for _, d := range chain[1 : len(chain)-1] {
			stops = append(stops, r.x[d])
		}
		stops = append(stops, r.port[e][ports.Tail])
		headFixed, tailFixed := r.fixedEnd(e, ports.Head), r.fixedEnd(e, ports.Tail)
		last := len(stops) - 1
		for i := 0; i < last; i++ {
			if math.Abs(stops[i]-stops[i+1]) > r.o.Snap {
				continue
			}
			tailWins := i+1 == last && tailFixed
			if tailWins && i == 0 && headFixed {
				var meets bool
				if tailWins, meets = r.meetEnds(e, stops); !meets {
					continue
				}
			} else if moves, stays := r.snapMover(e, stops, i, tailWins); stays {
				continue
			} else {
				tailWins = moves == i
			}
			if tailWins {
				stops[i] = stops[i+1]
			} else {
				stops[i+1] = stops[i]
			}
		}
		r.wires[e] = wire{start: g.Vertices[chain[0]].Layer, stops: stops}
		for i := range stops {
			r.claimStop(e, i)
		}
	}
}

// snapMover is the stop of edge e's wire that moves where stops i and
// i+1, within Snap and not both fixed ends, become one x (buildWires):
// stop i when the tail wins, else stop i+1, unless it is a port that may
// not move there (yields: off its face's middle nine tenths), when the
// other moves instead where it may; stays is true where neither may,
// beyond float noise, and the jog stays.
func (r *router) snapMover(e int, stops []float64, i int, tailWins bool) (moves int, stays bool) {
	moves, other := i+1, i
	if tailWins {
		moves, other = i, i+1
	}
	switch {
	case r.yields(e, stops, moves, moves, stops[other]):
		return moves, false
	case r.yields(e, stops, other, other, stops[moves]):
		return other, false
	}
	return moves, math.Abs(stops[i]-stops[i+1]) > noise
}

// meetEnds decides which of the two fixed ends of one-hop edge e, whose
// stops lie within Snap, moves onto the other (buildWires): tailWins when
// the head moves; meets is false where the jog stays. The one that may
// move does so (yields); when both may, the one without the arrowhead; when
// neither may, the jog stays, unless the two lie within float noise, one
// x, where the anchored end, else the arrowhead rule, keeps its x.
func (r *router) meetEnds(e int, stops []float64) (tailWins, meets bool) {
	headYields, tailYields := r.yields(e, stops, 0, 0, stops[1]), r.yields(e, stops, 1, 1, stops[0])
	switch {
	case headYields != tailYields:
		return headYields, true
	case headYields:
		return !r.reversed(e), true
	case math.Abs(stops[0]-stops[1]) > noise:
		return false, false
	}
	anchored := r.ranks[e]
	return anchored[ports.Tail].Anchored || (!anchored[ports.Head].Anchored && !r.reversed(e)), true
}

// claimStop records the x stop i of edge e's wire holds in its channels as
// the wire is laid (buildWires): a port's, on its node, or a dummy
// column's (node -1).
func (r *router) claimStop(e, i int) {
	w := r.wires[e]
	node := -1
	switch i {
	case 0:
		node = r.end(e, ports.Head)
	case len(w.stops) - 1:
		node = r.end(e, ports.Tail)
	}
	for _, c := range w.channels(i) {
		r.claims[c] = append(r.claims[c], claim{x: w.stops[i], edge: e, stop: i, node: node})
	}
}

// hold records that stop i of edge e's wire, moved, holds x in its
// channels: a stop that moves holds only its new x, so the claim it made
// as the wire was laid (claimStop) is updated in place and the x it left
// holds nothing for the stops that move after it (S8).
func (r *router) hold(e, i int, x float64) {
	for _, c := range r.wires[e].channels(i) {
		if k := slices.IndexFunc(r.claims[c], func(cl claim) bool { return cl.edge == e && cl.stop == i }); k >= 0 {
			r.claims[c][k].x = x
		}
	}
}
