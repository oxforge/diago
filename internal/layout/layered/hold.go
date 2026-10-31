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

// holds is, per edge id, the room its level keeps for its label (S8,
// Label room); nil keeps none.
type holds map[string]lgraph.LabelRoom

// hemmed returns the room to keep for each edge of g that S10 left a
// label or a cardinality unresolved for in pg, a screen layout in the
// engine's frame, beside its straight wire between two nodes (S8, Label
// room). A label counts when the wire is shorter than it along the flow
// plus the label gap at each end: the channel then keeps that length plus
// twice its reach, the larger end's: the label gap, the reach of the
// cardinalities at the faces the wire joins (faceCards) and, at an
// adorned edge's From end, the envelope's depth, so the label centered
// on the wire fits between the two nodes beside them; and the gap right
// of each end's port spreads to its extent across the flow plus the label
// gap on each side. A cardinality counts on any straight
// wire: the gap right of its end's port spreads to its extent across plus
// a cardinality step on each side, its first ring. Nil when there is none,
// and always in the text profile.
func hemmed(ctx context.Context, g model.Graph, cfg Config, dir model.Direction, pg *model.PositionedGraph) holds {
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
		if e.From == e.To || len(pe.Points) != 2 || pe.Points[0].X != pe.Points[1].X {
			continue
		}
		var room lgraph.LabelRoom
		length := math.Abs(pe.Points[1].Y - pe.Points[0].Y)
		if across, along := extents(e.Label); pe.LabelUnresolved && along+2*cfg.LabelGap > length {
			if cards == nil {
				ys = centers(pg)
				cards = faceCards(g, pg, ys, extents)
			}
			reach := cfg.LabelGap
			for end, id := range [2]string{e.From, e.To} {
				if c, ok := cards[faceOf(ys, id, pe.Points[end])]; ok {
					reach = max(reach, cfg.CardStep+c/2)
				}
			}
			if e.Relation.Adorned() {
				reach = max(reach, cfg.EnvDepth)
			}
			room.Along = along + 2*reach
			a := across + 2*cfg.LabelGap
			room.Across = [2]float64{a, a}
		}
		for end, c := range []*model.EndLabel{pe.FromCard, pe.ToCard} {
			if c == nil || !c.Unresolved {
				continue
			}
			across, _ := extents(c.Text)
			room.Across[end] = max(room.Across[end], across+2*cfg.CardStep)
		}
		if room == (lgraph.LabelRoom{}) {
			continue
		}
		if out == nil {
			out = holds{}
		}
		out[e.ID] = room
		layoutdbg.Decision(ctx, "label_room",
			"phase", "labels", "module", "diago", "spec_ref", "S8",
			"edge", e.ID, "length", length, "along", room.Along, "across_from", room.Across[0], "across_to", room.Across[1])
	}
	return out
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
