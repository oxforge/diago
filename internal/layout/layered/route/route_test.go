package route

import (
	"bytes"
	"context"
	"testing"

	"github.com/oxforge/diago/internal/layout/layered/cycle"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layout/layered/rank"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var screen = Options{Clearance: 12, Span: 16, Reach: 20, BaseGap: 40, LaneGap: 8, InLaneGap: 8, Snap: 0.5, Dir: model.Down}

// graph is shaped with widths overriding node widths by id. Nodes are
// 80 x 40 (lgraphtest).
func graph(t *testing.T, widths map[string]float64, specs ...string) *lgraph.Graph {
	t.Helper()
	return shaped(t, func(lv *lgraph.Level) {
		for i := range lv.Nodes {
			if w, ok := widths[lv.Nodes[i].ID]; ok {
				lv.Nodes[i].W = w
			}
		}
	}, specs...)
}

// positions is every vertex of g's x, xs[its id].
func positions(t *testing.T, g *lgraph.Graph, xs map[string]float64) []float64 {
	t.Helper()
	x := make([]float64, len(g.Vertices))
	for v, vx := range g.Vertices {
		p, ok := xs[vx.ID]
		require.True(t, ok, "no x for %s", vx.ID)
		x[v] = p
	}
	return x
}

// routed places every vertex of g at xs[its id] and routes g; it returns
// the result and an accessor of an edge's route by id.
func routed(t *testing.T, g *lgraph.Graph, o Options, xs map[string]float64) (*Result, func(id string) []model.Point) {
	t.Helper()
	r := Route(context.Background(), g, positions(t, g, xs), o)
	return r, func(id string) []model.Point {
		for e, ed := range g.Level.Edges {
			if ed.ID == id {
				return r.Edges[e]
			}
		}
		require.Failf(t, "no edge", "%s", id)
		return nil
	}
}

// logged routes g with its vertices at xs[their ids], its decision records
// captured, and returns the records named decision (named).
func logged(t *testing.T, g *lgraph.Graph, o Options, xs map[string]float64, decision string) []map[string]any {
	t.Helper()
	ctx, buf := layoutdbgtest.Capture()
	Route(ctx, g, positions(t, g, xs), o)
	return named(t, buf, decision)
}

// named returns the decision records in log named decision, in the order
// they were logged, without the fields every record carries alike (time,
// level, msg).
func named(t *testing.T, log *bytes.Buffer, decision string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, rec := range layoutdbgtest.Records(t, log) {
		if rec["decision"] == decision {
			delete(rec, "time")
			delete(rec, "level")
			delete(rec, "msg")
			out = append(out, rec)
		}
	}
	return out
}

// rec is a route record as named returns it: decision, under S8's phase,
// with fields.
func rec(decision string, fields map[string]any) map[string]any {
	out := map[string]any{"decision": decision, "phase": "route", "module": "diago", "spec_ref": "S8"}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

// twice routes g, then replays its side attachments, as Arrange's second
// pass does (without placing again): the attached ends leave their faces.
func twice(t *testing.T, g *lgraph.Graph, o Options, xs map[string]float64) (*Result, func(id string) []model.Point) {
	t.Helper()
	first, _ := routed(t, g, o, xs)
	o.Side = first.Side
	return routed(t, g, o, xs)
}

func pts(xy ...float64) []model.Point {
	out := make([]model.Point, 0, len(xy)/2)
	for i := 0; i+1 < len(xy); i += 2 {
		out = append(out, model.Point{X: xy[i], Y: xy[i+1]})
	}
	return out
}

func assertRoute(t *testing.T, want, got []model.Point) {
	t.Helper()
	require.Len(t, got, len(want), "%v", got)
	for i := range want {
		assert.InDelta(t, want[i].X, got[i].X, 1e-6, "point %d x of %v", i, got)
		assert.InDelta(t, want[i].Y, got[i].Y, 1e-6, "point %d y of %v", i, got)
	}
}

func TestRoute_AChainRunsStraightBetweenRows(t *testing.T) {
	g := graph(t, nil, "a->b", "b->c")
	r, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 100, "c": 100})
	assert.Equal(t, []float64{0, 80, 160}, r.RowTop, "a row, then BaseGap and no lanes")
	assert.Equal(t, []float64{40, 40, 40}, r.RowH)
	assert.Equal(t, []int{0, 0}, r.Lanes)
	assertRoute(t, pts(100, 40, 100, 80), route("a->b#0"))
	assertRoute(t, pts(100, 120, 100, 160), route("b->c#0"))
}

func TestRoute_ARowIsItsTallestNodeAndEveryNodeStartsAtItsTop(t *testing.T) {
	fix := func(lv *lgraph.Level) { lv.Nodes[2].H = 60 } // b
	r, route := routed(t, shaped(t, fix, "a->c", "b->d"), screen, map[string]float64{"a": 100, "b": 300, "c": 100, "d": 300})
	assert.Equal(t, []float64{60, 40}, r.RowH)
	assert.Equal(t, []float64{0, 100}, r.RowTop)
	assertRoute(t, pts(100, 40, 100, 100), route("a->c#0"))
	assertRoute(t, pts(300, 60, 300, 100), route("b->d#0"))
}

func TestRoute_PortsLandOnTheDrawnOutline(t *testing.T) {
	g := graph(t, nil, "a->c:cylinder", "b->c")
	_, route := routed(t, g, screen, map[string]float64{"a": 100, "b": 300, "c": 200})
	got := route("a->c#0")
	end := got[len(got)-1]
	assert.InDelta(t, 200-40.0/3, end.X, 1e-6)
	top := 88.0 // one lane in the channel
	assert.InDelta(t, top+ports.Inset(model.ShapeCylinder, 80, 40, model.Down, false, ports.FaceIn, -40.0/3), end.Y, 1e-9)
	assert.Greater(t, end.Y, top, "on the cap's arc, below the box's top")
}

// TestRoute_LogsItsDecisions pins S8's records on a diamond's exit and a
// back edge: the vertex m->a leaves m from; m->a run straight on it, a's
// in-port sliding over from the slot it shares with a->m's end; then each
// end of a->m attached at a side, its end named, its chain's head on m
// (S2 reverses a->m).
func TestRoute_LogsItsDecisions(t *testing.T) {
	ctx, buf := layoutdbgtest.Capture()
	g := graph(t, nil, "m:diamond->a", "a->m")
	Route(ctx, g, []float64{200, 200}, screen)
	var decisions []string
	for _, rec := range layoutdbgtest.Records(t, buf) {
		assert.Equal(t, "route", rec["phase"])
		assert.Equal(t, "S8", rec["spec_ref"])
		decisions = append(decisions, rec["decision"].(string))
	}
	assert.Equal(t, []string{"exit_assigned", "wire_straightened", "side_attached", "side_attached", "routed"}, decisions)
	assert.Equal(t, []map[string]any{
		rec("side_attached", map[string]any{"edge": "a->m#0", "end": "head", "side": "right", "face": false}),
		rec("side_attached", map[string]any{"edge": "a->m#0", "end": "tail", "side": "right", "face": true}),
	}, named(t, buf, "side_attached"), "the ends as head and tail")
}

// TestRoute_LogsAMergedFanOut pins S8's debug record of a circle's merged
// exits: the circle and how many exits leave its bottom vertex. The replay
// takes them from the first route and records nothing new.
func TestRoute_LogsAMergedFanOut(t *testing.T) {
	ctx, buf := layoutdbgtest.Capture()
	g := graph(t, nil, "m:circle->a", "m->b", "m->c")
	first := Route(ctx, g, []float64{200, 100, 200, 300}, screen)
	replay := screen
	replay.Side = first.Side
	Route(ctx, g, []float64{200, 100, 200, 300}, replay)
	var merged []map[string]any
	for _, rec := range layoutdbgtest.Records(t, buf) {
		if rec["decision"] == "exits_merged" {
			merged = append(merged, rec)
		}
	}
	require.Len(t, merged, 1)
	assert.Equal(t, "route", merged[0]["phase"])
	assert.Equal(t, "S8", merged[0]["spec_ref"])
	assert.Equal(t, "m", merged[0]["node"])
	assert.InDelta(t, 3, merged[0]["exits"], 0)
}

// beside is diamond m's level with a long edge s->c whose dummy runs
// through m's row: m on layer 1 above its two exits' ends a and b, s on
// layer 0 and c on layer 2. m is 80 wide at 200, so its right column lies
// at 260; a sits under m, b's lone in-port at 320, s and the dummy on one
// x, dummy, and c 200 beyond it, so that the router leaves the dummy
// where it is.
func beside(t *testing.T, dummy float64) func(id string) []model.Point {
	t.Helper()
	lv := lgraphtest.Level(t, "m:diamond->a", "m->b", "s->c")
	g, err := lgraph.Build(lv, []int{1, 2, 2, 0, 2}, nil, 8)
	require.NoError(t, err)
	_, route := routed(t, g, screen, map[string]float64{
		"m": 200, "a": 200, "b": 320, "s": dummy, "s->c#0@1": dummy, "c": dummy + 200,
	})
	return route
}

// shaped runs S2 and S3 over the fixture level of specs, with fix applied
// to the level first (the groups, terminals and anchors S9 sets), and
// builds its layered graph in the declaration seed.
func shaped(t *testing.T, fix func(lv *lgraph.Level), specs ...string) *lgraph.Graph {
	t.Helper()
	lv := lgraphtest.Level(t, specs...)
	fix(lv)
	ctx := context.Background()
	reversed := cycle.Break(ctx, lv, nil)
	g, err := lgraph.Build(lv, rank.Assign(ctx, lv, reversed, nil), reversed, 8)
	require.NoError(t, err)
	return g
}

// TestRoute_ATerminalChannelCloses pins S8 (S9): the channel below a row of
// terminals closes when it holds no lane, and keeps its height when a
// terminal's wire jogs there.
func TestRoute_ATerminalChannelCloses(t *testing.T) {
	fix := func(lv *lgraph.Level) { lv.Nodes[0].Terminal, lv.Nodes[0].W, lv.Nodes[0].H = true, 8, 0 }
	res, route := routed(t, shaped(t, fix, "t->n"), screen, map[string]float64{"t": 0, "n": 0})
	assert.Equal(t, []float64{0, 0}, res.RowTop, "straight: the rows meet")
	assert.Equal(t, pts(0, 0), route("t->n#0"), "a zero-length piece the join drops (S9)")
	res, _ = routed(t, shaped(t, fix, "t->n"), screen, map[string]float64{"t": 30, "n": 0})
	assert.Equal(t, []float64{0, 48}, res.RowTop, "a jog keeps BaseGap and its lane")
}

// text is the S14 text Config's routing under DOWN, in cells.
var text = Options{Gap: 5, Clearance: 2, Span: 1, Reach: 3, BaseGap: 3, LaneGap: 1, InLaneGap: 2, Snap: 0.5, Dir: model.Down, Text: true}

// TestRoute_AChannelKeepsALabelsRoom pins S8 (Label room, Rows and
// channels): a hop between two nodes of adjacent layers that keeps room
// for its label makes its channel at least that tall, its lanes centered
// in it, and logs channel_held. The controls: the same level without the
// room, and the room on a hop that joins no two nodes (a terminal's) or
// on an edge that spans two layers, which keep the channel as lanes make
// it.
func TestRoute_AChannelKeepsALabelsRoom(t *testing.T) {
	xs := map[string]float64{"a": 100, "b": 100, "c": 300}
	hold := func(id string, along float64) func(lv *lgraph.Level) {
		return func(lv *lgraph.Level) {
			for e := range lv.Edges {
				if lv.Edges[e].ID == id {
					lv.Edges[e].Hold.Along = along
				}
			}
		}
	}
	t.Run("held", func(t *testing.T) {
		g := shaped(t, hold("a->b#0", 100), "a->b", "a->c")
		res, route := routed(t, g, screen, xs)
		assert.Equal(t, []float64{0, 140}, res.RowTop, "the channel holds the room: 100 tall")
		require.Len(t, route("a->c#0"), 4)
		assert.InDelta(t, 90, route("a->c#0")[1].Y, 1e-9, "its lane centered in it")
		assert.Equal(t, []map[string]any{rec("channel_held", map[string]any{"channel": float64(0), "from": float64(48), "to": float64(100)})},
			logged(t, g, screen, xs, "channel_held"))
	})
	t.Run("control: no room", func(t *testing.T) {
		res, route := routed(t, shaped(t, func(*lgraph.Level) {}, "a->b", "a->c"), screen, xs)
		assert.Equal(t, []float64{0, 88}, res.RowTop, "BaseGap and one lane")
		require.Len(t, route("a->c#0"), 4)
		assert.InDelta(t, 64, route("a->c#0")[1].Y, 1e-9)
	})
	t.Run("control: a room shorter than the channel", func(t *testing.T) {
		res, _ := routed(t, shaped(t, hold("a->b#0", 30), "a->b", "a->c"), screen, xs)
		assert.Equal(t, []float64{0, 88}, res.RowTop)
	})
	t.Run("control: a terminal's hop", func(t *testing.T) {
		fix := func(lv *lgraph.Level) {
			hold("t->n#0", 100)(lv)
			lv.Nodes[0].Terminal, lv.Nodes[0].W, lv.Nodes[0].H = true, 8, 0
		}
		res, _ := routed(t, shaped(t, fix, "t->n"), screen, map[string]float64{"t": 30, "n": 0})
		assert.Equal(t, []float64{0, 48}, res.RowTop, "a jog keeps BaseGap and its lane")
	})
	t.Run("control: a long edge", func(t *testing.T) {
		res, _ := routed(t, shaped(t, hold("a->c#0", 100), "a->b", "b->c", "a->c"), screen, map[string]float64{"a": 100, "b": 100, "c": 100, "a->c#0@1": 160})
		assert.Equal(t, []float64{0, 88, 176}, res.RowTop, "each channel as its lanes make it")
	})
}

// TestRoute_AChannelKeepsAFlatLabelsRoomBetweenGroups pins S8 (Rows and
// channels; S9, Flat edges, Room for its label): two nodes of a level,
// sibling groups a labelled flat edge joins, that lie in adjacent layers
// make the channel between them at least their room along, in either
// order, the largest of two rooms between them, and log channel_held. The
// controls: a room shorter than the channel, and a pair two layers apart
// or in one layer, which keep each channel as its lanes make it.
func TestRoute_AChannelKeepsAFlatLabelsRoomBetweenGroups(t *testing.T) {
	apart := func(rooms ...lgraph.Apart) func(lv *lgraph.Level) {
		return func(lv *lgraph.Level) { lv.Apart = rooms }
	}
	xs := map[string]float64{"a": 100, "b": 100, "c": 100, "d": 300}
	t.Run("held", func(t *testing.T) {
		for _, p := range []lgraph.Apart{{A: 0, B: 1, Along: 100}, {A: 1, B: 0, Along: 100}} {
			g := shaped(t, apart(p), "a->b")
			res, _ := routed(t, g, screen, xs)
			assert.Equal(t, []float64{0, 140}, res.RowTop, "the channel holds the room: 100 tall")
			assert.Equal(t, []map[string]any{rec("channel_held", map[string]any{"channel": float64(0), "from": float64(40), "to": float64(100)})},
				logged(t, g, screen, xs, "channel_held"))
		}
	})
	t.Run("the largest of two rooms", func(t *testing.T) {
		res, _ := routed(t, shaped(t, apart(lgraph.Apart{A: 0, B: 1, Along: 60}, lgraph.Apart{A: 1, B: 0, Along: 90}), "a->b"), screen, xs)
		assert.Equal(t, []float64{0, 130}, res.RowTop)
	})
	t.Run("control: a room shorter than the channel", func(t *testing.T) {
		res, _ := routed(t, shaped(t, apart(lgraph.Apart{A: 0, B: 1, Along: 30}), "a->b"), screen, xs)
		assert.Equal(t, []float64{0, 80}, res.RowTop)
	})
	t.Run("control: two layers apart, or one layer", func(t *testing.T) {
		res, _ := routed(t, shaped(t, apart(lgraph.Apart{A: 0, B: 2, Along: 100}), "a->b", "b->c"), screen, xs)
		assert.Equal(t, []float64{0, 80, 160}, res.RowTop, "a and c two layers apart")
		res, _ = routed(t, shaped(t, apart(lgraph.Apart{A: 0, B: 2, Along: 100}), "a->b", "d"), screen, xs)
		assert.Equal(t, []float64{0, 80}, res.RowTop, "a and d in one layer")
	})
}
