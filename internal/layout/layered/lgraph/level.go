// Package lgraph holds the layered engine's graph types (S0): a Level, one
// scope's nodes and edges in declaration order, and the layered Graph built
// from it (S5).
package lgraph

import "github.com/oxforge/diago/internal/model"

// Node is one node of a level. W and H are its extents in the engine's
// top-to-bottom frame: W on the cross axis, H on the flow axis.
type Node struct {
	ID       string
	Shape    model.Shape
	Record   bool // a class record box (S1)
	Group    bool // a laid-out child group, entering its parent level as a box (S9)
	Terminal bool // where an edge that crosses the level's container meets its border (S9)
	W, H     float64
	Room     [2]float64 // in the text profile, the cells W grew by at its low and high end for a corner end (S8, Room), which its ports do not spread over
	Held     [2]float64 // per face, its out-face (ports.Head) and its in-face (ports.Tail): what its usable span grew by for a label's room, the gap right of one end's port (S8, Label room), which its ports do not spread over
	Gaps     float64    // in the text profile, the cells W grew by for the gaps a labelled fan keeps between its ports (S8, Shape ports), which its ports do not spread over
}

// Edge is one edge of a level. From and To index Level.Nodes.
type Edge struct {
	ID        string
	From, To  int
	Anchor    [2]Anchor  // at the From end and the To end
	Room      LoopRoom   // a labelled self-loop's room for its label (S8, Self-loops); zero for every other edge
	Hold      LabelRoom  // the room kept for a label S10 found none for beside its straight wire (S8, Label room), or in the text profile Along for a labelled fan's label (S8, Shape ports); zero for every other edge
	TextLabel [2]float64 // in the text profile, its label's extents in the engine's frame, across the flow and along it, which a labelled fan keeps room for (S8, Shape ports); zero for an unlabelled edge, a self-loop and on screen
	Gap       [2]float64 // in the text profile, the cells the gap right of its port grows by on the face of its upstream (ports.Head) and downstream (ports.Tail) chain end, for a labelled fan (S8, Shape ports)
}

// LabelRoom is the room S8 keeps for an edge's label, or a cardinality,
// that S10 found no clear spot for beside its straight wire between two
// nodes (S8, Label room), or in the text profile for a labelled fan's
// label (S8, Shape ports, Along alone): Along, the least height of the
// channel its hop crosses; Across, at its From end and at its To end, the
// least gap between the end's port and the next port right of it on its
// face.
type LabelRoom struct {
	Along  float64
	Across [2]float64
}

// LoopRoom is the room S8 keeps for a self-loop's label beside its leg, or
// beside its column on a pinned node, between it and the loop nested
// outside it (S8, Self-loops): Across, how far outside the leg or column
// that loop's leg or column runs, and Leg, the least length of the leg on
// a node with faces, so that the outer loop's stubs keep their distance
// from the label too.
type LoopRoom struct{ Across, Leg float64 }

// Anchor fixes an edge end's port on a group's face (S9): At is the
// cross-axis offset from the group's center of the terminal that carries
// the edge on inside the group. In the text profile Slide is the least and
// the greatest shift from At, a whole number of cells, that the port may
// take along with the wire inside the group (S8, Stops): zero for none.
type Anchor struct {
	On    bool
	At    float64
	Slide [2]float64
}

// Level is one scope's nodes and edges, each in declaration order: the
// whole graph when it has no groups, else the root or a group's direct
// children and their terminals (S9).
type Level struct {
	Nodes []Node
	Edges []Edge
	// Follow gives, per node, the node of the level it follows: for a node
	// whose only edges are flat, the flat partner whose layer it takes and
	// beside which it is ordered (S3, S6), -1 for none; nil for none.
	Follow []int
	// Apart lists the pairs of nodes, sibling groups a labelled flat edge
	// joins, that keep room between them for its label (S9, Flat edges);
	// nil for none.
	Apart []Apart
	// FlatEnds lists, in edge order, the flat edges at the nodes others
	// follow (Follow), by which S6 chooses each follower's side (S6, Flat
	// partners); nil for none.
	FlatEnds []FlatEnd
}

// FlatEnd is a flat edge at a node of the level that another node follows
// (S6, Flat partners): At, that node; Other, the node of the level that
// stands for its other end (the end itself, or the group holding it), -1
// when that end lies outside the level; and Side, the side of At that end
// lies on in the whole-graph seed (S9), -1 left, 1 right, 0 on neither or
// without that seed.
type FlatEnd struct {
	At, Other int
	Side      int
}

// Apart is the room two nodes of a level keep between them for the label
// of a flat edge that joins them (S9, Flat edges): Across, the least clear
// space between their boxes when they lie next to each other in one layer
// (S7), and Along, the least height of the channel between their layers
// when they lie in adjacent layers (S8).
type Apart struct {
	A, B          int
	Across, Along float64
}

// ApartAcross returns the room across the flow nodes a and b keep between
// them (Apart), the largest of their pairs', in either order; 0 for none.
func (lv *Level) ApartAcross(a, b int) float64 {
	room := 0.0
	for _, p := range lv.Apart {
		if (p.A == a && p.B == b) || (p.A == b && p.B == a) {
			room = max(room, p.Across)
		}
	}
	return room
}

// Follows returns the node that node v follows (Follow), or -1 for none.
func (lv *Level) Follows(v int) int {
	if lv.Follow == nil {
		return -1
	}
	return lv.Follow[v]
}

// SelfLoop reports whether edge e joins a node to itself.
func (lv *Level) SelfLoop(e int) bool {
	return lv.Edges[e].From == lv.Edges[e].To
}

// LoopRooms lists each node's self-loops by their rooms for their labels,
// per node in node order and each node's in edge order: one entry per
// loop, zero for an unlabelled one.
func (lv *Level) LoopRooms() [][]LoopRoom {
	out := make([][]LoopRoom, len(lv.Nodes))
	for e, ed := range lv.Edges {
		if lv.SelfLoop(e) {
			out[ed.From] = append(out[ed.From], ed.Room)
		}
	}
	return out
}

// End returns edge e's anchor at chain end which (ports.Head = 0 for the
// upstream end, ports.Tail = 1 for the downstream one), given the
// reversals (S2).
func (lv *Level) End(e, which int, reversed []bool) Anchor {
	upstream := 0
	if reversed != nil && reversed[e] {
		upstream = 1
	}
	if which == 0 {
		return lv.Edges[e].Anchor[upstream]
	}
	return lv.Edges[e].Anchor[1-upstream]
}

// HoldAt returns the room across the flow edge e keeps at chain end which
// (ports.Head = 0 for the upstream end, ports.Tail = 1 for the downstream
// one), given the reversals (S2): its LabelRoom.Across at that end (S8,
// Label room).
func (lv *Level) HoldAt(e, which int, reversed []bool) float64 {
	upstream := 0
	if reversed != nil && reversed[e] {
		upstream = 1
	}
	if which == 0 {
		return lv.Edges[e].Hold.Across[upstream]
	}
	return lv.Edges[e].Hold.Across[1-upstream]
}

// Oriented returns edge e's endpoints as the layering sees them, upstream
// end first: a reversed edge (S2) runs from To to From. A nil reversed
// reverses nothing.
func (lv *Level) Oriented(e int, reversed []bool) (upper, lower int) {
	ed := lv.Edges[e]
	if reversed != nil && reversed[e] {
		return ed.To, ed.From
	}
	return ed.From, ed.To
}
