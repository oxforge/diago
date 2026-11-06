package layered

import (
	"context"
	"math"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layout/metrics"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// holds is, per edge id, what its level keeps room for and the room (S8,
// Label room); nil keeps none.
type holds map[string]hold

// hold is what S8 keeps room for on one edge (S8, Label room): its label,
// its cardinalities at its From and To ends, and the room they take.
type hold struct {
	room  lgraph.LabelRoom
	label bool
	card  [2]bool
}

// hemmed returns what to keep room for on each edge of g, and the room
// (S8, Label room): a label or a cardinality S10 left unresolved in pg, a
// screen layout in the engine's frame, beside its straight wire between
// two nodes, and, wherever its wire runs, one that prev names, the labels
// and cardinalities a previous carrier held room for that g still
// carries (previousHeld; S13, Label room). A label counts when the wire
// is shorter than it along the flow plus the label gap at each end: the
// channel then keeps that length plus twice its reach, the larger end's:
// the label gap, the reach of the cardinalities at the faces the wire's
// ends join (faceCards) and, at an adorned edge's From end, the
// envelope's depth, so the label centered on the wire fits between the
// two nodes beside them; and the gap right of each end's port spreads to
// its extent across the flow plus the label gap on each side. A
// cardinality counts on any straight wire: the gap right of its end's
// port spreads to its extent across plus a cardinality step on each side,
// its first ring. Nil when there is none, and always in the text profile.
func hemmed(ctx context.Context, g model.Graph, cfg Config, dir model.Direction, pg *model.PositionedGraph, prev holds) holds {
	if cfg.Text {
		return nil
	}
	extents := func(text string) (across, along float64) {
		if text == "" {
			return 0, 0
		}
		across, along = size.Label(text, cfg.Size)
		if sideways(dir) {
			across, along = along, across
		}
		return across, along
	}
	var out holds
	var cards map[faceKey]float64
	var ys map[string]float64
	for i, e := range g.Edges {
		pe := pg.Edges[i]
		h, listed := prev[e.ID]
		straight := e.From != e.To && len(pe.Points) == 2 && pe.Points[0].X == pe.Points[1].X
		length := 0.0
		if straight {
			length = math.Abs(pe.Points[1].Y - pe.Points[0].Y)
			if _, along := extents(e.Label); pe.LabelUnresolved && along+2*cfg.LabelGap > length {
				h.label = true
			}
			for end, c := range []*model.EndLabel{pe.FromCard, pe.ToCard} {
				h.card[end] = h.card[end] || (c != nil && c.Unresolved)
			}
		}
		if !h.label && h.card == [2]bool{} {
			continue
		}
		if h.label {
			if cards == nil {
				ys = centers(pg)
				cards = faceCards(g, pg, ys, extents)
			}
			across, along := extents(e.Label)
			reach := cfg.LabelGap
			for end, id := range [2]string{e.From, e.To} {
				if len(pe.Points) == 0 {
					break
				}
				if c, ok := cards[faceOf(ys, id, pe.Points[end*(len(pe.Points)-1)])]; ok {
					reach = max(reach, cfg.CardStep+c/2)
				}
			}
			if e.Relation.Adorned() {
				reach = max(reach, cfg.EnvDepth)
			}
			h.room.Along = along + 2*reach
			a := across + 2*cfg.LabelGap
			h.room.Across = [2]float64{a, a}
		}
		for end, c := range [2]string{e.FromCard, e.ToCard} {
			if !h.card[end] {
				continue
			}
			across, _ := extents(c)
			h.room.Across[end] = max(h.room.Across[end], across+2*cfg.CardStep)
		}
		if out == nil {
			out = holds{}
		}
		out[e.ID] = h
		args := []any{"phase", "labels", "module", "diago", "spec_ref", "S8", "edge", e.ID}
		if straight {
			args = append(args, "length", length)
		}
		if listed {
			args = append(args, "held", true)
		}
		layoutdbg.Decision(ctx, "label_room", append(args, "along", h.room.Along, "across_from", h.room.Across[0], "across_to", h.room.Across[1])...)
	}
	return out
}

// previousHeld is what prev's carrier held room for (S13, Label room;
// C18, held) that g still carries: per edge of g, no self-loop, its label
// when it has one and a cardinality it has. Every other entry is stale
// (C18.2) and ignored: an edge g lacks or that now loops, a label or a
// cardinality the edge no longer carries, a name that is none of them.
// previous_held records both when prev holds any. Nil when nothing is
// left, and always in the text profile, where S8 keeps no such room.
func previousHeld(ctx context.Context, g model.Graph, cfg Config, prev *model.LayoutHints) holds {
	if cfg.Text || prev == nil || len(prev.Held) == 0 {
		return nil
	}
	var out holds
	kept, stale := map[string][]string{}, map[string][]string{}
	for i := range g.Edges {
		e := &g.Edges[i]
		names, ok := prev.Held[e.ID]
		if !ok {
			continue
		}
		var h hold
		for _, name := range names {
			present := e.From != e.To
			switch name {
			case model.HeldLabel:
				present = present && e.Label != ""
				h.label = h.label || present
			case model.HeldFromCard:
				present = present && e.FromCard != ""
				h.card[0] = h.card[0] || present
			case model.HeldToCard:
				present = present && e.ToCard != ""
				h.card[1] = h.card[1] || present
			default:
				present = false
			}
			if present {
				kept[e.ID] = append(kept[e.ID], name)
			} else {
				stale[e.ID] = append(stale[e.ID], name)
			}
		}
		if h.label || h.card != [2]bool{} {
			if out == nil {
				out = holds{}
			}
			out[e.ID] = h
		}
	}
	for id, names := range prev.Held {
		if _, ok := kept[id]; !ok && stale[id] == nil {
			stale[id] = names
		}
	}
	layoutdbg.Decision(ctx, "previous_held",
		"phase", "anchoring", "module", "diago", "spec_ref", "S13",
		"held", kept, "stale", stale)
	return out
}

// writeHeld lists in h, the carrier of a layout kept room for (S8, Label
// room), what held kept room for, per edge id: its label, its From and its
// To cardinality, in that order (C18, held).
func writeHeld(h *model.LayoutHints, held holds) {
	h.Held = make(map[string][]string, len(held))
	for id, k := range held {
		var names []string
		for _, p := range []struct {
			on   bool
			name string
		}{{k.label, model.HeldLabel}, {k.card[0], model.HeldFromCard}, {k.card[1], model.HeldToCard}} {
			if p.on {
				names = append(names, p.name)
			}
		}
		h.Held[id] = names
	}
}

// faceKey names a face of a node by the side of the node's center its
// wire ends lie on, along the flow, in the engine's frame: -1 above, its
// in-face, and 1 below, its out-face.
type faceKey struct {
	node string
	side int
}

// centers is each node's center along the flow in pg, by its id.
func centers(pg *model.PositionedGraph) map[string]float64 {
	out := make(map[string]float64, len(pg.Nodes))
	for _, n := range pg.Nodes {
		out[n.ID] = n.Y
	}
	return out
}

// faceOf is the face of node id, centered at ys[id] along the flow, that
// end p, a wire end on it, lies on; side 0 for an end level with the
// center, at a side.
func faceOf(ys map[string]float64, id string, p model.Point) faceKey {
	switch y := ys[id]; {
	case p.Y > y:
		return faceKey{id, 1}
	case p.Y < y:
		return faceKey{id, -1}
	}
	return faceKey{id, 0}
}

// faceCards is, per face of a node in pg (ys its centers), the largest extent along the
// flow of a cardinality at an end on it (S8, Label room): a cardinality's
// first spot reaches a cardinality step plus half of it from the face
// (S10). A face that holds none has no entry.
func faceCards(g model.Graph, pg *model.PositionedGraph, ys map[string]float64, extents func(string) (float64, float64)) map[faceKey]float64 {
	out := map[faceKey]float64{}
	for i, e := range g.Edges {
		pts := pg.Edges[i].Points
		if len(pts) < 2 {
			continue
		}
		for end, card := range [2]string{e.FromCard, e.ToCard} {
			if card == "" {
				continue
			}
			id, p := e.From, pts[0]
			if end == 1 {
				id, p = e.To, pts[len(pts)-1]
			}
			k := faceOf(ys, id, p)
			if k.side == 0 {
				continue
			}
			_, along := extents(card)
			out[k] = max(out[k], along)
		}
	}
	return out
}

// wins reports whether the layout run again for room (S8, Label room),
// measured as second, wins over the first: fewer label defects (the
// metrics' labels: C14 violations, unresolved labels and cardinalities,
// blocked titles), and no more contract violations and no more
// crossings.
func wins(first, second metrics.Metrics) bool {
	return second.Labels < first.Labels && second.Violations <= first.Violations && second.Crossings <= first.Crossings
}
