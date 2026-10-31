// Package ports holds the port geometry that place (S7), route (S8) and
// the flat edges' router (S9) share: which shapes pin their ports to
// vertices, how far each face reaches, the order of the ends on a face,
// and the vertex each exit of a diamond or circle leaves from. Everything
// is in the engine's top-to-bottom frame: a node's in-face is its upstream
// side, its out-face its downstream side, and offsets run along the cross
// axis from its center, along the flow axis on the side faces.
package ports

import (
	"math"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/model"
)

// Shape ratios of the drawn outlines (C2.2).
const (
	Slant    = 0.3  // a parallelogram's slant, as a fraction of its height
	CapRatio = 0.18 // a cylinder's cap, as a fraction of its height
)

// cell is one text-profile cell along a face, in the engine's units: the
// text profile lays out in cells (S14).
const cell = 1.0

// Pinned reports whether a node of shape s connects only at its four
// vertices (C8): diamonds and circles, except in the text profile, where
// every shape is a box.
func Pinned(s model.Shape, text bool) bool {
	return !text && (s == model.ShapeDiamond || s == model.ShapeCircle)
}

// Span is the stretch of a face that ports may use, as offsets from the
// node's center. Cells marks a text-profile face, whose ports sit a whole
// number of cells apart.
type Span struct {
	Lo, Hi float64
	Cells  bool
	Pad    [2]float64 // room at the low and the high end that the ports do not spread over (S8, Room): a text face grown for a corner end keeps its ports where they were
	Held   float64    // room the ports do not spread over, the gap right of one end's port that a label's room widens (S8, Label room): the ports past that end move right by it (Rank.Past)
	Gaps   float64    // in the text profile, room the ports do not spread over either, what the node grew by for a labelled fan's gaps (lgraph.Node.Gaps, S8 Shape ports): Rank.Shift hands it out
}

// At is the position of port k (from 0) of n spread evenly over the span:
// the span splits into n + 1 equal parts. On a text-profile face the parts
// round down to whole cells, at least one, the ports center on the span's
// middle, and each moves to the center of the cell it falls in, so ports
// sit on distinct cells. A port on the line between two cells takes the
// one farther from the middle, so the ports stay symmetric about it, and
// one on the middle itself the cell after it. A span that holds a gap for
// a label's room (Held) spreads its ports over itself less that gap (S8,
// Label room), Rank.Offset moving those past it, and one that holds a
// labelled fan's gaps (Gaps) over itself less them (S8, Shape ports),
// Rank.Shift handing them out: At alone, as the router's aim at a lone
// port's cell reads it (Side attachments), is the spread before the
// gaps are handed out. The zero Span puts every port on the center.
func (s Span) At(k, n int) float64 {
	if s.Held != 0 || s.Gaps != 0 {
		return Span{Lo: s.Lo, Hi: s.Hi - s.Held - s.Gaps, Cells: s.Cells, Pad: s.Pad}.At(k, n)
	}
	if s.Pad != [2]float64{} {
		return Span{Lo: s.Lo + s.Pad[0], Hi: s.Hi - s.Pad[1], Cells: s.Cells}.At(k, n)
	}
	if !s.Cells {
		return s.Lo + (s.Hi-s.Lo)*float64(k+1)/float64(n+1)
	}
	step := max(cell, math.Floor((s.Hi-s.Lo)/float64(n+1)))
	mid := (s.Hi - s.Lo) / 2
	at := mid + (float64(k)-float64(n-1)/2)*step
	if at < mid && at == math.Floor(at) {
		return s.Lo + at - cell/2
	}
	return s.Lo + math.Floor(at/cell)*cell + cell/2
}

// Inner returns the middle nine tenths of span s, as offsets from the
// node's center: where on its face a port may give way or snap to (S8,
// Ports and Stops), clear of the span's ends, past which a stub would
// leave a cylinder's cap or an angled side (C7). A pinned node's zero
// span is its center.
func (s Span) Inner() (lo, hi float64) {
	m := (s.Hi - s.Lo) / 20 // a twentieth at each end
	return s.Lo + m, s.Hi - m
}

// Inside returns the stretch of span s where a port may slide to (S8,
// Stops) or a flat edge may end (S9, Flat edges, Positions), as offsets
// from the node's center: Inner, and on a text-profile face only the
// cells inside its two corner cells, where a wire end meets the box's
// side rather than its corner.
func (s Span) Inside() (lo, hi float64) {
	lo, hi = s.Inner()
	if s.Cells {
		lo, hi = max(lo, s.Lo+cell), min(hi, s.Hi-cell)
	}
	return lo, hi
}

// Faces returns the usable spans of the in-face and the out-face of a
// node of shape s with frame extents w (cross axis) and h (flow axis),
// laid out in direction dir (S8, Shape ports). Pinned shapes have zero
// spans. Otherwise a span is the whole side, except where the drawn
// outline's side does not run across the flow: a hexagon's flat faces
// (the middle half) under DOWN and UP; a parallelogram's top and bottom
// edges under DOWN and UP, where both faces take the stretch the two edges
// share (the width less the slant at each end), so that a port on the top
// and one on the bottom line up across the node; and a cylinder's side lines between its caps under RIGHT and LEFT, where
// w is its drawn height. In the text profile every span is the whole side,
// in cells.
func Faces(s model.Shape, w, h float64, dir model.Direction, text bool) (in, out Span) {
	if Pinned(s, text) {
		return Span{}, Span{}
	}
	full := Span{Lo: -w / 2, Hi: w / 2}
	if text {
		full.Cells = true
		return full, full
	}
	vertical := dir == model.Down || dir == model.Up
	switch s {
	case model.ShapeHexagon:
		if vertical {
			flat := Span{Lo: -w / 4, Hi: w / 4}
			return flat, flat
		}
	case model.ShapeParallelogram:
		if vertical {
			shared := Span{Lo: -w/2 + Slant*h, Hi: w/2 - Slant*h}
			return shared, shared
		}
	case model.ShapeCylinder:
		if !vertical {
			side := Span{Lo: -w/2 + CapRatio*w, Hi: w/2 - CapRatio*w}
			return side, side
		}
	}
	return full, full
}

// CornerRoom is the cells a text-profile node grows by at a corner of its
// faces where a wire end lands on its corner cell (S8, Room): one under
// RIGHT and LEFT, two under DOWN and UP, where widths stay even (S1).
func CornerRoom(dir model.Direction) float64 {
	if dir == model.Right || dir == model.Left {
		return 1
	}
	return 2
}

// FacesOf is Faces for level node nd, whose in- and out-face keep the
// room it grew by (lgraph.Node.Room) out of their ports' spread (Span.Pad),
// each the gap it grew by for a label's room (lgraph.Node.Held,
// Span.Held) and, in the text profile, what it grew by for a labelled
// fan's gaps (lgraph.Node.Gaps, Span.Gaps), which Rank.Shift hands out.
func FacesOf(nd lgraph.Node, dir model.Direction, text bool) (in, out Span) {
	in, out = Faces(nd.Shape, nd.W, nd.H, dir, text)
	in.Pad, out.Pad = nd.Room, nd.Room
	in.Held, out.Held = nd.Held[Tail], nd.Held[Head]
	in.Gaps, out.Gaps = nd.Gaps, nd.Gaps
	return in, out
}

// Sides returns the usable spans of the left and the right face of a node
// of shape s with frame extents w (cross axis) and h (flow axis), laid out
// in direction dir, as offsets along the flow axis from its center: where
// the drawn outline's side is that face's side (C7), so that a run leaving
// it across the flow is perpendicular to the drawn shape (S8, Self-loops;
// S9, Flat edges). Pinned shapes have zero spans: their side vertices.
// Otherwise a span is the whole side, except a cylinder's side lines
// between its caps under DOWN and UP, and, under RIGHT and LEFT, where the
// side faces become the drawn top and bottom, a hexagon's flat faces (the
// middle half) and the stretch a parallelogram's top and bottom edges
// share, the drawn width less the slant (0.3 times the drawn height, w) at
// each end. In the text profile every span is the whole side, in cells.
func Sides(s model.Shape, w, h float64, dir model.Direction, text bool) (left, right Span) {
	if Pinned(s, text) {
		return Span{}, Span{}
	}
	full := Span{Lo: -h / 2, Hi: h / 2}
	if text {
		full.Cells = true
		return full, full
	}
	vertical := dir == model.Down || dir == model.Up
	switch s {
	case model.ShapeCylinder:
		if vertical {
			side := Span{Lo: -h/2 + CapRatio*h, Hi: h/2 - CapRatio*h}
			return side, side
		}
	case model.ShapeHexagon:
		if !vertical {
			flat := Span{Lo: -h / 4, Hi: h / 4}
			return flat, flat
		}
	case model.ShapeParallelogram:
		if !vertical {
			// The side faces are the drawn top and bottom; both take the
			// stretch the two edges share, so the spans are symmetric
			// whichever way LEFT or RIGHT runs the flow axis.
			shared := Span{Lo: -h/2 + Slant*w, Hi: h/2 - Slant*w}
			return shared, shared
		}
	}
	return full, full
}

// Room is how wide across the flow a node of shape s, h long on the flow
// axis and laid out on screen in direction dir, must be for the usable
// span of each of its faces to reach span (S8, Shape ports): Faces turned
// round. A pinned shape has no faces and needs no room.
func Room(s model.Shape, span, h float64, dir model.Direction) float64 {
	if Pinned(s, false) {
		return 0
	}
	vertical := dir == model.Down || dir == model.Up
	switch s {
	case model.ShapeHexagon:
		if vertical {
			return 2 * span
		}
	case model.ShapeParallelogram:
		if vertical {
			return span + 2*Slant*h
		}
	case model.ShapeCylinder:
		if !vertical {
			return span / (1 - 2*CapRatio)
		}
	}
	return span
}
