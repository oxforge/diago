package labels

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// mouths is the mouth spot of every labelled edge's ladder, in edge
// order: the spot labelSpots draws in the mouth's ring (S10).
func mouths(t *testing.T, nodes []Rect, pinned []bool, o Options, edges ...Edge) []Rect {
	t.Helper()
	if pinned == nil {
		pinned = make([]bool, len(nodes))
	}
	p := newPlacer(nodes, pinned, nil, edges, o, scoring{})
	var out []Rect
	for i, e := range edges {
		if e.Label.W <= 0 {
			continue
		}
		var got []Rect
		for s := range p.labelSpots(i, e) {
			if s.ring > mouthRing {
				break
			}
			if s.ring == mouthRing {
				got = append(got, s.Rect)
			}
		}
		require.Len(t, got, 1, "edge %s: one mouth", e.ID)
		out = append(out, got[0])
	}
	return out
}

// loop is a labelled self-loop of node 0 along pts, its label w by h.
func loop(id string, w, h float64, pts ...model.Point) Edge {
	return Edge{ID: id, Points: pts, Label: Size{W: w, H: h}, Source: 0, Loop: true}
}

// noTwoOverlap fails when two of the boxes share any area.
func noTwoOverlap(t *testing.T, boxes []Rect) {
	t.Helper()
	for i := range boxes {
		for j := i + 1; j < len(boxes); j++ {
			assert.Zero(t, area(boxes[i], boxes[j]), "mouths %d and %d overlap: %v %v", i, j, boxes[i], boxes[j])
		}
	}
}

// TestLabelSpots_EachNestedLoopHasAMouthOfItsOwn pins S10's mouth: each
// nested loop's mouth lies between the node and its own leg, past the leg
// of the loop nested inside it, at its own ends' mid-height, and no two
// mouths overlap. The innermost loop's mouth, between the node's side and
// its leg, is a lone loop's: the control, as it is today.
func TestLabelSpots_EachNestedLoopHasAMouthOfItsOwn(t *testing.T) {
	t.Run("three on a face", func(t *testing.T) {
		// a, 88 tall, holds three loops on its right face (S8): loop j
		// leaves 22 + 8j down, runs out to its leg, 20 + (2 - j) 8 outside
		// the face, and returns 66 - 8j down, so every pair of ends has
		// its mid-height at 44
		nodes := []Rect{{0, 0, 100, 88}}
		got := mouths(t, nodes, nil, screen,
			loop("a->a#0", 6, 10, model.Point{X: 100, Y: 22}, model.Point{X: 136, Y: 22}, model.Point{X: 136, Y: 66}, model.Point{X: 100, Y: 66}),
			loop("a->a#1", 6, 10, model.Point{X: 100, Y: 30}, model.Point{X: 128, Y: 30}, model.Point{X: 128, Y: 58}, model.Point{X: 100, Y: 58}),
			loop("a->a#2", 6, 10, model.Point{X: 100, Y: 38}, model.Point{X: 120, Y: 38}, model.Point{X: 120, Y: 50}, model.Point{X: 100, Y: 50}))
		assert.Equal(t, []Rect{
			{(128+136)/2 - 3, 44 - 5, 6, 10}, // between the middle loop's leg and its own
			{(120+128)/2 - 3, 44 - 5, 6, 10}, // between the inner loop's leg and its own
			{(100+120)/2 - 3, 44 - 5, 6, 10}, // the control: between the face and its leg
		}, got)
		noTwoOverlap(t, got)
	})
	t.Run("text, two on a face", func(t *testing.T) {
		// in cells: the legs run on a column's middle, 3.5 and 5.5 cells
		// outside the face (S8)
		nodes := []Rect{{0, 0, 10, 8}}
		got := mouths(t, nodes, nil, text(model.Down),
			loop("a->a#0", 2, 1, model.Point{X: 10, Y: 2}, model.Point{X: 15.5, Y: 2}, model.Point{X: 15.5, Y: 6}, model.Point{X: 10, Y: 6}),
			loop("a->a#1", 2, 1, model.Point{X: 10, Y: 3}, model.Point{X: 13.5, Y: 3}, model.Point{X: 13.5, Y: 5}, model.Point{X: 10, Y: 5}))
		assert.Equal(t, []Rect{
			{(13.5+15.5)/2 - 1, 4 - 0.5, 2, 1},
			{(10+13.5)/2 - 1, 4 - 0.5, 2, 1}, // the control
		}, got)
		noTwoOverlap(t, got)
	})
	t.Run("under RIGHT, two on a face", func(t *testing.T) {
		// the engine's frame, where a label's extents swap under RIGHT and
		// LEFT: a one-line label 16 tall and 26 or 34 wide is 16 across
		// the flow and 26 or 34 along it. a, 80 long, holds two loops on
		// its right face (S8): the inner leaves 28 down and returns 52
		// down, its leg Reach (20) outside the face, and the outer, 20 and
		// 60 down, runs the inner label's room (16 plus a gap of 6 on each
		// side) outside it
		nodes := []Rect{{0, 0, 40, 80}}
		o := screen
		o.Dir = model.Right
		got := mouths(t, nodes, nil, o,
			loop("a->a#0", 16, 34, model.Point{X: 40, Y: 20}, model.Point{X: 88, Y: 20}, model.Point{X: 88, Y: 60}, model.Point{X: 40, Y: 60}),
			loop("a->a#1", 16, 26, model.Point{X: 40, Y: 28}, model.Point{X: 60, Y: 28}, model.Point{X: 60, Y: 52}, model.Point{X: 40, Y: 52}))
		assert.Equal(t, []Rect{
			{(60+88)/2 - 8, 40 - 17, 16, 34}, // between the inner loop's leg and its own
			{(40+60)/2 - 8, 40 - 13, 16, 26}, // the control: between the face and its leg
		}, got)
		noTwoOverlap(t, got)
	})
	t.Run("pinned, two on the right vertex and a third from the out-vertex", func(t *testing.T) {
		// a diamond whose left vertex an end holds (S8): the first loop
		// rises 20 outside the right vertex, the second nests 8 outside it,
		// both entering the top vertex, and the third leaves the bottom
		// vertex and rises 8 outside both, so its ends' mid-height is the
		// node's, theirs halfway up its top half
		nodes := []Rect{{0, 0, 80, 60}}
		got := mouths(t, nodes, []bool{true}, screen,
			loop("a->a#0", 6, 10, model.Point{X: 80, Y: 30}, model.Point{X: 100, Y: 30}, model.Point{X: 100, Y: -24}, model.Point{X: 40, Y: -24}, model.Point{X: 40, Y: 0}),
			loop("a->a#1", 6, 10, model.Point{X: 80, Y: 30}, model.Point{X: 108, Y: 30}, model.Point{X: 108, Y: -32}, model.Point{X: 40, Y: -32}, model.Point{X: 40, Y: 0}),
			loop("a->a#2", 6, 10, model.Point{X: 40, Y: 60}, model.Point{X: 40, Y: 84}, model.Point{X: 116, Y: 84}, model.Point{X: 116, Y: -40}, model.Point{X: 40, Y: -40}, model.Point{X: 40, Y: 0}))
		assert.Equal(t, []Rect{
			{(80+100)/2 - 3, 15 - 5, 6, 10}, // the control: between the vertex and its column
			{(100+108)/2 - 3, 15 - 5, 6, 10},
			{(108+116)/2 - 3, 30 - 5, 6, 10},
		}, got)
		noTwoOverlap(t, got)
	})
}

// TestLabelSpots_APinnedLoopsMouthLiesOnItsOwnSide pins S10's mouth on a
// diamond or a circle: a loop on the left vertex has its mouth between
// that vertex and its column, outside the node's box, at its ends'
// mid-height, halfway up the node's top half; so do the loops nested
// outside it there and one from the out-vertex rising beside them. The
// control: a loop on the right vertex, whose mouth lies between that
// vertex and its column, as it does today.
func TestLabelSpots_APinnedLoopsMouthLiesOnItsOwnSide(t *testing.T) {
	outside := func(t *testing.T, box Rect, got []Rect) {
		t.Helper()
		for _, r := range got {
			assert.Zero(t, area(r, box), "a mouth inside the node's box: %v", r)
		}
	}
	diamond := []Rect{{0, 0, 80, 60}}
	t.Run("a diamond's loop on its left vertex", func(t *testing.T) {
		got := mouths(t, diamond, []bool{true}, screen,
			loop("a->a#0", 6, 10, model.Point{X: 0, Y: 30}, model.Point{X: -20, Y: 30}, model.Point{X: -20, Y: -24}, model.Point{X: 40, Y: -24}, model.Point{X: 40, Y: 0}))
		assert.Equal(t, []Rect{{-10 - 3, 15 - 5, 6, 10}}, got)
		outside(t, diamond[0], got)
	})
	t.Run("a circle's loop on its left vertex", func(t *testing.T) {
		circle := []Rect{{0, 0, 60, 60}}
		got := mouths(t, circle, []bool{true}, screen,
			loop("a->a#0", 6, 10, model.Point{X: 0, Y: 30}, model.Point{X: -20, Y: 30}, model.Point{X: -20, Y: -24}, model.Point{X: 30, Y: -24}, model.Point{X: 30, Y: 0}))
		assert.Equal(t, []Rect{{-10 - 3, 15 - 5, 6, 10}}, got)
		outside(t, circle[0], got)
	})
	t.Run("an end holds the right vertex, a third from the out-vertex beside the left one", func(t *testing.T) {
		// as ports.Loops places them where an end holds the right vertex
		// (S8): the first loop rises 20 outside the left vertex, the second
		// 20 outside the right one, on the end's rail, and the third leaves
		// the bottom vertex and rises 28 outside the left one, past the
		// first, whose leg bounds its mouth
		got := mouths(t, diamond, []bool{true}, screen,
			loop("a->a#0", 6, 10, model.Point{X: 0, Y: 30}, model.Point{X: -20, Y: 30}, model.Point{X: -20, Y: -24}, model.Point{X: 40, Y: -24}, model.Point{X: 40, Y: 0}),
			loop("a->a#1", 6, 10, model.Point{X: 80, Y: 30}, model.Point{X: 100, Y: 30}, model.Point{X: 100, Y: -32}, model.Point{X: 40, Y: -32}, model.Point{X: 40, Y: 0}),
			loop("a->a#2", 6, 10, model.Point{X: 40, Y: 60}, model.Point{X: 40, Y: 84}, model.Point{X: -28, Y: 84}, model.Point{X: -28, Y: -40}, model.Point{X: 40, Y: -40}, model.Point{X: 40, Y: 0}))
		assert.Equal(t, []Rect{
			{-10 - 3, 15 - 5, 6, 10},
			{90 - 3, 15 - 5, 6, 10},
			{-24 - 3, 30 - 5, 6, 10},
		}, got)
		outside(t, diamond[0], got)
		noTwoOverlap(t, got)
	})
	t.Run("the control: a loop on the right vertex", func(t *testing.T) {
		got := mouths(t, diamond, []bool{true}, screen,
			loop("a->a#0", 6, 10, model.Point{X: 80, Y: 30}, model.Point{X: 100, Y: 30}, model.Point{X: 100, Y: -24}, model.Point{X: 40, Y: -24}, model.Point{X: 40, Y: 0}))
		assert.Equal(t, []Rect{{90 - 3, 15 - 5, 6, 10}}, got)
		outside(t, diamond[0], got)
	})
}

// TestLabelSpots_AMouthWiderThanItsStretchIsNeverClear pins S10's mouth
// where its label is wider than the stretch across it holds: the mouth
// crosses a leg, and an outer loop's lies in the box its route spans
// around the loop nested inside it, which its label keeps out of, so
// neither spot is clear and it counts only toward the least overlap. The
// control: a narrow label in a lone loop's mouth, which is clear.
func TestLabelSpots_AMouthWiderThanItsStretchIsNeverClear(t *testing.T) {
	// cost is each labelled edge's mouth spot, in edge order, the overlap
	// each has there before any label is placed, and the placer
	cost := func(t *testing.T, nodes []Rect, edges ...Edge) ([]Rect, []float64, *placer) {
		t.Helper()
		got := mouths(t, nodes, nil, screen, edges...)
		p := newPlacer(nodes, make([]bool, len(nodes)), nil, edges, screen, scoring{})
		var costs []float64
		k := 0
		for i, e := range edges {
			if e.Label.W <= 0 {
				continue
			}
			c, _ := p.spotCost(spot{Rect: got[k], ring: mouthRing}, i, []int{i}, func(e Edge) Size { return e.Label }, math.Inf(1), true)
			costs = append(costs, c)
			k++
		}
		return got, costs, p
	}
	// a, 88 tall, with one loop out 22 and back 66 down, its leg Reach
	// (20) outside the face
	nodes := []Rect{{0, 0, 100, 88}}
	lone := func(w float64) Edge {
		return loop("a->a#0", w, 10, model.Point{X: 100, Y: 22}, model.Point{X: 120, Y: 22}, model.Point{X: 120, Y: 66}, model.Point{X: 100, Y: 66})
	}
	t.Run("the control: a label narrower than the loop's inside", func(t *testing.T) {
		got, costs, _ := cost(t, nodes, lone(6))
		assert.Equal(t, []Rect{{110 - 3, 44 - 5, 6, 10}}, got)
		assert.Equal(t, []float64{0}, costs, "the mouth is clear")
	})
	t.Run("a label wider than the loop's inside crosses its leg", func(t *testing.T) {
		got, costs, _ := cost(t, nodes, lone(24))
		require.Equal(t, []Rect{{110 - 12, 44 - 5, 24, 10}}, got)
		assert.Less(t, got[0].X, 120.0, "the mouth reaches past the leg: %v", got[0])
		assert.Greater(t, got[0].X+got[0].W, 120.0, "the mouth reaches past the leg: %v", got[0])
		assert.Positive(t, costs[0], "the mouth is never clear")
	})
	t.Run("an outer loop's mouth lies around the loop nested inside it", func(t *testing.T) {
		// the outer loop runs InLaneGap (8) outside the inner one, whose
		// legs leave a stretch 8 across for the outer label, 12 wide
		got, costs, p := cost(t, nodes,
			loop("a->a#0", 12, 10, model.Point{X: 100, Y: 22}, model.Point{X: 128, Y: 22}, model.Point{X: 128, Y: 66}, model.Point{X: 100, Y: 66}),
			loop("a->a#1", 6, 10, model.Point{X: 100, Y: 30}, model.Point{X: 120, Y: 30}, model.Point{X: 120, Y: 58}, model.Point{X: 100, Y: 58}))
		require.Equal(t, []Rect{{124 - 6, 44 - 5, 12, 10}, {110 - 3, 44 - 5, 6, 10}}, got)
		assert.Less(t, got[0].X, 120.0, "the outer mouth reaches past the inner loop's leg: %v", got[0])
		assert.Positive(t, area(got[0], p.hollow[0]), "the outer mouth lies in the box the outer loop spans around the inner one")
		assert.Positive(t, costs[0], "the outer mouth is never clear")
	})
}
