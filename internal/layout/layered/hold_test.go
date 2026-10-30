package layered

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/size"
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
}{
	{"flow", "testdata/a-label-hemmed-between-two-nodes.json", schema.ParseFlow, "svc->cache#0", ""},
	{"class", "testdata/a-relation-label-hemmed-between-two-classes.json", schema.ParseClass, "settled-by", ""},
	{"flow_two_lines", "testdata/a-label-hemmed-between-two-nodes.json", schema.ParseFlow, "svc->cache#0", "async refresh\nevery minute"},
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
// them grows to hold the label and the ports beside its wire spread, so
// on the layout laid out again the label and the cardinalities resolve
// (C14.4), the label beside its own wire between the two nodes, at no
// more than OwnSlack nearer another wire than its own (S10). A label of
// two lines takes room for its whole block. The controls: DOWN and UP,
// where the label resolves on the first layout and nothing keeps room.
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
			})
		}
	}
}

// TestHoldRoom_AFaceSpreadsItsPortsForALabel pins S8 (Label room): a face
// that holds an end of an edge keeping room for its label, beside another
// end, widens its node to the width whose usable span is that room times
// its ends plus one, at the end the room names (From or To, a reversed
// edge's swapped), and logs label_room_widened. A face with one end, a
// group, a terminal and a pinned node keep their widths.
func TestHoldRoom_AFaceSpreadsItsPortsForALabel(t *testing.T) {
	cfg := screen()
	widths := func(lv *lgraph.Level) map[string]float64 {
		out := map[string]float64{}
		for _, n := range lv.Nodes {
			out[n.ID] = n.W
		}
		return out
	}
	hold := func(lv *lgraph.Level, id string, from, to float64) {
		for e := range lv.Edges {
			if lv.Edges[e].ID == id {
				lv.Edges[e].Hold.Across = [2]float64{from, to}
			}
		}
	}
	t.Run("the out-face of a fan-out", func(t *testing.T) {
		lv := lgraphtest.Level(t, "a->b", "a->c", "a->d")
		hold(lv, "a->c#0", 30, 30)
		ctx, log := layoutdbgtest.Capture()
		holdRoom(ctx, lv, nil, cfg, model.Right)
		assert.Equal(t, map[string]float64{"a": 120, "b": 80, "c": 80, "d": 80}, widths(lv), "a's three ends 30 apart; c's in-face holds one end")
		var recs []map[string]any
		for _, r := range layoutdbgtest.Records(t, log) {
			if r["decision"] == "label_room_widened" {
				recs = append(recs, r)
			}
		}
		require.Len(t, recs, 1)
		assert.Equal(t, "a", recs[0]["node"])
		assert.InDelta(t, 80, recs[0]["from"], 1e-9)
		assert.InDelta(t, 120, recs[0]["to"], 1e-9)
	})
	t.Run("only the end the room names", func(t *testing.T) {
		lv := lgraphtest.Level(t, "a->b", "a->c", "a->d")
		hold(lv, "a->c#0", 0, 30)
		holdRoom(context.Background(), lv, nil, cfg, model.Right)
		assert.Equal(t, map[string]float64{"a": 80, "b": 80, "c": 80, "d": 80}, widths(lv))
	})
	t.Run("a reversed edge's ends swap", func(t *testing.T) {
		lv := lgraphtest.Level(t, "a->b", "a->c", "c->a")
		hold(lv, "c->a#0", 30, 0)
		reversed := []bool{false, false, true}
		holdRoom(context.Background(), lv, reversed, cfg, model.Right)
		assert.InDelta(t, 30*3, widths(lv)["c"], 1e-9, "c, its From end, is the reversed edge's lower end: its in-face holds that end and a->c's, 30 apart")
		assert.InDelta(t, 80, widths(lv)["a"], 1e-9, "a, its To end, keeps no room")
	})
	t.Run("a cylinder's side lines under RIGHT", func(t *testing.T) {
		lv := lgraphtest.Level(t, "a:cylinder->b", "a->c", "a->d")
		hold(lv, "a->c#0", 30, 30)
		holdRoom(context.Background(), lv, nil, cfg, model.Right)
		assert.InDelta(t, 120/(1-2*0.18), widths(lv)["a"], 1e-9)
	})
	for _, fix := range []struct {
		name string
		set  func(n *lgraph.Node)
	}{
		{"control: a group", func(n *lgraph.Node) { n.Group = true }},
		{"control: a terminal", func(n *lgraph.Node) { n.Terminal = true }},
		{"control: a pinned node", func(n *lgraph.Node) { n.Shape = model.ShapeDiamond }},
	} {
		t.Run(fix.name, func(t *testing.T) {
			lv := lgraphtest.Level(t, "a->b", "a->c", "a->d")
			fix.set(&lv.Nodes[0])
			hold(lv, "a->c#0", 30, 30)
			holdRoom(context.Background(), lv, nil, cfg, model.Right)
			assert.InDelta(t, 80, widths(lv)["a"], 1e-9)
		})
	}
}

// TestHemmed_TheRoomOfAHemmedLabel pins S8 (Label room) on the first
// layout: an unresolved label beside a straight wire between two nodes,
// shorter than the label along the flow plus the label gap at each end,
// takes room along the flow for the label and its reach at each end,
// the label gap or a cardinality's first spot, and across it for the
// label and the gaps less OwnSlack at both ends; an unresolved
// cardinality beside a straight wire takes room across at its end only.
// Extents are the engine's, swapped under RIGHT and LEFT. Nothing keeps
// room for a resolved label, a wire long enough, a bent wire or a text
// layout.
func TestHemmed_TheRoomOfAHemmedLabel(t *testing.T) {
	cfg := screen()
	text := "async refresh"
	w, h := size.Label(text, cfg.Size)
	card := "0..*"
	cw, _ := size.Label(card, cfg.Size)
	graphOf := func(label, from, to string) model.Graph {
		return model.Graph{
			Nodes: []model.Node{{ID: "a"}, {ID: "b"}},
			Edges: []model.Edge{{ID: "e", From: "a", To: "b", Label: label, FromCard: from, ToCard: to}},
		}
	}
	laid := func(pts []model.Point, unresolved, fromUnresolved bool, g model.Graph) *model.PositionedGraph {
		pe := model.PositionedEdge{ID: "e", Points: pts, LabelUnresolved: unresolved}
		if g.Edges[0].FromCard != "" {
			pe.FromCard = &model.EndLabel{Text: g.Edges[0].FromCard, Unresolved: fromUnresolved}
		}
		if g.Edges[0].ToCard != "" {
			pe.ToCard = &model.EndLabel{Text: g.Edges[0].ToCard}
		}
		return &model.PositionedGraph{Edges: []model.PositionedEdge{pe}}
	}
	straight := []model.Point{{X: 0, Y: 0}, {X: 0, Y: 48}}
	gap, slack := cfg.LabelGap, cfg.OwnSlack
	t.Run("a sideways label longer than its wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		got := hemmed(context.Background(), g, cfg, model.Right, laid(straight, true, false, g))
		assert.Equal(t, holds{"e": {Along: w + 2*gap, Across: [2]float64{h + 2*gap - slack, h + 2*gap - slack}}}, got)
	})
	t.Run("the reach of a cardinality at its nodes", func(t *testing.T) {
		g := graphOf(text, "", card)
		got := hemmed(context.Background(), g, cfg, model.Right, laid(straight, true, false, g))
		assert.InDelta(t, w+2*(cfg.CardStep+cw/2), got["e"].Along, 1e-9, "the card's extent along the flow is its width under RIGHT")
	})
	t.Run("an unresolved cardinality, at its end", func(t *testing.T) {
		g := graphOf("", card, "")
		got := hemmed(context.Background(), g, cfg, model.Down, laid([]model.Point{{X: 0, Y: 0}, {X: 0, Y: 200}}, false, true, g))
		assert.Equal(t, holds{"e": {Across: [2]float64{cw + 2*cfg.CardStep - slack, 0}}}, got, "the card's extent across the flow is its width under DOWN")
	})
	t.Run("control: a resolved label", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(straight, false, false, g)))
	})
	t.Run("control: a wire long enough", func(t *testing.T) {
		g := graphOf(text, "", "")
		long := []model.Point{{X: 0, Y: 0}, {X: 0, Y: w + 2*gap}}
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(long, true, false, g)))
	})
	t.Run("control: a bent wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		bent := []model.Point{{X: 0, Y: 0}, {X: 0, Y: 24}, {X: 30, Y: 24}, {X: 30, Y: 48}}
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Right, laid(bent, true, false, g)))
	})
	t.Run("control: upright, the label shorter than its wire", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, cfg, model.Down, laid(straight, true, false, g)))
	})
	t.Run("control: the text profile", func(t *testing.T) {
		g := graphOf(text, "", "")
		assert.Nil(t, hemmed(context.Background(), g, TextConfig(model.Right), model.Right, laid(straight, true, false, g)))
	})
}

// TestDefects_CountsWhatTheSecondRunMustLessen pins what S8's second run
// is measured by (Label room, S0 step 7): the labels and cardinalities S10
// left unresolved and the titles it left blocked, each once.
func TestDefects_CountsWhatTheSecondRunMustLessen(t *testing.T) {
	pg := &model.PositionedGraph{
		Edges: []model.PositionedEdge{
			{ID: "a", LabelUnresolved: true, FromCard: &model.EndLabel{Unresolved: true}, ToCard: &model.EndLabel{}},
			{ID: "b", ToCard: &model.EndLabel{Unresolved: true}},
			{ID: "c"},
		},
		Groups: []model.PositionedGroup{{ID: "g", LabelBlocked: true}, {ID: "h"}},
	}
	assert.Equal(t, 4, defects(pg))
	assert.Equal(t, 0, defects(&model.PositionedGraph{Edges: []model.PositionedEdge{{ID: "c"}}}))
}
