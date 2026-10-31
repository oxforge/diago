package labels

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/oxforge/diago/internal/model"
)

// TestThrough_ASegmentOnABoxSideStrikesNothing: a segment within float
// noise of a side of a label's box that it runs along lies on that side
// and runs through nothing (S10, C14.2), so that a box rebuilt from its
// center, whose left side lands a rounding step left of S10's, reads the
// same: x + w/2 - w/2 is x - 1.14e-13 here. Deeper inside, the segment
// counts its length inside the box.
func TestThrough_ASegmentOnABoxSideStrikesNothing(t *testing.T) {
	box := Rect{X: 996.238541667, Y: 100, W: 89.5390625, H: 16}
	vertical := func(x float64) Rect { return Rect{X: x, Y: 80, W: 0, H: 60} }
	horizontal := func(y float64) Rect { return Rect{X: 900, Y: y, W: 300, H: 0} }
	for _, tc := range []struct {
		name string
		seg  Rect
		want float64
	}{
		{"on the left side", vertical(box.X), 0},
		{"a rounding step inside the left side", vertical(box.X + 1e-13), 0},
		{"a rounding step outside the left side", vertical(box.X - 1e-13), 0},
		{"a rounding step inside the right side", vertical(math.Nextafter(box.X+box.W, 0)), 0},
		{"a rounding step inside the top side", horizontal(box.Y + 1e-13), 0},
		{"1e-3 inside the left side", vertical(box.X + 1e-3), box.H},
		{"1e-3 inside the right side", vertical(box.X + box.W - 1e-3), box.H},
		{"1e-3 inside the top side", horizontal(box.Y + 1e-3), box.W},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.InDelta(t, tc.want, through(box, tc.seg), 1e-9)
		})
	}
}

// TestBorder_AFrameSideKeepsTheStrictComparison: the box-side rule covers
// a segment of a wire only: a group frame's side a rounding step inside a
// label's box covers it (S10).
func TestBorder_AFrameSideKeepsTheStrictComparison(t *testing.T) {
	box := Rect{X: 996.238541667, Y: 100, W: 89.5390625, H: 16}
	p := &placer{sides: []Rect{{X: box.X + 1e-13, Y: 80, W: 0, H: 60}}}
	assert.InDelta(t, box.H, p.border(box), 1e-9)
	p.sides[0].X = box.X
	assert.Zero(t, p.border(box), "on the side")
}

// TestMisread_TextMeasuresTheDrawnCells pins S10's nearest wire in the
// text profile (Text cells), in every direction, on cases written in the
// output frame and turned into the engine's: a label's cells, each line's
// own, centered in its box with half the slack, rounded down, on its
// left, a blank line none, lie hypot(dc, 2·dr) from a wire's cells, dc
// and dr the blank columns and rows between them, a wire on a cell
// boundary drawn in the cell right of it or below it. misread is how
// much nearer than its own wire another edge's lies; a tie is none.
func TestMisread_TextMeasuresTheDrawnCells(t *testing.T) {
	type pt = model.Point
	down := func(x float64) []pt { return []pt{{X: x, Y: 0}, {X: x, Y: 20}} }   // a wire down the output frame
	across := func(y float64) []pt { return []pt{{X: 0, Y: y}, {X: 30, Y: y}} } // a wire across it
	stub := func(x float64) []pt { return []pt{{X: x, Y: 0}, {X: x, Y: 4.5}} }  // a wire down to row 4
	for _, tc := range []struct {
		name       string
		own, other []pt
		box        Rect // in the output frame
		lines      []float64
		want       float64
	}{
		{"a blank column from its own wire, a blank row from another", down(10), across(5.5), Rect{12, 7, 4, 1}, []float64{4}, 0},
		{"a row counts twice a column: a tie", down(10), across(5.5), Rect{13, 7, 4, 1}, []float64{4}, 0},
		{"nearer another wire", down(10), across(5.5), Rect{14, 7, 4, 1}, []float64{4}, 1},
		{"a wire on a row boundary is drawn below it", down(10), across(6), Rect{12, 7, 4, 1}, []float64{4}, 1},
		{"a wire on a column boundary is drawn right of it", down(10), down(17), Rect{12, 7, 4, 1}, []float64{4}, 0},
		{"a blank first line has no cells", down(10), across(5.5), Rect{12, 6, 4, 2}, []float64{0, 4}, 0},
		{"without lines, the box as one block", down(10), across(5.5), Rect{12, 6, 4, 2}, nil, 1},
		{"a shorter line is centered", across(8.5), stub(11.5), Rect{13, 5, 4, 2}, []float64{2, 4}, 0},
		{"a shorter line's box as one block", across(8.5), stub(11.5), Rect{13, 5, 4, 2}, nil, 1},
		{"half the slack, rounded down, on the left", across(8.5), stub(17.5), Rect{12, 5, 5, 2}, []float64{2, 5}, 0},
	} {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(tc.name+"_"+dir.String(), func(t *testing.T) {
				// engine maps a point of the output frame into the engine's,
				// which the frame turns to dir (S11)
				engine := func(q pt) pt {
					switch dir {
					case model.Up:
						return pt{X: q.X, Y: -q.Y}
					case model.Right:
						return pt{X: q.Y, Y: q.X}
					case model.Left:
						return pt{X: q.Y, Y: -q.X}
					}
					return q
				}
				route := func(r []pt) []pt {
					out := make([]pt, len(r))
					for i, q := range r {
						out[i] = engine(q)
					}
					return out
				}
				a, b := engine(pt{X: tc.box.X, Y: tc.box.Y}), engine(pt{X: tc.box.X + tc.box.W, Y: tc.box.Y + tc.box.H})
				box := Rect{min(a.X, b.X), min(a.Y, b.Y), math.Abs(b.X - a.X), math.Abs(b.Y - a.Y)}
				edges := []Edge{{ID: "own", Points: route(tc.own)}, {ID: "other", Points: route(tc.other)}}
				p := newPlacer(nil, nil, nil, edges, text(dir), scoring{})
				assert.InDelta(t, tc.want, p.misread(box, tc.lines, 0), 1e-9)
			})
		}
	}
}
