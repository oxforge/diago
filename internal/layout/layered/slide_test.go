package layered

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/lgraph/lgraphtest"
	"github.com/oxforge/diago/internal/layout/layered/route"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// slideLevel is a hand-built text level under DOWN for terminalSlide (S9,
// Bottom-up): the nodes of specs, those named in terminals terminals one
// cell wide with no flow extent and the rest 8 x 3 cells, on the layers
// layers gives by id, each vertex at x[its id] and each edge routed along
// routes[its id].
func slideLevel(t *testing.T, specs, terminals []string, layers map[string]int, x map[string]float64, routes map[string][]model.Point) *levelLayout {
	t.Helper()
	lv := lgraphtest.Level(t, specs...)
	ls := make([]int, len(lv.Nodes))
	for i := range lv.Nodes {
		n := &lv.Nodes[i]
		n.W, n.H = 8, 3
		for _, id := range terminals {
			if n.ID == id {
				n.Terminal, n.W, n.H = true, 1, 0
			}
		}
		ls[i] = layers[n.ID]
	}
	g, err := lgraph.Build(lv, ls, nil, 1)
	require.NoError(t, err)
	xs := make([]float64, len(g.Vertices))
	for v, vx := range g.Vertices {
		xs[v] = x[vx.ID]
	}
	res := &route.Result{Edges: make([][]model.Point, len(lv.Edges))}
	for e, ed := range lv.Edges {
		res.Edges[e] = routes[ed.ID]
	}
	return &levelLayout{Level: lv, Layers: ls, Graph: g, X: xs, Route: res}
}

// TestTerminalSlide_RefusesWhatItsRunWouldMeet pins the anchor's slide
// (S9, Bottom-up) in the text profile under DOWN, InLaneGap two columns:
// terminal t's wire to n, a single point on n's in-face at 0.5, n 8
// columns wide, may shift onto every cell inside n's corners, three to
// the left and two to the right, however far beyond Span (the control). A
// shift stops at the first refusal on its side: another terminal of t's
// row within InLaneGap of the shifted run, at 2.5 against 1.5; another
// segment of the level beside the run, a column at -1.5 against -0.5,
// where t's wire is a run down to n; another end on n's face that the port
// would land on, at 1.5; a face whose corners leave no other cell, n 3
// columns wide. A wire with a bend, or with a dummy, has no slide.
func TestTerminalSlide_RefusesWhatItsRunWouldMeet(t *testing.T) {
	cfg := TextConfig(model.Down)
	point := func(x float64) []model.Point { return []model.Point{{X: x, Y: 0}} }
	for _, tc := range []struct {
		name       string
		specs      []string
		terminals  []string
		layers     map[string]int
		x          map[string]float64
		routes     map[string][]model.Point
		want       [2]float64
		ok         bool
		narrowNode bool
	}{
		{"every cell inside its corners", []string{"t->n", "u->m"}, []string{"t", "u"},
			map[string]int{"n": 1, "m": 1}, map[string]float64{"t": 0.5, "n": 0, "u": 12.5, "m": 12},
			map[string][]model.Point{"t->n#0": point(0.5), "u->m#0": point(12.5)}, [2]float64{-3, 2}, true, false},
		{"another terminal of its row", []string{"t->n", "u->m"}, []string{"t", "u"},
			map[string]int{"n": 1, "m": 1}, map[string]float64{"t": 0.5, "n": 0, "u": 2.5, "m": 12},
			map[string][]model.Point{"t->n#0": point(0.5), "u->m#0": point(2.5)}, [2]float64{-3, 0}, true, false},
		{"a segment beside the run", []string{"t->n", "w->z"}, []string{"t"},
			map[string]int{"n": 1, "w": 0, "z": 2}, map[string]float64{"t": 0.5, "n": 0, "w": -20, "z": -20, "w->z#0@1": -1.5},
			map[string][]model.Point{"t->n#0": {{X: 0.5, Y: 0}, {X: 0.5, Y: 3}}, "w->z#0": {{X: -1.5, Y: -1}, {X: -1.5, Y: 9}}}, [2]float64{0, 2}, true, false},
		{"another end on its face", []string{"t->n", "w->n"}, []string{"t"},
			map[string]int{"n": 1, "w": 0}, map[string]float64{"t": 0.5, "n": 0, "w": 20},
			map[string][]model.Point{"t->n#0": point(0.5), "w->n#0": {{X: 1.5, Y: -3}, {X: 1.5, Y: 0}}}, [2]float64{-3, 0}, true, false},
		{"no other cell inside its corners", []string{"t->n"}, []string{"t"},
			map[string]int{"n": 1}, map[string]float64{"t": 0.5, "n": 0.5},
			map[string][]model.Point{"t->n#0": point(0.5)}, [2]float64{}, false, true},
		{"a bend", []string{"t->n"}, []string{"t"},
			map[string]int{"n": 1}, map[string]float64{"t": 2.5, "n": 0},
			map[string][]model.Point{"t->n#0": {{X: 2.5, Y: 0}, {X: 2.5, Y: 1}, {X: 0.5, Y: 1}, {X: 0.5, Y: 3}}}, [2]float64{}, false, false},
		{"a dummy", []string{"t->n", "t->a", "a->n"}, []string{"t"},
			map[string]int{"a": 1, "n": 2}, map[string]float64{"t": 0.5, "a": 20, "n": 0, "t->n#0@1": 0.5},
			map[string][]model.Point{"t->n#0": {{X: 0.5, Y: 0}, {X: 0.5, Y: 9}}, "t->a#0": point(20.5), "a->n#0": {{X: 20.5, Y: 3}, {X: 20.5, Y: 9}}}, [2]float64{}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := slideLevel(t, tc.specs, tc.terminals, tc.layers, tc.x, tc.routes)
			if tc.narrowNode {
				out.Level.Nodes[1].W = 3
			}
			le := -1
			for e, ed := range out.Level.Edges {
				if ed.ID == "t->n#0" {
					le = e
				}
			}
			got, ok := terminalSlide(out, le, cfg)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestLayout_NoAnchorSlidesInACongruentGroup pins the anchor's slide (S9,
// Bottom-up; S12): a group in a set of congruent groups, or inside one,
// whose levels copy one level, gives its anchors no slide, so the copies
// keep their wires alike, while a group in no such set does. In
// testdata/hops-between-groups.json under RIGHT, unlabelled so that each
// face spreads for its ends alone (S8, Shape ports), the two interface
// groups are congruent and the channels are not; in twoDCs' two congruent
// data centers each holds a group of its own, inside the congruent one.
func TestLayout_NoAnchorSlidesInACongruentGroup(t *testing.T) {
	cfg := TextConfig(model.Right)
	nestOf := func(t *testing.T, g model.Graph) *nesting {
		t.Helper()
		g.Direction = model.Right
		ctx := context.Background()
		n, err := arrangeNested(ctx, g, size.Measure(ctx, g, cfg.Size), cfg, model.Right, nil, nil)
		require.NoError(t, err)
		return n
	}
	byName := func(n *nesting, name string) int {
		for c := range n.levels {
			if n.name(c) == name {
				return c
			}
		}
		require.Failf(t, "no group", "%s", name)
		return -1
	}
	raw, err := os.ReadFile("testdata/hops-between-groups.json")
	require.NoError(t, err)
	hops, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	n := nestOf(t, unlabelled(*hops))
	for _, name := range []string{"iface_fast", "iface_slow"} {
		c := byName(n, name)
		assert.True(t, n.congruent(c), "%s is congruent", name)
		assert.Empty(t, n.levels[c].slide, "%s: no slide", name)
	}
	for _, name := range []string{"channel1", "channel2"} {
		c := byName(n, name)
		assert.False(t, n.congruent(c), "%s is in no congruent set", name)
		assert.NotEmpty(t, n.levels[c].slide, "%s: a slide", name)
	}

	dcs := twoDCs(t)
	dcs.Groups[0].Contains, dcs.Groups[0].Children = []string{"a_in"}, []string{"a_core"}
	dcs.Groups[1].Contains, dcs.Groups[1].Children = []string{"b_in"}, []string{"b_core"}
	dcs.Groups = append(dcs.Groups,
		model.Group{ID: "a_core", Label: "Core", Contains: []string{"a_app", "a_db"}},
		model.Group{ID: "b_core", Label: "Core", Contains: []string{"b_app", "b_db"}})
	n = nestOf(t, dcs)
	require.NotEmpty(t, n.cgs, "a and b are congruent")
	for _, name := range []string{"a", "b", "a_core", "b_core"} {
		c := byName(n, name)
		assert.True(t, n.congruent(c), "%s is congruent or inside a congruent group", name)
		assert.Empty(t, n.levels[c].slide, "%s: no slide", name)
	}
	assert.False(t, n.congruent(0), "the root")
}
