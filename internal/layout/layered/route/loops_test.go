package route

import (
	"math"
	"testing"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRoute_ASelfLoopJoinsASideRail pins S8's side attachments: a pinned
// node's self-loop that shares a side vertex with another end is on its
// side rail. Counter-flow ends hold both of m's side vertices, so its loop
// takes the right one (240), with m->t's end, whose column would move out
// over its dummy (265), 5 px from the loop's column Reach out (260): it
// stays on the loop's column and rises past the loop's lane, its dummy
// and t's in-port coming onto it (Stops).
func TestRoute_ASelfLoopJoinsASideRail(t *testing.T) {
	lv := lgraphtest.Level(t, "s", "m:diamond->m", "m->t", "m->s")
	// layers: s and t 0, m 2; m->t and m->s reversed, each through a dummy
	g, err := lgraph.Build(lv, []int{0, 2, 0}, []bool{false, true, true}, 8)
	require.NoError(t, err)
	_, route := routed(t, g, screen, map[string]float64{"s": 100, "m->s#0@1": 100, "m->t#0@1": 265, "t": 265, "m": 200})
	assertRoute(t, pts(240, 148, 260, 148, 260, 104, 200, 104, 200, 128), route("m->m#0"))
	assertRoute(t, pts(240, 148, 260, 148, 260, 40), route("m->t#0"))
	assertRoute(t, pts(160, 148, 100, 148, 100, 40), route("m->s#0"))
}

// TestRoute_ALoopedSideRailStaysReachOut pins S8's ports on a side rail
// that a self-loop runs on: the loop rises along the column Reach out, so
// the rail does not move. m->t's end shares m's right vertex with m's
// loop (TestRoute_ASelfLoopJoinsASideRail), on the column 260, 6 px from
// q->w's dummy column (266) in the channel above m: it stays there.
func TestRoute_ALoopedSideRailStaysReachOut(t *testing.T) {
	lv := lgraphtest.Level(t, "s", "m:diamond->m", "m->s", "m->t", "q->w")
	lv.Nodes[2].W, lv.Nodes[3].W = 10, 10 // t, q
	// layers: s, t and q 0, the dummies 1, m and w 2; m->s and m->t reversed
	g, err := lgraph.Build(lv, []int{0, 2, 0, 0, 2}, []bool{false, true, true, false}, 8)
	require.NoError(t, err)
	_, route := routed(t, g, screen, map[string]float64{
		"s": 100, "t": 250, "q": 290, "m->s#0@1": 100, "m->t#0@1": 250, "q->w#0@1": 266, "m": 200, "w": 400,
	})
	mm, mt := route("m->m#0"), route("m->t#0")
	assert.InDelta(t, 260, mm[1].X, 1e-9, "the loop's column: %v", mm)
	assert.Equal(t, model.Point{X: 240, Y: mt[0].Y}, mt[0], "m->t leaves m's right vertex: %v", mt)
	assert.InDelta(t, 260, mt[1].X, 1e-9, "m->t's column, the loop's: %v", mt)
}

// TestRoute_ALoopedSideRailStaysOffATrunk pins S8's rail join on a side
// rail that a self-loop runs on (Ports, Self-loops): diamond m's loop and
// its two edges into diamond d share its right vertex, the loop's column
// Reach out at 260, d's in-vertex 2.5 px outside it. The rail stays Reach
// out, no rail join logged, and both wires jog into d.
func TestRoute_ALoopedSideRailStaysOffATrunk(t *testing.T) {
	g := graph(t, nil, "m:diamond->a", "m->b", "m->d:diamond", "m->d", "m->m")
	xs := map[string]float64{"m": 200, "a": 20, "b": 200, "d": 262.5}
	_, route := routed(t, g, screen, xs)
	assertRoute(t, pts(240, 20, 260, 20, 260, -24, 200, -24, 200, 0), route("m->m#0"))
	for _, id := range []string{"m->d#0", "m->d#1"} {
		assertRoute(t, pts(240, 20, 260, 20, 260, 64, 262.5, 64, 262.5, 88), route(id))
	}
	for _, r := range logged(t, g, screen, xs, "trunk_joined") {
		assert.NotEqual(t, "rail", r["by"], "no rail joins: %v", r)
	}
}

func TestRoute_ASelfLoopOnARect(t *testing.T) {
	g := graph(t, nil, "a->a", "a->b")
	_, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 100})
	// out a quarter down the right face, Reach outside, back three
	// quarters down
	assertRoute(t, pts(140, 10, 160, 10, 160, 30, 140, 30), route("a->a#0"))
}

// TestRoute_SelfLoopsNestOnTheRightFace pins S8's self-loops: of n loops
// on a node with faces, loop j leaves h/4 + j LaneGap down, runs Reach +
// (n-1-j) InLaneGap outside the right face and returns 3h/4 - j LaneGap
// down, the first in edge order outermost. a is 88 long, the least flow
// extent for its three loops: 8 LaneGaps and two node clearances, so the
// innermost loop's leg is 12 px.
func TestRoute_SelfLoopsNestOnTheRightFace(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) { lv.Nodes[0].H = 88 }, "a->a", "a->a", "a->a", "a->b")
	_, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 100})
	assertRoute(t, pts(140, 22, 176, 22, 176, 66, 140, 66), route("a->a#0"))
	assertRoute(t, pts(140, 30, 168, 30, 168, 58, 140, 58), route("a->a#1"))
	assertRoute(t, pts(140, 38, 160, 38, 160, 50, 140, 50), route("a->a#2"))
}

// TestRoute_NestedLoopsStayOnTheUsableSpan pins S8's self-loops: nested
// loops step inward, between the outer loop's ports, so every port stays
// in the middle half of the right face, on its drawn outline and inside
// its usable span. c is a cylinder with two loops, 56 long, the least
// flow extent S8 gives a node with two (4 LaneGaps and two node
// clearances): under DOWN the right face is a side line, whose caps take
// 0.18 of the length at each end; under RIGHT it is the lower cap's arc.
func TestRoute_NestedLoopsStayOnTheUsableSpan(t *testing.T) {
	const h = 56.0
	for _, dir := range []model.Direction{model.Down, model.Right} {
		g := shaped(t, func(lv *lgraph.Level) { lv.Nodes[0].H = h }, "c:cylinder->c", "c->c", "c->b")
		o := screen
		o.Dir = dir
		_, route := routed(t, g, o, map[string]float64{"c": 100, "b": 100})
		outer, inner := route("c->c#0"), route("c->c#1")
		for _, loop := range [][]model.Point{outer, inner} {
			for _, p := range []model.Point{loop[0], loop[len(loop)-1]} {
				off := p.Y - h/2
				assert.LessOrEqual(t, math.Abs(off), h/4, "%s: in the middle half: %v", dir, loop)
				if dir == model.Down {
					assert.LessOrEqual(t, math.Abs(off), h/2-ports.CapRatio*h, "on the side line, off the caps: %v", loop)
				}
				assert.InDelta(t, 140-ports.Inset(model.ShapeCylinder, 80, h, dir, false, ports.FaceRight, off), p.X, 1e-9, "%s: on the outline: %v", dir, loop)
			}
		}
		assert.Greater(t, inner[0].Y, outer[0].Y, "%s: the inner loop leaves below the outer one: %v %v", dir, outer, inner)
		assert.Less(t, inner[len(inner)-1].Y, outer[len(outer)-1].Y, "%s: and returns above it: %v %v", dir, outer, inner)
		assert.Less(t, inner[1].X, outer[1].X, "%s: its leg runs inside the outer one's: %v %v", dir, outer, inner)
	}
}

func TestRoute_ASelfLoopOnADiamondRisesToTheInVertex(t *testing.T) {
	g := graph(t, nil, "m:diamond->m", "m->a")
	_, route := routed(t, g, screen, map[string]float64{"m": 200, "a": 200})
	// the right vertex, Reach out, up into a lane above the row (half a
	// channel's pad above layer 0) and down into the in-vertex
	assertRoute(t, pts(240, 20, 260, 20, 260, -24, 200, -24, 200, 0), route("m->m#0"))

	g = graph(t, nil, "m:diamond->m", "m->b", "m->c")
	_, route = routed(t, g, screen, map[string]float64{"m": 200, "b": 400, "c": 200})
	// m->b holds the right vertex, so the loop takes the free left one
	assertRoute(t, pts(160, 20, 140, 20, 140, -24, 200, -24, 200, 0), route("m->m#0"))
}

// TestRoute_APinnedNodesThirdLoopLeavesItsOutVertex pins S8's self-loops
// on a diamond: its first two loops take its side vertices, so the third
// leaves the out-vertex beside m->a, runs down into the channel below the
// row (a lane, half a channel's pad below it) and across to the column
// InLaneGap outside the first loop's (268), rises along it into the
// farthest lane above the row and enters the in-vertex. Above layer 0 the
// lane nearest the row is the first: the first loop, whose column the
// third's run passes over, takes it.
func TestRoute_APinnedNodesThirdLoopLeavesItsOutVertex(t *testing.T) {
	g := graph(t, nil, "m:diamond->m", "m->m", "m->m", "m->a")
	_, route := routed(t, g, screen, map[string]float64{"m": 200, "a": 200})
	assertRoute(t, pts(240, 20, 260, 20, 260, -24, 200, -24, 200, 0), route("m->m#0"))
	assertRoute(t, pts(160, 20, 140, 20, 140, -32, 200, -32, 200, 0), route("m->m#1"))
	assertRoute(t, pts(200, 40, 200, 64, 268, 64, 268, -40, 200, -40, 200, 0), route("m->m#2"))
	assertRoute(t, pts(200, 40, 200, 88), route("m->a#0"))
}

// TestRoute_PinnedLoopsNestBesideSideExits pins S8's self-loops on a
// diamond whose exits hold both side vertices: no loop leaves the
// out-vertex, whose loop would cross an exit's wire, and each loop nests
// on the right vertex outside the one before it, its column InLaneGap
// farther out (260, 268, 276) and its lane outside that loop's. The first
// loop's column is m->b's side rail, Reach out.
func TestRoute_PinnedLoopsNestBesideSideExits(t *testing.T) {
	g := graph(t, nil, "m:diamond->m", "m->m", "m->m", "m->a", "m->b")
	_, route := routed(t, g, screen, map[string]float64{"m": 200, "a": 100, "b": 300})
	assertRoute(t, pts(240, 20, 260, 20, 260, -24, 200, -24, 200, 0), route("m->m#0"))
	assertRoute(t, pts(240, 20, 268, 20, 268, -32, 200, -32, 200, 0), route("m->m#1"))
	assertRoute(t, pts(240, 20, 276, 20, 276, -40, 200, -40, 200, 0), route("m->m#2"))
	assertRoute(t, pts(240, 20, 260, 20, 260, 64, 300, 64, 300, 88), route("m->b#0"))
	assertRoute(t, pts(160, 20, 100, 20, 100, 88), route("m->a#0"))
}

// TestRoute_ALabelledNestedLoopKeepsRoomForItsLabel pins S8's room for a
// nested loop's label: the loop outside a labelled one runs its label's
// room (lgraph.LoopRoom.Across) outside that one's leg or column instead
// of InLaneGap. a has three loops, the middle one labelled with a room of
// 38: the innermost still runs Reach out (160), the middle InLaneGap
// outside it (168) and the outermost 38 outside the middle one (206), the
// ports as without the label. On m, a diamond whose exits hold both side
// vertices, the loops nest outward, the first innermost: the middle one's
// room puts the third's column 38 outside its (268, 306); the first one's
// takes no room, its label having room inside it.
func TestRoute_ALabelledNestedLoopKeepsRoomForItsLabel(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) { lv.Nodes[0].H, lv.Edges[1].Room.Across = 88, 38 }, "a->a", "a->a", "a->a", "a->b")
	_, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 100})
	assertRoute(t, pts(140, 22, 206, 22, 206, 66, 140, 66), route("a->a#0"))
	assertRoute(t, pts(140, 30, 168, 30, 168, 58, 140, 58), route("a->a#1"))
	assertRoute(t, pts(140, 38, 160, 38, 160, 50, 140, 50), route("a->a#2"))

	g = shaped(t, func(lv *lgraph.Level) { lv.Edges[0].Room.Across, lv.Edges[1].Room.Across = 38, 38 }, "m:diamond->m", "m->m", "m->m", "m->a", "m->b")
	_, route = routed(t, g, screen, map[string]float64{"m": 200, "a": 100, "b": 300})
	assertRoute(t, pts(240, 20, 260, 20, 260, -24, 200, -24, 200, 0), route("m->m#0"))
	assertRoute(t, pts(240, 20, 268, 20, 268, -32, 200, -32, 200, 0), route("m->m#1"))
	assertRoute(t, pts(240, 20, 306, 20, 306, -40, 200, -40, 200, 0), route("m->m#2"))
}

func TestRoute_ABackEdgeTakesTheSideAwayFromASelfLoop(t *testing.T) {
	g := graph(t, nil, "a->a", "a->b", "b->a")
	// b sits right of a, but a's right face is its loop's: a one-hop back
	// edge takes the left side of both
	_, route := twice(t, g, screen, map[string]float64{"a": 100, "b": 110})
	ba := route("b->a#0")
	assert.Equal(t, model.Point{X: 60, Y: 20}, ba[len(ba)-1], "a's left face at mid-height")
}

func TestRoute_ALongBackEdgeLeavesASelfLoopsFace(t *testing.T) {
	g := graph(t, nil, "a->a", "a->b", "b->c", "c->a")
	// c->a's column clears a's right face, but the loop runs there
	_, route := twice(t, g, screen, map[string]float64{"a": 100, "b": 100, "c": 100, "c->a#0@1": 250})
	ca := route("c->a#0")
	assert.Equal(t, 40.0, ca[len(ca)-1].Y, "c->a enters a's bottom face")
}

func TestRoute_ASelfLoopBlocksANeighborsSideColumn(t *testing.T) {
	g := graph(t, nil, "a->a", "n->m", "m->n")
	// n's left column, Reach outside it, would run on a's loop leg
	_, route := twice(t, g, screen, map[string]float64{"a": 100, "n": 220, "m": 220})
	mn := route("m->n#0")
	assert.Equal(t, 40.0, mn[len(mn)-1].Y, "m->n enters n's bottom face")
}

// TestRoute_NestedSelfLoopsBlockANeighborsSideColumn pins S8's side
// attachments: a node with n self-loops reaches as far as its outermost
// leg, Reach + (n-1) InLaneGap out. a's two loops put that leg at 168; n's
// left column, Reach outside it at 176, would come within the node
// clearance of it, though one loop's leg at 160 leaves room.
func TestRoute_NestedSelfLoopsBlockANeighborsSideColumn(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) { lv.Nodes[0].H = 48 }, "a->a", "a->a", "n->m", "m->n")
	_, route := twice(t, g, screen, map[string]float64{"a": 100, "n": 236, "m": 236})
	mn := route("m->n#0")
	assert.Equal(t, 40.0, mn[len(mn)-1].Y, "m->n enters n's bottom face: %v", mn)
}

func TestRoute_APinnedSelfLoopBlocksANeighborsSideColumn(t *testing.T) {
	g := graph(t, nil, "u->m:diamond", "m->m", "u->n", "n->u")
	// m's right vertex column, Reach outside it, is where its own loop
	// runs; n->u's side attachment on n's end would otherwise land on
	// that same column and run right through the loop's leg. Replayed,
	// n->u leaves u's side face and is no member of u->n's bundle: its
	// port on n's face ranks before u->n's, on the left side its head
	// attaches at (S8, Ports), and runs straight up to its column, one
	// bend; the channel holds two lanes.
	r, route := twice(t, g, screen, map[string]float64{"u": 370, "m": 200, "n": 320})
	assertRoute(t, pts(240, 116, 260, 116, 260, 72, 200, 72, 200, 96), route("m->m#0"))
	assert.Equal(t, []int{2}, r.Lanes, "the channel's lanes")
	nu := route("n->u#0")
	assert.Len(t, nu, 3, "n->u runs straight up to its column: %v", nu)
	for _, p := range nu {
		assert.GreaterOrEqual(t, math.Abs(p.X-260), screen.LaneGap, "n->u keeps a lane gap from m's loop column: %v", nu)
	}
	assert.Equal(t, ports.Bottom, r.Side[3][ports.Tail], "n keeps its face port instead of a blocked side column")
}
