package layered

import (
	"context"
	"math"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/size"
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
// plus the label gap at each end: the channel then keeps that length, so
// the label fits between the two nodes, and the faces at both ends spread
// their ports by its extent across the flow plus the label gap on each
// side, less the slack by which another wire may lie nearer it than its
// own (OwnSlack), so the next port's wire lies no nearer the label than
// S10 lets it. A cardinality counts on any straight wire: the face at its
// end spreads its ports by its extent across plus a cardinality step on
// each side, its first ring, less the slack. Nil when there is none, and
// always in the text profile.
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
	for i, e := range g.Edges {
		pe := pg.Edges[i]
		if e.From == e.To || len(pe.Points) != 2 || pe.Points[0].X != pe.Points[1].X {
			continue
		}
		var room lgraph.LabelRoom
		run := math.Abs(pe.Points[1].Y - pe.Points[0].Y)
		if across, along := extents(e.Label); pe.LabelUnresolved && along+2*cfg.LabelGap > run {
			room.Along = along + 2*cardReach(g, e, cfg, extents)
			a := across + 2*cfg.LabelGap - cfg.OwnSlack
			room.Across = [2]float64{a, a}
		}
		for end, c := range []*model.EndLabel{pe.FromCard, pe.ToCard} {
			if c == nil || !c.Unresolved {
				continue
			}
			across, _ := extents(c.Text)
			room.Across[end] = max(room.Across[end], across+2*cfg.CardStep-cfg.OwnSlack)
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
			"edge", e.ID, "run", run, "along", room.Along, "across_from", room.Across[0], "across_to", room.Across[1])
	}
	return out
}

// cardReach is how far from each end of edge e's wire its label keeps
// (S8, Label room): the label gap, or, where an edge has a cardinality at
// one of e's ends, as far as the first spot of the largest of them
// reaches along the flow, a cardinality step plus half its extent along
// the flow (S10), so that the label lies between the cardinalities beside
// its wire and the next one's.
func cardReach(g model.Graph, e model.Edge, cfg Config, extents func(string) (float64, float64)) float64 {
	reach := cfg.LabelGap
	for _, f := range g.Edges {
		for end, n := range [2]string{f.From, f.To} {
			card := f.FromCard
			if end == 1 {
				card = f.ToCard
			}
			if card == "" || (n != e.From && n != e.To) {
				continue
			}
			_, along := extents(card)
			reach = max(reach, cfg.CardStep+along/2)
		}
	}
	return reach
}

// defects counts pg's labels and cardinalities S10 left unresolved and
// its group titles it left blocked.
func defects(pg *model.PositionedGraph) int {
	n := 0
	for _, e := range pg.Edges {
		if e.LabelUnresolved {
			n++
		}
		for _, c := range []*model.EndLabel{e.FromCard, e.ToCard} {
			if c != nil && c.Unresolved {
				n++
			}
		}
	}
	for _, gr := range pg.Groups {
		if gr.LabelBlocked {
			n++
		}
	}
	return n
}
