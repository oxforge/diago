package layered

import (
	"cmp"
	"context"
	"fmt"

	"github.com/oxforge/diago/internal/layout/layered/cycle"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/nest"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// nesting is one graph laid out level by level (S9): the root and one
// level per group, each over its direct children.
type nesting struct {
	g          model.Graph
	cfg        Config
	dir        model.Direction
	sizes      []size.Size
	tree       *nest.Tree
	levels     []*scope           // per container
	flat       []float64          // per node: its cross-axis position in the whole-graph seed (S9); nil without groups
	index      map[string]int     // per node id: its index
	cgs        []congruence       // the congruent sibling groups (S12)
	copies     map[int]copying    // per container whose level copies another's: where from (S12, Rule A)
	titleW     []float64          // per container: the width of the title its box makes room for (S9, S12)
	titleBelow []float64          // per container: the reach of the title band its box makes room for below TitleMid (S9, S12)
	prev       *model.LayoutHints // the previous layout's carrier (S13); nil for a fresh layout
	prevR      map[string]bool    // the edges it reversed that the graph has
	held       holds              // the edges that keep room for their labels (S8, Label room); nil for none
	follow     []int              // per node: the flat partner it follows (S3 and S6, Flat partners; followers), -1 for none; nil for none
	flats      []model.Edge       // the flat edges g leaves out, in edge order: on no level, but a labelled one keeps room for its label between two sibling groups (S9, Flat edges; apart)
}

// scope is one container's level: its nodes stand for its direct
// children and its terminals, its edges carry graph edges.
type scope struct {
	lv       *lgraph.Level
	stands   []nest.Child // per level node: the child it stands for; a terminal's has both indices -1
	carries  []int        // per level edge: the graph edge it carries
	edgeAt   map[int]int  // per graph edge the level carries: its level edge
	nodeAt   map[int]int  // per graph node among the children: its level node
	groupAt  map[int]int  // per child container: its level node
	reversed []bool
	out      *levelLayout

	// After layout, in the level's own frame:
	lo, hi model.Point        // the content's bounds: node boxes and routes
	at     map[int]float64    // per graph edge with a terminal here: the terminal's cross-axis position
	slide  map[int][2]float64 // per graph edge with a terminal here: the shifts its anchor may take along with its wire inside (terminalSlide), in the text profile
	shift  map[int]float64    // per graph edge with a terminal here: the shift its anchor took in the parent level (S8, Stops), which its wire inside takes along
	// A group's box, around its content (S9):
	w, h  float64     // its extents before S4 stretches it in its parent level
	in    model.Point // the content's top-left corner, from the box's
	title [2]float64  // its title's extents in the output frame; zero when untitled
	off   model.Point // after composition: what turns the level's frame into the engine's
	box   [4]float64  // after composition: the box's left, top, width and height in the engine's frame
}

// nested lays g out level by level (S9), anchored on prev when it is not
// nil (S13), keeping room for the labels of the edges held names (S8,
// Label room), each node whose only edges are flat placed beside the
// flat partner it follows (S3 and S6, Flat partners; followers), and
// returns the positioned graph in the engine's top-to-bottom frame,
// labels not yet placed, with its carrier. flats are the flat edges g
// leaves out, in edge order: on no level (S9, Flat edges).
func nested(ctx context.Context, g model.Graph, sizes []size.Size, cfg Config, dir model.Direction, prev *model.LayoutHints, held holds, flats []model.Edge) (*model.PositionedGraph, error) {
	n, err := arrangeNested(ctx, g, sizes, cfg, dir, prev, held, flats)
	if err != nil {
		return nil, err
	}
	pg := n.assemble()
	pg.AppliedCongruences = n.applied(ctx, pg)
	pg.LayoutHints = n.carrier()
	return pg, nil
}

// arrangeNested builds g's levels and orients them top-down, seeds them
// when g has groups, lays them out bottom-up and composes them (S9),
// anchored on prev when it is not nil (S13), each edge held names keeping
// room for its label in every level that carries it (S8, Label room), and
// each node that follows a flat partner among flats (followers) beside it.
func arrangeNested(ctx context.Context, g model.Graph, sizes []size.Size, cfg Config, dir model.Direction, prev *model.LayoutHints, held holds, flats []model.Edge) (*nesting, error) {
	t, err := nest.Build(g)
	if err != nil {
		return nil, fmt.Errorf("layered: %w", err)
	}
	index := nodeIndex(g)
	n := &nesting{g: g, cfg: cfg, dir: dir, sizes: sizes, tree: t, levels: make([]*scope, len(t.Containers)), index: index, prev: prev, held: held, follow: followers(g, t, index, flats), flats: flats}
	n.prevR = n.readPrevious(ctx)
	if len(g.Groups) > 0 {
		if n.flat, err = n.seed(ctx); err != nil {
			return nil, err
		}
	}
	for _, c := range n.preorder(0, nil) {
		n.build(ctx, c)
	}
	n.cgs = n.congruences(ctx)
	n.titleExtents()
	for _, c := range n.postorder(0, nil) {
		if err := n.arrange(ctx, c); err != nil {
			return nil, err
		}
	}
	n.compose(0)
	return n, nil
}

// preorder lists container c and every container inside it, each before
// the containers it holds, children in declaration order.
func (n *nesting) preorder(c int, out []int) []int {
	out = append(out, c)
	for _, ch := range n.tree.Containers[c].Children {
		if ch.Container >= 0 {
			out = n.preorder(ch.Container, out)
		}
	}
	return out
}

// postorder lists container c and every container inside it, each after
// the containers it holds, children in declaration order.
func (n *nesting) postorder(c int, out []int) []int {
	for _, ch := range n.tree.Containers[c].Children {
		if ch.Container >= 0 {
			out = n.postorder(ch.Container, out)
		}
	}
	return append(out, c)
}

// build makes container c's level and orients its edges (S2, S9): its
// direct children in declaration order, a node as level makes it
// (levelNode), its home edges between their representatives, and for
// every edge that crosses c's border a terminal on the first or the last
// row, the side its wire leaves the edge's home representative by. Every
// container above c is built first; nest.Build has checked every edge's
// ends, as level does.
func (n *nesting) build(ctx context.Context, c int) {
	t := n.tree
	across := sideways(n.dir)
	l := &scope{lv: &lgraph.Level{}, edgeAt: map[int]int{}, nodeAt: map[int]int{}, groupAt: map[int]int{}}
	for _, ch := range t.Containers[c].Children {
		v := len(l.lv.Nodes)
		if ch.Node >= 0 {
			l.lv.Nodes = append(l.lv.Nodes, levelNode(n.g.Nodes[ch.Node], n.sizes[ch.Node], across))
			l.nodeAt[ch.Node] = v
		} else {
			l.lv.Nodes = append(l.lv.Nodes, lgraph.Node{ID: n.g.Groups[t.Containers[ch.Container].Group].ID, Shape: model.ShapeRect, Group: true})
			l.groupAt[ch.Container] = v
		}
		l.stands = append(l.stands, ch)
	}
	rep := func(node int) int {
		r := t.Rep(c, node)
		if r.Node >= 0 {
			return l.nodeAt[r.Node]
		}
		return l.groupAt[r.Container]
	}
	index := n.index
	var flips []bool
	for e, ed := range n.g.Edges {
		if t.Home[e] != c {
			continue
		}
		l.edgeAt[e] = len(l.lv.Edges)
		l.lv.Edges = append(l.lv.Edges, lgraph.Edge{ID: ed.ID, From: rep(index[ed.From]), To: rep(index[ed.To]), Room: loopLabelRoom(ed, n.cfg, n.dir), Hold: n.held[ed.ID], TextLabel: textLabel(ed, n.cfg, n.dir)})
		l.carries = append(l.carries, e)
		flips = append(flips, n.prevR[ed.ID])
	}
	for e, ed := range n.g.Edges {
		home := t.Home[e]
		if home == c {
			continue
		}
		for end, id := range [2]string{ed.From, ed.To} {
			node := index[id]
			if !inside(t, c, home, node) {
				continue
			}
			hl := n.levels[home]
			bottom := (end == 0) != hl.reversed[hl.edgeAt[e]]
			term := len(l.lv.Nodes)
			l.lv.Nodes = append(l.lv.Nodes, lgraph.Node{ID: ed.ID + "@" + n.g.Groups[t.Containers[c].Group].ID, Terminal: true, W: n.cfg.DummyWidth})
			l.stands = append(l.stands, nest.Child{Node: -1, Container: -1})
			le := lgraph.Edge{ID: ed.ID, From: rep(node), To: term, TextLabel: textLabel(ed, n.cfg, n.dir)}
			if end == 1 {
				le.From, le.To = term, rep(node)
			}
			l.edgeAt[e] = len(l.lv.Edges)
			l.lv.Edges = append(l.lv.Edges, le)
			l.carries = append(l.carries, e)
			flips = append(flips, (bottom && end == 1) || (!bottom && end == 0))
		}
	}
	if n.follow != nil {
		for node, v := range l.nodeAt {
			if p := n.follow[node]; p >= 0 {
				if l.lv.Follow == nil {
					l.lv.Follow = make([]int, len(l.lv.Nodes))
					for w := range l.lv.Follow {
						l.lv.Follow[w] = -1
					}
				}
				l.lv.Follow[v] = l.nodeAt[p]
			}
		}
		node := func(v int) (int, bool) {
			w, ok := l.nodeAt[v]
			return w, ok
		}
		stand := func(v int) int {
			if !n.within(v, c) {
				return -1
			}
			return rep(v)
		}
		l.lv.FlatEnds = n.flatEnds(l.lv.Follow, node, stand, true)
	}
	l.lv.Apart = n.apart(ctx, c, l)
	l.reversed = cycle.Break(ctx, l.lv, flips)
	n.levels[c] = l
}

// apart returns the room each labelled flat edge whose two ends lie in two
// sibling groups at container c's level, l, keeps for its label between
// them (S9, Flat edges, Room for its label): the label's extent, S1's
// label size in the engine's frame (swapped under RIGHT and LEFT, as S10
// swaps it), across the flow and along it, each plus two label gaps. S7
// keeps the room across between the two groups' boxes when they lie next
// to each other in one layer, and S8 the room along in the channel
// between their layers when they lie in adjacent ones. It records
// flat_label_gap for each; nil for none.
func (n *nesting) apart(ctx context.Context, c int, l *scope) []lgraph.Apart {
	t := n.tree
	var out []lgraph.Apart
	for _, e := range n.flats {
		if e.Label == "" {
			continue
		}
		a, b := n.index[e.From], n.index[e.To]
		if t.Common(t.In[a], t.In[b]) != c {
			continue
		}
		ra, rb := t.Rep(c, a), t.Rep(c, b)
		if ra.Container < 0 || rb.Container < 0 {
			continue
		}
		across, along := size.Label(e.Label, n.cfg.Size)
		if sideways(n.dir) {
			across, along = along, across
		}
		p := lgraph.Apart{A: l.groupAt[ra.Container], B: l.groupAt[rb.Container], Across: across + 2*n.cfg.LabelGap, Along: along + 2*n.cfg.LabelGap}
		layoutdbg.Decision(ctx, "flat_label_gap",
			"phase", "nest", "module", "diago", "spec_ref", "S9",
			"container", n.name(c), "edge", e.ID, "groups", []string{n.name(ra.Container), n.name(rb.Container)},
			"across", p.Across, "along", p.Along)
		out = append(out, p)
	}
	return out
}

// flatEnds lists, in edge order of n.flats, the flat edges at the nodes of
// a level that others follow (follow, per level node), by which S6 chooses
// each follower's side (S6, Flat partners): node gives a graph node's level
// node, false for one the level holds no node for, and stand the level node
// that stands for a graph node, the node itself or the group holding it,
// -1 for one outside the level. Each end's side comes from the
// whole-graph seed (S9) when seeded and the graph has one; nil when no
// node follows one.
func (n *nesting) flatEnds(follow []int, node func(int) (int, bool), stand func(int) int, seeded bool) []lgraph.FlatEnd {
	partner := map[int]bool{}
	for _, p := range follow {
		if p >= 0 {
			partner[p] = true
		}
	}
	if len(partner) == 0 {
		return nil
	}
	var out []lgraph.FlatEnd
	for _, e := range n.flats {
		a, b := n.index[e.From], n.index[e.To]
		for _, end := range [2][2]int{{a, b}, {b, a}} {
			at, ok := node(end[0])
			if !ok || !partner[at] {
				continue
			}
			fe := lgraph.FlatEnd{At: at, Other: stand(end[1])}
			if seeded && n.flat != nil {
				fe.Side = cmp.Compare(n.flat[end[1]], n.flat[end[0]])
			}
			out = append(out, fe)
		}
	}
	return out
}

// followers returns, per node of g, the node it follows (S3, Flat
// partners): for a node that no edge of g touches, not even a self-loop, the
// first other end, in edge order of flats, that lies in the node's own
// container and that an edge of g touches, -1 when none does or for a
// node an edge touches; nil when no node follows one. g's edges are the
// ordinary ones, a node they leave alone is isolated in its level, and
// one they touch is not; flats are the flat edges g leaves out, so a node
// follows a partner of its own level, never one that follows.
func followers(g model.Graph, t *nest.Tree, index map[string]int, flats []model.Edge) []int {
	if len(flats) == 0 {
		return nil
	}
	touched := make([]bool, len(g.Nodes))
	for _, e := range g.Edges {
		touched[index[e.From]], touched[index[e.To]] = true, true
	}
	var out []int
	for _, e := range flats {
		a, b := index[e.From], index[e.To]
		for _, end := range [2][2]int{{a, b}, {b, a}} {
			v, p := end[0], end[1]
			if touched[v] || !touched[p] || t.In[v] != t.In[p] || (out != nil && out[v] >= 0) {
				continue
			}
			if out == nil {
				out = make([]int, len(g.Nodes))
				for w := range out {
					out[w] = -1
				}
			}
			out[v] = p
		}
	}
	return out
}

// inside reports whether node lies inside container c, which lies inside
// the edge's home container but is not it.
func inside(t *nest.Tree, c, home, node int) bool {
	for _, x := range t.Path(home, node) {
		if x == c {
			return true
		}
	}
	return false
}

// arrange lays out container c's level (S2 to S8), or copies the level it
// copies (S12, Rule A), laying it out on its own when it cannot (uncopy):
// its child groups, laid out already, enter as boxes whose ports anchor
// on their terminals, and a group's box then wraps the content in its
// padding and title band. Its level_arranged record logs a group's box
// and the root's content extents (bounds), in the engine's frame.
func (n *nesting) arrange(ctx context.Context, c int) error {
	l := n.levels[c]
	copied := false
	if cp, ok := n.copies[c]; ok {
		out, err := n.copyLevel(c, cp)
		if err != nil {
			n.uncopy(ctx, c, cp, err)
		} else {
			l.out, copied = out, true
			layoutdbg.Decision(ctx, "level_copied",
				"phase", "congruence", "module", "diago", "spec_ref", "S12",
				"container", n.name(c), "from", n.name(cp.from))
		}
	}
	if !copied {
		for v, ch := range l.stands {
			if ch.Container >= 0 {
				l.lv.Nodes[v].W, l.lv.Nodes[v].H = n.levels[ch.Container].w, n.levels[ch.Container].h
			}
		}
		for le := range l.lv.Edges {
			ed := &l.lv.Edges[le]
			for end, v := range [2]int{ed.From, ed.To} {
				ch := l.stands[v]
				if ch.Container < 0 {
					continue
				}
				k := n.levels[ch.Container]
				ed.Anchor[end] = lgraph.Anchor{On: true, At: k.at[l.carries[le]] - k.lo.X + k.in.X - k.w/2, Slide: k.slide[l.carries[le]]}
			}
		}
		out, err := arrangeLevel(ctx, l.lv, l.reversed, n.cfg, n.dir, n.keys(c), n.fans(c), n.scopePrevious(c))
		if err != nil {
			return err
		}
		l.out = out
	}
	l.bounds(n.cfg.Text)
	l.at = map[int]float64{}
	l.slide, l.shift = map[int][2]float64{}, map[int]float64{}
	still := n.cfg.Text && !n.congruent(c)
	for le, ed := range l.lv.Edges {
		pts := l.out.Route.Edges[le]
		switch {
		case l.lv.Nodes[ed.From].Terminal:
			l.at[l.carries[le]] = pts[0].X
		case l.lv.Nodes[ed.To].Terminal:
			l.at[l.carries[le]] = pts[len(pts)-1].X
		default:
			continue
		}
		if still {
			if sl, ok := terminalSlide(l.out, le, n.cfg); ok {
				l.slide[l.carries[le]] = sl
			}
		}
	}
	n.shifts(c)
	// a group's level logs its box; the root's, which has none, its
	// content's extents
	w, h := l.hi.X-l.lo.X, l.hi.Y-l.lo.Y
	if c > 0 {
		n.wrap(ctx, c)
		w, h = l.w, l.h
	}
	layoutdbg.Decision(ctx, "level_arranged",
		"phase", "nest", "module", "diago", "spec_ref", "S9",
		"container", n.name(c), "nodes", len(l.lv.Nodes), "edges", len(l.lv.Edges), "width", w, "height", h)
	return nil
}

func (n *nesting) name(c int) string {
	if c == 0 {
		return ""
	}
	return n.g.Groups[n.tree.Containers[c].Group].ID
}
