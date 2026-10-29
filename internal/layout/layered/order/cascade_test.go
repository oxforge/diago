package order

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
)

// cascade is a cascade of three decisions linked by their "yes" exits,
// Valid?, Authorized? and In stock?, that declares In stock?'s "no",
// Backorder, before its "yes", Ship: the seed puts Valid?'s and
// Authorized?'s "no" right of their "yes" and In stock?'s left of it.
var cascade = []string{
	"start", "valid:diamond", "authorized:diamond", "stock:diamond", "invalid", "forbidden", "backorder", "ship", "done",
	"start->valid", "valid->authorized", "valid->invalid", "authorized->stock", "authorized->forbidden",
	"stock->ship", "stock->backorder", "ship->done",
}

// TestMinimize_PutsACascadesNoBranchesOnOneSide pins S6's Cascades on one
// side: the seed crosses nothing, and neither does Ship before Backorder,
// so S6 prefers the ordering that puts In stock?'s "no" on the side of
// the two others, moving Backorder beyond Ship, to the seed. It records
// the move and the decisions left off their cascade's side.
func TestMinimize_PutsACascadesNoBranchesOnOneSide(t *testing.T) {
	seed := graph(t, cascade...)
	require.Equal(t, []string{"backorder", "ship"}, ids(seed)[4], "the seed")
	require.Zero(t, seed.Crossings())
	g, got := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{}) }, cascade...)
	assert.Equal(t, [][]string{{"start"}, {"valid"}, {"authorized", "invalid"}, {"stock", "forbidden"}, {"ship", "backorder"}, {"done"}}, ids(g))
	assert.Zero(t, g.Crossings())
	require.Contains(t, got, "cascade_moved")
	moved := got["cascade_moved"]
	assert.Equal(t, []any{"stock", "backorder", 1.0, 0.0, "S6"},
		[]any{moved["node"], moved["moved"], moved["offside_before"], moved["offside"], moved["spec_ref"]})
	assert.Equal(t, []any{1.0, 0.0}, []any{got["order_chosen"]["cascade_moves"], got["order_chosen"]["offside"]})
}

// TestMinimize_LeavesATieThatIsNoCascade is the control: In stock? alone
// is no cascade, the two others being boxes, and neither is the chain of
// Valid? and Authorized? with In stock? a box, its two exits leading
// nowhere; at equal crossings the seed wins, Backorder left of Ship.
func TestMinimize_LeavesATieThatIsNoCascade(t *testing.T) {
	for _, specs := range [][]string{
		slices.Concat([]string{"start", "valid", "authorized", "stock:diamond"}, cascade[4:]),
		slices.Concat([]string{"start", "valid:diamond", "authorized:diamond", "stock"}, cascade[4:]),
	} {
		g, got := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{}) }, specs...)
		assert.Equal(t, []string{"backorder", "ship"}, ids(g)[4], "%v", specs[:4])
		assert.NotContains(t, got, "cascade_moved", "%v", specs[:4])
		assert.Equal(t, []any{0.0, 0.0}, []any{got["order_chosen"]["cascade_moves"], got["order_chosen"]["offside"]}, "%v", specs[:4])
	}
}

// TestMinimize_DecidesTwoCascadesEachOnItsOwn pins that each cascade
// counts against its own side: the first cascade puts two "no" branches
// right and its last left, the second two left and its last right. Each
// moves its last, the first's right and the second's left, so the
// cascades leave on opposite sides, where one side for every cascade
// would have turned the second's first two.
func TestMinimize_DecidesTwoCascadesEachOnItsOwn(t *testing.T) {
	g := graph(t,
		"s1", "v1:diamond", "a1:diamond", "k1:diamond", "i1", "f1", "b1", "sh1", "d1",
		"s2", "v2:diamond", "i2", "a2:diamond", "f2", "k2:diamond", "sh2", "b2", "d2",
		"s1->v1", "v1->a1", "v1->i1", "a1->k1", "a1->f1", "k1->sh1", "k1->b1", "sh1->d1",
		"s2->v2", "v2->a2", "v2->i2", "a2->k2", "a2->f2", "k2->sh2", "k2->b2", "sh2->d2")
	require.Equal(t, [][]string{{"s1", "s2"}, {"v1", "v2"}, {"a1", "i1", "i2", "a2"}, {"k1", "f1", "f2", "k2"}, {"b1", "sh1", "sh2", "b2"}, {"d1", "d2"}}, ids(g), "the seed")
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, [][]string{{"s1", "s2"}, {"v1", "v2"}, {"a1", "i1", "i2", "a2"}, {"k1", "f1", "f2", "k2"}, {"sh1", "b1", "b2", "sh2"}, {"d1", "d2"}}, ids(g))
	assert.Zero(t, g.Crossings())
}

// TestMinimize_ACascadeMoveCostsNoCrossing pins that a cascade move is a
// pure tie-break. In a two-decision cascade a's "no" leaves right and b's
// left, a tie that a's side wins. q, beside b, also feeds b's "no": nb
// beyond c would cross q's wire, and so would c before nb, so the seed
// stays, b's "no" on the other side. Without q, nb moves beyond c.
func TestMinimize_ACascadeMoveCostsNoCrossing(t *testing.T) {
	specs := []string{"q", "a:diamond", "b:diamond", "na", "nb", "c", "d", "a->b", "a->na", "b->c", "b->nb", "c->d", "q->nb"}
	g := build(t, []int{1, 0, 1, 1, 2, 2, 3}, nil, nil, specs...)
	require.Equal(t, [][]string{{"a"}, {"q", "b", "na"}, {"nb", "c"}, {"d"}}, ids(g), "the seed")
	require.Zero(t, g.Crossings())
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, [][]string{{"a"}, {"q", "b", "na"}, {"nb", "c"}, {"d"}}, ids(g))

	g = build(t, []int{0, 1, 1, 2, 2, 3}, nil, nil, specs[1:len(specs)-1]...)
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, [][]string{{"a"}, {"b", "na"}, {"c", "nb"}, {"d"}}, ids(g), "without q")
}

// TestMinimize_TheTextProfileTakesNoCascadeMove pins that the text
// profile takes no cascade move: no stage there holds a decision's main
// line straight under it, so at equal crossings the seed wins, Backorder
// left of Ship, and the record counts In stock?'s "no" off its cascade's
// side.
func TestMinimize_TheTextProfileTakesNoCascadeMove(t *testing.T) {
	g := graph(t, cascade...)
	ctx, buf := layoutdbgtest.Capture()
	g.Layers = Minimize(ctx, g, Options{Text: true})
	assert.Equal(t, []string{"backorder", "ship"}, ids(g)[4])
	assert.Equal(t, []any{0.0, 1.0}, []any{chosen(t, buf)["cascade_moves"], chosen(t, buf)["offside"]})
}

// mainLine is a two-decision cascade whose second decision's main line is
// long: a's "no", na, lies left of its "yes", b, and b's "no", nb, right
// of the first dummy of its "yes", b->merge, with split->out's dummy
// between them, which crosses b->merge once there.
var mainLine = []string{
	"in", "a:diamond", "b:diamond", "in->split", "split->step", "step->join", "a->na", "a->b", "feed->b",
	"join->merge", "b->nb", "b->merge", "merge->out", "split->join", "split->out",
}

// TestMinimize_AMainLineMovesWhenItsNoCannot pins the move of a primary's
// next vertex, a dummy here: nb beyond b->merge's dummy would cross
// split->out twice, where the two crossed once, and the run from it gives
// nb back; b->merge's dummy beyond nb crosses split->out once, a layer
// lower, so the main line moves and both "no" branches leave left, at the
// one crossing. On screen S7 forces the main line's first hop straight
// under b wherever the dummy sits.
func TestMinimize_AMainLineMovesWhenItsNoCannot(t *testing.T) {
	g := graph(t, mainLine...)
	g.Layers = settle(context.Background(), g, Options{}, 0)
	require.Equal(t, []string{"step", "split->join#0@2", "b->merge#0@2", "split->out#0@2", "nb"}, ids(g)[2], "before the cascade moves")
	require.Equal(t, 1, g.Crossings())
	work := *g
	work.Layers = beyond(g, vertex(t, g, "nb"), vertex(t, g, "b->merge#0@2"))
	require.Equal(t, 2, work.Crossings(), "nb beyond the dummy")
	next, c, _ := run(context.Background(), &work, anchoredSweeps)
	work.Layers = next
	require.Equal(t, 1, c)
	require.Equal(t, "nb", ids(&work)[2][len(ids(&work)[2])-1], "the run gives nb back")

	g, got := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{}) }, mainLine...)
	assert.Equal(t, []string{"step", "split->join#0@2", "split->out#0@2", "nb", "b->merge#0@2"}, ids(g)[2])
	assert.Equal(t, 1, g.Crossings())
	assert.Equal(t, []any{"b", "b->merge#0@2", 1.0, 0.0},
		[]any{got["cascade_moved"]["node"], got["cascade_moved"]["moved"], got["cascade_moved"]["offside_before"], got["cascade_moved"]["offside"]})
}

// vertex returns the vertex of g with id.
func vertex(t *testing.T, g *lgraph.Graph, id string) int {
	t.Helper()
	v := slices.IndexFunc(g.Vertices, func(x lgraph.Vertex) bool { return x.ID == id })
	require.GreaterOrEqual(t, v, 0, "no vertex %s", id)
	return v
}

// TestMinimize_MovesNoLongSecondary pins that only a secondary whose first
// hop ends at its node moves: In stock?'s "no" runs two layers down to
// Backorder, so its next vertex is a dummy, right of Ship where the two
// others leave left, and it stays. One layer down, Backorder moves
// beyond Ship.
func TestMinimize_MovesNoLongSecondary(t *testing.T) {
	specs := []string{
		"start", "valid:diamond", "invalid", "authorized:diamond", "forbidden", "stock:diamond", "ship", "done", "backorder",
		"start->valid", "valid->authorized", "valid->invalid", "authorized->stock", "authorized->forbidden",
		"stock->ship", "stock->backorder", "ship->done",
	}
	g := build(t, []int{0, 1, 2, 2, 3, 3, 4, 5, 5}, nil, nil, specs...)
	require.Equal(t, []string{"ship", "stock->backorder#0@4"}, ids(g)[4], "the seed")
	ctx, buf := layoutdbgtest.Capture()
	g.Layers = Minimize(ctx, g, Options{})
	assert.Equal(t, []string{"ship", "stock->backorder#0@4"}, ids(g)[4])
	chosen := chosen(t, buf)
	assert.Equal(t, []any{0.0, 1.0}, []any{chosen["cascade_moves"], chosen["offside"]}, "In stock?'s no stays off its cascade's side")

	g = build(t, []int{0, 1, 2, 2, 3, 3, 4, 5, 4}, nil, nil, specs...)
	require.Equal(t, []string{"ship", "backorder"}, ids(g)[4], "the seed, one layer down")
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, []string{"backorder", "ship"}, ids(g)[4], "one layer down")
}

// chosen returns the order_chosen record buf holds, the last one.
func chosen(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var out map[string]any
	for _, rec := range layoutdbgtest.Records(t, buf) {
		if rec["decision"] == "order_chosen" {
			out = rec
		}
	}
	require.NotNil(t, out, "an order_chosen record")
	return out
}

// TestMinimize_ACascadeMoveKeepsTheBands pins that a cascade move keeps
// every vertex in its band (Bands): w's "no" ends at the terminal t, in a
// band of its own, right of y, which is free, so t cannot move beyond y,
// nor y beyond t, and w's "no" stays off v's side. Free, t moves.
func TestMinimize_ACascadeMoveKeepsTheBands(t *testing.T) {
	specs := []string{"v:diamond", "x", "w:diamond", "y", "t", "z", "v->w", "v->x", "w->y", "w->t", "y->z"}
	layers := []int{0, 1, 1, 2, 2, 3}
	g := build(t, layers, []string{"t"}, nil, specs...)
	require.Equal(t, [][]string{{"v"}, {"x", "w"}, {"y", "t"}, {"z"}}, ids(g), "the seed")
	g.Bands = []int{-1, -1, -1, -1, 0, -1}
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, [][]string{{"v"}, {"x", "w"}, {"y", "t"}, {"z"}}, ids(g), "in a band, t stays")

	g = build(t, layers, []string{"t"}, nil, specs...)
	g.Layers = Minimize(context.Background(), g, Options{})
	assert.Equal(t, [][]string{{"v"}, {"x", "w"}, {"t", "y"}, {"z"}}, ids(g), "free, t moves")
}

// TestMinimize_AnAnchoredLevelKeepsItsCascadesSides pins that a level
// seeded from a previous layout (S13) runs no cascade move: the previous
// order wins the tie.
func TestMinimize_AnAnchoredLevelKeepsItsCascadesSides(t *testing.T) {
	g := graph(t, cascade...)
	g.Layers = Minimize(context.Background(), g, Options{Anchored: true})
	assert.Equal(t, []string{"backorder", "ship"}, ids(g)[4])
}

// TestMinimize_ACascadeIsItsOwnAnchoredOrdering pins S6 and C18.1 with
// cascades: seeded from its own result, as a level anchored on a previous
// layout is, Minimize returns that result unchanged, on random
// flowcharts, each node a box with one exit to a later node or a diamond
// with two, its "no" mostly to a leaf of its own, and the odd back edge,
// so that some take a cascade move.
func TestMinimize_ACascadeIsItsOwnAnchoredOrdering(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 3))
	moved := 0
	for trial := range 300 {
		n := 5 + rng.IntN(10)
		var nodes, edges []string
		for i := range n {
			next := fmt.Sprintf("n%d->n%d", i, i+1+rng.IntN(max(1, min(3, n-1-i))))
			if i == n-1 || rng.IntN(2) == 0 {
				nodes = append(nodes, fmt.Sprintf("n%d", i))
				if i < n-1 {
					edges = append(edges, next)
				}
				continue
			}
			// a decision's "no" ends at a leaf of its own, declared
			// before or after its "yes"
			nodes = append(nodes, fmt.Sprintf("n%d:diamond", i))
			no := fmt.Sprintf("n%d->x%d", i, i)
			if rng.IntN(3) == 0 {
				no = fmt.Sprintf("n%d->n%d", i, i+1+rng.IntN(min(3, n-1-i)))
			}
			if rng.IntN(2) == 0 {
				edges = append(edges, no, next)
			} else {
				edges = append(edges, next, no)
			}
		}
		specs := slices.Concat(nodes, edges)
		if rng.IntN(3) == 0 {
			a := 1 + rng.IntN(n-1)
			specs = append(specs, fmt.Sprintf("n%d->n%d", a, rng.IntN(a)))
		}
		g := graph(t, specs...)
		ctx, buf := layoutdbgtest.Capture()
		g.Layers = Minimize(ctx, g, Options{})
		if chosen(t, buf)["cascade_moves"].(float64) > 0 {
			moved++
		}
		want := slices.Clone(g.Layers)
		for l := range want {
			want[l] = slices.Clone(want[l])
		}
		assert.Equal(t, want, Minimize(context.Background(), g, Options{Anchored: true}), "trial %d: %v", trial, specs)
	}
	assert.Positive(t, moved, "some trial takes a cascade move")
	t.Logf("%d of 300 trials take a cascade move", moved)
}

// longCascade returns a cascade of n decisions, d0 to d(n-1), linked by
// their "yes" exits to a last box, end, each "no" ending at a leaf of its
// own, x0 to x(n-1), declared before or after the next decision at
// random, so the seed puts it left or right of its "yes" and leaves many
// decisions off their cascade's side; and links from leaf to leaf, about
// one for every two decisions, which cross.
func longCascade(n int, rng *rand.Rand) []string {
	nodes, edges, late := []string{"start"}, []string{"start->d0"}, []string{}
	for i := range n {
		yes := fmt.Sprintf("d%d->d%d", i, i+1)
		if i == n-1 {
			yes = fmt.Sprintf("d%d->end", i)
		}
		nodes = append(append(nodes, fmt.Sprintf("d%d:diamond", i)), late...)
		late = []string{fmt.Sprintf("x%d", i)}
		if rng.IntN(2) == 0 {
			nodes, late = append(nodes, late...), nil
		}
		edges = append(edges, yes, fmt.Sprintf("d%d->x%d", i, i))
	}
	for range n / 2 {
		if a, b := rng.IntN(n), rng.IntN(n); a != b {
			edges = append(edges, fmt.Sprintf("x%d->x%d", a, b))
		}
	}
	return slices.Concat(nodes, []string{"end"}, late, edges)
}

// TestMinimize_BoundsTheCascadeMovesSweeps pins S6's budget on the
// cascade moves: a level's moves run at most cascadeSweeps sweeps in all,
// a move tried only while its run, anchoredSweeps each way, fits. On a
// long cascade whose leaves cross, which leaves more decisions off their
// cascade's side than two moves reach, the moves sweep at most that, and
// the level sweeps no more than the text profile's, which takes no
// cascade move, plus the budget and one run after each move taken.
func TestMinimize_BoundsTheCascadeMovesSweeps(t *testing.T) {
	specs := longCascade(60, rand.New(rand.NewPCG(5, 8)))
	_, text := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{Text: true}) }, specs...)
	require.Positive(t, text["order_chosen"]["crossings"], "the leaves cross")
	require.Greater(t, text["order_chosen"]["offside"], 4.0, "more decisions off their side than two moves reach")
	_, got := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{}) }, specs...)
	chosen := got["order_chosen"]
	require.Equal(t, text["order_chosen"]["crossings"], chosen["crossings"], "a cascade move costs no crossing")
	most := text["order_chosen"]["sweeps"].(float64) + cascadeSweeps + chosen["cascade_moves"].(float64)*2*anchoredSweeps
	assert.LessOrEqual(t, chosen["sweeps"], most, "the sweeps beyond the text profile's")
	require.Contains(t, chosen, "cascade_sweeps")
	assert.Positive(t, chosen["cascade_sweeps"], "the level tries a move")
	assert.LessOrEqual(t, chosen["cascade_sweeps"], float64(cascadeSweeps))
}

// TestMinimize_ACascadeWithoutCrossingsTakesEveryMove is the budget's
// control: where no crossing remains a run sweeps nothing, so the budget
// never runs out, and a long cascade with no link between its leaves
// takes every move it needs, every decision ending on its cascade's side.
func TestMinimize_ACascadeWithoutCrossingsTakesEveryMove(t *testing.T) {
	specs := longCascade(40, rand.New(rand.NewPCG(5, 8)))
	specs = slices.DeleteFunc(specs, func(s string) bool { return strings.HasPrefix(s, "x") && strings.Contains(s, "->") })
	_, text := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{Text: true}) }, specs...)
	require.Zero(t, text["order_chosen"]["crossings"])
	off := text["order_chosen"]["offside"].(float64)
	require.Greater(t, off, 4.0, "more decisions off their side than two moves reach")
	_, got := ordered(t, func(ctx context.Context, g *lgraph.Graph) [][]int { return Minimize(ctx, g, Options{}) }, specs...)
	assert.Equal(t, []any{off, 0.0, 0.0}, []any{got["order_chosen"]["cascade_moves"], got["order_chosen"]["offside"], got["order_chosen"]["sweeps"]})
}

// TestCascades pins what S6 counts as a cascade: decisions, each a
// diamond whose two forward exits take S7's primary clause, linked by
// their primaries, two or more; a decision two primaries end at joins
// both chains; and the cascades numbered by their first decision.
func TestCascades(t *testing.T) {
	of := func(g *lgraph.Graph) [][]string {
		ds, count := cascades(g)
		out := make([][]string, count)
		for _, d := range ds {
			out[d.cascade] = append(out[d.cascade], fmt.Sprintf("%s:%s/%s", g.Vertices[d.v].ID, g.Vertices[d.prim].ID, g.Vertices[d.sec].ID))
		}
		return out
	}
	assert.Equal(t, [][]string{{"valid:authorized/invalid", "authorized:stock/forbidden", "stock:ship/backorder"}}, of(graph(t, cascade...)))
	merge := []string{"p:diamond->m:diamond", "p->np", "q:diamond->m", "q->nq", "m->x", "m->nm", "x->y"}
	assert.Equal(t, [][]string{{"p:m/np", "m:x/nm", "q:m/nq"}}, of(graph(t, merge...)), "two primaries end at m")
	two := []string{"a:diamond->b:diamond", "a->na", "b->c", "b->nb", "c->z", "e:diamond->f:diamond", "e->ne", "f->h", "f->nf", "h->z"}
	assert.Equal(t, [][]string{{"a:b/na", "b:c/nb"}, {"e:f/ne", "f:h/nf"}}, of(graph(t, two...)), "two cascades")
	chain := []string{"c:diamond->d:diamond", "c->nc", "d->e:diamond", "d->nd", "e->f", "e->ne", "f->g"}
	require.Len(t, of(graph(t, chain...)), 1)
	back := graph(t, append(chain, "nd->d")...)
	require.True(t, back.Reversed[len(back.Reversed)-1], "nd->d is reversed")
	assert.Empty(t, of(back), "d has a counter-flow end: no decision, and c and e are each alone")
	assert.Empty(t, of(graph(t, "a:diamond->b", "a->c", "b->d")), "a lone decision")
	assert.Empty(t, of(graph(t, "a:diamond->b:diamond", "a->c", "b->d", "b->e", "c->f")), "both of a's exits lead on")
	terminal := []string{"c:diamond->d:diamond", "c->nc", "d->t", "d->n", "t->x"}
	assert.Len(t, of(build(t, []int{0, 1, 1, 2, 2, 3}, nil, nil, terminal...)), 1)
	assert.Empty(t, of(build(t, []int{0, 1, 1, 2, 2, 3}, []string{"t"}, nil, terminal...)), "a terminal never leads on")
}

// TestOffside pins a cascade's side: the side most of its secondaries
// lie on, of their primaries' next vertices, or on a tie its first
// decision's.
func TestOffside(t *testing.T) {
	// vertex 2i is decision i's primary's next vertex, 2i+1 its
	// secondary's; at puts the secondary right of the primary or left
	right, left := []int{0, 1}, []int{1, 0}
	at := func(sides ...[]int) []int { return slices.Concat(sides...) }
	ds := func(cascades ...int) []decision {
		out := make([]decision, len(cascades))
		for i, c := range cascades {
			out[i] = decision{prim: 2 * i, sec: 2*i + 1, cascade: c}
		}
		return out
	}
	assert.Equal(t, []int{2}, offside(ds(0, 0, 0), 1, at(right, right, left)), "most lie right")
	assert.Equal(t, []int{1}, offside(ds(0, 0), 1, at(right, left)), "a tie: the first's side")
	assert.Equal(t, []int{1}, offside(ds(0, 0), 1, at(left, right)), "a tie: the first's side")
	assert.Empty(t, offside(ds(0, 0, 1, 1), 2, at(right, right, left, left)), "each cascade its own side")
	assert.Equal(t, []int{0, 3}, offside(ds(0, 0, 0, 1, 1, 1), 2, at(left, right, right, right, left, left)))
}

// TestOneSide_TakesNoRunWithFewerCrossings pins that a cascade move is a
// pure tie-break: beside the cascade, p and q's wires cross in this
// order, a crossing any run takes away. Backorder beyond Ship ties, and
// its run crosses nothing at all, fewer than the order oneSide starts
// from: oneSide takes neither move. Without the crossing it moves
// Backorder.
func TestOneSide_TakesNoRunWithFewerCrossings(t *testing.T) {
	g := graph(t, slices.Concat(cascade[:9], []string{"p", "q", "s", "r"}, cascade[9:], []string{"p->r", "q->s"})...)
	require.Equal(t, []string{"valid", "s", "r"}, ids(g)[1], "r right of s")
	require.Equal(t, 1, g.Crossings(), "p->r crosses q->s")
	got, c, _, moved := oneSide(context.Background(), g, 1, cascadeSweeps)
	assert.False(t, moved)
	assert.Equal(t, g.Layers, got)
	assert.Equal(t, 1, c)

	setLayers(t, g, [][]string{{"start", "p", "q"}, {"valid", "r", "s"}, {"authorized", "invalid"}, {"stock", "forbidden"}, {"backorder", "ship"}, {"done"}})
	require.Zero(t, g.Crossings())
	got, c, _, moved = oneSide(context.Background(), g, 0, cascadeSweeps)
	require.True(t, moved, "without the crossing")
	g.Layers = got
	assert.Equal(t, []string{"ship", "backorder"}, ids(g)[4])
	assert.Zero(t, c)
}

// TestOneSide_StopsWhenItsBudgetRunsOut pins the check before each
// cascade move: a move is tried only while its run's most sweeps,
// anchoredSweeps each way, fit in the budget, so one sweep short oneSide
// tries none and returns g's order, though with the run's sweeps it
// moves Backorder.
func TestOneSide_StopsWhenItsBudgetRunsOut(t *testing.T) {
	g := graph(t, cascade...)
	_, _, _, moved := oneSide(context.Background(), g, 0, 2*anchoredSweeps)
	require.True(t, moved, "the run's sweeps fit: oneSide moves Backorder")
	got, c, ran, moved := oneSide(context.Background(), g, 0, 2*anchoredSweeps-1)
	assert.False(t, moved)
	assert.Equal(t, g.Layers, got)
	assert.Zero(t, c)
	assert.Zero(t, ran)
}

// TestOneSide_StopsWhenTheContextIsDone pins the check before each cascade
// move: done, oneSide tries none and returns g's order, though a live one
// moves Backorder.
func TestOneSide_StopsWhenTheContextIsDone(t *testing.T) {
	g := graph(t, cascade...)
	_, _, _, moved := oneSide(context.Background(), g, 0, cascadeSweeps)
	require.True(t, moved, "a live context moves Backorder")
	got, c, ran, moved := oneSide(&lgraphtest.Countdown{Context: context.Background()}, g, 0, cascadeSweeps)
	assert.False(t, moved)
	assert.Equal(t, g.Layers, got)
	assert.Zero(t, c)
	assert.Zero(t, ran)
}
