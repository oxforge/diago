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
	Cap      float64    // in the text profile, the most W may grow to for the node's ports (S1, S8); 0 elsewhere
	Room     [2]float64 // in the text profile, the cells W grew by at its low and high end for a corner end (S8, Room), which its ports do not spread over
	Crowded  bool       // in the text profile, a wire end lies on a corner cell of a face its cap kept from growing (C8.6)
}

// Edge is one edge of a level. From and To index Level.Nodes.
type Edge struct {
	ID       string
	From, To int
	Anchor   [2]Anchor // at the From end and the To end
	Room     LoopRoom  // a labelled self-loop's room for its label (S8, Self-loops); zero for every other edge
	Alike    string    // what a merged end must share with the ends it merges with (S8, Merged ends): its style, color and arrowhead; empty for an end that never merges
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
// the edge on inside the group.
type Anchor struct {
	On bool
	At float64
}

// Level is one scope's nodes and edges, each in declaration order: the
// whole graph when it has no groups, else the root or a group's direct
// children and their terminals (S9).
type Level struct {
	Nodes []Node
	Edges []Edge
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
