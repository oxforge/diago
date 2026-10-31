package flat

import (
	"math"
	"slices"
	"sort"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/model"
)

// candidate is a route tried for the flat edge: its points from A to B,
// and the face each end lies on (a pinned node's vertex).
type candidate struct {
	pts      []model.Point
	from, to ports.Face
}

// The candidates below each call try with their positions in order,
// until try ends the walk (returns true: S9, Flat edges, Choice), and
// return why the candidate does not apply when they have no position (S9,
// Flat edges); the Z refuses the positions its terminal runs do not reach
// with refuse instead.

// facing returns A's and B's facing side faces when their boxes are
// disjoint on x: the right face of the one on the left, the left face of
// the other.
func (s *scene) facing() (fa, fb ports.Face, ok bool) {
	a, b := s.box(s.a), s.box(s.b)
	switch {
	case a.r <= b.l+noise:
		return ports.FaceRight, ports.FaceLeft, true
	case b.r <= a.l+noise:
		return ports.FaceLeft, ports.FaceRight, true
	}
	return 0, 0, false
}

// straight tries one run between A's and B's facing side faces at each y
// their side ports' ranges share, from the middle of the shorter range
// (A's on a tie), moved into the other when it lies outside.
func (s *scene) straight(try func(candidate) bool) string {
	fa, fb, ok := s.facing()
	if !ok {
		return "not side by side"
	}
	aLo, aHi := s.sideRange(s.a, fa)
	bLo, bHi := s.sideRange(s.b, fb)
	start := (aLo + aHi) / 2
	if bHi-bLo < aHi-aLo {
		start = (bLo + bHi) / 2
	}
	ys := ladder(max(aLo, bLo), min(aHi, bHi), start, s.o.TrackGap.Y, s.o.Text)
	if len(ys) == 0 {
		return "no side port on both"
	}
	for _, y := range ys {
		if try(candidate{pts: []model.Point{s.sidePoint(s.a, fa, y), s.sidePoint(s.b, fb, y)}, from: fa, to: fb}) {
			break
		}
	}
	return ""
}

// along tries one run along the flow between two stacked nodes' facing
// faces, the upper one's bottom and the lower one's top, at each x their
// columns' ranges share, from the middle of the shorter range (A's on a
// tie), moved into the other when it lies outside. A diamond or a circle
// joins it at its top or bottom vertex.
func (s *scene) along(try func(candidate) bool) string {
	a, b := s.box(s.a), s.box(s.b)
	var fa, fb ports.Face
	switch {
	case a.b <= b.t+noise: // B lies below A
		fa, fb = ports.FaceOut, ports.FaceIn
	case b.b <= a.t+noise:
		fa, fb = ports.FaceIn, ports.FaceOut
	default:
		return "not stacked"
	}
	aLo, aHi := s.faceRange(s.a, fa)
	bLo, bHi := s.faceRange(s.b, fb)
	start := (aLo + aHi) / 2
	if bHi-bLo < aHi-aLo {
		start = (bLo + bHi) / 2
	}
	xs := ladder(max(aLo, bLo), min(aHi, bHi), start, s.o.TrackGap.X, s.o.Text)
	if len(xs) == 0 {
		return "no column on both"
	}
	for _, x := range xs {
		if try(candidate{pts: []model.Point{s.facePoint(s.a, fa, x), s.facePoint(s.b, fb, x)}, from: fa, to: fb}) {
			break
		}
	}
	return ""
}

// z tries a route out of A's facing side face, along one cross run in the
// gap between the two boxes, into B's facing side face: A's side port,
// then, for each, B's, then, for each pair at least the node clearance
// apart on the flow axis (a nearer pair's cross run would be a micro-jog,
// Q2), the cross run's x over the gap less the stub beside each box. Each
// side port's terminal run is checked against the boxes once, before the
// pairs (reach): a position whose cross run one of its two terminal runs
// does not reach is refused with no check of its own (refuse), a pair's
// positions all at once when its runs share no x.
func (s *scene) z(try func(candidate) bool, refuse func(candidate, int)) string {
	fa, fb, ok := s.facing()
	if !ok {
		return "not side by side"
	}
	a, b := s.box(s.a), s.box(s.b)
	lo, hi := a.r+s.o.Stub.X, b.l-s.o.Stub.X
	if fa == ports.FaceLeft {
		lo, hi = b.r+s.o.Stub.X, a.l-s.o.Stub.X
	}
	xs := ladder(lo, hi, (lo+hi)/2, s.o.TrackGap.X, s.o.Text)
	if len(xs) == 0 {
		return "no room for the cross run"
	}
	asc := slices.Sorted(slices.Values(xs))
	aLo, aHi := s.sideRange(s.a, fa)
	bLo, bHi := s.sideRange(s.b, fb)
	ybs := ladder(bLo, bHi, (bLo+bHi)/2, s.o.TrackGap.Y, s.o.Text)
	bReach := make([][2]float64, len(ybs))
	for j, yb := range ybs {
		bReach[j][0], bReach[j][1] = s.reach(s.b, fb, yb, asc)
	}
	yielded := false
	for _, ya := range ladder(aLo, aHi, (aLo+aHi)/2, s.o.TrackGap.Y, s.o.Text) {
		aFrom, aTo := s.reach(s.a, fa, ya, asc)
		for j, yb := range ybs {
			if math.Abs(yb-ya) < s.o.Clearance.Y-noise {
				continue
			}
			yielded = true
			at := func(x float64) candidate {
				pts := []model.Point{s.sidePoint(s.a, fa, ya), {X: x, Y: ya}, {X: x, Y: yb}, s.sidePoint(s.b, fb, yb)}
				return candidate{pts: pts, from: fa, to: fb}
			}
			from, to := max(aFrom, bReach[j][0]), min(aTo, bReach[j][1])
			if from > to {
				refuse(at(xs[0]), len(xs))
				continue
			}
			for _, x := range xs {
				if x < from || x > to {
					refuse(at(x), 1)
					continue
				}
				if try(at(x)) {
					return ""
				}
			}
		}
	}
	if !yielded {
		return "no side ports a clearance apart"
	}
	return ""
}

// reach returns the stretch [lo, hi] of a Z's cross-run xs asc, sorted
// from left to right, that the terminal run between node n's side port at
// y on its side face f and the cross run reaches without breaking C4, C5,
// C6.1 or C6.2 (obstacles), or lo > hi when it reaches none. A run that
// breaks one of them still breaks it grown longer, so it reaches the xs
// nearest n up to the first it does not, found by bisection (S9, Flat
// edges).
func (s *scene) reach(n int, f ports.Face, y float64, asc []float64) (lo, hi float64) {
	p := s.sidePoint(n, f, y)
	out := func(i int) float64 { return asc[i] } // the i-th x out from n, rightward from its right face
	if f == ports.FaceLeft {
		out = func(i int) float64 { return asc[len(asc)-1-i] }
	}
	run := func(x float64) []model.Point { return []model.Point{p, {X: x, Y: y}} }
	if n == s.b {
		run = func(x float64) []model.Point { return []model.Point{{X: x, Y: y}, p} } // B's run ends the route
	}
	k := sort.Search(len(asc), func(i int) bool { return s.obstacles(run(out(i)), n, n) != "" })
	switch {
	case k == 0:
		return math.Inf(1), math.Inf(-1)
	case f == ports.FaceLeft:
		return asc[len(asc)-k], asc[len(asc)-1]
	}
	return asc[0], asc[k-1]
}

// l tries a route between a side face of one node and the facing face of
// the other (the lower one's top, the upper one's bottom) when their
// boxes are disjoint on y: first out of A's side face into B's facing
// face, then out of B's into A's, the route always from A to B. Of the
// side node's two faces, the one toward the middle of the other's facing
// face comes first (the right one on a tie); on each, its side port, then,
// for each, the column on the facing face, at least the stub beyond the
// side node's box.
func (s *scene) l(try func(candidate) bool) string {
	a, b := s.box(s.a), s.box(s.b)
	below := a.b <= b.t+noise // B lies below A
	if !below && b.b > a.t+noise {
		return "not stacked"
	}
	yielded := false
	for _, fromA := range []bool{true, false} {
		sn, tn := s.a, s.b // the side node and the node whose facing face the column ends on
		if !fromA {
			sn, tn = s.b, s.a
		}
		tf := ports.FaceOut
		if below == fromA { // tn lies below sn
			tf = ports.FaceIn
		}
		cLo, cHi := s.faceRange(tn, tf)
		mid := (cLo + cHi) / 2
		cols := ladder(cLo, cHi, mid, s.o.TrackGap.X, s.o.Text)
		sb := s.box(sn)
		faces := []ports.Face{ports.FaceRight, ports.FaceLeft}
		if mid < s.pg.Nodes[sn].X-noise {
			faces[0], faces[1] = faces[1], faces[0]
		}
		for _, sf := range faces {
			yLo, yHi := s.sideRange(sn, sf)
			for _, y := range ladder(yLo, yHi, (yLo+yHi)/2, s.o.TrackGap.Y, s.o.Text) {
				for _, x := range cols {
					if (sf == ports.FaceRight && x < sb.r+s.o.Stub.X-noise) || (sf == ports.FaceLeft && x > sb.l-s.o.Stub.X+noise) {
						continue
					}
					yielded = true
					side, corner, end := s.sidePoint(sn, sf, y), model.Point{X: x, Y: y}, s.facePoint(tn, tf, x)
					c := candidate{pts: []model.Point{side, corner, end}, from: sf, to: tf}
					if !fromA {
						c = candidate{pts: []model.Point{end, corner, side}, from: tf, to: sf}
					}
					if try(c) {
						return ""
					}
				}
			}
		}
	}
	if !yielded {
		return "no column beyond the side node"
	}
	return ""
}

// ladder lists the positions of the range [lo, hi] from start outward by
// step, the lower before the higher at each step (S9, Flat edges): so of
// two positions as far from the start, the upper or the left one comes
// first. On cells (the text profile) the positions are the middles of the
// whole cells inside the range, from the middle of the cell start falls
// in, and step is whole cells. A start outside the range moves onto its
// nearest end. An empty range has no positions.
func ladder(lo, hi, start, step float64, cells bool) []float64 {
	if cells {
		lo, hi, start = math.Ceil(lo-0.5)+0.5, math.Floor(hi-0.5)+0.5, math.Floor(start)+0.5
	}
	if hi < lo-noise {
		return nil
	}
	start = min(max(start, lo), hi)
	out := []float64{start}
	if step <= 0 {
		return out
	}
	for k := 1; ; k++ {
		d := float64(k) * step
		in := false
		if start-d >= lo-noise {
			out = append(out, start-d)
			in = true
		}
		if start+d <= hi+noise {
			out = append(out, start+d)
			in = true
		}
		if !in {
			return out
		}
	}
}
