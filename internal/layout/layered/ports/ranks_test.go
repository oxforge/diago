package ports

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/layered/cycle"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/rank"
	"github.com/oxforge/diago/internal/model"
)

// graph duplicates order_test's helper because it cannot move into lgraphtest (cycle and rank's internal tests import lgraphtest: an import cycle).
func graph(t *testing.T, specs ...string) *lgraph.Graph {
	t.Helper()
	lv := lgraphtest.Level(t, specs...)
	reversed := cycle.Break(context.Background(), lv, nil)
	g, err := lgraph.Build(lv, rank.Assign(context.Background(), lv, reversed, nil), reversed, 8)
	require.NoError(t, err)
	return g
}

func TestRanks_OutFaceFollowsTheNextLayer(t *testing.T) {
	g := graph(t, "p->a", "p->b")
	g.Layers[1] = []int{2, 1} // b left of a
	r := Ranks(g, nil)
	assert.Equal(t, Rank{At: 1, Of: 2}, r[0][Head], "p->a lands right")
	assert.Equal(t, Rank{At: 0, Of: 2}, r[1][Head], "p->b lands left")
	assert.Equal(t, Rank{At: 0, Of: 1}, r[0][Tail])
}

func TestRanks_InFaceFollowsThePreviousLayer(t *testing.T) {
	g := graph(t, "a->t", "b->t")
	g.Layers[0] = []int{2, 0} // b left of a
	r := Ranks(g, nil)
	assert.Equal(t, Rank{At: 1, Of: 2}, r[0][Tail])
	assert.Equal(t, Rank{At: 0, Of: 2}, r[1][Tail])
}

func TestRanks_TiesGoByEdgeOrder(t *testing.T) {
	g := graph(t, "p->a", "p->a")
	r := Ranks(g, nil)
	assert.Equal(t, Rank{At: 0, Of: 2}, r[0][Head])
	assert.Equal(t, Rank{At: 1, Of: 2}, r[1][Head])
}

func TestRanks_ABundleFollowsItsFarAnchors(t *testing.T) {
	// three edges into one group, anchored right, left and middle on its face
	g := graph(t, "p->g", "p->g", "p->g")
	for e, at := range []float64{40, -40, 0} {
		g.Level.Edges[e].Anchor[1] = lgraph.Anchor{On: true, At: at}
	}
	r := Ranks(g, nil)
	assert.Equal(t, Rank{At: 2, Of: 3}, r[0][Head], "the right anchor's edge leaves right")
	assert.Equal(t, Rank{At: 0, Of: 3}, r[1][Head])
	assert.Equal(t, Rank{At: 1, Of: 3}, r[2][Head])
	assert.Equal(t, Rank{Anchored: true, Fixed: 40}, r[0][Tail], "an anchored end keeps its anchor")

	// and the other way: out of a group, into one node's in-face
	g = graph(t, "g->q", "g->q")
	g.Level.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: 25}
	g.Level.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: -25}
	r = Ranks(g, nil)
	assert.Equal(t, Rank{At: 1, Of: 2}, r[0][Tail])
	assert.Equal(t, Rank{At: 0, Of: 2}, r[1][Tail])
}

func TestRanks_ALongEdgeRanksByItsDummy(t *testing.T) {
	g := graph(t, "a->b", "b->c", "a->c")
	r := Ranks(g, nil)
	assert.Equal(t, Rank{At: 0, Of: 2}, r[0][Head], "b sits left of the dummy")
	assert.Equal(t, Rank{At: 1, Of: 2}, r[2][Head])
	assert.Equal(t, Rank{At: 1, Of: 2}, r[2][Tail], "the dummy sits right of b above c")
}

func TestRanks_SideEndsTakeNoSlot(t *testing.T) {
	g := graph(t, "p->a", "p->b", "p->c")
	side := make([][2]Vertex, len(g.Level.Edges))
	side[1][Head] = Left
	r := Ranks(g, side)
	assert.Equal(t, Rank{}, r[1][Head])
	assert.Equal(t, Rank{At: 0, Of: 2}, r[0][Head])
	assert.Equal(t, Rank{At: 1, Of: 2}, r[2][Head])
}

func TestRanks_SelfLoopsHaveNoSlot(t *testing.T) {
	g := graph(t, "a->a", "a->b")
	r := Ranks(g, nil)
	assert.Equal(t, [2]Rank{}, r[0])
	assert.Equal(t, Rank{At: 0, Of: 1}, r[1][Head])
}

func TestRank_Offset(t *testing.T) {
	s := Span{Lo: -60, Hi: 60}
	assert.Equal(t, 0.0, Rank{}.Offset(s))
	assert.Equal(t, -20.0, Rank{At: 0, Of: 2}.Offset(s))
	assert.Equal(t, 20.0, Rank{At: 1, Of: 2}.Offset(s))
}

// TestRanks_AnchoredEndTakesItsAnchor pins S8: an end anchored on a group's
// face takes its anchor and no slot, and the face's other ends spread
// without it.
func TestRanks_AnchoredEndTakesItsAnchor(t *testing.T) {
	g := graph(t, "p->a", "p->b")
	g.Level.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: -30}
	r := Ranks(g, nil)
	assert.Equal(t, Rank{Anchored: true, Fixed: -30}, r[0][Head])
	assert.Equal(t, Rank{At: 0, Of: 1}, r[1][Head], "p->b alone on the spread")
	assert.Equal(t, -30.0, r[0][Head].Offset(Span{Lo: -40, Hi: 40}))
}

func TestLoopOut(t *testing.T) {
	// three loops nest, the first outermost, each InLaneGap inside the one
	// before it; in the text profile every one runs half a cell farther
	// out, on a cell's middle, as a side column (S8, Self-loops)
	for j, want := range []float64{36, 28, 20} {
		assert.Equal(t, want, LoopOut(20, 8, j, make([]lgraph.LoopRoom, 3), false), "screen, loop %d", j)
	}
	for j, want := range []float64{7.5, 5.5, 3.5} {
		assert.Equal(t, want, LoopOut(3, 2, j, make([]lgraph.LoopRoom, 3), true), "text, loop %d", j)
	}
	assert.Equal(t, Reach(2, true), LoopOut(2, 1, 0, make([]lgraph.LoopRoom, 1), true), "a lone loop runs where a side column does")
	// a labelled loop's room for its label: the loop outside it runs the
	// room outside it instead of InLaneGap, never less; the outermost
	// loop's room moves no loop
	for j, want := range []float64{20 + 8 + 38, 20 + 8, 20} {
		assert.Equal(t, want, LoopOut(20, 8, j, []lgraph.LoopRoom{{Across: 38}, {Across: 38}, {}}, false), "the middle loop labelled, loop %d", j)
	}
	assert.Equal(t, 20+8.0, LoopOut(20, 8, 0, []lgraph.LoopRoom{{}, {Across: 5}}, false), "a room under InLaneGap keeps InLaneGap")
	assert.Equal(t, 8.0, LoopStep(8, 0), "an unlabelled loop's step")
	assert.Equal(t, 38.0, LoopStep(8, 38), "a labelled one's")
}

// TestRanks_ATieGoesByTheSideItsFarEndAttachesAt pins S8's ports in the
// second pass: of a bundle of one-hop edges between the same two vertices,
// an end whose far end attaches at the far node's left side ranks first and
// one whose far end attaches at its right side last, where their wires run,
// before edge order, which still orders the ends whose far ends attach at
// the same side; the far ends take no slot.
func TestRanks_ATieGoesByTheSideItsFarEndAttachesAt(t *testing.T) {
	g := graph(t, "p->a", "p->a", "p->a")
	side := make([][2]Vertex, len(g.Level.Edges))
	side[0][Tail] = Right
	side[2][Tail] = Left
	r := Ranks(g, side)
	assert.Equal(t, Rank{At: 2, Of: 3}, r[0][Head], "its far end at a's right side: last")
	assert.Equal(t, Rank{At: 1, Of: 3}, r[1][Head])
	assert.Equal(t, Rank{At: 0, Of: 3}, r[2][Head], "its far end at a's left side: first")
	assert.Equal(t, Rank{At: 0, Of: 1}, r[1][Tail], "the one end left on a's face")

	// and the other way: the far ends on p, the ends on a's face
	side = make([][2]Vertex, len(g.Level.Edges))
	side[1][Head] = Left
	r = Ranks(g, side)
	assert.Equal(t, Rank{At: 1, Of: 3}, r[0][Tail])
	assert.Equal(t, Rank{At: 0, Of: 3}, r[1][Tail], "its far end at p's left side: first")
	assert.Equal(t, Rank{At: 2, Of: 3}, r[2][Tail])

	// two far ends at the same side tie there too and go by edge order
	side = make([][2]Vertex, len(g.Level.Edges))
	side[1][Tail], side[2][Tail] = Left, Left
	r = Ranks(g, side)
	assert.Equal(t, Rank{At: 0, Of: 3}, r[1][Head], "its far end at a's left side, the earlier edge: first")
	assert.Equal(t, Rank{At: 1, Of: 3}, r[2][Head], "its far end at a's left side too, the later edge: after it")
	assert.Equal(t, Rank{At: 2, Of: 3}, r[0][Head], "its far end on a's face: after both")
	side = make([][2]Vertex, len(g.Level.Edges))
	side[0][Tail], side[1][Tail] = Right, Right
	r = Ranks(g, side)
	assert.Equal(t, Rank{At: 0, Of: 3}, r[2][Head], "its far end on a's face: before both")
	assert.Equal(t, Rank{At: 1, Of: 3}, r[0][Head], "its far end at a's right side, the earlier edge")
	assert.Equal(t, Rank{At: 2, Of: 3}, r[1][Head], "its far end at a's right side too, the later edge: last")
}

// TestRanks_PortsPastAHeldGapMovePastIt pins S8 (Label room): on a face
// whose node grew for a label's room (lgraph.Node.Held), the ends right
// of the first end that keeps room across the flow and has a port right
// of it are marked Past, and their ports move right by the growth, the
// others keeping the pitch of the span less it. The controls: the held
// end last on its face, whose right side holds no port, marks nothing;
// and no end keeps room.
func TestRanks_PortsPastAHeldGapMovePastIt(t *testing.T) {
	g := graph(t, "a->b", "a->c", "a->d")
	g.Level.Edges[1].Hold.Across = [2]float64{30, 0} // a->c, at its From end
	g.Level.Nodes[0].W, g.Level.Nodes[0].Held[Head] = 90, 10
	r := Ranks(g, nil)
	assert.Equal(t, []Rank{{At: 0, Of: 3}, {At: 1, Of: 3}, {At: 2, Of: 3, Past: true}}, []Rank{r[0][Head], r[1][Head], r[2][Head]})
	_, out := FacesOf(g.Level.Nodes[0], 0, false)
	var at []float64
	for e := range 3 {
		at = append(at, r[e][Head].Offset(out))
	}
	assert.InDeltaSlice(t, []float64{-25, -5, 25}, at, 1e-9, "a pitch of 20 over the 80 the span had, the held gap 30")

	g.Level.Edges[1].Hold.Across = [2]float64{}
	g.Level.Edges[2].Hold.Across = [2]float64{30, 0} // a->d, last on its face
	r = Ranks(g, nil)
	assert.False(t, r[0][Head].Past || r[1][Head].Past || r[2][Head].Past, "control: no port right of the held end")

	g.Level.Edges[2].Hold.Across = [2]float64{}
	r = Ranks(g, nil)
	assert.False(t, r[0][Head].Past || r[1][Head].Past || r[2][Head].Past, "control: no end keeps room")
}

// TestRanks_AHeldGapLeftWithNoPortRightOfItStaysBlankAtTheHighEnd pins S8
// (Label room) on the second pass (Second pass): where the router
// attaches the held end's right neighbour at a side, that end takes no
// slot, so the held end a->c is last on a's face and marks nothing Past,
// and the face's two ports spread over the span less the growth, which
// stays blank at the face's high end: the gap right of a->c's port is the
// margin plus the growth, more than the room a->c keeps across, so no
// port lies on its label's side. The control: the first pass, a->d on
// the face and Past.
func TestRanks_AHeldGapLeftWithNoPortRightOfItStaysBlankAtTheHighEnd(t *testing.T) {
	g := graph(t, "a->b", "a->c", "a->d")
	g.Level.Edges[1].Hold.Across = [2]float64{30, 0} // a->c, at its From end
	g.Level.Nodes[0].W, g.Level.Nodes[0].Held[Head] = 90, 10
	_, out := FacesOf(g.Level.Nodes[0], 0, false)
	r := Ranks(g, nil)
	assert.True(t, r[2][Head].Past, "control: the first pass, a->d past the held gap")

	side := make([][2]Vertex, len(g.Level.Edges))
	side[2][Head] = Right
	r = Ranks(g, side)
	assert.Equal(t, []Rank{{At: 0, Of: 2}, {At: 1, Of: 2}}, []Rank{r[0][Head], r[1][Head]}, "a->d attached at a's side: no slot, nothing Past")
	lo, held := r[0][Head].Offset(out), r[1][Head].Offset(out)
	margin := 80.0 / 3 // the span less the growth, over three parts
	assert.InDelta(t, out.Lo+margin, lo, 1e-9)
	assert.InDelta(t, out.Lo+2*margin, held, 1e-9)
	assert.InDelta(t, margin+10, out.Hi-held, 1e-9, "the growth blank at the high end, right of the held end's port")
	assert.Greater(t, out.Hi-held, 30.0, "more than the room it keeps across")
}

// TestRanks_ALabelledFansGapsShiftThePortsPastThem pins S8 (Shape ports)
// in the text profile: on a face whose node grew for a labelled fan's
// gaps (lgraph.Node.Gaps), each port moves right by the growth of the gaps
// right of every port left of it (lgraph.Edge.Gap), plus half of what the
// node grew by beyond the face's own gaps, rounded down to a whole cell,
// and spreads over the span less that growth: a's out-face grew 5 cells,
// 3 right of a->b's port and 2 right of a->c's, so its three ports keep
// the spread of a 9-cell face, 2 cells apart, plus 0, 3 and 5; b's
// in-face, whose node grew 5 cells for no gap of its own, centers its lone
// port on the node (2 cells right of the 9-cell face's middle cell,
// rounded down). The control: no growth shifts nothing.
func TestRanks_ALabelledFansGapsShiftThePortsPastThem(t *testing.T) {
	g := graph(t, "a->b", "a->c", "a->d")
	g.Level.Nodes[0].W, g.Level.Nodes[0].Gaps = 14, 5
	g.Level.Edges[0].Gap[Head], g.Level.Edges[1].Gap[Head] = 3, 2
	r := Ranks(g, nil)
	assert.Equal(t, []float64{0, 3, 5}, []float64{r[0][Head].Shift, r[1][Head].Shift, r[2][Head].Shift})
	_, out := FacesOf(g.Level.Nodes[0], model.Down, true)
	var at []float64
	for e := range 3 {
		at = append(at, r[e][Head].Offset(out))
	}
	plain, _ := Faces(model.ShapeRect, 9, 3, model.Down, true)
	want := []float64{-7 + 4.5 + plain.At(0, 3), -7 + 4.5 + plain.At(1, 3) + 3, -7 + 4.5 + plain.At(2, 3) + 5}
	assert.InDeltaSlice(t, want, at, 1e-9, "the 9-cell spread, then the gaps")

	g.Level.Nodes[1].W, g.Level.Nodes[1].Gaps = 14, 5
	r = Ranks(g, nil)
	assert.Equal(t, 2.0, r[0][Tail].Shift, "a face with no gap of its own centers on its node")

	g.Level.Nodes[0].Gaps, g.Level.Nodes[1].Gaps = 0, 0
	r = Ranks(g, nil)
	assert.Equal(t, 0.0, r[0][Head].Shift+r[1][Head].Shift+r[2][Head].Shift+r[0][Tail].Shift, "control: no growth")
}
