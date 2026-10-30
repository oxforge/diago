package layered

import (
	"context"
	"math"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// cornerNeeds finds, in the text profile, the corners of every node with
// faces that a wire end lands on (S8, Room; C8.6): an end on its in- or
// out-face, its terminal segment along the flow, on the first or the last
// cell of the face, low or high, a point on a cell boundary in the cell
// after it; and the sides across the flow its ends leave it by (side
// attachments and self-loops), low or high. A wire of one point runs
// straight on across a closed channel to a terminal (S9): along the flow.
func cornerNeeds(out *levelLayout) (need, side [][2]bool) {
	lv := out.Level
	need = make([][2]bool, len(lv.Nodes))
	side = make([][2]bool, len(lv.Nodes))
	for e, pts := range out.Route.Edges {
		if len(pts) == 0 {
			continue
		}
		last := len(pts) - 1
		first, prev := pts[0], pts[0]
		if last > 0 {
			first, prev = pts[1], pts[last-1]
		}
		for _, end := range [2]struct {
			v       int
			at, nxt float64
			across  bool
		}{
			{lv.Edges[e].From, pts[0].X, first.X, last > 0 && math.Abs(pts[0].Y-first.Y) <= noise},
			{lv.Edges[e].To, pts[last].X, prev.X, last > 0 && math.Abs(pts[last].Y-prev.Y) <= noise},
		} {
			nd := lv.Nodes[end.v]
			if nd.Group || nd.Terminal {
				continue
			}
			if end.across {
				if end.nxt < end.at {
					side[end.v][0] = true
				} else {
					side[end.v][1] = true
				}
				continue
			}
			k := math.Floor(end.at - (out.X[end.v] - nd.W/2) + noise)
			if k < 1 {
				need[end.v][0] = true
			}
			if k > nd.W-2 {
				need[end.v][1] = true
			}
		}
	}
	return need, side
}

// growths is how a node with a corner end at its low or high corner
// (need) grows for it (S8, Room), each growth the cells it gains at its
// low and its high end: its room (ports.CornerRoom) at each such corner,
// one growth each; but a source of a congruence's fan-out (S12, Rule C)
// whose room is two cells, under DOWN and UP, gains a cell at both ends,
// once, keeping its center, which its fan's spread runs pair about.
func growths(need [2]bool, room float64, fanSource bool) [][2]float64 {
	if need == [2]bool{} {
		return nil
	}
	if fanSource && room == 2 {
		return [][2]float64{{1, 1}}
	}
	var out [][2]float64
	for hi := range 2 {
		if need[hi] {
			g := [2]float64{}
			g[hi] = room
			out = append(out, g)
		}
	}
	return out
}

// corners names the corners growth g gives room at, as the records log
// them: low, high or both.
func corners(g [2]float64) string {
	switch {
	case g[0] > 0 && g[1] > 0:
		return "both"
	case g[1] > 0:
		return "high"
	}
	return "low"
}

// fanSources marks the level nodes that send a congruence's fan-out
// (S12, Rule C): the source of each fan's edges.
func fanSources(lv *lgraph.Level, fans [][]int) []bool {
	out := make([]bool, len(lv.Nodes))
	for _, fan := range fans {
		for _, e := range fan {
			out[lv.Edges[e].From] = true
		}
	}
	return out
}

// roomCorners grows, in the text profile, every node with faces whose wire
// end lands on a corner cell of its in- or out-face (S8, Room) where it
// stands: by its room at that corner (growths), up to its cap (S1), so the
// end meets the box's side, where the node takes no side attachment on a
// side it grows at and every other node of its row keeps the node gap and
// every segment but its own edges' terminal ones at it the node clearance
// from the grown box (C5, C11). The cells it gains are kept out of its
// ports' spread (lgraph.Node.Room). It returns the corners whose node its
// row kept from growing there; a node its cap keeps from growing is
// crowded (C8.6). Each growth tried is logged.
func roomCorners(ctx context.Context, out *levelLayout, cfg Config, fans []bool) (blocked [][2]bool) {
	lv, lg := out.Level, out.Graph
	room := ports.CornerRoom(cfg.Dir)
	need, side := cornerNeeds(out)
	blocked = make([][2]bool, len(lv.Nodes))
	for v := range lv.Nodes {
		lv.Nodes[v].Crowded = false
	}
	for v := range need {
		for _, g := range growths(need[v], room, fans[v]) {
			nd := &lv.Nodes[v]
			x := out.X[v] + (g[1]-g[0])/2
			w := nd.W + g[0] + g[1]
			capped := w > nd.Cap
			grew := !capped && !(g[0] > 0 && side[v][0]) && !(g[1] > 0 && side[v][1]) && roomy(out, v, x, w, cfg)
			layoutdbg.Decision(ctx, "corner_roomed",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"node", nd.ID, "side", corners(g), "grew", grew, "capped", capped, "from", nd.W, "to", w)
			switch {
			case capped:
				nd.Crowded = true
			case !grew:
				blocked[v][0] = blocked[v][0] || g[0] > 0
				blocked[v][1] = blocked[v][1] || g[1] > 0
			default:
				out.X[v], nd.W, lg.Vertices[v].W = x, w, w
				nd.Room[0], nd.Room[1] = nd.Room[0]+g[0], nd.Room[1]+g[1]
			}
		}
	}
	return blocked
}

// growBefore grows every node whose row kept it from growing for a corner
// end where it stood (roomCorners), before placement, once (before marks
// the nodes that grew so already): by its room at that corner (growths),
// up to its cap, its ports keeping their places (lgraph.Node.Room). Each
// node that grows is logged. It reports whether any grew.
func growBefore(ctx context.Context, lg *lgraph.Graph, blocked [][2]bool, cfg Config, fans, before []bool) bool {
	room := ports.CornerRoom(cfg.Dir)
	grew := false
	for v, b := range blocked {
		if before[v] {
			continue
		}
		n := &lg.Level.Nodes[v]
		gain, w := n.Room, n.W
		for _, g := range growths(b, room, fans[v]) {
			if w+g[0]+g[1] <= n.Cap {
				gain[0], gain[1] = gain[0]+g[0], gain[1]+g[1]
				w += g[0] + g[1]
			}
		}
		if w <= n.W {
			continue
		}
		layoutdbg.Decision(ctx, "face_roomed",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", n.ID, "from", n.W, "to", w, "low", gain[0], "high", gain[1])
		n.W, n.Room, lg.Vertices[v].W = w, gain, w
		before[v], grew = true, true
	}
	return grew
}

// roomy reports whether node v, centered at x and w wide across the flow,
// keeps the node gap from every other node of its row and the node
// clearance from every segment but its own edges' terminal ones at v.
func roomy(out *levelLayout, v int, x, w float64, cfg Config) bool {
	lv, lg := out.Level, out.Graph
	l := out.Layers[v]
	top := out.Route.RowTop[l]
	lo, hi := x-w/2, x+w/2
	bottom := top + lv.Nodes[v].H
	for _, u := range lg.Layers[l] {
		if u == v || u >= len(lv.Nodes) || lv.Nodes[u].Terminal {
			continue
		}
		ul, uh := out.X[u]-lv.Nodes[u].W/2, out.X[u]+lv.Nodes[u].W/2
		if ul < hi+cfg.NodeGap-noise && uh > lo-cfg.NodeGap+noise {
			return false
		}
	}
	c := cfg.Clearance
	for e, pts := range out.Route.Edges {
		last := len(pts) - 1
		for k := 0; k < last; k++ {
			if k == 0 && lv.Edges[e].From == v || k == last-1 && lv.Edges[e].To == v {
				continue
			}
			a, b := pts[k], pts[k+1]
			if math.Max(a.X, b.X) > lo-c+noise && math.Min(a.X, b.X) < hi+c-noise &&
				math.Max(a.Y, b.Y) > top-c+noise && math.Min(a.Y, b.Y) < bottom+c-noise {
				return false
			}
		}
	}
	return true
}
