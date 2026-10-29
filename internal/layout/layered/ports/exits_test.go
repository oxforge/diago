package ports

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/model"
)

// TestMerged pins S8's merged fan-out: a circle's exits merge on its
// bottom vertex, a diamond's do not (C8.5 forbids it a shared vertex), and
// a shape with faces, never pinned, reports false too.
func TestMerged(t *testing.T) {
	assert.True(t, Merged(model.ShapeCircle))
	for _, s := range []model.Shape{model.ShapeDiamond, model.ShapeRect, model.ShapeRounded, model.ShapeHexagon} {
		assert.False(t, Merged(s), "%s", s)
	}
}

func TestExits(t *testing.T) {
	const cx, band = 100.0, 16.0
	tests := []struct {
		name    string
		towards []float64
		want    []Vertex
	}{
		{"a lone exit takes the bottom", []float64{20}, []Vertex{Bottom}},
		{"two flanking exits take the sides", []float64{50, 150}, []Vertex{Left, Right}},
		{"two to the left: the farther takes the left", []float64{20, 70}, []Vertex{Left, Bottom}},
		{"one under the node, one to the right", []float64{105, 160}, []Vertex{Bottom, Right}},
		{"two inside the band still part", []float64{90, 103}, []Vertex{Left, Bottom}},
		{"two at equal distances: the first by heading is the farther", []float64{108, 92}, []Vertex{Bottom, Left}},
		{"two heading at the center: the first edge takes the right", []float64{100, 100}, []Vertex{Right, Bottom}},
		{"three by heading", []float64{140, 60, 100}, []Vertex{Right, Left, Bottom}},
		{"three to the left still take all three", []float64{10, 40, 70}, []Vertex{Left, Bottom, Right}},
		{"three tie by edge order", []float64{100, 100, 100}, []Vertex{Left, Bottom, Right}},
		{"four share by heading", []float64{50, 80, 105, 160}, []Vertex{Left, Left, Bottom, Right}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exits := make([]Exit, len(tt.towards))
			for i, x := range tt.towards {
				exits[i] = Exit{Edge: i, Toward: x}
			}
			assert.Equal(t, tt.want, Exits(cx, band, exits))
		})
	}
}

func TestFarther(t *testing.T) {
	const cx = 100.0
	tests := []struct {
		name    string
		towards []float64
		want    int
	}{
		{"the one heading farther from the center", []float64{20, 70}, 0},
		{"on opposite sides too", []float64{50, 180}, 1},
		{"at equal distances, the first by heading", []float64{108, 92}, 1},
		{"both at the center, the first edge", []float64{100, 100}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exits := []Exit{{Edge: 0, Toward: tt.towards[0]}, {Edge: 1, Toward: tt.towards[1]}}
			assert.Equal(t, tt.want, Farther(cx, exits))
		})
	}
}

// TestLoops pins S8's self-loops on a diamond or a circle: each loop
// takes a side vertex, the right one unless an end or a loop before it
// holds it and the left one is free, its column Reach out, nesting
// InLaneGap outside a loop before it on the same vertex; from the third
// on, unless ends hold both side vertices, it leaves the out-vertex and
// rises beside the first loop's side vertex, outside every column there.
// LoopReach is the farthest column on each side.
func TestLoops(t *testing.T) {
	side := func(v Vertex, out float64) Loop { return Loop{At: v, Rise: v, Out: out} }
	bottom := func(v Vertex, out float64) Loop { return Loop{At: Bottom, Rise: v, Out: out} }
	tests := []struct {
		name  string
		held  [2]bool
		n     int
		want  []Loop
		reach [2]float64
	}{
		{"one loop, the right vertex", [2]bool{}, 1, []Loop{side(Right, 20)}, [2]float64{0, 20}},
		{"two, both side vertices", [2]bool{}, 2, []Loop{side(Right, 20), side(Left, 20)}, [2]float64{20, 20}},
		{"three, the third from the out-vertex", [2]bool{}, 3, []Loop{side(Right, 20), side(Left, 20), bottom(Right, 28)}, [2]float64{20, 28}},
		{"four, a lane farther out each", [2]bool{}, 4, []Loop{side(Right, 20), side(Left, 20), bottom(Right, 28), bottom(Right, 36)}, [2]float64{20, 36}},
		{"an end holds the right vertex", [2]bool{false, true}, 3, []Loop{side(Left, 20), side(Right, 20), bottom(Left, 28)}, [2]float64{28, 20}},
		{"an end holds the left vertex: the second nests", [2]bool{true, false}, 3, []Loop{side(Right, 20), side(Right, 28), bottom(Right, 36)}, [2]float64{0, 36}},
		{"ends hold both: every loop nests", [2]bool{true, true}, 3, []Loop{side(Right, 20), side(Right, 28), side(Right, 36)}, [2]float64{0, 36}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Loops(tt.held, make([]lgraph.LoopRoom, tt.n), 20, 8)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.reach, LoopReach(got), "the farthest column on each side")
		})
	}
	// a labelled loop with another inside it takes its label's room: the
	// loop outside it rises the room out instead of InLaneGap; the first
	// loop on a side has none inside it, room for its label inside it
	labelled := []struct {
		name  string
		held  [2]bool
		rooms []lgraph.LoopRoom
		want  []Loop
	}{
		{"ends hold both: the middle loop's room", [2]bool{true, true}, []lgraph.LoopRoom{{Across: 40}, {Across: 40}, {Across: 40}},
			[]Loop{side(Right, 20), side(Right, 28), side(Right, 68)}},
		{"three loops: the first one's label inside it", [2]bool{}, []lgraph.LoopRoom{{Across: 40}, {Across: 40}, {Across: 40}},
			[]Loop{side(Right, 20), side(Left, 20), bottom(Right, 28)}},
		{"four: the third one's room", [2]bool{}, []lgraph.LoopRoom{{Across: 40}, {Across: 40}, {Across: 40}, {}},
			[]Loop{side(Right, 20), side(Left, 20), bottom(Right, 28), bottom(Right, 68)}},
	}
	for _, tt := range labelled {
		assert.Equal(t, tt.want, Loops(tt.held, tt.rooms, 20, 8), tt.name)
	}
	assert.Empty(t, Loops([2]bool{}, nil, 20, 8))
	assert.Equal(t, [2]float64{}, LoopReach(nil), "no loop, no reach")
}
