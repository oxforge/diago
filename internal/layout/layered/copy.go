package layered

import (
	"context"
	"fmt"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// copyMembers makes every container of cg's members' subtrees copy its
// counterpart in the representative's (S12, Rule A), reversals included,
// unless a set found earlier already makes it copy; every container that
// already copies one of those, directly or along a chain of copies, then
// takes the reversals of the one it copies again (chained), so that every
// set sought later reads the reversals its copy draws. It first maps each
// of those levels onto its copy (copyMap), and when one cannot be,
// returns the member whose subtree holds it or starts its chain, with the
// error, having made nothing copy and changed no reversal.
func (n *nesting) copyMembers(ctx context.Context, cg *congruence) (int, error) {
	var takes []taking
	reps := n.tree.Preorder(cg.rep)
	for j, k := range cg.members {
		m := &cg.maps[j]
		for _, from := range reps {
			to, ok := m.containers[from]
			if !ok {
				return k, fmt.Errorf("group %s has no counterpart in %s", n.name(from), n.name(k))
			}
			if _, copied := n.copies[to]; copied {
				continue
			}
			takes = append(takes, taking{c: to, k: k, cp: copying{from: from, m: m}})
		}
	}
	takes = n.chained(takes)
	for _, tk := range takes {
		if _, _, err := n.copyMap(tk.cp.from, tk.c, tk.cp.m); err != nil {
			return tk.k, err
		}
	}
	// Every level maps now, so no copyReversals below fails.
	for _, tk := range takes {
		n.copies[tk.c] = tk.cp
		if err := n.copyReversals(ctx, tk.cp.from, tk.c, tk.cp.m); err != nil {
			return tk.k, err
		}
	}
	return -1, nil
}

// taking is a container that takes the reversals of the level it copies
// (S12, Rule A; copyMembers): the container, the member of the set just
// found whose subtree holds it or starts its chain of copies, and what it
// copies.
type taking struct {
	c, k int
	cp   copying
}

// chained is takes, the containers a set makes copy, followed by every
// container that already copies one of them, directly or along a chain of
// copies, in preorder (S12, Rule A): the reversals of the one it copies
// change, so it takes them again. A container copies one before it in
// preorder (origin), so one pass in preorder reaches the whole chain,
// each container after the one it copies.
func (n *nesting) chained(takes []taking) []taking {
	member := map[int]int{}
	for _, tk := range takes {
		member[tk.c] = tk.k
	}
	for _, c := range n.tree.Preorder(0) {
		cp, ok := n.copies[c]
		if !ok {
			continue
		}
		if k, ok := member[cp.from]; ok {
			takes = append(takes, taking{c: c, k: k, cp: cp})
			member[c] = k
		}
	}
	return takes
}

// copyReversals gives container to's level the reversals of from's, the
// level it copies, as they stand (S12, Rule A): each edge reversed exactly
// when its counterpart is, whatever to's own search or a carrier's flips
// made of it (S2, S13). Every later reader, the rows of a set found among
// to's groups and the carrier, then reads the reversals the copy draws.
// Each reversal it changes has a reversal_overridden record: one to's own
// search or a carrier's flips made, which S2's edge_reversed logged and
// the copy drops, or one the copy adds. An error when from's level cannot
// be mapped onto to's (copyMap), with no reversal changed.
func (n *nesting) copyReversals(ctx context.Context, from, to int, m *correspondence) error {
	_, edgeOf, err := n.copyMap(from, to, m)
	if err != nil {
		return err
	}
	rl, ml := n.levels[from], n.levels[to]
	for le, me := range edgeOf {
		if ml.reversed[me] == rl.reversed[le] {
			continue
		}
		ml.reversed[me] = rl.reversed[le]
		layoutdbg.Decision(ctx, "reversal_overridden",
			"phase", "congruence", "module", "diago", "spec_ref", "S12",
			"container", n.name(to), "edge", ml.lv.Edges[me].ID, "reversed", ml.reversed[me],
			"from", n.name(from), "counterpart", rl.lv.Edges[le].ID)
	}
	return nil
}

// copyMap maps the level of container from onto the level of container
// to, which copies it under m (S12, Rule A): per level node of from's, the
// level node of to's that stands for its counterpart, a terminal's that
// ends its edge's counterpart, and per level edge of from's, the level
// edge that carries its counterpart. An error when the two levels hold
// different numbers of nodes or edges, or a node, a group or an edge of
// from's has no counterpart under m or none on to's level; correspond
// pairs every one, so that is a broken invariant.
func (n *nesting) copyMap(from, to int, m *correspondence) (nodeOf, edgeOf []int, err error) {
	rl, ml := n.levels[from], n.levels[to]
	if len(rl.lv.Nodes) != len(ml.lv.Nodes) || len(rl.lv.Edges) != len(ml.lv.Edges) {
		return nil, nil, fmt.Errorf("level %s holds %d nodes and %d edges, its copy %s %d and %d",
			n.name(from), len(rl.lv.Nodes), len(rl.lv.Edges), n.name(to), len(ml.lv.Nodes), len(ml.lv.Edges))
	}
	missing := func(what string, id string) error {
		return fmt.Errorf("%s %s of level %s has no counterpart on level %s", what, id, n.name(from), n.name(to))
	}
	nodeOf = make([]int, len(rl.lv.Nodes))
	for v, ch := range rl.stands {
		var ok bool
		switch {
		case ch.Node >= 0:
			if nodeOf[v], ok = counterpart(m.nodes, ml.nodeAt, ch.Node); !ok {
				return nil, nil, missing("node", n.g.Nodes[ch.Node].ID)
			}
		case ch.Container >= 0:
			if nodeOf[v], ok = counterpart(m.containers, ml.groupAt, ch.Container); !ok {
				return nil, nil, missing("group", n.name(ch.Container))
			}
		}
	}
	edgeOf = make([]int, len(rl.lv.Edges))
	for le, e := range rl.carries {
		me, ok := counterpart(m.edges, ml.edgeAt, e)
		if !ok {
			return nil, nil, missing("edge", n.g.Edges[e].ID)
		}
		edgeOf[le] = me
		re, mm := rl.lv.Edges[le], ml.lv.Edges[me]
		if rl.lv.Nodes[re.From].Terminal {
			nodeOf[re.From] = mm.From
		}
		if rl.lv.Nodes[re.To].Terminal {
			nodeOf[re.To] = mm.To
		}
	}
	return nodeOf, edgeOf, nil
}

// counterpart is the level index at of x's counterpart under m, false
// when m or at lacks its key.
func counterpart(m, at map[int]int, x int) (int, bool) {
	y, ok := m[x]
	if !ok {
		return 0, false
	}
	v, ok := at[y]
	return v, ok
}

// uncopy lays container c's level out on its own after copyLevel could
// not copy the level cp names (S12, Rule A): c copies nothing more, and
// the set that made it copy degrades (copy_mismatch), neither reported
// nor fanned (applied, fans), and joins n.degraded, whose fans a stand-in
// still keeps on the source's ports (sourceFans). Levels copied already
// keep their copies, and so do other containers that copy along the
// set's map; a level arranged later reads n.cgs without the set
// (standIn). No layout reaches this: copyMembers maps every level a set
// copies before the set is kept, so copyLevel finds every counterpart.
func (n *nesting) uncopy(ctx context.Context, c int, cp copying, err error) {
	delete(n.copies, c)
	for i, cg := range n.cgs {
		for j := range cg.maps {
			if &cg.maps[j] == cp.m {
				n.degrade(ctx, cg.source, cg.rep, cg.members[j], "copy_mismatch", err)
				n.cgs = slices.Delete(n.cgs, i, i+1)
				n.degraded = append(n.degraded, congruence{source: cg.source, parent: cg.parent, rep: cg.rep, members: cg.members})
				return
			}
		}
	}
}

// origin is the container whose level container c's traces its copy back
// to (S12, Rule A): c itself when it copies none. A container copies one
// before it in preorder, a representative's subtree preceding its
// members', so the walk ends.
func (n *nesting) origin(c int) int {
	for {
		cp, ok := n.copies[c]
		if !ok {
			return c
		}
		c = cp.from
	}
}

// copyLevel is container c's level laid out as a copy of the level it
// copies (S12, Rule A): every node where its counterpart is, with its
// extents, and every edge along its counterpart's route; an error when
// that level cannot be mapped onto c's (copyMap).
func (n *nesting) copyLevel(c int, cp copying) (*levelLayout, error) {
	nodeOf, edgeOf, err := n.copyMap(cp.from, c, cp.m)
	if err != nil {
		return nil, err
	}
	rl, ml := n.levels[cp.from], n.levels[c]
	ro := rl.out
	lv := &lgraph.Level{Nodes: slices.Clone(ml.lv.Nodes), Edges: ml.lv.Edges}
	x := make([]float64, len(lv.Nodes))
	layers := make([]int, len(lv.Nodes))
	for v, mv := range nodeOf {
		x[mv], layers[mv] = ro.X[v], ro.Layers[v]
		lv.Nodes[mv].W, lv.Nodes[mv].H = ro.Level.Nodes[v].W, ro.Level.Nodes[v].H
	}
	edges := make([][]model.Point, len(lv.Edges))
	for le, me := range edgeOf {
		edges[me] = slices.Clone(ro.Route.Edges[le])
	}
	return &levelLayout{Level: lv, Layers: layers, X: x, Graph: copyGraph(ro.Graph, lv, nodeOf, edgeOf), Route: &route.Result{
		RowTop: ro.Route.RowTop, RowH: ro.Route.RowH, Lanes: ro.Route.Lanes, Edges: edges,
	}}, nil
}

// copyGraph is the layered graph rg of the level a container copies,
// turned onto the copying level lv (S12, Rule A): node v of rg becomes
// node nodeOf[v] and edge e becomes edge edgeOf[e], each vertex on its
// layer and in its place, so that the carrier reads the copy's order
// (S13).
func copyGraph(rg *lgraph.Graph, lv *lgraph.Level, nodeOf, edgeOf []int) *lgraph.Graph {
	at := make([]int, len(rg.Vertices))
	for v := range at {
		at[v] = v
		if v < len(nodeOf) {
			at[v] = nodeOf[v]
		}
	}
	// Bands stays nil: only S6 reads a level's bands (order.Seed and
	// order.Minimize), and a copy is never ordered, since it takes the
	// order of the level it copies.
	g := &lgraph.Graph{Level: lv, Reversed: make([]bool, len(lv.Edges)), Vertices: make([]lgraph.Vertex, len(rg.Vertices)),
		Layers: make([][]int, len(rg.Layers)), Chains: make([][]int, len(lv.Edges))}
	for v, vx := range rg.Vertices {
		w := vx
		if vx.Node >= 0 {
			w.ID, w.Node = lv.Nodes[at[v]].ID, at[v]
		} else {
			w.Edge = edgeOf[vx.Edge]
			w.ID = model.Slot(lv.Edges[w.Edge].ID, vx.Layer)
		}
		g.Vertices[at[v]] = w
	}
	for l, layer := range rg.Layers {
		for _, v := range layer {
			g.Layers[l] = append(g.Layers[l], at[v])
		}
	}
	for e, chain := range rg.Chains {
		for _, v := range chain {
			g.Chains[edgeOf[e]] = append(g.Chains[edgeOf[e]], at[v])
		}
		if rg.Reversed != nil {
			g.Reversed[edgeOf[e]] = rg.Reversed[e]
		}
	}
	return g
}

// titleExtents gives every container the width of the title its box makes
// room for and its title band's reach below TitleMid (S9): its own
// title's, or, when it copies another's level or another copies its own,
// the widest title and the deepest reach among every container that
// traces its copy back to the same one (S12), so that their boxes match
// and their content sits alike in each.
func (n *nesting) titleExtents() {
	n.titleW = make([]float64, len(n.tree.Containers))
	n.titleBelow = make([]float64, len(n.tree.Containers))
	widest, deepest := map[int]float64{}, map[int]float64{}
	for c := 1; c < len(n.tree.Containers); c++ {
		if label := n.g.Groups[n.tree.Containers[c].Group].Label; label != "" {
			w, h := size.Title(label, n.cfg.Size)
			_, below := titleReach(label, h)
			n.titleW[c], n.titleBelow[c] = w, below
			o := n.origin(c)
			widest[o], deepest[o] = max(widest[o], w), max(deepest[o], below)
		}
	}
	for c := 1; c < len(n.tree.Containers); c++ {
		o := n.origin(c)
		n.titleW[c], n.titleBelow[c] = max(n.titleW[c], widest[o]), max(n.titleBelow[c], deepest[o])
	}
}
