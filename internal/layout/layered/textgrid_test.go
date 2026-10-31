package layered

import (
	"context"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLayout_ACrowdedFaceKeepsItsPortsApart pins S8's Shape ports on the
// finished screen layout, for every shape with faces and every direction:
// hub's twenty exits and the heads of ten back edges into it share its
// out-face (two of those may attach at its sides), and every two ports
// on one of its faces lie at least a rake's InLaneGap / 2 apart across
// the flow (C9.2). Spread over its size as S1 measures it, a face of 40
// px would put them 1.3 px apart. The layouts meet the whole contract.
func TestLayout_ACrowdedFaceKeepsItsPortsApart(t *testing.T) {
	var back []string
	for i := range 10 {
		back = append(back, fmt.Sprintf("l%d->hub", i))
	}
	for _, shape := range []string{"", "rounded", "hexagon", "parallelogram", "cylinder"} {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			g := crowded(t, shape, 20, back...)
			g.Direction = dir
			pg := lay(t, g, screen(), dir)
			hub := positioned(t, pg, "hub")
			center, _ := flowAxis(model.Point{X: hub.X, Y: hub.Y}, dir)
			faces := map[bool][]float64{} // by whether the face lies downstream of the center
			for _, e := range pg.Edges {
				for _, end := range []struct {
					node string
					p    model.Point
				}{{e.From, e.Points[0]}, {e.To, e.Points[len(e.Points)-1]}} {
					along, across := flowAxis(end.p, dir)
					if end.node != "hub" || math.Abs(along-center) < 1 {
						continue // another node's end, or one attached at a side, at mid-height
					}
					down := along > center
					faces[down] = append(faces[down], across)
				}
			}
			require.GreaterOrEqual(t, len(faces[true])+len(faces[false]), 28, "%s %q: hub's ports", dir, shape)
			for _, ports := range faces {
				slices.Sort(ports)
				for i := 1; i < len(ports); i++ {
					assert.GreaterOrEqual(t, ports[i]-ports[i-1], 4-1e-6, "%s %q: ports %d and %d of a face: %v", dir, shape, i-1, i, ports)
				}
			}
		}
	}
}

func TestLayout_TextPortsGetTheirOwnCells(t *testing.T) {
	g := fanOut(t, 10, "l0->m", "l1->m", "l2->m")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			pg, err := Layout(context.Background(), g, TextConfig(dir), nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.TextLimits(dir), Direction: dir, EdgeIDs: ids(g), Text: true}) {
				t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
			}
			// the cell a port lies in, across its face: a column under DOWN
			// and UP, a row under RIGHT and LEFT
			cell := func(p model.Point) int { return int(math.Floor(p.X / 8)) }
			lo := func(n model.PositionedNode) int { return int((n.X - n.Width/2) / 8) }
			hi := func(n model.PositionedNode) int { return int((n.X+n.Width/2)/8) - 1 }
			if dir == model.Right || dir == model.Left {
				cell = func(p model.Point) int { return int(math.Floor(p.Y / 16)) }
				lo = func(n model.PositionedNode) int { return int((n.Y - n.Height/2) / 16) }
				hi = func(n model.PositionedNode) int { return int((n.Y+n.Height/2)/16) - 1 }
			}
			for _, face := range []struct {
				node string
				end  func(model.PositionedEdge) (string, model.Point)
			}{
				{"hub", func(e model.PositionedEdge) (string, model.Point) { return e.From, e.Points[0] }},
				{"m", func(e model.PositionedEdge) (string, model.Point) { return e.To, e.Points[len(e.Points)-1] }},
			} {
				n := pg.Nodes[slices.IndexFunc(pg.Nodes, func(n model.PositionedNode) bool { return n.ID == face.node })]
				seen := map[int]bool{}
				for _, e := range pg.Edges {
					id, p := face.end(e)
					if id != face.node {
						continue
					}
					c := cell(p)
					assert.False(t, seen[c], "%s: two ports on cell %d", face.node, c)
					seen[c] = true
					assert.Greater(t, c, lo(n), "%s: a port inside the corner", face.node)
					assert.Less(t, c, hi(n), "%s: a port inside the corner", face.node)
					if dir == model.Down || dir == model.Up {
						assert.Equal(t, 4.0, math.Mod(p.X, 8), "%s: port not centered on cell %d", face.node, c)
					} else {
						assert.Equal(t, 8.0, math.Mod(p.Y, 16), "%s: port not centered on cell %d", face.node, c)
					}
				}
			}
		})
	}
}

func TestLayout_TextLanesSitOnTheCellGrid(t *testing.T) {
	// three jogs share the channel below r, one lane each (S8); a lane is
	// a run across the flow: vertical under RIGHT and LEFT, horizontal
	// under DOWN and UP. Every one lies on a cell boundary, where the text
	// renderer reads it.
	g := graph(t, nil, "r->a", "r->b", "r->c", "a->d", "c->d")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g.Direction = dir
		pg, err := Layout(context.Background(), g, TextConfig(dir), nil)
		require.NoError(t, err)
		lanes := 0
		for _, e := range pg.Edges {
			for i := 1; i+2 < len(e.Points); i++ {
				p, q := e.Points[i], e.Points[i+1]
				if dir == model.Right || dir == model.Left {
					require.Equal(t, p.X, q.X, "%s %s: an interior run crosses the flow", dir, e.ID)
					assert.Equal(t, 0.0, math.Mod(p.X, 8), "%s %s: a lane on a column boundary", dir, e.ID)
				} else {
					require.Equal(t, p.Y, q.Y, "%s %s: an interior run crosses the flow", dir, e.ID)
					assert.Equal(t, 0.0, math.Mod(p.Y, 16), "%s %s: a lane on a row boundary", dir, e.ID)
				}
				lanes++
			}
		}
		assert.Positive(t, lanes, "%s: the fixture has lanes", dir)
	}
}

func TestLayout_TextPortsMirrorAboutTheirFace(t *testing.T) {
	// The flow-loop example pared down, under RIGHT, its exits unlabelled
	// so that the decision's out-face spreads for its ends alone (a
	// labelled fan keeps gaps for its labels, S8 Shape ports): the loop back
	// from inc counts on the decision's out-face, so
	// the decision is five rows tall, and its two exits leave its right
	// face. The face's two thirds fall on the lines between rows; each port
	// takes the row farther from the middle, one above it and one below,
	// mirrored about the decision's center (S8 Shape ports), not the middle
	// row and the row below it
	g := model.Graph{Direction: model.Right,
		Nodes: []model.Node{
			{ID: "init", Label: "i = 0", Shape: model.ShapeRect},
			{ID: "check", Label: "i < array.length?", Shape: model.ShapeDiamond},
			{ID: "process", Label: "Process array[i]", Shape: model.ShapeRect},
			{ID: "done", Label: "End", Shape: model.ShapeRounded}, {ID: "inc", Label: "i++", Shape: model.ShapeRect},
		},
		Edges: []model.Edge{
			{ID: "init->check#0", From: "init", To: "check"},
			{ID: "check->process#0", From: "check", To: "process"},
			{ID: "check->done#0", From: "check", To: "done"},
			{ID: "process->inc#0", From: "process", To: "inc"},
			{ID: "inc->check#0", From: "inc", To: "check"},
		},
	}
	pg := layText(t, g)
	var check model.PositionedNode
	for _, n := range pg.Nodes {
		if n.ID == "check" {
			check = n
		}
	}
	require.InDelta(t, 5*cellH, check.Height, 1e-6, "five rows")
	p, d := edge(t, pg, "check->process#0").Points[0], edge(t, pg, "check->done#0").Points[0]
	assert.InDelta(t, check.X+check.Width/2, p.X, 1e-6, "process's exit on the right face")
	assert.InDelta(t, check.X+check.Width/2, d.X, 1e-6, "done's exit on the right face")
	assert.InDelta(t, check.Y, (p.Y+d.Y)/2, 1e-6, "the exits mirror about the center row")
	assert.InDelta(t, 2*cellH, math.Abs(p.Y-d.Y), 1e-6, "one row above the middle and one below")
}

// TestLayout_LabelledTextExitsMirrorAboutTheirFace pins S8 (Shape ports)
// on TestLayout_TextPortsMirrorAboutTheirFace's decision with its exits
// labelled "yes" and "no": a labelled fan keeps a gap of its label's
// pitch right of each labelled port, and its node grows by those gaps,
// handed out so that the face stays centered (Rank.Shift). So the ends
// on the decision's out-face, its two exits and, under RIGHT and LEFT,
// where the face grew, the loop back from inc, still mirror about its
// center, each a label's pitch at least from the next. The control: the
// same decision unlabelled, whose exits mirror as before.
func TestLayout_LabelledTextExitsMirrorAboutTheirFace(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, labelled := range []bool{true, false} {
			g := model.Graph{Direction: dir,
				Nodes: []model.Node{
					{ID: "init", Label: "i = 0", Shape: model.ShapeRect},
					{ID: "check", Label: "i < array.length?", Shape: model.ShapeDiamond},
					{ID: "process", Label: "Process array[i]", Shape: model.ShapeRect},
					{ID: "done", Label: "End", Shape: model.ShapeRounded}, {ID: "inc", Label: "i++", Shape: model.ShapeRect},
				},
				Edges: []model.Edge{
					{ID: "init->check#0", From: "init", To: "check"},
					{ID: "check->process#0", From: "check", To: "process"},
					{ID: "check->done#0", From: "check", To: "done"},
					{ID: "process->inc#0", From: "process", To: "inc"},
					{ID: "inc->check#0", From: "inc", To: "check"},
				},
			}
			if labelled {
				g.Edges[1].Label, g.Edges[2].Label = "yes", "no"
			}
			t.Run(fmt.Sprintf("%s_labelled_%v", dir, labelled), func(t *testing.T) {
				pg := layText(t, g)
				check := positioned(t, pg, "check")
				sideways := dir == model.Right || dir == model.Left
				// along is an end's offset along the face from check's
				// center; on reports whether a point lies on the out-face
				along := func(p model.Point) float64 {
					if sideways {
						return p.Y - check.Y
					}
					return p.X - check.X
				}
				face := edge(t, pg, "check->process#0").Points[0]
				on := func(p model.Point) bool {
					if sideways {
						return math.Abs(p.X-face.X) < 1e-6 && math.Abs(p.Y-check.Y) < check.Height/2
					}
					return math.Abs(p.Y-face.Y) < 1e-6 && math.Abs(p.X-check.X) < check.Width/2
				}
				var ends []float64
				for _, e := range pg.Edges {
					for _, p := range []model.Point{e.Points[0], e.Points[len(e.Points)-1]} {
						if on(p) {
							ends = append(ends, along(p))
						}
					}
				}
				slices.Sort(ends)
				require.GreaterOrEqual(t, len(ends), 2, "both exits on the out-face: %v", ends)
				for i := range ends {
					assert.InDelta(t, -ends[len(ends)-1-i], ends[i], 1e-6, "mirrored about the center: %v", ends)
				}
				if !labelled {
					return
				}
				cell, pitch := cellW, 2+3.0 // "no", the narrower label: its width plus three columns
				if sideways {
					cell, pitch = cellH, 1+2.0 // one row, plus two
				}
				for i := 0; i+1 < len(ends); i++ {
					assert.GreaterOrEqual(t, ends[i+1]-ends[i], pitch*cell-1e-6, "a label's pitch apart: %v", ends)
				}
			})
		}
	}
}

// seed388 is the random-graph probe's graph of seed 388 (TestProbe_Contract):
// G0 holds n2, n5 and n6, G1 n0, n1 and n4; n7 above feeds n0 twice, and
// n0 and n1 feed n5 back up.
func seed388(t *testing.T) model.Graph {
	g := graph(t, nil, "n0:cylinder", "n1:hexagon", "n2:hexagon", "n3:parallelogram", "n4:circle", "n5:cylinder", "n6:rounded", "n7:hexagon",
		"n7->n2", "n3->n3", "n5->n3", "n6->n0", "n1->n5", "n7->n0", "n7->n6", "n7->n0", "n0->n5")
	return grouped(g, model.Group{ID: "g0", Label: "G0", Contains: []string{"n2", "n5", "n6"}},
		model.Group{ID: "g1", Label: "G1", Contains: []string{"n0", "n1", "n4"}})
}

func TestLayout_TextLanesNeverPutTwoWiresOnOneColumn(t *testing.T) {
	// probe seed 388 in text: inside G1, n0->n5 leaves on the column of
	// n7->n0's port on n0, and n7->n0's two wires and n1->n5 hold the other
	// lanes of the channel above n0 in a cycle of constraints. The cycle
	// releases the crossing (S8 Lanes): releasing n7->n0 would put its jog
	// above n0->n5's, both running down that column, a shared run (C9.1).
	// The layout meets the text contract
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run(dir.String(), func(t *testing.T) {
			g := seed388(t)
			g.Direction = dir
			layText(t, g)
		})
	}
}

// terminalsAColumnOff is the probe's congruent seed 50 shrunk: g2 and its
// copy g2_c0 inside G1, inside G0, their wires leaving G1 through its
// bottom terminals, which S7 packs at the terminal gap. In text under DOWN
// and UP each of four terminals lies a column from the anchored port of
// another wire above it (S9), so the lane order's side-by-side
// constraints there form a cycle.
func terminalsAColumnOff(t *testing.T, dir model.Direction) model.Graph {
	g := graph(t, map[string]string{"n8_c0": "n8"},
		"n1:rounded", "n3:circle", "n5:diamond", "n6:parallelogram", "n7:rounded", "n8:rounded", "src", "n8_c0:rounded",
		"n5->n1", "n8->n1", "n6->n3", "n5->n7", "n8->n7", "n8->n1", "n3->n8", "n8_c0->n1", "n8_c0->n7", "n8_c0->n1", "n3->n8_c0", "src->n8_c0")
	g.Direction = dir
	return grouped(g, model.Group{ID: "g0", Label: "G0", Contains: []string{"n6"}, Children: []string{"g1"}},
		model.Group{ID: "g1", Label: "G1", Contains: []string{"n5"}, Children: []string{"g2", "g2_c0"}},
		model.Group{ID: "g2", Label: "g2", Contains: []string{"n8"}},
		model.Group{ID: "g2_c0", Label: "g2_c0", Contains: []string{"n8_c0"}})
}

// TestLayout_ACycleOfSideBySideConstraintsReleasesTheUnitThatLeavesFewer
// pins S8's lanes on a text layout, in every direction: under DOWN and UP
// the cycle in G1's channel above its terminals releases n3->n8_c0, which
// leaves one pair of verticals side by side, instead of the first pick,
// n8_c0->n1#0, after which n8_c0->n1#1 had to be released too and both ran
// beside n3->n8_c0's column (C9.2). The pair left, n8->n7's column from
// g2's anchored port and n3->n8_c0's from its terminal a column away,
// every order of the cycle draws (no stop of the two may move). Under
// RIGHT and LEFT there is no such cycle, and the layout meets the whole
// text contract.
func TestLayout_ACycleOfSideBySideConstraintsReleasesTheUnitThatLeavesFewer(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := terminalsAColumnOff(t, dir)
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, TextConfig(dir), nil)
			require.NoError(t, err)
			var got []string
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.TextLimits(dir), Direction: dir, EdgeIDs: ids(g), Text: true}) {
				got = append(got, v.Rule+" "+v.Subject+": "+v.Detail)
			}
			if dir == model.Right || dir == model.Left {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, []string{"C9.2 n8->n7#0: segment 0 is 8.00 px from segment 3 of edge n3->n8_c0#0, under the 16 px track gap"}, got,
				"only the pair every order draws")
			var released []any
			for _, r := range layoutdbgtest.Records(t, buf) {
				if r["decision"] == "lane_cycle_released" && r["accepts"] == "side_by_side" {
					released = append(released, []any{r["released"], r["instead_of"]})
				}
			}
			assert.Equal(t, []any{[]any{[]any{"n3->n8_c0#0"}, []any{"n8_c0->n1#0"}}}, released,
				"n3->n8_c0 released instead of n8_c0->n1#0")
		})
	}
}

// TestLayout_TwoWiresThatSwapColumnsShareNoRun pins S8's lanes on a text
// layout whose wires swap columns: under DOWN and UP, n5->n3 runs down
// the column n1->n4 leaves its lane on and leaves its own lane on the
// column n1->n4 comes down, so either lane order shared a run (C9.1)
// until one stop moved off (a random graph shrunk, the probe's seed 57's
// case remade small). The two wires cross once instead. Under RIGHT and
// LEFT, and on screen, they never swap. Every layout meets the contract.
func TestLayout_TwoWiresThatSwapColumnsShareNoRun(t *testing.T) {
	specs := []string{"n5->n3", "n4->n3", "n4->n2", "n2->n3", "n4->n5", "n3->n4", "n1->n2", "n1->n4"}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run("text/"+dir.String(), func(t *testing.T) {
			g := graph(t, nil, specs...)
			g.Direction = dir
			layText(t, g)
		})
		t.Run("screen/"+dir.String(), func(t *testing.T) {
			g := graph(t, nil, specs...)
			g.Direction = dir
			pg, err := Layout(context.Background(), g, screen(), nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
				t.Errorf("screen: %s %s: %s", v.Rule, v.Subject, v.Detail)
			}
		})
	}
}
