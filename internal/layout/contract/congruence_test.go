package contract

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// siblings is a congruence of two members: s fans out to m1 and m2 (edges 0
// and 1, Z templates with spread runs at y=100), and each member has one
// internal edge, m1->n1 (edge 2, the representative's, in group g1) and
// m2->n2 (edge 3, the member's, in group g2), 140 px apart.
func siblings() *model.PositionedGraph {
	pg := layout(400, 400,
		[]model.PositionedNode{rect("s", 200, 40), rect("m1", 100, 180), rect("m2", 240, 180), rect("n1", 100, 300), rect("n2", 240, 300)},
		wire("s", "m1", 190, 60, 190, 100, 100, 100, 100, 160),
		wire("s", "m2", 210, 60, 210, 100, 240, 100, 240, 160),
		wire("m1", "n1", 100, 200, 100, 280),
		wire("m2", "n2", 240, 200, 240, 280),
	)
	pg.Edges[2].LabelPos = &model.Point{X: 118, Y: 240}
	pg.Edges[3].LabelPos = &model.Point{X: 258, Y: 240}
	pg.Groups = []model.PositionedGroup{
		{ID: "g1", X: 50, Y: 150, Width: 100, Height: 180, Contains: []string{"m1", "n1"}, Depth: 1},
		{ID: "g2", X: 190, Y: 150, Width: 100, Height: 180, Contains: []string{"m2", "n2"}, Depth: 1},
	}
	pg.AppliedCongruences = []model.AppliedCongruence{{
		RepGroup: "g1",
		RepEdges: []int{2},
		Members:  []model.AppliedCongruenceMember{{Group: "g2", Edges: []int{3}}},
		FanOut:   []int{0, 1},
	}}
	return pg
}

func c17(pg *model.PositionedGraph) []string { return congruenceRules(check(pg)) }

// congruenceRules keeps the C17 rules of vs.
func congruenceRules(vs []Violation) []string {
	var out []string
	for _, v := range vs {
		if v.Rule == "C17.1" || v.Rule == "C17.2" || v.Rule == "C17.3" {
			out = append(out, v.Rule)
		}
	}
	return out
}

func TestC17_CleanCongruence(t *testing.T) {
	assert.Empty(t, c17(siblings()))
}

func TestC17_1_Translation(t *testing.T) {
	moved := siblings()
	moved.Edges[3].Points[1].X = 240.5
	assert.Equal(t, []string{"C17.1"}, c17(moved), "a point off the translation")

	extra := siblings()
	extra.Edges[3].Points = append(extra.Edges[3].Points[:1], model.Point{X: 240, Y: 240}, extra.Edges[3].Points[1])
	assert.Equal(t, []string{"C17.1"}, c17(extra), "a different point count")

	label := siblings()
	label.Edges[3].LabelPos.X = 259
	assert.Equal(t, []string{"C17.1"}, c17(label), "a label off the translation")

	unlabeled := siblings()
	unlabeled.Edges[3].LabelPos = nil
	assert.Equal(t, []string{"C17.1"}, c17(unlabeled), "a label on the representative only")

	labeled := siblings()
	labeled.Edges[2].LabelPos = nil
	assert.Equal(t, []string{"C17.1"}, c17(labeled), "a label on the member only")

	short := siblings()
	short.AppliedCongruences[0].Members[0].Edges = nil
	assert.Equal(t, []string{"C17.1"}, c17(short), "a member missing an edge")

	long := siblings()
	long.AppliedCongruences[0].Members[0].Edges = []int{3, 1}
	assert.Equal(t, []Violation{{Rule: "C17.1", Detail: "congruence 0 member 0 lists 2 edges for 1 representative edges"}},
		filter(check(long), "C17.1"), "a member with an edge more")
}

func TestC17_1_TextLabelsMoveWithinHalfACell(t *testing.T) {
	// a label box lies on whole cells in text (C14.5), so a member label
	// an odd number of cells wider than its representative's centers
	// half a cell off the translation: 4 px across a column, 8 along a row
	text := Options{Limits: TextLimits(model.Down), Direction: model.Down, Text: true}
	for _, tc := range []struct {
		dx, dy float64
		want   bool
	}{
		{4, 0, false}, {-4, 0, false}, {4.5, 0, true}, {0, 8, false}, {0, -8, false}, {0, 8.5, true},
	} {
		pg := siblings()
		pg.Edges[3].LabelPos.X += tc.dx
		pg.Edges[3].LabelPos.Y += tc.dy
		assert.Equal(t, tc.want, slices.Contains(congruenceRules(Check(pg, text)), "C17.1"), "in text, off by (%g, %g)", tc.dx, tc.dy)
		assert.Equal(t, []string{"C17.1"}, c17(pg), "on screen, off by (%g, %g)", tc.dx, tc.dy)
	}
}

func TestC17_2_Slots(t *testing.T) {
	pg := siblings()
	pg.Edges[1].Points[2].X, pg.Edges[1].Points[3].X = 250, 250 // enters m2 10 px right of center
	assert.Equal(t, []string{"C17.2"}, c17(pg))

	uneven := siblings()
	uneven.AppliedCongruences[0].FanOut = []int{0, 1, 1}
	assert.Contains(t, c17(uneven), "C17.2", "three fan-out edges for two members")
}

// twoPerMember is siblings with two fan-out edges into each member, 20 px
// either side of its center: the fan-out runs [0 4] into m1 and [5 1] into
// m2, the outer pair on track 100 and the inner one on track 108.
func twoPerMember() *model.PositionedGraph {
	pg := siblings()
	pg.Edges[0] = wire("s", "m1", 185, 60, 185, 100, 80, 100, 80, 160)
	pg.Edges[1] = wire("s", "m2", 215, 60, 215, 100, 260, 100, 260, 160)
	pg.Edges = append(pg.Edges,
		wire("s", "m1", 195, 60, 195, 108, 120, 108, 120, 160),
		wire("s", "m2", 205, 60, 205, 108, 220, 108, 220, 160))
	pg.AppliedCongruences[0].FanOut = []int{0, 4, 5, 1}
	return pg
}

func TestC17_2_RunsPerMember(t *testing.T) {
	assert.Empty(t, c17(twoPerMember()), "the k-th edge of each run enters at one offset")

	off := twoPerMember()
	off.Edges[1].Points[2].X, off.Edges[1].Points[3].X = 262, 262
	assert.Equal(t, []string{"C17.2"}, c17(off), "the second run's second edge 2 px off")
}

// TestC17_2_EachRunEntersItsOwnGroup pins C17.2's check of each run against
// the group it enters: of the groups the congruence names, the one that
// holds a run's first head holds the whole run, and no other run enters
// it. Each broken case keeps every slot at one offset, so a check by
// count alone passes it.
func TestC17_2_EachRunEntersItsOwnGroup(t *testing.T) {
	swapped := siblings()
	ac := &swapped.AppliedCongruences[0]
	ac.RepGroup, ac.Members[0].Group = "g2", "g1"
	assert.Empty(t, c17(swapped), "control: the representative's run need not come first in row order")

	// [0 1] and [5 4]: m1 at 20 px left of its center, then m2 at 20 px
	// right of its center, and the same offsets the other way round
	mixed := twoPerMember()
	mixed.AppliedCongruences[0].FanOut = []int{0, 1, 5, 4}
	assert.Equal(t, []Violation{
		{Rule: "C17.2", Subject: "s->m2#0", Detail: "congruence 0 run 0: enters m2, outside group g1, which its first edge enters"},
		{Rule: "C17.2", Subject: "s->m1#0", Detail: "congruence 0 run 1: enters m1, outside group g2, which its first edge enters"},
	}, filter(check(mixed), "C17.2"), "two runs that each enter both groups")

	twice := siblings()
	twice.AppliedCongruences[0].Members[0].Group = "g1"
	assert.Equal(t, []Violation{
		{Rule: "C17.2", Subject: "s->m2#0", Detail: "congruence 0 run 1: enters m2, in no group the congruence names"},
	}, filter(check(twice), "C17.2"), "a member named after the representative's group")

	again := siblings()
	again.Groups[1].Contains = []string{"n2"}
	again.Groups[0].Contains = []string{"m1", "n1", "m2"}
	assert.Equal(t, []Violation{
		{Rule: "C17.2", Subject: "s->m2#0", Detail: "congruence 0 run 1: enters group g1, as run 0 does"},
	}, filter(check(again), "C17.2"), "two runs into one group")
}

func TestC17_3_FanOut(t *testing.T) {
	levels := siblings()
	levels.Edges[1].Points[1].Y, levels.Edges[1].Points[2].Y = 108, 108
	assert.Equal(t, []string{"C17.3"}, c17(levels), "a pair on different tracks")

	// A diamond's side exits: the first run across the flow axis lies
	// inside the source's box, the spread run below it.
	sides := siblings()
	sides.Edges[0] = wire("s", "m1", 160, 40, 150, 40, 150, 100, 100, 100, 100, 160)
	sides.Edges[1] = wire("s", "m2", 240, 40, 250, 40, 250, 100, 240, 100, 240, 160)
	assert.Empty(t, c17(sides), "side exits spreading on one track")
	sides.Edges[1] = wire("s", "m2", 240, 40, 250, 40, 250, 108, 240, 108, 240, 160)
	assert.Equal(t, []string{"C17.3"}, c17(sides), "side exits spreading on two tracks")
	noDir := filter(Check(sides, Options{Limits: ScreenLimits(), Direction: model.Auto}), "C17.3")
	require.Len(t, noDir, 1, "no direction, no tracks, and the skip reported once: %v", noDir)
	assert.Equal(t, "layout", noDir[0].Subject, "the skip is about the whole layout")

	crossed := siblings()
	crossed.Edges[0] = wire("s", "m1", 190, 60, 190, 110, 100, 110, 100, 160)
	crossed.Edges[1] = wire("s", "m2", 210, 60, 210, 100, 180, 100, 180, 130, 240, 130, 240, 160)
	vs := c17(crossed)
	assert.Contains(t, vs, "C17.3", "the fan crosses itself")
	crossedNoDir := filter(Check(crossed, Options{Limits: ScreenLimits()}), "C17.3")
	assert.True(t, has(crossedNoDir, "C17.3", "s->m1#0"), "no direction: the crossings checked: %v", crossedNoDir)
	assert.True(t, has(crossedNoDir, "C17.3", "layout"), "and the pairing's skip reported: %v", crossedNoDir)
	assert.False(t, has(crossedNoDir, "C17.3", "s->m2#0"), "but no track compared: %v", crossedNoDir)
}

// TestC17_3_AStandInsSpreadRunsLieBeyondItsGroup pins C17.3's spread run
// for a source in a group g that holds no other end of its fan, the group
// that stands in for it where the fan spreads (S12): each route's first
// run across the flow beyond g's box, not the source's. Inside g the two
// wires jog on two tracks, 70 and 74, and both spread on 100 below it,
// which pairs; the control moves m2's spread run to 108, which does not.
func TestC17_3_AStandInsSpreadRunsLieBeyondItsGroup(t *testing.T) {
	grouped := func(spread float64) *model.PositionedGraph {
		pg := siblings()
		pg.Edges[0] = wire("s", "m1", 190, 60, 190, 70, 180, 70, 180, 100, 100, 100, 100, 160)
		pg.Edges[1] = wire("s", "m2", 210, 60, 210, 74, 220, 74, 220, spread, 240, spread, 240, 160)
		pg.Groups = append(pg.Groups, model.PositionedGroup{ID: "g", X: 150, Y: 10, Width: 100, Height: 70, Contains: []string{"s"}})
		return pg
	}
	assert.Empty(t, c17(grouped(100)), "the spread runs beyond g pair on 100")
	assert.Equal(t, []string{"C17.3"}, c17(grouped(108)), "control: beyond g on 100 and 108")
	inside := grouped(100)
	inside.Groups[2].Contains = []string{"s", "m1", "m2"}
	assert.Equal(t, []string{"C17.3"}, c17(inside), "control: a group that holds the fan's ends too spreads nothing, so the runs beyond s, 70 and 74, part")
}

// transposed is pg mirrored across its diagonal, every x a y and every
// width a height: a DOWN layout turned into a RIGHT one.
func transposed(pg *model.PositionedGraph) *model.PositionedGraph {
	out := *pg
	out.Width, out.Height = pg.Height, pg.Width
	out.Nodes = slices.Clone(pg.Nodes)
	for i, n := range out.Nodes {
		out.Nodes[i].X, out.Nodes[i].Y, out.Nodes[i].Width, out.Nodes[i].Height = n.Y, n.X, n.Height, n.Width
	}
	out.Edges = slices.Clone(pg.Edges)
	for i, e := range out.Edges {
		pts := make([]model.Point, len(e.Points))
		for k, p := range e.Points {
			pts[k] = model.Point{X: p.Y, Y: p.X}
		}
		out.Edges[i].Points = pts
		if e.LabelPos != nil {
			out.Edges[i].LabelPos = &model.Point{X: e.LabelPos.Y, Y: e.LabelPos.X}
		}
	}
	return &out
}

// TestC17_3_FanOutUnderRight pins C17.3 under RIGHT, siblings transposed:
// s's fan-out runs right out of s, then down or up its spread run, a
// vertical beyond s's box on the flow axis, x = 100 for both edges, then
// right into m1 and m2. A pair on two tracks breaks it.
func TestC17_3_FanOutUnderRight(t *testing.T) {
	right := func(pg *model.PositionedGraph) []string {
		return congruenceRules(Check(transposed(pg), Options{Limits: ScreenLimits(), Direction: model.Right}))
	}
	assert.Empty(t, right(siblings()), "the pair on one track")

	levels := siblings()
	levels.Edges[1].Points[1].Y, levels.Edges[1].Points[2].Y = 108, 108
	assert.Equal(t, []string{"C17.3"}, right(levels), "a pair on different tracks")
}
