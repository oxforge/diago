package route

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoute_ALaneOrderAvoidsACrossing(t *testing.T) {
	// a->d spans b's port; b->c leaves beyond a->d's end. b->c must run
	// above a->d, or its drop at b would cross a->d's lane.
	g := graph(t, nil, "a->d", "b->c")
	r, route := routed(t, g, screen, map[string]float64{"a": 100, "d": 500, "b": 300, "c": 600})
	assert.Equal(t, []int{2}, r.Lanes)
	// a channel of 40 + 2 x 8, its two lanes centered: at 64 and 72
	assertRoute(t, pts(300, 40, 300, 64, 600, 64, 600, 96), route("b->c#0"))
	assertRoute(t, pts(100, 40, 100, 72, 500, 72, 500, 96), route("a->d#0"))
	for _, cs := range Crossings(r.Edges, 5) {
		assert.Empty(t, cs)
	}
}

func TestRoute_DivergingJogsFromOneNodeShareALane(t *testing.T) {
	g := graph(t, map[string]float64{"a": 16}, "a->b", "a->c")
	// a's two ports sit 16/3 apart, under InLaneGap, but their jogs run
	// away from each other
	r, _ := routed(t, g, screen, map[string]float64{"a": 200, "b": 100, "c": 300})
	assert.Equal(t, []int{1}, r.Lanes)
}

// TestPack_SideBySideVerticalsTakeTheOtherOrder pins S8's lanes: a unit
// whose column reaches its lane beside a column that leaves another
// unit's lane downward sits above that unit, whatever that crosses.
func TestPack_SideBySideVerticalsTakeTheOtherOrder(t *testing.T) {
	r := &router{o: screen, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 40, to: -20, toRail: -1, fromRail: -1, head: -1},  // leaves its lane down at -20
		{edge: 1, from: -20, to: 100, toRail: -1, fromRail: -1, head: -1}, // reaches its lane from above at -20
	}
	assert.Equal(t, 2, r.pack(context.Background(), 0, jogs, nil, nil))
	assert.Equal(t, 0, r.lanes[[2]int{1, 0}], "edge 1 above, though edge 0's column then crosses its run")
	assert.Equal(t, 1, r.lanes[[2]int{0, 0}])
}

// TestPack_ACycleReleasesACrossingBeforeSideBySideVerticals pins S8's
// lanes: four jogs of one text channel (probe seed 388, DOWN, inside G1)
// whose constraints form a cycle. Three keep two verticals from running
// side by side (d above b, c above d, a above c) and one only avoids a
// crossing (b above c). The cycle releases c, held by no side-by-side
// constraint once a sits above it (b, which d must sit above, is held by
// one): b crosses c, and no two verticals share a column. Releasing the
// unit with the fewest constraints, b first in edge order, would put b
// above d, d's terminal column on b's port column (C9.1).
func TestPack_ACycleReleasesACrossingBeforeSideBySideVerticals(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 35.5, to: 46.5, toRail: -1, fromRail: -1, head: -1}, // a
		{edge: 1, from: 37.5, to: 32.5, toRail: -1, fromRail: -1, head: -1}, // b, leaves its lane down at 32.5
		{edge: 2, from: 39.5, to: 34.5, toRail: -1, fromRail: -1, head: -1}, // c
		{edge: 3, from: 32.5, to: 39.5, toRail: -1, fromRail: -1, head: -1}, // d, reaches its lane from above at 32.5
	}
	assert.Equal(t, 4, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}], r.lanes[[2]int{3, 0}]}
	assert.Equal(t, []int{0, 3, 1, 2}, lanes, "a, c, d, b from the top: b crosses c")
}

// TestPack_ACycleReleasesACrossingBeforeTwoVerticalsSideBySide pins S8's
// lanes: three jogs in a cycle of two side-by-side constraints and one
// crossing constraint. b above a keeps b's column from above (11) off a's
// column down (12), a column away; c above b keeps c's column from above
// (4) off b's column down (3); a above c only keeps a's column from above
// (5) off c's run (4..7). The cycle releases c, held by no side-by-side
// constraint, though a comes first in edge order: a's column crosses c's
// run, and no two verticals run side by side.
func TestPack_ACycleReleasesACrossingBeforeTwoVerticalsSideBySide(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 5, to: 12, toRail: -1, fromRail: -1, head: -1}, // a
		{edge: 1, from: 11, to: 3, toRail: -1, fromRail: -1, head: -1}, // b
		{edge: 2, from: 4, to: 7, toRail: -1, fromRail: -1, head: -1},  // c
	}
	assert.Equal(t, 3, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}]}
	assert.Equal(t, []int{2, 1, 0}, lanes, "c, b, a from the top")
}

// TestPack_BothOrdersSideBySideRuleOutTheOneOnOneColumn pins S8's lanes:
// two jogs of one text channel (probe seed 376, DOWN, with a congruent
// copy) that each order draws with two verticals one column apart or
// closer. Edge 0 above puts edge 1's column from above (-4.5) on edge 0's
// column down (-4.5), a shared run (C9.1); edge 1 above puts them a column
// apart (1.5 and 0.5, C9.2). The one-column order is ruled out, though
// the other crosses: edge 0's column down from 1.5 is not on edge 1's run.
func TestPack_BothOrdersSideBySideRuleOutTheOneOnOneColumn(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 1.5, to: -4.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 1, from: -4.5, to: 0.5, toRail: -1, fromRail: -1, head: -1},
	}
	assert.Equal(t, 2, r.pack(context.Background(), 0, jogs, nil, nil))
	assert.Equal(t, 0, r.lanes[[2]int{1, 0}], "edge 1 above")
	assert.Equal(t, 1, r.lanes[[2]int{0, 0}])
}

// TestPack_BothOrdersSideBySidePreferTheFartherApart pins S8's lanes: two
// screen jogs that nearly swap columns, none of whose stops may move (a
// level anchored on a previous layout, remade small). Edge 0 above puts
// edge 1's column from above (3.5) 3.5 px from edge 0's column down (0);
// edge 1 above puts edge 0's column from above (56) 7.5 px from edge 1's
// column down (48.5). Neither order is imposed, and the sort takes the
// farther one, edge 1 above, though edge 0 comes first in edge order. The
// control: the same pair with the gaps the other way round, where the
// farther order, edge 0 above, is also the first in edge order.
func TestPack_BothOrdersSideBySidePreferTheFartherApart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		jogs     []jog
		top, low int
	}{
		{"the farther order", []jog{
			{edge: 0, from: 56, to: 0, toRail: -1, fromRail: -1, head: -1},
			{edge: 1, from: 3.5, to: 48.5, toRail: -1, fromRail: -1, head: -1},
		}, 1, 0},
		{"the control", []jog{
			{edge: 0, from: 56, to: 0, toRail: -1, fromRail: -1, head: -1},
			{edge: 1, from: 7.5, to: 52.5, toRail: -1, fromRail: -1, head: -1},
		}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &router{o: screen, lanes: laneMap{}}
			assert.Equal(t, 2, r.pack(context.Background(), 0, tc.jogs, nil, nil))
			assert.Equal(t, 0, r.lanes[[2]int{tc.top, 0}], "edge %d above", tc.top)
			assert.Equal(t, 1, r.lanes[[2]int{tc.low, 0}])
		})
	}
}

// TestPack_LogsThePreferredOrderOfAPairSideBySide pins S8's
// lane_gap_preferred record: for each pair that both orders draw with two
// verticals side by side, the edges of the unit preferred above and below,
// the gap the preferred order leaves, the other order's, and whether the
// lanes keep it; in TestPack_BothOrdersSideBySidePreferTheFartherApart's
// pair, b above a, 7.5 px against 3.5, kept. The controls: a pair only one
// order draws side by side, and a pair whose orders both put two
// verticals on one column, log none.
func TestPack_LogsThePreferredOrderOfAPairSideBySide(t *testing.T) {
	two := func(a, b [2]float64) []jog {
		return []jog{
			{edge: 0, from: a[0], to: a[1], toRail: -1, fromRail: -1, head: -1},
			{edge: 1, from: b[0], to: b[1], toRail: -1, fromRail: -1, head: -1},
		}
	}
	for _, tc := range []struct {
		name string
		jogs []jog
		want []map[string]any
	}{
		{"the farther order", two([2]float64{56, 0}, [2]float64{3.5, 48.5}), []map[string]any{rec("lane_gap_preferred", map[string]any{
			"channel": 0.0, "above": []any{"b"}, "below": []any{"a"}, "gap": 7.5, "other": 3.5, "kept": true})}},
		{"one order side by side", two([2]float64{40, -20}, [2]float64{-20, 100}), nil},
		{"both orders on one column", two([2]float64{50, 0}, [2]float64{0, 50}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lv := &lgraph.Level{Edges: []lgraph.Edge{{ID: "a"}, {ID: "b"}}}
			r := &router{g: &lgraph.Graph{Level: lv}, o: screen, lanes: laneMap{}}
			ctx, buf := layoutdbgtest.Capture()
			r.pack(ctx, 0, tc.jogs, nil, nil)
			assert.Equal(t, tc.want, named(t, buf, "lane_gap_preferred"))
		})
	}
}

// TestPack_AGapPreferenceOnlyWhereBothOrdersCrossAlike pins S8's lanes:
// of two orders that both run verticals side by side, neither on one
// column, the farther apart is preferred only where the two cross as
// often, counted wire by wire. A jog j (17 to 4) and a rail of two wires
// (0 and 20 into a vertex at 10): j above puts the rail's column from
// above at 0 4 px from j's column down, and j's column down crosses one of
// the rail's runs; the rail above puts j's column from above 7 px from the
// rail's column down, but j's column crosses the other run and the rail's
// column, a vertical of each wire, crosses j's: three crossings against
// one, no preference, and j stays above, first in edge order. The control:
// a rail of three wires (0, 84 and 168 into 22) and a jog (23 to 161),
// where the rail above puts the jog's column from above 1 px from the
// rail's column down, across two of the rail's runs, and the jog above
// puts the rail's column from above at 168 7 px from the jog's column
// down, one rail column across the jog's run and the jog's column across
// one rail run: two crossings each way, counted wire by wire (by unit, one
// against two), so the farther order is preferred and the jog goes above.
func TestPack_AGapPreferenceOnlyWhereBothOrdersCrossAlike(t *testing.T) {
	for _, tc := range []struct {
		name  string
		jogs  []jog
		above int // the edge of the unit in lane 0
		want  []map[string]any
	}{
		{"three crossings against one", []jog{
			{edge: 0, from: 17, to: 4, toRail: -1, fromRail: -1, head: -1},
			{edge: 1, from: 0, to: 10, toRail: 5, fromRail: -1, head: -1},
			{edge: 2, from: 20, to: 10, toRail: 5, fromRail: -1, head: -1},
		}, 0, nil},
		{"the control", []jog{
			{edge: 0, from: 0, to: 22, toRail: 5, fromRail: -1, head: -1},
			{edge: 1, from: 84, to: 22, toRail: 5, fromRail: -1, head: -1},
			{edge: 2, from: 168, to: 22, toRail: 5, fromRail: -1, head: -1},
			{edge: 3, from: 23, to: 161, toRail: -1, fromRail: -1, head: -1},
		}, 3, []map[string]any{rec("lane_gap_preferred", map[string]any{
			"channel": 0.0, "above": []any{"d"}, "below": []any{"a", "b", "c"}, "gap": 7.0, "other": 1.0, "kept": true})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lv := &lgraph.Level{Edges: []lgraph.Edge{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}}
			r := &router{g: &lgraph.Graph{Level: lv}, o: screen, lanes: laneMap{}}
			ctx, buf := layoutdbgtest.Capture()
			assert.Equal(t, 2, r.pack(ctx, 0, tc.jogs, nil, nil))
			assert.Equal(t, 0, r.lanes[[2]int{tc.above, 0}], "edge %d above", tc.above)
			assert.Equal(t, tc.want, named(t, buf, "lane_gap_preferred"))
		})
	}
}

// TestPack_APreferenceCycleTakesTheFirstUnit pins S8's lanes where the
// gap preferences of three screen jogs, each pair run side by side in
// both orders and crossing alike, form a cycle and no constraint orders
// them (a random case): a above b (7.5 px against 4), c above a (6
// against 1) and b above c (7 against 2.5). Each unit has another
// preferred above it, so the sort takes the first, a, then b and c in
// edge order, the same way every time; c's preference over a is logged
// as not kept. The control: a and c alone, where c's preference holds.
func TestPack_APreferenceCycleTakesTheFirstUnit(t *testing.T) {
	cycle := []jog{
		{edge: 0, from: 5.5, to: 1.5, toRail: -1, fromRail: -1, head: -1},  // a
		{edge: 1, from: 9, to: 9.5, toRail: -1, fromRail: -1, head: -1},    // b
		{edge: 2, from: 2.5, to: 11.5, toRail: -1, fromRail: -1, head: -1}, // c
	}
	for _, tc := range []struct {
		name  string
		jogs  []jog
		lanes []int
		kept  []any
	}{
		{"the cycle", cycle, []int{0, 1, 2}, []any{true, false, true}},
		{"the control", []jog{cycle[0], cycle[2]}, []int{1, 0}, []any{true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lv := &lgraph.Level{Edges: []lgraph.Edge{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
			for range 50 {
				r := &router{g: &lgraph.Graph{Level: lv}, o: screen, lanes: laneMap{}}
				ctx, buf := layoutdbgtest.Capture()
				r.pack(ctx, 0, tc.jogs, nil, nil)
				var lanes []int
				for _, j := range tc.jogs {
					lanes = append(lanes, r.lanes[[2]int{j.edge, 0}])
				}
				require.Equal(t, tc.lanes, lanes)
				var kept []any
				for _, rc := range named(t, buf, "lane_gap_preferred") {
					kept = append(kept, rc["kept"])
				}
				require.Equal(t, tc.kept, kept)
			}
		})
	}
}

// TestPack_ASideBySideCycleKeepsVerticalsOffOneColumn pins S8's lanes:
// three jogs whose side-by-side constraints alone form a cycle (q above
// p, p above r, r above q), so one must give. q above p keeps two
// verticals off one column: below p, q's column from above would run on
// p's column down, both at 0. The other two keep them a column apart. The
// cycle releases q, held by no one-column constraint, though p comes
// first in edge order: r lands under q, its column from above (11) a
// column from q's column down (10, C9.2), and q stays above p.
func TestPack_ASideBySideCycleKeepsVerticalsOffOneColumn(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 21, to: 0, toRail: -1, fromRail: -1, head: -1},  // p
		{edge: 1, from: 0, to: 10, toRail: -1, fromRail: -1, head: -1},  // q
		{edge: 2, from: 11, to: 20, toRail: -1, fromRail: -1, head: -1}, // r
	}
	assert.Equal(t, 3, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}]}
	assert.Equal(t, []int{1, 0, 2}, lanes, "q, p, r from the top")
}

// TestPack_ACycleThatAcceptsVerticalsSideBySideReleasesTheUnitThatLeavesFewer
// pins S8's lanes: four jogs of one text channel (the probe's congruent
// seed 50, DOWN, inside G1), each terminal a column from the anchored port
// of another wire above it, whose side-by-side constraints form a cycle
// (d above a, a above b and c, b above c, c above d on one column). The
// first pick, b, first in edge order of the units with the fewest
// constraints left, runs a's column from above beside b's and c's columns
// down, two pairs side by side (C9.2); released instead, a runs d's column
// from above beside its own column down, one pair, and its wires cross
// fewer runs: a, b, c, d from the top.
func TestPack_ACycleThatAcceptsVerticalsSideBySideReleasesTheUnitThatLeavesFewer(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 52.5, to: 73.5, toRail: -1, fromRail: -1, head: -1}, // d
		{edge: 1, from: 70.5, to: 67.5, toRail: -1, fromRail: -1, head: -1}, // b
		{edge: 2, from: 73.5, to: 69.5, toRail: -1, fromRail: -1, head: -1}, // c
		{edge: 3, from: 68.5, to: 53.5, toRail: -1, fromRail: -1, head: -1}, // a
	}
	assert.Equal(t, 4, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}], r.lanes[[2]int{3, 0}]}
	assert.Equal(t, []int{3, 1, 2, 0}, lanes, "a, b, c, d from the top")
}

// TestPack_ACycleReleaseKeepsItsFirstPickWhereAnotherWouldCrossMore pins
// S8's lanes: four text jogs whose side-by-side constraints form a cycle
// (a random case). The first pick, edge 1, leaves two pairs of verticals
// side by side; releasing edge 0 instead would leave one, but its wires
// would cross one run more, so the first pick stands: a pair side by side
// is never traded for a crossing.
func TestPack_ACycleReleaseKeepsItsFirstPickWhereAnotherWouldCrossMore(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 2.5, to: 9.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 1, from: 5.5, to: 9.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 2, from: 7.5, to: 2.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 3, from: 8.5, to: 7.5, toRail: -1, fromRail: -1, head: -1},
	}
	assert.Equal(t, 4, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}], r.lanes[[2]int{3, 0}]}
	assert.Equal(t, []int{1, 0, 2, 3}, lanes, "1, 0, 2, 3 from the top, as the first picks leave them")
}

// TestPack_ACycleThatAcceptsTwoVerticalsOnOneColumnReleasesTheUnitThatLeavesFewer
// pins S8's lanes for a release that accepts two verticals on one column
// (a random case): every unit left is held by a one-column constraint, and
// the first pick, edge 1, leaves one pair on one column and one side by
// side; edge 3, with as few constraints left, leaves the pair on one
// column alone and crosses no more runs, so it is released instead.
func TestPack_ACycleThatAcceptsTwoVerticalsOnOneColumnReleasesTheUnitThatLeavesFewer(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 2.5, to: 10.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 1, from: 0.5, to: 7.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 2, from: 7.5, to: 6.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 3, from: 6.5, to: 0.5, toRail: -1, fromRail: -1, head: -1},
	}
	assert.Equal(t, 4, r.pack(context.Background(), 0, jogs, nil, nil))
	lanes := []int{r.lanes[[2]int{0, 0}], r.lanes[[2]int{1, 0}], r.lanes[[2]int{2, 0}], r.lanes[[2]int{3, 0}]}
	assert.Equal(t, []int{0, 3, 2, 1}, lanes, "0, 3, 2, 1 from the top; the first pick put 0, 1, 3, 2")
}

// TestPack_ACycleReleaseThatAcceptsACrossingKeepsItsFirstPick pins S8's
// lanes for a release that accepts a crossing (a random case): a rail of
// three wires into one in-vertex and four jogs, in a cycle of constraints
// that none of side by side holds. The first picks release the rail, then
// edge 4's unit. Counted by unit pair, releasing edge 4's unit first would
// seem to cross one run fewer, the rail crossing as one unit, but the
// wires would cross 12 times instead of 10: no other unit of a crossing
// release is tried (in the probe's anchored seed 178 such a trial crossed
// 20 more times).
func TestPack_ACycleReleaseThatAcceptsACrossingKeepsItsFirstPick(t *testing.T) {
	r := &router{o: text, lanes: laneMap{}}
	jogs := []jog{
		{edge: 0, from: 7.5, to: 2.5, toRail: 9, fromRail: -1, head: -1},
		{edge: 1, from: 1.5, to: 2.5, toRail: 9, fromRail: -1, head: -1},
		{edge: 2, from: 8.5, to: 2.5, toRail: 9, fromRail: -1, head: -1},
		{edge: 3, from: 13.5, to: 2.5, toRail: 9, fromRail: -1, head: -1},
		{edge: 4, from: 10.5, to: 3.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 5, from: 6.5, to: 1.5, toRail: -1, fromRail: -1, head: -1},
		{edge: 6, from: 0.5, to: 10.5, toRail: -1, fromRail: -1, head: -1},
	}
	assert.Equal(t, 5, r.pack(context.Background(), 0, jogs, nil, nil))
	var lanes []int
	for e := range jogs {
		lanes = append(lanes, r.lanes[[2]int{e, 0}])
	}
	assert.Equal(t, []int{1, 0, 1, 1, 2, 4, 3}, lanes, "edge 1 (a column from the vertex, a unit of its own), the rail, edge 4, edge 6, edge 5 from the top")
}

// TestPack_ACycleReleaseKeepsTheFirstPickWhereTheContractCountsMore pins
// S8's lanes: a cycle's trial counts its pairs of verticals as the
// contract does, on one track within its 1 px tolerance (C9.1) and under
// the track gap less it (C9.2), wire by wire. Each case is a channel of
// random grouped graphs of many wires converging on diamonds and circles
// (seeds 356 and 729 under RIGHT, 174 under DOWN), remade small: three
// screen units whose side-by-side constraints form a cycle, the first pick
// a, the first in edge order, and another unit of its tier crossing fewer
// runs. Released, a runs its pair 7.19 px apart, which the tolerance
// accepts against the 8 px track gap, where b would run c's column from
// above 4.82 px from its own column down (C9.2); a runs its pair 7.34 px
// apart where b would put a's column from above 0.70 px from its own
// column down, outside Snap but on one track (C9.1); a runs one pair
// 3.02 px apart where the rail would run a's column from above 2.58 px
// from its own column down, a vertical of each of its two wires, two
// pairs. The first picks stand. The control: the probe's four-cycle,
// whose other unit leaves fewer pairs as the contract counts them too.
func TestPack_ACycleReleaseKeepsTheFirstPickWhereTheContractCountsMore(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		jogs []jog
		want []int
		desc string
	}{
		{"a pair under the track gap", screen, []jog{
			{edge: 0, from: 210.42, to: 195.23, toRail: -1, fromRail: -1, head: 1}, // a
			{edge: 1, from: 202.42, to: 152.59, toRail: -1, fromRail: -1, head: 2}, // b
			{edge: 2, from: 147.77, to: 211.23, toRail: -1, fromRail: -1, head: 2}, // c
		}, []int{0, 2, 1}, "a, c, b from the top; b released would put b, a, c"},
		{"a pair on one track", screen, []jog{
			{edge: 0, from: 257.85, to: 313.19, toRail: -1, fromRail: -1, head: 5},  // a
			{edge: 1, from: 369.85, to: 258.55, toRail: -1, fromRail: -1, head: 16}, // b
			{edge: 2, from: 305.85, to: 375.83, toRail: -1, fromRail: -1, head: 19}, // c
		}, []int{0, 1, 2}, "a, b, c from the top; b released would put b, c, a"},
		{"a rail's column, a vertical of each wire", screen, []jog{
			{edge: 0, from: 171.18, to: 25.76, toRail: -1, fromRail: -1, head: 3}, // a
			{edge: 1, from: 107.18, to: 173.76, toRail: 2, fromRail: -1, head: 6}, // the rail
			{edge: 2, from: 123.18, to: 173.76, toRail: 2, fromRail: -1, head: 9},
			{edge: 3, from: 28.78, to: 105.76, toRail: -1, fromRail: -1, head: 12}, // d
		}, []int{0, 1, 1, 2}, "a, the rail, d from the top; the rail released would put the rail, d, a"},
		{"the control", text, []jog{
			{edge: 0, from: 52.5, to: 73.5, toRail: -1, fromRail: -1, head: -1},
			{edge: 1, from: 70.5, to: 67.5, toRail: -1, fromRail: -1, head: -1},
			{edge: 2, from: 73.5, to: 69.5, toRail: -1, fromRail: -1, head: -1},
			{edge: 3, from: 68.5, to: 53.5, toRail: -1, fromRail: -1, head: -1},
		}, []int{3, 1, 2, 0}, "the last unit released instead of the first pick"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &router{o: tc.o, lanes: laneMap{}}
			r.pack(context.Background(), 0, tc.jogs, nil, nil)
			var lanes []int
			for _, j := range tc.jogs {
				lanes = append(lanes, r.lanes[[2]int{j.edge, 0}])
			}
			assert.Equal(t, tc.want, lanes, tc.desc)
		})
	}
}

// TestPack_LogsTheUnitACycleReleases pins S8's lane_cycle_released
// record: the channel, the edges of the unit a cycle of constraints
// releases (released), the edges of the units it was still to sit below
// (unmet), and what its order accepts. In the cycle of
// TestPack_ACycleReleasesACrossingBeforeSideBySideVerticals, c, held by
// no side-by-side constraint once a sits above it, is released above b,
// which crosses it; in that of
// TestPack_ASideBySideCycleKeepsVerticalsOffOneColumn, q, held by no
// one-column constraint, above r, two verticals a column apart; in a
// cycle of one-column constraints alone (r's column from above on q's
// column down, q's on p's, p's on r's), p, first in edge order, above q,
// two verticals on one column; in that of
// TestPack_ACycleThatAcceptsVerticalsSideBySideReleasesTheUnitThatLeavesFewer,
// the last edge (d here), released instead of the first pick, the second
// (b here, instead_of). The control: one constraint, no cycle.
func TestPack_LogsTheUnitACycleReleases(t *testing.T) {
	jog3 := func(spans ...[2]float64) []jog {
		var out []jog
		for e, sp := range spans {
			out = append(out, jog{edge: e, from: sp[0], to: sp[1], toRail: -1, fromRail: -1, head: -1})
		}
		return out
	}
	releaseRec := func(edge, unmet, accepts string, instead ...any) map[string]any {
		var insteadOf any
		if len(instead) > 0 {
			insteadOf = instead
		}
		return rec("lane_cycle_released", map[string]any{"channel": 0.0, "released": []any{edge}, "unmet": []any{unmet}, "accepts": accepts, "instead_of": insteadOf})
	}
	for _, tc := range []struct {
		name string
		o    Options
		jogs []jog
		want []map[string]any
	}{
		{"a crossing", text, jog3([2]float64{35.5, 46.5}, [2]float64{37.5, 32.5}, [2]float64{39.5, 34.5}, [2]float64{32.5, 39.5}), []map[string]any{releaseRec("c", "b", "crossing")}},
		{"two verticals side by side", text, jog3([2]float64{21, 0}, [2]float64{0, 10}, [2]float64{11, 20}), []map[string]any{releaseRec("q", "r", "side_by_side")}},
		{"two verticals on one column", text, jog3([2]float64{20, 0}, [2]float64{0, 10}, [2]float64{10, 20}), []map[string]any{releaseRec("p", "q", "one_column")}},
		{"another unit of a one-column tier", text, jog3([2]float64{2.5, 10.5}, [2]float64{0.5, 7.5}, [2]float64{7.5, 6.5}, [2]float64{6.5, 0.5}), []map[string]any{releaseRec("d", "b", "one_column", "b")}},
		{"another unit of the tier", text, jog3([2]float64{52.5, 73.5}, [2]float64{70.5, 67.5}, [2]float64{73.5, 69.5}, [2]float64{68.5, 53.5}), []map[string]any{releaseRec("d", "a", "side_by_side", "b")}},
		{"the control", screen, jog3([2]float64{40, -20}, [2]float64{-20, 100}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids := []string{"a", "b", "c", "d"}
			if len(tc.jogs) == 3 {
				ids = []string{"p", "q", "r"}
			}
			lv := &lgraph.Level{}
			for _, id := range ids {
				lv.Edges = append(lv.Edges, lgraph.Edge{ID: id})
			}
			r := &router{g: &lgraph.Graph{Level: lv}, o: tc.o, lanes: laneMap{}}
			ctx, buf := layoutdbgtest.Capture()
			r.pack(ctx, 0, tc.jogs, nil, nil)
			assert.Equal(t, tc.want, named(t, buf, "lane_cycle_released"))
		})
	}
}

// TestPack_AFanPairThatCannotAgreeIsReleased pins S8's fan pairing (S12,
// Rule C): two first jogs heading apart from one source, one rank of a
// fan, whose verticals would run side by side unless the right-hand one
// sits above, cannot share a lane. The pair is released and the channel
// packs as if unpaired: as many lanes, none of them empty.
func TestPack_AFanPairThatCannotAgreeIsReleased(t *testing.T) {
	jogs := func() []jog {
		return []jog{
			{edge: 0, from: 100, to: 90, toRail: -1, fromRail: -1, head: 0},  // leaves its lane down at 90
			{edge: 1, from: 105, to: 200, toRail: -1, fromRail: -1, head: 0}, // reaches its lane from above at 105
		}
	}
	o := screen
	o.InLaneGap = 30
	wires := []wire{{stops: []float64{100, 90}}, {stops: []float64{105, 200}}}
	alone := &router{o: o, wires: wires, lanes: laneMap{}}
	want := alone.pack(context.Background(), 0, jogs(), nil, nil)
	require.Equal(t, 2, want, "unpaired, edge 1 above edge 0")

	o.Fans = [][]int{{0, 1}}
	r := &router{o: o, wires: wires, lanes: laneMap{}}
	assert.Equal(t, want, r.pack(context.Background(), 0, jogs(), nil, nil), "as many lanes as unpaired")
	used := make([]bool, want)
	for _, e := range []int{0, 1} {
		lane := r.lanes[[2]int{e, 0}]
		require.Less(t, lane, want, "edge %d", e)
		used[lane] = true
	}
	assert.Equal(t, []bool{true, true}, used, "no lane left empty")
	assert.Equal(t, alone.lanes, r.lanes, "the lanes unpaired")
}

// TestPack_AFanPairsItsSecondRankToo pins S8's fan pairing (S12, Rule
// C) past a fan's outer rank: four first jogs from one source, two
// heading left and two right, and another wire's jog that must sit above
// the inner left one (its column from above crosses that jog's span
// otherwise). Unpaired, the inner left jog drops below it while the inner
// right one stays a lane higher; paired, the fan's second rank, ranked
// from both ends of its columns, shares one lane as its first does, in as
// many lanes.
func TestPack_AFanPairsItsSecondRankToo(t *testing.T) {
	jogs := func() []jog {
		return []jog{
			{edge: 0, from: 100, to: 0, toRail: -1, fromRail: -1, head: 0},   // outer left
			{edge: 1, from: 104, to: 50, toRail: -1, fromRail: -1, head: 0},  // inner left
			{edge: 2, from: 108, to: 160, toRail: -1, fromRail: -1, head: 0}, // inner right
			{edge: 3, from: 112, to: 210, toRail: -1, fromRail: -1, head: 0}, // outer right
			{edge: 4, from: 70, to: 40, toRail: -1, fromRail: -1, head: -1},  // another wire, above the inner left
		}
	}
	wires := []wire{
		{stops: []float64{100, 0}}, {stops: []float64{104, 50}}, {stops: []float64{108, 160}},
		{stops: []float64{112, 210}}, {stops: []float64{70, 40}},
	}
	lanes := func(r *router) []int {
		out := make([]int, len(wires))
		for e := range out {
			out[e] = r.lanes[[2]int{e, 0}]
		}
		return out
	}
	alone := &router{o: screen, wires: wires, lanes: laneMap{}}
	require.Equal(t, 3, alone.pack(context.Background(), 0, jogs(), nil, nil))
	require.Equal(t, []int{0, 2, 1, 0, 1}, lanes(alone), "unpaired, the second rank on two lanes")

	o := screen
	o.Fans = [][]int{{0, 1, 2, 3}}
	r := &router{o: o, wires: wires, lanes: laneMap{}}
	assert.Equal(t, 3, r.pack(context.Background(), 0, jogs(), nil, nil), "as many lanes")
	assert.Equal(t, []int{0, 2, 2, 0, 1}, lanes(r), "each rank on one lane")
}

// TestPack_AFanPairsOnlyLoneJogsHeadingApart pins which units S8's fan
// pairing (S12, Rule C) pairs: a rank's two first jogs that run in the
// channel alone and head apart. Two heading the same way overlap at the
// source and are not paired, nor are the jogs of a rail, one unit drawn
// as one run, nor a rank whose other edge runs no first jog here.
func TestPack_AFanPairsOnlyLoneJogsHeadingApart(t *testing.T) {
	pairs := func(jogs []jog) [][2]int {
		wires := make([]wire, len(jogs))
		for _, j := range jogs {
			wires[j.edge] = wire{stops: []float64{j.from, j.to}}
		}
		o := screen
		o.Fans = [][]int{{0, 1}}
		r := &router{o: o, wires: wires, lanes: laneMap{}}
		return r.fanPairs(jogs, r.units(jogs, nil, nil, false))
	}
	assert.Equal(t, [][2]int{{0, 1}}, pairs([]jog{
		{edge: 0, from: 100, to: 0, toRail: -1, fromRail: -1, head: 0},
		{edge: 1, from: 104, to: 200, toRail: -1, fromRail: -1, head: 0},
	}), "heading apart: paired")
	assert.Empty(t, pairs([]jog{
		{edge: 0, from: 100, to: 0, toRail: -1, fromRail: -1, head: 0},
		{edge: 1, from: 104, to: 50, toRail: -1, fromRail: -1, head: 0},
	}), "heading the same way")
	assert.Empty(t, pairs([]jog{
		{edge: 0, from: 100, to: 0, toRail: -1, fromRail: 0, head: 0},
		{edge: 1, from: 100, to: 200, toRail: -1, fromRail: 0, head: 0},
	}), "a rail out of one bottom vertex")
	assert.Empty(t, pairs([]jog{
		{edge: 0, from: 100, to: 0, toRail: -1, fromRail: -1, head: 0},
		{edge: 1, from: 150, to: 200, toRail: -1, fromRail: -1, head: -1},
	}), "edge 1's jog here is not its first")
}

// TestRoute_JogsExactlyTheInLaneGapApartShareALane pins S8 (Lanes): a unit
// takes a lane that keeps at least InLaneGap to every run already there,
// a floor with no tolerance beyond float noise. a->c jogs from 100 to 120
// and b->d from 128 to 148, exactly InLaneGap (8) apart: one lane. 0.1
// nearer, they take two. The four nodes have no width, so no port of
// theirs gives way: a box's would, to exactly InLaneGap beside the other
// wire's port (S8, Ports).
func TestRoute_JogsExactlyTheInLaneGapApartShareALane(t *testing.T) {
	widths := map[string]float64{"a": 0, "b": 0, "c": 0, "d": 0}
	r, _ := routed(t, graph(t, widths, "a->c", "b->d"), screen, map[string]float64{"a": 100, "b": 128, "c": 120, "d": 148})
	assert.Equal(t, []int{1}, r.Lanes, "8 apart: one lane")
	r, _ = routed(t, graph(t, widths, "a->c", "b->d"), screen, map[string]float64{"a": 100, "b": 127.9, "c": 120, "d": 147.9})
	assert.Equal(t, []int{2}, r.Lanes, "7.9 apart: two lanes")
}

// swapped routes a text channel where two wires swap columns (S8, Lanes),
// under dir, in cells: U above L, both with three ports on the face that
// meets the channel, as crowded as a port that would give way finds no
// spot (S8, Ports). U->Q leaves U's right port for a dummy column at 108
// in L's layer; P->L comes down a dummy column at P's x, p, in U's layer
// to L's right port, which lies on U->Q's out-port column. Each wire
// reaches its lane on the column the other leaves its lane on, so either
// lane order shares a run (C9.1). Y->L and U->X fill the left of the
// faces; Q sits at q. With third, T0->T3 runs from layer 0 to layer 3
// down dummy columns at third[0] in U's layer and third[1] in L's.
func swapped(t *testing.T, dir model.Direction, p, q float64, third ...float64) (*Result, func(id string) []model.Point, []map[string]any) {
	t.Helper()
	o, w, h := text, 8.0, 3.0
	if dir == model.Right || dir == model.Left {
		o, w, h = Options{Clearance: 1, Span: 1, Reach: 2, BaseGap: 4, LaneGap: 2, InLaneGap: 1, Snap: 0.5, Text: true}, 4, 8
	}
	o.Dir = dir
	xs := map[string]float64{"Y": 92, "U": 100, "X": 92, "L": 100, "P": p, "P->L#0@1": p, "U->Q#0@2": 108, "Q": q}
	if len(third) == 2 {
		xs["T0"], xs["T3"], xs["T0->T3#0@1"], xs["T0->T3#0@2"] = 92, 124, third[0], third[1]
	}
	return swap(t, o, w, h, xs)
}

// swap routes swapped's channel under o, its nodes w by h, its vertices at
// xs; with xs["T0"] set, T0->T3 too, declared before U->Q and P->L so that
// its dummies come first in their layers.
func swap(t *testing.T, o Options, w, h float64, xs map[string]float64) (*Result, func(id string) []model.Point, []map[string]any) {
	t.Helper()
	specs := []string{"Y", "U", "X", "L", "P", "Q", "U->L", "U->X", "Y->L", "U->Q", "P->L"}
	layers := []int{1, 1, 2, 2, 0, 3}
	if _, ok := xs["T0"]; ok {
		specs = []string{"Y", "U", "X", "L", "P", "Q", "T0", "T3", "U->L", "U->X", "Y->L", "T0->T3", "U->Q", "P->L"}
		layers = append(layers, 0, 3)
	}
	lv := lgraphtest.Level(t, specs...)
	for i := range lv.Nodes {
		lv.Nodes[i].W, lv.Nodes[i].H = w, h
	}
	dummyW := 8.0 // S14's DummyWidth: 8 px on screen, a cell in text
	if o.Text {
		dummyW = 1
	}
	g, err := lgraph.Build(lv, layers, nil, dummyW)
	require.NoError(t, err)
	ctx, buf := layoutdbgtest.Capture()
	res := Route(ctx, g, positions(t, g, xs), o)
	route := func(id string) []model.Point {
		for e, ed := range g.Level.Edges {
			if ed.ID == id {
				return res.Edges[e]
			}
		}
		require.Failf(t, "no edge", "%s", id)
		return nil
	}
	return res, route, named(t, buf, "columns_swapped")
}

// sharedRuns lists the pairs of edges whose routes run along one track,
// within snap, over more than float noise: C9.1's shared runs.
func sharedRuns(edges [][]model.Point, snap float64) [][2]int {
	var out [][2]int
	along := func(p, q, s, u model.Point, x func(model.Point) float64, y func(model.Point) float64) bool {
		if x(p) != x(q) || x(s) != x(u) || math.Abs(x(p)-x(s)) > snap {
			return false
		}
		lo := math.Max(math.Min(y(p), y(q)), math.Min(y(s), y(u)))
		hi := math.Min(math.Max(y(p), y(q)), math.Max(y(s), y(u)))
		return hi-lo > 1e-6
	}
	px, py := func(p model.Point) float64 { return p.X }, func(p model.Point) float64 { return p.Y }
	for a := range edges {
		for b := a + 1; b < len(edges); b++ {
			shared := false
			for i := 0; i+1 < len(edges[a]) && !shared; i++ {
				for j := 0; j+1 < len(edges[b]) && !shared; j++ {
					p, q, s, u := edges[a][i], edges[a][i+1], edges[b][j], edges[b][j+1]
					shared = along(p, q, s, u, px, py) || along(p, q, s, u, py, px)
				}
			}
			if shared {
				out = append(out, [2]int{a, b})
			}
		}
	}
	return out
}

// TestRoute_NoSharedRunBetweenTwoJogs pins S8's lanes on two wires that
// swap columns in one text channel (swapped): one of their stops moves off
// the column it shares, to InLaneGap from the other wire's, toward its
// own wire's other column, and the lane order then keeps the two apart.
// U->Q's dummy run, with Q's port on its x, moves off P->L's column, in
// every direction and on screen (20 px wide nodes, 60 px apart). The move
// that removes the most jogs wins: with Q's port where the move lands
// (DOWN and UP, the probe's seed 57 under DOWN and UP), the dummy alone
// moves, onto it, and U->Q keeps one jog. A later stop moves where the
// first may not: with P->L's column on U->Q's dummy column (108), U->Q's
// move, first of two that tie, would leave a one-cell jog beside Q's port
// (under Q2's floor), so P->L's dummy run, with P's port, moves instead.
// The control: P->L a few cells farther out, where the lane order alone
// keeps the wires apart and nothing moves.
func TestRoute_NoSharedRunBetweenTwoJogs(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		gap := text.InLaneGap
		if dir == model.Right || dir == model.Left {
			gap = 1
		}
		t.Run("a dummy run moves off/"+dir.String(), func(t *testing.T) {
			res, route, recs := swapped(t, dir, 108, 108)
			assert.Empty(t, sharedRuns(res.Edges, text.Snap))
			uq, pl := route("U->Q#0"), route("P->L#0")
			assert.Equal(t, pl[0].X-gap, uq[len(uq)-1].X, "U->Q ends InLaneGap inside P->L's column: %v", uq)
			require.Len(t, recs, 1)
			assert.Equal(t, "U->Q#0", recs[0]["moved"])
			assert.Equal(t, 2.0, recs[0]["stops"], "the dummy and Q's port on its x")
		})
		t.Run("the control/"+dir.String(), func(t *testing.T) {
			res, _, recs := swapped(t, dir, 111, 108)
			assert.Empty(t, sharedRuns(res.Edges, text.Snap))
			assert.Empty(t, recs, "no swap")
		})
	}
	t.Run("a dummy run moves off/screen", func(t *testing.T) {
		res, route, recs := swap(t, screen, 20, 40, map[string]float64{
			"Y": 40, "U": 100, "X": 40, "L": 100, "P": 160, "P->L#0@1": 160, "U->Q#0@2": 160, "Q": 160,
		})
		assert.Empty(t, sharedRuns(res.Edges, screen.Snap))
		uq, pl := route("U->Q#0"), route("P->L#0")
		assert.Equal(t, pl[0].X-screen.InLaneGap, uq[len(uq)-1].X, "U->Q ends InLaneGap inside P->L's column: %v", uq)
		require.Len(t, recs, 1)
		assert.Equal(t, "U->Q#0", recs[0]["moved"])
		assert.Equal(t, 2.0, recs[0]["stops"])
	})
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run("a later stop moves where the first may not/"+dir.String(), func(t *testing.T) {
			res, route, recs := swapped(t, dir, 107.5, 106.5)
			assert.Empty(t, sharedRuns(res.Edges, text.Snap))
			assert.Contains(t, route("U->Q#0"), model.Point{X: 108, Y: route("U->Q#0")[1].Y}, "U->Q keeps its dummy column")
			require.Len(t, recs, 1)
			assert.Equal(t, "P->L#0", recs[0]["moved"])
			assert.Equal(t, 2.0, recs[0]["stops"], "P->L's dummy and P's port")
			assert.Equal(t, 106.0, recs[0]["to"])
		})
		t.Run("a dummy moves onto its next stop/"+dir.String(), func(t *testing.T) {
			res, route, recs := swapped(t, dir, 108, 106)
			assert.Empty(t, sharedRuns(res.Edges, text.Snap))
			uq := route("U->Q#0")
			assert.Len(t, uq, 4, "one jog: %v", uq)
			require.Len(t, recs, 1)
			assert.Equal(t, "U->Q#0", recs[0]["moved"])
			assert.Equal(t, 1.0, recs[0]["stops"])
		})
	}
}

// TestRoute_ASwapStaysWhereAThirdWireHoldsEveryLanding pins S8's lanes
// where no stop of two swapping jogs may move for another wire: T0->T3
// runs down column 106 through U's and L's layers (swapped), where U->Q's
// dummy run would land (106.5) and P->L's would too (106), within
// InLaneGap of it, and the two ports' moves run off their faces. The jogs
// keep their columns, sharing their run, and columns_swapped logs the
// pair with no edge moved.
func TestRoute_ASwapStaysWhereAThirdWireHoldsEveryLanding(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run(dir.String(), func(t *testing.T) {
			res, route, recs := swapped(t, dir, 108, 108, 106, 106)
			uq, pl := route("U->Q#0"), route("P->L#0")
			assert.Equal(t, 108.0, uq[len(uq)-1].X, "U->Q keeps its column")
			assert.Equal(t, 108.5, pl[0].X, "P->L keeps its column")
			assert.NotEmpty(t, sharedRuns(res.Edges, text.Snap), "the swap stays")
			require.Len(t, recs, 1)
			assert.Equal(t, []any{"U->Q#0", "P->L#0"}, recs[0]["edges"])
			assert.Equal(t, "", recs[0]["moved"])
			assert.Equal(t, 0.0, recs[0]["stops"])
		})
	}
}

// TestRoute_FourAnchoredPortsKeepTheirSwap pins S8's lanes where no stop
// of two swapping jogs may move (the probe's seed 348 under RIGHT and
// LEFT, whose two wires swap columns between two groups' anchored ports,
// S9): the jogs keep their columns, and columns_swapped logs the pair
// with no edge moved, from and to on the first edge's lower stop.
func TestRoute_FourAnchoredPortsKeepTheirSwap(t *testing.T) {
	g := shaped(t, func(lv *lgraph.Level) {
		for i := range lv.Nodes {
			lv.Nodes[i].Group, lv.Nodes[i].W, lv.Nodes[i].H = true, 40, 10
		}
		lv.Edges[0].Anchor = [2]lgraph.Anchor{{On: true, At: -10}, {On: true, At: 10}}
		lv.Edges[1].Anchor = [2]lgraph.Anchor{{On: true, At: 10}, {On: true, At: -10}}
	}, "a->b", "a->b")
	ctx, buf := layoutdbgtest.Capture()
	res := Route(ctx, g, []float64{100, 100}, text)
	assert.Equal(t, 90.0, res.Edges[0][0].X)
	assert.Equal(t, 110.0, res.Edges[0][len(res.Edges[0])-1].X)
	assert.Equal(t, 110.0, res.Edges[1][0].X)
	assert.Equal(t, 90.0, res.Edges[1][len(res.Edges[1])-1].X)
	assert.Equal(t, []map[string]any{rec("columns_swapped", map[string]any{
		"channel": 0.0, "edges": []any{"a->b#0", "a->b#1"}, "near": false, "moved": "", "stops": 0.0, "from": 110.0, "to": 110.0, "refused": 0.0,
	})}, named(t, buf, "columns_swapped"))
}

// TestRoute_ANearJogKeepsOffTheTrunksRail pins S8's lanes at a pinned
// in-vertex: group g's two wires into diamond d, below it, leave anchored
// ports that never move, one 4 px beside d's in-vertex and one 60 px off
// it. On the rail's one lane the near wire's column would come down 4 px
// beside the trunk the far wire's run feeds (C9.2); so the near jog keeps
// off the rail and takes the lane above it, joining the trunk a lane
// before the far one, and rail_parted logs the vertex, its x and both
// jogs. Mirrored, the near wire 4 px on the other side. The controls: the
// near port 8 px off, exactly InLaneGap, where both share the rail's lane,
// and 8 px less float noise (1e-7) off, which fits as exactly InLaneGap
// does. Each runs under every direction.
func TestRoute_ANearJogKeepsOffTheTrunksRail(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, tc := range []struct {
			name      string
			near, far float64
			parts     bool
		}{
			{"4 px right", 4, -60, true},
			{"4 px left", -4, 60, true},
			{"8 px right_control", 8, -60, false},
			{"8 px less float noise right_control", 8 - 1e-7, -60, false},
		} {
			t.Run(fmt.Sprintf("%s, %v", tc.name, dir), func(t *testing.T) {
				g := shaped(t, func(lv *lgraph.Level) {
					lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 300, 200
					lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: tc.near}
					lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: tc.far}
				}, "g->d:diamond", "g->d")
				o := screen
				o.Dir = dir
				xs := map[string]float64{"g": 0, "d": 0}
				res, route := routed(t, g, o, xs)
				near, far := route("g->d#0"), route("g->d#1")
				parted := logged(t, g, o, xs, "rail_parted")
				if !tc.parts {
					assertRoute(t, pts(tc.near, 200, tc.near, 224, 0, 224, 0, 248), near)
					assertRoute(t, pts(tc.far, 200, tc.far, 224, 0, 224, 0, 248), far)
					assert.Empty(t, parted)
					return
				}
				assert.Equal(t, []int{2}, res.Lanes, "two lanes")
				assertRoute(t, pts(tc.near, 200, tc.near, 224, 0, 224, 0, 256), near)
				assertRoute(t, pts(tc.far, 200, tc.far, 232, 0, 232, 0, 256), far)
				assert.Equal(t, []map[string]any{rec("rail_parted", map[string]any{
					"channel": 0.0, "node": "d", "x": 0.0, "near": []any{"g->d#0"}, "far": []any{"g->d#1"},
				})}, parted)
			})
		}
	}
}

// sideBySide lists the pairs of edges whose routes run a segment of each
// along parallel tracks more than snap and less than gap apart, over more
// than float noise: C9.2's verticals side by side, off one column.
func sideBySide(edges [][]model.Point, snap, gap float64) [][2]int {
	var out [][2]int
	along := func(p, q, s, u model.Point, x func(model.Point) float64, y func(model.Point) float64) bool {
		if x(p) != x(q) || x(s) != x(u) {
			return false
		}
		if d := math.Abs(x(p) - x(s)); d <= snap || d >= gap {
			return false
		}
		lo := math.Max(math.Min(y(p), y(q)), math.Min(y(s), y(u)))
		hi := math.Min(math.Max(y(p), y(q)), math.Max(y(s), y(u)))
		return hi-lo > 1e-6
	}
	px, py := func(p model.Point) float64 { return p.X }, func(p model.Point) float64 { return p.Y }
	for a := range edges {
		for b := a + 1; b < len(edges); b++ {
			beside := false
			for i := 0; i+1 < len(edges[a]) && !beside; i++ {
				for j := 0; j+1 < len(edges[b]) && !beside; j++ {
					p, q, s, u := edges[a][i], edges[a][i+1], edges[b][j], edges[b][j+1]
					beside = along(p, q, s, u, px, py) || along(p, q, s, u, py, px)
				}
			}
			if beside {
				out = append(out, [2]int{a, b})
			}
		}
	}
	return out
}

// nearSwap routes the probe's seed 79 under RIGHT and LEFT remade small,
// in the engine's frame under dir: group G above diamond D and circle N.
// G->D leaves an anchored port 2.75 px inside D->G's side column on D's
// left (Reach out, at -60) for D's in-vertex (0); D->G, a back edge,
// leaves that column for an anchored port at back, 5.25 px beside the
// in-vertex at the control's 8.25 too. The two jogs nearly swap columns,
// each within InLaneGap of the one the other leaves its lane on, so
// either lane order runs two verticals side by side (C9.2). G->N's
// anchored port 16 px left of G->D's holds the column's give-way, by
// InLaneGap steps, off every spot but the one exactly InLaneGap from
// both ports (-65.25), which no step lands on. It returns the result, a
// route accessor and the columns_swapped records.
func nearSwap(t *testing.T, dir model.Direction, back float64) (*Result, func(id string) []model.Point, []map[string]any) {
	t.Helper()
	g := shaped(t, func(lv *lgraph.Level) {
		lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 300, 100
		lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: 42.75}
		lv.Edges[1].Anchor[1] = lgraph.Anchor{On: true, At: 100 + back}
		lv.Edges[2].Anchor[0] = lgraph.Anchor{On: true, At: 26.75}
	}, "G->D:diamond", "D->G", "G->N:circle")
	o := screen
	o.Dir = dir
	xs := map[string]float64{"G": -100, "D": 0, "N": -120}
	ctx, buf := layoutdbgtest.Capture()
	res := Route(ctx, g, positions(t, g, xs), o)
	route := func(id string) []model.Point {
		for e, ed := range g.Level.Edges {
			if ed.ID == id {
				return res.Edges[e]
			}
		}
		require.Failf(t, "no edge", "%s", id)
		return nil
	}
	return res, route, named(t, buf, "columns_swapped")
}

// TestRoute_ANearSwapMovesAStopOffTheColumnItFaces pins S8's lanes on two
// jogs that nearly swap columns (nearSwap): of their four stops only D->G's
// side column may move, and on its own side of the port it faces, away
// from its wire's other column, it moves out to exactly InLaneGap from
// that port (-65.25), where its row stays clear; the lane order then puts
// D->G's jog above G->D's and keeps every vertical InLaneGap apart. The
// move inward, toward the wire's other column, would cross the port's x
// and leave the column inside Reach. The control: D->G's port 8.25 px off
// the in-vertex, where the lane order alone keeps the two apart and
// nothing moves. Each runs under every direction.
func TestRoute_ANearSwapMovesAStopOffTheColumnItFaces(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run("a side column moves out/"+dir.String(), func(t *testing.T) {
			res, route, recs := nearSwap(t, dir, 5.25)
			assert.Empty(t, sideBySide(res.Edges, screen.Snap, screen.InLaneGap), "no verticals side by side")
			assert.Empty(t, sharedRuns(res.Edges, screen.Snap))
			dg, gd := route("D->G#0"), route("G->D#0")
			assert.Equal(t, -65.25, dg[1].X, "D->G's column InLaneGap outside G->D's port: %v", dg)
			assert.Equal(t, -65.25, dg[2].X, "%v", dg)
			assert.Less(t, dg[3].Y, gd[2].Y, "D->G's jog above G->D's: %v %v", dg, gd)
			assert.Equal(t, []map[string]any{rec("columns_swapped", map[string]any{
				"channel": 0.0, "edges": []any{"G->D#0", "D->G#0"}, "near": true,
				"moved": "D->G#0", "stops": 1.0, "from": -60.0, "to": -65.25, "refused": 0.0,
			})}, recs)
		})
		t.Run("the control/"+dir.String(), func(t *testing.T) {
			res, route, recs := nearSwap(t, dir, 8.25)
			assert.Empty(t, sideBySide(res.Edges, screen.Snap, screen.InLaneGap), "no verticals side by side")
			assert.Equal(t, -60.0, route("D->G#0")[1].X, "D->G keeps its column Reach out")
			assert.Empty(t, recs, "no near swap")
		})
	}
}

// cycled routes a channel where a near swap's first move would make the
// lane order release a cycle (S8, Lanes): group G above rect N, 24 px
// wide, and node M, of shape, in N's row, or with below in the row under
// it through a dummy at 40. G->N#0 runs from an anchored port at 20 to N's
// left port (-4), G->N#1 from one at 41 to its right port (4), and G->M
// from one at -1 to M's in-port, or its dummy, at 40. G->N#1 and G->M
// nearly swap columns (5 and 1 px). G->M's column from above lies within
// InLaneGap of G->N#0's column down, so G->M sits above G->N#0, and
// G->N#0 above G->N#1, which would otherwise cross it. With held, G->Y
// runs straight down at -16 from an anchored port to Y, of no width, and
// holds N's left port off the one spot it could give way to, exactly
// InLaneGap beside G->M's column (-9; S8, Ports); N's right port's spot
// there (7) would release the cycle, so neither gives way. With twin too,
// G->Z runs straight down at 15 from an anchored port to Z, of no width,
// whose column puts that spot 7 exactly InLaneGap beside it as well. It
// returns the routes, the columns_swapped records and the port_gave_way
// ones.
func cycled(t *testing.T, shape string, w float64, held, below, twin bool) ([][]model.Point, []map[string]any, []map[string]any) {
	t.Helper()
	specs := []string{"G->N", "G->N", "G->M:" + shape}
	xs := map[string]float64{"G": 20, "N": 0, "M": 40}
	ranks := []int{0, 1, 1}
	if held {
		specs = append(specs, "G->Y")
		xs["Y"] = -16
		ranks = append(ranks, 1)
	}
	if twin {
		specs = append(specs, "G->Z")
		xs["Z"] = 15
		ranks = append(ranks, 1)
	}
	if below {
		ranks[2] = 2
		xs["G->M#0@1"] = 40
	}
	lv := lgraphtest.Level(t, specs...)
	lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 200, 100
	lv.Nodes[1].W, lv.Nodes[2].W = 24, w
	lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: 0}
	lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: 21}
	lv.Edges[2].Anchor[0] = lgraph.Anchor{On: true, At: -21}
	if held {
		lv.Nodes[3].W = 0
		lv.Edges[3].Anchor[0] = lgraph.Anchor{On: true, At: -36}
	}
	if twin {
		z := len(lv.Nodes) - 1
		lv.Nodes[z].W = 0
		lv.Edges[len(lv.Edges)-1].Anchor[0] = lgraph.Anchor{On: true, At: -5}
	}
	g, err := lgraph.Build(lv, ranks, nil, 8)
	require.NoError(t, err)
	ctx, buf := layoutdbgtest.Capture()
	res := Route(ctx, g, positions(t, g, xs), screen)
	return res.Edges, named(t, buf, "columns_swapped"), named(t, buf, "port_gave_way")
}

// TestRoute_ANearSwapTakesNoMoveThatReleasesALaneCycle pins S8's lanes on
// a near swap whose move would make its channel's lane order release a
// cycle (cycled, held): G->N#1's port moving out to InLaneGap from G->M's
// column above puts G->N#1 above G->M, above G->N#0, above G->N#1, and
// the unit released would cross G->N#0 twice. With M a diamond, whose
// in-vertex never moves, no other move is left: the jogs keep their
// columns, G->N#0 and G->N#1 cross nowhere, and columns_swapped logs the
// pair with no edge moved and the move refused. With M a rect 16 px wide
// in the row below, the next move is tried: G->M's dummy and M's port,
// which slides as far as the move needs but no farther, move to InLaneGap
// inside G->N#1's column above (33), which releases no cycle, and no two
// verticals run side by side (M's port in N's row would give way to that
// spot itself first, exactly InLaneGap beside G's port there; S8, Ports).
// Without G->Y no near swap is left (S8, Ports): N's left port takes the
// spot beside G->M's column (-9), which ends the constraint on G->M and
// G->N#0, so its right port then takes its own (7), no two verticals run
// side by side, and G->N#0 and G->N#1 cross nowhere.
func TestRoute_ANearSwapTakesNoMoveThatReleasesALaneCycle(t *testing.T) {
	t.Run("none left", func(t *testing.T) {
		edges, recs, gave := cycled(t, "diamond", 40, true, false, false)
		assert.Equal(t, 4.0, edges[1][len(edges[1])-1].X, "G->N#1 keeps its port")
		require.Len(t, gave, 2, "N's ports give way, finding no spot")
		assert.Equal(t, "G->N#1", gave[1]["edge"])
		assert.Equal(t, false, gave[1]["found"], "G->N#1's port finds no spot")
		assert.Equal(t, 1.0, gave[1]["refused"], "its spot beside G->M's column would release the cycle")
		assert.Empty(t, Crossings(edges[:2], model.HopRadius)[1], "G->N#0 and G->N#1 cross nowhere")
		assert.Equal(t, []map[string]any{rec("columns_swapped", map[string]any{
			"channel": 0.0, "edges": []any{"G->N#1", "G->M#0"}, "near": true,
			"moved": "", "stops": 0.0, "from": 4.0, "to": 4.0, "refused": 1.0,
		})}, recs)
	})
	t.Run("the next move", func(t *testing.T) {
		edges, recs, _ := cycled(t, "rect", 16, true, true, false)
		assert.Empty(t, sideBySide(edges, screen.Snap, screen.InLaneGap), "no verticals side by side")
		assert.Equal(t, 33.0, edges[2][len(edges[2])-1].X, "M's port InLaneGap inside G->N#1's column")
		assert.Empty(t, Crossings(edges[:2], model.HopRadius)[1], "G->N#0 and G->N#1 cross nowhere")
		assert.Equal(t, []map[string]any{rec("columns_swapped", map[string]any{
			"channel": 0.0, "edges": []any{"G->N#1", "G->M#0"}, "near": true,
			"moved": "G->M#0", "stops": 2.0, "from": 40.0, "to": 33.0, "refused": 1.0,
		})}, recs)
	})
	t.Run("a spot beside two ends, tried once", func(t *testing.T) {
		edges, _, gave := cycled(t, "diamond", 40, true, false, true)
		assert.Equal(t, 4.0, edges[1][len(edges[1])-1].X, "G->N#1 keeps its port")
		require.Len(t, gave, 3, "N's ports and Z's give way, finding no spot")
		assert.Equal(t, "G->N#1", gave[1]["edge"])
		assert.Equal(t, false, gave[1]["found"], "G->N#1's port finds no spot")
		assert.Equal(t, 1.0, gave[1]["refused"], "its spot beside G->M's and G->Z's columns, refused once")
	})
	t.Run("both ports give way", func(t *testing.T) {
		edges, recs, gave := cycled(t, "diamond", 40, false, false, false)
		assert.Empty(t, recs, "no near swap")
		assert.Equal(t, -9.0, edges[0][len(edges[0])-1].X, "G->N#0's port InLaneGap beside G->M's column")
		assert.Equal(t, 7.0, edges[1][len(edges[1])-1].X, "G->N#1's port InLaneGap beside it")
		assert.Empty(t, sideBySide(edges, screen.Snap, screen.InLaneGap), "no verticals side by side")
		assert.Empty(t, Crossings(edges[:2], model.HopRadius)[1], "G->N#0 and G->N#1 cross nowhere")
		require.Len(t, gave, 2)
		for k, e := range []string{"G->N#0", "G->N#1"} {
			assert.Equal(t, e, gave[k]["edge"])
			assert.Equal(t, true, gave[k]["beside"], "%s takes a spot beside", e)
		}
	})
}

// TestRoute_TwoJogsOfOneRailSwapNothing pins S8's lanes: group G's two
// wires into diamond D, below it, leave anchored ports 3 px either side of
// D's in-vertex, each jog reaching its lane within InLaneGap of the column
// the other leaves its lane on, as two jogs that nearly swap columns do;
// but both end on D's in-vertex, one rail that shares its run, and no swap
// is logged. The control: N, a rect of no width, in D's place, whose two
// in-ports sit on one x but form no rail: the two jogs nearly swap, and
// with none of their stops free to move, the swap is logged moving none.
func TestRoute_TwoJogsOfOneRailSwapNothing(t *testing.T) {
	for _, tc := range []struct {
		name, to string
		want     []map[string]any
	}{
		{"a rail", "D:diamond", nil},
		{"the control", "N", []map[string]any{rec("columns_swapped", map[string]any{
			"channel": 0.0, "edges": []any{"G->N#0", "G->N#1"}, "near": true,
			"moved": "", "stops": 0.0, "from": 0.0, "to": 0.0, "refused": 0.0,
		})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := shaped(t, func(lv *lgraph.Level) {
				lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 100, 40
				lv.Nodes[1].W = 0
				lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: -3}
				lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: 3}
			}, "G->"+tc.to, "G->"+tc.to[:1])
			ctx, buf := layoutdbgtest.Capture()
			Route(ctx, g, []float64{0, 0}, screen)
			assert.Equal(t, tc.want, named(t, buf, "columns_swapped"))
		})
	}
}

// TestClean_ComparesTheReleasesOfEachChannel pins S8's lanes: a near
// swap's move, or a port's spot beside, is taken only where each channel
// its stops run through releases no more units from a cycle than it does
// now; a move that trades a release from one channel to another is
// refused, though the two release as many in all.
func TestClean_ComparesTheReleasesOfEachChannel(t *testing.T) {
	assert.True(t, noMoreReleases([]int{1, 0}, []int{1, 0}), "as many in each")
	assert.True(t, noMoreReleases([]int{1, 2}, []int{0, 2}), "fewer in one")
	assert.False(t, noMoreReleases([]int{1, 0}, []int{0, 1}), "one traded to the other channel")
	assert.False(t, noMoreReleases([]int{0}, []int{1}), "one more")
}

// TestRoute_ANearSwapMovesAStopOffTheColumnItFacesInText pins S8's lanes in
// the text profile, in cells, InLaneGap two columns: group G's anchored
// ports at 0.5 and 10.5 feed A and B two rows down, through dummies on
// their columns, 9.5 and 1.5, so that each jog reaches its lane a column
// from the column the other leaves its lane on, a near swap. Of the four
// stops the anchored ports may not move; G->A's dummy, the first edge's
// lower stop, moves with A's port, its run below, to exactly InLaneGap
// from G->B's port, on its own side of it (8.5), and the lane order then
// puts G->A's jog above G->B's, no two verticals side by side. The
// control: B at 2.5, two columns from G->A's port, where the lane order
// alone keeps the two apart and nothing moves.
func TestRoute_ANearSwapMovesAStopOffTheColumnItFacesInText(t *testing.T) {
	for _, tc := range []struct {
		name string
		b    float64
		want []map[string]any
	}{
		{"a dummy moves", 1.5, []map[string]any{rec("columns_swapped", map[string]any{
			"channel": 0.0, "edges": []any{"G->A#0", "G->B#0"}, "near": true,
			"moved": "G->A#0", "stops": 2.0, "from": 9.5, "to": 8.5, "refused": 0.0,
		})}},
		{"the control", 2.5, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lv := lgraphtest.Level(t, "G->A", "G->B")
			lv.Nodes[0].Group, lv.Nodes[0].W, lv.Nodes[0].H = true, 20, 5
			lv.Nodes[1].W, lv.Nodes[1].H = 5, 3
			lv.Nodes[2].W, lv.Nodes[2].H = 3, 3
			lv.Edges[0].Anchor[0] = lgraph.Anchor{On: true, At: -5}
			lv.Edges[1].Anchor[0] = lgraph.Anchor{On: true, At: 5}
			g, err := lgraph.Build(lv, []int{0, 2, 2}, nil, 8)
			require.NoError(t, err)
			xs := map[string]float64{"G": 5.5, "A": 9.5, "B": tc.b, "G->A#0@1": 9.5, "G->B#0@1": tc.b}
			ctx, buf := layoutdbgtest.Capture()
			res := Route(ctx, g, positions(t, g, xs), text)
			// The lanes lie a row apart (LaneGap), which the art draws apart:
			// only the verticals keep InLaneGap.
			a, b := res.Edges[0], res.Edges[1]
			for i := 0; i+1 < len(a); i++ {
				for j := 0; j+1 < len(b); j++ {
					p, q, s, u := a[i], a[i+1], b[j], b[j+1]
					if p.X != q.X || s.X != u.X {
						continue
					}
					lo, hi := math.Max(math.Min(p.Y, q.Y), math.Min(s.Y, u.Y)), math.Min(math.Max(p.Y, q.Y), math.Max(s.Y, u.Y))
					assert.False(t, hi-lo > 1e-6 && math.Abs(p.X-s.X) < text.InLaneGap, "verticals side by side: %v %v", a, b)
				}
			}
			assert.Equal(t, tc.want, named(t, buf, "columns_swapped"))
		})
	}
}
