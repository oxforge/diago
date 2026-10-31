package layered

import (
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/labels"
	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// bounds sets the level's content bounds: every node box and every route
// point, and in the text profile the whole cells around them.
func (l *scope) bounds(text bool) {
	lo := model.Point{X: math.Inf(1), Y: math.Inf(1)}
	hi := model.Point{X: math.Inf(-1), Y: math.Inf(-1)}
	add := func(x0, y0, x1, y1 float64) {
		lo.X, lo.Y = math.Min(lo.X, x0), math.Min(lo.Y, y0)
		hi.X, hi.Y = math.Max(hi.X, x1), math.Max(hi.Y, y1)
	}
	out := l.out
	for v, nd := range out.Level.Nodes {
		if nd.Terminal {
			continue
		}
		top := out.Route.RowTop[out.Layers[v]]
		add(out.X[v]-nd.W/2, top, out.X[v]+nd.W/2, top+nd.H)
	}
	for _, pts := range out.Route.Edges {
		for _, p := range pts {
			add(p.X, p.Y, p.X, p.Y)
		}
	}
	if math.IsInf(lo.X, 1) {
		lo, hi = model.Point{}, model.Point{}
	}
	if text {
		lo.X, lo.Y, hi.X, hi.Y = math.Floor(lo.X), math.Floor(lo.Y), math.Ceil(hi.X), math.Ceil(hi.Y)
	}
	l.lo, l.hi = lo, hi
}

// wrap sizes group container c's box around its content (S9): GroupPadX
// beside it, GroupPadY below it, and above it the larger of GroupPadY and,
// titled, the title band: TitleMid − h/(2n) + h + TitleGap for a title h
// tall of n lines, its first line centered TitleMid below the top side,
// the others below it and TitleGap under the last (titleReach); all in the
// output frame, turned into the engine's by the direction. A container
// that holds anything adds HeadRow to GroupPadY, so that in text under
// DOWN and UP a head entering through the top or bottom side keeps a row
// between its face and the frame. A title wider than the content widens
// the box, the content centered; where the wires crossing the band's side
// leave the title no free spot, the box grows along the band (titleRoom).
// Among the containers that copy one level (S12), the band reaches as
// deep as the deepest of theirs (titleBelow) and the width makes room for
// the widest title (titleW); each keeps its own title's extents.
func (n *nesting) wrap(ctx context.Context, c int) {
	l, cfg := n.levels[c], n.cfg
	gr := n.g.Groups[n.tree.Containers[c].Group]
	padY := cfg.GroupPadY
	if len(n.tree.Containers[c].Children) > 0 {
		padY += cfg.HeadRow
	}
	top := padY
	if gr.Label != "" {
		w, h := size.Title(gr.Label, cfg.Size)
		l.title = [2]float64{w, h}
		top = max(top, cfg.TitleMid+n.titleBelow[c]+cfg.TitleGap)
	}
	side, bottom := cfg.GroupPadX, padY
	// left, top, right, bottom in the engine's frame
	pad := [4]float64{side, top, side, bottom}
	switch n.dir {
	case model.Up:
		pad = [4]float64{side, bottom, side, top}
	case model.Right, model.Left:
		pad = [4]float64{top, side, bottom, side}
	}
	l.w = l.hi.X - l.lo.X + pad[0] + pad[2]
	l.h = l.hi.Y - l.lo.Y + pad[1] + pad[3]
	l.in = model.Point{X: pad[0], Y: pad[1]}
	need := 2*cfg.TitleInset + n.titleW[c]
	if gr.Label == "" {
		need = 0
	}
	slack := func(have float64) float64 {
		if cfg.Text {
			return math.Floor((need - have) / 2)
		}
		return (need - have) / 2
	}
	if sideways(n.dir) {
		if l.h < need {
			l.in.Y += slack(l.h)
			l.h = need
		}
	} else if l.w < need {
		l.in.X += slack(l.w)
		l.w = need
	}
	if gr.Label != "" {
		n.titleRoom(ctx, c)
	}
}

// titleRoom keeps container c's title a free span in its band, on screen
// (S9, Title room). Under DOWN and UP the band lies on the side the
// level's first or last row of terminals lies on (the output's top), and
// each terminal there is a wire crossing the band, where it blocks the
// title as S10 blocks it (labels.Fit). When those crossings leave the
// title no free spot, the content moves along the band and the box grows
// by the least that frees one: either the content moves right until its
// first crossing keeps the label gap from a title in the left slot, or
// it moves left as far as it needs, at most to its padding, and the box
// grows until its last crossing keeps the gap from a title in the right
// slot; the one that grows the box less, the left on a tie. Nothing
// grows under RIGHT and LEFT, where no terminal lies on the band's side,
// for an empty group, which has no row, nor in the text profile, where a
// moved crossing can cost the wire through it its straight run. It
// records title_room.
func (n *nesting) titleRoom(ctx context.Context, c int) {
	l, cfg := n.levels[c], n.cfg
	if sideways(n.dir) || cfg.Text || len(l.out.Layers) == 0 {
		return
	}
	row := 0
	if n.dir == model.Up {
		row = slices.Max(l.out.Layers)
	}
	var cross []float64 // the crossings, from the content's left side
	for le, ed := range l.lv.Edges {
		for _, v := range [2]int{ed.From, ed.To} {
			if l.lv.Nodes[v].Terminal && l.out.Layers[v] == row {
				cross = append(cross, l.at[l.carries[le]]-l.lo.X)
			}
		}
	}
	if len(cross) == 0 {
		return
	}
	id := n.name(c)
	o := labels.TitleOptions{Inset: cfg.TitleInset, Gap: cfg.LabelGap}
	band := func(in, w float64) labels.Band {
		b := labels.Band{ID: id, Width: w, Title: n.titleW[c]}
		for _, x := range cross {
			b.Blocked = append(b.Blocked, labels.Span{Lo: x + in, Hi: x + in})
		}
		return b
	}
	if _, ok := labels.Fit(band(l.in.X, l.w), o); ok {
		return
	}
	first, last := slices.Min(cross), slices.Max(cross)
	cw, title, pad := l.hi.X-l.lo.X, n.titleW[c], cfg.GroupPadX
	reach := cfg.TitleInset + title + cfg.LabelGap // a slot's title and its gap, from its side
	inL := max(l.in.X, reach-first)
	wL := max(l.w, inL+cw+pad)
	inR := min(l.in.X, max(pad, l.w-reach-last))
	wR := max(l.w, inR+last+reach, inR+cw+pad)
	in, w, side := inL, wL, "left"
	if wR < wL-noise {
		in, w, side = inR, wR, "right"
	}
	_, ok := labels.Fit(band(in, w), o)
	layoutdbg.Decision(ctx, "title_room",
		"phase", "nest", "module", "diago", "spec_ref", "S9",
		"group", id, "crossings", len(cross), "grow_left", wL-l.w, "grow_right", wR-l.w,
		"side", side, "grow", w-l.w, "move", in-l.in.X, "free", ok)
	l.in.X, l.w = in, w
}

// compose turns container c's level, and every level inside it, into the
// engine's frame (S9): the root's frame is the engine's, and a child
// group's content sits inside its box, centered on the flow axis when S4
// stretched the box.
func (n *nesting) compose(c int) {
	l := n.levels[c]
	for v, ch := range l.stands {
		k := ch.Container
		if k < 0 {
			continue
		}
		nd := l.out.Level.Nodes[v]
		left := l.out.X[v] - nd.W/2 + l.off.X
		top := l.out.Route.RowTop[l.out.Layers[v]] + l.off.Y
		kl := n.levels[k]
		stretch := (nd.H - kl.h) / 2
		if n.cfg.Text {
			stretch = math.Floor(stretch)
		}
		kl.box = [4]float64{left, top, nd.W, nd.H}
		kl.off = model.Point{X: left + kl.in.X - kl.lo.X, Y: top + kl.in.Y + stretch - kl.lo.Y}
		n.compose(k)
	}
}

// assemble builds the positioned graph in the engine's frame: every node
// from its container's level, every group's box, and every edge's route
// joined across the borders it crosses.
func (n *nesting) assemble() *model.PositionedGraph {
	g, t := n.g, n.tree
	pg := &model.PositionedGraph{
		Nodes:  make([]model.PositionedNode, len(g.Nodes)),
		Edges:  make([]model.PositionedEdge, len(g.Edges)),
		Groups: make([]model.PositionedGroup, len(g.Groups)),
	}
	for i, nd := range g.Nodes {
		l := n.levels[t.In[i]]
		v := l.nodeAt[i]
		ln := l.out.Level.Nodes[v]
		pg.Nodes[i] = model.PositionedNode{
			ID: nd.ID, Label: nd.Label, Lines: n.sizes[i].Lines, Shape: nd.Shape, Color: nd.Color,
			X: l.out.X[v] + l.off.X, Y: l.out.Route.RowTop[l.out.Layers[v]] + ln.H/2 + l.off.Y,
			Width: ln.W, Height: ln.H, Members: n.sizes[i].Members,
		}
	}
	for i, gr := range g.Groups {
		l := n.levels[i+1]
		pg.Groups[i] = model.PositionedGroup{
			ID: gr.ID, Label: gr.Label, X: l.box[0], Y: l.box[1], Width: l.box[2], Height: l.box[3],
			Contains: gr.Contains, Children: gr.Children, Depth: gr.Depth, Color: gr.Color,
			LabelWidth: l.title[0], LabelHeight: l.title[1],
		}
		if pg.Groups[i].Contains == nil {
			pg.Groups[i].Contains = []string{}
		}
		if pg.Groups[i].Children == nil {
			pg.Groups[i].Children = []string{}
		}
	}
	for i, e := range g.Edges {
		home := n.levels[t.Home[i]]
		pg.Edges[i] = positionedEdge(e)
		pg.Edges[i].Points = simplify(n.expand(t.Home[i], home.edgeAt[i]))
	}
	return pg
}

// positionedEdge is edge e as the positioned graph carries it, not routed
// yet: its fields, and its cardinalities without their boxes.
func positionedEdge(e model.Edge) model.PositionedEdge {
	pe := model.PositionedEdge{
		ID: e.ID, From: e.From, To: e.To, Label: e.Label, Style: e.Style, Direction: e.Direction,
		Color: e.Color, Relation: e.Relation, Directed: e.Directed,
	}
	if e.FromCard != "" {
		pe.FromCard = &model.EndLabel{Text: e.FromCard}
	}
	if e.ToCard != "" {
		pe.ToCard = &model.EndLabel{Text: e.ToCard}
	}
	return pe
}

// expand is level edge le of container c's route in the engine's frame,
// continued into every child group it anchors on, to the real nodes.
func (n *nesting) expand(c, le int) []model.Point {
	l := n.levels[c]
	ed := l.lv.Edges[le]
	ge := l.carries[le]
	var pts []model.Point
	join := func(more []model.Point) { pts = append(pts, more...) }
	if k := l.stands[ed.From].Container; k >= 0 {
		join(n.expand(k, n.levels[k].edgeAt[ge]))
	}
	own := make([]model.Point, len(l.out.Route.Edges[le]))
	d := l.shift[ge]
	for i, p := range l.out.Route.Edges[le] {
		own[i] = model.Point{X: p.X + l.off.X + d, Y: p.Y + l.off.Y}
	}
	join(own)
	if k := l.stands[ed.To].Container; k >= 0 {
		join(n.expand(k, n.levels[k].edgeAt[ge]))
	}
	return pts
}

// simplify joins a route's pieces (S9, Joined routes): it snaps a
// coordinate within a millionth of a unit of the previous point's to its
// value, once, then drops repeated points and the middle of three
// collinear ones as the router does within a level (S8): the two sides of
// a border, and two anchored ports on one column, compute one x along
// different sums. Last it drops every jog C3 reads as a repeated point
// (dropJogs), and what that leaves repeated or collinear.
func simplify(pts []model.Point) []model.Point {
	for i := 1; i < len(pts); i++ {
		if math.Abs(pts[i].X-pts[i-1].X) < noise {
			pts[i].X = pts[i-1].X
		}
		if math.Abs(pts[i].Y-pts[i-1].Y) < noise {
			pts[i].Y = pts[i-1].Y
		}
	}
	out := route.Simplify(pts)
	if dropJogs(out) {
		out = route.Simplify(out)
	}
	return out
}

// jogTol is C3's tolerance (C0): a segment no longer than it on either
// axis is a repeated point to C3.
const jogTol = 0.01

// dropJogs drops, in place, every segment of pts no longer than jogTol on
// either axis, a jog S8's stops keep, however short, against an end that
// never moves when two levels compute one x along different sums (S8,
// Stops): the point after it takes the coordinates of the point before it,
// and so does, on each axis it moves along, every next point that shares
// its old coordinate there, the run it starts, which so stays straight. It
// reports whether it moved a point; the jog is then a repeated point.
func dropJogs(pts []model.Point) bool {
	moved := false
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if b == a || math.Abs(b.X-a.X) > jogTol || math.Abs(b.Y-a.Y) > jogTol {
			continue
		}
		for j := i; j < len(pts) && pts[j].X == b.X; j++ {
			pts[j].X = a.X
		}
		for j := i; j < len(pts) && pts[j].Y == b.Y; j++ {
			pts[j].Y = a.Y
		}
		moved = true
	}
	return moved
}
