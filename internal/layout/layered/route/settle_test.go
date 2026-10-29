package route

import (
	"fmt"
	"testing"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoute_StopsWithinSnapAreOneX(t *testing.T) {
	g := graph(t, nil, "a->b")
	_, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 100.3})
	assertRoute(t, pts(100, 40, 100, 80), route("a->b#0"))

	// a pinned end keeps its vertex: the other end moves onto it
	g = graph(t, nil, "a->m:diamond")
	_, route = routed(t, g, screen, map[string]float64{"a": 100.3, "m": 100})
	assertRoute(t, pts(100, 40, 100, 80), route("a->m#0"))
}

// TestRoute_ASideColumnNeverGivesWayInward pins S8's stops: when two
// locked stops of one wire meet within Snap, the side that may move gives
// way, a side column only outward: r's column, Reach out, does not give
// way inward, and p's moves out onto it. When neither may move, the jog
// stays (TestRoute_ASideColumnItsRowHoldsBackKeepsReach).
func TestRoute_ASideColumnNeverGivesWayInward(t *testing.T) {
	// r->p is reversed; replayed, it leaves r's right face and enters p's.
	// p is 40 wide, so its column sits over the dummy at 159.7, farther out
	// than Reach; r's column sits Reach out, at 160. The two meet within
	// Snap: p's moves out onto r's, which would otherwise be 0.3 px short.
	g := graph(t, map[string]float64{"p": 40}, "p->q", "q->r", "r->p", "n")
	o := screen
	o.Side = [][2]ports.Vertex{{ports.Bottom, ports.Bottom}, {ports.Bottom, ports.Bottom}, {ports.Right, ports.Right}}
	xs := map[string]float64{"p": 100, "q": 100, "r": 100, "r->p#0@1": 159.7, "n": 300}
	_, route := routed(t, g, o, xs)
	got := route("r->p#0")
	assert.Equal(t, 140.0, got[0].X, "leaves r's right face: %v", got)
	assert.Equal(t, 160.0, got[1].X, "on r's column, Reach out: %v", got)
	assert.Equal(t, 160.0, got[len(got)-2].X, "p's column moved out onto it: %v", got)

	// n sits in p's row, 12.1 px from p's column: moving that column out
	// would bring it within the node clearance, so p's column keeps its row
	// clear; r's column keeps Reach (TestRoute_ASideColumnItsRowHoldsBackKeepsReach).
	xs["n"] = 159.7 + 12.1 + 40
	_, route = routed(t, g, o, xs)
	got = route("r->p#0")
	assert.InDelta(t, 159.7, got[len(got)-2].X, 1e-9, "p's column keeps its row clear: %v", got)
}

// TestRoute_StopsSnapOntoAnAnchoredPort pins S8's stops (S9): a stop
// within Snap of an anchored port takes the port's x, and the port keeps
// it.
func TestRoute_StopsSnapOntoAnAnchoredPort(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) {
		lv.Nodes[1].Group, lv.Nodes[1].W, lv.Nodes[1].H = true, 300, 200
		lv.Edges[0].Anchor[1] = lgraph.Anchor{On: true, At: 0.3}
	}, "p->g")
	_, route := routed(t, g, screen, map[string]float64{"p": 0, "g": 0})
	assert.Equal(t, pts(0.3, 40, 0.3, 80), route("p->g#0"), "straight, on the anchor")
}

// TestRoute_ASideColumnKeepsReachAgainstAnAnchoredPort pins S8's stops
// (S9): a back edge's side column meets its anchored port within Snap,
// inward. The port never moves, and against it a side column does not
// move inward either: it keeps Reach, the stub C7 asks, and the 0.3 px jog
// between them stays and takes a lane. The column is the wire's upper
// stop with the group below, its lower stop with the group above.
func TestRoute_ASideColumnKeepsReachAgainstAnAnchoredPort(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) {
		lv.Nodes[1].Group, lv.Nodes[1].W, lv.Nodes[1].H = true, 300, 200
		lv.Edges[0].Anchor[1] = lgraph.Anchor{On: true, At: -60}
		lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: 59.7}
	}, "a->g", "g->a")
	res, route := routed(t, g, screen, map[string]float64{"a": 0, "g": 0})
	require.Equal(t, ports.Right, res.Side[1][ports.Head], "a's end attaches at its right side, its column 60")
	// from g's top face at its anchor up into the channel's one lane, across
	// to the column Reach outside a's right face, and into it at mid-height
	assertRoute(t, pts(59.7, 88, 59.7, 64, 60, 64, 60, 20, 40, 20), route("g->a#0"))
	assert.Equal(t, []int{1}, res.Lanes, "one lane: the 0.3 px jog shares it with a->g's, far away")

	// the group above, the node below
	g = shaped(t, func(lv *lgraph.Level) {
		lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 300, 200
		lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: -60}
		lv.Edges[1].Anchor[1] = lgraph.Anchor{On: true, At: 59.7}
	}, "g->a", "a->g")
	res, route = routed(t, g, screen, map[string]float64{"g": 0, "a": 0})
	require.Equal(t, ports.Right, res.Side[1][ports.Tail], "a's end attaches at its right side, its column 60")
	assert.Equal(t, []int{1}, res.Lanes, "one lane: the 0.3 px jog shares it with g->a's, far away")
	// from a's right face at mid-height out to the column Reach outside it,
	// up into the channel's one lane, across to g's anchor and into g's
	// bottom face there
	assertRoute(t, pts(40, 268, 60, 268, 60, 224, 59.7, 224, 59.7, 200), route("a->g#0"))
}

// TestRoute_AnchoredPortsKeepTheirJog pins S8's stops and lanes (S9): two
// anchored ports within Snap never move, and the jog between them takes
// a lane; within a millionth of a unit they are one x.
func TestRoute_AnchoredPortsKeepTheirJog(t *testing.T) {
	fix := func(at float64) func(lv *lgraph.Level) {
		return func(lv *lgraph.Level) {
			for v := range lv.Nodes {
				lv.Nodes[v].Group, lv.Nodes[v].W, lv.Nodes[v].H = true, 300, 200
			}
			lv.Edges[0].Anchor = [2]lgraph.Anchor{{On: true, At: 0}, {On: true, At: at}}
		}
	}
	res, route := routed(t, shaped(t, fix(0.3), "g->k"), screen, map[string]float64{"g": 0, "k": 0})
	got := route("g->k#0")
	assertRoute(t, pts(0, 200, 0, 224, 0.3, 224, 0.3, 248), got)
	assert.Equal(t, []int{1}, res.Lanes, "the jog takes a lane")
	_, route = routed(t, shaped(t, fix(1e-9), "g->k"), screen, map[string]float64{"g": 0, "k": 0})
	assert.Len(t, route("g->k#0"), 2, "float noise: one x")
}

// TestRoute_StopsSnappedOntoAnAnchoredPortStayWithIt pins S8's stops
// (S9): the stops snapped onto an anchored port are locked with it, and
// when the run they make meets another anchored port within Snap, the
// whole run counts as the port's side, so the jog stays where the two
// meet. g->h leaves g's face anchored at 0 and enters h's anchored at
// 0.45, through dummies at 0.9 and 10: no straightening moves an anchored
// end, and walking up from h's port moves the second dummy onto it, within
// Snap of the first. Settling, the second dummy snaps back onto the first
// and the two, a run on 0.9, onto h's port; that run, three stops on 0.45,
// meets g's port 0.45 away, and the jog stays there, in the channel below
// g, rather than splitting the run and moving down to h.
func TestRoute_StopsSnappedOntoAnAnchoredPortStayWithIt(t *testing.T) {
	lv := lgraphtest.Level(t, "g->h")
	for v := range lv.Nodes {
		lv.Nodes[v].Group, lv.Nodes[v].W, lv.Nodes[v].H = true, 300, 200
	}
	lv.Edges[0].Anchor = [2]lgraph.Anchor{{On: true, At: 0}, {On: true, At: 0.45}}
	// layers: g 0, the dummies 1 and 2, h 3
	g, err := lgraph.Build(lv, []int{0, 3}, nil, 8)
	require.NoError(t, err)
	res, route := routed(t, g, screen, map[string]float64{"g": 0, "g->h#0@1": 0.9, "g->h#0@2": 10, "h": 0})
	assertRoute(t, pts(0, 200, 0, 224, 0.45, 224, 0.45, 328), route("g->h#0"))
	assert.Equal(t, []int{1, 0, 0}, res.Lanes, "the jog takes a lane in the channel below g")
}

// TestRoute_ASideColumnWithinSnapOfAnotherEndKeepsReach pins S8's stops:
// no snap moves a side column inward, and where two fixed ends meet
// within Snap, the one that may move onto the other does so. A pinned
// in-vertex: m->n leaves diamond m's right vertex on its column Reach out
// (260), and diamond n's in-vertex lies 0.2 px inside it: neither may move
// onto the other, so the column keeps Reach, the wire ends on n's vertex
// and the 0.2 px jog between them takes a lane. Two side columns on one
// side: the one-hop back edge r->p, replayed, leaves rect r's right face (r
// 80 wide at 100, its column Reach out at 160) and enters rect p's (p 40
// wide at 119.7, its column Reach out at 159.7): p's column moves out onto
// r's, which keeps Reach; mirrored, on the left faces, the same. In the
// text profile p's column lies half a cell, Snap, inside r's and moves out
// onto it. The controls: n under m's column, and p's column on r's. The
// screen cases run under DOWN and RIGHT, the text one under DOWN.
func TestRoute_ASideColumnWithinSnapOfAnotherEndKeepsReach(t *testing.T) {
	right := screen
	right.Dir = model.Right
	for _, o := range []Options{screen, right} {
		t.Run(fmt.Sprintf("a pinned in-vertex, %v", o.Dir), func(t *testing.T) {
			g := graph(t, nil, "m:diamond->a", "m->n:diamond")
			for _, tc := range []struct {
				name string
				n    float64
			}{{"n at 260_control", 260}, {"n at 259.8", 259.8}} {
				t.Run(tc.name, func(t *testing.T) {
					res, route := routed(t, g, o, map[string]float64{"m": 200, "a": 200, "n": tc.n})
					mn := route("m->n#0")
					require.Equal(t, model.Point{X: 240, Y: 20}, mn[0], "m->n leaves m's right vertex: %v", mn)
					assert.Equal(t, 260.0, mn[1].X, "the column keeps Reach: %v", mn)
					assert.Equal(t, tc.n, mn[len(mn)-1].X, "the wire ends on n's in-vertex: %v", mn)
					if tc.n != 260 {
						assert.Equal(t, []int{1}, res.Lanes, "the jog takes a lane: %v", mn)
					}
				})
			}
		})
	}
	screenWidths, textWidths := map[string]float64{"p": 40}, map[string]float64{"p": 8, "r": 8}
	for _, tc := range []struct {
		name         string
		o            Options
		side         ports.Vertex
		widths, xs   map[string]float64
		face, column float64
	}{
		{"on the right_control", screen, ports.Right, screenWidths, map[string]float64{"p": 120, "r": 100}, 140, 160},
		{"on the right", screen, ports.Right, screenWidths, map[string]float64{"p": 119.7, "r": 100}, 140, 160},
		{"on the right_control", right, ports.Right, screenWidths, map[string]float64{"p": 120, "r": 100}, 140, 160},
		{"on the right", right, ports.Right, screenWidths, map[string]float64{"p": 119.7, "r": 100}, 140, 160},
		{"on the left_control", screen, ports.Left, screenWidths, map[string]float64{"p": 80, "r": 100}, 60, 40},
		{"on the left", screen, ports.Left, screenWidths, map[string]float64{"p": 80.3, "r": 100}, 60, 40},
		{"on the left_control", right, ports.Left, screenWidths, map[string]float64{"p": 80, "r": 100}, 60, 40},
		{"on the left", right, ports.Left, screenWidths, map[string]float64{"p": 80.3, "r": 100}, 60, 40},
		{"in text_control", text, ports.Right, textWidths, map[string]float64{"p": 10, "r": 10}, 14, 17.5},
		{"in text", text, ports.Right, textWidths, map[string]float64{"p": 9.5, "r": 10}, 14, 17.5},
	} {
		t.Run(fmt.Sprintf("two side columns %s, %v", tc.name, tc.o.Dir), func(t *testing.T) {
			g := graph(t, tc.widths, "p->r", "r->p")
			o := tc.o
			o.Side = [][2]ports.Vertex{{}, {tc.side, tc.side}}
			res, route := routed(t, g, o, tc.xs)
			require.Equal(t, o.Side[1], res.Side[1], "r->p attaches at both faces on that side")
			rp := route("r->p#0")
			require.Equal(t, tc.face, rp[0].X, "r->p leaves r's face: %v", rp)
			assert.Equal(t, tc.column, rp[1].X, "r's column keeps Reach: %v", rp)
			assert.Equal(t, tc.column, rp[len(rp)-2].X, "p's column on it: %v", rp)
		})
	}
}

// TestRoute_ASideColumnItsRowHoldsBackKeepsReach pins S8's stops: against
// an end that may not move, the jog stays and takes a lane, a side column
// its row holds back being such an end. r->p is reversed and leaves r's
// right face: r's column sits Reach out at 160, p's over its dummy at
// 159.7. n, 12.1 px from p's column, keeps that column from moving out,
// and r's column may not move inward onto it: both stay, and the 0.3 px
// jog takes a lane. In the text profile r's column lies half a cell
// outside p's and n, at the node clearance from p's, holds p's back. The
// controls: without n beside it, p's column moves out onto r's. The
// screen cases run under DOWN and RIGHT, the text ones under DOWN.
func TestRoute_ASideColumnItsRowHoldsBackKeepsReach(t *testing.T) {
	right := screen
	right.Dir = model.Right
	screenWidths, textWidths := map[string]float64{"p": 40}, map[string]float64{"p": 8, "q": 8, "r": 8, "n": 8}
	screenXs := func(n float64) map[string]float64 {
		return map[string]float64{"p": 100, "q": 100, "r": 100, "r->p#0@1": 159.7, "n": n}
	}
	textXs := func(n float64) map[string]float64 {
		return map[string]float64{"p": 9, "q": 10, "r": 10, "r->p#0@1": 17, "n": n}
	}
	for _, tc := range []struct {
		name      string
		o         Options
		widths    map[string]float64
		xs        map[string]float64
		p, column float64 // p's column, r's
	}{
		{"control", screen, screenWidths, screenXs(300), 160, 160},
		{"held_back", screen, screenWidths, screenXs(159.7 + 12.1 + 40), 159.7, 160},
		{"control", right, screenWidths, screenXs(300), 160, 160},
		{"held_back", right, screenWidths, screenXs(159.7 + 12.1 + 40), 159.7, 160},
		{"in text_control", text, textWidths, textXs(40), 17.5, 17.5},
		{"in text", text, textWidths, textXs(17 + 2 + 4), 17, 17.5},
	} {
		t.Run(fmt.Sprintf("%s, %v", tc.name, tc.o.Dir), func(t *testing.T) {
			g := graph(t, tc.widths, "p->q", "q->r", "r->p", "n")
			o := tc.o
			o.Side = [][2]ports.Vertex{{}, {}, {ports.Right, ports.Right}}
			res, route := routed(t, g, o, tc.xs)
			require.Equal(t, o.Side[2], res.Side[2], "r->p attaches at both right faces")
			got := route("r->p#0")
			assert.Equal(t, tc.column, got[1].X, "r's column keeps Reach: %v", got)
			assert.Equal(t, tc.p, got[len(got)-2].X, "p's column: %v", got)
			if tc.p != tc.column {
				assert.Len(t, got, 6, "the jog takes a lane: %v", got)
			}
		})
	}
}

// TestRoute_ASideColumnItsRowHoldsBackKeepsItsJogToAnAnchoredPort pins
// S8's stops (S9): a side column within Snap of an anchored port moves out
// onto it only where its row stays clear. The back edge g->a, replayed,
// leaves the group below a at its anchor 0.3 px outside a's right column
// (60): with n far off, the column moves out onto it and the wire runs
// straight; with n in a's row 11.8 px from the anchor, the column keeps its
// x and the 0.3 px jog takes a lane. Each runs under DOWN and RIGHT.
func TestRoute_ASideColumnItsRowHoldsBackKeepsItsJogToAnAnchoredPort(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) {
		lv.Nodes[1].Group, lv.Nodes[1].W, lv.Nodes[1].H = true, 300, 200
		lv.Edges[0].Anchor[1] = lgraph.Anchor{On: true, At: -60}
		lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: 60.3}
	}, "a->g", "g->a", "n")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, tc := range []struct {
			name string
			n    float64
			want []model.Point
		}{
			{"n far off_control", 300, pts(60.3, 88, 60.3, 20, 40, 20)},
			{"n beside the anchor", 60.3 + 11.8 + 40, pts(60.3, 88, 60.3, 64, 60, 64, 60, 20, 40, 20)},
		} {
			t.Run(fmt.Sprintf("%s, %v", tc.name, dir), func(t *testing.T) {
				o := screen
				o.Dir = dir
				o.Side = [][2]ports.Vertex{{}, {ports.Right, ports.Bottom}}
				res, route := routed(t, g, o, map[string]float64{"a": 0, "g": 0, "n": tc.n})
				require.Equal(t, ports.Right, res.Side[1][ports.Head], "a's end attaches at its right side")
				assertRoute(t, tc.want, route("g->a#0"))
			})
		}
	}
}

// TestRoute_ARailMovesAsOneAtAFixedEnd pins S8's stops on a side rail: a
// railed column never moves in a snap, so the rail stays whole. c and d
// share diamond m's right vertex, a side rail on the column Reach out at
// 260, and d's in-port lies 0.4 px outside it. When d is a rect its port
// slides onto the rail (the control, as in
// TestRoute_ARailRunsStraightIntoItsOwnEnd); when d is a diamond its
// in-vertex never moves either, and the 0.4 px jog stays and takes a lane,
// m->d on the rail's column with m->c. Each runs under DOWN and RIGHT.
func TestRoute_ARailMovesAsOneAtAFixedEnd(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, tc := range []struct {
			name, d string
			end     float64
		}{
			{"a rect's port_control", "m->d", 260},
			{"a diamond's in-vertex", "m->d:diamond", 260.4},
		} {
			t.Run(fmt.Sprintf("%s, %v", tc.name, dir), func(t *testing.T) {
				g := graph(t, map[string]float64{"c": 10, "d": 10}, "m:diamond->a", "m->b", "m->c", tc.d)
				o := screen
				o.Dir = dir
				_, route := routed(t, g, o, map[string]float64{"m": 200, "a": 20, "b": 200, "c": 245, "d": 260.4})
				mc, md := route("m->c#0"), route("m->d#0")
				require.Equal(t, mc[0], md[0], "m->c and m->d share m's right vertex: %v, %v", mc, md)
				assert.Equal(t, 260.0, mc[1].X, "m->c on the rail's column: %v", mc)
				assert.Equal(t, 260.0, md[1].X, "m->d on it too: %v", md)
				assert.Equal(t, tc.end, md[len(md)-1].X, "m->d ends on d: %v", md)
			})
		}
	}
}

// TestRoute_TwoSideColumnsThatMayBothMoveTakeTheArrowheadRule pins S8's
// stops where two side columns within Snap may both move outward onto
// each other: the end without the arrowhead moves. The back edge b->a
// leaves diamond b's left vertex and enters diamond a's right one, a above
// b: a's column runs Reach out at 60, b's at 60.3, each between the two
// nodes, and c in a's row and d in b's keep each from moving out over the
// other node (S8, Side attachments) but let it move 0.3 px. The arrowhead
// is at a, the chain's head: b's column, the tail, moves onto a's. It is
// C1's case for that tie-break: 50 runs route alike.
func TestRoute_TwoSideColumnsThatMayBothMoveTakeTheArrowheadRule(t *testing.T) {
	lv := lgraphtest.Level(t, "a:diamond", "b:diamond", "b->a", "c", "d")
	// layers: a and c 0, b and d 1; b->a reversed
	g, err := lgraph.Build(lv, []int{0, 1, 0, 1}, []bool{true}, 8)
	require.NoError(t, err)
	xs := map[string]float64{"a": 0, "b": 120.3, "c": 61 + 12 + 40, "d": 59 - 12 - 40}
	res, route := routed(t, g, screen, xs)
	require.Equal(t, [2]ports.Vertex{ports.Right, ports.Left}, res.Side[0], "a's end at its right vertex, b's at its left one")
	ba := route("b->a#0")
	assertRoute(t, pts(80.3, 100, 60, 100, 60, 20, 40, 20), ba)
	for range 49 {
		_, again := routed(t, g, screen, xs)
		require.Equal(t, ba, again("b->a#0"))
	}
}
