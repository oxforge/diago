// Package order orders the layers of a layered graph to reduce crossings
// (S6).
package order

import (
	"cmp"
	"context"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// defaultSweeps is a fresh layout's sweep budget (S6), anchoredSweeps an
// anchored one's (S13).
const (
	defaultSweeps  = 8
	anchoredSweeps = 2
)

// cascadeSweeps caps the sweeps a level's cascade moves run in all (S6,
// Cascades on one side), a run from the seed's budget each way: a move
// is tried only while its run, anchoredSweeps each way, fits in what is
// left. Where no crossing remains a run sweeps nothing, so there every
// move is tried.
const cascadeSweeps = 8

// transposeRounds caps the passes of one crossing transposition; the
// loop transposition (keepLoops) runs to its own fixed point.
const transposeRounds = 4

// maxReplacements caps the orderings that replace Minimize's best: each
// has fewer crossings, or as many and fewer enclosed vertices, or as many
// of both and fewer decisions off their cascade's side, so the loop ends
// long before (no layout measured, the random-graph probe's included,
// takes more than 4); the cap guards against a change that breaks this
// (S6).
const maxReplacements = 100

// Options are what Minimize takes beside the graph.
type Options struct {
	// Anchored tells that a previous layout seeded the order (S13): the
	// anchoredSweeps sweep budget, and no loop transposition or cascade
	// move.
	Anchored bool
	// Text tells that the level is laid out in the text profile, which
	// takes no cascade move (S6, Cascades on one side).
	Text bool
}

// Minimize returns an ordering of g's layers that reduces the hops that
// cross (S6); g and its Layers are left untouched (S0: every stage is a
// pure function of its inputs). The order of g.Layers on entry is the
// seed, and o tells whether a previous layout seeded it and the profile.
// A first run from the seed (run) finds the best ordering; a run of
// anchoredSweeps seeded from it, then a counter-flow side move (sides),
// then the loop transposition (keepLoops), then on screen a cascade move
// (oneSide) within the level's cascadeSweeps may replace it, each
// replacement seeding the next round, until none replaces it, so the
// ordering is its own anchored ordering (S13), or until maxReplacements
// did. A vertex in a band (lgraph.Graph.Bands) stays in it (S6, Bands).
// A node that follows a flat partner on its layer (lgraph.Level.Follow)
// takes no part: the layers are ordered without it, from the seed without
// it, and it is then put beside its partner (beside). A done ctx stops it
// at the next sweep, transposition round, side move, loop transposition
// pass or cascade move, with the best ordering so far: every vertex once,
// on its own layer.
func Minimize(ctx context.Context, g *lgraph.Graph, o Options) [][]int {
	follow := followers(g)
	if follow == nil {
		return settle(ctx, g, o, maxReplacements)
	}
	work := *g
	work.Layers = snapshot(g.Layers)
	for l, layer := range work.Layers {
		work.Layers[l] = slices.DeleteFunc(layer, func(v int) bool { return follow[v] >= 0 })
	}
	return beside(ctx, g, settle(ctx, &work, o, maxReplacements), follow)
}

// followers returns, per vertex of g, the vertex it follows (S6, Flat
// partners): for a node that follows a flat partner on its own layer
// (lgraph.Level.Follow), that partner, and -1 for every other vertex; nil
// when no vertex follows one.
func followers(g *lgraph.Graph) []int {
	var out []int
	for v, vx := range g.Vertices {
		if vx.Node < 0 {
			continue
		}
		p := g.Level.Follows(vx.Node)
		if p < 0 || g.Vertices[p].Layer != vx.Layer {
			continue
		}
		if out == nil {
			out = make([]int, len(g.Vertices))
			for w := range out {
				out[w] = -1
			}
		}
		out[v] = p
	}
	return out
}

// beside puts every vertex that follows a partner (follow) beside it in
// layers, the order of the others (S6, Flat partners). A partner's
// followers go in edge order (partnered), each on the side that counts
// fewer of what would stand in its flat edge's way there or in whose way
// it would stand (pulls): the followers put there before it, the
// partner's other flat partners lying on that side and, on the right, the
// partner's self-loops; a tie goes to the side it lies on in g's order,
// the seed. Each goes just outside the followers on its side before it.
// Each follower_ordered record names the node, its partner, the side and
// what each side counted.
func beside(ctx context.Context, g *lgraph.Graph, layers [][]int, follow []int) [][]int {
	seed := g.Index()
	pos := make([]int, len(g.Vertices))
	for _, layer := range layers {
		for i, v := range layer {
			pos[v] = i
		}
	}
	left, right := map[int][]int{}, map[int][]int{} // per partner, its followers on each side, outermost first on the left and last on the right
	for _, layer := range g.Layers {
		for _, p := range layer {
			fs := partnered(g, follow, p)
			if len(fs) == 0 {
				continue
			}
			count := pulls(g, follow, pos, p)
			for _, v := range fs {
				side := "right"
				if count[0] < count[1] || (count[0] == count[1] && seed[v] < seed[p]) {
					side = "left"
				}
				layoutdbg.Decision(ctx, "follower_ordered",
					"phase", "order", "module", "diago", "spec_ref", "S6",
					"node", g.Vertices[v].ID, "partner", g.Vertices[p].ID, "side", side, "left", count[0], "right", count[1])
				if side == "left" {
					left[p] = append([]int{v}, left[p]...)
					count[0]++
				} else {
					right[p] = append(right[p], v)
					count[1]++
				}
			}
		}
	}
	out := make([][]int, len(layers))
	for l, layer := range layers {
		out[l] = make([]int, 0, len(g.Layers[l]))
		for _, v := range layer {
			out[l] = append(out[l], left[v]...)
			out[l] = append(out[l], v)
			out[l] = append(out[l], right[v]...)
		}
	}
	return out
}

// partnered lists the vertices that follow p (follow), in edge order of
// the flat edges that make them follow it (lgraph.Level.FlatEnds), any the
// level lists no such edge for after them in g's order.
func partnered(g *lgraph.Graph, follow []int, p int) []int {
	var out []int
	for _, fe := range g.Level.FlatEnds {
		if fe.At == p && fe.Other >= 0 && follow[fe.Other] == p && !slices.Contains(out, fe.Other) {
			out = append(out, fe.Other)
		}
	}
	for _, layer := range g.Layers {
		for _, v := range layer {
			if follow[v] == p && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// pulls counts, per side of partner p, left then right, what stands in the
// way of a follower's flat edge there (S6, Flat partners): each other flat
// partner of p lying on that side, and on the right p's self-loops, one
// count for them all, which S8 nests on its right face. An other flat
// partner is the other end of a flat edge at p that does not follow p; it
// lies on the side of p its level node, or the partner that node follows,
// lies on in pos, the order of the others, when the two share p's layer,
// and else on the side the whole-graph seed puts it (FlatEnd.Side).
func pulls(g *lgraph.Graph, follow, pos []int, p int) [2]int {
	var count [2]int
	for _, fe := range g.Level.FlatEnds {
		if fe.At != p || (fe.Other >= 0 && follow[fe.Other] == p) {
			continue
		}
		side := fe.Side
		if o := fe.Other; o >= 0 {
			if follow[o] >= 0 {
				o = follow[o]
			}
			if o != p && g.Vertices[o].Layer == g.Vertices[p].Layer {
				side = cmp.Compare(pos[o], pos[p])
			}
		}
		switch side {
		case -1:
			count[0]++
		case 1:
			count[1]++
		}
	}
	for e := range g.Level.Edges {
		if g.Level.SelfLoop(e) && g.Level.Edges[e].From == p {
			count[1]++
			break
		}
	}
	return count
}

// settle is Minimize with at most most orderings replacing the best.
func settle(ctx context.Context, g *lgraph.Graph, o Options, most int) [][]int {
	sweeps := defaultSweeps
	if o.Anchored {
		sweeps = anchoredSweeps
	}
	best, crossings, ran := run(ctx, g, sweeps)
	restarts, moves, loops, flips := 0, 0, 0, 0
	left := cascadeSweeps // the sweeps the cascade moves may still run
	// out of time: keep the best ordering so far; the caller stops the layout
	for ctx.Err() == nil {
		if restarts+moves+loops+flips == most {
			layoutdbg.Decision(ctx, "order_capped",
				"phase", "order", "module", "diago", "spec_ref", "S6",
				"replacements", most, "crossings", crossings)
			break
		}
		work := *g
		work.Layers = best
		if crossings > 0 {
			next, c, r := run(ctx, &work, anchoredSweeps)
			ran += r
			if c < crossings {
				restarts++
				best, crossings = next, c
				continue
			}
			next, c, r = sides(ctx, &work, crossings)
			ran += r
			if c < crossings {
				moves++
				best, crossings = next, c
				continue
			}
		}
		if o.Anchored {
			break
		}
		next, swapped := keepLoops(ctx, &work)
		if swapped {
			loops++
			work.Layers = next
			best, crossings = next, work.Crossings()
			continue
		}
		if o.Text || left < 2*anchoredSweeps {
			break
		}
		next, c, r, moved := oneSide(ctx, &work, crossings, left)
		ran += r
		left -= r
		if !moved {
			break
		}
		flips++
		best, crossings = next, c
	}
	if layoutdbg.Armed(ctx) { // offside and the seed distance cost a pass over the graph each
		layoutdbg.Decision(ctx, "order_chosen",
			"phase", "order", "module", "diago", "spec_ref", "S6",
			"crossings", crossings, "sweeps", ran, "restarts", restarts, "side_moves", moves, "loop_moves", loops,
			"cascade_moves", flips, "cascade_sweeps", cascadeSweeps-left, "offside", offsideOf(g, best), "seed_distance", distance(best, g.Index()))
	}
	return best
}

// sides tries S6's counter-flow side moves on g's order: each chain that
// movers names, in turn, has its dummies moved to the left ends of their
// layers, then to the right ends, and each ordering seeds a run of
// anchoredSweeps. A move that leaves g's order as it is runs nothing: g's
// order seeded the run settle tried before it. A chain whose moves failed
// on an earlier ordering moves again: settle's ordering is then one no
// side move improves, as the one a level seeded from it keeps (S13). It
// returns the first run's best with fewer crossings than crossings, with
// its crossings and the sweeps run, or g's order when none has, or when
// ctx is done before the next move.
func sides(ctx context.Context, g *lgraph.Graph, crossings int) ([][]int, int, int) {
	ran := 0
	for _, e := range movers(g) {
		for _, right := range []bool{false, true} {
			if ctx.Err() != nil {
				return g.Layers, crossings, ran
			}
			layers := moveChain(g, e, right)
			if slices.EqualFunc(layers, g.Layers, slices.Equal[[]int]) {
				continue
			}
			work := *g
			work.Layers = layers
			next, c, r := run(ctx, &work, anchoredSweeps)
			ran += r
			if c < crossings {
				return next, c, ran
			}
		}
	}
	return g.Layers, crossings, ran
}

// movers returns the chains S6's counter-flow sides move, in edge order
// of their pairs' earlier chains: of every two reversed chains whose
// layer spans interleave (one starts strictly inside the other's span and
// ends outside it, interleave one way or the other) and whose hops cross
// each other and no other hop, the shorter, or of two equal spans the
// later.
func movers(g *lgraph.Graph) []int {
	if g.Reversed == nil {
		return nil
	}
	partner := crossedBy(g)
	var out []int
	for a, b := range partner {
		if b <= a || partner[b] != a || !g.Reversed[a] || !g.Reversed[b] {
			continue
		}
		a0, a1 := span(g, a)
		b0, b1 := span(g, b)
		if !interleave(a0, a1, b0, b1) && !interleave(b0, b1, a0, a1) {
			continue
		}
		if a1-a0 < b1-b0 {
			out = append(out, a)
		} else {
			out = append(out, b)
		}
	}
	return out
}

// interleave reports whether a0 < b0 < a1 < b1: the span from b0 to b1
// starts strictly inside the one from a0 to a1 and ends outside it.
func interleave(a0, a1, b0, b1 int) bool { return a0 < b0 && b0 < a1 && a1 < b1 }

// span returns the layers of edge e's chain's upstream and downstream
// ends.
func span(g *lgraph.Graph, e int) (int, int) {
	chain := g.Chains[e]
	return g.Vertices[chain[0]].Layer, g.Vertices[chain[len(chain)-1]].Layer
}

// Values of crossedBy's entries other than an edge.
const (
	crossedByNone    = -1
	crossedBySeveral = -2
)

// crossedBy returns, per edge of g, the one other edge whose hops cross
// its hops in g's order, a hop's ends placed as lgraph.Graph.Crossings
// places them (lgraph.Graph.Gaps): crossedByNone when no hop crosses them,
// crossedBySeveral when the hops of more than one edge do.
func crossedBy(g *lgraph.Graph) []int {
	partner := make([]int, len(g.Chains))
	for e := range partner {
		partner[e] = crossedByNone
	}
	note := func(e, f int) {
		switch partner[e] {
		case crossedByNone:
			partner[e] = f
		case f:
		default:
			partner[e] = crossedBySeveral
		}
	}
	for _, hops := range g.Gaps() {
		for i, a := range hops {
			for _, b := range hops[i+1:] {
				if lgraph.Crosses(a.Ends, b.Ends) {
					note(a.Edge, b.Edge)
					note(b.Edge, a.Edge)
				}
			}
		}
	}
	return partner
}

// moveChain returns g's layers with edge e's dummies moved to the left
// ends of their layers, or to the right ends when right.
func moveChain(g *lgraph.Graph, e int, right bool) [][]int {
	layers := snapshot(g.Layers)
	chain := g.Chains[e]
	for _, v := range chain[1 : len(chain)-1] {
		l := g.Vertices[v].Layer
		rest := slices.DeleteFunc(layers[l], func(w int) bool { return w == v })
		if right {
			layers[l] = append(rest, v)
		} else {
			layers[l] = append([]int{v}, rest...)
		}
	}
	return layers
}

// run runs the sweeps from g's seed, the first one downward, and when
// crossings remain again from the seed, the first one upward, whose best
// replaces the first run's only with fewer crossings. It returns the best
// ordering, its crossings and the sweeps run.
func run(ctx context.Context, g *lgraph.Graph, sweeps int) ([][]int, int, int) {
	best, crossings, _, ran := minimize(ctx, g, sweeps, false)
	if crossings > 0 {
		up, c, _, r := minimize(ctx, g, sweeps, true)
		ran += r
		if c < crossings {
			best, crossings = up, c
		}
	}
	return best, crossings, ran
}

// Seed reorders every layer of g from a previous layout's order (S13): the
// vertices with a previous index (prev[v] >= 0) keep the slots they hold
// and are sorted among themselves by that index, ties in their current
// order; a vertex of a band (lgraph.Graph.Bands) only among its band's.
// The others keep their slots. It returns how many vertices it seeded.
func Seed(g *lgraph.Graph, prev []int) int {
	seeded := 0
	for _, layer := range g.Layers {
		var bands []int
		slots := map[int][]int{}
		for i, v := range layer {
			if prev[v] < 0 {
				continue
			}
			b := -1
			if g.Bands != nil {
				b = g.Bands[v]
			}
			if _, ok := slots[b]; !ok {
				bands = append(bands, b)
			}
			slots[b] = append(slots[b], i)
		}
		for _, b := range bands {
			vs := make([]int, len(slots[b]))
			for k, i := range slots[b] {
				vs[k] = layer[i]
			}
			slices.SortStableFunc(vs, func(a, c int) int { return cmp.Compare(prev[a], prev[c]) })
			for k, i := range slots[b] {
				layer[i] = vs[k]
			}
			seeded += len(vs)
		}
	}
	return seeded
}

// minimize runs the sweeps from g's seed, the first one downward, or
// upward when upFirst, and returns the best ordering, its crossings, its
// distance from the seed and the sweeps run. A done ctx stops the sweeps
// before the next one.
func minimize(ctx context.Context, g *lgraph.Graph, sweeps int, upFirst bool) ([][]int, int, int, int) {
	work := *g
	work.Layers = snapshot(g.Layers)
	s := newSweeper(&work)
	seed := slices.Clone(s.at)
	best, bestCrossings, bestDistance := snapshot(work.Layers), work.Crossings(), 0
	ran := 0
	for ; ran < sweeps && bestCrossings > 0 && ctx.Err() == nil; ran++ {
		if (ran%2 == 0) != upFirst {
			for l := 1; l < len(work.Layers); l++ {
				s.median(l, s.up, seed)
			}
		} else {
			for l := len(work.Layers) - 2; l >= 0; l-- {
				s.median(l, s.down, seed)
			}
		}
		s.transpose(ctx)
		crossings, dist := work.Crossings(), distance(work.Layers, seed)
		if crossings < bestCrossings || (crossings == bestCrossings && dist < bestDistance) {
			best, bestCrossings, bestDistance = snapshot(work.Layers), crossings, dist
		}
	}
	return best, bestCrossings, bestDistance, ran
}

// sweeper holds the state of one minimization.
type sweeper struct {
	g        *lgraph.Graph
	up, down [][]nbr     // each vertex's chain neighbors in the layer above and below
	at       []int       // each vertex's index in its layer
	band     []int       // per vertex: its band (lgraph.Graph.Bands), -1 when free
	ends     [][]sideEnd // per vertex: its ends the loop transposition counts at a side, in edge order
}

// nbr is a chain neighbor w along edge e, with the shifts of e's ends at
// the vertex and at w (lgraph.Graph.Shift); loop marks a hop of a
// reversed chain (S2), and selfSide and otherSide an end at the vertex and
// at w that the loop transposition counts at a side
// (lgraph.Graph.CounterFlow).
type nbr struct {
	w, e                int
	self, other         float64
	loop                bool
	selfSide, otherSide bool
}

func newSweeper(g *lgraph.Graph) *sweeper {
	s := &sweeper{
		g: g, up: make([][]nbr, len(g.Vertices)), down: make([][]nbr, len(g.Vertices)),
		ends: make([][]sideEnd, len(g.Vertices)),
	}
	for _, h := range g.Hops() {
		upper, lower := g.Shift(h.Edge, h.Upper), g.Shift(h.Edge, h.Lower)
		loop := g.Reversed != nil && g.Reversed[h.Edge]
		su, sl := g.CounterFlow(h.Edge, h.Upper), g.CounterFlow(h.Edge, h.Lower)
		s.up[h.Lower] = append(s.up[h.Lower], nbr{h.Upper, h.Edge, lower, upper, loop, sl, su})
		s.down[h.Upper] = append(s.down[h.Upper], nbr{h.Lower, h.Edge, upper, lower, loop, su, sl})
		if su {
			s.ends[h.Upper] = append(s.ends[h.Upper], sideEnd{e: h.Edge, w: h.Lower, below: true})
		}
		if sl {
			s.ends[h.Lower] = append(s.ends[h.Lower], sideEnd{e: h.Edge, w: h.Upper})
		}
	}
	s.at = g.Index()
	s.band = make([]int, len(g.Vertices))
	for v := range s.band {
		s.band[v] = -1
		if g.Bands != nil {
			s.band[v] = g.Bands[v]
		}
	}
	return s
}

// median sorts layer l by the median position of each vertex's neighbors
// in nbrs, an index plus the shift of the neighbor's end (S9). A vertex
// without neighbors there keeps its own index; ties follow the seed.
func (s *sweeper) median(l int, nbrs [][]nbr, seed []int) {
	layer := s.g.Layers[l]
	if len(layer) < 2 {
		return
	}
	want := make(map[int]float64, len(layer))
	for i, v := range layer {
		positions := make([]float64, 0, len(nbrs[v]))
		for _, n := range nbrs[v] {
			positions = append(positions, float64(s.at[n.w])+n.other)
		}
		want[v] = float64(i)
		if len(positions) > 0 {
			slices.Sort(positions)
			want[v] = median(positions)
		}
	}
	slices.SortStableFunc(layer, func(a, b int) int {
		return cmp.Or(cmp.Compare(s.band[a], s.band[b]), cmp.Compare(want[a], want[b]), cmp.Compare(seed[a], seed[b]))
	})
	for i, v := range layer {
		s.at[v] = i
	}
}

// median is the median of sorted positions: the middle one for an odd
// count, the mean for two, and dot's weighted median above that, which
// leans toward the side where the positions pack tighter.
func median(positions []float64) float64 {
	m := len(positions) / 2
	switch {
	case len(positions)%2 == 1:
		return positions[m]
	case len(positions) == 2:
		return (positions[0] + positions[1]) / 2
	}
	left := positions[m-1] - positions[0]
	right := positions[len(positions)-1] - positions[m]
	if left+right == 0 {
		return (positions[m-1] + positions[m]) / 2
	}
	return (positions[m-1]*right + positions[m]*left) / (left + right)
}

// transpose swaps adjacent pairs, the last pair of a layer included,
// wherever that strictly reduces the crossings around the layer; up to
// transposeRounds passes, stopping after one that swaps nothing, or
// before the next once ctx is done.
func (s *sweeper) transpose(ctx context.Context) {
	for range transposeRounds {
		if ctx.Err() != nil {
			return
		}
		improved := false
		for l, layer := range s.g.Layers {
			for i := 0; i+1 < len(layer); i++ {
				if s.band[layer[i]] != s.band[layer[i+1]] {
					continue
				}
				before := s.local(l)
				s.swap(layer, i)
				if s.local(l) < before {
					improved = true
				} else {
					s.swap(layer, i)
				}
			}
		}
		if !improved {
			return
		}
	}
}

func (s *sweeper) swap(layer []int, i int) {
	layer[i], layer[i+1] = layer[i+1], layer[i]
	s.at[layer[i]], s.at[layer[i+1]] = i, i+1
}

// local counts the crossings between layer l and the layers above and
// below it.
func (s *sweeper) local(l int) int {
	total := 0
	for _, nbrs := range [2][][]nbr{s.up, s.down} {
		var spans [][2]float64
		for _, v := range s.g.Layers[l] {
			for _, n := range nbrs[v] {
				spans = append(spans, [2]float64{float64(s.at[v]) + n.self, float64(s.at[n.w]) + n.other})
			}
		}
		total += lgraph.Inversions(spans)
	}
	return total
}

// distance counts the pairs of vertices that layers order opposite to the
// seed, whose entry for a vertex is its seed index in its layer.
func distance(layers [][]int, seed []int) int {
	d := 0
	for _, layer := range layers {
		for i, a := range layer {
			for _, b := range layer[i+1:] {
				if seed[a] > seed[b] {
					d++
				}
			}
		}
	}
	return d
}

func snapshot(layers [][]int) [][]int {
	out := make([][]int, len(layers))
	for l, layer := range layers {
		out[l] = slices.Clone(layer)
	}
	return out
}
