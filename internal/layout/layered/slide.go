package layered

import (
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/ports"
)

// terminalSlide is, in the text profile, the shifts the anchor of level
// edge le's terminal may take along with its wire inside the group (S8,
// Stops; S9): where the wire is one hop that runs straight from the
// terminal to a port on a node's face (a single point where the channel
// beside the terminals closes), on each side every whole cell outward
// from it up to the first refusal, however far beyond Span, where the
// port slides there (on a cell inside the box's corners, passing no other
// end of the node and keeping the port gap from each) and the run keeps
// InLaneGap from every other terminal of its row and from every other
// segment of the level beside it. ok is false when it may take none.
func terminalSlide(out *levelLayout, le int, cfg Config) ([2]float64, bool) {
	lv, lg := out.Level, out.Graph
	if len(lg.Chains[le]) != 2 {
		return [2]float64{}, false
	}
	pts := out.Route.Edges[le]
	last := len(pts) - 1
	if len(pts) == 0 || len(pts) > 2 || math.Abs(pts[0].X-pts[last].X) > noise {
		return [2]float64{}, false
	}
	ed := lv.Edges[le]
	v, t, at := ed.To, ed.From, pts[last]
	if lv.Nodes[v].Terminal {
		v, t, at = ed.From, ed.To, pts[0]
	}
	nd := lv.Nodes[v]
	if nd.Group || nd.Terminal {
		return [2]float64{}, false
	}
	// the port lies on v's in-face or out-face as the wire enters or
	// leaves v; the slide runs only in the text profile, where both faces
	// are the whole side, in cells, and keep the same room (FacesOf), so
	// the in-face's stretch serves either end
	in, _ := ports.FacesOf(nd, cfg.Dir, cfg.Text)
	lo, hi := in.Inside()
	y0, y1 := math.Min(pts[0].Y, pts[last].Y), math.Max(pts[0].Y, pts[last].Y)
	ok := func(x float64) bool {
		if off := x - out.X[v]; off < lo-noise || off > hi+noise {
			return false
		}
		for _, u := range lg.Layers[out.Layers[t]] {
			if u != t && u < len(lv.Nodes) && lv.Nodes[u].Terminal && math.Abs(out.X[u]-x) < cfg.InLaneGap-noise {
				return false
			}
		}
		for f, other := range out.Route.Edges {
			if f == le || len(other) == 0 {
				continue
			}
			n := len(other) - 1
			// an end of f on v's face here, which the port may not pass or
			// land on, nor come nearer than the port gap
			at0 := endsOn(lv, f, 0, v) && math.Abs(other[0].Y-at.Y) <= noise
			atN := endsOn(lv, f, 1, v) && math.Abs(other[n].Y-at.Y) <= noise
			for _, p := range []struct {
				on bool
				x  float64
			}{{at0, other[0].X}, {atN, other[n].X}} {
				if p.on && ((p.x-at.X)*(p.x-x) <= 0 || math.Abs(p.x-x) < cfg.InLaneGap/2-noise) {
					return false
				}
			}
			if y1-y0 <= noise {
				continue
			}
			for k := 0; k < n; k++ {
				a, b := other[k], other[k+1]
				if math.Max(a.Y, b.Y) <= y0+noise || math.Min(a.Y, b.Y) >= y1-noise {
					continue
				}
				gap := cfg.InLaneGap
				if (k == 0 && at0) || (k == n-1 && atN) {
					gap = cfg.InLaneGap / 2 // the port gap beside another end on v
				}
				if math.Max(a.X, b.X) > x-gap+noise && math.Min(a.X, b.X) < x+gap-noise {
					return false
				}
			}
		}
		return true
	}
	var sl [2]float64
	for k, step := range [2]float64{-1, 1} {
		// the face's corners end every side's run of shifts
		for d := step; ok(at.X + d); d += step {
			sl[k] = d
		}
	}
	return sl, sl != [2]float64{}
}

// endsOn reports whether level edge f's end (0 its From end, 1 its To
// end) is on node v.
func endsOn(lv *lgraph.Level, f, end, v int) bool {
	if end == 0 {
		return lv.Edges[f].From == v
	}
	return lv.Edges[f].To == v
}

// congruent reports whether container c lies in a set of congruent
// sibling groups (S12), as a representative, a member or inside one,
// whose levels copy one level: none of their anchors slides, so the
// copies keep their wires alike.
func (n *nesting) congruent(c int) bool {
	for x := c; x > 0; x = n.tree.Containers[x].Parent {
		for _, cg := range n.cgs {
			if slices.Contains(cg.groups(), x) {
				return true
			}
		}
	}
	return false
}

// shifts records, in the text profile, for each anchored end of container
// c's level, the shift its port took from its anchor within its slide (S8,
// Stops), on the child group whose wire inside takes it along (expand).
func (n *nesting) shifts(c int) {
	l := n.levels[c]
	if !n.cfg.Text {
		return
	}
	for le, ed := range l.lv.Edges {
		pts := l.out.Route.Edges[le]
		if len(pts) < 2 {
			continue
		}
		for end, v := range [2]int{ed.From, ed.To} {
			k := l.stands[v].Container
			a := ed.Anchor[end]
			if k < 0 || !a.On {
				continue
			}
			p := pts[0]
			if end == 1 {
				p = pts[len(pts)-1]
			}
			if d := p.X - (l.out.X[v] + a.At); math.Abs(d) > noise {
				n.levels[k].shift[l.carries[le]] = d
			}
		}
	}
}
