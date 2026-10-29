package ports

import (
	"cmp"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/model"
)

// Vertex is a vertex a diamond's or circle's exit leaves from. The fourth,
// the top, is the in-vertex (C8).
type Vertex int

// The exit vertices.
const (
	Bottom Vertex = iota
	Left
	Right
)

// Exit is a forward edge leaving a diamond or a circle: Toward is the
// cross-axis position it heads for, the port its first hop ends on (S8,
// Diamond and circle exits).
type Exit struct {
	Edge   int
	Toward float64
}

// Toward is where the exit of edge e from its chain's head heads (S8,
// Diamond and circle exits), on the cross axis: the port its first hop
// ends on, its slot (ranks) on the next node's in-face or its anchor on a
// group's face (S9); the next vertex's center when that is a dummy or a
// pinned node. x gives every vertex's center; dir and text the faces'
// spans (Faces). Edge e's chain must have at least one hop.
func Toward(g *lgraph.Graph, ranks [][2]Rank, x []float64, e int, dir model.Direction, text bool) float64 {
	next := g.Chains[e][1]
	n := g.Vertices[next].Node
	if n < 0 || Pinned(g.Level.Nodes[n].Shape, text) {
		return x[next]
	}
	nd := g.Level.Nodes[n]
	in, _ := Faces(nd.Shape, nd.W, nd.H, dir, text)
	return x[next] + ranks[e][Tail].Offset(in)
}

// Merged reports whether a pinned node of shape s sends its forward
// exits, when it has two or more, all from its bottom vertex, a fan-out
// merged onto one trunk (S8, C8.5): a circle does; a diamond, whose exits
// are the branches of a decision, keeps them apart (Exits).
func Merged(s model.Shape) bool {
	return s == model.ShapeCircle
}

// Exits decides which vertex each exit of a diamond centered at cx, or
// the lone exit of a circle, leaves from (S8, C8.5); a circle's two or
// more merge on the bottom instead (Merged). A lone exit takes the
// bottom. Two or three
// exits each take their own vertex: three go left, bottom and right in
// order of heading; of two, a pair heading beyond band on opposite sides
// takes left and right, and otherwise the one heading farther from cx
// takes the vertex on its side and the other the bottom. Four or more
// share by heading: left or right beyond band, bottom within it. Headings
// tie by edge order. The result is parallel to exits.
func Exits(cx, band float64, exits []Exit) []Vertex {
	out := make([]Vertex, len(exits))
	switch {
	case len(exits) <= 1:
		return out
	case len(exits) >= 4:
		for i, e := range exits {
			out[i] = Heading(cx, band, e.Toward)
		}
		return out
	}
	order := make([]int, len(exits))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(exits[a].Toward, exits[b].Toward), cmp.Compare(exits[a].Edge, exits[b].Edge))
	})
	if len(exits) == 3 {
		out[order[0]], out[order[1]], out[order[2]] = Left, Bottom, Right
		return out
	}
	a, b := order[0], order[1]
	if Heading(cx, band, exits[a].Toward) == Left && Heading(cx, band, exits[b].Toward) == Right {
		out[a], out[b] = Left, Right
		return out
	}
	// The farther exit heads exactly at cx only when both do, and then
	// takes the right vertex: of two exits heading exactly at the center,
	// the first in edge order takes the right, the other the bottom.
	far := Farther(cx, exits)
	out[far], out[1-far] = Left, Bottom
	if exits[far].Toward >= cx {
		out[far] = Right
	}
	return out
}

// Farther is the index of the farther-heading of two exits of a node
// centered at cx (S8): the one heading farther from cx, and at equal
// distances the first in order of heading, ties by edge order.
func Farther(cx float64, exits []Exit) int {
	a, b := 0, 1
	if cmp.Or(cmp.Compare(exits[1].Toward, exits[0].Toward), cmp.Compare(exits[1].Edge, exits[0].Edge)) < 0 {
		a, b = 1, 0
	}
	if math.Abs(exits[b].Toward-cx) > math.Abs(exits[a].Toward-cx) {
		return b
	}
	return a
}

// Heading is the side an exit of a node centered at cx heads for when it
// heads for x: left or right beyond band, else the bottom.
func Heading(cx, band, x float64) Vertex {
	switch {
	case x < cx-band:
		return Left
	case x > cx+band:
		return Right
	}
	return Bottom
}

// Loop is where a self-loop of a diamond or circle runs (S8, Self-loops):
// the vertex it leaves, a side vertex or the out-vertex (Bottom), and the
// side vertex its column rises beside, Out outside that vertex.
type Loop struct {
	At, Rise Vertex
	Out      float64
}

// Loops places the self-loops of a diamond or circle, in edge order, one
// per entry of rooms, each loop's room for its label (zero for an
// unlabelled one, lgraph.Level.LoopRooms), given the side vertices
// other ends hold, left and right (S8, Self-loops). Each takes a side
// vertex, the right one unless an end or a loop before it holds it and
// the left one is free, and rises beside it reach out; one on a side
// vertex a loop before it leaves nests outside that loop, a step farther
// out (LoopStep), so that no two loops share a column. From the third
// loop on, unless ends hold both side vertices, a loop leaves the
// out-vertex instead, so that it shares no stub with a loop on a side
// vertex, and rises beside the first loop's side vertex, a step outside
// every loop column there; every loop after the third shares the
// out-vertex's stub with the third, as the exits there do, since no
// vertex is left free. A stub two loops share reads as one wire forking
// at its vertex: it is kept where ends hold both side vertices, where
// an out-vertex loop would cross an end's wire, for the second loop
// where an end holds the left one, and from the fourth loop on. A loop
// with another inside it, a column nearer its side vertex, has no room
// inside it for its label: the loop outside it rises its label's room
// out instead (LoopStep). One with none inside it takes no room: a label
// that fits inside it lies there, above the node beside its column, and
// a wider one falls back, as S10 lets it, on a stretch its route shares
// with another wire.
func Loops(held [2]bool, rooms []lgraph.LoopRoom, reach, inLaneGap float64) []Loop {
	both := held[0] && held[1]
	first := Right
	if held[1] && !held[0] {
		first = Left
	}
	h := held
	var columns [2]int               // per side vertex: the loop columns beside it so far
	next := [2]float64{reach, reach} // per side vertex: how far out the next loop column there rises
	out := make([]Loop, len(rooms))
	for j := range out {
		side := Right
		if h[1] && !h[0] {
			side = Left
		}
		h[index(side)] = true
		at := side
		if j >= 2 && !both {
			at, side = Bottom, first
		}
		k := index(side)
		out[j] = Loop{At: at, Rise: side, Out: next[k]}
		room := 0.0
		if columns[k] > 0 {
			room = rooms[j].Across
		}
		columns[k]++
		next[k] += LoopStep(inLaneGap, room)
	}
	return out
}

// index is a side vertex's index in a left/right pair: 0 for Left, 1 for
// Right.
func index(v Vertex) int {
	if v == Right {
		return 1
	}
	return 0
}

// LoopReach is how far outside its left and right side vertex the loops
// ls of a diamond or circle run (Loops): the farthest column on each side,
// 0 where none runs.
func LoopReach(ls []Loop) [2]float64 {
	var out [2]float64
	for _, l := range ls {
		out[index(l.Rise)] = max(out[index(l.Rise)], l.Out)
	}
	return out
}
