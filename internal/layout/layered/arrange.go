package layered

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/oxforge/diago/internal/layout/layered/equalize"
	"github.com/oxforge/diago/internal/layout/layered/frame"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/order"
	"github.com/oxforge/diago/internal/layout/layered/place"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layout/layered/rank"
	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// levelLayout is one level laid out through routing (S3 to S8), in the
// level's own top-to-bottom frame.
type levelLayout struct {
	Level  *lgraph.Level // with equalized extents (S4)
	Layers []int
	Graph  *lgraph.Graph
	X      []float64
	Route  *route.Result
	Fans   [][]int // the fans route was handed, whose spread runs it pairs (S8; S12, Rule C): per fan, its level edges; nil for none and for a copied level
}

// arrangeLevel runs S3 to S8 over lv, whose edges reversed orients (S2):
// the room self-loops and crowded faces need, the layers, equalized extents,
// the layered graph, its order, the placement and the routes, place and
// route a second time when the router attaches an end at a side. A
// non-nil seed gives each level node's position in the whole-graph seed
// (S9), which orders the layers before S6; fans are the level's
// congruence fans, and route pairs the spread runs of those whose groups
// sit in one layer (oneLayer; S12, Rule C), which the result keeps
// (Fans); sourceFans are the fans of the sets whose source this level's
// group stands in for (S12, Rule C), whose terminals keep the distance
// between the source's ports (S7); a non-nil pv is the level's slice of
// a previous layout (S13).
func arrangeLevel(ctx context.Context, lv *lgraph.Level, reversed []bool, cfg Config, dir model.Direction, sd *seeding, fans []levelFan, sourceFans [][]int, pv *prevScope) (*levelLayout, error) {
	pl, err := planLevel(ctx, lv, reversed, cfg, dir, sd, pv)
	if err != nil {
		return nil, err
	}
	pl.place.Fans = sourceFans
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("layered: %w", err)
	}
	pl.route.Fans = oneLayer(fans, pl.Layers)
	pl.Fans = pl.route.Fans
	if err := pass(ctx, pl); err != nil {
		return nil, err
	}
	if cfg.Text {
		// A node grows for a corner end where it stands (S8, Room); one
		// that its row keeps from it grows before placement, once at each
		// corner, and the level is placed and routed again, up to
		// roomPasses times.
		sources := fanSources(pl.Level, pl.route.Fans)
		blocked := roomCorners(ctx, &pl.levelLayout, cfg, sources)
		before := make([][2]bool, len(pl.Level.Nodes))
		for range roomPasses {
			if !growBefore(ctx, pl.Graph, blocked, cfg, sources, before) {
				break
			}
			if err := pass(ctx, pl); err != nil {
				return nil, err
			}
			blocked = roomCorners(ctx, &pl.levelLayout, cfg, sources)
		}
	}
	return &pl.levelLayout, nil
}

// roomPasses is how many times at most a text level is placed and routed
// again for the nodes its rows keep from growing for a corner end where
// they stand (S8, Room): a count, unit-free (S0).
const roomPasses = 3

// pass places and routes pl's level, a second time when the router
// attaches an end at a side (S7, S8).
func pass(ctx context.Context, pl *plan) error {
	lg, po, ro := pl.Graph, pl.place, pl.route
	x := place.Place(ctx, lg, po)
	routed := route.Route(ctx, lg, x, ro)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("layered: %w", err)
	}
	if anySide(routed.Side) {
		po.Side, ro.Side = routed.Side, routed.Side
		if pl.text != nil {
			// the ends attached at a side hold no slot: the gaps are the
			// face's ends' alone (S8, Shape ports)
			fanGaps(ctx, lg, *pl.text, routed.Side)
		}
		x = place.Place(ctx, lg, po)
		routed = route.Route(ctx, lg, x, ro)
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("layered: %w", err)
		}
	}
	pl.X, pl.Route = x, routed
	return nil
}

// plan is a level through S6, with the options S7 and S8 take.
type plan struct {
	levelLayout
	place place.Options
	route route.Options
	text  *Config // the text profile's Config, for its labelled fans' gaps (S8, Shape ports); nil on screen
}

// planLevel runs S3 to S6 over lv: the room self-loops and crowded faces
// need, the layers with the isolated nodes placed, equalized extents, the
// layered graph with its corridors seated (S5) and its order, anchored on
// pv when it is not nil (S13): its layers, aligned, where the level allows
// them, its order as the seed, each slot on the layer its row's kept
// nodes held, and when it seeds any vertex an anchored order (S6: the
// anchored sweep budget and no loop transposition).
func planLevel(ctx context.Context, lv *lgraph.Level, reversed []bool, cfg Config, dir model.Direction, sd *seeding, pv *prevScope) (*plan, error) {
	loopRoom(ctx, lv, cfg)
	faceRoom(ctx, lv, reversed, cfg, dir)
	var previous []int
	if pv != nil {
		previous = pv.layers(lv)
	}
	layers, kept := rank.Layer(ctx, lv, reversed, previous, rank.Room{Gap: cfg.NodeGap, Dummy: cfg.DummyWidth})
	// A stretched parallelogram widens by its slant's gain at each end, so
	// the stretch its top and bottom edges share, its faces' usable span
	// (S8), keeps its width.
	slant := 0.0
	if !cfg.Text && (dir == model.Down || dir == model.Up) {
		slant = 2 * ports.Slant
	}
	lv = equalize.Apply(ctx, lv, layers, slant)
	lg, err := lgraph.Build(lv, layers, reversed, cfg.DummyWidth)
	if err != nil {
		return nil, fmt.Errorf("layered: %w", err)
	}
	lg.SeatCorridors(ctx)
	if sd != nil {
		seedOrder(lg, sd)
	}
	anchored := false
	if pv != nil {
		anchored = pv.seed(ctx, lg, kept) > 0
	}
	lg.Layers = order.Minimize(ctx, lg, order.Options{Anchored: anchored, Text: cfg.Text})
	holdRoom(ctx, lg, cfg, dir)
	var text *Config
	if cfg.Text {
		text = &cfg
		fanGaps(ctx, lg, cfg, nil)
	}
	return &plan{
		levelLayout: levelLayout{Level: lv, Layers: layers, Graph: lg},
		place: place.Options{
			Gap: cfg.NodeGap, TerminalGap: cfg.TerminalGap, Span: cfg.Span, Reach: cfg.Reach, Clearance: cfg.Clearance,
			InLaneGap: cfg.InLaneGap, Dir: dir, Text: cfg.Text,
		},
		route: route.Options{
			Gap: cfg.NodeGap, Clearance: cfg.Clearance, Span: cfg.Span, Reach: cfg.Reach,
			BaseGap: cfg.BaseGap, LaneGap: cfg.LaneGap, InLaneGap: cfg.InLaneGap, Snap: cfg.Snap,
			Dir: dir, Text: cfg.Text,
		},
		text: text,
	}, nil
}

// seeding places a level's nodes in the whole-graph seed (S9): per level
// node, a key, a tie-break, and whether the tie-break binds a terminal.
type seeding struct {
	key, tie []float64
	hard     []bool
}

// seedOrder sorts every layer of lg by the whole-graph seed (S9): a node
// by its key and then its tie-break, a dummy by its place between its
// chain's ends' keys, and what stays tied in the declaration seed. Then
// every run of terminals forms bands that S6 keeps in order: one per key,
// and one of its own for each terminal whose tie-break binds.
func seedOrder(lg *lgraph.Graph, sd *seeding) {
	key := make([]float64, len(lg.Vertices))
	sub := make([]float64, len(lg.Vertices))
	for v, vx := range lg.Vertices {
		if vx.Node >= 0 {
			key[v], sub[v] = sd.key[vx.Node], sd.tie[vx.Node]
			continue
		}
		chain := lg.Chains[vx.Edge]
		upper, lower := lg.Vertices[chain[0]], lg.Vertices[chain[len(chain)-1]]
		t := float64(vx.Layer-upper.Layer) / float64(lower.Layer-upper.Layer)
		key[v] = sd.key[upper.Node] + t*(sd.key[lower.Node]-sd.key[upper.Node])
	}
	lg.Bands = make([]int, len(lg.Vertices))
	band := -1
	for _, layer := range lg.Layers {
		slices.SortStableFunc(layer, func(a, b int) int {
			return cmp.Or(cmp.Compare(key[a], key[b]), cmp.Compare(sub[a], sub[b]))
		})
		prev := -1
		for _, v := range layer {
			lg.Bands[v] = -1
			if !lg.IsTerminal(v) {
				prev = -1
				continue
			}
			n := lg.Vertices[v].Node
			if prev < 0 || key[prev] != key[v] || sd.hard[n] || sd.hard[lg.Vertices[prev].Node] {
				band++
			}
			lg.Bands[v], prev = band, v
		}
	}
}

// resolve returns the direction g lays out in (S11), or an error when cfg
// is a text Config built for AUTO or for the other axis (S14).
func resolve(ctx context.Context, g model.Graph, cfg Config) (model.Direction, error) {
	dir := frame.Resolve(ctx, g)
	if cfg.Text && (cfg.Dir == model.Auto || sideways(cfg.Dir) != sideways(dir)) {
		return dir, fmt.Errorf("layered: text Config built for %s, graph lays out %s; build it with TextConfig for the resolved direction", cfg.Dir, dir)
	}
	return dir, nil
}

// loopRoom gives every node with self-loops that is not pinned at least
// cfg.LoopMinH on the flow axis, and with n loops at least 4(n - 1)
// LaneGaps plus twice the least leg (loopLeg), room for the stubs of its
// nested loops (S8): the innermost loop's two ports then keep the least
// leg apart, so no loop's leg, its one interior segment, is a micro-jog
// (Q2). On top of that, loop j (from 0, in edge order) with a loop outside
// it and a label is long enough that its leg, h/2 - 2j LaneGaps, is at
// least its label's least leg (lgraph.LoopRoom.Leg), so that the outer
// loop's stubs keep their distance from the label beside it. Each node
// that grows is logged.
func loopRoom(ctx context.Context, lv *lgraph.Level, cfg Config) {
	leg := loopLeg(cfg)
	for v, rooms := range lv.LoopRooms() {
		node := &lv.Nodes[v]
		n := len(rooms)
		if n == 0 || ports.Pinned(node.Shape, cfg.Text) {
			continue
		}
		h := max(node.H, cfg.LoopMinH, float64(4*(n-1))*cfg.LaneGap+2*leg)
		for j, room := range rooms[1:] {
			if room.Leg > 0 {
				h = max(h, 2*(room.Leg+float64(2*(j+1))*cfg.LaneGap))
			}
		}
		if h > node.H {
			layoutdbg.Decision(ctx, "loop_lengthened",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"node", node.ID, "loops", n, "from", node.H, "to", h)
		}
		node.H = h
	}
}

// loopLabelRoom is the room S8 keeps for self-loop e's label (S8,
// Self-loops), zero for an unlabelled loop and every other edge. The label
// lies beside the loop's leg, on its outside, between it and the loop
// nested outside it, at the gap S10's first ring keeps from a leg. Across
// the flow, that loop runs the label's extent across the flow plus that
// gap on each side outside the leg (LoopRoom.Across). Along it, the leg is
// at least as long as the label's extent along the flow less twice
// LaneGap, by which the outer loop's stubs lie beyond the leg's ends, plus
// twice the gap they keep from the label (LoopRoom.Leg). The label's
// extents are S10's, in the engine's frame, swapped under RIGHT and LEFT.
// On screen both gaps are LabelGap. In the text profile a leg runs on a
// cell's middle and a label on whole cells: under DOWN and UP, where a leg
// crosses the label's row, the label keeps a blank cell from each leg,
// LabelGap and a half cell from its middle, and from each stub, which runs
// along its row and must lie no nearer than its leg, and the leg takes
// half a row more for an odd count of lines and a row more for an even
// one (textRound); under RIGHT and LEFT, where a leg runs along the
// label's row, the label takes the row next to it, half a cell from its
// middle, and keeps its blank (LabelPad) and a half cell from each stub,
// which crosses its row.
func loopLabelRoom(e model.Edge, cfg Config, dir model.Direction) lgraph.LoopRoom {
	if e.From != e.To || e.Label == "" {
		return lgraph.LoopRoom{}
	}
	across, along := size.Label(e.Label, cfg.Size)
	if sideways(dir) {
		across, along = along, across
	}
	leg, stub, round := cfg.LabelGap, cfg.LabelGap, 0.0
	switch {
	case cfg.Text && sideways(dir):
		leg, stub = 0.5, cfg.LabelPad+0.5
	case cfg.Text:
		leg, stub, round = cfg.LabelGap+0.5, cfg.LabelGap+0.5, textRound(along)
	}
	return lgraph.LoopRoom{Across: across + 2*leg, Leg: along + 2*(stub-cfg.LaneGap) + round}
}

// textRound is how much longer than its label's lines plus its gaps a
// labelled loop's leg is in the text profile under DOWN and UP (S8, A
// nested loop's label), so that a whole row lies where the label's rows
// keep their gaps from both of the outer loop's stubs, at the node's
// length and at every greater length, which S4 can stretch it to: the
// node's top lies on a whole row and its loops' ports h/4 and 3h/4 down,
// so at the least length the label's first row may start on a span of
// the rounding's length that begins (lines + 2 + rounding) / 2 rows past
// a whole row. For an odd count of lines half a row lands that span on a
// whole row. For an even one the span starts on a whole row with no
// rounding, but one row longer it is half a row long and starts a quarter
// row past a whole row, holding none, so the leg takes a whole row, from
// which every length fits.
func textRound(lines float64) float64 {
	if math.Mod(lines, 2) == 1 {
		return 0.5
	}
	return 1
}

// loopLeg is the least leg of a self-loop on a node with faces (S8,
// Self-loops): the distance the innermost loop's two ports keep along the
// face. On screen it is Q2's floor, the node clearance (12 px), as the
// router's jog floor is; in the text profile it is LaneGap, a row under
// DOWN and UP and two columns under RIGHT and LEFT, which the art draws
// 16 px long, over that floor already.
func loopLeg(cfg Config) float64 {
	if cfg.Text {
		return cfg.LaneGap
	}
	return cfg.Clearance
}

// faceRoom widens every node with faces whose busier face, its in-face or
// its out-face, holds more chain ends than it has room for (S8, Shape
// ports): in the text profile more than it has cells inside its corners,
// to two cells more than those ends, rounded up to even under DOWN and UP,
// where S1 keeps a node's width even, so every port gets its own cell; on
// screen to the width whose usable span spreads them InLaneGap / 2 apart,
// a rake's port gap (C9.2). A face's ends are every edge's end on it but a
// self-loop's, a counter-flow end counted even where the router later
// attaches it at a side. Each node that grows is logged.
func faceRoom(ctx context.Context, lv *lgraph.Level, reversed []bool, cfg Config, dir model.Direction) {
	ends := make([][2]int, len(lv.Nodes))
	for e := range lv.Edges {
		if lv.SelfLoop(e) {
			continue
		}
		upper, lower := lv.Oriented(e, reversed)
		ends[upper][ports.Head]++
		ends[lower][ports.Tail]++
	}
	for i, n := range ends {
		node := &lv.Nodes[i]
		// A group is sized by its content and anchors its ports, and a
		// terminal holds one end (S9): neither grows. A pinned node's
		// ends share its vertices (C8).
		if node.Group || node.Terminal || ports.Pinned(node.Shape, cfg.Text) {
			continue
		}
		busier := max(n[0], n[1])
		w := ports.Room(node.Shape, float64(busier+1)*cfg.InLaneGap/2, node.H, dir)
		if cfg.Text {
			w = float64(busier + 2)
			if !sideways(cfg.Dir) {
				w += math.Mod(w, 2)
			}
		}
		if w <= node.W {
			continue
		}
		layoutdbg.Decision(ctx, "face_widened",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", node.ID, "ends", busier, "from", node.W, "to", w)
		node.W = w
	}
}

// textLabel is edge e's label as a labelled fan keeps room for it in the
// text profile (S8, Shape ports): its extents in the engine's frame,
// across the flow and along it, its display width by its rows (S1),
// swapped under RIGHT and LEFT. Zero on screen, for an unlabelled edge and
// for a self-loop, whose label has a room of its own (loopLabelRoom).
func textLabel(e model.Edge, cfg Config, dir model.Direction) [2]float64 {
	if !cfg.Text || e.Label == "" || e.From == e.To {
		return [2]float64{}
	}
	across, along := size.Label(e.Label, cfg.Size)
	if sideways(dir) {
		across, along = along, across
	}
	return [2]float64{across, along}
}

// fanPitch is how far apart, in cells, the ports of a labelled fan keep
// for a label of extent across across the flow (S8, Shape ports): the
// label, the cell its own wire takes and a blank before the next wire
// (LabelPad), and under DOWN and UP, where the wire crosses the label's
// row, the gap S10's first ring keeps from it (LabelGap): there a blank
// cell lies on each side of the label. Under RIGHT and LEFT that ring is
// the row next to the wire.
func fanPitch(across float64, cfg Config) float64 {
	pitch := across + 1 + cfg.LabelPad
	if !sideways(cfg.Dir) {
		pitch += cfg.LabelGap
	}
	return pitch
}

// fanChannel is the least height of the channel a labelled fan's hop
// crosses, in cells, for a label of extent along along the flow (S8,
// Shape ports): the label and a blank (LabelPad) at each end of it.
func fanChannel(along float64, cfg Config) float64 {
	return along + 2*cfg.LabelPad
}

// fanGaps keeps, in the text profile, room for the labels of every
// labelled fan of lg (S8, Shape ports), where the order puts the slots
// and side the ends the router attached at a side, which hold none (nil
// for none). On a node's face of two or more slots, the gap right of the
// port of each one-hop edge between two nodes, neither a group nor a
// terminal, that carries a label grows to the label's pitch (fanPitch)
// where it is narrower (lgraph.Edge.Gap); the other gaps keep the spread
// of the face's ends. The gaps of a bundle of such edges between two
// nodes, one of them labelled, grow alike on both faces, each to the
// wider, so that its wires can run straight. The node grows by its busier
// face's growth, rounded up to even under DOWN and UP, which its ports do
// not spread over (lgraph.Node.Gaps; ports.Rank.Shift hands it out), and
// each such labelled edge's channel holds its label along the flow
// (fanChannel, lgraph.LabelRoom.Along). It first undoes what it kept
// before, so the second pass, which knows the side attachments, keeps it
// afresh. Each node that grows is logged.
func fanGaps(ctx context.Context, lg *lgraph.Graph, cfg Config, side [][2]ports.Vertex) {
	lv := lg.Level
	for v, vx := range lg.Vertices {
		if vx.Node < 0 {
			continue
		}
		node := &lv.Nodes[vx.Node]
		node.W -= node.Gaps
		node.Gaps = 0
		lg.Vertices[v].W = node.W
	}
	labelled := false
	for e := range lv.Edges {
		lv.Edges[e].Gap = [2]float64{}
		lv.Edges[e].Hold.Along = 0
		labelled = labelled || lv.Edges[e].TextLabel[0] > 0
	}
	if !labelled {
		return
	}
	plain := func(v int) bool {
		n := lg.Vertices[v].Node
		return n >= 0 && !lv.Nodes[n].Group && !lv.Nodes[n].Terminal
	}
	hop := func(e int) bool {
		chain := lg.Chains[e]
		return len(chain) == 2 && plain(chain[0]) && plain(chain[1]) && lv.Edges[e].TextLabel[0] > 0
	}
	ranks := ports.Ranks(lg, side)
	slots := slotEnds(lg, ranks)
	// spacing returns the gap right of slot k on face which of vertex v as
	// the face's ends spread there.
	spacing := func(v, which, k int) float64 {
		in, out := ports.FacesOf(lv.Nodes[lg.Vertices[v].Node], cfg.Dir, true)
		span := [2]ports.Span{out, in}[which]
		n := len(slots[v][which])
		return span.At(k+1, n) - span.At(k, n)
	}
	for v := range lg.Vertices {
		if !plain(v) {
			continue
		}
		for which, ends := range slots[v] {
			for k := 0; k+1 < len(ends); k++ {
				if e := ends[k]; hop(e) {
					lv.Edges[e].Gap[which] = max(0, fanPitch(lv.Edges[e].TextLabel[0], cfg)-spacing(v, which, k))
				}
			}
		}
	}
	// a bundle's gaps grow alike on its two faces
	for u := range lg.Vertices {
		ends := slots[u][ports.Head]
		for k := 0; k+1 < len(ends); {
			if len(lg.Chains[ends[k]]) != 2 {
				k++
				continue
			}
			w := lg.Chains[ends[k]][1]
			run := k + 1
			for run < len(ends) && len(lg.Chains[ends[run]]) == 2 && lg.Chains[ends[run]][1] == w {
				run++
			}
			if !plain(u) || !plain(w) || !slices.ContainsFunc(ends[k:run], hop) {
				k = run
				continue
			}
			for j := k; j+1 < run; j++ {
				e1, e2 := ends[j], ends[j+1]
				at := ranks[e1][ports.Tail].At
				if ranks[e2][ports.Tail].At != at+1 {
					continue
				}
				du, dw := spacing(u, ports.Head, j), spacing(w, ports.Tail, at)
				target := max(du+lv.Edges[e1].Gap[ports.Head], dw+lv.Edges[e1].Gap[ports.Tail])
				lv.Edges[e1].Gap = [2]float64{target - du, target - dw}
			}
			k = run
		}
	}
	for v, vx := range lg.Vertices {
		if !plain(v) {
			continue
		}
		var grow [2]float64
		var edges []string
		for which, ends := range slots[v] {
			for _, e := range ends {
				if g := lv.Edges[e].Gap[which]; g > 0 {
					grow[which] += g
					edges = append(edges, lv.Edges[e].ID)
				}
			}
		}
		g := max(grow[0], grow[1])
		if g == 0 {
			continue
		}
		if !sideways(cfg.Dir) {
			g += math.Mod(g, 2)
		}
		node := &lv.Nodes[vx.Node]
		layoutdbg.Decision(ctx, "fan_gaps_widened",
			"phase", "route", "module", "diago", "spec_ref", "S8",
			"node", node.ID, "head", grow[ports.Head], "tail", grow[ports.Tail], "edges", edges,
			"replay", side != nil, "from", node.W, "to", node.W+g)
		node.Gaps = g
		node.W += g
		lg.Vertices[v].W = node.W
	}
	for e, chain := range lg.Chains {
		if !hop(e) {
			continue
		}
		if len(slots[chain[0]][ports.Head]) >= 2 || len(slots[chain[1]][ports.Tail]) >= 2 {
			lv.Edges[e].Hold.Along = fanChannel(lv.Edges[e].TextLabel[1], cfg)
		}
	}
}

// slotEnds is, per vertex of lg and per face (ports.Head its out-face,
// ports.Tail its in-face), the edges whose ends hold a slot there, in
// slot order (ranks, from ports.Ranks): an anchored end and an end with
// no slot hold none (S8, Shape ports).
func slotEnds(lg *lgraph.Graph, ranks [][2]ports.Rank) [][2][]int {
	slots := make([][2][]int, len(lg.Vertices))
	for e, chain := range lg.Chains {
		if len(chain) < 2 {
			continue
		}
		for which, v := range [2]int{chain[0], chain[len(chain)-1]} {
			if r := ranks[e][which]; !r.Anchored && r.Of > 0 {
				if slots[v][which] == nil {
					slots[v][which] = make([]int, r.Of)
				}
				slots[v][which][r.At] = e
			}
		}
	}
	return slots
}

// holdRoom widens, after S6, each node with faces whose face holds the
// end of an edge keeping room across the flow for its label or a
// cardinality (lgraph.LabelRoom) with a port right of it, where the
// order puts the slots (S8, Label room): the gap right of the first such
// end's port, which S10's spots right of a vertical wire before left take,
// is its room; the face's other ports keep their pitch. The node's usable
// span on that face grows by what the gap lacks, which its ports do not
// spread over (lgraph.Node.Held), and the ports right of that end move
// past it (ports.Rank.Past). A node whose two faces grow takes the wider
// of the two widths. A group, a terminal and a pinned node do not grow.
// Each node that grows is logged, with the edge whose end the gap
// follows.
func holdRoom(ctx context.Context, lg *lgraph.Graph, cfg Config, dir model.Direction) {
	lv := lg.Level
	held := false
	for _, ed := range lv.Edges {
		held = held || ed.Hold.Across != [2]float64{}
	}
	if !held {
		return
	}
	ranks := ports.Ranks(lg, nil)
	slots := slotEnds(lg, ranks)
	for v, vx := range lg.Vertices {
		if vx.Node < 0 {
			continue
		}
		node := &lv.Nodes[vx.Node]
		if ports.Pinned(node.Shape, cfg.Text) {
			continue
		}
		in, out := ports.FacesOf(*node, dir, cfg.Text)
		w := node.W
		var grow [2]float64
		for which, span := range [2]ports.Span{out, in} {
			ends := slots[v][which]
			k := ports.HeldGap(lg, v, which, len(ends), func(k int) int { return ends[k] })
			if k < 0 {
				continue
			}
			length := span.Hi - span.Lo
			pitch := length / float64(len(ends)+1)
			lack := lv.HoldAt(ends[k], which, lg.Reversed) - pitch
			if lack <= 0 {
				continue
			}
			grow[which] = lack
			wide := ports.Room(node.Shape, length+lack, node.H, dir)
			w = max(w, wide)
			face := "head"
			if which == ports.Tail {
				face = "tail"
			}
			layoutdbg.Decision(ctx, "label_room_widened",
				"phase", "route", "module", "diago", "spec_ref", "S8",
				"node", node.ID, "face", face, "edge", lv.Edges[ends[k]].ID,
				"gap", pitch, "grow", lack, "from", node.W, "to", wide)
		}
		if grow == [2]float64{} {
			continue
		}
		node.Held = grow
		node.W = w
		lg.Vertices[v].W = w
	}
}

// anySide reports whether any chain end is attached at a side: a side face
// or a pinned node's side vertex.
func anySide(side [][2]ports.Vertex) bool {
	for _, s := range side {
		if s[0] != ports.Bottom || s[1] != ports.Bottom {
			return true
		}
	}
	return false
}

// level is g as the engine's single level: its nodes as level nodes
// (levelNode) and its edges by node index (nodeIndex), each self-loop with
// its label's room (loopLabelRoom) and each edge held names with the room
// it keeps for its label (S8, Label room), an edge whose ends are not both
// nodes an error.
func level(g model.Graph, sizes []size.Size, cfg Config, dir model.Direction, held holds) (*lgraph.Level, error) {
	across := sideways(dir)
	index := nodeIndex(g)
	lv := &lgraph.Level{Nodes: make([]lgraph.Node, len(g.Nodes)), Edges: make([]lgraph.Edge, len(g.Edges))}
	for i, n := range g.Nodes {
		lv.Nodes[i] = levelNode(n, sizes[i], across)
	}
	for i, e := range g.Edges {
		from, okFrom := index[e.From]
		to, okTo := index[e.To]
		if !okFrom || !okTo {
			return nil, fmt.Errorf("layered: edge %s joins %s and %s, not both nodes", e.ID, e.From, e.To)
		}
		lv.Edges[i] = lgraph.Edge{ID: e.ID, From: from, To: to, Room: loopLabelRoom(e, cfg, dir), Hold: held[e.ID].room, TextLabel: textLabel(e, cfg, dir)}
	}
	return lv, nil
}

// levelNode is node nd as a level node: its measured extents sz in the
// engine's frame, swapped when across (under RIGHT and LEFT, where the
// cross axis is vertical).
func levelNode(nd model.Node, sz size.Size, across bool) lgraph.Node {
	w, h := sz.W, sz.H
	if across {
		w, h = h, w
	}
	return lgraph.Node{ID: nd.ID, Shape: nd.Shape, Record: nd.Members != nil, W: w, H: h}
}

// nodeIndex maps each node id of g to the node's index.
func nodeIndex(g model.Graph) map[string]int {
	index := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		index[n.ID] = i
	}
	return index
}
