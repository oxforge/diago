package route

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg"
)

// assignPorts gives every chain end its x: the out-ends of every node
// first, then the in-ends, so that a bundle of in-ends can follow the
// order of its far ends (S8, Shape ports).
func (r *router) assignPorts(ctx context.Context) {
	g := r.g
	for v := range g.Level.Nodes {
		if r.pinned(v) {
			r.pinnedPorts(ctx, v)
		}
	}
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		head := r.end(e, ports.Head)
		if r.pinned(head) {
			continue
		}
		_, out := r.faces(head)
		r.port[e][ports.Head] = r.x[head] + r.ranks[e][ports.Head].Offset(out)
	}
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		tail := r.end(e, ports.Tail)
		if r.pinned(tail) {
			continue
		}
		in, _ := r.faces(tail)
		r.port[e][ports.Tail] = r.x[tail] + r.ranks[e][ports.Tail].Offset(in)
	}
	r.bundles()
}

// bundles reorders the in-ports of every group of one-hop edges that run
// between the same two nodes so that they follow their out-ports, left to
// right: a two-cycle or a set of parallel edges never crosses itself. When
// the in-ports are anchored on a group's face (S9), the out-ports follow
// them instead, unless those are anchored too or sit on a diamond's or a
// circle's vertices. An edge the replay attaches at a side face is no
// member: that end holds no port, so only real slots are shared out, and
// its other end keeps the slot its side ranks it to (ports.Ranks).
func (r *router) bundles() {
	g := r.g
	type pair struct{ head, tail int }
	var keys []pair
	members := map[pair][]int{}
	for e, chain := range g.Chains {
		if len(chain) != 2 || r.pinned(chain[1]) || r.sideFace(e, ports.Head) || r.sideFace(e, ports.Tail) {
			continue
		}
		k := pair{chain[0], chain[1]}
		if _, ok := members[k]; !ok {
			keys = append(keys, k)
		}
		members[k] = append(members[k], e)
	}
	for _, k := range keys {
		es := members[k]
		if len(es) < 2 {
			continue
		}
		moved, fixed := ports.Tail, ports.Head
		if r.ranks[es[0]][ports.Tail].Anchored {
			moved, fixed = ports.Head, ports.Tail
			if r.ranks[es[0]][ports.Head].Anchored || r.pinned(k.head) {
				continue
			}
		}
		here := make([]float64, len(es))
		for i, e := range es {
			here[i] = r.port[e][moved]
		}
		slices.Sort(here)
		byFar := slices.Clone(es)
		slices.SortStableFunc(byFar, func(a, b int) int {
			return cmp.Or(cmp.Compare(r.port[a][fixed], r.port[b][fixed]), cmp.Compare(a, b))
		})
		for i, e := range byFar {
			r.port[e][moved] = here[i]
		}
	}
}

// pinnedPorts settles every chain end on a diamond or circle v (C8): the
// counter-flow ends claim its side vertices first; a circle's two or more
// forward exits then all take its bottom vertex, a merged fan-out, while
// a diamond's spread over the vertices left, the arriving ends giving way
// where the exits need a side (exitVertices); and every other end takes
// the vertex on its face: the in-vertex for an arrival, the bottom for an
// exit. In replay (Options.Side), every end the first route attached
// takes the side vertex recorded for it, and every other exit the bottom
// (S8). Each exit's vertex is logged.
func (r *router) pinnedPorts(ctx context.Context, v int) {
	g := r.g
	cx := r.x[v]
	var counter []counterEnd
	var exits []ports.Exit
	for e, chain := range g.Chains {
		if len(chain) < 2 {
			continue
		}
		if r.end(e, ports.Head) == v {
			r.port[e][ports.Head] = cx
			if r.reversed(e) {
				counter = append(counter, counterEnd{endRef: endRef{e, ports.Head}, adjacent: r.x[r.adjacent(e, ports.Head)]})
			} else {
				// the port its first hop ends on, its group's anchor on a
				// group (S9), where its column aims
				exits = append(exits, ports.Exit{Edge: e, Toward: r.aim(e)})
			}
		}
		if r.end(e, ports.Tail) == v {
			r.port[e][ports.Tail] = cx
			if r.reversed(e) {
				counter = append(counter, counterEnd{endRef: endRef{e, ports.Tail}, adjacent: r.x[r.adjacent(e, ports.Tail)]})
			}
		}
	}
	var held [2]bool
	for i := range counter {
		c := &counter[i]
		c.side = r.recorded(c.edge, c.which)
		if c.side == ports.Bottom {
			c.side = ports.Left
			if c.adjacent >= cx {
				c.side = ports.Right
			}
			if held[slot(c.side)] && !held[slot(other(c.side))] {
				c.side = other(c.side)
			}
		}
		held[slot(c.side)] = true
	}
	var vertices []ports.Vertex
	switch {
	case r.o.Side != nil:
		vertices = make([]ports.Vertex, len(exits))
		for i, ex := range exits {
			vertices[i] = r.recorded(ex.Edge, ports.Head)
		}
	case len(exits) >= 2 && ports.Merged(r.node(v).Shape):
		vertices = make([]ports.Vertex, len(exits)) // every exit on the bottom vertex
		layoutdbg.Decision(ctx, "exits_merged",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", r.node(v).ID, "exits", len(exits))
	default:
		vertices = r.exitVertices(v, exits, counter)
	}
	for _, c := range counter {
		r.claim(v, c.edge, c.which, c.side)
	}
	for i, ex := range exits {
		layoutdbg.Decision(ctx, "exit_assigned",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", r.node(v).ID, "edge", g.Level.Edges[ex.Edge].ID, "vertex", vertexName(vertices[i]), "toward", ex.Toward,
			"replay", r.o.Side != nil)
		if vertices[i] == ports.Bottom {
			continue
		}
		r.claim(v, ex.Edge, ports.Head, vertices[i])
	}
}

// endRef names a chain end: edge's head or tail (ports.Head, ports.Tail).
type endRef struct{ edge, which int }

// counterEnd is a reversed edge's chain end on a pinned node: its head
// where the edge arrives at the node (the node is its To), its tail where
// it leaves; adjacent is the x of the next vertex along its chain, and
// side the side vertex it takes.
type counterEnd struct {
	endRef
	adjacent float64
	side     ports.Vertex
}

// exitVertices decides which vertex each forward exit of diamond v, or
// the lone exit of circle v, leaves from once its counter-flow ends hold
// their sides (S8, Diamonds and circles): the vertices left (exitsAmong),
// unless that leaves two of its two or three exits on one vertex (C8.5).
// Then two exits clear the side the farther-heading exit heads for (the
// right at the center), even where a leaving end holds it and the other
// side holds none: its arriving ends move to the other side, and the exit
// heading farthest toward it takes it. Three take left, bottom and right,
// sharing each side with the ends there. It moves arriving ends in
// counter.
func (r *router) exitVertices(v int, exits []ports.Exit, counter []counterEnd) []ports.Vertex {
	cx := r.x[v]
	band := math.Max(r.o.Clearance, r.o.Span)
	var held [2]bool
	for _, c := range counter {
		held[slot(c.side)] = true
	}
	vertices := exitsAmong(cx, band, exits, !held[0], !held[1])
	bottom := 0
	for _, vx := range vertices {
		if vx == ports.Bottom {
			bottom++
		}
	}
	switch {
	case len(exits) < 2 || len(exits) > 3 || bottom < 2:
		return vertices
	case len(exits) == 3:
		return ports.Exits(cx, band, exits)
	}
	freed := ports.Left
	if exits[ports.Farther(cx, exits)].Toward >= cx {
		freed = ports.Right
	}
	for i := range counter {
		if counter[i].which == ports.Head && counter[i].side == freed {
			counter[i].side = other(freed)
		}
	}
	return exitsAmong(cx, band, exits, freed == ports.Left, freed == ports.Right)
}

// aim is where exit e's descent wants to run (ports.Toward): the in-port
// of its next node when its first hop ends on one, else the next dummy's
// column.
func (r *router) aim(e int) float64 {
	return ports.Toward(r.g, r.ranks, r.x, e, r.o.Dir, r.o.Text)
}

// columnAim is the x that the side column at edge e's end which runs
// over when that is farther out than Reach (S8, Side attachments). A
// pinned node's forward exit aims over the in-port its first hop ends on,
// or its next dummy (aim). An end on a node with faces of a one-hop edge
// aims over its other end's column when that end attached first, and over
// its anchored port when the other end lies on a group (S9). Every other
// end, a counter-flow end on a pinned node among them, aims over the
// center of its adjacent vertex, in the text profile at the cell a lone
// port takes on a node with faces there, the cell after the center on an
// even face. Ends attach in this order: a pinned
// node's first (assignPorts), then each edge's head before its tail
// (attachRects); so a tail's other end attached first when it attached at
// all, and a head's when it lies on a pinned node.
func (r *router) columnAim(e, which int) float64 {
	if !r.reversed(e) {
		return r.aim(e) // a forward edge attaches only at a pinned node's exit
	}
	if len(r.g.Chains[e]) == 2 && !r.pinned(r.end(e, which)) {
		if peer := r.attach[e][1-which]; peer != nil && (which == ports.Tail || r.pinned(r.end(e, ports.Tail))) {
			return peer.vx
		}
		if r.ranks[e][1-which].Anchored {
			return r.port[e][1-which] // its anchored port on the group (S9)
		}
	}
	adj := r.adjacent(e, which)
	if r.o.Text && !r.g.Dummy(adj) && !r.g.IsGroupOrTerminal(adj) {
		// in the text profile, the cell a lone port takes there (S8, Shape
		// ports and Side attachments), off the cell line an even face's
		// center lies on, where the column, and a port that meets it,
		// would draw in the next cell; on a node grown for a labelled
		// fan's gaps (Span.Gaps), the cell of the spread before
		// Rank.Shift hands them out, half the growth left of where a lone
		// port sits: aiming at that port's own cell cost bends
		in, _ := r.faces(adj)
		return r.x[adj] + in.At(0, 1)
	}
	return r.x[adj]
}

// claim attaches edge e's end at node v's side vertex or face, its column
// aiming over columnAim's x (S8). A pinned node's attachment always
// happens. Until columns settles every column, this one sits where
// columnFor puts it, where the bundles and the ends attached after it read
// it.
func (r *router) claim(v, e, which int, side ports.Vertex) {
	vx, _ := r.columnFor(v, side, r.columnAim(e, which))
	if r.taken[v][slot(side)] == 0 {
		r.taken[v][slot(side)] = e + 1
	}
	r.attach[e][which] = &attachment{side: side, vx: vx}
	r.port[e][which] = vx
}

// exitsAmong decides which vertex each forward exit of a diamond or circle
// leaves from (C8.5) when counter-flow ends may already hold its side
// vertices: with both sides free it is ports.Exits; with one, the exit
// heading farthest toward it takes it (of four or more, every exit heading
// beyond band on its side) and the rest share the bottom; with none, every
// exit leaves from the bottom.
func exitsAmong(cx, band float64, exits []ports.Exit, freeLeft, freeRight bool) []ports.Vertex {
	out := make([]ports.Vertex, len(exits))
	switch {
	case freeLeft && freeRight:
		return ports.Exits(cx, band, exits)
	case !freeLeft && !freeRight, len(exits) < 2:
		return out
	}
	side := ports.Left
	if freeRight {
		side = ports.Right
	}
	if len(exits) >= 4 {
		for i, ex := range exits {
			if ports.Heading(cx, band, ex.Toward) == side {
				out[i] = side
			}
		}
		return out
	}
	best := 0
	for i := 1; i < len(exits); i++ {
		if sign(side)*(exits[i].Toward-exits[best].Toward) > 0 {
			best = i
		}
	}
	out[best] = side
	return out
}

// attachRects moves counter-flow ends on nodes that are not pinned to a
// side face where S8 lets them (S8, Side attachments): the back edge hugs
// the side at mid-height instead of weaving between the forward ports.
// Each end attaches on its own, head first (attachRect), and columnAim
// relies on that order, pinned ends first, for the aim of each column.
// Every column then
// settles in columns, where one that does not keep the row clear stays
// Reach out, the room place kept for it (S7).
func (r *router) attachRects() {
	for e, chain := range r.g.Chains {
		if len(chain) < 2 || !r.reversed(e) {
			continue
		}
		for which := range 2 {
			r.attachRect(e, which)
		}
	}
}

// attachRect attaches counter-flow end which (its head or its tail) of
// edge e at a side face of its node (attachRects), on the side rectSide
// gives it, its column aiming over columnAim's x: none on an end that
// keeps its x (fixedEnd: a pinned node's vertex, an end attached already,
// an anchored port, which lies on a group), on a group or on a terminal,
// nor, in replay, an end the replay does not record at a side face. A
// longer chain's end attaches only when its aim clears the face by Reach;
// no end takes a side that is not usable; and only a recorded end
// attaches where the row blocks its column (columnFor).
func (r *router) attachRect(e, which int) {
	v := r.end(e, which)
	if r.fixedEnd(e, which) || r.g.IsGroupOrTerminal(v) {
		return
	}
	forced := r.sideFace(e, which)
	if r.o.Side != nil && !forced {
		return
	}
	ax := r.columnAim(e, which)
	side := r.rectSide(e, which, ax, forced)
	if !forced && len(r.g.Chains[e]) > 2 && sign(side)*(ax-r.x[v]) < r.node(v).W/2+r.o.Reach {
		return
	}
	if !r.usable(v, side) {
		return
	}
	vx, blocked := r.columnFor(v, side, ax)
	if blocked && !forced {
		return
	}
	r.taken[v][slot(side)] = e + 1
	r.attach[e][which] = &attachment{side: side, vx: vx, rect: true}
	r.port[e][which] = vx
}

// rectSide is the side face that counter-flow end which of edge e takes
// (attachRect): the side the replay records for it (forced), else, on a
// one-hop edge whose other end attached first, that end's side, else the
// side ax, where its column aims (columnAim), lies on; a one-hop edge's
// end whose other end has not attached takes the other side where that
// one is not usable, for itself or, while the other side is, for its
// other end, which takes its side.
func (r *router) rectSide(e, which int, ax float64, forced bool) ports.Vertex {
	one := len(r.g.Chains[e]) == 2
	peer := r.attach[e][1-which]
	side := ports.Left
	switch {
	case forced:
		side = r.o.Side[e][which]
	case one && peer != nil:
		side = peer.side
	case ax > r.x[r.end(e, which)]:
		side = ports.Right
	}
	if !forced && one && peer == nil {
		self, far := r.end(e, which), r.end(e, 1-which)
		if !r.usable(self, side) || !r.usable(far, side) && r.usable(far, other(side)) {
			side = other(side)
		}
	}
	return side
}

// loopSides picks the vertex every self-loop on a diamond or circle
// leaves from and the column it rises along (ports.Loops, S8): a side
// vertex, the right one unless another end or a loop before it holds it
// and the left one is free, a loop on a vertex a loop before it leaves
// nesting outside that loop; from the third loop on, unless ends hold
// both side vertices, the out-vertex, rising beside the first loop's side
// vertex. Each column outside another runs a step beyond it, InLaneGap or
// the room of a labelled loop with another inside it (ports.LoopStep).
func (r *router) loopSides() {
	for v, es := range r.loops {
		if !r.pinned(v) {
			continue
		}
		held := [2]bool{r.taken[v][0] != 0, r.taken[v][1] != 0}
		for j, l := range ports.Loops(held, r.rooms[v], r.o.Reach, r.o.InLaneGap) {
			e := es[j]
			if l.At != ports.Bottom && r.taken[v][slot(l.At)] == 0 {
				r.taken[v][slot(l.At)] = e + 1
			}
			k := slot(l.Rise)
			r.loopReach[v][k] = max(r.loopReach[v][k], l.Out)
			r.loopAt = append(r.loopAt, loopJog{edge: e, node: v, side: l.At, sx: r.vertexX(v, l.Rise) + sign(l.Rise)*l.Out})
		}
	}
}

// sideFace reports whether the replay attaches edge e's end at a side face
// of a node with faces (Options.Side): the end takes no slot there, so it
// holds no port (S8).
func (r *router) sideFace(e, which int) bool {
	return r.recorded(e, which) != ports.Bottom && !r.pinned(r.end(e, which))
}

// recorded is the side the replay attaches edge e's end at (Options.Side),
// ports.Bottom for none or outside a replay.
func (r *router) recorded(e, which int) ports.Vertex {
	if r.o.Side == nil {
		return ports.Bottom
	}
	return r.o.Side[e][which]
}

// end is the vertex edge e's chain end which sits on: its head or its tail.
func (r *router) end(e, which int) int {
	chain := r.g.Chains[e]
	if which == ports.Tail {
		return chain[len(chain)-1]
	}
	return chain[0]
}

// adjacent is the vertex next to edge e's chain end which along its
// chain: the second for its head, the one before last for its tail.
func (r *router) adjacent(e, which int) int {
	chain := r.g.Chains[e]
	if which == ports.Tail {
		return chain[len(chain)-2]
	}
	return chain[1]
}

func slot(side ports.Vertex) int {
	if side == ports.Right {
		return 1
	}
	return 0
}

func other(side ports.Vertex) ports.Vertex {
	if side == ports.Right {
		return ports.Left
	}
	return ports.Right
}

func sign(side ports.Vertex) float64 {
	if side == ports.Left {
		return -1
	}
	return 1
}
