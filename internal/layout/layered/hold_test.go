package layered

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/cycle"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layout/layered/rank"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layout/metrics"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// hemmedCases are the examples of a label with no clear spot beside its
// straight wire between two nodes under RIGHT and LEFT (S8, Label room):
// the spec, how to parse it, and the hemmed edge. Under RIGHT and LEFT
// the label's length lies along the flow, longer than the 48 px channel
// between the two nodes, and the ports beside its wire's lie nearer than
// the label and its gaps across it; under DOWN and UP its spot beside the
// wire is clear without room.
var hemmedCases = []struct {
	name, path string
	parse      func([]byte) (*model.Graph, error)
	edge       string
	label      string // replaces the edge's label when set
	card       bool   // its From cardinality falls back too, and its room across is the cardinality's
}{
	{"flow", "testdata/a-label-hemmed-between-two-nodes.json", schema.ParseFlow, "svc->cache#0", "", false},
	{"class", "testdata/a-relation-label-hemmed-between-two-classes.json", schema.ParseClass, "settled-by", "", true},
	{"flow_two_lines", "testdata/a-label-hemmed-between-two-nodes.json", schema.ParseFlow, "svc->cache#0", "async refresh\nevery minute", false},
}

// hemmedGraph parses case c under dir.
func hemmedGraph(t *testing.T, path string, parse func([]byte) (*model.Graph, error), edge, label string, dir model.Direction) model.Graph {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	g, err := parse(raw)
	require.NoError(t, err)
	g.Direction = dir
	if label != "" {
		for i := range g.Edges {
			if g.Edges[i].ID == edge {
				g.Edges[i].Label = label
			}
		}
	}
	return *g
}

// TestLayout_ALabelWithNoClearSpotGetsRoom pins S8 (Label room): where
// S10 finds no clear spot for a label beside its straight wire between
// two nodes, shorter along the flow than the label, the channel between
// them grows to hold the label and the gap right of its wire's port, the
// one the label sits in, grows to the label and a label gap on each side
// (a cardinality's first ring where its cardinality falls back too), the
// face's other ports keeping their pitch; so on the layout laid out
// again the label and the cardinalities resolve (C14.4), the label beside
// its own wire between the two nodes, no nearer another wire than its own
// (S10). A label of two lines takes room for its whole block. The
// controls: DOWN and UP, where the label resolves on the first layout and
// nothing keeps room.
func TestLayout_ALabelWithNoClearSpotGetsRoom(t *testing.T) {
	cfg := screen()
	for _, c := range hemmedCases {
		for _, dir := range []model.Direction{model.Right, model.Left, model.Down, model.Up} {
			upright := dir == model.Down || dir == model.Up
			if c.label != "" && upright {
				continue // a two-line label is as wide as one under DOWN and UP: the room is the sideways one's
			}
			t.Run(c.name+"_"+dir.String(), func(t *testing.T) {
				g := hemmedGraph(t, c.path, c.parse, c.edge, c.label, dir)
				ctx, log := layoutdbgtest.Capture()
				pg, err := Layout(ctx, g, cfg, nil)
				require.NoError(t, err)
				for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				for i, e := range pg.Edges {
					for _, card := range []*model.EndLabel{e.FromCard, e.ToCard} {
						if card != nil {
							assert.False(t, card.Unresolved, "%s %q: unresolved", e.ID, card.Text)
						}
					}
					if e.ID == c.edge {
						require.NotNil(t, e.LabelPos, e.ID)
					}
					if e.LabelPos == nil {
						continue
					}
					assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
					b := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
					assert.LessOrEqual(t, nearerOther(pg, i, b), cfg.OwnSlack+1e-6, "%s: another wire lies nearer", e.ID)
					if e.ID != c.edge {
						continue
					}
					require.Len(t, e.Points, 2, "%s: straight", e.ID)
					assert.InDelta(t, cfg.LabelGap, gapTo(b, e.Points), 1e-6, "%s: a label gap beside its own wire", e.ID)
					if !upright {
						assert.LessOrEqual(t, nearerOther(pg, i, b), 1e-6, "%s: no other wire nearer, its full room", e.ID)
					}
					p, q := e.Points[0], e.Points[1]
					if upright {
						assert.True(t, b[1] >= min(p.Y, q.Y)-1e-6 && b[3] <= max(p.Y, q.Y)+1e-6, "%s: between its two nodes %v", e.ID, b)
					} else {
						assert.True(t, b[0] >= min(p.X, q.X)-1e-6 && b[2] <= max(p.X, q.X)+1e-6, "%s: between its two nodes %v", e.ID, b)
					}
				}
				var rooms []map[string]any
				for _, r := range layoutdbgtest.Records(t, log) {
					if r["decision"] == "label_room_kept" {
						rooms = append(rooms, r)
					}
				}
				if upright {
					assert.Empty(t, rooms, "nothing keeps room")
					return
				}
				require.Len(t, rooms, 1)
				assert.Equal(t, true, rooms[0]["kept"])
				// one gap: the From node's face spreads only the gap the
				// label sits in, to its room; the other gaps and the
				// face's ends keep one pitch
				need := 0.0
				for _, e := range pg.Edges {
					if e.ID == c.edge {
						need = e.LabelHeight + 2*cfg.LabelGap
						if c.card {
							need = max(need, e.FromCard.Height+2*cfg.CardStep)
						}
					}
				}
				gaps, margin := faceGaps(t, pg, c.edge)
				held := 0
				for _, gp := range gaps {
					if math.Abs(gp-margin) > 1e-6 {
						held++
						assert.InDelta(t, need, gp, 1e-6, "the gap the label sits in: %v, margin %v", gaps, margin)
					}
				}
				assert.Equal(t, 1, held, "one gap grows: %v, margin %v", gaps, margin)
			})
		}
	}
}

// faceGaps lists, in pg (RIGHT or LEFT), the gaps between the ports of
// the face the From end of edge id leaves, in order across the flow, and
// the margin between the face's first port and its node's side.
func faceGaps(t *testing.T, pg *model.PositionedGraph, id string) ([]float64, float64) {
	t.Helper()
	var from string
	var at float64
	for _, e := range pg.Edges {
		if e.ID == id {
			from, at = e.From, e.Points[0].X
		}
	}
	var ys []float64
	for _, e := range pg.Edges {
		if e.From == from && math.Abs(e.Points[0].X-at) < 1e-6 {
			ys = append(ys, e.Points[0].Y)
		}
	}
	slices.Sort(ys)
	var gaps []float64
	for k := 1; k < len(ys); k++ {
		gaps = append(gaps, ys[k]-ys[k-1])
	}
	for _, n := range pg.Nodes {
		if n.ID == from {
			return gaps, ys[0] - (n.Y - n.Height/2)
		}
	}
	require.Fail(t, "no node", from)
	return nil, 0
}

// heldGraph is a level built from lgraphtest specs, layered and ordered
// in declaration order, its edges keeping across at their From ends.
func heldGraph(t *testing.T, across map[string]float64, specs ...string) *lgraph.Graph {
	t.Helper()
	lv := lgraphtest.Level(t, specs...)
	for e := range lv.Edges {
		lv.Edges[e].Hold.Across[0] = across[lv.Edges[e].ID]
	}
	ctx := context.Background()
	reversed := cycle.Break(ctx, lv, nil)
	lg, err := lgraph.Build(lv, rank.Assign(ctx, lv, reversed, nil), reversed, 8)
	require.NoError(t, err)
	return lg
}

// TestHoldRoom_OnlyTheGapTheLabelSitsInGrows pins S8 (Label room): after
// S6, a face that holds an end keeping room across the flow with a port
// right of it widens its node by what the gap right of that port lacks,
// which its ports do not spread over (lgraph.Node.Held): the gap reaches
// the room and every other gap and both margins keep the pitch, and
// label_room_widened logs it. The controls: the held end last on its
// face, a gap wide enough already, and a group, a terminal or a pinned
// node, which keep their widths.
func TestHoldRoom_OnlyTheGapTheLabelSitsInGrows(t *testing.T) {
	cfg := screen()
	offsets := func(lg *lgraph.Graph) []float64 {
		r := ports.Ranks(lg, nil)
		_, out := ports.FacesOf(lg.Level.Nodes[0], model.Right, false)
		var at []float64
		for e := range 3 {
			at = append(at, r[e][ports.Head].Offset(out))
		}
		return at
	}
	t.Run("the middle port", func(t *testing.T) {
		lg := heldGraph(t, map[string]float64{"a->c#0": 30}, "a->b", "a->c", "a->d")
		ctx, log := layoutdbgtest.Capture()
		holdRoom(ctx, lg, cfg, model.Right)
		a := lg.Level.Nodes[0]
		assert.InDelta(t, 90, a.W, 1e-9, "80 and the 10 the gap lacked")
		assert.InDelta(t, 90, lg.Vertices[0].W, 1e-9)
		assert.Equal(t, [2]float64{10, 0}, a.Held)
		assert.InDeltaSlice(t, []float64{-25, -5, 25}, offsets(lg), 1e-9, "a margin and a gap of 20, the gap right of c's 30, a margin of 20")
		var recs []map[string]any
		for _, r := range layoutdbgtest.Records(t, log) {
			if r["decision"] == "label_room_widened" {
				recs = append(recs, r)
			}
		}
		require.Len(t, recs, 1)
		assert.Equal(t, "a", recs[0]["node"])
		assert.Equal(t, "head", recs[0]["face"])
		assert.Equal(t, "a->c#0", recs[0]["edge"])
		assert.InDelta(t, 20, recs[0]["gap"], 1e-9)
		assert.InDelta(t, 10, recs[0]["grow"], 1e-9)
		assert.InDelta(t, 90, recs[0]["to"], 1e-9)
	})
	t.Run("a cylinder's side lines under RIGHT", func(t *testing.T) {
		lg := heldGraph(t, map[string]float64{"a->c#0": 30}, "a:cylinder->b", "a->c", "a->d")
		holdRoom(context.Background(), lg, cfg, model.Right)
		span := 80 * (1 - 2*ports.CapRatio)
		assert.InDelta(t, (span+30-span/4)/(1-2*ports.CapRatio), lg.Level.Nodes[0].W, 1e-9, "its usable span grows by what the gap of its pitch lacks")
	})
	for _, c := range []struct {
		name   string
		across map[string]float64
		fix    func(n *lgraph.Node)
	}{
		{"control: the last port, no port right of it", map[string]float64{"a->d#0": 30}, nil},
		{"control: a gap wide enough", map[string]float64{"a->c#0": 15}, nil},
		{"control: a group", map[string]float64{"a->c#0": 30}, func(n *lgraph.Node) { n.Group = true }},
		{"control: a terminal", map[string]float64{"a->c#0": 30}, func(n *lgraph.Node) { n.Terminal = true }},
		{"control: a pinned node", map[string]float64{"a->c#0": 30}, func(n *lgraph.Node) { n.Shape = model.ShapeDiamond }},
	} {
		t.Run(c.name, func(t *testing.T) {
			lg := heldGraph(t, c.across, "a->b", "a->c", "a->d")
			if c.fix != nil {
				c.fix(&lg.Level.Nodes[0])
			}
			holdRoom(context.Background(), lg, cfg, model.Right)
			assert.InDelta(t, 80, lg.Level.Nodes[0].W, 1e-9)
			assert.Equal(t, [2]float64{}, lg.Level.Nodes[0].Held)
		})
	}
}

// TestHemmed_TheRoomOfAHemmedLabel pins S8 (Label room) on the first
// layout: an unresolved label beside a straight wire between two nodes,
// shorter than the label along the flow plus the label gap at each end,
// takes room along the flow for the label and twice its reach, the larger
// end's: the label gap, a cardinality's first spot at a face the wire
// joins, an adornment envelope at an adorned edge's From end; and across
// it its full room, the label and a gap on each side, at both ends. An
// unresolved cardinality beside a straight wire takes its first ring
// across at its end only. Extents are the engine's, swapped under RIGHT
// and LEFT. Nothing keeps room for a resolved label, a wire long enough,
// a bent wire, an upright label shorter than its wire or a text layout.
func TestHemmed_TheRoomOfAHemmedLabel(t *testing.T) {
	cfg := screen()
	text := "async refresh"
	w, h := size.Label(text, cfg.Size)
	card := "0..*"
	cw, _ := size.Label(card, cfg.Size)
	gap := cfg.LabelGap
	// a above b, their centers at 20 and 88, a straight wire from a's
	// bottom face at 40 to b's top face at 68
	straight := []model.Point{{X: 0, Y: 40}, {X: 0, Y: 68}}
	nodes := []model.PositionedNode{{ID: "a", Y: 20, Height: 40}, {ID: "b", Y: 88, Height: 40}}
	graphOf := func(label, from, to string) model.Graph {
		return model.Graph{
			Nodes: []model.Node{{ID: "a"}, {ID: "b"}},
			Edges: []model.Edge{{ID: "e", From: "a", To: "b", Label: label, FromCard: from, ToCard: to}},
		}
	}
	laid := func(pts []model.Point, unresolved, fromUnresolved bool, g model.Graph) *model.PositionedGraph {
		pg := &model.PositionedGraph{Nodes: nodes}
		for _, e := range g.Edges {
			pe := model.PositionedEdge{ID: e.ID, From: e.From, To: e.To, Points: pts, LabelUnresolved: unresolved && e.ID == "e"}
			if e.FromCard != "" {
				pe.FromCard = &model.EndLabel{Text: e.FromCard, Unresolved: fromUnresolved && e.ID == "e"}
			}
			if e.ToCard != "" {
				pe.ToCard = &model.EndLabel{Text: e.ToCard}
			}
			pg.Edges = append(pg.Edges, pe)
		}
		return pg
	}
	t.Run("a sideways label longer than its wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		got := hemmed(context.Background(), g, cfg, model.Right, laid(straight, true, false, g), nil)
		assert.Equal(t, holds{"e": {room: lgraph.LabelRoom{Along: w + 2*gap, Across: [2]float64{h + 2*gap, h + 2*gap}}, label: true}}, got)
	})
	t.Run("the reach of a cardinality at a face the wire joins", func(t *testing.T) {
		g := graphOf(text, "", card)
		got := hemmed(context.Background(), g, cfg, model.Right, laid(straight, true, false, g), nil)
		assert.InDelta(t, w+2*(cfg.CardStep+cw/2), got["e"].room.Along, 1e-9, "the card's extent along the flow is its width under RIGHT")
	})
	t.Run("a cardinality on the node's other face reaches nothing", func(t *testing.T) {
		g := graphOf(text, "", "")
		g.Nodes = append(g.Nodes, model.Node{ID: "z"})
		g.Edges = append(g.Edges, model.Edge{ID: "f", From: "z", To: "a", ToCard: card})
		pg := laid(straight, true, false, g)
		pg.Edges[1].Points = []model.Point{{X: 0, Y: -40}, {X: 0, Y: 0}} // into a's top face
		got := hemmed(context.Background(), g, cfg, model.Right, pg, nil)
		assert.InDelta(t, w+2*gap, got["e"].room.Along, 1e-9)
	})
	t.Run("an adorned edge's envelope", func(t *testing.T) {
		g := graphOf(text, "", "")
		g.Edges[0].Relation = model.RelationComposition
		got := hemmed(context.Background(), g, cfg, model.Right, laid(straight, true, false, g), nil)
		assert.InDelta(t, w+2*cfg.EnvDepth, got["e"].room.Along, 1e-9)
	})
	t.Run("an unresolved cardinality, at its end", func(t *testing.T) {
		g := graphOf("", card, "")
		got := hemmed(context.Background(), g, cfg, model.Down, laid([]model.Point{{X: 0, Y: 40}, {X: 0, Y: 240}}, false, true, g), nil)
		assert.Equal(t, holds{"e": {room: lgraph.LabelRoom{Across: [2]float64{cw + 2*cfg.CardStep, 0}}, card: [2]bool{true, false}}}, got, "the card's extent across the flow is its width under DOWN")
	})
	t.Run("control: a resolved label", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(straight, false, false, g), nil))
	})
	t.Run("control: a wire long enough", func(t *testing.T) {
		g := graphOf(text, "", "")
		long := []model.Point{{X: 0, Y: 40}, {X: 0, Y: 40 + w + 2*gap}}
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(long, true, false, g), nil))
	})
	t.Run("control: a bent wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		bent := []model.Point{{X: 0, Y: 40}, {X: 0, Y: 54}, {X: 30, Y: 54}, {X: 30, Y: 68}}
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(bent, true, false, g), nil))
	})
	t.Run("control: upright, the label shorter than its wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Down, laid([]model.Point{{X: 0, Y: 40}, {X: 0, Y: 88}}, true, false, g), nil))
	})
	t.Run("control: the text profile", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, TextConfig(model.Right), model.Right, laid(straight, true, false, g), nil))
	})
}

// TestWins_TheSecondRunNeedsFewerLabelDefectsAndNoWorseElse pins S8
// (Label room, S0 step 7): the run laid out again wins with fewer label
// defects, and only with no more contract violations and no more
// crossings than the first.
func TestWins_TheSecondRunNeedsFewerLabelDefectsAndNoWorseElse(t *testing.T) {
	first := metrics.Metrics{Labels: 2, Violations: 1, Crossings: 3}
	for _, c := range []struct {
		name   string
		second metrics.Metrics
		want   bool
	}{
		{"fewer label defects", metrics.Metrics{Labels: 0, Violations: 1, Crossings: 3}, true},
		{"fewer of everything", metrics.Metrics{Labels: 1, Violations: 0, Crossings: 2}, true},
		{"as many label defects", metrics.Metrics{Labels: 2, Violations: 0, Crossings: 0}, false},
		{"a violation more", metrics.Metrics{Labels: 0, Violations: 2, Crossings: 3}, false},
		{"a crossing more", metrics.Metrics{Labels: 0, Violations: 1, Crossings: 4}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, wins(first, c.second))
		})
	}
}

// TestPlaceLabels_OnlyAHeldLabelGoesFirst pins S10's label order on a run
// laid out again for room (S8, Label room): an edge kept room for its
// label places it before the others; one kept room only for a
// cardinality keeps its order. Two wires 40 apart run between two boxes,
// a third box blocks the spots right of b's: b's label fits only left of
// its wire, where a's label goes first in edge order.
func TestPlaceLabels_OnlyAHeldLabelGoesFirst(t *testing.T) {
	cfg := screen()
	w, _ := size.Label("ab", cfg.Size)
	g := model.Graph{Direction: model.Down,
		Nodes: []model.Node{{ID: "top"}, {ID: "bottom"}, {ID: "wall"}},
		Edges: []model.Edge{{ID: "a", From: "top", To: "bottom", Label: "ab"}, {ID: "b", From: "top", To: "bottom", Label: "ab"}},
	}
	box := func(id string, x, y, bw, bh float64) model.PositionedNode {
		return model.PositionedNode{ID: id, X: x + bw/2, Y: y + bh/2, Width: bw, Height: bh}
	}
	lay := func(held holds) *model.PositionedGraph {
		pg := &model.PositionedGraph{
			Nodes: []model.PositionedNode{box("top", 0, 0, 120, 40), box("bottom", 0, 100, 120, 40), box("wall", 86, 40, 40, 60)},
			Edges: []model.PositionedEdge{
				{ID: "a", From: "top", To: "bottom", Points: []model.Point{{X: 40, Y: 40}, {X: 40, Y: 100}}},
				{ID: "b", From: "top", To: "bottom", Points: []model.Point{{X: 80, Y: 40}, {X: 80, Y: 100}}},
			},
		}
		placeLabels(context.Background(), model.Down, g, cfg, pg, held)
		return pg
	}
	require.Greater(t, w, 14.0, "the two labels' spots between the wires overlap")
	left := 80 - cfg.LabelGap - w/2 // b's label left of its wire, centered
	pg := lay(holds{"b": {room: lgraph.LabelRoom{Across: [2]float64{30, 0}}, card: [2]bool{true, false}}})
	assert.InDelta(t, 40+cfg.LabelGap+w/2, pg.Edges[0].LabelPos.X, 1e-9, "control: a first, right of its wire")
	assert.NotEqual(t, 70.0, pg.Edges[1].LabelPos.Y, "control: b not at its run's middle left")
	pg = lay(holds{"b": {room: lgraph.LabelRoom{Along: 60, Across: [2]float64{30, 30}}, label: true}})
	assert.InDelta(t, left, pg.Edges[1].LabelPos.X, 1e-9, "b first, left of its wire")
	assert.InDelta(t, 70, pg.Edges[1].LabelPos.Y, 1e-9, "at its run's middle")
	assert.Less(t, pg.Edges[0].LabelPos.X, 40.0, "a then left of its own")
}

// cancelOn is a debug handler that cancels a context when a record of
// one decision is written, after writing it to next.
type cancelOn struct {
	slog.Handler
	decision string
	cancel   context.CancelFunc
}

func (h cancelOn) Handle(ctx context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "decision" && a.Value.String() == h.decision {
			h.cancel()
		}
		return true
	})
	return h.Handler.Handle(ctx, r)
}

func (h cancelOn) WithAttrs(as []slog.Attr) slog.Handler {
	return cancelOn{h.Handler.WithAttrs(as), h.decision, h.cancel}
}

// TestLayout_AFailedSecondRunKeepsTheFirst pins S8 (Label room, S0 step
// 7): when the run laid out again for a label's room fails, as on a
// deadline inside it, the first run stands, finished, and the render
// does not fail. The context is cancelled as the room is decided, so the
// second run stops in its first stage.
func TestLayout_AFailedSecondRunKeepsTheFirst(t *testing.T) {
	c := hemmedCases[0]
	g := hemmedGraph(t, c.path, c.parse, c.edge, "", model.Right)
	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := cancelOn{slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), "label_room", cancel}
	pg, err := Layout(layoutdbg.NewContext(ctx, slog.New(h)), g, screen(), nil)
	require.NoError(t, err)
	for _, e := range pg.Edges {
		if e.ID == c.edge {
			assert.True(t, e.LabelUnresolved, "the first run's label")
		}
	}
	assert.Positive(t, pg.Width, "finished: framed")
	var kept []map[string]any
	for _, r := range layoutdbgtest.Records(t, &buf) {
		if r["decision"] == "label_room_kept" {
			kept = append(kept, r)
		}
	}
	require.Len(t, kept, 1)
	assert.Equal(t, false, kept[0]["kept"])
	assert.Contains(t, kept[0]["error"], "context canceled")
	assert.EqualValues(t, 0, kept[0]["held"], "no previous carrier held any")
}

// TestLayout_OnlyAGraphUpToTheBoundRunsAgainForRoom pins S8's bound on the
// second run (Label room, S0 step 7): the hemmed example under RIGHT and
// LEFT, padded with unlinked nodes to 40 nodes and edges together, runs
// again and keeps the room, its label resolved; one node more, 41, and it
// keeps its first run: the label stays unresolved, no record of a second
// run appears, and label_room_kept names the graph's size and the bound.
// The bound is a count, so the choice is the same on every machine (C1).
func TestLayout_OnlyAGraphUpToTheBoundRunsAgainForRoom(t *testing.T) {
	const bound = 40
	c := hemmedCases[0]
	for _, dir := range []model.Direction{model.Right, model.Left} {
		for _, size := range []int{bound, bound + 1} {
			t.Run(dir.String()+"_"+strconv.Itoa(size), func(t *testing.T) {
				g := hemmedGraph(t, c.path, c.parse, c.edge, "", dir)
				for i := 0; len(g.Nodes)+len(g.Edges) < size; i++ {
					id := "pad" + strconv.Itoa(i)
					g.Nodes = append(g.Nodes, model.Node{ID: id, Label: id})
				}
				ctx, log := layoutdbgtest.Capture()
				pg, err := Layout(ctx, g, screen(), nil)
				require.NoError(t, err)
				var kept []map[string]any
				second := 0
				for _, r := range layoutdbgtest.Records(t, log) {
					if r["decision"] == "label_room_kept" {
						kept = append(kept, r)
					}
					if r["run"] == "label_room" {
						second++
					}
				}
				require.Len(t, kept, 1)
				var label model.PositionedEdge
				for _, e := range pg.Edges {
					if e.ID == c.edge {
						label = e
					}
				}
				if size <= bound {
					assert.Equal(t, true, kept[0]["kept"], "the second run wins")
					assert.Positive(t, second, "a second run")
					assert.False(t, label.LabelUnresolved, "%s: resolved", c.edge)
					return
				}
				assert.Equal(t, false, kept[0]["kept"], "the first run stands")
				assert.Equal(t, float64(size), kept[0]["size"])
				assert.Equal(t, float64(bound), kept[0]["max"])
				assert.EqualValues(t, 0, kept[0]["held"], "no previous carrier held any")
				assert.Zero(t, second, "no second run")
				assert.True(t, label.LabelUnresolved, "%s: the first run's label", c.edge)
			})
		}
	}
}

// Examples of a layout whose label room kept its second run, from the
// random-graph probe (-probe.spec): the labelled congruent probe's seed
// 266, and the labelled flat-edges probe's seed 279 with and without n4,
// the node the probe deletes.
const (
	keptForLabelRoom      = "testdata/a-layout-kept-for-its-label-room.json"
	labelledFlatEdges     = "testdata/labelled-flat-edges.json"
	labelledFlatEdgesLess = "testdata/labelled-flat-edges-less-a-node.json"
)

// heldRecords are the records of a layout's held labels (S13, Label
// room): previous_held, the label_room records that name a held label,
// and label_room_kept.
func heldRecords(t *testing.T, log *bytes.Buffer) (previous map[string]any, rooms []string, kept map[string]any) {
	t.Helper()
	for _, r := range layoutdbgtest.Records(t, log) {
		switch r["decision"] {
		case "previous_held":
			previous = r
		case "label_room":
			if r["held"] == true {
				rooms = append(rooms, r["edge"].(string))
			}
		case "label_room_kept":
			kept = r
		}
	}
	return previous, rooms, kept
}

// withoutHeld is h with no held labels: a carrier as written before they
// were recorded.
func withoutHeld(h *model.LayoutHints) *model.LayoutHints {
	c := *h
	c.Held = nil
	return &c
}

// TestLayout_ALayoutAnchoredOnItsOwnCarrierKeepsItsLabelRoom pins S13
// (Label room) and C18.1 on a layout whose label room kept its second run
// (S8, Label room): the labelled congruent probe's seed 266 under RIGHT
// and LEFT finds no room for the labels of n5->n1#0 and n5->n1#1 beside
// their short straight wire and keeps the run that makes room for them,
// so its carrier holds both labels (C18, held). Anchored on that carrier,
// the first run, on the second run's layers and order, finds neither
// hemmed, and leaves as many label defects as the second run: the second
// run keeps their room all the same and stands, and the layout reproduces,
// carrier included. The controls: DOWN and UP, which keep their first run
// and hold nothing. The subtests: a held label the graph no longer
// carries is ignored, a relabelled edge keeps room for its new label, and
// a text layout ignores held labels.
func TestLayout_ALayoutAnchoredOnItsOwnCarrierKeepsItsLabelRoom(t *testing.T) {
	cfg := screen()
	example := func(t *testing.T, dir model.Direction) model.Graph {
		return hemmedGraph(t, keptForLabelRoom, schema.ParseFlow, "", "", dir)
	}
	for _, dir := range []model.Direction{model.Right, model.Left, model.Down, model.Up} {
		t.Run(dir.String(), func(t *testing.T) {
			g := example(t, dir)
			fresh, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			ctx, log := layoutdbgtest.Capture()
			again, err := Layout(ctx, g, cfg, fresh.LayoutHints)
			require.NoError(t, err)
			assert.Equal(t, layoutJSON(t, fresh), layoutJSON(t, again), "C18.1: anchored on its own carrier, the layout reproduces")
			previous, rooms, kept := heldRecords(t, log)
			if dir == model.Down || dir == model.Up {
				assert.Nil(t, fresh.LayoutHints.Held, "control: the first run stands and holds nothing")
				assert.Nil(t, previous, "control: no held label to read")
				return
			}
			assert.Equal(t, map[string][]string{"n5->n1#0": {model.HeldLabel}, "n5->n1#1": {model.HeldLabel}}, fresh.LayoutHints.Held)
			require.NotNil(t, previous)
			assert.Equal(t, map[string]any{"n5->n1#0": []any{"label"}, "n5->n1#1": []any{"label"}}, previous["held"])
			assert.Empty(t, previous["stale"])
			assert.Equal(t, []string{"n5->n1#0", "n5->n1#1"}, rooms, "the room kept for both held labels")
			require.NotNil(t, kept)
			assert.Equal(t, true, kept["kept"])
			assert.EqualValues(t, 2, kept["held"])
			assert.Equal(t, kept["labels"], kept["labels_after"], "the second run saves no label defect: compared, it would lose")
		})
	}
	t.Run("a held label the graph no longer carries is ignored", func(t *testing.T) {
		g := example(t, model.Right)
		fresh, err := Layout(context.Background(), g, cfg, nil)
		require.NoError(t, err)
		prev := *fresh.LayoutHints
		prev.Held = map[string][]string{
			"n5->n1#0":   {model.HeldLabel},                   // the edge is deleted
			"n5->n1#1":   {model.HeldLabel, model.HeldToCard}, // its label removed, and it has no cardinality
			"n7->n6#0":   {"middle"},                          // no such part
			"src->n3":    {model.HeldFromCard},                // no cardinality
			"gone->n0#0": {model.HeldLabel},                   // no such edge
		}
		edited := g
		edited.Edges = slices.DeleteFunc(slices.Clone(g.Edges), func(e model.Edge) bool { return e.ID == "n5->n1#0" })
		for i := range edited.Edges {
			if edited.Edges[i].ID == "n5->n1#1" {
				edited.Edges[i].Label = ""
			}
		}
		ctx, log := layoutdbgtest.Capture()
		pg, err := Layout(ctx, edited, cfg, &prev)
		require.NoError(t, err, "stale held labels never break a layout (C18.2)")
		previous, rooms, _ := heldRecords(t, log)
		require.NotNil(t, previous)
		assert.Empty(t, previous["held"])
		assert.Equal(t, map[string]any{
			"n5->n1#0": []any{"label"}, "n5->n1#1": []any{"label", "to_card"}, "n7->n6#0": []any{"middle"},
			"src->n3": []any{"from_card"}, "gone->n0#0": []any{"label"},
		}, previous["stale"])
		assert.Empty(t, rooms, "no room kept for a stale entry")
		ignored, err := Layout(context.Background(), edited, cfg, withoutHeld(&prev))
		require.NoError(t, err)
		assert.Equal(t, layoutJSON(t, ignored), layoutJSON(t, pg), "as if the carrier held nothing")
	})
	t.Run("a relabelled edge keeps room for its new label", func(t *testing.T) {
		g := example(t, model.Right)
		fresh, err := Layout(context.Background(), g, cfg, nil)
		require.NoError(t, err)
		relabelled := g
		relabelled.Edges = slices.Clone(g.Edges)
		for i := range relabelled.Edges {
			if relabelled.Edges[i].ID == "n5->n1#1" {
				relabelled.Edges[i].Label = "a longer label than before"
			}
		}
		ctx, log := layoutdbgtest.Capture()
		pg, err := Layout(ctx, relabelled, cfg, fresh.LayoutHints)
		require.NoError(t, err)
		_, rooms, kept := heldRecords(t, log)
		assert.Equal(t, []string{"n5->n1#0", "n5->n1#1"}, rooms, "the carrier names the part, never its text")
		assert.Equal(t, true, kept["kept"])
		_, along := size.Label("a longer label than before", cfg.Size)
		for _, r := range layoutdbgtest.Records(t, log) {
			if r["decision"] == "label_room" && r["edge"] == "n5->n1#1" {
				assert.Greater(t, r["along"], along, "measured on the new label")
			}
		}
		assert.Equal(t, map[string][]string{"n5->n1#0": {model.HeldLabel}, "n5->n1#1": {model.HeldLabel}}, pg.LayoutHints.Held)
	})
	t.Run("a text layout ignores held labels", func(t *testing.T) {
		g := example(t, model.Right)
		fresh, err := Layout(context.Background(), g, cfg, nil)
		require.NoError(t, err)
		require.NotEmpty(t, fresh.LayoutHints.Held)
		ctx, log := layoutdbgtest.Capture()
		text, err := Layout(ctx, g, TextConfig(model.Right), fresh.LayoutHints)
		require.NoError(t, err)
		previous, rooms, kept := heldRecords(t, log)
		assert.Nil(t, previous, "no held label read in text")
		assert.Empty(t, rooms)
		assert.Nil(t, kept, "no second run in text")
		assert.Nil(t, text.LayoutHints.Held, "a text carrier holds nothing")
		without, err := Layout(context.Background(), g, TextConfig(model.Right), withoutHeld(fresh.LayoutHints))
		require.NoError(t, err)
		assert.Equal(t, layoutJSON(t, without), layoutJSON(t, text))
	})
}

// TestLayout_AnAnchoredGraphOverTheBoundKeepsItsFirstRun pins S8's bound
// on a layout anchored on a carrier that held room (S13, Label room; S0
// step 7): the example of a layout kept for its label room under RIGHT,
// 31 nodes and edges, its carrier holding two labels, padded with
// unlinked nodes to 40 nodes and edges and anchored on that carrier, runs
// again for the held labels and keeps that run, its carrier holding them
// again; padded to 41, it keeps its first run with no second, so its
// carrier holds nothing, and lays out as if the carrier held nothing,
// while label_room_kept still says how many labels it held.
func TestLayout_AnAnchoredGraphOverTheBoundKeepsItsFirstRun(t *testing.T) {
	const bound = 40
	cfg := screen()
	g := hemmedGraph(t, keptForLabelRoom, schema.ParseFlow, "", "", model.Right)
	fresh, err := Layout(context.Background(), g, cfg, nil)
	require.NoError(t, err)
	want := map[string][]string{"n5->n1#0": {model.HeldLabel}, "n5->n1#1": {model.HeldLabel}}
	require.Equal(t, want, fresh.LayoutHints.Held)
	require.Less(t, len(g.Nodes)+len(g.Edges), bound)
	for _, size := range []int{bound, bound + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			padded := g
			padded.Nodes = slices.Clone(g.Nodes)
			for i := 0; len(padded.Nodes)+len(padded.Edges) < size; i++ {
				id := "pad" + strconv.Itoa(i)
				padded.Nodes = append(padded.Nodes, model.Node{ID: id, Label: id})
			}
			ctx, log := layoutdbgtest.Capture()
			pg, err := Layout(ctx, padded, cfg, fresh.LayoutHints)
			require.NoError(t, err)
			second := 0
			for _, r := range layoutdbgtest.Records(t, log) {
				if r["run"] == "label_room" {
					second++
				}
			}
			_, _, kept := heldRecords(t, log)
			require.NotNil(t, kept)
			assert.EqualValues(t, 2, kept["held"])
			if size <= bound {
				assert.Equal(t, true, kept["kept"], "the held labels' run stands")
				assert.Positive(t, second, "a second run")
				assert.Equal(t, want, pg.LayoutHints.Held)
				return
			}
			assert.Equal(t, false, kept["kept"], "the first run stands")
			assert.Equal(t, float64(size), kept["size"])
			assert.Equal(t, float64(bound), kept["max"])
			assert.Zero(t, second, "no second run")
			assert.Nil(t, pg.LayoutHints.Held, "its carrier holds nothing")
			ignored, err := Layout(context.Background(), padded, cfg, withoutHeld(fresh.LayoutHints))
			require.NoError(t, err)
			assert.Equal(t, layoutJSON(t, ignored), layoutJSON(t, pg), "as if the carrier held nothing")
		})
	}
}

// TestLayout_ADeletionConvergesWithLabelledFlatEdges pins S13 (Label
// room) and C18.5 with labelled flat edges: the labelled flat-edges
// probe's seed 279 less n4, anchored on the whole graph's layout, falls
// back on n0->n8#1 on its first run under RIGHT and LEFT, then finds no
// room for n3->n7#0's label beside its short straight wire and keeps the
// second run, which routes both flat edges; its carrier lists no fallback
// and holds that label. Anchored again on that carrier, the first run
// falls back on two flat edges and finds room for every label, yet the
// second run keeps the held room, routes both flat edges again and
// stands: the deletion converges in one step. The controls: DOWN and UP
// on screen, and text in every direction.
func TestLayout_ADeletionConvergesWithLabelledFlatEdges(t *testing.T) {
	for _, dir := range []model.Direction{model.Right, model.Left, model.Down, model.Up} {
		for _, text := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s text=%v", dir, text), func(t *testing.T) {
				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				whole := hemmedGraph(t, labelledFlatEdges, schema.ParseFlow, "", "", dir)
				smaller := hemmedGraph(t, labelledFlatEdgesLess, schema.ParseFlow, "", "", dir)
				fresh, err := Layout(context.Background(), whole, cfg, nil)
				require.NoError(t, err)
				once, err := Layout(context.Background(), smaller, cfg, fresh.LayoutHints)
				require.NoError(t, err)
				twice, err := Layout(context.Background(), smaller, cfg, once.LayoutHints)
				require.NoError(t, err)
				assert.Equal(t, layoutJSON(t, once), layoutJSON(t, twice), "C18.5: a deletion converges in one step")
				if !text && (dir == model.Right || dir == model.Left) {
					assert.Equal(t, map[string][]string{"n3->n7#0": {model.HeldLabel}}, once.LayoutHints.Held)
					assert.Empty(t, once.LayoutHints.Ranked, "the second run routes both flat edges")
				} else {
					assert.Nil(t, once.LayoutHints.Held, "control: nothing held")
				}
			})
		}
	}
}
