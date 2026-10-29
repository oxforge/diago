package order

import (
	"context"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// decision is a diamond of a cascade (S6, Cascades on one side): its
// vertex, the next vertices of its primary and its secondary exit, in the
// layer below it, and its cascade's index.
type decision struct {
	v, prim, sec, cascade int
}

// cascades returns the decisions of g's cascades in vertex order, and how
// many cascades there are, numbered in order of their first decision (S6,
// Cascades on one side). A decision is a diamond node with no
// counter-flow end and exactly two forward exits of which exactly one
// leads on, its primary: the node its edge ends at has a forward chain of
// its own, a terminal never (S7, the primary clause). A cascade is two or
// more decisions linked by their primaries, each one's primary ending at
// the next; a decision two primaries end at joins both chains in one
// cascade.
func cascades(g *lgraph.Graph) ([]decision, int) {
	nodes := len(g.Level.Nodes)
	counter := make([]bool, nodes)
	leads := make([]bool, nodes)
	exits := make([][]int, nodes)
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		if g.Reversed != nil && g.Reversed[e] {
			for _, v := range [2]int{chain[0], chain[len(chain)-1]} {
				if !g.Dummy(v) {
					counter[v] = true
				}
			}
			continue
		}
		leads[chain[0]] = !g.IsTerminal(chain[0])
		exits[chain[0]] = append(exits[chain[0]], e)
	}
	var found []decision
	var primaries []int         // per decision found: its primary's edge
	index := make([]int, nodes) // per node: its decision's index in found, or -1
	for v := range nodes {
		index[v] = -1
		n := g.Level.Nodes[v]
		if n.Shape != model.ShapeDiamond || n.Group || n.Terminal || counter[v] || len(exits[v]) != 2 {
			continue
		}
		p, s := exits[v][0], exits[v][1]
		on := func(e int) bool { c := g.Chains[e]; return leads[c[len(c)-1]] }
		if on(p) == on(s) {
			continue
		}
		if on(s) {
			p, s = s, p
		}
		index[v] = len(found)
		found = append(found, decision{v: v, prim: g.Chains[p][1], sec: g.Chains[s][1], cascade: -1})
		primaries = append(primaries, p)
	}
	root := make([]int, len(found))
	for i := range root {
		root[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if root[i] != i {
			root[i] = find(root[i])
		}
		return root[i]
	}
	for i, p := range primaries {
		c := g.Chains[p]
		if j := index[c[len(c)-1]]; j >= 0 {
			a, b := find(i), find(j)
			root[max(a, b)] = min(a, b)
		}
	}
	size := make([]int, len(found))
	for i := range found {
		size[find(i)]++
	}
	number := map[int]int{}
	var out []decision
	for i, d := range found {
		r := find(i)
		if size[r] < 2 {
			continue
		}
		if _, ok := number[r]; !ok {
			number[r] = len(number)
		}
		d.cascade = number[r]
		out = append(out, d)
	}
	return out, len(number)
}

// offside returns the decisions of ds, by index in vertex order, whose
// secondaries lie off their cascade's side in the order at (each vertex's
// index in its layer), a secondary lying on the side of its primary that
// its next vertex lies on: a cascade's side is the one most of its
// secondaries lie on, or on a tie the one its first decision's does.
func offside(ds []decision, count int, at []int) []int {
	right := func(d decision) bool { return at[d.sec] > at[d.prim] }
	votes := make([][2]int, count)
	first := make([]int, count)
	for i := range first {
		first[i] = -1
	}
	for i, d := range ds {
		k := 0
		if right(d) {
			k = 1
		}
		votes[d.cascade][k]++
		if first[d.cascade] < 0 {
			first[d.cascade] = i
		}
	}
	var off []int
	for i, d := range ds {
		v := votes[d.cascade]
		if right(d) != (v[1] > v[0] || (v[1] == v[0] && right(ds[first[d.cascade]]))) {
			off = append(off, i)
		}
	}
	return off
}

// oneSide tries S6's cascade moves on g's order (Cascades on one side), a
// screen layout's: each decision off its cascade's side (offside), in
// vertex order, whose secondary's next vertex is a node of the same band
// as its primary's (Bands), has that vertex moved to just beyond the
// primary's, then the primary's, a dummy too, to just beyond it (S7
// forces a primary's first hop straight under its diamond whatever its
// length), and each ordering seeds a run of anchoredSweeps, a move tried
// only while its run's most sweeps, anchoredSweeps each way, fit in
// budget less the sweeps run so far (cascadeSweeps). It returns the first
// run's best with as many crossings as crossings, no more vertices
// enclosed (Loops kept together), no more side-aware crossings
// (Side-aware crossings) and fewer decisions off their cascade's side,
// with its crossings, the sweeps run and true; or g's order, crossings,
// the sweeps run and false when none has, when the budget runs out, or
// when ctx is done before the next move. A run with fewer crossings is
// not taken either: the move is a pure tie-break.
func oneSide(ctx context.Context, g *lgraph.Graph, crossings, budget int) ([][]int, int, int, bool) {
	ds, count := cascades(g)
	if count == 0 {
		return g.Layers, crossings, 0, false
	}
	s := newSweeper(g)
	off := offside(ds, count, s.at)
	if len(off) == 0 {
		return g.Layers, crossings, 0, false
	}
	enclosed, sided := s.enclosed(), s.sidedTotal()
	ran := 0
	for _, i := range off {
		d := ds[i]
		if g.Dummy(d.sec) || s.band[d.sec] != s.band[d.prim] {
			continue
		}
		for _, mv := range [2][2]int{{d.sec, d.prim}, {d.prim, d.sec}} {
			if ctx.Err() != nil || ran+2*anchoredSweeps > budget {
				return g.Layers, crossings, ran, false
			}
			work := *g
			work.Layers = beyond(g, mv[0], mv[1])
			next, c, r := run(ctx, &work, anchoredSweeps)
			ran += r
			if c != crossings {
				continue
			}
			work.Layers = next
			t := newSweeper(&work)
			n := len(offside(ds, count, t.at))
			if n < len(off) && t.enclosed() <= enclosed && t.sidedTotal() <= sided {
				layoutdbg.Decision(ctx, "cascade_moved",
					"phase", "order", "module", "diago", "spec_ref", "S6",
					"node", g.Vertices[d.v].ID, "moved", g.Vertices[mv[0]].ID, "offside_before", len(off), "offside", n)
				return next, c, ran, true
			}
		}
	}
	return g.Layers, crossings, ran, false
}

// beyond returns g's layers with vertex v moved to just beyond vertex w,
// in their layer: right after w when v lay left of it, else right before.
func beyond(g *lgraph.Graph, v, w int) [][]int {
	layers := snapshot(g.Layers)
	l := g.Vertices[v].Layer
	left := slices.Index(layers[l], v) < slices.Index(layers[l], w)
	layer := slices.DeleteFunc(layers[l], func(u int) bool { return u == v })
	k := slices.Index(layer, w)
	if left {
		k++
	}
	layers[l] = slices.Insert(layer, k, v)
	return layers
}

// sidedTotal counts the crossings between every two adjacent layers as
// sided does, each gap once: sided counts a gap from either layer.
func (s *sweeper) sidedTotal() int {
	total := 0
	for l := range s.g.Layers {
		total += s.sided(l)
	}
	return total / 2
}

// offsideOf counts the decisions that layers leaves off their cascade's
// side (offside), g's cascades read off g.
func offsideOf(g *lgraph.Graph, layers [][]int) int {
	ds, count := cascades(g)
	if count == 0 {
		return 0
	}
	work := *g
	work.Layers = layers
	return len(offside(ds, count, work.Index()))
}
