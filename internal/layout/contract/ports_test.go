package contract

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/oxforge/diago/internal/model"
)

// fan is a DOWN scene: a feeds decision d (a diamond or a circle, 80 x 46 or
// 46 x 46 at (100,143): vertices top (100,120), bottom (100,166), left and
// right at y=143); b and c sit below it.
func fan(shape model.Shape, edges ...model.PositionedEdge) *model.PositionedGraph {
	w := 80.0
	if shape == model.ShapeCircle {
		w = 46
	}
	return layout(240, 300, []model.PositionedNode{
		rect("a", 100, 40),
		shaped("d", shape, 100, 143, w, 46),
		rect("b", 60, 260),
		rect("c", 180, 260),
	}, edges...)
}

var (
	aToTop     = wire("a", "d", 100, 60, 100, 120)
	dLeftToB   = wire("d", "b", 60, 143, 40, 143, 40, 240)
	dRightToC  = wire("d", "c", 140, 143, 180, 143, 180, 240)
	dBottomToB = wire("d", "b", 100, 166, 100, 200, 60, 200, 60, 240)
	dBottomToC = wire("d", "c", 100, 166, 100, 200, 180, 200, 180, 240)
)

func TestC8_CleanDecision(t *testing.T) {
	vs := check(fan(model.ShapeDiamond, aToTop, dLeftToB, dRightToC))
	for _, v := range vs {
		assert.NotContains(t, v.Rule, "C8", "%v", v)
	}
}

func TestC8_1_VerticesOnly(t *testing.T) {
	midEdge := wire("d", "b", 80, 131.5, 80, 100, 40, 100, 40, 240)
	assert.True(t, has(check(fan(model.ShapeDiamond, aToTop, midEdge)), "C8.1", "d->b#0"))
}

func TestC8_2_ForwardEdgesEnterTheInVertex(t *testing.T) {
	intoLeft := wire("a", "d", 100, 60, 100, 80, 40, 80, 40, 143, 60, 143)
	assert.True(t, has(check(fan(model.ShapeDiamond, intoLeft)), "C8.2", "a->d#0"))
	vs := Check(fan(model.ShapeDiamond, intoLeft), Options{Limits: ScreenLimits(), Direction: model.Auto})
	assert.False(t, has(vs, "C8.2", "a->d#0"), "Auto skips the direction-dependent clauses")
	assert.True(t, has(vs, "C8.2", "layout"), "and reports the skip: %v", vs)
}

func TestC8_3_NothingLeavesTheInVertex(t *testing.T) {
	outOfTop := wire("d", "b", 100, 120, 100, 100, 10, 100, 10, 260, 20, 260)
	assert.True(t, has(check(fan(model.ShapeDiamond, outOfTop)), "C8.3", "d->b#0"))
}

func TestC8_4_BackEdgesUseCrossAxisVertices(t *testing.T) {
	intoBottom := wire("b", "d", 60, 240, 60, 200, 100, 200, 100, 166)
	intoRight := wire("b", "d", 60, 240, 60, 200, 160, 200, 160, 143, 140, 143)
	assert.True(t, has(check(fan(model.ShapeDiamond, intoBottom)), "C8.4", "b->d#0"))
	assert.False(t, has(check(fan(model.ShapeDiamond, intoRight)), "C8.4", "b->d#0"))
}

// TestC8_4_BackEdgesUnderRight pins C8.4's cross axis under RIGHT: a back
// edge from b, downstream on the right, attaches to diamond d (80 x 46 at
// (143,100): left (103,100), right (183,100), top (143,77), bottom
// (143,123)) at its top or bottom vertex, never at its left or right one.
func TestC8_4_BackEdgesUnderRight(t *testing.T) {
	for _, tc := range []struct {
		name string
		e    model.PositionedEdge
		want bool
	}{
		{"into the top vertex", wire("b", "d", 260, 80, 260, 50, 143, 50, 143, 77), false},
		{"into the bottom vertex", wire("b", "d", 260, 120, 260, 150, 143, 150, 143, 123), false},
		{"into the right vertex", wire("b", "d", 220, 100, 183, 100), true},
		{"into the left vertex", wire("b", "d", 260, 80, 260, 40, 80, 40, 80, 100, 103, 100), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg := layout(340, 200, []model.PositionedNode{shaped("d", model.ShapeDiamond, 143, 100, 80, 46), rect("b", 260, 100)}, tc.e)
			vs := Check(pg, Options{Limits: ScreenLimits(), Direction: model.Right})
			assert.Equal(t, tc.want, has(vs, "C8.4", "b->d#0"), "%v", filter(vs, "C8.4"))
		})
	}
}

func TestC8_5_OwnVertices(t *testing.T) {
	t.Run("diamond: two edges share the bottom vertex", func(t *testing.T) {
		assert.True(t, has(check(fan(model.ShapeDiamond, dBottomToB, dBottomToC)), "C8.5", "d->c#0"))
	})
	t.Run("circle: a fan-out toward one side may merge", func(t *testing.T) {
		assert.False(t, has(check(fan(model.ShapeCircle, dBottomToB, dBottomToC)), "C8.5", "d->c#0"))
	})
	t.Run("circle: a partial merge is not a fan-out", func(t *testing.T) {
		rightToC := wire("d", "c", 123, 143, 180, 143, 180, 240)
		rightToC.ID = "d->c#1"
		assert.True(t, has(check(fan(model.ShapeCircle, dBottomToB, dBottomToC, rightToC)), "C8.5", "d->c#0"))
	})
	t.Run("circle: a back edge leaving beside a merged fan-out", func(t *testing.T) {
		toA := wire("d", "a", 123, 143, 200, 143, 200, 40, 140, 40)
		assert.False(t, has(check(fan(model.ShapeCircle, dBottomToB, dBottomToC, toA)), "C8.5", "d->c#0"))
	})
	t.Run("an exit off every vertex counts toward four", func(t *testing.T) {
		// d's fourth forward edge leaves the middle of its lower right
		// side (C8.1); with four edges the other three may share
		e3 := dRightToC
		e3.ID = "d->c#1"
		off := wire("d", "c", 120, 154.5, 120, 210, 170, 210, 170, 240)
		off.ID = "d->c#2"
		vs := check(fan(model.ShapeDiamond, dBottomToB, dBottomToC, e3, off))
		assert.True(t, has(vs, "C8.1", "d->c#2"))
		assert.Empty(t, filter(vs, "C8.5"))
	})
	t.Run("an exit off every vertex breaks a circle's merge", func(t *testing.T) {
		// the circle's two bottom exits are not all of its forward edges
		off := wire("d", "c", 116.26, 159.26, 116.26, 210, 170, 210, 170, 240)
		off.ID = "d->c#2"
		vs := check(fan(model.ShapeCircle, dBottomToB, dBottomToC, off))
		assert.True(t, has(vs, "C8.1", "d->c#2"))
		assert.True(t, has(vs, "C8.5", "d->c#0"))
	})
	t.Run("more than three edges may share", func(t *testing.T) {
		e3, e4 := dBottomToB, dBottomToC
		e3.ID, e4.ID = "d->b#1", "d->c#1"
		vs := check(fan(model.ShapeDiamond, dBottomToB, dBottomToC, e3, e4))
		for _, v := range vs {
			assert.NotEqual(t, "C8.5", v.Rule, "%v", v)
		}
	})
}

// TestC8_5_CountsOnlyForwardEdges pins C8.5's count: only the outgoing
// forward edges must leave from their own vertices, and a back edge that
// leaves the node keeps to C8.4 alone, sharing a side vertex with another
// back edge or a forward edge, and counting toward neither three nor four.
func TestC8_5_CountsOnlyForwardEdges(t *testing.T) {
	toA := func(id string, xy ...float64) model.PositionedEdge {
		e := wire("d", "a", xy...)
		e.ID = id
		return e
	}
	dLeftToA := toA("d->a#0", 60, 143, 40, 143, 40, 40, 60, 40)
	dRightToA := toA("d->a#0", 140, 143, 160, 143, 160, 40, 140, 40)
	dRightToA1 := toA("d->a#1", 140, 143, 160, 143, 160, 40, 140, 40)
	dRightToA2 := toA("d->a#2", 140, 143, 160, 143, 160, 40, 140, 40)
	dRightToC1 := dRightToC
	dRightToC1.ID = "d->c#1"
	tests := []struct {
		name  string
		edges []model.PositionedEdge
		want  []string // the edges C8.5 reports
	}{
		{"two back edges share a side vertex beside a forward exit", []model.PositionedEdge{dBottomToB, dRightToA, dRightToA1}, nil},
		{"three back edges leave", []model.PositionedEdge{dLeftToA, dRightToA1, dRightToA2}, nil},
		{"a back edge shares a side vertex with a forward exit", []model.PositionedEdge{dBottomToB, dRightToC, dRightToA}, nil},
		{"three forward edges beside a back edge are no four", []model.PositionedEdge{dBottomToB, dBottomToC, dRightToC1, dLeftToA}, []string{"d->c#0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, v := range check(fan(model.ShapeDiamond, append([]model.PositionedEdge{aToTop}, tt.edges...)...)) {
				assert.NotEqual(t, "C8.4", v.Rule, "the back edges keep to C8.4: %v", v)
				if v.Rule == "C8.5" {
					got = append(got, v.Subject)
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
	t.Run("Auto knows no forward edge", func(t *testing.T) {
		vs := Check(fan(model.ShapeDiamond, dBottomToB, dBottomToC), Options{Limits: ScreenLimits(), Direction: model.Auto})
		assert.False(t, has(vs, "C8.5", "d->c#0"))
		assert.True(t, has(vs, "C8.5", "layout"), "the skip reported: %v", vs)
	})
}

func TestEdgeKind(t *testing.T) {
	upper, lower := rect("u", 60, 40), rect("l", 60, 140)
	leftN, rightN := rect("l", 60, 40), rect("r", 180, 40)
	tests := []struct {
		dir      model.Direction
		from, to model.PositionedNode
		want     kind
	}{
		{model.Down, upper, lower, forward},
		{model.Down, lower, upper, back},
		{model.Up, lower, upper, forward},
		{model.Up, upper, lower, back},
		{model.Right, leftN, rightN, forward},
		{model.Right, rightN, leftN, back},
		{model.Left, rightN, leftN, forward},
		{model.Left, leftN, rightN, back},
		{model.Down, leftN, rightN, lateral},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, edgeKind(tt.from, tt.to, tt.dir), "%v %s->%s", tt.dir, tt.from.ID, tt.to.ID)
	}
	assert.Equal(t, top, inVertex(model.Down))
	assert.Equal(t, bottom, inVertex(model.Up))
	assert.Equal(t, left, inVertex(model.Right))
	assert.Equal(t, right, inVertex(model.Left))
}

func TestCheck_RuleOrder(t *testing.T) {
	intoLeft := wire("a", "d", 100, 60, 100, 80, 40, 80, 40, 143, 60, 143)
	intoLeft.ID = "a->d#early"
	midEdge := wire("d", "b", 80, 131.5, 80, 100, 40, 100, 40, 240)
	midEdge.ID = "d->b#late"
	vs := check(fan(model.ShapeDiamond, intoLeft, midEdge))
	var ruleIds []string
	for _, v := range vs {
		if v.Rule == "C8.1" || v.Rule == "C8.2" {
			ruleIds = append(ruleIds, v.Rule)
		}
	}
	assert.True(t, len(ruleIds) >= 2, "expected at least 2 C8 violations, got %d", len(ruleIds))
	for i := 1; i < len(ruleIds); i++ {
		assert.LessOrEqual(t, ruleIds[i-1], ruleIds[i], "rule order violated: %s should not come after %s", ruleIds[i-1], ruleIds[i])
	}

	// A scene mixing C2.2, a C8 rule and C11 exercises an id ("C10", "C11")
	// that sorts before the C2.x family as a string, so a lexical order
	// check would pass by accident; sorted() must compare RuleIDs index.
	pg := fan(model.ShapeDiamond, intoLeft, midEdge)
	pg.Edges = append(pg.Edges, wire("a", "z", 100, 60, 100, 90)) // z is unknown: C2.2
	pg.Nodes[3].X = pg.Nodes[2].X                                 // c now overlaps b: C11
	vs2 := check(pg)
	rank := make(map[string]int, len(RuleIDs))
	for i, id := range RuleIDs {
		rank[id] = i
	}
	seen := map[string]bool{}
	for _, v := range vs2 {
		seen[v.Rule] = true
	}
	assert.True(t, seen["C2.2"], "expected a C2.2 violation, got %v", vs2)
	assert.True(t, seen["C8.1"] || seen["C8.2"], "expected a C8 violation, got %v", vs2)
	assert.True(t, seen["C11"], "expected a C11 violation, got %v", vs2)
	for i := 1; i < len(vs2); i++ {
		assert.LessOrEqual(t, rank[vs2[i-1].Rule], rank[vs2[i].Rule],
			"rule order violated: %s should not come after %s", vs2[i-1].Rule, vs2[i].Rule)
	}
}

// TestC8_6_NoEndOnATextFacesCornerCell pins C8.6 on a text-profile scene
// under DOWN: a on columns 5..14 and rows 1..3 (x 40 to 120, y 16 to
// 64), b below it on the same columns, rows 8..10, and c beside a on
// columns 20..29. A wire end on a box's first or last column, its
// terminal segment vertical, or on its first or last row, its terminal
// segment horizontal, lies on a corner cell; a point on a cell boundary
// lies in the cell right of it or below it. The screen profile has no
// such clause.
func TestC8_6_NoEndOnATextFacesCornerCell(t *testing.T) {
	text := Options{Limits: TextLimits(model.Down), Direction: model.Down, Text: true}
	box := func(id string, x, y float64) model.PositionedNode {
		return model.PositionedNode{ID: id, Shape: model.ShapeRect, X: x, Y: y, Width: 80, Height: 48}
	}
	scene := func(e ...model.PositionedEdge) *model.PositionedGraph {
		return layout(320, 240, []model.PositionedNode{box("a", 80, 40), box("b", 80, 152), box("c", 200, 40)}, e...)
	}
	for _, tc := range []struct {
		name     string
		edge     model.PositionedEdge
		corner   bool
		subjects string
	}{
		{"down the middle, column 10", wire("a", "b", 84, 64, 84, 128), false, ""},
		{"on the last column, 14", wire("a", "b", 116, 64, 116, 128), true, "a->b#0"},
		{"on the first column, 5", wire("a", "b", 44, 64, 44, 128), true, "a->b#0"},
		{"on the boundary of columns 5 and 6, drawn in 6", wire("a", "b", 48, 64, 48, 128), false, ""},
		{"on the boundary of columns 13 and 14, drawn in 14", wire("a", "b", 112, 64, 112, 128), true, "a->b#0"},
		{"across from a's right side on its middle row", wire("a", "c", 120, 40, 160, 40), false, ""},
		{"across from a's right side on its first row", wire("a", "c", 120, 24, 160, 24), true, "a->c#0"},
		{"across from a's right side on its last row", wire("a", "c", 120, 56, 160, 56), true, "a->c#0"},
	} {
		vs := Check(scene(tc.edge), text)
		assert.Equal(t, tc.corner, has(vs, "C8.6", tc.edge.ID), "%s: %v", tc.name, vs)
		assert.False(t, has(check(scene(tc.edge)), "C8.6", tc.edge.ID), "%s: the screen profile has no C8.6", tc.name)
	}
	// both ends of a wire on the corner columns of both boxes: one finding
	// per end
	n := 0
	for _, v := range Check(scene(wire("a", "b", 116, 64, 116, 128)), text) {
		if v.Rule == "C8.6" {
			n++
		}
	}
	assert.Equal(t, 2, n, "the source end and the target end")
}

// TestC8_6_ExemptsMergedEndsAndCrowdedNodes pins C8.6's exemptions: the
// target ends of two edges alike in style, color, arrowhead and class
// relation at one point of their node merge there (S8, Merged ends), and
// a node marked Crowded, a face its cap kept from growing, may hold an
// end on a corner cell. Edges that differ in style, or that only start
// at one point, do not merge.
func TestC8_6_ExemptsMergedEndsAndCrowdedNodes(t *testing.T) {
	text := Options{Limits: TextLimits(model.Down), Direction: model.Down, Text: true}
	box := func(id string, x, y float64) model.PositionedNode {
		return model.PositionedNode{ID: id, Shape: model.ShapeRect, X: x, Y: y, Width: 80, Height: 48}
	}
	// p and q above b, both wires into b's last column, 14
	scene := func(es ...model.PositionedEdge) *model.PositionedGraph {
		return layout(400, 260, []model.PositionedNode{box("p", 80, 40), box("q", 240, 40), box("b", 80, 184)}, es...)
	}
	pb := wire("p", "b", 84, 64, 84, 120, 116, 120, 116, 160)
	qb := wire("q", "b", 244, 64, 244, 136, 116, 136, 116, 160)
	vs := Check(scene(pb, qb), text)
	assert.False(t, has(vs, "C8.6", pb.ID) || has(vs, "C8.6", qb.ID), "merged ends: %v", vs)
	dashed := qb
	dashed.Style = model.EdgeDashed
	vs = Check(scene(pb, dashed), text)
	assert.True(t, has(vs, "C8.6", pb.ID) && has(vs, "C8.6", dashed.ID), "ends that differ in style do not merge: %v", vs)
	crowded := scene(pb, dashed)
	crowded.Nodes[2].Crowded = true
	vs = Check(crowded, text)
	assert.False(t, has(vs, "C8.6", pb.ID) || has(vs, "C8.6", dashed.ID), "a crowded node: %v", vs)
	// two wires that start at one point of p's last column merge nothing
	pq := wire("p", "q", 116, 64, 116, 100, 180, 100, 180, 40, 200, 40)
	pb2 := wire("p", "b", 116, 64, 116, 160)
	vs = Check(scene(pq, pb2), text)
	assert.True(t, has(vs, "C8.6", pb2.ID), "sources at one point are no merged end: %v", vs)
}

// TestC9_1_ExemptsATextFacesMergedEnds pins C9.1's exemption for merged
// ends in the text profile: two alike wires into one point of b's top
// side share their last run, a shared-vertex bundle, and their jogs into
// it run along one lane, a rail. Wires that differ in color share a run
// C9.1 reports; so does the screen profile, where only a diamond's or a
// circle's vertex bundles wires.
func TestC9_1_ExemptsATextFacesMergedEnds(t *testing.T) {
	text := Options{Limits: TextLimits(model.Down), Direction: model.Down, Text: true}
	box := func(id string, x, y float64) model.PositionedNode {
		return model.PositionedNode{ID: id, Shape: model.ShapeRect, X: x, Y: y, Width: 80, Height: 48}
	}
	scene := func(es ...model.PositionedEdge) *model.PositionedGraph {
		return layout(400, 260, []model.PositionedNode{box("p", 80, 40), box("q", 240, 40), box("b", 160, 184)}, es...)
	}
	// both wires join on one lane at y 120 and run down column 164 into b
	pb := wire("p", "b", 84, 64, 84, 120, 164, 120, 164, 160)
	qb := wire("q", "b", 244, 64, 244, 120, 164, 120, 164, 160)
	vs := Check(scene(pb, qb), text)
	assert.False(t, has(vs, "C9.1", pb.ID), "merged: %v", vs)
	assert.False(t, has(vs, "C9.2", pb.ID), "merged: %v", vs)
	red := qb
	red.Color = "red"
	assert.True(t, has(Check(scene(pb, red), text), "C9.1", pb.ID), "wires that differ in color do not merge")
	assert.True(t, has(check(scene(pb, qb)), "C9.1", pb.ID), "the screen profile has no merged ends")
}
