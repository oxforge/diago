package layered

import (
	"context"
	"math"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layout/metrics"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayout_TheSecondPassFreesTheFaces(t *testing.T) {
	g := graph(t, nil, "top->bot", "bot->top")
	pg, _, replays := routes(t, g)
	top, bot := pg.Nodes[0], pg.Nodes[1]
	// bot->top hugs one side of both nodes, so top->bot has both faces to
	// itself: one port in the middle of each, straight down (within float
	// noise: a box's 42.2 px height is no binary fraction)
	down := edge(t, pg, "top->bot#0").Points
	require.Len(t, down, 2, "straight down: %v", down)
	near(t, model.Point{X: top.X, Y: top.Y + top.Height/2}, down[0], "the middle of top's bottom face")
	near(t, model.Point{X: bot.X, Y: bot.Y - bot.Height/2}, down[1], "the middle of bot's top face")
	back := edge(t, pg, "bot->top#0").Points
	assert.Equal(t, bot.Y, back[0].Y, "leaves bot at mid-height")
	assert.Equal(t, top.Y, back[len(back)-1].Y, "enters top at mid-height")
	assert.Equal(t, 1, replays, "one replayed route")
}

func TestLayout_WithoutASideAttachmentRouteRunsOnce(t *testing.T) {
	// a DAG has no counter-flow end, so no end attaches at a side face and
	// place and route run once (S8, Second pass)
	g := graph(t, nil, "a->b", "a->c", "b->d", "c->d")
	_, fresh, replays := routes(t, g)
	assert.Equal(t, 1, fresh, "one route")
	assert.Zero(t, replays, "no replayed route")
}

// TestLayout_FlowLoopTakesTwoAdjacentVertices pins S6's Loops kept
// together on the finished flow-loop, in every direction: the loop enters
// and leaves the diamond at two adjacent vertices, Process's exit and the
// back edge's return, and End's exit takes the vertex left over, the one
// opposite the loop's side vertex, outside the loop; nothing crosses.
// With End inside the loop the two loop ends would take opposite
// vertices.
func TestLayout_FlowLoopTakesTwoAdjacentVertices(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg := lay(t, flowLoop(dir), screen(), dir)
			c := positioned(t, pg, "check")
			w, h := c.Width/2, c.Height/2
			vertices := map[string]model.Point{
				"left": {X: c.X - w, Y: c.Y}, "right": {X: c.X + w, Y: c.Y},
				"top": {X: c.X, Y: c.Y - h}, "bottom": {X: c.X, Y: c.Y + h},
			}
			at := func(p model.Point) string {
				for name, v := range vertices {
					if math.Abs(p.X-v.X) < 1e-6 && math.Abs(p.Y-v.Y) < 1e-6 {
						return name
					}
				}
				return "none"
			}
			first := func(id string) string { return at(edge(t, pg, id).Points[0]) }
			last := func(id string) string { pts := edge(t, pg, id).Points; return at(pts[len(pts)-1]) }
			in, body, back, end := last("init->check#0"), first("check->process#0"), last("increment->check#0"), first("check->end#0")
			used := []string{in, body, back, end}
			slices.Sort(used)
			require.Equal(t, []string{"bottom", "left", "right", "top"}, used, "one vertex each: in %s, Process %s, back edge %s, End %s", in, body, back, end)
			opposite := map[string]string{"left": "right", "right": "left", "top": "bottom", "bottom": "top"}
			assert.NotEqual(t, opposite[body], back, "the loop on two adjacent vertices: Process %s, back edge %s", body, back)
			for _, e := range pg.Edges {
				assert.Empty(t, e.Crossings, "%s crosses nothing", e.ID)
			}
		})
	}
}

// TestLayout_AReplayedSideExitRoutesAsAnL pins S7's second-pass
// prediction on the finished layout: the router replays diamond n1's two
// exits to n0 on its left vertex, a side rail, and n1->n5 alone on its
// right (S8, Second pass). S7 predicts that replay and forces the rail's
// exit, so n0 lands under the rail's column and both wires are Ls, in
// every direction. Predicted by the exit rule instead, as in the first
// pass, the forced rerun puts n2 beyond the band on n1's right, so
// n1->n2 would join n1->n5 on the right vertex; the forcing that adds,
// n5 onto that rail's column, contradicts the left one, both are dropped,
// and the replayed wires leave the left vertex and hook back to n0's
// in-vertex (four bends). (A random graph, found by a search with the
// replay prediction undone: the probe's seed 4048, flat, trimmed to what
// the case needs.)
func TestLayout_AReplayedSideExitRoutesAsAnL(t *testing.T) {
	g := graph(t, nil, "n0:diamond", "n1:diamond", "n2:circle", "n4:rounded", "n5",
		"n1->n5", "n0->n2", "n1->n0", "n1->n0", "n1->n2", "n4->n2")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g.Direction = dir
		pg := lay(t, g, screen(), dir)
		assert.Len(t, edge(t, pg, "n1->n0#0").Points, 3, "%s: n1 -> n0 is an L", dir)
		assert.Len(t, edge(t, pg, "n1->n0#1").Points, 3, "%s: the second n1 -> n0 is an L", dir)
	}
}

// TestLayout_ABackEdgeIntoASideVertexRunsAsAC pins S7's column link on
// the finished layout: flow-loop's i++ -> check is reversed, its end on
// diamond check attaches at a side vertex, and its dummy beside Process
// lines up under that vertex's column, so the back edge leaves i++'s side,
// runs along the column and turns into the vertex: a C of two bends, in
// every direction. Under RIGHT and LEFT the diamond's column lay 18.5 px
// beyond the dummy, which the router never moves the column in onto, and
// the back edge stepped on its way (four bends).
func TestLayout_ABackEdgeIntoASideVertexRunsAsAC(t *testing.T) {
	labels := map[string]string{"start": "Start", "init": "i = 0", "check": "i < array.length?",
		"process": "Process array[i]", "increment": "i++", "end": "End"}
	g := graph(t, labels, "start:circle->init", "init->check:diamond", "check->process", "process->increment",
		"increment->check", "check->end:circle")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g.Direction = dir
		pg := lay(t, g, screen(), dir)
		back := edge(t, pg, "increment->check#0").Points
		assert.Len(t, back, 4, "%s: i++ -> check is a C: %v", dir, back)
	}
}

// TestLayout_AColumnLinkComesLast pins the order of S7's column link: the
// flat random probe's seed 243, where diamond n6's back edge to n4 leaves
// its right vertex and runs through a dummy beside circle n7. Lined up
// under that column first, the dummy held n6 off n7's line, so n7 -> n6,
// from n7's bottom vertex into n6's top one, ran 3.47 px from the rail into
// n6 (C9.2), neither pinned vertex able to give way. Tried last, the column
// link gives way, and the layout meets the contract under DOWN and UP.
func TestLayout_AColumnLinkComesLast(t *testing.T) {
	g := graph(t, nil, "n0:circle", "n1:circle", "n2", "n3", "n4:hexagon", "n5:circle", "n6:diamond", "n7:circle",
		"n8:parallelogram", "n1->n7", "n0->n4", "n8->n5", "n8->n5", "n2->n3", "n8->n3", "n5->n2", "n6->n4", "n4->n7",
		"n8->n5", "n1->n4", "n8->n6", "n7->n6", "n8->n6")
	for _, dir := range []model.Direction{model.Down, model.Up} {
		g.Direction = dir
		pg := lay(t, g, screen(), dir)
		for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
			t.Errorf("%s: %s %s: %s", dir, v.Rule, v.Subject, v.Detail)
		}
	}
}

// mergedFanOut checks that the exits of node id all leave its out-vertex
// under dir, and that those that do not run straight share one trunk at
// least C7's stub long (20 px), straight on from the vertex, and then
// split, each turning off it where the trunk ends (S8, C8.5); it returns
// how many split off.
func mergedFanOut(t *testing.T, pg *model.PositionedGraph, dir model.Direction, id string, exits ...string) int {
	t.Helper()
	out := outVertex(positioned(t, pg, id), dir)
	var trunk []model.Point
	var split []float64
	for _, e := range exits {
		pts := edge(t, pg, e).Points
		assert.InDelta(t, out.X, pts[0].X, 1e-6, "%s: %s leaves %s's out-vertex: %v", dir, e, id, pts)
		assert.InDelta(t, out.Y, pts[0].Y, 1e-6, "%s: %s leaves %s's out-vertex: %v", dir, e, id, pts)
		if len(pts) == 2 {
			continue // straight on, through the trunk
		}
		require.GreaterOrEqual(t, len(pts), 3, "%s: %s: %v", dir, e, pts)
		if trunk == nil {
			trunk = pts[:2]
		}
		assert.Equal(t, trunk, pts[:2], "%s: %s runs down the trunk: %v", dir, e, pts)
		along0, across0 := flowAxis(pts[0], dir)
		along1, across1 := flowAxis(pts[1], dir)
		along2, across2 := flowAxis(pts[2], dir)
		assert.InDelta(t, across0, across1, 1e-6, "%s: %s's trunk runs straight on: %v", dir, e, pts)
		assert.GreaterOrEqual(t, math.Abs(along1-along0), 20.0, "%s: %s's trunk keeps C7's stub: %v", dir, e, pts)
		assert.InDelta(t, along1, along2, 1e-6, "%s: %s turns off where the trunk ends: %v", dir, e, pts)
		assert.NotContains(t, split, across2, "%s: %s splits off on its own run: %v", dir, e, pts)
		split = append(split, across2)
	}
	return len(split)
}

// TestLayout_ACirclesExitsShareOneTrunk pins S8's diamonds and circles on
// the finished layout, in every direction: a circle's two or three forward
// exits all leave its out-vertex and run on together, at least C7's stub,
// before they split toward their children (a bracket, C8.5's merged
// fan-out), rather than leaving its side vertices as Ls. A diamond with
// the same exits still spreads them over its vertices, which C8.5 forbids
// it to share. The layouts meet the whole contract.
func TestLayout_ACirclesExitsShareOneTrunk(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, nil, "m:circle->a", "m->b")
			g.Direction = dir
			pg := lay(t, g, screen(), dir)
			assert.Equal(t, 2, mergedFanOut(t, pg, dir, "m", "m->a#0", "m->b#0"), "both exits split off the trunk")

			g = graph(t, nil, "m:circle->a", "m->b", "m->c")
			g.Direction = dir
			pg = lay(t, g, screen(), dir)
			assert.GreaterOrEqual(t, mergedFanOut(t, pg, dir, "m", "m->a#0", "m->b#0", "m->c#0"), 2, "the outer exits split off the trunk")

			g = graph(t, nil, "m:diamond->a", "m->b")
			g.Direction = dir
			pg = lay(t, g, screen(), dir)
			assert.NotEqual(t, edge(t, pg, "m->a#0").Points[0], edge(t, pg, "m->b#0").Points[0], "a diamond's exits leave two vertices")
		})
	}
}

// TestLayout_ACirclesMergedFanOutBesideACounterFlowEnd pins S8's diamonds
// and circles on the finished layout, in every direction, where the route
// tests stop at the route level: a circle's four forward exits all leave
// its out-vertex on one trunk (C8.5's merged fan-out), and so do its two
// beside a counter-flow end, which keeps to a side vertex (C8.4): neither
// gives way to the other. The layouts meet the whole contract.
func TestLayout_ACirclesMergedFanOutBesideACounterFlowEnd(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, nil, "m:circle->a", "m->b", "m->c", "m->d")
			g.Direction = dir
			pg := lay(t, g, screen(), dir)
			assert.GreaterOrEqual(t, mergedFanOut(t, pg, dir, "m", "m->a#0", "m->b#0", "m->c#0", "m->d#0"), 2, "the outer exits split off the trunk")

			g = graph(t, nil, "m:circle->a", "m->b", "b->m")
			g.Direction = dir
			pg = lay(t, g, screen(), dir)
			assert.Equal(t, 2, mergedFanOut(t, pg, dir, "m", "m->a#0", "m->b#0"), "both exits split off the trunk")
			m := positioned(t, pg, "m")
			sides := []model.Point{{X: m.X - m.Width/2, Y: m.Y}, {X: m.X + m.Width/2, Y: m.Y}}
			if dir == model.Right || dir == model.Left {
				sides = []model.Point{{X: m.X, Y: m.Y - m.Height/2}, {X: m.X, Y: m.Y + m.Height/2}}
			}
			back := edge(t, pg, "b->m#0").Points
			end := back[len(back)-1]
			assert.True(t, slices.ContainsFunc(sides, func(p model.Point) bool { return math.Abs(p.X-end.X) < 1e-6 && math.Abs(p.Y-end.Y) < 1e-6 }),
				"b->m enters a side vertex of m %v: %v", sides, back)
		})
	}
}

// cicdPipeline is the cicd-pipeline spec: "git push", a
// circle, feeds Lint and Unit Tests in the CI group, which build an image
// that CD deploys.
func cicdPipeline(dir model.Direction) model.Graph {
	return model.Graph{
		Direction: dir,
		Nodes: []model.Node{
			{ID: "push", Label: "git push", Shape: model.ShapeCircle}, {ID: "lint", Label: "Lint", Shape: model.ShapeRect},
			{ID: "test", Label: "Unit Tests", Shape: model.ShapeRect}, {ID: "build", Label: "Build Image", Shape: model.ShapeRect},
			{ID: "registry", Label: "Registry", Shape: model.ShapeCylinder}, {ID: "staging", Label: "Deploy Staging", Shape: model.ShapeRect},
			{ID: "e2e", Label: "E2E Tests", Shape: model.ShapeRect}, {ID: "gate", Label: "Approved?", Shape: model.ShapeDiamond},
			{ID: "prod", Label: "Deploy Prod", Shape: model.ShapeRect}, {ID: "rollback", Label: "Rollback", Shape: model.ShapeRect},
		},
		Edges: []model.Edge{
			{ID: "push->lint#0", From: "push", To: "lint"}, {ID: "push->test#0", From: "push", To: "test"},
			{ID: "lint->build#0", From: "lint", To: "build"}, {ID: "test->build#0", From: "test", To: "build"},
			{ID: "build->registry#0", From: "build", To: "registry", Label: "push"},
			{ID: "registry->staging#0", From: "registry", To: "staging", Label: "pull"},
			{ID: "staging->e2e#0", From: "staging", To: "e2e"}, {ID: "e2e->gate#0", From: "e2e", To: "gate"},
			{ID: "gate->prod#0", From: "gate", To: "prod", Label: "yes"},
			{ID: "prod->rollback#0", From: "prod", To: "rollback", Label: "on failure", Style: model.EdgeDashed},
		},
		Groups: []model.Group{
			{ID: "ci", Label: "CI", Contains: []string{"lint", "test", "build"}},
			{ID: "cd", Label: "CD", Contains: []string{"staging", "e2e", "gate", "prod", "rollback"}},
		},
	}
}

// TestLayout_GitPushsExitsLeaveOnePoint pins S8's merged fan-out on
// cicd-pipeline, in every direction: "git push"'s two exits leave its
// out-vertex (its right vertex under RIGHT) on one trunk and split into a
// bracket that enters Lint and Unit Tests, two bends each. From its side
// vertices, under RIGHT and LEFT, each would hook back toward the CI
// group's anchored ports, which sit 86.6 px apart against side columns
// 150.7 px apart, three bends each.
func TestLayout_GitPushsExitsLeaveOnePoint(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg := lay(t, cicdPipeline(dir), screen(), dir)
			assert.Equal(t, 2, mergedFanOut(t, pg, dir, "push", "push->lint#0", "push->test#0"), "both exits split off the trunk")
			for _, id := range []string{"push->lint#0", "push->test#0"} {
				assert.Len(t, edge(t, pg, id).Points, 4, "%s: two bends: %v", id, edge(t, pg, id).Points)
			}
		})
	}
}

// TestLayout_InterleavedBackEdgesRunOnOppositeSides pins S6's counter-flow
// sides on the finished layout, in every direction and both profiles: the
// back edges d->a and e->b, whose layer spans interleave (0 to 3 and 1 to
// 4), run on opposite sides of c, the node both pass, and cross nothing,
// where on one side they would cross. x->a, whose span nests in e->a's,
// keeps e->a's side, although S6 leaves the two a crossing a side move of
// x->a would take away (order's TestMinimize_NestedChainsKeepTheirSides).
func TestLayout_InterleavedBackEdgesRunOnOppositeSides(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			layout := func(specs ...string) *model.PositionedGraph {
				g := graph(t, nil, specs...)
				g.Direction = dir
				pg, err := Layout(context.Background(), g, cfg, nil)
				require.NoError(t, err)
				for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
					t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
				}
				return pg
			}
			pg := layout("a->b", "b->c", "c->d", "d->e", "d->a", "e->b")
			for _, e := range pg.Edges {
				assert.Empty(t, e.Crossings, "%s text=%v: %s", dir, text, e.ID)
			}
			assert.Equal(t, -side(t, pg, dir, "d->a#0"), side(t, pg, dir, "e->b#0"), "%s text=%v: interleaved", dir, text)
			pg = layout("a->b", "b->c", "c->d", "d->e", "c->x", "e->a", "x->a")
			assert.Equal(t, side(t, pg, dir, "e->a#0"), side(t, pg, dir, "x->a#0"), "%s text=%v: nested", dir, text)
		}
	}
}

// TestLayout_ASideColumnKeepsReachWhileAWireStraightens pins S8's stops on
// the finished layout, in every direction and both profiles: a side column
// moves to straighten a wire only where it stays Reach outside its side,
// however near that x. Under DOWN and UP, diamond n5's exit to n6 leaves
// its left vertex, and placement leaves n6's in-port 2.67 px inside the
// column Reach out: the wire runs as an L on the column, n6's port coming
// onto it, and its stub out of the vertex keeps C7's floor, where the
// column taking the port's x would leave 17.33 px. (The random-graph
// probe's seed 76 of its decisions mode, found by a search with that
// check undone.)
func TestLayout_ASideColumnKeepsReachWhileAWireStraightens(t *testing.T) {
	specs := []string{"n0", "n1:diamond", "n2:diamond", "n3:diamond", "n4:diamond", "n5:diamond", "n6", "n7", "n8",
		"n0->n7", "n1->n8", "n1->n2", "n2->n3", "n2->n7", "n3->n5", "n3->n8", "n4->n5", "n4->n6", "n5->n8", "n5->n6"}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			g := graph(t, nil, specs...)
			g.Direction = dir
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
				t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
			}
			if text || dir == model.Right || dir == model.Left {
				continue
			}
			got := edge(t, pg, "n5->n6#0").Points
			require.Len(t, got, 3, "%s: an L from n5's side vertex down its column into n6: %v", dir, got)
			assert.InDelta(t, screen().Reach, math.Abs(got[1].X-got[0].X), 1e-9, "%s: the column Reach out: %v", dir, got)
		}
	}
}

// TestLayout_ASideExitJoinsItsTrunkWithoutAStep pins S8's trunk on the
// finished layout, on screen, in every direction: the in-ports of the
// wires that end on a pinned node's in-vertex hold the vertex's x for no
// other wire that ends there too, so a wire that converges on that trunk
// joins it, with no wire beside it within the track gap (C9.2) and no
// step onto it under Q2's floor. Each case is a random flowchart, shrunk
// while it kept its defect without one part of the rule (a search over
// small decision graphs): diamond n2's side exit to n6 comes down 4 px
// beside the trunk n4's exit runs into n6 on, and its stops move onto it
// (Stops); n1's port, over n3's in-vertex, where the exits of n0 and n2
// converge, keeps its x instead of giving way from it (Ports); and n1's
// side column, out over n2's in-vertex, where n0's exit converges, stays
// there (Ports). The controls: each case without a trunk to converge
// on (n4's exit led on to n9 past n6, which leaves the layout without the
// micro-jog n3->n9 takes once n4 has no exit at all; n0's and n2's exits
// dropped; n0's exit to n2 dropped), and the decision probe's seed 129,
// whose side exit n1->n8 ran 5 px beside n5->n8's into n8 until S7's
// bottom clause moved it off.
func TestLayout_ASideExitJoinsItsTrunkWithoutAStep(t *testing.T) {
	cases := []struct {
		name           string
		specs          []string
		trunk, control []string // the edges the case's wire converges with, which its control replaces with control
	}{
		{"a side exit beside a trunk", []string{"n0", "n2:diamond", "n3", "n4:diamond", "n6:diamond", "n7", "n8", "n9",
			"n0->n4", "n2->n3", "n2->n6", "n3->n9", "n4->n6", "n6->n7", "n6->n8", "n7->n9", "n8->n9"}, []string{"n4->n6"}, []string{"n4->n9"}},
		{"a port over a trunk", []string{"n0:diamond", "n1", "n2:diamond", "n3:diamond", "n0->n3", "n1->n3", "n2->n3"},
			[]string{"n0->n3", "n2->n3"}, nil},
		{"a side column over a trunk", []string{"n0:diamond", "n1:diamond", "n2:diamond", "n3", "n4",
			"n0->n1", "n0->n2", "n1->n2", "n1->n3", "n2->n4", "n2->n3", "n3->n4"}, []string{"n0->n2"}, nil},
	}
	raw, err := os.ReadFile("testdata/a-side-exit-kept-off-a-trunk.json")
	require.NoError(t, err)
	kept, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	check := func(t *testing.T, g model.Graph, dir model.Direction) {
		t.Helper()
		g.Direction = dir
		pg, err := Layout(context.Background(), g, screen(), nil)
		require.NoError(t, err)
		for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
			assert.NotEqual(t, "C9.2", v.Rule, "%s %s: %s", dir, v.Subject, v.Detail)
		}
		if m := metrics.Measure(pg, metrics.ScreenOptions(dir, ids(g))); m.Jogs > 0 {
			for _, e := range pg.Edges {
				t.Logf("%s %s %v", dir, e.ID, e.Points)
			}
			t.Errorf("%s: %d micro-jogs", dir, m.Jogs)
		}
	}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, c := range cases {
			g := graph(t, nil, c.specs...)
			t.Run(c.name+"/"+dir.String(), func(t *testing.T) { check(t, g, dir) })
			specs := slices.DeleteFunc(slices.Clone(c.specs), func(s string) bool { return slices.Contains(c.trunk, s) })
			g = graph(t, nil, append(specs, c.control...)...)
			t.Run(c.name+" without a trunk/"+dir.String(), func(t *testing.T) { check(t, g, dir) })
		}
		t.Run("the probe's seed 129/"+dir.String(), func(t *testing.T) { check(t, *kept, dir) })
	}
}

// TestLayout_TrunkJoinsAndGiveWaysAreLogged pins S8's route records of
// the trunk and the side columns' give-way: trunk_joined names the wire
// that joins a trunk and how, by its stops moving onto it, by its port or
// by its side column staying on it (the three cases of
// TestLayout_ASideExitJoinsItsTrunkWithoutAStep, DOWN); column_gave_way
// names a side column that gives way, whether it found a spot or not
// (testdata/back-edge-within-a-cell.json, where n1->n3#0 finds one and
// n1->n3#1 none in the first pass).
func TestLayout_TrunkJoinsAndGiveWaysAreLogged(t *testing.T) {
	records := func(t *testing.T, g model.Graph) []map[string]any {
		t.Helper()
		ctx, buf := layoutdbgtest.Capture()
		_, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err)
		return layoutdbgtest.Records(t, buf)
	}
	has := func(recs []map[string]any, want map[string]any) bool {
		return slices.ContainsFunc(recs, func(r map[string]any) bool {
			for k, v := range want {
				if r[k] != v {
					return false
				}
			}
			return true
		})
	}
	for _, c := range []struct {
		specs    []string
		edge, by string
	}{
		{[]string{"n0", "n2:diamond", "n3", "n4:diamond", "n6:diamond", "n7", "n8", "n9",
			"n0->n4", "n2->n3", "n2->n6", "n3->n9", "n4->n6", "n6->n7", "n6->n8", "n7->n9", "n8->n9"}, "n2->n6#0", "stops"},
		{[]string{"n0:diamond", "n1", "n2:diamond", "n3:diamond", "n0->n3", "n1->n3", "n2->n3"}, "n1->n3#0", "port"},
		{[]string{"n0:diamond", "n1:diamond", "n2:diamond", "n3", "n4",
			"n0->n1", "n0->n2", "n1->n2", "n1->n3", "n2->n4", "n2->n3", "n3->n4"}, "n1->n2#0", "column"},
	} {
		recs := records(t, graph(t, nil, c.specs...))
		assert.True(t, has(recs, map[string]any{"decision": "trunk_joined", "phase": "route", "spec_ref": "S8", "edge": c.edge, "by": c.by}),
			"%s joins its trunk by its %s", c.edge, c.by)
	}
	raw, err := os.ReadFile("testdata/back-edge-within-a-cell.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	recs := records(t, *g)
	assert.True(t, has(recs, map[string]any{"decision": "column_gave_way", "phase": "route", "spec_ref": "S8", "edge": "n1->n3#0", "found": true}))
	assert.True(t, has(recs, map[string]any{"decision": "column_gave_way", "phase": "route", "spec_ref": "S8", "edge": "n1->n3#1", "found": false}))
}

// cascadeOfDecisions is testdata/a-cascade-of-decisions.json's graph, its
// ids for labels.
var cascadeOfDecisions = []string{
	"start", "valid:diamond", "authorized:diamond", "stock:diamond", "invalid", "forbidden", "backorder", "ship", "done",
	"start->valid", "valid->authorized", "valid->invalid", "authorized->stock", "authorized->forbidden",
	"stock->ship", "stock->backorder", "ship->done",
}

// twoCascades is two cascades of three decisions side by side: the
// first, as cascadeOfDecisions, declares its last "no" before its "yes"
// and its first two after; the second, the other way round.
var twoCascades = []string{
	"s1", "v1:diamond", "a1:diamond", "k1:diamond", "i1", "f1", "b1", "sh1", "d1",
	"s2", "v2:diamond", "i2", "a2:diamond", "f2", "k2:diamond", "sh2", "b2", "d2",
	"s1->v1", "v1->a1", "v1->i1", "a1->k1", "a1->f1", "k1->sh1", "k1->b1", "sh1->d1",
	"s2->v2", "v2->a2", "v2->i2", "a2->k2", "a2->f2", "k2->sh2", "k2->b2", "sh2->d2",
}

// TestLayout_ACascadesNoBranchesLeaveOneSide pins S6's Cascades on one
// side on the finished layout, in every direction, on screen.
// testdata/a-cascade-of-decisions.json chains three decisions by their
// "yes" exits and declares Backorder before Ship, so the seed orders In
// stock?'s "no" on the other side of its "yes" from Valid?'s and
// Authorized?'s, at no crossing either way: S6 moves Backorder beyond
// Ship, and the three "no" exits leave their diamonds on one side. So
// they do with the cascade inside a group, whose level S6 orders on its
// own. Two cascades side by side each take the side most of their own
// decisions take: the second, declared with its first two "no" branches
// on the other side and its last one on the first's, takes the other
// side, where one side for the whole layer would turn it. The text
// profile takes no cascade move, and every "no" keeps the side its
// declaration gives it.
func TestLayout_ACascadesNoBranchesLeaveOneSide(t *testing.T) {
	raw, err := os.ReadFile("testdata/a-cascade-of-decisions.json")
	require.NoError(t, err)
	flat, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	grouped := *flat
	grouped.Groups = []model.Group{{ID: "checks", Label: "Checks",
		Contains: []string{"valid", "authorized", "stock", "invalid", "forbidden", "backorder", "ship"}}}
	pair := graph(t, nil, twoCascades...)
	// noSide is the side, across the flow, of diamond node's center that
	// edge id's first point lies on: -1 or 1.
	noSide := func(t *testing.T, pg *model.PositionedGraph, dir model.Direction, node, id string) float64 {
		t.Helper()
		_, mid := flowAxis(center(positioned(t, pg, node)), dir)
		_, first := flowAxis(edge(t, pg, id).Points[0], dir)
		require.NotEqual(t, mid, first, "%s leaves %s off its axis", id, node)
		return math.Copysign(1, first-mid)
	}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			name := dir.String() + "/screen"
			if text {
				name = dir.String() + "/text"
			}
			for _, c := range []struct {
				name string
				g    model.Graph
			}{{"flat", *flat}, {"grouped", grouped}} {
				t.Run(name+"/"+c.name, func(t *testing.T) {
					pg, _ := layLogged(t, c.g, dir, text)
					valid := noSide(t, pg, dir, "valid", "valid->invalid#0")
					assert.Equal(t, valid, noSide(t, pg, dir, "authorized", "authorized->forbidden#0"), "Authorized?'s no on Valid?'s side")
					if text {
						assert.Equal(t, -valid, noSide(t, pg, dir, "stock", "stock->backorder#0"), "In stock?'s no on its declared side")
						return
					}
					assert.Equal(t, valid, noSide(t, pg, dir, "stock", "stock->backorder#0"), "In stock?'s no on Valid?'s side")
				})
			}
			t.Run(name+"/side by side", func(t *testing.T) {
				pg, _ := layLogged(t, pair, dir, text)
				last := 1.0 // the side of each cascade's last no, against its first
				if text {
					last = -1
				}
				for _, k := range []string{"1", "2"} {
					v := noSide(t, pg, dir, "v"+k, "v"+k+"->i"+k+"#0")
					assert.Equal(t, v, noSide(t, pg, dir, "a"+k, "a"+k+"->f"+k+"#0"), "cascade %s: a%s's no on v%s's side", k, k, k)
					assert.Equal(t, last*v, noSide(t, pg, dir, "k"+k, "k"+k+"->b"+k+"#0"), "cascade %s: k%s's no against v%s's", k, k, k)
				}
				assert.Equal(t, -noSide(t, pg, dir, "v1", "v1->i1#0"), noSide(t, pg, dir, "v2", "v2->i2#0"), "the cascades on opposite sides")
			})
		}
	}
}

// side is the side of node c's center, across the flow, where edge id's
// route runs farthest out: -1 or 1.
func side(t *testing.T, pg *model.PositionedGraph, dir model.Direction, id string) int {
	t.Helper()
	c := positioned(t, pg, "c")
	far := 0.0
	for _, p := range edge(t, pg, id).Points {
		off := p.X - c.X
		if dir == model.Right || dir == model.Left {
			off = p.Y - c.Y
		}
		if math.Abs(off) > math.Abs(far) {
			far = off
		}
	}
	require.NotZero(t, far, "%s leaves c's axis", id)
	if far < 0 {
		return -1
	}
	return 1
}

func TestLayout_ASideColumnKeepsItsReach(t *testing.T) {
	// n1->n0#1 is reversed and leaves cylinder n1 at a side face. Under
	// DOWN and UP the dummy column it runs along lies 19.89 px out from
	// that side, 0.11 px inside Reach; a snap of its column toward the
	// dummy would leave a 19.89 px stub (C7), so the dummy moves to the
	// column instead (S8, Stops). (A random graph, found by a search with
	// the column's give-way undone; it needs every node and edge, and its
	// labels' widths put the dummy within the snap of Reach.)
	g := graph(t, map[string]string{"n0": "staging Deploy", "n1": "Rollbacks", "n2": "Lint", "n3": "Fix Deploy"},
		"n0:parallelogram", "n1:cylinder", "n2:diamond", "n3:diamond", "n1->n2", "n0->n2", "n1->n0", "n1->n0", "n3->n1", "n2->n3")
	for _, dir := range []model.Direction{model.Down, model.Up} {
		g.Direction = dir
		pg := lay(t, g, screen(), dir)
		back := edge(t, pg, "n1->n0#1").Points
		n1 := positioned(t, pg, "n1")
		assert.Equal(t, n1.Y, back[0].Y, "%s: leaves n1's side at its middle", dir)
		assert.InDelta(t, 20.0, math.Abs(back[1].X-back[0].X), 1e-9, "%s: the column Reach outside the side", dir)
	}
}

// TestLayout_PinnedSideColumnsJoinTheSecondPass pins S8's second pass on
// pinned nodes: the counter-flow ends of l->top and r->top attach at the
// facing side vertices of diamonds l and r, the only side attachments of
// the level, so place runs again and keeps room for both columns (S7),
// Reach out of each and InLaneGap between them, and route replays once.
func TestLayout_PinnedSideColumnsJoinTheSecondPass(t *testing.T) {
	g := graph(t, nil, "top:diamond->l:diamond", "top->r:diamond", "l->top", "r->top")
	pg, _, replays := routes(t, g)
	assert.Equal(t, 1, replays, "one replayed route")
	var l, r model.PositionedNode
	for _, n := range pg.Nodes {
		switch n.ID {
		case "l":
			l = n
		case "r":
			r = n
		}
	}
	cfg := screen()
	assert.GreaterOrEqual(t, (r.X-r.Width/2)-(l.X+l.Width/2), 2*cfg.Reach+cfg.InLaneGap-1e-9, "l's right side and r's left side")
}

// TestLayout_FacingPinnedColumnsRunApart pins S7's facing room with S8's
// column rule, end to end: l->top's and r->top's columns face each other
// between diamonds l and r and both aim over top's center. The second pass
// keeps room for both (TestLayout_PinnedSideColumnsJoinTheSecondPass), and
// since each column moves out only where it keeps InLaneGap from the
// other, they run InLaneGap apart, not on one x.
func TestLayout_FacingPinnedColumnsRunApart(t *testing.T) {
	g := graph(t, nil, "top:diamond->l:diamond", "top->r:diamond", "l->top", "r->top")
	pg, _, _ := routes(t, g)
	lt, rt := edge(t, pg, "l->top#0").Points, edge(t, pg, "r->top#0").Points
	require.Greater(t, len(lt), 1)
	require.Greater(t, len(rt), 1)
	assert.GreaterOrEqual(t, rt[1].X-lt[1].X, screen().InLaneGap-1e-9, "l's right column and r's left column: %v, %v", lt, rt)
}

// TestLayout_ArrivalsGiveWayToAPinnedNodesExits pins S8's diamonds and
// circles end to end, through the second pass: diamond n0 forms a
// two-cycle one hop apart with each of diamonds n1 and n2 (the random
// probe's seed 145), so the reversed n1->n0 and n2->n0 arrive at n0 and
// claim both of its side vertices. The one on the side the farther-heading
// exit heads for gives way and shares the other side, the replay keeps
// those sides, and n0's two exits leave from their own vertices (C8.5):
// one from the side vertex the arrivals left, the other from the
// out-vertex. The layout meets the whole contract, in every direction.
func TestLayout_ArrivalsGiveWayToAPinnedNodesExits(t *testing.T) {
	g := graph(t, nil, "n0:diamond->n1:diamond", "n1->n0", "n2:diamond->n0", "n0->n2")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			pg := lay(t, g, screen(), dir)
			i := slices.IndexFunc(pg.Nodes, func(n model.PositionedNode) bool { return n.ID == "n0" })
			require.GreaterOrEqual(t, i, 0)
			n := pg.Nodes[i]
			// n0's vertices in the output frame: its two side vertices on
			// the cross axis, and its out-vertex downstream
			w, h := n.Width/2, n.Height/2
			vertices := map[string]model.Point{"side1": {X: n.X - w, Y: n.Y}, "side2": {X: n.X + w, Y: n.Y}, "out": {X: n.X, Y: n.Y + h}}
			switch dir {
			case model.Up:
				vertices["out"] = model.Point{X: n.X, Y: n.Y - h}
			case model.Right, model.Left:
				vertices = map[string]model.Point{"side1": {X: n.X, Y: n.Y - h}, "side2": {X: n.X, Y: n.Y + h}, "out": {X: n.X + w, Y: n.Y}}
				if dir == model.Left {
					vertices["out"] = model.Point{X: n.X - w, Y: n.Y}
				}
			}
			at := func(p model.Point) string {
				for _, name := range []string{"side1", "side2", "out"} {
					if v := vertices[name]; math.Abs(p.X-v.X) < 1e-6 && math.Abs(p.Y-v.Y) < 1e-6 {
						return name
					}
				}
				return "none"
			}
			first := func(id string) model.Point { return edge(t, pg, id).Points[0] }
			last := func(id string) model.Point { pts := edge(t, pg, id).Points; return pts[len(pts)-1] }
			arrivals := at(last("n1->n0#0"))
			require.Contains(t, []string{"side1", "side2"}, arrivals, "n1->n0 enters a side vertex of n0")
			assert.Equal(t, arrivals, at(last("n2->n0#0")), "n2->n0 enters the same side vertex")
			want := []string{map[string]string{"side1": "side2", "side2": "side1"}[arrivals], "out"}
			got := []string{at(first("n0->n1#0")), at(first("n0->n2#0"))}
			slices.Sort(want)
			slices.Sort(got)
			assert.Equal(t, want, got, "n0's exits leave the other side vertex and the out-vertex")
		})
	}
}

// TestLayout_AFartherExitSharesALeavingEndsSide pins S8's diamonds and
// circles: diamond m forms a two-cycle with u, where m->u leaves and holds
// a side vertex, and a second two-cycle with b, where b->m arrives and
// holds the other; m's third exit, m->a, heads farther than m->b and
// toward u's side. The farther-heading exit takes that side (C8.5), even
// though a leaving end already holds it: m->a shares it with m->u, m->b
// takes the bottom, and b->m stays on its own side. Dropping S8's clause
// (the one no leaving end holds) means this is the exit's own side
// regardless of what kind of counter-flow end already holds it: the
// arriving end b->m never moves. The layout meets the whole contract, in
// every direction.
func TestLayout_AFartherExitSharesALeavingEndsSide(t *testing.T) {
	g := graph(t, nil, "u->m:diamond", "m->u", "m->b", "b->m", "m->a")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			pg := lay(t, g, screen(), dir)
			i := slices.IndexFunc(pg.Nodes, func(n model.PositionedNode) bool { return n.ID == "m" })
			require.GreaterOrEqual(t, i, 0)
			n := pg.Nodes[i]
			w, h := n.Width/2, n.Height/2
			vertices := map[string]model.Point{"side1": {X: n.X - w, Y: n.Y}, "side2": {X: n.X + w, Y: n.Y}, "out": {X: n.X, Y: n.Y + h}}
			switch dir {
			case model.Up:
				vertices["out"] = model.Point{X: n.X, Y: n.Y - h}
			case model.Right, model.Left:
				vertices = map[string]model.Point{"side1": {X: n.X, Y: n.Y - h}, "side2": {X: n.X, Y: n.Y + h}, "out": {X: n.X + w, Y: n.Y}}
				if dir == model.Left {
					vertices["out"] = model.Point{X: n.X - w, Y: n.Y}
				}
			}
			at := func(p model.Point) string {
				for _, name := range []string{"side1", "side2", "out"} {
					if v := vertices[name]; math.Abs(p.X-v.X) < 1e-6 && math.Abs(p.Y-v.Y) < 1e-6 {
						return name
					}
				}
				return "none"
			}
			first := func(id string) model.Point { return edge(t, pg, id).Points[0] }
			last := func(id string) model.Point { pts := edge(t, pg, id).Points; return pts[len(pts)-1] }
			leaves := at(first("m->u#0"))
			require.Contains(t, []string{"side1", "side2"}, leaves, "m->u leaves a side vertex of m")
			arrives := at(last("b->m#0"))
			require.NotEqual(t, leaves, arrives, "b->m arrives at the side m->u does not hold")
			assert.Equal(t, leaves, at(first("m->a#0")), "m->a, heading farther, shares m->u's side")
			assert.Equal(t, "out", at(first("m->b#0")), "m->b, heading nearer, takes the bottom")
		})
	}
}

// TestLayout_ACycleReleaseOnScreenCrossesOnceLess pins S8's lanes on a
// screen layout, in every direction (the random probe's pinned seed 390,
// shrunk): pinned n5's exits into G1 and n3's into G0 meet in a cycle of
// side-by-side constraints in the channel between the groups. Released,
// the first pick, n3->n7, runs beside another wire and the wires cross
// twice; released instead, n2->n5 runs beside n5->n3, the one pair the
// cycle still leaves side by side, and the wires cross once. In text the
// cycle does not form, and the layout meets the whole contract.
func TestLayout_ACycleReleaseOnScreenCrossesOnceLess(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g := graph(t, nil, "n0:circle", "n2:circle", "n3:circle", "n4:diamond", "n5:parallelogram", "n7:circle",
			"n3->n7", "n2->n5", "n5->n3", "n5->n4")
		g = grouped(g, model.Group{ID: "g0", Label: "G0", Contains: []string{"n0", "n5", "n7"}},
			model.Group{ID: "g1", Label: "G1", Contains: []string{"n2", "n3"}})
		g.Direction = dir
		t.Run("screen/"+dir.String(), func(t *testing.T) {
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			var got []string
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
				got = append(got, v.Rule+" "+v.Subject+": "+v.Detail)
			}
			assert.Equal(t, []string{"C9.2 n2->n5#0: segment 1 is 4.00 px from segment 2 of edge n5->n3#0, under the 8 px track gap"}, got,
				"only the pair the cycle leaves")
			var routes [][]model.Point
			for _, e := range pg.Edges {
				routes = append(routes, e.Points)
			}
			crossings := 0
			for _, cs := range route.Crossings(routes, 5) {
				crossings += len(cs)
			}
			assert.Equal(t, 1, crossings, "the first pick's order crossed twice")
			var released []any
			for _, r := range layoutdbgtest.Records(t, buf) {
				if r["decision"] == "lane_cycle_released" {
					released = append(released, []any{r["released"], r["instead_of"]})
				}
			}
			assert.Equal(t, []any{[]any{[]any{"n2->n5#0"}, []any{"n3->n7#0"}}}, released, "n2->n5 released instead of n3->n7")
		})
		t.Run("text/"+dir.String(), func(t *testing.T) {
			layText(t, g)
		})
	}
}

// TestLayout_ACycleReleaseKeepsTheContractsCount pins S8's lanes on the
// finished layout, on screen, in every direction: a cycle's release takes
// another unit of its tier only where the contract counts no more pairs of
// verticals on one track or under the track gap, wire by wire. The cases
// are random grouped graphs of many wires converging on diamonds and
// circles, minimal for their defect: a cycle whose other unit, a rail of
// two wires into n9, would cross fewer runs but run n0->n1#0's column
// 2.40 px beside the rail's column, a pair for each wire (DOWN and UP);
// and one whose other unit would cross fewer runs but run n7->n10#0's
// column 4.47 px beside n10->n12#0's, where the first pick's pair lies
// within the contract's tolerance of the track gap (RIGHT and LEFT). With
// the first picks, no two edges run on one track or under the track gap
// (C9).
func TestLayout_ACycleReleaseKeepsTheContractsCount(t *testing.T) {
	cases := []struct {
		name   string
		specs  []string
		groups []model.Group
	}{
		{"a rail beside a column", []string{"n0:diamond", "n1:diamond", "n2:diamond", "n3:circle", "n4:circle", "n6:diamond", "n8", "n9:circle", "n10:diamond",
			"n0->n10", "n0->n1", "n1->n4", "n1->n8", "n2->n9", "n6->n9", "n1->n2", "n1->n2", "n1->n3", "n9->n10", "n9->n10"},
			[]model.Group{{ID: "g0", Label: "G0", Contains: []string{"n1", "n9"}}, {ID: "g1", Label: "G1", Contains: []string{"n2", "n6", "n10"}}}},
		{"a pair under the track gap", []string{"n0:diamond", "n1:diamond", "n2:diamond", "n3", "n4:diamond", "n5:diamond", "n6:diamond", "n7:circle",
			"n8", "n9:diamond", "n10:diamond", "n11", "n12:circle",
			"n1->n5", "n1->n12", "n2->n3", "n2->n3", "n3->n7", "n3->n5", "n4->n11", "n4->n12", "n5->n6", "n5->n7", "n6->n7", "n6->n12",
			"n7->n10", "n8->n9", "n8->n10", "n10->n11", "n10->n12", "n11->n12", "n0->n1", "n0->n2", "n2->n4", "n3->n4", "n7->n9", "n9->n10", "n6->n12"},
			[]model.Group{{ID: "g0", Label: "G0", Contains: []string{"n1", "n5", "n9"}}, {ID: "g1", Label: "G1", Contains: []string{"n2", "n6", "n10"}}}},
	}
	for _, c := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"/"+dir.String(), func(t *testing.T) {
				g := grouped(graph(t, nil, c.specs...), c.groups...)
				g.Direction = dir
				pg, err := Layout(context.Background(), g, screen(), nil)
				require.NoError(t, err)
				for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
					if strings.HasPrefix(v.Rule, "C9") {
						t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
					}
				}
			})
		}
	}
}

// TestLayout_TwoCyclesKeepTheirVerticalsApart pins S8's ports end to end:
// diamond n0 forms a two-cycle one hop apart with each of diamonds n1 and
// n2 (the random probe's seed 145). The back edges' side columns land
// within InLaneGap of a forward edge's port in their channel and give way
// by InLaneGap, a side rail as one: no two edges share a run or run side
// by side (C9), in any direction. (TestLayout_ArrivalsGiveWayToAPinnedNodesExits
// reads the whole contract on this graph.)
func TestLayout_TwoCyclesKeepTheirVerticalsApart(t *testing.T) {
	g := graph(t, nil, "n0:diamond->n1:diamond", "n1->n0", "n2:diamond->n0", "n0->n2")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			pg, err := Layout(context.Background(), g, screen(), nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
				if strings.HasPrefix(v.Rule, "C9") {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
			}
		})
	}
}

// TestLayout_AParallelogramsTopAndBottomPortsLineUp pins S8's Shape ports
// for a parallelogram under DOWN and UP: both faces take the stretch its
// top and bottom edges share, so a lone port on each lies on the node's
// center line, and two ports on each line up across the node.
func TestLayout_AParallelogramsTopAndBottomPortsLineUp(t *testing.T) {
	positioned := func(pg *model.PositionedGraph, id string) model.PositionedNode {
		for _, n := range pg.Nodes {
			if n.ID == id {
				return n
			}
		}
		t.Fatalf("no node %s", id)
		return model.PositionedNode{}
	}
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run("one in, one out, "+dir.String(), func(t *testing.T) {
			g := model.Graph{
				Direction: dir,
				Nodes: []model.Node{
					{ID: "start", Label: "Start", Shape: model.ShapeRounded},
					{ID: "input", Label: "Read input", Shape: model.ShapeParallelogram},
					{ID: "check", Label: "Check", Shape: model.ShapeRect},
				},
				Edges: []model.Edge{{ID: "in", From: "start", To: "input"}, {ID: "out", From: "input", To: "check"}},
			}
			pg := lay(t, g, screen(), dir)
			p := positioned(pg, "input")
			in, out := edge(t, pg, "in").Points, edge(t, pg, "out").Points
			assert.InDelta(t, p.X, in[len(in)-1].X, 1e-6, "the in-port is on the center line")
			assert.InDelta(t, p.X, out[0].X, 1e-6, "the out-port is on the center line")
		})
		t.Run("two in, two out, "+dir.String(), func(t *testing.T) {
			g := model.Graph{
				Direction: dir,
				Nodes: []model.Node{
					{ID: "a", Label: "Alpha", Shape: model.ShapeRect}, {ID: "b", Label: "Beta", Shape: model.ShapeRect},
					{ID: "p", Label: "A wide parallelogram", Shape: model.ShapeParallelogram},
					{ID: "c", Label: "Gamma", Shape: model.ShapeRect}, {ID: "d", Label: "Delta", Shape: model.ShapeRect},
				},
				Edges: []model.Edge{
					{ID: "ap", From: "a", To: "p"}, {ID: "bp", From: "b", To: "p"},
					{ID: "pc", From: "p", To: "c"}, {ID: "pd", From: "p", To: "d"},
				},
			}
			pg := lay(t, g, screen(), dir)
			ins := []float64{last(edge(t, pg, "ap").Points).X, last(edge(t, pg, "bp").Points).X}
			outs := []float64{edge(t, pg, "pc").Points[0].X, edge(t, pg, "pd").Points[0].X}
			sort.Float64s(ins)
			sort.Float64s(outs)
			assert.InDeltaSlice(t, ins, outs, 1e-6, "the in-ports and the out-ports line up")
		})
	}
}

// TestLayout_TheRailClauseCountsASelfLoopOnTheRail pins S7's rail clause
// on a side vertex an exit shares with a self-loop (a grouped random
// graph): diamond n1's two exits take its left and right vertices, so its
// loop n1->n1 leaves the right one too (S8, Self-loops), a side rail that
// the router never moves out. n3's port lies 8 px beyond that column on
// the baseline, which counted alone would have reached it: the exit is
// forced onto the column, and n1->n3 routes as an L, three points, in
// every direction, where it jogged below the column (five points). The
// control: n1->n0, alone on n1's other side vertex, an L either way.
func TestLayout_TheRailClauseCountsASelfLoopOnTheRail(t *testing.T) {
	raw, err := os.ReadFile("testdata/exit-beside-a-self-loop.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			pg := lay(t, *g, screen(), dir)
			lone := edge(t, pg, "n1->n0#0").Points
			assert.Len(t, lone, 3, "n1->n0 is an L: %v", lone)
			railed := edge(t, pg, "n1->n3#0").Points
			assert.Len(t, railed, 3, "n1->n3 is an L: %v", railed)
		})
	}
}

// TestLayout_BackEdgeRunsStraightFromItsFace pins S7's face links: a
// decision's "no" branch leads to a node whose back edge returns to the
// node before the decision (edit->draft; log->parse, beside a self-loop on
// the "yes" branch's node). The back edge keeps its port on its node's
// in-face and attaches at its target's side, so its dummy, both of whose
// hops end at counter-flow ends, has no act 2 link; under DOWN and UP act 1
// leaves it beside the "no" L, and the wire would leave its port, jog to the
// dummy's column and turn into its target: three bends. The face link
// moves the dummy onto the port once act 2 is done (logged as moved), and
// the back edge runs from the face straight on to its target's row: one
// bend. Under RIGHT and LEFT act 1 leaves the dummy within Span of the
// port: the face link moves log->parse's the rest of the way, and holds
// edit->draft's, the decision beside it in its layer, where the router
// slides the port onto the dummy's column instead (S8, Stops); one bend
// either way. In the text profile, under DOWN and UP, the back edge takes
// one bend too, its dummy within a cell of the port; under RIGHT and LEFT
// its end on its target stays on a face there, with no side to attach at,
// so it has no face link.
func TestLayout_BackEdgeRunsStraightFromItsFace(t *testing.T) {
	for _, c := range []struct{ file, edge, from string }{
		{"testdata/back-edge-from-a-branch.json", "edit->draft#0", "edit"},
		{"testdata/back-edge-from-a-branch-beside-a-loop.json", "log->parse#0", "log"},
	} {
		raw, err := os.ReadFile(c.file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		for _, text := range []bool{false, true} {
			for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
				sideways := dir == model.Right || dir == model.Left
				if text && sideways {
					continue // no face link: the end on the target stays on a face
				}
				name := strings.TrimSuffix(strings.TrimPrefix(c.file, "testdata/"), ".json") + "_" + dir.String()
				if text {
					name += "_text"
				}
				t.Run(name, func(t *testing.T) {
					pg, recs := layLogged(t, *g, dir, text)
					back := edge(t, pg, c.edge).Points
					require.Len(t, back, 3, "%s takes one bend: %v", c.edge, back)
					n := positioned(t, pg, c.from)
					extent := n.Height
					if sideways {
						extent = n.Width
					}
					assert.InDelta(t, along(center(n), dir)-extent/2, along(back[0], dir), 1e-6, "%s leaves %s's in-face", c.edge, c.from)
					_, a0 := flowAxis(back[0], dir)
					_, a1 := flowAxis(back[1], dir)
					assert.InDelta(t, a0, a1, 1e-6, "%s runs from its port along the flow: %v", c.edge, back)
					if sideways || text {
						return
					}
					moved := false
					for _, r := range recs {
						if r["decision"] == "face_linked" && r["edge"] == c.edge {
							moved = r["moved"] == true
						}
					}
					assert.True(t, moved, "the face link moves %s's dummy onto its port", c.edge)
				})
			}
		}
	}
}

// TestLayout_ATextFaceLinkMovesNothingUnderOneCell pins S7's face links
// in the text profile (a random graph): the back edge n1->n3 keeps its
// port on n1's face and attaches at n3's side. Under RIGHT and LEFT act 2
// leaves its dummy 0.96 of a cell off the port, a residual the face link
// leaves alone: the router slides the port onto the dummy's column (S8,
// Stops), and the back edge is an L, three points, where the dummy moved
// onto the port would leave the wire a jog of one row (five points). The
// control: under DOWN and UP the residual is 1.31 cells, the face link
// moves the dummy, and the back edge is an L too.
func TestLayout_ATextFaceLinkMovesNothingUnderOneCell(t *testing.T) {
	raw, err := os.ReadFile("testdata/back-edge-within-a-cell.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg, recs := layLogged(t, *g, dir, true)
			back := edge(t, pg, "n1->n3#0").Points
			assert.Len(t, back, 3, "n1->n3 is an L: %v", back)
			var linked []map[string]any
			for _, r := range recs {
				if r["decision"] == "face_linked" && r["edge"] == "n1->n3#0" {
					linked = append(linked, r)
				}
			}
			if dir == model.Right || dir == model.Left {
				assert.Empty(t, linked, "no face link acts under a cell")
				return
			}
			require.Len(t, linked, 1)
			assert.Equal(t, true, linked[0]["moved"], "a residual over a cell moves the dummy")
		})
	}
}

// TestLayout_AJogIntoAPinnedInVertexKeepsTheTrackGap pins S8's trunk on
// the finished layout, on screen, in every direction: a wire that reaches
// a pinned node's in-vertex by a jog of a few px never comes down beside
// the trunk the other wires into the vertex feed, within the track gap
// (C9.2). A side rail that lands beside the trunk moves out onto it as one
// (Ports), its wires into the vertex straight on it, an end of it that
// goes elsewhere leaving it a lane above the converging jogs (Lanes),
// unless that end and a converging wire would swap columns there; a jog
// whose column may not move onto the trunk keeps off the vertex's rail
// and joins the trunk a lane above it (Lanes). The first four cases are
// random small graphs, minimal for their defect (no node or edge could go
// without losing it): diamond n0's side exit into circle n2 leaves group
// g0 on an anchored port 4 px beside n2's in-vertex, where n3's exit
// converges (DOWN and UP); diamond n1's side column into circle n0, which
// diamond n3's facing column holds back, lands 4 px beside n0's
// in-vertex, where n1's other exit and n3's converge (every direction);
// diamond n3's two pairs of edges into n1 and n2 leave two side rails 2.68
// and 13.32 px inside the in-vertices (RIGHT and LEFT); and diamond n5's
// side rail, two ends into circle n2 and two into rect n0, lands 4.84 px
// inside n2's in-vertex, where n4's exit converges (RIGHT and LEFT). The
// fifth is a graph of many wires converging on diamonds and circles,
// minimal for its defect too: under RIGHT and LEFT diamond n0's side rail
// lands 4.05 px inside circle n5's in-vertex, and its end n0->n3#0 would
// leave n5's trunk for circle n3's in-vertex, within InLaneGap of the side
// column n2->n5#0 enters the channel on, converging on n5 too: the two
// would swap columns (C9.1, had the rail joined the trunk), so the rail
// stays and n0->n5#0's near jog keeps off n5's rail. Each
// logs, where it had its defect, the rail that parts or the converging
// end of the rail that joins its trunk. The controls, in every direction:
// the first two cases without the exit their near jog converges with.
func TestLayout_AJogIntoAPinnedInVertexKeepsTheTrackGap(t *testing.T) {
	cases := []struct {
		name    string
		specs   []string
		group   []string          // g0's nodes, if any
		control string            // the edge the control drops
		record  map[string]any    // the record the case logs where it had its defect, by the fields it names
		dirs    []model.Direction // where it had its defect
	}{
		{"an anchored port beside a trunk", []string{"n0:diamond", "n1:diamond", "n2:circle", "n3:circle",
			"n2->n1", "n0->n2", "n3->n2", "n0->n1", "n3->n1"}, []string{"n0", "n3"}, "n3->n2",
			map[string]any{"decision": "rail_parted", "node": "n2", "near": []any{"n0->n2#0"}}, []model.Direction{model.Down, model.Up}},
		{"a held column beside a trunk", []string{"n0:circle", "n1:diamond", "n2:circle", "n3:diamond",
			"n0->n3", "n3->n0", "n1->n0", "n1->n0", "n2->n3", "n2->n1"}, nil, "n3->n0",
			map[string]any{"decision": "rail_parted", "node": "n0", "near": []any{"n1->n0#0"}}, []model.Direction{model.Down, model.Up, model.Right, model.Left}},
		{"side rails beside two trunks", []string{"n0:circle", "n1:diamond", "n2:circle", "n3:diamond",
			"n3->n2", "n3->n1", "n3->n1", "n3->n2"}, nil, "",
			map[string]any{"decision": "trunk_joined", "by": "rail", "edge": "n3->n1#0"}, []model.Direction{model.Right, model.Left}},
		{"a side rail with an end elsewhere", []string{"n0", "n1:parallelogram", "n2:circle", "n3:circle", "n4:diamond", "n5:diamond", "n6:circle",
			"n1->n3", "n5->n0", "n5->n2", "n5->n0", "n3->n2", "n4->n2", "n5->n6", "n0->n1", "n5->n2", "n5->n3", "n0->n1", "n2->n1"}, nil, "",
			map[string]any{"decision": "trunk_joined", "by": "rail", "edge": "n5->n2#0"}, []model.Direction{model.Right, model.Left}},
		{"a side rail whose end would swap columns on a trunk", []string{"n0:diamond", "n1:diamond", "n2:diamond", "n3:circle", "n4", "n5:circle",
			"n6", "n7", "n8:diamond", "n9", "n10", "n11:diamond", "n0->n6", "n0->n11", "n1->n2", "n1->n4", "n2->n10", "n2->n10", "n3->n8",
			"n4->n5", "n4->n5", "n5->n8", "n5->n7", "n6->n9", "n7->n8", "n7->n9", "n8->n10", "n8->n9", "n9->n10", "n10->n11", "n10->n11",
			"n1->n3", "n2->n3", "n0->n3", "n0->n5", "n2->n5", "n3->n8", "n6->n8"}, nil, "",
			map[string]any{"decision": "rail_parted", "node": "n5", "near": []any{"n0->n5#0"}}, []model.Direction{model.Right, model.Left}},
	}
	has := func(recs []map[string]any, want map[string]any) bool {
		return slices.ContainsFunc(recs, func(r map[string]any) bool {
			for k, v := range want {
				if !reflect.DeepEqual(r[k], v) {
					return false
				}
			}
			return true
		})
	}
	lay := func(t *testing.T, specs, group []string, dir model.Direction) []map[string]any {
		t.Helper()
		g := graph(t, nil, specs...)
		if group != nil {
			g.Groups = []model.Group{{ID: "g0", Label: "G0", Contains: group}}
		}
		g.Direction = dir
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err)
		for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
			t.Errorf("%s %s %s: %s", dir, v.Rule, v.Subject, v.Detail)
		}
		return layoutdbgtest.Records(t, buf)
	}
	for _, c := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"/"+dir.String(), func(t *testing.T) {
				recs := lay(t, c.specs, c.group, dir)
				if !slices.Contains(c.dirs, dir) {
					return
				}
				assert.True(t, has(recs, c.record), "%s: the case logs %v", dir, c.record)
			})
			if c.control == "" {
				continue
			}
			t.Run(c.name+" without "+c.control+"/"+dir.String(), func(t *testing.T) {
				specs := slices.Clone(c.specs)
				specs = slices.Delete(specs, slices.Index(specs, c.control), slices.Index(specs, c.control)+1)
				lay(t, specs, c.group, dir)
			})
		}
	}
}

// TestLayout_TwoWiresThatNearlySwapColumnsKeepTheTrackGap pins S8's lanes
// on the finished layout, on screen, in every direction: two jogs of one
// channel that nearly swap columns, each reaching its lane within
// InLaneGap of the column the other leaves its lane on, would run two
// verticals side by side in either lane order (C9.2), so one of their
// stops moves to InLaneGap from the stop it faces, on its own side of it,
// and the lane order keeps them apart. The cases are random small graphs,
// minimal for their defect (no node or edge could go without losing it):
// group g0's anchored ports feed diamond n1, one 2.73 px inside the side
// column back edge n1->n0#0 leaves n1 on, which takes the port 5.19 px
// beside n1's in-vertex, and n3->n4#0's port 16 px out holds the column's
// give-way off every spot its steps reach, so the column moves out to
// exactly InLaneGap from both ports (RIGHT and LEFT, the probe's seed 79
// remade small); two parallel wires from circle n3 to diamond n2 (RIGHT
// and LEFT); diamond n4's exit into circle n5 in group g0, beside
// n0->n4#0's run into n4 (every direction); and src's fan into n4 and the
// two groups' copies of it, src->n4_c1#0 nearly swapping with
// n0->n4_c0#0, src's wire moving off under DOWN and UP and n0's under
// RIGHT and LEFT (every direction, the probe's congruent seed 205 remade
// small, a congruent fan's near swap). Each logs, where it had its defect,
// the near swap and the edge whose stop moved. The control, in
// every direction: the first case without n3->n4, whose column gives way
// by a step.
func TestLayout_TwoWiresThatNearlySwapColumnsKeepTheTrackGap(t *testing.T) {
	g0 := func(nodes ...string) []model.Group { return []model.Group{{ID: "g0", Label: "G0", Contains: nodes}} }
	fan := []string{"n0:cylinder", "n1:parallelogram", "n3:cylinder", "n4", "n5:parallelogram", "src", "n2_c0:diamond", "n4_c0", "n4_c1",
		"n1->n0", "n3->n0", "n5->n3", "n1->n3", "n0->n3", "n4->n5", "n0->n4", "src->n4",
		"n5->n4_c0", "n4_c0->n3", "n4_c0->n5", "n0->n4_c0", "src->n4_c0",
		"n5->n4_c1", "n4_c1->n3", "n4_c1->n5", "n0->n4_c1", "src->n4_c1"}
	fanGroups := []model.Group{{ID: "g0_c0", Label: "G0", Contains: []string{"n2_c0", "n4_c0"}}, {ID: "g0_c1", Label: "G0", Contains: []string{"n4_c1"}}}
	cases := []struct {
		name    string
		specs   []string
		groups  []model.Group     // the groups, if any
		moved   string            // the edge whose stop moves where the case had its defect
		dirs    []model.Direction // where it had its defect
		control string            // the edge the control drops
	}{
		{"a side column beside a group's ports", []string{"n0:circle", "n1:diamond", "n3:parallelogram", "n4:circle",
			"n0->n3", "n3->n1", "n3->n4", "n1->n0"}, g0("n0", "n3"), "n1->n0#0", []model.Direction{model.Right, model.Left}, "n3->n4"},
		{"two parallel wires", []string{"n0:cylinder", "n2:diamond", "n3:circle",
			"n3->n2", "n2->n3", "n2->n0", "n3->n2", "n2->n3"}, nil, "n3->n2#0", []model.Direction{model.Right, model.Left}, ""},
		{"an exit beside a run into its node", []string{"n0:parallelogram", "n3", "n4:diamond", "n5:circle",
			"n5->n0", "n4->n5", "n0->n3", "n0->n3", "n0->n4"}, g0("n0", "n5"), "n4->n5#0",
			[]model.Direction{model.Down, model.Up, model.Right, model.Left}, ""},
		{"a fan into a group's copies", fan, fanGroups, "src->n4_c1#0", []model.Direction{model.Down, model.Up}, ""},
		{"a fan into a group's copies, across", fan, fanGroups, "n0->n4_c0#0", []model.Direction{model.Right, model.Left}, ""},
	}
	lay := func(t *testing.T, specs []string, groups []model.Group, dir model.Direction) []map[string]any {
		t.Helper()
		g := graph(t, nil, specs...)
		g.Groups = groups
		g.Direction = dir
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err)
		for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
			t.Errorf("%s %s %s: %s", dir, v.Rule, v.Subject, v.Detail)
		}
		return layoutdbgtest.Records(t, buf)
	}
	for _, c := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"/"+dir.String(), func(t *testing.T) {
				recs := lay(t, c.specs, c.groups, dir)
				if !slices.Contains(c.dirs, dir) {
					return
				}
				assert.True(t, slices.ContainsFunc(recs, func(r map[string]any) bool {
					return r["decision"] == "columns_swapped" && r["near"] == true && r["moved"] == c.moved
				}), "%s: a near swap moves %s", dir, c.moved)
			})
			if c.control == "" {
				continue
			}
			t.Run(c.name+" without "+c.control+"/"+dir.String(), func(t *testing.T) {
				specs := slices.Clone(c.specs)
				specs = slices.Delete(specs, slices.Index(specs, c.control), slices.Index(specs, c.control)+1)
				lay(t, specs, c.groups, dir)
			})
		}
	}
}

// TestLayout_APortNoStepClearsTakesTheSpotExactlyBesideTheEndsItMustClear pins
// S8's ports on the finished layout, on screen, in every direction: a port that
// lands within InLaneGap of other ports and finds no clear spot among its steps
// takes the nearest spot exactly InLaneGap beside them, where it passes no
// other end of its node, leaves its wire no jog under Q2's floor and the
// channel's lane order releases no more units from a cycle than it does now.
// The cases are random small graphs, minimal for their defect: group g1's
// terminals 16 apart feed cylinder n0, whose in-ports n7->n0#0 and n7->n0#1
// land 6.7 and 2.6 px beside the terminal of back edge n0->n5#0, whose side
// column, Reach out and hemmed by a terminal 5.6 px off, cannot give way; their
// steps all land beside another terminal, the two take the spots between them
// and the side column keeps the track gap (RIGHT and LEFT, the probe's
// congruent seed 388 remade small); and rects n0 and n1 feeding diamonds, where
// n1->n2#1's port keeps off the spot beside n2's trunk, which would leave it a
// jog under Q2's floor into the trunk and part it from the rail there, so that
// the lane order would run n0->n2#0 across n0->n4#0 twice, and n1->n5#0's port
// takes its spot beside (RIGHT and LEFT). Each logs, where it had its defect, a
// port taking a spot beside.
func TestLayout_APortNoStepClearsTakesTheSpotExactlyBesideTheEndsItMustClear(t *testing.T) {
	cases := []struct {
		name   string
		specs  []string
		groups []model.Group
		beside []string          // the edges whose port takes a spot beside, where the case had its defect
		stays  []string          // the edges whose port finds no spot there and stays
		apart  [2]string         // two edges that must not cross there, if any
		dirs   []model.Direction // where it had its defect
	}{
		{"terminals feeding a cylinder", []string{"n0:cylinder", "n1:hexagon", "n2:hexagon", "n5:cylinder", "n6:rounded", "n7:hexagon", "n8:cylinder",
			"n7->n2", "n6->n0", "n1->n5", "n7->n0", "n7->n0", "n0->n5", "n1->n8", "n0->n8"},
			[]model.Group{{ID: "g0", Label: "G0", Contains: []string{"n2", "n5", "n6"}}, {ID: "g1", Label: "G1", Contains: []string{"n0", "n1"}}},
			[]string{"n7->n0#0", "n7->n0#1"}, nil, [2]string{}, []model.Direction{model.Right, model.Left}},
		{"rects feeding diamonds", []string{"n0", "n1", "n2:diamond", "n3:diamond", "n4:diamond", "n5:diamond",
			"n0->n3", "n1->n3", "n0->n2", "n1->n2", "n1->n2", "n1->n4", "n1->n4", "n0->n4", "n0->n5", "n1->n5"},
			nil, []string{"n1->n5#0"}, []string{"n1->n2#1"}, [2]string{"n0->n2#0", "n0->n4#0"}, []model.Direction{model.Right, model.Left}},
	}
	for _, c := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"/"+dir.String(), func(t *testing.T) {
				g := graph(t, nil, c.specs...)
				g.Groups = c.groups
				g.Direction = dir
				ctx, buf := layoutdbgtest.Capture()
				pg, err := Layout(ctx, g, screen(), nil)
				require.NoError(t, err)
				for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
					t.Errorf("%s %s %s: %s", dir, v.Rule, v.Subject, v.Detail)
				}
				if !slices.Contains(c.dirs, dir) {
					return
				}
				recs := layoutdbgtest.Records(t, buf)
				for _, e := range c.beside {
					assert.True(t, slices.ContainsFunc(recs, func(r map[string]any) bool {
						return r["decision"] == "port_gave_way" && r["edge"] == e && r["beside"] == true
					}), "%s: %s's port takes a spot beside", dir, e)
				}
				for _, e := range c.stays {
					assert.True(t, slices.ContainsFunc(recs, func(r map[string]any) bool {
						return r["decision"] == "port_gave_way" && r["edge"] == e && r["found"] == false
					}), "%s: %s's port finds no spot and stays", dir, e)
				}
				if c.apart[0] == "" {
					return
				}
				var routes [][]model.Point
				for _, id := range c.apart {
					for _, e := range pg.Edges {
						if e.ID == id {
							routes = append(routes, e.Points)
						}
					}
				}
				require.Len(t, routes, 2)
				assert.Empty(t, route.Crossings(routes, 0)[1], "%s: %s and %s do not cross", dir, c.apart[0], c.apart[1])
			})
		}
	}
}

// TestLayout_ATwoCycleEndKeptOnItsFaceCrossesNothingInText pins S8's
// ports on a two-cycle whose back edge attaches at one side only, in the
// text profile, in every direction: in
// testdata/a-two-cycle-beside-a-long-back-edge.json the loop tune->train
// leaves Train model at a side, while at Hyperparam tune the row refuses
// its column, good->feat's dummy lying within the node clearance of it
// (S8, Side attachments: measured from the dummy's box), so that end keeps
// its port on Hyperparam tune's face toward Train model. The tie of the two
// ends there, a bundle of one-hop edges between the same two nodes, goes
// by the side the far end attaches at, before edge order: the loop's port
// lies on the side its wire runs to, and the two wires cross nothing (by
// edge order alone they crossed once). The controls, where the end
// attaches at Hyperparam tune's side and no tie arises: the screen layout,
// and the text layout without good->feat, which crossed nothing before
// the tie by side either.
func TestLayout_ATwoCycleEndKeptOnItsFaceCrossesNothingInText(t *testing.T) {
	for _, dir := range textDirs {
		t.Run(dir.String()+"_control", func(t *testing.T) {
			_, pg := example(t, "a-two-cycle-beside-a-long-back-edge.json", dir, func(g *model.Graph) {
				g.Edges = slices.DeleteFunc(g.Edges, func(e model.Edge) bool { return e.From == "good" && e.To == "feat" })
			})
			for _, e := range pg.Edges {
				assert.Empty(t, e.Crossings, "without good->feat %s crosses nothing", e.ID)
			}
			tune, loop := box(positioned(t, pg, "tune")), edge(t, pg, "tune->train#0").Points
			side := map[model.Direction]float64{model.Down: loop[0].X, model.Up: loop[0].X, model.Right: loop[0].Y, model.Left: loop[0].Y}[dir]
			lo, hi := tune[0], tune[2]
			if dir == model.Right || dir == model.Left {
				lo, hi = tune[1], tune[3]
			}
			assert.True(t, side == lo || side == hi, "without good->feat the loop leaves Hyperparam tune at a side: %v", loop)
		})
		t.Run(dir.String(), func(t *testing.T) {
			g, pg := example(t, "a-two-cycle-beside-a-long-back-edge.json", dir, nil)
			for _, v := range textCheck(g, pg, dir) {
				t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
			}
			for _, e := range pg.Edges {
				assert.Empty(t, e.Crossings, "%s crosses nothing", e.ID)
			}
			tune, loop := box(positioned(t, pg, "tune")), edge(t, pg, "tune->train#0").Points
			face := map[model.Direction]float64{model.Down: tune[1], model.Up: tune[3], model.Right: tune[0], model.Left: tune[2]}[dir]
			at := loop[0].Y
			if dir == model.Right || dir == model.Left {
				at = loop[0].X
			}
			assert.Equal(t, face, at, "the loop leaves Hyperparam tune's face toward Train model: %v", loop)

			g.Direction = dir
			screened := lay(t, g, screen(), dir)
			for _, e := range screened.Edges {
				assert.Empty(t, e.Crossings, "on screen %s crosses nothing", e.ID)
			}
		})
	}
}
