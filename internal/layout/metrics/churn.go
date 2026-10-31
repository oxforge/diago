package metrics

import (
	"fmt"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/model"
)

// Churn is how far a layout anchored on a previous one moved from it (Q6).
// A survivor is a node of both layouts; in the carriers, an id of one
// scope's layers in both.
type Churn struct {
	Across, Along float64 // the worst survivor's center move across and along the flow, after the median move on that axis, in px
	Relayered     int     // survivors whose layer moved against the other survivors of their scope (Relayered; C18.4 allows none)
	Swapped       int     // pairs of survivors that share a layer before and after, in the other order
}

// MeasureChurn compares after, laid out in dir anchored on before's
// carrier (C18), with before (Q6).
func MeasureChurn(before, after *model.PositionedGraph, dir model.Direction) Churn {
	was := make(map[string]model.PositionedNode, len(before.Nodes))
	for _, n := range before.Nodes {
		was[n.ID] = n
	}
	var dx, dy []float64
	for _, n := range after.Nodes {
		if b, ok := was[n.ID]; ok {
			dx, dy = append(dx, n.X-b.X), append(dy, n.Y-b.Y)
		}
	}
	c := Churn{Across: worstMove(dx), Along: worstMove(dy)}
	if dir == model.Right || dir == model.Left {
		c.Across, c.Along = c.Along, c.Across
	}
	if before.LayoutHints == nil || after.LayoutHints == nil {
		return c
	}
	c.Relayered = len(Relayered(before.LayoutHints, after.LayoutHints))
	for scope, b := range before.LayoutHints.Scopes {
		a := after.LayoutHints.Scopes[scope]
		for id, l := range b.Layers {
			al, ok := a.Layers[id]
			if !ok {
				continue
			}
			for id2, l2 := range b.Layers {
				if al2, ok := a.Layers[id2]; ok && l2 == l && al2 == al && b.Order[id] < b.Order[id2] && a.Order[id] > a.Order[id2] {
					c.Swapped++
				}
			}
		}
	}
	return c
}

// worstMove is the largest distance of a move in d from their median; 0
// for none.
func worstMove(d []float64) float64 {
	if len(d) == 0 {
		return 0
	}
	m := slices.Sorted(slices.Values(d))[len(d)/2]
	w := 0.0
	for _, v := range d {
		w = math.Max(w, math.Abs(v-m))
	}
	return w
}

// String renders c as space-separated key=value pairs, px values rounded
// to whole px.
func (c Churn) String() string {
	return fmt.Sprintf("across=%.0f along=%.0f relayered=%d swapped=%d", c.Across, c.Along, c.Relayered, c.Swapped)
}

// Relayered lists the survivors of before's carrier whose layer moved in
// after's, a layout anchored on it (C18), against the other survivors of
// their scope (C18.4): in each scope, those whose move differs from its
// most common one, the smallest on a tie, so that a layer added above
// them all moves none. Each is "<scope>/<id>", sorted; nil for none.
func Relayered(before, after *model.LayoutHints) []string {
	if before == nil || after == nil {
		return nil
	}
	var out []string
	for scope, b := range before.Scopes {
		a := after.Scopes[scope]
		count := map[int]int{}
		for id, l := range b.Layers {
			if al, ok := a.Layers[id]; ok {
				count[al-l]++
			}
		}
		// The most common move, the smallest on a tie: no map order
		// reaches the choice.
		common, most := 0, 0
		for move, n := range count {
			if n > most || (n == most && move < common) {
				common, most = move, n
			}
		}
		for id, l := range b.Layers {
			if al, ok := a.Layers[id]; ok && al-l != common {
				out = append(out, scope+"/"+id)
			}
		}
	}
	slices.Sort(out)
	return out
}

// NewlyRanked lists the flat edges that after's carrier ranks (C18,
// ranked) and before's layout routed flat: the flat edges of prev,
// before's graph, that after's carrier ranks and before's does not. A
// carrier alone cannot tell a flat edge routed flat from an ordinary one,
// since neither is ranked, hence prev. Where it is not empty, C18.3 and
// C18.4 bind the layout with those edges kept flat (Bound). Sorted; nil
// for none.
func NewlyRanked(prev model.Graph, before, after *model.LayoutHints) []string {
	if after == nil {
		return nil
	}
	var was []string
	if before != nil {
		was = before.Ranked
	}
	var out []string
	for _, id := range after.Ranked {
		if slices.ContainsFunc(prev.Edges, func(e model.Edge) bool { return e.ID == id && e.Flat }) && !slices.Contains(was, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Bound is the carrier that C18.3 and C18.4 bind for after, a layout
// anchored on before, the carrier of prev's layout (C18): after's own, or,
// where a flat edge newly falls back (NewlyRanked), after.KeptFlat, the
// same layout with the edges that fell back kept flat, so that only what
// the fallback moved goes unchecked (FallbackMoved; C18, A flat edge that
// newly falls back). An after without KeptFlat, which a layout anchored
// on before never is where a flat edge newly falls back, is bound itself.
func Bound(prev model.Graph, before *model.LayoutHints, after *model.PositionedGraph) *model.LayoutHints {
	if after.KeptFlat != nil && NewlyRanked(prev, before, after.LayoutHints) != nil {
		return after.KeptFlat
	}
	return after.LayoutHints
}

// FallbackMoved lists the survivors of before's carrier that the flat
// edges which fell back while laying out after, a layout anchored on it
// (C18), moved: those whose layer differs between after's carrier and
// after.KeptFlat, the same layout with those edges kept flat (C18, A flat
// edge that newly falls back). Each is "<scope>/<id>", sorted; nil for
// none, and for an after without KeptFlat.
func FallbackMoved(before *model.LayoutHints, after *model.PositionedGraph) []string {
	if before == nil || after.KeptFlat == nil || after.LayoutHints == nil {
		return nil
	}
	var out []string
	for scope, b := range before.Scopes {
		k, a := after.KeptFlat.Scopes[scope], after.LayoutHints.Scopes[scope]
		for id := range b.Layers {
			kl, kok := k.Layers[id]
			al, aok := a.Layers[id]
			if kok && aok && kl != al {
				out = append(out, scope+"/"+id)
			}
		}
	}
	slices.Sort(out)
	return out
}
