package layered

import (
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/flat"
	"github.com/oxforge/diago/internal/layout/metrics"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// flatten is g with the edges ids flat.
func flatten(g model.Graph, ids ...string) model.Graph {
	g.Edges = slices.Clone(g.Edges)
	for i := range g.Edges {
		if slices.Contains(ids, g.Edges[i].ID) {
			g.Edges[i].Flat = true
		}
	}
	return g
}

// layFlat lays g out under dir in the screen profile, or in the text
// profile when text, with the decision log armed, checks the result
// against the output contract (C2-C17) under that profile's values, and
// returns it with its records of phase flat, each as its decision and
// its edge.
func layFlat(t *testing.T, g model.Graph, dir model.Direction, text bool) (*model.PositionedGraph, []string) {
	t.Helper()
	pg, recs := layLogged(t, g, dir, text)
	var flat []string
	for _, rec := range recs {
		if rec["phase"] == "flat" {
			flat = append(flat, fmt.Sprint(rec["decision"], " ", rec["edge"]))
		}
	}
	return pg, flat
}

// layLogged is layFlat with every record, each decoded.
func layLogged(t *testing.T, g model.Graph, dir model.Direction, text bool) (*model.PositionedGraph, []map[string]any) {
	t.Helper()
	g.Direction = dir
	cfg, lim := screen(), contract.ScreenLimits()
	if text {
		cfg, lim = TextConfig(dir), contract.TextLimits(dir)
	}
	ctx, buf := layoutdbgtest.Capture()
	pg, err := Layout(ctx, g, cfg, nil)
	require.NoError(t, err)
	for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
		t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
	}
	return pg, layoutdbgtest.Records(t, buf)
}

// along is a point's coordinate along the flow under dir, in the output
// frame, downstream larger.
func along(p model.Point, dir model.Direction) float64 {
	a, _ := flowAxis(p, dir)
	if dir == model.Up || dir == model.Left {
		return -a
	}
	return a
}

func center(n model.PositionedNode) model.Point { return model.Point{X: n.X, Y: n.Y} }

// sideAt reports whether p lies on one of n's two side faces under dir,
// the faces a straight run across the flow joins.
func sideAt(n model.PositionedNode, p model.Point, dir model.Direction) bool {
	b := box(n)
	if dir == model.Right || dir == model.Left {
		return (math.Abs(p.Y-b[1]) < 1e-6 || math.Abs(p.Y-b[3]) < 1e-6) && p.X > b[0] && p.X < b[2]
	}
	return (math.Abs(p.X-b[0]) < 1e-6 || math.Abs(p.X-b[2]) < 1e-6) && p.Y > b[1] && p.Y < b[3]
}

// twoChains is two chains, a1 -> a2 and b1 -> b2, whose heads a1 -> b1
// joins, labelled sync.
func twoChains(t *testing.T) model.Graph {
	g := graph(t, nil, "a1->a2", "b1->b2", "a1->b1")
	g.Edges[2].Label = "sync"
	return g
}

// TestLayout_AFlatEdgeRanksNothing pins S9's Flat edges: a flat edge
// takes no part in the layering, so the two chains' heads it joins lie
// side by side on one row, where it runs straight across the flow between
// their facing sides, its label placed (S10), and with nothing fallen
// back the layout keeps no other carrier (KeptFlat); the same edge not
// flat puts b1 a layer below a1. Every direction, both profiles.
func TestLayout_AFlatEdgeRanksNothing(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			pg, recs := layFlat(t, flatten(twoChains(t), "a1->b1#0"), dir, text)
			a1, b1 := positioned(t, pg, "a1"), positioned(t, pg, "b1")
			assert.InDelta(t, along(center(a1), dir), along(center(b1), dir), 1e-6, "%s text=%v: a1 and b1 on one row", dir, text)
			e := edge(t, pg, "a1->b1#0")
			require.Len(t, e.Points, 2, "%s text=%v: one straight run: %v", dir, text, e.Points)
			assert.InDelta(t, along(e.Points[0], dir), along(e.Points[1], dir), 1e-6, "%s text=%v: across the flow", dir, text)
			assert.True(t, sideAt(a1, e.Points[0], dir), "%s text=%v: from a1's side %v", dir, text, e.Points)
			assert.True(t, sideAt(b1, e.Points[1], dir), "%s text=%v: into b1's side %v", dir, text, e.Points)
			assert.False(t, e.FlatRanked, "%s text=%v", dir, text)
			assert.Nil(t, pg.KeptFlat, "%s text=%v", dir, text)
			assert.Equal(t, []string{"flat_edge_routed a1->b1#0"}, recs, "%s text=%v", dir, text)
			require.NotNil(t, e.LabelPos, "%s text=%v: the flat edge's label is placed", dir, text)
			assert.False(t, e.LabelUnresolved, "%s text=%v", dir, text)

			pg, _ = layFlat(t, twoChains(t), dir, text)
			a1, b1 = positioned(t, pg, "a1"), positioned(t, pg, "b1")
			assert.Greater(t, along(center(b1), dir), along(center(a1), dir)+a1.Height/2, "%s text=%v: not flat, b1 a layer below", dir, text)
		}
	}
}

// partnerFile is the public remake of a flat-only node beside its
// partner: Web -> API -> Primary, and Standby, whose only edge is the
// flat replication edge from Primary.
const partnerFile = "a-flat-only-node-beside-its-partner.json"

// besides reports where node id lies against node partner in pg's root
// scope, read off the carrier (C18): on partner's layer, and next to it
// in that layer's order.
func besides(t *testing.T, pg *model.PositionedGraph, id, partner string) (onLayer, next bool) {
	t.Helper()
	sc := pg.LayoutHints.Scopes[""]
	l, ok := sc.Layers[id]
	require.True(t, ok, "%s in the root scope", id)
	return l == sc.Layers[partner], l == sc.Layers[partner] && (sc.Order[id] == sc.Order[partner]+1 || sc.Order[id] == sc.Order[partner]-1)
}

// follows is the partner the isolated_placed records among recs name for
// node id, the last run's, or "" when none does.
func follows(recs []map[string]any, id string) string {
	out := ""
	for _, rec := range recs {
		if rec["decision"] == "isolated_placed" && rec["node"] == id {
			out, _ = rec["follows"].(string)
		}
	}
	return out
}

// TestLayout_AFlatOnlyNodeSitsBesideItsPartner pins S3's and S6's flat
// partners on testdata/a-flat-only-node-beside-its-partner.json, in every
// direction and both profiles: Standby, whose only edge is Primary's
// flat replication edge, follows Primary (isolated_placed), takes its
// layer (S3) and its place next to it in the layer (S6), and the
// replication runs straight across the flow between their facing sides
// (S9, Flat edges); anchored on its own carrier the layout repeats
// (C18.1). The subtests: of two ranked partners Standby follows the first
// in edge order; inside a group with its partner it follows it there,
// through the whole-graph seed (S9) and the group's level; a node that
// only a deletion leaves with flat edges
// (Monitor's edge into Standby gone) follows its partner at once,
// anchored on the layout before it, leaving the layer it adopted, and the
// layout anchored on that one repeats it (C18.5); and the controls, a
// flat pair with no ordinary edge and a partner in another group, place
// the flat-only node as any isolated node, exactly where it lies without
// the flat edge.
func TestLayout_AFlatOnlyNodeSitsBesideItsPartner(t *testing.T) {
	dirs := []model.Direction{model.Down, model.Up, model.Right, model.Left}
	for _, dir := range dirs {
		for _, text := range []bool{false, true} {
			pg, recs := layLogged(t, readFlow(t, partnerFile, dir), dir, text)
			onLayer, next := besides(t, pg, "standby", "primary")
			assert.True(t, onLayer, "%s text=%v: Standby on Primary's layer", dir, text)
			assert.True(t, next, "%s text=%v: Standby next to Primary", dir, text)
			assert.Equal(t, "primary", follows(recs, "standby"), "%s text=%v", dir, text)
			rep := edge(t, pg, "primary->standby#0")
			require.False(t, rep.FlatRanked, "%s text=%v: the replication routed flat", dir, text)
			assert.Equal(t, "straight", routed(t, recs, "primary->standby#0")["kind"], "%s text=%v", dir, text)
			require.Len(t, rep.Points, 2, "%s text=%v: one run", dir, text)
			assert.InDelta(t, along(rep.Points[0], dir), along(rep.Points[1], dir), 1e-6, "%s text=%v: across the flow", dir, text)

			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			again, _ := anchored(t, readFlow(t, partnerFile, dir), cfg, pg.LayoutHints)
			assert.Equal(t, layoutJSON(t, pg), layoutJSON(t, again), "%s text=%v: anchored on its own carrier", dir, text)
		}
	}
	t.Run("of two ranked partners, the first in edge order", func(t *testing.T) {
		for _, first := range []string{"api", "primary"} {
			second := map[string]string{"api": "primary", "primary": "api"}[first]
			for _, dir := range dirs {
				for _, text := range []bool{false, true} {
					g := readFlow(t, partnerFile, dir)
					g.Edges = append(g.Edges[:2:2],
						model.Edge{ID: first + "->standby#0", From: first, To: "standby", Flat: true},
						model.Edge{ID: second + "->standby#0", From: second, To: "standby", Flat: true})
					pg, recs := layLogged(t, g, dir, text)
					onLayer, next := besides(t, pg, "standby", first)
					assert.True(t, onLayer && next, "%s text=%v: Standby beside %s", dir, text, first)
					assert.Equal(t, first, follows(recs, "standby"), "%s text=%v", dir, text)
					assert.Equal(t, "straight", routed(t, recs, first+"->standby#0")["kind"], "%s text=%v", dir, text)
				}
			}
		}
	})
	t.Run("a partner in the node's own group", func(t *testing.T) {
		for _, dir := range dirs {
			for _, text := range []bool{false, true} {
				g := grouped(readFlow(t, partnerFile, dir), model.Group{ID: "site", Label: "Site", Contains: []string{"primary", "standby"}})
				pg, recs := layLogged(t, g, dir, text)
				sc := pg.LayoutHints.Scopes["site"]
				assert.Equal(t, sc.Layers["primary"], sc.Layers["standby"], "%s text=%v: Standby on Primary's layer in Site", dir, text)
				assert.Contains(t, []int{-1, 1}, sc.Order["standby"]-sc.Order["primary"], "%s text=%v: Standby next to Primary in Site", dir, text)
				assert.Equal(t, "primary", follows(recs, "standby"), "%s text=%v", dir, text)
				assert.Equal(t, "straight", routed(t, recs, "primary->standby#0")["kind"], "%s text=%v", dir, text)
			}
		}
	})
	t.Run("a node a deletion leaves with flat edges only", func(t *testing.T) {
		for _, text := range []bool{false, true} {
			cfg := screen()
			if text {
				cfg = TextConfig(model.Down)
			}
			g := readFlow(t, partnerFile, model.Down)
			g.Nodes = append(g.Nodes, model.Node{ID: "monitor", Label: "Monitor"})
			g.Edges = append(g.Edges, model.Edge{ID: "monitor->standby#0", From: "monitor", To: "standby"})
			before, _ := anchored(t, g, cfg, nil)
			onLayer, _ := besides(t, before, "standby", "api")
			require.True(t, onLayer, "text=%v: Monitor ranks Standby on API's layer", text)
			require.Empty(t, before.LayoutHints.Ranked, "text=%v: the replication routed flat", text)
			once, _ := anchored(t, without(g, "monitor"), cfg, before.LayoutHints)
			onLayer, next := besides(t, once, "standby", "primary")
			assert.True(t, onLayer && next, "text=%v: Standby beside Primary once Monitor is gone, its adopted layer left", text)
			twice, _ := anchored(t, without(g, "monitor"), cfg, once.LayoutHints)
			assert.Equal(t, layoutJSON(t, once), layoutJSON(t, twice), "text=%v", text)
		}
	})
	t.Run("the control: a flat pair with no ordinary edge", func(t *testing.T) {
		for _, text := range []bool{false, true} {
			pg, recs := layLogged(t, flatten(graph(t, nil, "a->b", "a->c", "b->d", "m->n"), "m->n#0"), model.Down, text)
			alone, _ := layFlat(t, graph(t, nil, "a->b", "a->c", "b->d", "m", "n"), model.Down, text)
			assert.Equal(t, alone.Nodes, pg.Nodes, "text=%v: every node where it lies without the flat edge", text)
			assert.Empty(t, follows(recs, "m")+follows(recs, "n"), "text=%v", text)
			assert.False(t, edge(t, pg, "m->n#0").FlatRanked, "text=%v", text)
		}
	})
	t.Run("the control: a partner in another group", func(t *testing.T) {
		for _, text := range []bool{false, true} {
			g := grouped(readFlow(t, partnerFile, model.Down), model.Group{ID: "site", Label: "Site", Contains: []string{"primary"}})
			pg, recs := layLogged(t, g, model.Down, text)
			cut := g
			cut.Edges = g.Edges[:2]
			alone, _ := layFlat(t, cut, model.Down, text)
			assert.Equal(t, alone.Nodes, pg.Nodes, "text=%v: every node where it lies without the flat edge", text)
			assert.Empty(t, follows(recs, "standby"), "text=%v", text)
		}
	})
}

// TestLayout_AFollowerTakesTheSideWhereLessStandsInItsWay pins S6's
// flat partners' side, in every direction and both profiles, each layout
// checked against the contract (layLogged) and anchored on its own
// carrier byte-identically (C18.1): a follower takes the side of its
// partner that counts fewer of the followers put there before it, the
// partner's other flat partners lying there and, on the right, its
// self-loops, so that every flat edge runs straight across the flow,
// crossing nothing, its label resolved and, in text, drawn. Two standbys
// of one primary, both declared after it, sit on its two sides
// (testdata/two-flat-only-nodes-beside-one-partner.json); on two sites,
// each a primary with a standby joined by a replication between the
// primaries, labelled or not, each standby sits away from the other site
// (testdata/flat-only-nodes-on-two-sites.json); and a standby leaves the
// face its primary's self-loop takes
// (testdata/a-flat-only-node-beside-a-self-loop.json). With the side
// taken from the seed alone, the outer standby, the replication between
// the sites and the standby's wire across the loop fell back or lost
// their labels.
func TestLayout_AFollowerTakesTheSideWhereLessStandsInItsWay(t *testing.T) {
	side := func(t *testing.T, pg *model.PositionedGraph, scope, id, partner string) int {
		t.Helper()
		sc := pg.LayoutHints.Scopes[scope]
		require.Equal(t, sc.Layers[partner], sc.Layers[id], "%s on %s's layer", id, partner)
		return sc.Order[id] - sc.Order[partner]
	}
	cases := []struct {
		name, file string
		unlabel    bool
		sides      func(t *testing.T, pg *model.PositionedGraph) bool
	}{
		{"two followers of one partner", "two-flat-only-nodes-beside-one-partner.json", false, func(t *testing.T, pg *model.PositionedGraph) bool {
			return side(t, pg, "", "s1", "primary") == 1 && side(t, pg, "", "s2", "primary") == -1
		}},
		{"a follower on each site", "flat-only-nodes-on-two-sites.json", false, func(t *testing.T, pg *model.PositionedGraph) bool {
			root := pg.LayoutHints.Scopes[""]
			return root.Order["east"] < root.Order["west"] && side(t, pg, "east", "s1", "p1") == -1 && side(t, pg, "west", "s2", "p2") == 1
		}},
		{"a follower on each site, unlabelled", "flat-only-nodes-on-two-sites.json", true, func(t *testing.T, pg *model.PositionedGraph) bool {
			root := pg.LayoutHints.Scopes[""]
			return root.Order["east"] < root.Order["west"] && side(t, pg, "east", "s1", "p1") == -1 && side(t, pg, "west", "s2", "p2") == 1
		}},
		{"a follower beside a self-loop", "a-flat-only-node-beside-a-self-loop.json", false, func(t *testing.T, pg *model.PositionedGraph) bool {
			return side(t, pg, "", "standby", "primary") == -1
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
				for _, text := range []bool{false, true} {
					g := readFlow(t, tc.file, dir)
					if tc.unlabel {
						g.Edges = slices.Clone(g.Edges)
						for i := range g.Edges {
							g.Edges[i].Label = ""
						}
					}
					pg, recs := layLogged(t, g, dir, text)
					assert.True(t, tc.sides(t, pg), "%s text=%v: the followers' sides", dir, text)
					for i, e := range pg.Edges {
						if !g.Edges[i].Flat {
							continue
						}
						require.False(t, e.FlatRanked, "%s text=%v: %s routed flat", dir, text, e.ID)
						rec := routed(t, recs, e.ID)
						assert.Equal(t, "straight", rec["kind"], "%s text=%v: %s", dir, text, e.ID)
						assert.EqualValues(t, 0, rec["crossings"], "%s text=%v: %s", dir, text, e.ID)
					}
					for _, e := range pg.Edges {
						if e.Label != "" {
							require.NotNil(t, e.LabelPos, "%s text=%v: %s's label placed", dir, text, e.ID)
							assert.False(t, e.LabelUnresolved, "%s text=%v: %s's label resolved", dir, text, e.ID)
						}
					}
					if text {
						assert.Zero(t, probeDropped(pg), "%s: no label dropped", dir)
					}
					cfg := screen()
					if text {
						cfg = TextConfig(dir)
					}
					again, _ := anchored(t, g, cfg, pg.LayoutHints)
					assert.Equal(t, layoutJSON(t, pg), layoutJSON(t, again), "%s text=%v: anchored on its own carrier", dir, text)
				}
			}
		})
	}
}

// TestLayout_CongruentGroupsKeepTheirOwnFlatLabelRooms pins S12's
// detection with S9's room for a flat edge's label (Flat edges, Room for
// its label) on testdata/congruent-regions-with-flat-labels-of-two-lengths.json,
// in every direction and both profiles: Region 1 and Region 2, which LB
// feeds, each hold two groups A and B joined by a labelled flat edge, r
// in Region 1 and a much longer one in Region 2. The two regions keep
// different rooms between their groups, so Region 2 does not copy Region
// 1's level (congruence_degraded, flat_rooms) and keeps its own room:
// each label lies between its two groups' frames, crossing neither side
// and lying inside neither, and under DOWN and UP no label takes a spot
// over a frame (label_on_border). Under RIGHT and LEFT the long label,
// whose width lies along the flow, still reaches past Region 2's own
// frame, which no room widens. Copying Region 1's level, Region 2 took
// its gap for r and laid the long label over both frames. Anchored on its
// own carrier the layout repeats (C18.1). The control: with labels of one
// length the regions stay congruent and Region 2 copies Region 1, the room
// holding in both.
func TestLayout_CongruentGroupsKeepTheirOwnFlatLabelRooms(t *testing.T) {
	const file = "congruent-regions-with-flat-labels-of-two-lengths.json"
	check := func(t *testing.T, g model.Graph, dir model.Direction, text bool) (*model.PositionedGraph, []map[string]any) {
		t.Helper()
		pg, recs := layLogged(t, g, dir, text)
		for _, pair := range [][3]string{{"r1", "a1", "b1"}, {"r2", "a2", "b2"}} {
			rep := edge(t, pg, pair[0])
			require.False(t, rep.FlatRanked, "%s text=%v: %s routed flat", dir, text, pair[0])
			require.Len(t, rep.Points, 2, "%s text=%v: %s one run", dir, text, pair[0])
			horizontal := math.Abs(rep.Points[0].Y-rep.Points[1].Y) < 1e-6
			a, b := group(t, pg, pair[1]), group(t, pg, pair[2])
			assert.GreaterOrEqual(t, clearBetween(a, b, horizontal), labelRoom(rep, horizontal, text)-1e-6, "%s text=%v: %s's gap holds its label and two gaps", dir, text, pair[0])
			require.NotNil(t, rep.LabelPos, "%s text=%v", dir, text)
			assert.False(t, rep.LabelUnresolved, "%s text=%v", dir, text)
			l := labelBox(rep)
			for _, gr := range []model.PositionedGroup{a, b} {
				assert.False(t, crossesSide(l, gr, text), "%s text=%v: %s %v over a side of %s", dir, text, pair[0], l, gr.ID)
				assert.False(t, insideGroup(l, gr), "%s text=%v: %s %v inside %s", dir, text, pair[0], l, gr.ID)
			}
		}
		cfg := screen()
		if text {
			cfg = TextConfig(dir)
		}
		again, _ := anchored(t, g, cfg, pg.LayoutHints)
		assert.Equal(t, layoutJSON(t, pg), layoutJSON(t, again), "%s text=%v: anchored on its own carrier", dir, text)
		return pg, recs
	}
	copied := func(recs []map[string]any, container string) string {
		for _, rec := range recs {
			if rec["decision"] == "level_copied" && rec["container"] == container {
				return rec["from"].(string)
			}
		}
		return ""
	}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			_, recs := check(t, readFlow(t, file, dir), dir, text)
			assert.Empty(t, copied(recs, "reg2"), "%s text=%v: Region 2 laid out on its own", dir, text)
			var why []string
			for _, rec := range recs {
				switch rec["decision"] {
				case "congruence_degraded":
					why = append(why, fmt.Sprint(rec["representative"], " ", rec["member"], " ", rec["reason"]))
				case "label_on_border":
					if dir == model.Down || dir == model.Up {
						t.Errorf("%s text=%v: %v's label over a frame", dir, text, rec["edge"])
					}
				}
			}
			assert.Contains(t, why, "reg1 reg2 flat_rooms", "%s text=%v", dir, text)
		}
	}
	t.Run("the control: labels of one length keep the regions congruent", func(t *testing.T) {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				g := readFlow(t, file, dir)
				g.Edges = slices.Clone(g.Edges)
				g.Edges[4].Label = g.Edges[5].Label
				_, recs := check(t, g, dir, text)
				assert.Equal(t, "reg1", copied(recs, "reg2"), "%s text=%v: Region 2 copies Region 1", dir, text)
			}
		}
	})
}

// twoSites is twoDCs with a flat edge, a -> b's replication between the
// two databases, declared among the others, so that every edge index
// after it differs between the spec and the ranked graph.
func twoSites(t *testing.T) model.Graph {
	g := twoDCs(t)
	g.Edges = slices.Insert(slices.Clone(g.Edges), 3, model.Edge{ID: "a_db->b_db#0", From: "a_db", To: "b_db", Label: "replication", Flat: true})
	return g
}

// borders counts the times route crosses the border of box b.
func borders(route []model.Point, b model.PositionedGroup) int {
	in := func(p model.Point) bool {
		return p.X > b.X && p.X < b.X+b.Width && p.Y > b.Y && p.Y < b.Y+b.Height
	}
	n := 0
	for i := 1; i < len(route); i++ {
		if in(route[i-1]) != in(route[i]) {
			n++
		}
	}
	return n
}

// TestLayout_AFlatEdgeBetweenSiblingGroups pins S9's Flat edges on the
// platform-topology shape in miniature: two sibling groups side by side,
// congruent (S12, which matches them without the flat edge), and a flat
// edge between a node in each, straight or a Z, crossing only its own
// ends' group borders, once each, its label placed (S10). The
// congruence's edge indices are the spec's (C17), the flat edge's among
// them.
func TestLayout_AFlatEdgeBetweenSiblingGroups(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, text := range []bool{false, true} {
			pg, recs := layFlat(t, twoSites(t), dir, text)
			assert.Equal(t, []string{"flat_edge_routed a_db->b_db#0"}, recs, "%s text=%v", dir, text)
			a, b := positioned(t, pg, "a_db"), positioned(t, pg, "b_db")
			assert.InDelta(t, along(center(a), dir), along(center(b), dir), 1e-6, "%s text=%v: the databases on one row", dir, text)
			e := edge(t, pg, "a_db->b_db#0")
			assert.Contains(t, []int{2, 4}, len(e.Points), "%s text=%v: straight or a Z: %v", dir, text, e.Points)
			assert.Equal(t, 1, borders(e.Points, group(t, pg, "a")), "%s text=%v: out of a once", dir, text)
			assert.Equal(t, 1, borders(e.Points, group(t, pg, "b")), "%s text=%v: into b once", dir, text)
			require.NotNil(t, e.LabelPos, "%s text=%v: replication is placed", dir, text)
			assert.False(t, e.LabelUnresolved, "%s text=%v", dir, text)
			require.Len(t, pg.AppliedCongruences, 1, "%s text=%v: a and b stay congruent", dir, text)
			ac := pg.AppliedCongruences[0]
			assert.Equal(t, []int{1, 2}, ac.RepEdges, "%s text=%v", dir, text)
			require.Len(t, ac.Members, 1)
			assert.Equal(t, []int{5, 6}, ac.Members[0].Edges, "%s text=%v: the spec's indices", dir, text)
		}
	}
}

// blocked is a chain a -> m -> b, and a flat a -> b that no candidate
// routes: a, m and b stack in one column, so a straight run along the
// flow passes through m, an L finds no column beside a or b, and the two
// are neither side by side nor apart across the flow.
func blocked(t *testing.T) model.Graph {
	return flatten(graph(t, nil, "a->m", "m->b", "a->b"), "a->b#0")
}

// unflagged is pg's JSON with every edge's FlatRanked cleared and no
// fallback in its carrier.
func unflagged(t *testing.T, pg *model.PositionedGraph) string {
	t.Helper()
	c := *pg
	c.Edges = slices.Clone(pg.Edges)
	for i := range c.Edges {
		c.Edges[i].FlatRanked = false
	}
	h := *pg.LayoutHints
	h.Ranked = nil
	c.LayoutHints = &h
	return layoutJSON(t, &c)
}

// TestLayout_AFlatEdgeWithNoRouteFallsBack pins S9's fallback: a flat
// edge the router keeps no route for is made ordinary and the layout
// redone with it ranked, exactly the layout of the same edge not flat,
// marked FlatRanked, with a flat_edge_ranked record, and listed in the
// carrier's ranked (C18). The layout keeps the carrier of the one it
// fell back on, with the edge kept flat (KeptFlat), which ranks nothing:
// here, where the edge's ends have ordinary edges, the chain's without
// it. Both profiles.
func TestLayout_AFlatEdgeWithNoRouteFallsBack(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, text := range []bool{false, true} {
			pg, recs := layFlat(t, blocked(t), dir, text)
			assert.Equal(t, []string{"flat_edge_unrouted a->b#0", "flat_edge_ranked a->b#0"}, recs, "%s text=%v", dir, text)
			assert.True(t, edge(t, pg, "a->b#0").FlatRanked, "%s text=%v", dir, text)
			assert.False(t, edge(t, pg, "a->m#0").FlatRanked, "%s text=%v", dir, text)
			ordinary, _ := layFlat(t, graph(t, nil, "a->m", "m->b", "a->b"), dir, text)
			assert.Equal(t, layoutJSON(t, ordinary), unflagged(t, pg), "%s text=%v: laid out as the ordinary edge", dir, text)
			assert.Equal(t, []string{"a->b#0"}, pg.LayoutHints.Ranked, "%s text=%v", dir, text)
			require.NotNil(t, pg.KeptFlat, "%s text=%v", dir, text)
			chain, _ := layFlat(t, graph(t, nil, "a->m", "m->b"), dir, text)
			assert.Equal(t, chain.LayoutHints, pg.KeptFlat, "%s text=%v: kept flat, as without it", dir, text)
		}
	}
}

// TestLayout_FlatEdgesFallBackOneAtATime pins the fallback's order: of
// two flat edges no candidate routes, the first in edge order is ranked
// first, on a layout the second is not routed on; the layout is redone
// and every flat edge still flat is routed again on it, from the first,
// so the flat edge that routes (x -> y) is routed on each of the three
// layouts, and the second blocked one fails on the second layout. The
// layout kept with the edges that fell back kept flat (KeptFlat) is the
// first, on which neither is ranked.
func TestLayout_FlatEdgesFallBackOneAtATime(t *testing.T) {
	g := flatten(graph(t, nil, "x->x2", "y->y2", "x->y", "a->m", "m->b", "a->b", "c->n", "n->d", "c->d"), "x->y#0", "a->b#0", "c->d#0")
	for _, text := range []bool{false, true} {
		pg, recs := layFlat(t, g, model.Down, text)
		assert.Equal(t, []string{
			"flat_edge_routed x->y#0", "flat_edge_unrouted a->b#0", "flat_edge_ranked a->b#0",
			"flat_edge_routed x->y#0", "flat_edge_unrouted c->d#0", "flat_edge_ranked c->d#0",
			"flat_edge_routed x->y#0",
		}, recs, "text=%v", text)
		var ranked []string
		for _, e := range pg.Edges {
			if e.FlatRanked {
				ranked = append(ranked, e.ID)
			}
		}
		assert.Equal(t, []string{"a->b#0", "c->d#0"}, ranked, "text=%v", text)
		assert.Len(t, edge(t, pg, "x->y#0").Points, 2, "text=%v: x -> y straight", text)
		first, _ := layFlat(t, flatten(graph(t, nil, "x->x2", "y->y2", "x->y", "a->m", "m->b", "c->n", "n->d"), "x->y#0"), model.Down, text)
		assert.Equal(t, first.LayoutHints, pg.KeptFlat, "text=%v: the first layout, as without the two", text)
	}
}

// readFlow reads the flow spec testdata/file, under direction dir.
func readFlow(t *testing.T, file string, dir model.Direction) model.Graph {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + file)
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	g.Direction = dir
	return *g
}

// crossings is how many times the routes of pg's edges a and b cross, as
// Q1 counts them.
func crossings(t *testing.T, pg *model.PositionedGraph, dir model.Direction, a, b string) int {
	t.Helper()
	two := &model.PositionedGraph{Edges: []model.PositionedEdge{edge(t, pg, a), edge(t, pg, b)}}
	return metrics.Measure(two, metrics.ScreenOptions(dir, nil)).Crossings
}

// routed is the flat_edge_routed record of edge id among recs.
func routed(t *testing.T, recs []map[string]any, id string) map[string]any {
	t.Helper()
	for _, rec := range recs {
		if rec["decision"] == "flat_edge_routed" && rec["edge"] == id {
			return rec
		}
	}
	require.Failf(t, "no flat_edge_routed record", "%s", id)
	return nil
}

// TestLayout_AFlatWireLeavesBesideItsNodesLoop pins S9's choice (Flat
// edges, Choice) on testdata/a-flat-wire-beside-its-nodes-loop.json:
// Worker A's self-loop retry leaves and enters the side face toward
// Worker B, on its row, a quarter and three quarters along it (S8,
// Self-loops), and the flat handoff to Worker B, straight, first meets
// the checks at the face's middle, between the loop's ports, where it
// crosses the loop's run. On screen, in every direction, it leaves the
// face beside the loop instead and crosses it nowhere. In the text
// profile no position beside the loop meets the checks (under DOWN and UP
// the loop's ports take the face's first and last rows, and under RIGHT
// and LEFT the cells beside them lie within the port gap of them), so the
// middle is kept and the crossing stays. The control: the loop on Worker
// B's far face, handoff keeps its first position, the middle (no position
// refused), crossing nothing.
func TestLayout_AFlatWireLeavesBesideItsNodesLoop(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			pg, recs := layLogged(t, readFlow(t, "a-flat-wire-beside-its-nodes-loop.json", dir), dir, text)
			handoff := edge(t, pg, "a->b#0")
			require.False(t, handoff.FlatRanked, "%s text=%v: handoff routed flat", dir, text)
			assert.Equal(t, "straight", routed(t, recs, "a->b#0")["kind"], "%s text=%v", dir, text)
			want := 0
			if text {
				want = 1
			}
			assert.Equal(t, want, crossings(t, pg, dir, "a->b#0", "a->a#0"), "%s text=%v: handoff across retry", dir, text)

			g := readFlow(t, "a-flat-wire-beside-its-nodes-loop.json", dir)
			g.Edges[2].From, g.Edges[2].To, g.Edges[2].ID = "b", "b", "b->b#0"
			pg, recs = layLogged(t, g, dir, text)
			rec := routed(t, recs, "a->b#0")
			assert.Equal(t, []any{"straight", 0.0, 0.0}, []any{rec["kind"], rec["refused"], rec["crossings"]}, "%s text=%v: the loop on b", dir, text)
			assert.Zero(t, crossings(t, pg, dir, "a->b#0", "b->b#0"), "%s text=%v: the loop on b", dir, text)
		}
	}
}

// siblingsFile is the public remake of a labelled flat edge between two
// sibling groups: US East and US West, each Web -> API -> a database, and
// the flat replication between the two databases, labelled.
const siblingsFile = "a-flat-label-between-sibling-groups.json"

// stackedFile is two sibling groups that an ordinary edge between their
// APIs stacks along the flow, and the labelled flat replication between
// their databases, which runs straight along the flow between them.
const stackedFile = "a-flat-label-between-stacked-groups.json"

// clearBetween is the clear space between the boxes of groups a and b on
// the output's horizontal axis (horizontal) or its vertical one.
func clearBetween(a, b model.PositionedGroup, horizontal bool) float64 {
	if horizontal {
		return max(b.X-(a.X+a.Width), a.X-(b.X+b.Width))
	}
	return max(b.Y-(a.Y+a.Height), a.Y-(b.Y+b.Height))
}

// labelRoom is the room S9 keeps for edge e's label between two groups
// (Flat edges, Room for its label), in the output's px: the label's
// extent along its run, horizontal or vertical in the output, plus two
// label gaps, 6 px on screen and in the text profile a cell along that
// axis (a column across, a row down).
func labelRoom(e model.PositionedEdge, horizontal, text bool) float64 {
	extent, gap := e.LabelHeight, 6.0
	if horizontal {
		extent = e.LabelWidth
	}
	if text {
		gap = cellH
		if horizontal {
			gap = cellW
		}
	}
	return extent + 2*gap
}

// labelBox is edge e's label box: left, top, right, bottom.
func labelBox(e model.PositionedEdge) [4]float64 {
	return [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
}

// overlap is how far the spans a0..a1 and b0..b1 overlap, negative when
// they lie apart.
func overlap(a0, a1, b0, b1 float64) float64 { return min(a1, b1) - max(a0, b0) }

// crossesSide reports whether box l (left, top, right, bottom) crosses a
// side of group gr's frame: on screen a side runs strictly through it; in
// the text profile it shares a cell with a side's border cells, where the
// art draws the frame.
func crossesSide(l [4]float64, gr model.PositionedGroup, text bool) bool {
	x0, y0, x1, y1 := gr.X, gr.Y, gr.X+gr.Width, gr.Y+gr.Height
	if text {
		for _, s := range [][4]float64{{x0, y0, x0 + cellW, y1}, {x1 - cellW, y0, x1, y1}, {x0, y0, x1, y0 + cellH}, {x0, y1 - cellH, x1, y1}} {
			if overlap(l[0], l[2], s[0], s[2]) > 1e-6 && overlap(l[1], l[3], s[1], s[3]) > 1e-6 {
				return true
			}
		}
		return false
	}
	through := func(v, a0, a1 float64) bool { return v > a0+1e-6 && v < a1-1e-6 }
	return (through(x0, l[0], l[2]) || through(x1, l[0], l[2])) && overlap(l[1], l[3], y0, y1) > 1e-6 ||
		(through(y0, l[1], l[3]) || through(y1, l[1], l[3])) && overlap(l[0], l[2], x0, x1) > 1e-6
}

// insideGroup reports whether box l shares area with group gr's box.
func insideGroup(l [4]float64, gr model.PositionedGroup) bool {
	return overlap(l[0], l[2], gr.X, gr.X+gr.Width) > 1e-6 && overlap(l[1], l[3], gr.Y, gr.Y+gr.Height) > 1e-6
}

// labelGaps lists the flat_label_gap records among recs, each as its
// container, its edge and its two groups.
func labelGaps(recs []map[string]any) []string {
	var out []string
	for _, rec := range recs {
		if rec["decision"] == "flat_label_gap" {
			out = append(out, fmt.Sprint(rec["container"], " ", rec["edge"], " ", rec["groups"]))
		}
	}
	return out
}

// TestLayout_AFlatLabelBetweenSiblingGroupsCrossesNoBorder pins S9's room
// for a flat edge's label (Flat edges, Room for its label) on
// testdata/a-flat-label-between-sibling-groups.json, in every direction
// and both profiles: the replication, flat and labelled, joins two sibling
// groups that lie side by side in the root's one layer and runs straight
// across the flow between them; S7 keeps their boxes at least the label's
// extent along that run plus two label gaps apart (flat_label_gap), so
// S10 places the label between the two frames, crossing neither side and
// lying inside neither group; anchored on its own carrier the layout
// repeats (C18.1). Without the room the label was 59 px wide
// over a 40 px gap on screen under DOWN and UP, across both facing sides,
// and in the text art under DOWN and UP, 11 cells over a gap of 5, it
// slid into US East's frame, below Primary. The subtests: two groups an
// ordinary edge stacks along the flow, the replication straight along it,
// whose channel takes the label's extent along the flow plus two label
// gaps where that is taller than BaseGap, under DOWN and UP too for a
// label three lines tall; and the control, the replication unlabelled, which keeps the node
// gap and logs no room.
func TestLayout_AFlatLabelBetweenSiblingGroupsCrossesNoBorder(t *testing.T) {
	dirs := []model.Direction{model.Down, model.Up, model.Right, model.Left}
	const id = "east_db->west_db#0"
	check := func(t *testing.T, file, kind string) {
		for _, dir := range dirs {
			for _, text := range []bool{false, true} {
				pg, recs := layLogged(t, readFlow(t, file, dir), dir, text)
				rep := edge(t, pg, id)
				require.False(t, rep.FlatRanked, "%s text=%v: the replication routed flat", dir, text)
				assert.Equal(t, kind, routed(t, recs, id)["kind"], "%s text=%v", dir, text)
				require.Len(t, rep.Points, 2, "%s text=%v: one run", dir, text)
				horizontal := math.Abs(rep.Points[0].Y-rep.Points[1].Y) < 1e-6
				east, west := group(t, pg, "east"), group(t, pg, "west")
				room := labelRoom(rep, horizontal, text)
				assert.GreaterOrEqual(t, clearBetween(east, west, horizontal), room-1e-6, "%s text=%v: the gap holds the label and two gaps", dir, text)
				assert.Equal(t, []string{" " + id + " [east west]"}, labelGaps(recs), "%s text=%v", dir, text)
				require.NotNil(t, rep.LabelPos, "%s text=%v", dir, text)
				assert.False(t, rep.LabelUnresolved, "%s text=%v", dir, text)
				l := labelBox(rep)
				for _, gr := range []model.PositionedGroup{east, west} {
					assert.False(t, crossesSide(l, gr, text), "%s text=%v: replication %v over a side of %s %v", dir, text, l, gr.ID, [4]float64{gr.X, gr.Y, gr.Width, gr.Height})
					assert.False(t, insideGroup(l, gr), "%s text=%v: replication %v inside %s", dir, text, l, gr.ID)
				}

				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				again, _ := anchored(t, readFlow(t, file, dir), cfg, pg.LayoutHints)
				assert.Equal(t, layoutJSON(t, pg), layoutJSON(t, again), "%s text=%v: anchored on its own carrier", dir, text)
			}
		}
	}
	check(t, siblingsFile, "straight")
	t.Run("along the flow: two stacked groups", func(t *testing.T) {
		check(t, stackedFile, "straight_along")
		for _, dir := range dirs {
			for _, text := range []bool{false, true} {
				sideways := dir == model.Right || dir == model.Left
				base := 40.0
				if text {
					base = 3 * cellH
					if sideways {
						base = 4 * cellW
					}
				}
				pg, _ := layLogged(t, readFlow(t, stackedFile, dir), dir, text)
				east, west := group(t, pg, "east"), group(t, pg, "west")
				assert.Greater(t, along(model.Point{X: west.X, Y: west.Y}, dir), along(model.Point{X: east.X, Y: east.Y}, dir), "%s text=%v: US West downstream of US East", dir, text)
				// the channel between the two layers: BaseGap, or the room
				// where it is taller (under RIGHT and LEFT, where the label's
				// width lies along the flow)
				room := labelRoom(edge(t, pg, id), sideways, text)
				assert.InDelta(t, max(base, room), clearBetween(east, west, sideways), 1e-6, "%s text=%v: the channel", dir, text)
				// with a label three lines tall the room is taller than
				// BaseGap in every direction, its height under DOWN and UP:
				// the channel takes it
				g := readFlow(t, stackedFile, dir)
				g.Edges = slices.Clone(g.Edges)
				g.Edges[1].Label = "replication\nasync stream\nevery second"
				pg, _ = layLogged(t, g, dir, text)
				east, west = group(t, pg, "east"), group(t, pg, "west")
				room = labelRoom(edge(t, pg, id), sideways, text)
				assert.Greater(t, room, base, "%s text=%v: three lines: the room exceeds BaseGap", dir, text)
				assert.InDelta(t, room, clearBetween(east, west, sideways), 1e-6, "%s text=%v: three lines: the channel", dir, text)
			}
		}
	})
	t.Run("the control: an unlabelled flat edge keeps the node gap", func(t *testing.T) {
		for _, dir := range dirs {
			for _, text := range []bool{false, true} {
				g := readFlow(t, siblingsFile, dir)
				g.Edges[4].Label = ""
				pg, recs := layLogged(t, g, dir, text)
				sideways := dir == model.Right || dir == model.Left
				gap := 40.0
				if text {
					gap = TextConfig(dir).NodeGap * cellW
					if sideways {
						gap = TextConfig(dir).NodeGap * cellH
					}
				}
				assert.InDelta(t, gap, clearBetween(group(t, pg, "east"), group(t, pg, "west"), !sideways), 1e-6, "%s text=%v", dir, text)
				assert.Empty(t, labelGaps(recs), "%s text=%v", dir, text)
			}
		}
	})
}

func TestArrange_RejectsAFlatEdge(t *testing.T) {
	_, err := Arrange(context.Background(), flatten(graph(t, nil, "a->b"), "a->b#0"), screen())
	assert.ErrorContains(t, err, "a->b#0 is flat")
}

// TestFlatOptions pins the distances a flat route keeps, from the Config
// (S9, Flat edges; S14): on screen each is one px value on both axes; in
// the text profile the engine's x counts columns and its y rows under
// DOWN (the other way round under RIGHT), a row two columns tall, so the
// node clearance along the flow is as many px as across it (half as many
// rows under DOWN, twice as many columns under RIGHT) and the port gap is
// one cell across the flow and as many px along it, while the stub and
// the track gap are the Config's own counts on each axis. These are the
// values the flat package's own tests fill in by hand.
func TestFlatOptions(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  Config
		dir  model.Direction
		want flat.Options
	}{
		{"screen", screen(), model.Down, flat.Options{Clearance: flat.XY{X: 12, Y: 12}, Stub: flat.XY{X: 20, Y: 24}, TrackGap: flat.XY{X: 8, Y: 8}, PortGap: flat.XY{X: 4, Y: 4}, Dir: model.Down}},
		{"text DOWN", TextConfig(model.Down), model.Down, flat.Options{Clearance: flat.XY{X: 2, Y: 1}, Stub: flat.XY{X: 3, Y: 2}, TrackGap: flat.XY{X: 2, Y: 1}, PortGap: flat.XY{X: 1, Y: 0.5}, Dir: model.Down, Text: true}},
		{"text UP", TextConfig(model.Up), model.Up, flat.Options{Clearance: flat.XY{X: 2, Y: 1}, Stub: flat.XY{X: 3, Y: 2}, TrackGap: flat.XY{X: 2, Y: 1}, PortGap: flat.XY{X: 1, Y: 0.5}, Dir: model.Up, Text: true}},
		{"text RIGHT", TextConfig(model.Right), model.Right, flat.Options{Clearance: flat.XY{X: 1, Y: 2}, Stub: flat.XY{X: 2, Y: 3}, TrackGap: flat.XY{X: 1, Y: 2}, PortGap: flat.XY{X: 1, Y: 2}, Dir: model.Right, Text: true}},
		{"text LEFT", TextConfig(model.Left), model.Left, flat.Options{Clearance: flat.XY{X: 1, Y: 2}, Stub: flat.XY{X: 2, Y: 3}, TrackGap: flat.XY{X: 1, Y: 2}, PortGap: flat.XY{X: 1, Y: 2}, Dir: model.Left, Text: true}},
	} {
		assert.Equal(t, tt.want, flatOptions(tt.cfg, tt.dir), tt.name)
	}
}
