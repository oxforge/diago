package place

import (
	"context"
	"math"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// faceLinks moves every back edge's dummies onto the port of its end that
// the second pass's replay keeps on its node's face, when the edge's other
// end attaches at a side (S7, Face links): the dummies, all on one x,
// shift as one where every layer they pass keeps its minimum separations
// with them shifted, and otherwise stay; in the text profile a residual
// under one cell moves nothing (leastShift). It runs once act 2 is done,
// forcing included, in edge order, and moves no node: aligned on in act 2,
// the hop would pull its node toward the dummies, or hold it where a node
// of their layer holds them.
func (p *placer) faceLinks(ctx context.Context, x []float64) {
	g := p.g
	if p.o.Side == nil || g.Reversed == nil {
		return
	}
	var index []int // per vertex, its index in its layer
	for e, chain := range g.Chains {
		if len(chain) < 3 || !g.Reversed[e] {
			continue
		}
		for which := range 2 {
			end, adj := chain[0], chain[1]
			if which == ports.Tail {
				end, adj = chain[len(chain)-1], chain[len(chain)-2]
			}
			if !p.counterFlow(e, end) || !p.keptOnFace(e, which) || p.o.Side[e][1-which] == ports.Bottom {
				continue
			}
			shift := clean(x[end] + p.offset(end, e, which) - x[adj])
			if math.Abs(shift) < p.leastShift() {
				continue
			}
			if index == nil {
				index = make([]int, len(g.Vertices))
				for _, layer := range g.Layers {
					for i, v := range layer {
						index[v] = i
					}
				}
			}
			run := chain[1 : len(chain)-1]
			aligned := oneX(x, run)
			blocking := -1
			if aligned {
				blocking = p.holds(x, run, index, shift)
				if blocking < 0 {
					for _, v := range run {
						x[v] = clean(x[v] + shift)
					}
				}
			}
			name := "head"
			if which == ports.Tail {
				name = "tail"
			}
			by := ""
			if blocking >= 0 {
				by = g.Vertices[blocking].ID
			}
			layoutdbg.Decision(ctx, "face_linked",
				"phase", "place", "module", "diago", "spec_ref", "S7",
				"edge", g.Level.Edges[e].ID, "end", name, "shift", shift,
				"aligned", aligned, "moved", aligned && blocking < 0, "blocking", by)
		}
	}
}

// leastShift is the least residual a face link acts on: float noise on
// screen, and one cell in the text profile, where the router runs a wire
// whose stops spread no wider than Span, one cell there, straight (S8,
// Stops) and every vertex then moves onto the cell grid (cells).
func (p *placer) leastShift() float64 {
	if p.o.Text {
		return 1
	}
	return realizedTolerance
}

// keptOnFace reports whether the second pass's replay keeps edge e's
// chain end which on its node's face: an end on a node with faces that
// the replay does not attach at a side (S8, Second pass).
func (p *placer) keptOnFace(e, which int) bool {
	if p.o.Side == nil {
		return false
	}
	v := p.g.Chains[e][0]
	if which == ports.Tail {
		v = p.g.Chains[e][len(p.g.Chains[e])-1]
	}
	return !p.pinned(v) && p.o.Side[e][which] == ports.Bottom
}

// oneX reports whether every vertex of run lies on one x, within
// realizedTolerance.
func oneX(x []float64, run []int) bool {
	for _, v := range run[1:] {
		if math.Abs(x[v]-x[run[0]]) > realizedTolerance {
			return false
		}
	}
	return true
}

// holds returns the first neighbor, in run's order, whose minimum
// separation from a vertex of run the shift would break, or -1 when every
// vertex of run can move by shift: index gives each vertex's place in its
// layer, whose order the shift keeps.
func (p *placer) holds(x []float64, run, index []int, shift float64) int {
	for _, v := range run {
		layer := p.g.Layers[p.g.Vertices[v].Layer]
		i := index[v]
		if shift > 0 && i+1 < len(layer) {
			if r := layer[i+1]; x[r]-(x[v]+shift) < p.sep(v, r)-realizedTolerance {
				return r
			}
		}
		if shift < 0 && i > 0 {
			if l := layer[i-1]; (x[v]+shift)-x[l] < p.sep(l, v)-realizedTolerance {
				return l
			}
		}
	}
	return -1
}
