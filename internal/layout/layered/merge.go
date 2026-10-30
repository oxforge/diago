package layered

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// alike is what an end of edge e must share with the ends it merges with
// (S8, Merged ends): its style, its color and its arrowhead, a class
// relation's kind and whether it is directed among them. An edge with a
// cardinality at its target never merges there: its card would share the
// port.
func alike(e model.Edge) string {
	if e.ToCard != "" || e.From == e.To {
		return ""
	}
	return fmt.Sprintf("%s|%s|%s|%s|%t", e.Style, e.Color, e.Direction, e.Relation, e.Directed)
}

// mergeEnds merges, in the text profile, the ends on the in-face of every
// node with faces that the widening for its ports (faceRoom) took past
// its cap (S1, S8 Shape ports): of the ends there, in the order S8 gives
// them their slots (ports.Ranks), the longest run of adjacent ends of
// edges that enter the node there, alike (alike), the first on a tie,
// merges into one port, as many of it as the face lacks cells inside its
// corners at its cap; the node then keeps only the width its ends need,
// at least its cap. A face whose ends cannot merge keeps its width. Each
// node whose ends merge is logged.
func mergeEnds(ctx context.Context, lg *lgraph.Graph, reversed []bool, dir model.Direction) {
	lv := lg.Level
	ranks := ports.Ranks(lg, nil)
	type end struct{ edge, at int }
	in := make([][]end, len(lv.Nodes))
	out := make([]int, len(lv.Nodes))
	for e, chain := range lg.Chains {
		if len(chain) < 2 {
			continue
		}
		if t := chain[len(chain)-1]; t < len(lv.Nodes) && !ranks[e][ports.Tail].Anchored {
			in[t] = append(in[t], end{e, ranks[e][ports.Tail].At})
		}
		if h := chain[0]; h < len(lv.Nodes) && !ranks[e][ports.Head].Anchored {
			out[h]++
		}
	}
	even := func(w float64) float64 {
		if dir == model.Down || dir == model.Up {
			return w + math.Mod(w, 2)
		}
		return w
	}
	for v := range lv.Nodes {
		nd := &lv.Nodes[v]
		if nd.Group || nd.Terminal || nd.Cap == 0 || nd.W <= nd.Cap {
			continue
		}
		ends := in[v]
		lack := len(ends) - int(nd.Cap-2)
		if lack <= 0 {
			continue
		}
		slices.SortFunc(ends, func(a, b end) int { return a.at - b.at })
		mergeable := func(i int) bool {
			e := ends[i].edge
			return (reversed == nil || !reversed[e]) && lv.Edges[e].Alike != ""
		}
		best, bestLen := -1, 0
		for i := 0; i < len(ends); {
			j := i + 1
			if mergeable(i) {
				for j < len(ends) && mergeable(j) && lv.Edges[ends[j].edge].Alike == lv.Edges[ends[i].edge].Alike {
					j++
				}
				if j-i > bestLen {
					best, bestLen = i, j-i
				}
			}
			i = j
		}
		if bestLen < 2 {
			continue
		}
		m := min(lack, bestLen-1)
		w := max(nd.Cap, even(float64(out[v]+2)), even(float64(len(ends)-m+2)))
		if w >= nd.W {
			continue
		}
		if lg.Merged == nil {
			lg.Merged = slices.Repeat([]int{-1}, len(lg.Chains))
		}
		first := ends[best].edge
		var ids []string
		for _, en := range ends[best : best+m+1] {
			lg.Merged[en.edge] = first
			ids = append(ids, lv.Edges[en.edge].ID)
		}
		layoutdbg.Decision(ctx, "ends_merged",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", nd.ID, "edges", ids, "from", nd.W, "to", w)
		nd.W, lg.Vertices[v].W = w, w
	}
}
