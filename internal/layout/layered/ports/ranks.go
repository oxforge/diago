package ports

import (
	"cmp"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
)

// Head and Tail index an edge's two chain ends: the head is the upstream
// end, on its node's out-face; the tail the downstream end, on its node's
// in-face.
const (
	Head = 0
	Tail = 1
)

// Rank is a chain end's slot on its node's face: the At-th (from 0) of Of
// ends there. Of is 0 for an end without a slot: a self-loop's, or one the
// router attached at a side. An anchored end (S9) takes no slot: its
// port sits at Fixed from its group's center. Past marks a slot right of
// the end whose gap a label's room widens (S8, Label room). Shift is, in
// the text profile, how far right of its spread position a labelled fan's
// gaps move the port (S8, Shape ports): the growth of every gap left of it
// on its face, plus half of what its node grew by for them beyond that
// face's gaps, rounded down to a whole cell, so the face stays centered.
type Rank struct {
	At, Of   int
	Anchored bool
	Fixed    float64
	Past     bool
	Shift    float64
}

// Offset is the end's port position on span s, its anchor when anchored,
// or 0 without a slot; past a gap a label's room widens, the gap's growth
// (Span.Held) further right, and its Shift further right still.
func (r Rank) Offset(s Span) float64 {
	if r.Anchored {
		return r.Fixed
	}
	if r.Of == 0 {
		return 0
	}
	if r.Past {
		return s.At(r.At, r.Of) + s.Held + r.Shift
	}
	return s.At(r.At, r.Of) + r.Shift
}

// Reach is how far a side column sits outside its side (S8): reach, and in
// the text profile half a cell farther, on the middle of a cell, where
// ports and terminals run; a column on a cell's border would sit one Snap
// from them and draw in the next cell.
func Reach(reach float64, text bool) float64 {
	if text {
		return reach + 0.5
	}
	return reach
}

// LoopOut is how far outside its node's right face loop j (from 0, in edge
// order) of the self-loops on a node with faces runs (S8, Self-loops),
// rooms holding each loop's room for its label (lgraph.Level.LoopRooms),
// zero for an unlabelled one: the loops nest, the first
// outermost, the innermost Reach out and each the step of the one inside
// it farther (LoopStep), so that in the text profile every one runs on a
// cell's middle, as a side column does. Every caller passes the profile,
// to measure the leg the router draws; with stops and side columns on cell
// middles, only place's room (S7) turns on the half cell.
func LoopOut(reach, inLaneGap float64, j int, rooms []lgraph.LoopRoom, text bool) float64 {
	out := Reach(reach, text)
	for _, room := range rooms[j+1:] {
		out += LoopStep(inLaneGap, room.Across)
	}
	return out
}

// LoopStep is how far outside a self-loop's leg, or its column on a pinned
// node, the loop nested outside it runs (S8, Self-loops): inLaneGap, or
// room, the room its label takes across the flow where it has one, when
// that is more.
func LoopStep(inLaneGap, room float64) float64 {
	return max(inLaneGap, room)
}

// Ranks derives every chain end's slot from the ordering (S8). The ends on
// a node's out-face sort by the in-layer index of the next vertex along
// their chains, the ends on its in-face by the index of the previous
// vertex. A tie is a bundle of one-hop edges between the same two
// vertices: it goes by the far ends' anchors when those are anchored on a
// group's face (S9), the order the router lays the bundle in, so that the
// slots placement aligns on are the ones it routes; then by the side the
// router attached the far end at, the left before the rest and the right
// after them, where the wire runs, so that the bundle crosses nothing;
// then by edge order. side holds the side the router attached each end at
// (Bottom for none), nil for none: those ends take no slot, and the rest
// spread over the face without them. An anchored end (S9) takes its
// anchor and no slot.
func Ranks(g *lgraph.Graph, side [][2]Vertex) [][2]Rank {
	type end struct{ edge, key int }
	idx := g.Index()
	at := func(e, which int) Vertex {
		if side == nil {
			return Bottom
		}
		return side[e][which]
	}
	faces := make([][2][]end, len(g.Vertices))
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		head, tail := chain[0], chain[len(chain)-1]
		if at(e, Head) == Bottom {
			faces[head][Head] = append(faces[head][Head], end{e, idx[chain[1]]})
		}
		if at(e, Tail) == Bottom {
			faces[tail][Tail] = append(faces[tail][Tail], end{e, idx[chain[len(chain)-2]]})
		}
	}
	ranks := make([][2]Rank, len(g.Chains))
	for e := range g.Chains {
		for which := range 2 {
			if a := g.Level.End(e, which, g.Reversed); a.On {
				ranks[e][which] = Rank{Anchored: true, Fixed: a.At}
			}
		}
	}
	for v, face := range faces {
		for which, ends := range face {
			slices.SortStableFunc(ends, func(a, b end) int {
				byAnchor := 0
				if fa, fb := ranks[a.edge][1-which], ranks[b.edge][1-which]; fa.Anchored && fb.Anchored {
					byAnchor = cmp.Compare(fa.Fixed, fb.Fixed)
				}
				bySide := cmp.Compare(sideOrder(at(a.edge, 1-which)), sideOrder(at(b.edge, 1-which)))
				return cmp.Or(cmp.Compare(a.key, b.key), byAnchor, bySide, cmp.Compare(a.edge, b.edge))
			})
			ends = slices.DeleteFunc(ends, func(en end) bool { return ranks[en.edge][which].Anchored })
			gap := HeldGap(g, v, which, len(ends), func(k int) int { return ends[k].edge })
			shift := gapShift(g, v, which, len(ends), func(k int) int { return ends[k].edge })
			for k, en := range ends {
				ranks[en.edge][which] = Rank{At: k, Of: len(ends), Past: gap >= 0 && k > gap, Shift: shift[k]}
			}
		}
	}
	return ranks
}

// HeldGap is the slot (from 0) of the first of the n ends on face which
// of vertex v, in slot order (edge gives each slot's edge), that keeps
// room across the flow for a label and has a port right of it: the gap
// right of its port is the one a label's room widens (S8, Label room).
// -1 when there is none, or when v is a dummy, a group or a terminal.
func HeldGap(g *lgraph.Graph, v, which, n int, edge func(k int) int) int {
	nd := g.Vertices[v].Node
	if nd < 0 || g.Level.Nodes[nd].Group || g.Level.Nodes[nd].Terminal {
		return -1
	}
	for k := range n - 1 {
		if g.Level.HoldAt(edge(k), which, g.Reversed) > 0 {
			return k
		}
	}
	return -1
}

// gapShift is, per slot of the n ends on face which of vertex v (edge
// gives each slot's edge), its Rank.Shift: in the text profile, where its
// node grew for a labelled fan's gaps (lgraph.Node.Gaps, S8 Shape ports),
// the growth of the gaps right of every port left of it (lgraph.Edge.Gap),
// plus half of what the node grew by beyond the face's own gaps, rounded
// down to a whole cell. Zeros elsewhere.
func gapShift(g *lgraph.Graph, v, which, n int, edge func(k int) int) []float64 {
	shift := make([]float64, n)
	nd := g.Vertices[v].Node
	if nd < 0 || g.Level.Nodes[nd].Gaps == 0 {
		return shift
	}
	sum := 0.0
	for k := range n {
		shift[k] = sum
		sum += g.Level.Edges[edge(k)].Gap[which]
	}
	base := math.Floor((g.Level.Nodes[nd].Gaps - sum) / 2)
	for k := range shift {
		shift[k] += base
	}
	return shift
}

// sideOrder ranks a far end's side among the ends of a bundle (Ranks): an
// end attached at the left side before one on its face, one at the right
// side after.
func sideOrder(v Vertex) int {
	switch v {
	case Left:
		return -1
	case Right:
		return 1
	}
	return 0
}
