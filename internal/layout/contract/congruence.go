package contract

import (
	"math"
	"slices"

	"github.com/oxforge/diago/internal/model"
)

const (
	congruenceTol = 0.01 // C17.1–C17.3: route points, slots, spread tracks
	labelMoveTol  = 0.5  // C17.1: translated label centers on screen
)

// edgeAt returns edge i when it exists and is routed.
func (c *checker) edgeAt(i int) (model.PositionedEdge, bool) {
	if i < 0 || i >= len(c.pg.Edges) || !routed(c.pg.Edges[i]) {
		return model.PositionedEdge{}, false
	}
	return c.pg.Edges[i], true
}

// checkCongruence verifies C17 for every congruence the layout reports:
// member routes and labels are translations of the representative's (C17.1),
// the fan-out falls into one run per group, each entering its own group,
// with the k-th edge of every run at one offset (C17.2), and paired fan-out
// edges share a spread track without crossing each other (C17.3). A check
// without a direction, which knows no spread run, checks only the
// crossings, and reports the pairing skipped, once, when the layout has a
// fan-out of two or more routed edges (a lone edge has nothing to pair).
func (c *checker) checkCongruence() {
	unchecked := false // a fan-out whose pairing was skipped
	for ci, ac := range c.pg.AppliedCongruences {
		c.checkTranslations(ci, ac)
		c.checkSlots(ci, ac)
		unchecked = c.checkFanOut(ci, ac) || unchecked
	}
	if unchecked {
		c.add("C17.3", layoutSubject, "pairing skipped: no direction, from the caller or the layout, to find the spread runs; only the crossings checked")
	}
}

// checkTranslations verifies C17.1 for congruence ci: every member lists
// one edge per representative edge, and each one's route and label are its
// representative's, translated.
func (c *checker) checkTranslations(ci int, ac model.AppliedCongruence) {
	// a text label box lies on whole cells (C14.5), so a label an odd
	// number of cells wider or narrower than its representative's centers
	// half a cell off the translation
	tolX, tolY := labelMoveTol, labelMoveTol
	if c.text() {
		tolX, tolY = c.lim.CellW/2+cellTol, c.lim.CellH/2+cellTol
	}
	for mi, m := range ac.Members {
		var tx, ty float64
		haveT := false
		for k, ri := range ac.RepEdges[:min(len(ac.RepEdges), len(m.Edges))] {
			rep, okR := c.edgeAt(ri)
			mem, okM := c.edgeAt(m.Edges[k])
			if !okR || !okM {
				continue // C2.1 reports an unrouted edge
			}
			if len(rep.Points) != len(mem.Points) {
				c.add("C17.1", mem.ID, "congruence %d: %d route points, representative %s has %d", ci, len(mem.Points), rep.ID, len(rep.Points))
				continue
			}
			if !haveT {
				tx, ty, haveT = mem.Points[0].X-rep.Points[0].X, mem.Points[0].Y-rep.Points[0].Y, true
			}
			for p := range rep.Points {
				if math.Abs(mem.Points[p].X-rep.Points[p].X-tx) > congruenceTol || math.Abs(mem.Points[p].Y-rep.Points[p].Y-ty) > congruenceTol {
					c.add("C17.1", mem.ID, "congruence %d: point %d is not representative %s's point translated by (%.2f,%.2f)", ci, p, rep.ID, tx, ty)
					break
				}
			}
			switch {
			case rep.LabelPos == nil && mem.LabelPos != nil:
				c.add("C17.1", mem.ID, "congruence %d: has a label, representative %s has none", ci, rep.ID)
			case rep.LabelPos != nil && mem.LabelPos == nil:
				c.add("C17.1", mem.ID, "congruence %d: has no label, representative %s has one", ci, rep.ID)
			case rep.LabelPos != nil &&
				(math.Abs(mem.LabelPos.X-rep.LabelPos.X-tx) > tolX || math.Abs(mem.LabelPos.Y-rep.LabelPos.Y-ty) > tolY):
				c.add("C17.1", mem.ID, "congruence %d: label is not representative %s's label translated by (%.2f,%.2f)", ci, rep.ID, tx, ty)
			}
		}
		if len(m.Edges) != len(ac.RepEdges) {
			c.add("C17.1", "", "congruence %d member %d lists %d edges for %d representative edges", ci, mi, len(m.Edges), len(ac.RepEdges))
		}
	}
}

// checkSlots verifies C17.2 for congruence ci: the fan-out falls into one
// run per group the congruence names, each run as long as the others and
// entering its group (checkRuns), and the k-th edge of every run enters
// its node at one offset from the node's top-left corner.
func (c *checker) checkSlots(ci int, ac model.AppliedCongruence) {
	groups := []string{ac.RepGroup}
	for _, m := range ac.Members {
		groups = append(groups, m.Group)
	}
	if len(ac.FanOut)%len(groups) != 0 {
		c.add("C17.2", "", "congruence %d: %d fan-out edges for %d members", ci, len(ac.FanOut), len(groups))
		return
	}
	per := len(ac.FanOut) / len(groups)
	c.checkRuns(ci, ac.FanOut, per, groups)
	type slot struct {
		at   model.Point
		edge string
	}
	ref := make([]*slot, per)
	for k, fi := range ac.FanOut {
		e, ok := c.edgeAt(fi)
		if !ok {
			continue
		}
		n, ok := c.nodes[e.To]
		if !ok {
			continue
		}
		last := e.Points[len(e.Points)-1]
		at := model.Point{X: last.X - (n.X - n.Width/2), Y: last.Y - (n.Y - n.Height/2)}
		j := k % per
		if ref[j] == nil {
			ref[j] = &slot{at, e.ID}
			continue
		}
		if math.Abs(at.X-ref[j].at.X) > congruenceTol || math.Abs(at.Y-ref[j].at.Y) > congruenceTol {
			c.add("C17.2", e.ID, "congruence %d: enters %s at offset (%.2f,%.2f), edge %s at (%.2f,%.2f)", ci, e.To, at.X, at.Y, ref[j].edge, ref[j].at.X, ref[j].at.Y)
		}
	}
}

// checkRuns verifies that each run of per edges of fan, congruence ci's
// fan-out, enters its own group (C17.2): of groups, the ones the
// congruence names, the one holding the run's first head holds every head
// of the run, and no other run enters it.
func (c *checker) checkRuns(ci int, fan []int, per int, groups []string) {
	taken := map[string]int{} // per group, the run that enters it
	for r := 0; r*per < len(fan); r++ {
		g := "" // the run's group, once its first edge finds it
		for _, fi := range fan[r*per : (r+1)*per] {
			if fi < 0 || fi >= len(c.pg.Edges) {
				continue
			}
			e := c.pg.Edges[fi]
			if g != "" {
				if !c.members[g][e.To] {
					c.add("C17.2", e.ID, "congruence %d run %d: enters %s, outside group %s, which its first edge enters", ci, r, e.To, g)
				}
				continue
			}
			i := slices.IndexFunc(groups, func(id string) bool { return c.members[id][e.To] })
			if i < 0 {
				c.add("C17.2", e.ID, "congruence %d run %d: enters %s, in no group the congruence names", ci, r, e.To)
				break
			}
			g = groups[i]
			if prev, ok := taken[g]; ok {
				c.add("C17.2", e.ID, "congruence %d run %d: enters group %s, as run %d does", ci, r, g, prev)
				break
			}
			taken[g] = r
		}
	}
}

// checkFanOut verifies C17.3 for congruence ci, and reports whether it
// skipped, for want of a direction, the pairing of a fan-out of two or
// more routed edges.
func (c *checker) checkFanOut(ci int, ac model.AppliedCongruence) bool {
	n := len(ac.FanOut)
	type run struct {
		edge  string
		track float64
	}
	byRank := map[int][]run{}
	routedEdges := 0
	for i, fi := range ac.FanOut {
		e, ok := c.edgeAt(fi)
		if !ok {
			continue
		}
		routedEdges++
		if c.dir == model.Auto {
			continue
		}
		if track, ok := c.spreadRun(e); ok {
			rank := min(i, n-1-i)
			byRank[rank] = append(byRank[rank], run{e.ID, track})
		}
	}
	for rank := 0; rank < n; rank++ {
		runs := byRank[rank]
		for _, r := range runs[min(1, len(runs)):] {
			if math.Abs(r.track-runs[0].track) > congruenceTol {
				c.add("C17.3", r.edge, "congruence %d pair %d: spread track %.2f, paired edge %s uses %.2f", ci, rank, r.track, runs[0].edge, runs[0].track)
			}
		}
	}
	for a := range ac.FanOut {
		ea, okA := c.edgeAt(ac.FanOut[a])
		for b := a + 1; b < n && okA; b++ {
			eb, okB := c.edgeAt(ac.FanOut[b])
			if !okB {
				continue
			}
			for i := 0; i+1 < len(ea.Points); i++ {
				for j := 0; j+1 < len(eb.Points); j++ {
					if p, ok := crossing(ea.Points[i], ea.Points[i+1], eb.Points[j], eb.Points[j+1]); ok {
						c.add("C17.3", ea.ID, "congruence %d: fan-out crosses edge %s at (%.2f,%.2f)", ci, eb.ID, p.X, p.Y)
					}
				}
			}
		}
	}
	return c.dir == model.Auto && routedEdges >= 2
}

// spreadRun is the track of edge e's spread run (C17.3): its first segment
// across the flow axis that lies beyond, on the flow axis, the box it
// spreads from (spreadFrom); false for a route without one.
func (c *checker) spreadRun(e model.PositionedEdge) (float64, bool) {
	lo, hi, ok := c.spreadFrom(e)
	if !ok {
		return 0, false
	}
	across := c.dir == model.Right || c.dir == model.Left
	for i := 0; i+1 < len(e.Points); i++ {
		p, q := e.Points[i], e.Points[i+1]
		track, runs := p.Y, horizontal(p, q) && !vertical(p, q)
		if across {
			track, runs = p.X, vertical(p, q) && !horizontal(p, q)
		}
		if runs && (track < lo-congruenceTol || track > hi+congruenceTol) {
			return track, true
		}
	}
	return 0, false
}

// spreadFrom is the extent on the flow axis of the box edge e's spread run
// lies beyond (C17.3): its source's box, or, when its source lies in a
// group that does not hold its other end, the outermost such group's box,
// which stands in for the source where the fan spreads (S12); false when
// the source is unknown.
func (c *checker) spreadFrom(e model.PositionedEdge) (lo, hi float64, ok bool) {
	src, ok := c.nodes[e.From]
	if !ok {
		return 0, 0, false
	}
	across := c.dir == model.Right || c.dir == model.Left
	lo, hi = src.Y-src.Height/2, src.Y+src.Height/2
	if across {
		lo, hi = src.X-src.Width/2, src.X+src.Width/2
	}
	// the groups that hold the source are nested, so the outermost of them
	// is the one that reaches farthest on the flow axis
	for _, g := range c.pg.Groups {
		m := c.members[g.ID]
		if !m[e.From] || m[e.To] {
			continue
		}
		glo, ghi := g.Y, g.Y+g.Height
		if across {
			glo, ghi = g.X, g.X+g.Width
		}
		lo, hi = min(lo, glo), max(hi, ghi)
	}
	return lo, hi, true
}
