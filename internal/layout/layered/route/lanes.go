package route

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// jog is a wire's horizontal run in one channel, from the column it
// enters on to the column it leaves on.
type jog struct {
	edge     int
	from, to float64
	toRail   int // the pinned node whose in-vertex this last jog ends on, else -1
	fromRail int // the pinned node whose bottom vertex this first jog starts on, else -1
	head     int // the chain head this first jog leaves, else -1
}

// loopJog is a self-loop on a pinned node (S8): it leaves side vertex
// side, or the out-vertex (ports.Bottom), runs down into lane below of the
// channel below its node and across to column sx; it rises along sx into
// lane of the channel above its node and runs across it to the in-vertex.
type loopJog struct {
	edge, node  int
	side        ports.Vertex
	sx          float64
	lane, below int
}

// unit is what one lane holds: a jog, the jogs of one rail (several wires
// into one in-vertex, or out of one bottom vertex, drawn as one run), or a
// self-loop's run. Its verticals are listed wire by wire: a rail's shared
// column once for each of its wires.
type unit struct {
	members []int // jogs, by index
	loop    int   // the loopJog's index, or -1
	low     bool  // the loop's run below its node, from its out-vertex
	lo, hi  float64
	runs    [][2]float64 // each wire's run in the lane, from its lower x to its higher
	entries []float64    // columns of the verticals that reach the lane from above
	exits   []float64    // columns of the verticals that leave the lane downward
	diverge int          // a lone first jog's chain head, for the diverging exemption; else -1
	dir     float64
	lane    int
	key     int // the lowest edge among its members, for a deterministic order
}

// laneEntry is a unit's span in the lane it takes.
type laneEntry struct {
	lo, hi  float64
	diverge int
	dir     float64
}

// laneMap is each jog's lane, keyed by edge and channel.
type laneMap map[[2]int]int

// packLanes gives every jog a lane in its channel (S8). A pair of jogs
// that only one order draws without a crossing gets that order as a
// must-be-above constraint. The units are sorted topologically, a cycle
// releasing the unit with the fewest remaining constraints (an unavoidable
// crossing), of two units that both orders draw with verticals side by
// side the one whose order keeps them farther apart first where nothing
// else orders them, and each takes the shallowest lane below its
// constraints where no other unit comes within InLaneGap.
func (r *router) packLanes(ctx context.Context) {
	g := r.g
	channels := r.channelJogs()
	loopsIn, lowsIn := r.loopRuns()
	r.lanes = laneMap{}
	r.nLanes = make([]int, len(channels))
	for c, jogs := range channels {
		// channels has len(Layers)-1 entries and loopsIn has len(Layers), so
		// loopsIn[c+1] exists.
		r.nLanes[c] = r.pack(ctx, c, jogs, loopsIn[c+1], lowsIn[c])
	}
	if last := len(g.Layers) - 1; last >= 0 {
		r.pack(ctx, -1, nil, loopsIn[0], nil)     // above layer 0, where nothing else runs
		r.pack(ctx, last, nil, nil, lowsIn[last]) // below the last layer, likewise
	}
}

// channelJogs returns the jogs of every channel between two layers, from
// the wires' stops as they stand, in edge order: each jog's columns, and
// whether it ends on a pinned in-vertex or starts on a pinned bottom
// vertex, where a rail forms (units).
func (r *router) channelJogs() [][]jog {
	channels := make([][]jog, max(0, len(r.g.Layers)-1))
	for e, w := range r.wires {
		if len(w.stops) < 2 {
			continue
		}
		for i := 0; i+1 < len(w.stops); i++ {
			// settle leaves stops equal, more than Snap apart, or, against an
			// end that may not move (S8, Stops), apart by less: every jog but
			// float noise takes a lane
			if math.Abs(w.stops[i+1]-w.stops[i]) <= noise {
				continue
			}
			channels[w.start+i] = append(channels[w.start+i], r.jogAt(e, i))
		}
	}
	return channels
}

// jogAt is the jog of edge e's wire from its stop i to stop i + 1, its
// columns as the stops stand, and the pinned in-vertex it ends on or the
// pinned bottom vertex it starts on, where a rail forms (units).
func (r *router) jogAt(e, i int) jog {
	w := r.wires[e]
	j := jog{edge: e, from: w.stops[i], to: w.stops[i+1], toRail: -1, fromRail: -1, head: -1}
	if i == len(w.stops)-2 {
		tail := r.end(e, ports.Tail)
		if r.pinned(tail) && r.attach[e][ports.Tail] == nil && math.Abs(j.to-r.x[tail]) <= r.o.Snap {
			j.toRail = tail
		}
	}
	if i == 0 {
		head := r.end(e, ports.Head)
		j.head = head
		if r.pinned(head) && r.attach[e][ports.Head] == nil && math.Abs(j.from-r.x[head]) <= r.o.Snap {
			j.fromRail = head
		}
	}
	return j
}

// loopRuns returns, per layer, the self-loops rising into the channel
// above it (loopsIn) and those running from their out-vertex in the
// channel below it (lowsIn).
func (r *router) loopRuns() (loopsIn, lowsIn [][]int) {
	g := r.g
	loopsIn = make([][]int, len(g.Layers))
	lowsIn = make([][]int, len(g.Layers))
	for i, lj := range r.loopAt {
		l := g.Vertices[lj.node].Layer
		loopsIn[l] = append(loopsIn[l], i)
		if lj.side == ports.Bottom {
			lowsIn[l] = append(lowsIn[l], i)
		}
	}
	return loopsIn, lowsIn
}

// swapMove is how two jogs that swap columns break the swap (unswap): the
// run of stops of edge e's wire that starts at stop s and runs away from
// the channel (step) moves to x; run counts its stops, gain the jogs the
// move removes from e's wire (the one past the run, where the run lands on
// its stop), and dist how far it moves.
type swapMove struct {
	e, s, step, run, gain int
	x, dist               float64
}

// unswap moves a stop off the column that two jogs of one channel share
// in either lane order (S8, Lanes): jogs that swap columns, each reaching
// its lane within Snap of the column the other leaves its lane on. Of
// the four stops, the one that may move (swapOff) to InLaneGap from the
// stop it meets, toward its own wire's other column in the channel, does,
// the move that removes the most jogs first, then the shortest, then the
// first in order (the first edge's lower stop, its upper stop, the second
// edge's lower stop, its upper stop); the lane order then imposes the
// order that keeps the two apart. Where none may, the jogs keep their
// columns. Jogs that nearly swap columns, each within InLaneGap of the
// column the other leaves its lane on but not both within Snap, run two
// verticals side by side in either order (C9.2): one of their stops moves
// likewise, on its own side of the stop it faces, by the same choice, but
// only where the lane order of each channel its stops run through then
// releases no more units than it does now (clean); else the next move is
// tried. Two jogs of one rail, into one pinned in-vertex or out of one
// bottom vertex, swap nothing: they share their run. The claims take the
// settled stops first. Each swap is logged (columns_swapped): the channel,
// the two edges, whether they nearly swap, the edge whose stops moved and
// how many, from and to which x, and how many moves a near swap refused
// for a cycle; where none moved, no edge and the first edge's lower stop,
// which keeps its x.
func (r *router) unswap(ctx context.Context) {
	for e, w := range r.wires {
		for i, x := range w.stops {
			r.hold(e, i, x)
		}
	}
	for c := 0; c+1 < len(r.g.Layers); c++ {
		var jogs [][2]int // per jog of the channel: its edge and its upper stop
		for e, w := range r.wires {
			if i := c - w.start; i >= 0 && i+1 < len(w.stops) {
				jogs = append(jogs, [2]int{e, i})
			}
		}
		for a := range jogs {
			for b := a + 1; b < len(jogs); b++ {
				r.unswapPair(ctx, c, jogs[a], jogs[b])
			}
		}
	}
}

// unswapPair breaks the swap of jogs a and b of channel c, each an edge and
// its upper stop, where they swap columns or nearly do (unswap).
func (r *router) unswapPair(ctx context.Context, c int, a, b [2]int) {
	sa, sb := r.wires[a[0]].stops, r.wires[b[0]].stops
	af, at, bf, bt := sa[a[1]], sa[a[1]+1], sb[b[1]], sb[b[1]+1]
	if math.Abs(at-af) <= noise || math.Abs(bt-bf) <= noise || math.Abs(af-bt) >= r.o.InLaneGap || math.Abs(bf-at) >= r.o.InLaneGap {
		return
	}
	if ja, jb := r.jogAt(a[0], a[1]), r.jogAt(b[0], b[1]); (ja.toRail >= 0 && ja.toRail == jb.toRail) || (ja.fromRail >= 0 && ja.fromRail == jb.fromRail) {
		return
	}
	near := math.Abs(af-bt) > r.o.Snap || math.Abs(bf-at) > r.o.Snap
	var moves []swapMove
	for _, cand := range [4]struct {
		e, s, other int
		partner     float64
	}{
		{a[0], a[1] + 1, a[1], bf},
		{a[0], a[1], a[1] + 1, bt},
		{b[0], b[1] + 1, b[1], af},
		{b[0], b[1], b[1] + 1, at},
	} {
		if m, ok := r.swapOff(cand.e, cand.s, cand.other, cand.partner); ok {
			moves = append(moves, m)
		}
	}
	refused := 0
	for near && len(moves) > 0 {
		k := firstMove(moves)
		if r.clean(moves[k]) {
			break
		}
		moves = slices.Delete(moves, k, k+1)
		refused++
	}
	moved, n, from, to := "", 0, at, at
	if len(moves) > 0 {
		best := moves[firstMove(moves)]
		st := r.wires[best.e].stops
		moved, n, from, to = r.g.Level.Edges[best.e].ID, best.run, st[best.s], best.x
		r.applySwap(best)
	}
	layoutdbg.Decision(ctx, "columns_swapped",
		"phase", "route", "module", "diago", "spec_ref", "S8",
		"channel", c, "edges", []string{r.g.Level.Edges[a[0]].ID, r.g.Level.Edges[b[0]].ID}, "near", near,
		"moved", moved, "stops", n, "from", from, "to", to, "refused", refused)
}

// firstMove is the index of the move of moves that unswap takes first:
// the one that removes the most jogs, then the shortest, then the first.
func firstMove(moves []swapMove) int {
	k := 0
	for i, m := range moves {
		if m.gain > moves[k].gain || (m.gain == moves[k].gain && m.dist < moves[k].dist-noise) {
			k = i
		}
	}
	return k
}

// swapOff reports how stop s of edge e's wire, whose other stop in the
// channel is other, moves off the column it shares, or nearly shares,
// with the other wire's stop at partner (unswap; S8, Lanes): to InLaneGap
// from partner, on its own side of partner, or toward other where it lies
// within Snap of partner, with the run of the wire's stops on its x beyond
// the channel, each as it may: a dummy stop where it is free to (free)
// and keeps its row clear (dummyRoom), a port where it slides (slides), a
// side column where it shifts (shifts), none across another edge's x in
// its channels (sweeps). A move toward other may not pass it; no move may
// leave a jog shorter than Q2's floor (jogFloor) in the channel or past
// the run.
func (r *router) swapOff(e, s, other int, partner float64) (swapMove, bool) {
	w := r.wires[e]
	st, last := w.stops, len(w.stops)-1
	dir := math.Copysign(1, st[other]-st[s])
	side := dir
	if off := st[s] - partner; math.Abs(off) > r.o.Snap {
		side = math.Copysign(1, off)
	}
	x := partner + side*r.o.InLaneGap
	for math.Abs(x-partner) < r.o.InLaneGap {
		x = math.Nextafter(x, x+side)
	}
	floor := r.jogFloor()
	if (x-st[s])*side <= noise || (side == dir && (x-st[other])*dir > noise) {
		return swapMove{}, false
	}
	if d := math.Abs(st[other] - x); d > noise && d < floor {
		return swapMove{}, false
	}
	step := s - other
	k := s
	for k >= 0 && k <= last && st[k] == st[s] {
		k += step
	}
	// The move removes the jog past the run where it lands on that stop. It
	// never removes the jog in the channel: landing on other would put the
	// stop within Snap of the other wire's stop that other meets, which free
	// (a dummy or a side column) and clear (a port, through slides) refuse.
	gain := 0
	if k >= 0 && k <= last {
		d := math.Abs(st[k] - x)
		if d > noise && d < floor {
			return swapMove{}, false
		}
		if d <= noise {
			gain++
		}
	}
	chain := r.g.Chains[e]
	for m := s; m != k; m += step {
		var ok bool
		switch which := ports.Head; {
		case m != 0 && m != last:
			ok = r.free(w, m, x, e) && r.dummyRoom(chain[m], x)
		default:
			if m == last {
				which = ports.Tail
			}
			if r.attach[e][which] != nil {
				ok = r.shifts(w, e, m, which, x)
			} else {
				ok = r.slides(w, e, m, which, x)
			}
		}
		if !ok || r.sweeps(w, m, e, x) {
			return swapMove{}, false
		}
	}
	return swapMove{e: e, s: s, step: step, run: (k - s) * step, gain: gain, x: x, dist: math.Abs(x - st[s])}, true
}

// clean reports whether move m leaves the lane order of each channel its
// stops run through releasing no more units from a cycle of constraints
// than it does now (unswap; S8, Lanes), as a port that gives way to a spot
// beside other ends must too (besideSpot; S8, Ports): a unit released
// crosses another wire, or runs beside one, to keep the two apart. The
// releases are counted with each cycle's first pick (release), no other
// unit of a tier tried, and compared channel by channel (noMoreReleases).
// It tries the stops alone, which are all the lane order reads, and puts
// them back.
func (r *router) clean(m swapMove) bool {
	w := r.wires[m.e]
	var channels []int
	for i, k := m.s, 0; k < m.run; i, k = i+m.step, k+1 {
		for _, c := range w.channels(i) {
			if !slices.Contains(channels, c) {
				channels = append(channels, c)
			}
		}
	}
	released := func() []int {
		jogs := r.channelJogs()
		loopsIn, lowsIn := r.loopRuns()
		n := make([]int, len(channels))
		for k, c := range channels {
			units := r.units(jogs[c], loopsIn[c+1], lowsIn[c], false)
			// The gap preferences order only units no constraint left
			// holds, so they change no release: the sort runs without them.
			above, beside, column, _ := r.constraints(units)
			s := newSortState(units, above, nil)
			s.sort(units, above, beside, column, nil)
			n[k] = len(s.rels)
		}
		return n
	}
	before := released()
	saved := slices.Clone(w.stops)
	for i, k := m.s, 0; k < m.run; i, k = i+m.step, k+1 {
		w.stops[i] = m.x
	}
	after := released()
	copy(w.stops, saved)
	return noMoreReleases(before, after)
}

// noMoreReleases reports whether each channel releases no more units after
// a move than before it (clean): a move that trades a release from one
// channel to another is refused.
func noMoreReleases(before, after []int) bool {
	for k := range before {
		if after[k] > before[k] {
			return false
		}
	}
	return true
}

// applySwap moves the run of stops m names to its x (unswap), and an end
// of the run, a port or a side column, with it.
func (r *router) applySwap(m swapMove) {
	w := r.wires[m.e]
	last := len(w.stops) - 1
	for i, n := m.s, 0; n < m.run; i, n = i+m.step, n+1 {
		w.stops[i] = m.x
		r.hold(m.e, i, m.x)
		if i != 0 && i != last {
			continue
		}
		which := ports.Head
		if i == last {
			which = ports.Tail
		}
		r.port[m.e][which] = m.x
		if a := r.attach[m.e][which]; a != nil {
			a.vx = m.x
		}
	}
}

// pack assigns the lanes of channel c to its jogs, to the self-loops
// that rise into it (loops) and to those that run in it from their
// out-vertex (lows), and returns the channel's lane count: the units
// (units) take their lanes in the order their constraints (constraints)
// sort them in (stackOrder), the pairs of a fan agreeing on one lane
// where they can (agree). Each unit a cycle releases is logged. Channel c
// lies below layer c: channel -1 above layer 0, and channel len(Layers) -
// 1 below the last layer.
func (r *router) pack(ctx context.Context, c int, jogs []jog, loops, lows []int) int {
	units := r.units(jogs, loops, lows, c < 0)
	if layoutdbg.Armed(ctx) {
		r.railParted(ctx, c, jogs)
	}
	above, beside, column, prefs := r.constraints(units)
	topo, rels := r.stackOrder(units, above, beside, column, prefs)
	if len(rels) > 0 && layoutdbg.Armed(ctx) {
		for _, rl := range rels {
			var unmet []string
			for _, a := range rl.unmet {
				unmet = append(unmet, r.unitEdges(jogs, units[a])...)
			}
			var instead []string
			if rl.instead >= 0 {
				instead = r.unitEdges(jogs, units[rl.instead])
			}
			layoutdbg.Decision(ctx, "lane_cycle_released",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"channel", c, "released", r.unitEdges(jogs, units[rl.unit]), "unmet", unmet, "accepts", rl.accepts,
				"instead_of", instead)
		}
	}
	// A fan's pair takes one lane (S12, Rule C). A pair still apart once
	// the floors stop cannot agree: the first is released and the channel
	// packs again without it, from no floors. The pairs only shrink.
	pairs := r.fanPairs(jogs, units)
	var lanes [][]laneEntry
	for {
		lanes = r.agree(units, topo, above, pairs)
		apart := slices.IndexFunc(pairs, func(p [2]int) bool { return units[p[0]].lane != units[p[1]].lane })
		if apart < 0 {
			break
		}
		pairs = slices.Delete(pairs, apart, apart+1)
	}
	if len(prefs) > 0 && layoutdbg.Armed(ctx) {
		for _, p := range prefs {
			layoutdbg.Decision(ctx, "lane_gap_preferred",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"channel", c, "above", r.unitEdges(jogs, units[p.above]), "below", r.unitEdges(jogs, units[p.below]),
				"gap", p.gap, "other", p.other, "kept", units[p.above].lane < units[p.below].lane)
		}
	}
	for idx := range units {
		u := &units[idx]
		for _, m := range u.members {
			r.lanes[[2]int{jogs[m].edge, c}] = u.lane
		}
		switch {
		case u.loop >= 0 && u.low:
			r.loopAt[u.loop].below = u.lane
		case u.loop >= 0:
			r.loopAt[u.loop].lane = u.lane
		}
	}
	return len(lanes)
}

// preference is an order of two units that both orders draw with two
// verticals side by side, neither on one column, and with as many
// crossings (S8, Lanes): unit above
// over unit below keeps the closest two of those verticals gap apart, the
// other order other, less by more than float noise. It is no constraint:
// the sort follows it only among the units no constraint left holds.
type preference struct {
	above, below int
	gap, other   float64
}

// constraints is the order a channel's units must keep (S8, Lanes):
// above[i] lists the units that must sit above unit i, beside[i] those of
// above[i] that keep two verticals from running side by side, and
// column[i] those of beside[i] that keep them off one column. Two units
// get an order when only that one keeps their verticals from running side
// by side, or, where both orders run some side by side, from running on
// one column; and where neither order does, when only that one draws
// their wires without a crossing. Where both orders run some side by side,
// neither on one column, and both cross as often (crossings), the order
// that keeps the closest two farther apart is preferred (prefs), no
// constraint.
func (r *router) constraints(units []unit) (above, beside, column [][]int, prefs []preference) {
	above = make([][]int, len(units))
	beside = make([][]int, len(units))
	column = make([][]int, len(units))
	for i := range units {
		for j := i + 1; j < len(units); j++ {
			// Verticals side by side break the contract (C9), a crossing
			// only costs one (Q1): the first rules out an order outright,
			// and of two orders that both do, the one that puts two
			// verticals on one column, a shared run (C9.1).
			if bi, bj := r.beside(units[j], units[i]), r.beside(units[i], units[j]); bi || bj {
				if bi && bj {
					bi, bj = r.meets(units[j], units[i]), r.meets(units[i], units[j])
					// Where the two orders cross unlike, the farther one could cost a
					// crossing: neither is preferred.
					if !bi && !bj && r.crossings(units[i], units[j]) == r.crossings(units[j], units[i]) {
						// i above j leaves ij between the closest two, j above i ji.
						ij, ji := r.closest(units[j], units[i]), r.closest(units[i], units[j])
						switch {
						case ji > ij+noise:
							prefs = append(prefs, preference{above: j, below: i, gap: ji, other: ij})
						case ij > ji+noise:
							prefs = append(prefs, preference{above: i, below: j, gap: ij, other: ji})
						}
					}
				}
				switch {
				case bi && !bj:
					above[i], beside[i] = append(above[i], j), append(beside[i], j)
					if r.meets(units[j], units[i]) {
						column[i] = append(column[i], j)
					}
				case bj && !bi:
					above[j], beside[j] = append(above[j], i), append(beside[j], i)
					if r.meets(units[i], units[j]) {
						column[j] = append(column[j], i)
					}
				}
				continue
			}
			ij, ji := !r.crosses(units[i], units[j]), !r.crosses(units[j], units[i])
			switch {
			case ij && !ji:
				above[j] = append(above[j], i)
			case ji && !ij:
				above[i] = append(above[i], j)
			}
		}
	}
	return above, beside, column, prefs
}

// released is a unit a cycle of constraints released (stackOrder): the
// units still bound to sit above it, whose constraints it breaks, what its
// order accepts (release), and the unit release picked first where
// stackOrder released another of its tier instead, else -1.
type released struct {
	unit    int
	unmet   []int
	accepts string
	instead int
}

// stackOrder sorts units topologically by their constraints (S8, Lanes):
// each time the first unit left that no unit left must sit above and no
// other such unit is preferred above (prefs), or the first such unit where
// each has one, and where a cycle leaves none, the unit release picks, an
// unavoidable crossing. Where that release accepts two verticals side by
// side or on one column, every other unit of its tier with as few
// constraints left is tried too (tryRelease), and released instead where
// the channel then runs no more pairs of verticals on one track or under
// the track gap, as the contract counts them, nor verticals across a run,
// than with release's pick (verticals.noMore), and fewer by the engine's
// measure (verticals.fewer): the fewest on one column, then side by side,
// then crossing, then the first. A release that accepts a crossing keeps
// its pick. It returns the order and the units the cycles released.
func (r *router) stackOrder(units []unit, above, beside, column [][]int, prefs []preference) (topo []int, rels []released) {
	s := newSortState(units, above, prefs)
	var scratch []unit
	s.sort(units, above, beside, column, func(st *sortState, picked int, accepts string) int {
		if accepts == "crossing" {
			return picked
		}
		var cands []int
		for _, c := range tier(units, st.emitted, beside, column, accepts) {
			if c != picked && st.indegree[c] == st.indegree[picked] {
				cands = append(cands, c)
			}
		}
		if len(cands) == 0 {
			return picked
		}
		if scratch == nil {
			scratch = make([]unit, len(units))
		}
		base := r.tryRelease(units, above, beside, column, st, picked, scratch)
		best, bestN := picked, base
		for _, c := range cands {
			if n := r.tryRelease(units, above, beside, column, st, c, scratch); n.noMore(base) && n.fewer(bestN) {
				best, bestN = c, n
			}
		}
		return best
	})
	return s.topo, s.rels
}

// sortState is stackOrder's progress: each unit's constraints left
// (indegree), the units emitted, in order (topo), and the releases; below
// lists, for each unit, the units that must sit below it, preferred the
// units preferred above it (preference), and quiet sorts record no release
// (a trial, tryRelease).
type sortState struct {
	indegree  []int
	emitted   []bool
	topo      []int
	rels      []released
	below     [][]int
	preferred [][]int
	quiet     bool
}

// newSortState starts stackOrder's sort: no unit emitted, each with all
// its constraints left, and prefs the orders it prefers (none when nil).
func newSortState(units []unit, above [][]int, prefs []preference) *sortState {
	s := &sortState{indegree: make([]int, len(units)), emitted: make([]bool, len(units)), below: make([][]int, len(units))}
	if len(prefs) > 0 {
		s.preferred = make([][]int, len(units))
		for _, p := range prefs {
			s.preferred[p.below] = append(s.preferred[p.below], p.above)
		}
	}
	for i := range units {
		s.indegree[i] = len(above[i])
		for _, a := range above[i] {
			s.below[a] = append(s.below[a], i)
		}
	}
	return s
}

// clone copies s for a quiet sort tried past it (tryRelease).
func (s *sortState) clone() *sortState {
	return &sortState{indegree: slices.Clone(s.indegree), emitted: slices.Clone(s.emitted), topo: slices.Clone(s.topo), below: s.below, preferred: s.preferred, quiet: true}
}

// sort emits the units left in topological order, each first unit no unit
// left must sit above and no other such unit is preferred above, or the
// first such unit where each has one; where a cycle leaves none, release
// picks one, and choose, when not nil, may pick another of its tier. The
// unit released is recorded with the units it leaves unmet and, where
// choose picked another, release's own pick.
func (s *sortState) sort(units []unit, above, beside, column [][]int, choose func(*sortState, int, string) int) {
	for len(s.topo) < len(units) {
		picked := s.ready()
		if picked < 0 {
			first, accepts := release(units, s.emitted, s.indegree, beside, column)
			picked = first
			if choose != nil {
				picked = choose(s, first, accepts)
			}
			if !s.quiet {
				rl := released{unit: picked, accepts: accepts, instead: -1}
				if picked != first {
					rl.instead = first
				}
				for _, a := range above[picked] {
					if !s.emitted[a] {
						rl.unmet = append(rl.unmet, a)
					}
				}
				s.rels = append(s.rels, rl)
			}
		}
		s.emit(picked)
	}
}

// ready is the unit the sort takes next where one is free, no unit left
// bound to sit above it: the first free unit that no other free unit is
// preferred above, or the first free unit where each has one; -1 where
// none is free, a cycle.
func (s *sortState) ready() int {
	free := func(i int) bool { return !s.emitted[i] && s.indegree[i] == 0 }
	first := -1
	for i := range s.indegree {
		if !free(i) {
			continue
		}
		if s.preferred == nil || !slices.ContainsFunc(s.preferred[i], free) {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

// emit appends unit picked to the order and takes it off the constraints
// left of the units that must sit below it.
func (s *sortState) emit(picked int) {
	s.emitted[picked] = true
	s.topo = append(s.topo, picked)
	for _, i := range s.below[picked] {
		if !s.emitted[i] {
			s.indegree[i]--
		}
	}
}

// tryRelease completes a quiet sort from st with unit c released, every
// later cycle releasing release's pick, and counts what the units then
// run in their lanes (countVerticals), laid out in scratch.
func (r *router) tryRelease(units []unit, above, beside, column [][]int, st *sortState, c int, scratch []unit) verticals {
	trial := st.clone()
	trial.emit(c)
	trial.sort(units, above, beside, column, nil)
	return r.countVerticals(units, trial.topo, above, scratch)
}

// verticals counts, between two of a channel's units one above the other,
// the pairs of a vertical of the lower that reaches its lane from above
// and one that leaves the upper's lane downward: as the engine measures
// them, within Snap, on one column (meets), or within InLaneGap, side by
// side (beside); and as the contract does, within its track tolerance
// (tolerance), on one track, a shared run (C9.1: track), or under the
// track gap less it (C9.2: gap). It counts too the verticals of either that
// pass the other's runs, each a crossing (crossings). All are counted wire
// by wire.
type verticals struct{ column, beside, crossing, track, gap int }

// noMore reports whether v counts no more pairs than w as the contract
// counts them, on one track or under the track gap, and no more crossings.
func (v verticals) noMore(w verticals) bool {
	return v.track <= w.track && v.gap <= w.gap && v.crossing <= w.crossing
}

// fewer reports whether v comes before w: fewer on one column, then side
// by side, then crossing.
func (v verticals) fewer(w verticals) bool {
	return cmp.Or(cmp.Compare(v.column, w.column), cmp.Compare(v.beside, w.beside), cmp.Compare(v.crossing, w.crossing)) < 0
}

// countVerticals lays copies of units, in scratch, in their lanes in topo
// order (assign, no floors: a fan's ranks are left out) and counts what
// they run there (verticals).
func (r *router) countVerticals(units []unit, topo []int, above [][]int, scratch []unit) verticals {
	us := scratch[:len(units)]
	copy(us, units)
	r.assign(us, topo, above, nil)
	tol := r.tolerance()
	var n verticals
	for _, up := range us {
		for _, down := range us {
			if up.lane >= down.lane {
				continue
			}
			for _, x := range down.entries {
				for _, y := range up.exits {
					d := math.Abs(x - y)
					switch {
					case d <= r.o.Snap:
						n.column++
					case d < r.o.InLaneGap:
						n.beside++
					}
					switch {
					case d <= tol+noise:
						n.track++
					case d < r.o.InLaneGap-tol-noise:
						n.gap++
					}
				}
			}
			n.crossing += r.crossings(up, down)
		}
	}
	return n
}

// tolerance is the output contract's track tolerance (C9: 1 px) in the
// engine's cross-axis units: a px on screen, and in the text profile an
// eighth of a column under DOWN and UP, a sixteenth of a row under RIGHT
// and LEFT. Within it two verticals lie on one track; under InLaneGap
// less it, the track gap, they run side by side (C9.2).
func (r *router) tolerance() float64 {
	switch {
	case !r.o.Text:
		return 1
	case r.o.Dir == model.Right || r.o.Dir == model.Left:
		return 1 / model.TextCellH
	}
	return 1 / model.TextCellW
}

// tier is the units release would pick among for what it accepts: those no
// side-by-side constraint still holds for crossing, those no one-column
// constraint holds for side_by_side, and every unit left for one_column.
func tier(units []unit, emitted []bool, beside, column [][]int, accepts string) []int {
	var held [][]int
	switch accepts {
	case "crossing":
		held = beside
	case "side_by_side":
		held = column
	}
	var out []int
	for i := range units {
		if !emitted[i] && (held == nil || !slices.ContainsFunc(held[i], func(k int) bool { return !emitted[k] })) {
			out = append(out, i)
		}
	}
	return out
}

// release picks the unit a cycle of constraints releases (S8, Lanes): the
// one with the fewest remaining constraints among those no side-by-side
// constraint still holds, an unavoidable crossing; when every unit left is
// held by one, among those no one-column constraint holds, two verticals
// side by side rather than on one column; and only then any of them. It
// returns the unit and what its order accepts: crossing, side_by_side or
// one_column.
func release(units []unit, emitted []bool, indegree []int, beside, column [][]int) (int, string) {
	for _, accepts := range [...]string{"crossing", "side_by_side", "one_column"} {
		picked := -1
		for _, i := range tier(units, emitted, beside, column, accepts) {
			if picked < 0 || indegree[i] < indegree[picked] {
				picked = i
			}
		}
		if picked >= 0 {
			return picked, accepts
		}
	}
	return -1, "" // no unit left: the caller never asks
}

// unitEdges is the ids of unit u's edges, in edge order: its jogs' (of
// jogs), or its self-loop's.
func (r *router) unitEdges(jogs []jog, u unit) []string {
	var es []int
	for _, m := range u.members {
		es = append(es, jogs[m].edge)
	}
	if u.loop >= 0 {
		es = append(es, r.loopAt[u.loop].edge)
	}
	slices.Sort(es)
	ids := make([]string, len(es))
	for i, e := range es {
		ids[i] = r.g.Level.Edges[e].ID
	}
	return ids
}

// agree packs the units with a floor per fan pair (S12, Rule C): when a
// pair lands on two lanes, the deeper becomes the floor of both and the
// units pack again, until every pair agrees or a floor would reach the
// unit count. It returns the lanes' spans.
func (r *router) agree(units []unit, topo []int, above [][]int, pairs [][2]int) [][]laneEntry {
	floor := make([]int, len(units))
	for {
		lanes := r.assign(units, topo, above, floor)
		settled := true
		for _, p := range pairs {
			a, b := units[p[0]].lane, units[p[1]].lane
			if a != b && max(a, b) < len(units) {
				floor[p[0]], floor[p[1]] = max(a, b), max(a, b)
				settled = false
			}
		}
		if settled {
			return lanes
		}
	}
}

// assign gives every unit, in topo order, the shallowest lane below the
// units that must sit above it and at or below its floor where it keeps at
// least InLaneGap from every other unit of that lane, within float noise
// (S8), and returns the lanes' spans. A nil floor is no floor.
func (r *router) assign(units []unit, topo []int, above [][]int, floor []int) [][]laneEntry {
	for i := range units {
		units[i].lane = -1
	}
	var lanes [][]laneEntry
	for _, idx := range topo {
		u := &units[idx]
		lane := 0
		if floor != nil {
			lane = floor[idx]
		}
		for _, a := range above[idx] {
			if units[a].lane >= 0 {
				lane = max(lane, units[a].lane+1)
			}
		}
		gap := func(en laneEntry) float64 {
			if u.diverge >= 0 && en.diverge == u.diverge && en.dir != u.dir {
				return r.o.Snap
			}
			return r.o.InLaneGap
		}
		for ; lane < len(lanes); lane++ {
			fits := true
			for _, en := range lanes[lane] {
				if !(u.hi <= en.lo-gap(en)+noise || u.lo >= en.hi+gap(en)-noise) {
					fits = false
					break
				}
			}
			if fits {
				break
			}
		}
		for lane >= len(lanes) {
			lanes = append(lanes, nil)
		}
		lanes[lane] = append(lanes[lane], laneEntry{u.lo, u.hi, u.diverge, u.dir})
		u.lane = lane
	}
	return lanes
}

// units groups the jogs of one channel: jogs into one in-vertex form a
// rail, then jogs out of one bottom vertex; every other jog and every
// self-loop's run is a unit of its own. The jogs into an in-vertex whose
// rail parts (parted), those that reach their lane within InLaneGap of
// it, form a rail of their own, which the lane order puts above the rest
// (S8, Lanes). A loop's run above its node
// leaves its lane downward on the loop's column and on the in-vertex's,
// and one below it, from the out-vertex, reaches its lane from above on
// both. Above layer 0 (up), where the lanes stack upward from the row, a
// run above its node reaches its lane from the first lane's side
// instead, as a run below does. Units sort by their lowest edge.
func (r *router) units(jogs []jog, loops, lows []int, up bool) []unit {
	var units []unit
	claimed := make([]bool, len(jogs))
	rail := func(key func(jog) int, ends func([]int) ([]float64, []float64)) {
		var nodes []int
		groups := map[int][]int{}
		for i, j := range jogs {
			k := key(j)
			if claimed[i] || k < 0 {
				continue
			}
			if _, ok := groups[k]; !ok {
				nodes = append(nodes, k)
			}
			groups[k] = append(groups[k], i)
		}
		for _, n := range nodes {
			members := groups[n]
			if len(members) < 2 {
				continue
			}
			for _, m := range members {
				claimed[m] = true
			}
			en, ex := ends(members)
			units = append(units, r.unitOf(jogs, members, en, ex))
		}
	}
	parted := r.parted(jogs)
	near := func(j jog) bool { return parted[j.toRail] && r.nearTrunk(j) }
	into := func(ms []int) ([]float64, []float64) {
		var en []float64
		for _, m := range ms {
			en = append(en, jogs[m].from)
		}
		return en, slices.Repeat([]float64{jogs[ms[0]].to}, len(ms))
	}
	rail(func(j jog) int {
		if near(j) {
			return -1
		}
		return j.toRail
	}, into)
	rail(func(j jog) int {
		if near(j) {
			return j.toRail
		}
		return -1
	}, into)
	rail(func(j jog) int { return j.fromRail },
		func(ms []int) ([]float64, []float64) {
			var ex []float64
			for _, m := range ms {
				ex = append(ex, jogs[m].to)
			}
			return slices.Repeat([]float64{jogs[ms[0]].from}, len(ms)), ex
		})
	for i, j := range jogs {
		if claimed[i] {
			continue
		}
		u := r.unitOf(jogs, []int{i}, []float64{j.from}, []float64{j.to})
		if j.head >= 0 {
			u.diverge = j.head
			u.dir = math.Copysign(1, j.to-j.from)
		}
		units = append(units, u)
	}
	for _, li := range loops {
		lj := r.loopAt[li]
		cx := r.x[lj.node]
		u := unit{loop: li, lo: math.Min(cx, lj.sx), hi: math.Max(cx, lj.sx), diverge: -1, lane: -1, key: lj.edge}
		u.runs = [][2]float64{{u.lo, u.hi}}
		if up {
			u.entries = []float64{lj.sx, cx}
		} else {
			u.exits = []float64{lj.sx, cx}
		}
		units = append(units, u)
	}
	for _, li := range lows {
		lj := r.loopAt[li]
		cx := r.x[lj.node]
		lo, hi := math.Min(cx, lj.sx), math.Max(cx, lj.sx)
		units = append(units, unit{
			loop: li, low: true, lo: lo, hi: hi, runs: [][2]float64{{lo, hi}},
			entries: []float64{cx, lj.sx}, diverge: -1, lane: -1, key: lj.edge,
		})
	}
	slices.SortStableFunc(units, func(a, b unit) int { return cmp.Compare(a.key, b.key) })
	return units
}

// nearTrunk reports whether jog j, a last jog into a pinned in-vertex
// (toRail), reaches its lane within InLaneGap of the vertex's x, exactly
// InLaneGap fitting within float noise: its column comes down beside the
// trunk the other jogs into the vertex feed (S8, Lanes).
func (r *router) nearTrunk(j jog) bool {
	return j.toRail >= 0 && math.Abs(j.from-j.to) < r.o.InLaneGap-noise
}

// parted returns the pinned in-vertices of one channel whose rail parts
// (S8, Lanes): a jog into it reaches its lane within InLaneGap of its x
// (nearTrunk), and another farther out.
func (r *router) parted(jogs []jog) map[int]bool {
	near, far := map[int]bool{}, map[int]bool{}
	for _, j := range jogs {
		switch {
		case j.toRail < 0:
		case r.nearTrunk(j):
			near[j.toRail] = true
		default:
			far[j.toRail] = true
		}
	}
	out := map[int]bool{}
	for v := range near {
		if far[v] {
			out[v] = true
		}
	}
	return out
}

// railParted logs each in-vertex whose rail parts in channel c (parted):
// the jogs into it that keep off the rail and the rail's own, in edge
// order.
func (r *router) railParted(ctx context.Context, c int, jogs []jog) {
	parted := r.parted(jogs)
	for _, v := range slices.Sorted(maps.Keys(parted)) {
		var near, far []string
		for _, j := range jogs {
			if j.toRail != v {
				continue
			}
			if id := r.g.Level.Edges[j.edge].ID; r.nearTrunk(j) {
				near = append(near, id)
			} else {
				far = append(far, id)
			}
		}
		slices.Sort(near)
		slices.Sort(far)
		layoutdbg.Decision(ctx, "rail_parted",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"channel", c, "node", r.node(v).ID, "x", r.x[v], "near", near, "far", far)
	}
}

func (r *router) unitOf(jogs []jog, members []int, entries, exits []float64) unit {
	u := unit{members: members, loop: -1, entries: entries, exits: exits, diverge: -1, lane: -1, key: jogs[members[0]].edge}
	u.lo, u.hi = math.Inf(1), math.Inf(-1)
	for _, m := range members {
		lo, hi := math.Min(jogs[m].from, jogs[m].to), math.Max(jogs[m].from, jogs[m].to)
		u.runs = append(u.runs, [2]float64{lo, hi})
		u.lo, u.hi = math.Min(u.lo, lo), math.Max(u.hi, hi)
		u.key = min(u.key, jogs[m].edge)
	}
	return u
}

// beside reports whether unit a sitting below unit b runs a vertical of
// each side by side: a column reaching a's lane from above within
// InLaneGap of a column leaving b's lane downward. Anchored ports (S9),
// which never move apart, meet this way.
func (r *router) beside(a, b unit) bool {
	for _, x := range a.entries {
		for _, y := range b.exits {
			if math.Abs(x-y) < r.o.InLaneGap {
				return true
			}
		}
	}
	return false
}

// closest is how far apart, with unit a sitting below unit b, the closest
// two lie of a column reaching a's lane from above and a column leaving
// b's lane downward.
func (r *router) closest(a, b unit) float64 {
	d := math.Inf(1)
	for _, x := range a.entries {
		for _, y := range b.exits {
			d = math.Min(d, math.Abs(x-y))
		}
	}
	return d
}

// meets reports whether unit a sitting below unit b runs a vertical of
// each on one column: a column reaching a's lane from above within Snap of
// a column leaving b's lane downward, a shared run (C9.1).
func (r *router) meets(a, b unit) bool {
	for _, x := range a.entries {
		for _, y := range b.exits {
			if math.Abs(x-y) <= r.o.Snap {
				return true
			}
		}
	}
	return false
}

// crossings counts, with unit a sitting above unit b, the verticals of b
// that reach its lane from above across a run of a and those of a that
// leave its lane downward across a run of b, wire by wire: a vertical
// across a rail's run crosses each of its wires whose own run spans it.
func (r *router) crossings(a, b unit) int {
	across := func(x float64, u unit) int {
		// Every run lies within the unit's span, and a lone run is the span.
		switch {
		case x <= u.lo+r.o.Snap || x >= u.hi-r.o.Snap:
			return 0
		case len(u.runs) == 1:
			return 1
		}
		n := 0
		for _, run := range u.runs {
			if x > run[0]+r.o.Snap && x < run[1]-r.o.Snap {
				n++
			}
		}
		return n
	}
	n := 0
	for _, x := range b.entries {
		n += across(x, a)
	}
	for _, y := range a.exits {
		n += across(y, b)
	}
	return n
}

// crosses reports whether unit a sitting above unit b makes their wires
// cross: a vertical of b reaching its lane from above passes a's run, or
// a vertical of a leaving its lane downward passes b's run.
func (r *router) crosses(a, b unit) bool {
	inside := func(x float64, u unit) bool { return x > u.lo+r.o.Snap && x < u.hi-r.o.Snap }
	for _, x := range b.entries {
		if inside(x, a) {
			return true
		}
	}
	for _, x := range a.exits {
		if inside(x, b) {
			return true
		}
	}
	return false
}

// fanPairs lists the units of a channel that a congruence fan pairs
// (S12, Rule C): the fan's edges in the order of the columns they descend
// on, ranked from both ends of the row, and for each rank whose two
// edges' spread runs start in this channel as lone jogs in opposite
// directions, their two units. Two jogs heading the same way overlap at
// the source and never share a lane.
func (r *router) fanPairs(jogs []jog, units []unit) [][2]int {
	unitOf := map[int]int{} // per edge whose first jog runs here: its unit
	for u, un := range units {
		for _, m := range un.members {
			if jogs[m].head >= 0 {
				unitOf[jogs[m].edge] = u
			}
		}
	}
	var out [][2]int
	for _, fan := range r.o.Fans {
		edges := slices.Clone(fan)
		col := func(e int) float64 {
			st := r.wires[e].stops
			if len(st) == 0 {
				return 0
			}
			return st[len(st)-1]
		}
		slices.SortStableFunc(edges, func(a, b int) int { return cmp.Or(cmp.Compare(col(a), col(b)), cmp.Compare(a, b)) })
		for i := 0; i < len(edges)/2; i++ {
			a, okA := unitOf[edges[i]]
			b, okB := unitOf[edges[len(edges)-1-i]]
			if okA && okB && units[a].dir*units[b].dir < 0 {
				out = append(out, [2]int{a, b})
			}
		}
	}
	return out
}
