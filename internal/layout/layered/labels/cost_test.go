package labels

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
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
