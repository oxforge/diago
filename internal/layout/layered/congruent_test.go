package layered

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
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

// datacenters is the flow-datacenter-align example pared down: a load balancer feeds two data centers, each of a PCI and a
// non-PCI cluster (a control plane managing an ingress and the workers
// behind it) and a database cluster. The two data centers are congruent
// (S12), and inside each so are its two clusters.
func datacenters(t *testing.T) model.Graph {
	t.Helper()
	var specs []string
	labels := map[string]string{"lb": "Load Balancer"}
	var groups []model.Group
	for _, dc := range []string{"d1", "d2"} {
		for _, cl := range []string{"p", "q"} {
			c := dc + cl
			specs = append(specs, "lb:hexagon->"+c+"_ing:hexagon", c+"_cp->"+c+"_ing", c+"_cp->"+c+"_wrk", c+"_ing->"+c+"_wrk", c+"_wrk->"+dc+"_db:cylinder")
			labels[c+"_cp"], labels[c+"_ing"], labels[c+"_wrk"] = "Control Plane", "Ingress", "Workers"
			groups = append(groups, model.Group{ID: c, Label: "Cluster", Contains: []string{c + "_cp", c + "_ing", c + "_wrk"}})
		}
		labels[dc+"_db"] = "Primary"
		groups = append(groups, model.Group{ID: dc, Label: "Data Center", Contains: []string{dc + "_db"}, Children: []string{dc + "p", dc + "q"}})
	}
	g := grouped(graph(t, labels, specs...), groups...)
	for i := range g.Edges {
		if strings.HasPrefix(g.Edges[i].From, "lb") {
			g.Edges[i].Label = "traffic"
		}
	}
	return g
}

// twoDCs is a load balancer feeding two congruent data centers, a and b,
// each an ingress, an app server and a database in a chain.
func twoDCs(t *testing.T) model.Graph {
	t.Helper()
	labels := map[string]string{"a_in": "Ingress", "a_app": "App Server", "a_db": "Database", "b_in": "Ingress", "b_app": "App Server", "b_db": "Database"}
	g := graph(t, labels, "lb->a_in", "a_in->a_app", "a_app->a_db:cylinder", "lb->b_in", "b_in->b_app", "b_app->b_db:cylinder")
	return grouped(g,
		model.Group{ID: "a", Label: "A", Contains: []string{"a_in", "a_app", "a_db"}},
		model.Group{ID: "b", Label: "B", Contains: []string{"b_in", "b_app", "b_db"}})
}

// nestingOf builds g's levels and finds its congruences (S9, S12) under
// cfg, top to bottom.
func nestingOf(t *testing.T, ctx context.Context, g model.Graph, cfg Config) *nesting {
	t.Helper()
	n, err := arrangeNested(ctx, g, size.Measure(ctx, g, cfg.Size), cfg, model.Down, nil, nil, nil)
	require.NoError(t, err)
	return n
}

func TestCongruences_FindEverySetFromTheRootDown(t *testing.T) {
	n := nestingOf(t, context.Background(), datacenters(t), screen())
	type set struct {
		source, parent, rep string
		members             []string
	}
	var got []set
	for _, cg := range n.cgs {
		s := set{source: n.g.Nodes[cg.source].ID, parent: n.name(cg.parent), rep: n.name(cg.rep)}
		for _, k := range cg.members {
			s.members = append(s.members, n.name(k))
		}
		got = append(got, s)
	}
	assert.Equal(t, []set{
		{"lb", "", "d1", []string{"d2"}},
		{"lb", "d1", "d1p", []string{"d1q"}},
		{"lb", "d2", "d2p", []string{"d2q"}},
	}, got)
	from := map[string]string{}
	for c, cp := range n.copies {
		from[n.name(c)] = n.name(cp.from)
	}
	assert.Equal(t, map[string]string{"d2": "d1", "d2p": "d1p", "d2q": "d1q", "d1q": "d1p"}, from,
		"a member's subtree copies the representative's, the outer set first")
}

func TestCongruences_AMemberThatDoesNotCorrespondDegradesTheSet(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(g *model.Graph)
	}{
		{"a node fewer", "node_count", func(g *model.Graph) {
			g.Nodes = g.Nodes[:len(g.Nodes)-1]
			g.Edges = g.Edges[:len(g.Edges)-1]
			g.Groups[1].Contains = []string{"b_in", "b_app"}
		}},
		{"another shape", "node_shape", func(g *model.Graph) { g.Nodes[6].Shape = model.ShapeRect }},
		{"another size", "node_size", func(g *model.Graph) { g.Nodes[5].Label = "App Server Two" }},
		{"another edge", "edges", func(g *model.Graph) { g.Edges[5].From = "b_in" }},
		{"an edge more in the member", "edges", func(g *model.Graph) {
			// every edge of a pairs, and b's shortcut is left over
			g.Edges = append(g.Edges, model.Edge{ID: "b_in->b_db#0", From: "b_in", To: "b_db"})
		}},
		{"a wire leaving on the other row", "edges", func(g *model.Graph) {
			// a's database feeds a sink below, b's feeds the load balancer
			// back: one wire leaves on the bottom row, the other on the top
			g.Nodes = append(g.Nodes, model.Node{ID: "sink", Label: "sink", Shape: model.ShapeRect})
			g.Edges = append(g.Edges,
				model.Edge{ID: "a_db->sink#0", From: "a_db", To: "sink"},
				model.Edge{ID: "b_db->lb#0", From: "b_db", To: "lb"})
		}},
		{"a label on one side", "edge_labels", func(g *model.Graph) { g.Edges[4].Label = "http" }},
		{"a cardinality on the member's side only", "edge_labels", func(g *model.Graph) {
			// the representative's edge would place no cardinality for its
			// copy to take (S10)
			g.Edges[4].ToCard = "*"
		}},
		{"a title on one side", "title", func(g *model.Graph) { g.Groups[1].Label = "" }},
		{"a group inside", "group_count", func(g *model.Graph) {
			g.Groups[1].Contains = []string{"b_in", "b_app"}
			g.Groups[1].Children = []string{"inner"}
			g.Groups = append(g.Groups, model.Group{ID: "inner", Contains: []string{"b_db"}})
		}},
		{"groups inside nested otherwise", "group_nesting", func(g *model.Graph) {
			// a holds two groups side by side, b as many, one inside the other
			g.Groups[0].Contains, g.Groups[0].Children = []string{"a_in"}, []string{"x1", "x2"}
			g.Groups[1].Contains, g.Groups[1].Children = []string{"b_in"}, []string{"y1"}
			g.Groups = append(g.Groups,
				model.Group{ID: "x1", Contains: []string{"a_app"}},
				model.Group{ID: "x2", Contains: []string{"a_db"}},
				model.Group{ID: "y1", Contains: []string{"b_app"}, Children: []string{"y2"}},
				model.Group{ID: "y2", Contains: []string{"b_db"}})
		}},
		{"a node in a group that does not correspond", "node_nesting", func(g *model.Graph) {
			// each holds one group, around its app server in a and around
			// its database in b
			g.Groups[0].Contains, g.Groups[0].Children = []string{"a_in", "a_db"}, []string{"x1"}
			g.Groups[1].Contains, g.Groups[1].Children = []string{"b_in", "b_app"}, []string{"y1"}
			g.Groups = append(g.Groups,
				model.Group{ID: "x1", Contains: []string{"a_app"}},
				model.Group{ID: "y1", Contains: []string{"b_db"}})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := twoDCs(t)
			tc.change(&g)
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			assert.Empty(t, pg.AppliedCongruences)
			assert.Equal(t, []string{"congruence_degraded " + tc.reason}, decisions(t, buf, "congruence"))
		})
	}
}

// copiedApart is two congruent groups, r and m, fed by lb, each holding
// two groups whose three nodes form a V. Inside m, lb feeds both inner
// groups, a set of its own; inside r, different sources feed them, no
// set, so each is laid out on its own. m's inner groups copy r's, each
// its own counterpart, and need not come out alike (S12).
func copiedApart(t *testing.T) model.Graph {
	t.Helper()
	labels := map[string]string{}
	for _, id := range []string{"p1", "q1", "t1", "p2", "q2", "t2", "r1", "s1", "t3", "r2", "s2", "t4"} {
		labels[id] = "Node"
	}
	g := graph(t, labels,
		"lb->p1", "u->q1", "p1->t1", "q1->t1", "z->p2", "v->q2", "p2->t2", "q2->t2",
		"lb->r1", "y->s1", "r1->t3", "s1->t3", "lb->r2", "w->s2", "r2->t4", "s2->t4")
	return grouped(g,
		model.Group{ID: "r", Children: []string{"x1", "x2"}},
		model.Group{ID: "x1", Contains: []string{"p1", "q1", "t1"}},
		model.Group{ID: "x2", Contains: []string{"p2", "q2", "t2"}},
		model.Group{ID: "m", Children: []string{"y1", "y2"}},
		model.Group{ID: "y1", Contains: []string{"r1", "s1", "t3"}},
		model.Group{ID: "y2", Contains: []string{"r2", "s2", "t4"}})
}

func TestCongruences_ASetWhoseGroupsCopyApartDegrades(t *testing.T) {
	g := copiedApart(t)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, cfg, nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
				if strings.HasPrefix(v.Rule, "C17") {
					t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
				}
			}
			require.Len(t, pg.AppliedCongruences, 1, "%s text=%v: only r and m", dir, text)
			assert.Len(t, pg.AppliedCongruences[0].RepEdges, 4, "%s text=%v", dir, text)
			assert.Contains(t, decisions(t, buf, "congruence"), "congruence_degraded copied_apart", "%s text=%v", dir, text)
		}
	}
}

// TestCongruences_ACopyMismatchDegradesTheSet pins S12's guard on Rule
// A's copy: a member's level that cannot copy its counterpart, its node
// count another or a node or an edge of the representative's without a
// counterpart on it, degrades the set (copy_mismatch) before anything
// copies or takes its reversals. correspond pairs every node and edge,
// so the mismatch is made by hand, on b's level once a and b are found
// congruent.
func TestCongruences_ACopyMismatchDegradesTheSet(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(l *scope)
	}{
		{"a node more on the member's level", func(l *scope) {
			l.lv.Nodes = append(l.lv.Nodes, lgraph.Node{ID: "extra", Shape: model.ShapeRect, W: 80, H: 40})
		}},
		{"a node missing from the member's level", func(l *scope) { delete(l.nodeAt, 5) }},  // b_app
		{"an edge missing from the member's level", func(l *scope) { delete(l.edgeAt, 4) }}, // b_in->b_app
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := nestingOf(t, context.Background(), twoDCs(t), screen())
			require.Len(t, n.cgs, 1)
			b := n.levels[n.cgs[0].members[0]]
			tc.change(b)
			for i := range b.reversed {
				b.reversed[i] = !b.reversed[i]
			}
			turned := slices.Clone(b.reversed)

			ctx, buf := layoutdbgtest.Capture()
			assert.Empty(t, n.congruences(ctx))
			assert.Empty(t, n.copies, "nothing copies")
			assert.Equal(t, turned, b.reversed, "b takes none of a's reversals")
			type record struct{ Decision, Reason, Representative, Member, Error string }
			recs := layoutdbgtest.Decode[record](t, buf)
			require.Len(t, recs, 1)
			assert.Equal(t, record{"congruence_degraded", "copy_mismatch", "a", "b", recs[0].Error}, recs[0])
			assert.NotEmpty(t, recs[0].Error)
		})
	}
}

// TestArrange_ALevelThatCannotCopyIsLaidOutOnItsOwn pins S12's guard on
// Rule A's copy where the level is copied: a level that cannot copy its
// counterpart, a's edge without one in b, is laid out on its own and
// degrades its set (copy_mismatch), never failing the layout; the set
// joins the degraded sets, whose fans a stand-in keeps on the source's
// ports (Rule C).
func TestArrange_ALevelThatCannotCopyIsLaidOutOnItsOwn(t *testing.T) {
	n := nestingOf(t, context.Background(), twoDCs(t), screen())
	require.Len(t, n.cgs, 1)
	b := n.cgs[0].members[0]
	require.Contains(t, n.copies, b)
	delete(n.cgs[0].maps[0].edges, 1) // a_in->a_app

	ctx, buf := layoutdbgtest.Capture()
	require.NoError(t, n.arrange(ctx, b))
	assert.Empty(t, n.cgs, "the set is not applied")
	require.Len(t, n.degraded, 1, "the set degrades")
	assert.Equal(t, b, n.degraded[0].members[0])
	assert.NotContains(t, n.copies, b, "b copies nothing")
	assert.Equal(t, []string{"congruence_degraded copy_mismatch"}, decisions(t, buf, "congruence"), "b's level is not copied")
	assert.Equal(t, []string{"level_arranged"}, decisions(t, buf, "nest"))
	assert.Len(t, n.levels[b].out.Route.Edges, len(n.levels[b].lv.Edges), "b's level is laid out")
}

// decisions lists the decision records of phase in buf, each as its
// decision and its reason when it has one.
func decisions(t *testing.T, buf *bytes.Buffer, phase string) []string {
	t.Helper()
	var out []string
	for _, rec := range layoutdbgtest.Decode[struct{ Decision, Phase, Reason string }](t, buf) {
		if rec.Phase == phase {
			out = append(out, strings.TrimSpace(rec.Decision+" "+rec.Reason))
		}
	}
	return out
}

func TestCongruences_EdgesPairByTheirEndsWhateverTheirOrder(t *testing.T) {
	g := twoDCs(t)
	g.Edges[4], g.Edges[5] = g.Edges[5], g.Edges[4] // b's chain declared bottom up
	pg := lay(t, g, screen(), model.Down)
	require.Len(t, pg.AppliedCongruences, 1)
	assert.Equal(t, []int{1, 2}, pg.AppliedCongruences[0].RepEdges)
	assert.Equal(t, []int{5, 4}, pg.AppliedCongruences[0].Members[0].Edges)
}

// cyclesInside is lb feeding two congruent groups, o1 and o2, each a node
// s feeding two groups of one node, a and b, and a node beside each, x
// and y, that the node inside feeds and that feeds it back. o2 declares
// s's edges into a and x the other way round when turned is true, so its
// own search (S2) would reverse a2->x2, where o1's reverses x1->a1.
func cyclesInside(t *testing.T, turned bool) model.Graph {
	t.Helper()
	specs := []string{"lb", "s1", "a1", "x1", "b1", "y1", "s2", "a2", "x2", "b2", "y2", "lb->s1", "lb->s2"}
	for _, i := range []string{"1", "2"} {
		into := []string{"s" + i + "->a" + i, "s" + i + "->x" + i}
		if turned && i == "2" {
			into[0], into[1] = into[1], into[0]
		}
		specs = append(specs, into...)
		specs = append(specs, "a"+i+"->x"+i, "x"+i+"->a"+i, "s"+i+"->b"+i, "s"+i+"->y"+i, "b"+i+"->y"+i, "y"+i+"->b"+i)
	}
	labels := map[string]string{}
	for _, id := range []string{"s", "a", "x", "b", "y"} {
		labels[id+"1"], labels[id+"2"] = id, id
	}
	return grouped(graph(t, labels, specs...),
		model.Group{ID: "o1", Label: "O", Contains: []string{"s1", "x1", "y1"}, Children: []string{"a1g", "b1g"}},
		model.Group{ID: "a1g", Label: "A", Contains: []string{"a1"}},
		model.Group{ID: "b1g", Label: "A", Contains: []string{"b1"}},
		model.Group{ID: "o2", Label: "O", Contains: []string{"s2", "x2", "y2"}, Children: []string{"a2g", "b2g"}},
		model.Group{ID: "a2g", Label: "A", Contains: []string{"a2"}},
		model.Group{ID: "b2g", Label: "A", Contains: []string{"b2"}})
}

func TestCongruences_ACopyingLevelTakesItsOriginsReversals(t *testing.T) {
	// o2 copies o1 (S12, Rule A), and with it o1's reversals: the rows of
	// the wires into a2g and b2g are read off the copy, so they correspond
	// as a1g and b1g do, whatever o2's own search (turned) or a carrier's
	// flips (S13) would reverse.
	fresh := lay(t, cyclesInside(t, false), screen(), model.Down)
	require.Len(t, fresh.AppliedCongruences, 3)
	require.Equal(t, []string{"x1->a1#0", "x2->a2#0", "y1->b1#0", "y2->b2#0"}, fresh.LayoutHints.Reversed)
	ctx, buf := layoutdbgtest.Capture()
	turned, err := Layout(ctx, cyclesInside(t, true), screen(), nil)
	require.NoError(t, err)
	assert.Len(t, turned.AppliedCongruences, 3, "turned")
	assert.NotContains(t, decisions(t, buf, "congruence"), "congruence_degraded edges")
	assert.Equal(t, fresh.LayoutHints.Reversed, turned.LayoutHints.Reversed, "turned")

	// A carrier that reversed a2->x2 flips it in o2's own search.
	prev := *fresh.LayoutHints
	prev.Reversed = []string{"a2->x2#0", "x1->a1#0", "y1->b1#0", "y2->b2#0"}
	again, _ := anchored(t, cyclesInside(t, false), screen(), &prev)
	assert.Equal(t, layoutJSON(t, fresh), layoutJSON(t, again), "anchored")
}

// threeLevels is testdata/three-levels-of-congruent-groups.json: lb feeds
// two congruent groups, o1 and o2, each a node p feeding two congruent
// groups, a and b, each a node s feeding two congruent groups of one
// node, ca and cb, beside a cycle (S12). o1b and o2b declare s's edges
// into ca and x the other way round, so their own searches (S2) reverse
// a->x where o1a's and o2a's reverse x->a; asA declares them as o1a is,
// and every search agrees.
func threeLevels(t *testing.T, asA bool) model.Graph {
	t.Helper()
	raw, err := os.ReadFile("testdata/three-levels-of-congruent-groups.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	if asA {
		at := func(from, to string) int {
			i := slices.IndexFunc(g.Edges, func(e model.Edge) bool { return e.From == from && e.To == to })
			require.GreaterOrEqual(t, i, 0, "%s->%s", from, to)
			return i
		}
		for _, o := range []string{"o1b", "o2b"} {
			i, j := at("s_"+o, "x_"+o), at("s_"+o, "a_"+o)
			g.Edges[i], g.Edges[j] = g.Edges[j], g.Edges[i]
		}
	}
	return *g
}

// TestCongruences_AChainedCopyTakesTheReversalsItCopies pins S12's Rule A
// along a chain of copies, three levels deep (threeLevels): o2 copies o1
// when the outer set is found, o2b with it o1b, reversals included; the
// set inside o1 then makes o1b copy o1a, whose reversals o1b takes, and
// o2b, which copies o1b, takes them too before the next set is sought.
// So every copy reverses an edge exactly when the level it copies
// reverses its counterpart, whatever its own search made of it. The outer
// set, found before o1b's reversals changed, is not sought again: it
// keeps the map it was found with, which its levels as built give.
func TestCongruences_AChainedCopyTakesTheReversalsItCopies(t *testing.T) {
	ctx := context.Background()
	n := nestingOf(t, ctx, threeLevels(t, false), screen())
	require.Len(t, n.cgs, 7)
	named := map[string]int{}
	for c := 1; c < len(n.tree.Containers); c++ {
		named[n.name(c)] = c
	}
	// reversed lists the graph edges at home on container c's level that
	// the level reverses.
	reversed := func(c int) []string {
		l := n.levels[c]
		var out []string
		for le, r := range l.reversed {
			if e := l.carries[le]; r && n.tree.Home[e] == c {
				out = append(out, n.g.Edges[e].ID)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, o := range []string{"o1a", "o1b", "o2a", "o2b"} {
		assert.Equal(t, []string{"x_" + o + "->a_" + o + "#0", "y_" + o + "->b_" + o + "#0"}, reversed(named[o]), o)
	}
	for c, cp := range n.copies {
		_, edgeOf, err := n.copyMap(cp.from, c, cp.m)
		require.NoError(t, err)
		for le, me := range edgeOf {
			assert.Equal(t, n.levels[cp.from].reversed[le], n.levels[c].reversed[me],
				"%s copies %s: %s", n.name(c), n.name(cp.from), n.levels[c].lv.Edges[me].ID)
		}
	}

	outer := n.cgs[0]
	require.Equal(t, [2]string{"o1", "o2"}, [2]string{n.name(outer.rep), n.name(outer.members[0])})
	assert.Same(t, &outer.maps[0], n.copies[named["o2b"]].m, "o2b copies o1b under the outer set's map")
	for _, c := range n.tree.Preorder(0) {
		n.build(ctx, c) // the levels as built, before any set is found
	}
	m, why := n.correspond(outer.rep, outer.members[0])
	require.Empty(t, why)
	assert.Equal(t, m, outer.maps[0], "the outer set keeps its map")
}

// TestCopyMembers_AChainThatCannotTakeTheReversalsChangesNothing pins
// S12's guard on Rule A along a chain of copies: when a container that
// copies one the set makes copy cannot be mapped onto it, copyMembers
// returns the member that starts the chain, having made nothing copy and
// changed no reversal, for congruences to degrade the set (copy_mismatch).
// correspond pairs every edge, so the map o2b copies o1b under loses one
// by hand, on threeLevels' levels as built.
func TestCopyMembers_AChainThatCannotTakeTheReversalsChangesNothing(t *testing.T) {
	ctx := context.Background()
	n := nestingOf(t, ctx, threeLevels(t, false), screen())
	outer, inner := n.cgs[0], n.cgs[1]
	require.Equal(t, [2]string{"o1a", "o1b"}, [2]string{n.name(inner.rep), n.name(inner.members[0])})
	o1b := inner.members[0]
	o2b := outer.maps[0].containers[o1b]
	for _, c := range n.tree.Preorder(0) {
		n.build(ctx, c) // the levels as built, before any set is found
	}
	broken := outer.maps[0]
	broken.edges = maps.Clone(broken.edges)
	ax := slices.IndexFunc(n.g.Edges, func(e model.Edge) bool { return e.ID == "a_o1b->x_o1b#0" })
	require.Contains(t, broken.edges, ax)
	delete(broken.edges, ax)
	n.copies = map[int]copying{o2b: {from: o1b, m: &broken}}
	before := [2][]bool{slices.Clone(n.levels[o1b].reversed), slices.Clone(n.levels[o2b].reversed)}

	k, err := n.copyMembers(ctx, &inner)
	require.Error(t, err)
	assert.Equal(t, "o1b", n.name(k))
	assert.Equal(t, map[int]copying{o2b: {from: o1b, m: &broken}}, n.copies, "nothing more copies")
	assert.Equal(t, before, [2][]bool{n.levels[o1b].reversed, n.levels[o2b].reversed}, "no reversal changes")
}

// TestLayout_ACopyRecordsEachReversalItChanges pins S12's Rule A records:
// b copies a's level, a's reversal included. b's own search reversed
// b_q->b_s, which its edge_reversed logs and the copy drops, and the copy
// reverses b_s->b_q, the counterpart of a's a_s->a_q: one
// reversal_overridden record each. The control, twoDCs, copies a level
// whose reversals match its own and logs none.
func TestLayout_ACopyRecordsEachReversalItChanges(t *testing.T) {
	records := func(g model.Graph) (reversed, overridden []string) {
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err)
		require.Len(t, pg.AppliedCongruences, 1)
		for _, r := range layoutdbgtest.Records(t, buf) {
			switch r["decision"] {
			case "edge_reversed":
				reversed = append(reversed, r["edge"].(string))
			case "reversal_overridden":
				assert.Equal(t, "congruence", r["phase"])
				overridden = append(overridden, fmt.Sprintf("%s %s %v, from %s %s", r["container"], r["edge"], r["reversed"], r["from"], r["counterpart"]))
			}
		}
		return reversed, overridden
	}
	reversed, overridden := records(congruentCycles(t))
	assert.Contains(t, reversed, "b_q->b_s#0", "b's own search reverses it")
	assert.Equal(t, []string{
		"b b_q->b_s#0 false, from a a_q->a_s#0",
		"b b_s->b_q#0 true, from a a_s->a_q#0",
	}, overridden)
	_, overridden = records(twoDCs(t))
	assert.Empty(t, overridden, "the control: a copy that changes no reversal")
}

// TestLayout_AChainedCopyReadsTheReversalsItDraws pins S12's Rule A on the
// layout of threeLevels: o2b copies o1b, which copies o1a, so the set
// inside o2b reads its terminals' rows off the reversals its copy draws,
// o1a's, and applies as the sets inside o1a, o1b and o2a do: seven sets,
// none degraded and none breaking C17, in every direction and both
// profiles, as when o1b and o2b are declared as o1a is.
func TestLayout_AChainedCopyReadsTheReversalsItDraws(t *testing.T) {
	for _, asA := range []bool{false, true} {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				name := fmt.Sprintf("%s/text=%v/as_a=%v", dir, text, asA)
				t.Run(name, func(t *testing.T) {
					g := threeLevels(t, asA)
					g.Direction = dir
					cfg, lim := screen(), contract.ScreenLimits()
					if text {
						cfg, lim = TextConfig(dir), contract.TextLimits(dir)
					}
					ctx, buf := layoutdbgtest.Capture()
					pg, err := Layout(ctx, g, cfg, nil)
					require.NoError(t, err)
					assert.Len(t, pg.AppliedCongruences, 7)
					for _, d := range decisions(t, buf, "congruence") {
						assert.False(t, strings.HasPrefix(d, "congruence_degraded"), d)
					}
					for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
						if strings.HasPrefix(v.Rule, "C17") {
							t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
						}
					}
				})
			}
		}
	}
}

func TestCongruences_ParallelEdgesPairInDeclarationOrder(t *testing.T) {
	// a second wire from each ingress to its app server, the first ones
	// labelled: paired the other way round, a label would face none
	g := twoDCs(t)
	g.Edges = append(g.Edges,
		model.Edge{ID: "a_in->a_app#1", From: "a_in", To: "a_app"},
		model.Edge{ID: "b_in->b_app#1", From: "b_in", To: "b_app"})
	g.Edges[1].Label, g.Edges[4].Label = "first", "first"
	pg := lay(t, g, screen(), model.Down)
	require.Len(t, pg.AppliedCongruences, 1)
	assert.Equal(t, []int{1, 2, 6}, pg.AppliedCongruences[0].RepEdges)
	assert.Equal(t, []int{4, 5, 7}, pg.AppliedCongruences[0].Members[0].Edges, "a's first wire with b's first, its second with b's second")
}

// translation is the offset of pg's node or group b from a, which must be
// the same kind; its box as a group, its center as a node.
func translation(t *testing.T, pg *model.PositionedGraph, a, b string) model.Point {
	t.Helper()
	for _, gr := range pg.Groups {
		if gr.ID == a {
			o := group(t, pg, b)
			require.InDelta(t, gr.Width, o.Width, 0.01, "%s and %s", a, b)
			require.InDelta(t, gr.Height, o.Height, 0.01, "%s and %s", a, b)
			return model.Point{X: o.X - gr.X, Y: o.Y - gr.Y}
		}
	}
	na, nb := positioned(t, pg, a), positioned(t, pg, b)
	require.InDelta(t, na.Width, nb.Width, 0.01, "%s and %s", a, b)
	require.InDelta(t, na.Height, nb.Height, 0.01, "%s and %s", a, b)
	return model.Point{X: nb.X - na.X, Y: nb.Y - na.Y}
}

func TestLayout_MembersAreTranslatedCopies(t *testing.T) {
	g := datacenters(t)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
				t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
			}
			require.Len(t, pg.AppliedCongruences, 3, "%s text=%v", dir, text)
			// d2 is d1 moved, every node and group inside it by one offset,
			// and inside d1 the q cluster is the p cluster moved.
			moved := func(a, b string, pairs ...[2]string) {
				d := translation(t, pg, a, b)
				for _, p := range pairs {
					got := translation(t, pg, p[0], p[1])
					assert.InDelta(t, d.X, got.X, 0.01, "%s %s text=%v", p[1], dir, text)
					assert.InDelta(t, d.Y, got.Y, 0.01, "%s %s text=%v", p[1], dir, text)
				}
			}
			var outer [][2]string
			for _, id := range []string{"p", "q", "p_cp", "p_ing", "p_wrk", "q_cp", "q_ing", "q_wrk", "_db"} {
				outer = append(outer, [2]string{"d1" + id, "d2" + id})
			}
			moved("d1", "d2", outer...)
			moved("d1p", "d1q", [2]string{"d1p_cp", "d1q_cp"}, [2]string{"d1p_ing", "d1q_ing"}, [2]string{"d1p_wrk", "d1q_wrk"})
		}
	}
}

// TestLayout_CopiedBoxesMakeRoomForTheWidestTitle pins S9 for congruent
// groups (S12): b's title, wider than its content, widens both boxes
// alike, and where the wires crossing their bands leave it no free spot
// both grow alike again (Title room), by the least that frees it: b's
// title one label gap from its nearest crossing, each box's right side
// GroupPadX past its content, the content at the same offset in each and
// neither title blocked. Under DOWN the wires from the load balancer
// cross the bands; under UP, where they enter the boxes' other side, an
// archive below both databases takes wires out through them.
func TestLayout_CopiedBoxesMakeRoomForTheWidestTitle(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run(dir.String(), func(t *testing.T) {
			g := twoDCs(t)
			if dir == model.Up {
				g.Nodes = append(g.Nodes, model.Node{ID: "arch", Label: "Archive"})
				g.Edges = append(g.Edges, model.Edge{ID: "a_db->arch#0", From: "a_db", To: "arch"}, model.Edge{ID: "b_db->arch#0", From: "b_db", To: "arch"})
			}
			g.Groups[1].Label = "A title much wider than its data center's content"
			g.Direction = dir
			ctx, log := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			assert.Empty(t, contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}))
			require.Len(t, pg.AppliedCongruences, 1)
			a, b := group(t, pg, "a"), group(t, pg, "b")
			w, _ := size.Title(g.Groups[1].Label, screen().Size)
			assert.Greater(t, b.Width, 2*screen().TitleInset+w+1e-6, "b grows past its title's width")
			assert.InDelta(t, b.Width, a.Width, 1e-6, "and a with it")
			assert.False(t, a.LabelBlocked || b.LabelBlocked, "both titles clear of the wires through their bands (S9, Title room)")
			assert.InDelta(t, screen().LabelGap, titleClearance(pg, b), 1e-6, "b's title a label gap from its nearest crossing")
			right := math.Inf(-1)
			for _, id := range []string{"b_in", "b_app", "b_db"} {
				n := positioned(t, pg, id)
				right = max(right, n.X+n.Width/2)
			}
			assert.InDelta(t, b.X+b.Width, right+screen().GroupPadX, 1e-6, "b's right side GroupPadX past its content")
			grow := map[string]float64{}
			for _, r := range layoutdbgtest.Records(t, log) {
				if r["decision"] == "title_room" {
					grow[r["group"].(string)] = r["grow"].(float64)
				}
			}
			require.Len(t, grow, 2, "both boxes grow")
			assert.InDelta(t, grow["a"], grow["b"], 1e-6, "alike")
			d := translation(t, pg, "a_in", "b_in")
			assert.InDelta(t, b.X-a.X, d.X, 0.01, "the content sits alike in both")
		})
	}
}

// TestLayout_TheTranslationIsReported pins S12's Out: a member's
// translation is reported in the engine's frame, px in the text profile,
// whatever the direction: the output frame's offset mapped back (S11),
// under RIGHT and LEFT engine x along the output rows.
func TestLayout_TheTranslationIsReported(t *testing.T) {
	g := twoDCs(t)
	// engine is the engine-frame offset of an output-frame offset d.
	engine := map[model.Direction]func(d model.Point) model.Point{
		model.Down:  func(d model.Point) model.Point { return d },
		model.Up:    func(d model.Point) model.Point { return model.Point{X: d.X, Y: -d.Y} },
		model.Right: func(d model.Point) model.Point { return model.Point{X: d.Y, Y: d.X} },
		model.Left:  func(d model.Point) model.Point { return model.Point{X: d.Y, Y: -d.X} },
	}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			require.Len(t, pg.AppliedCongruences, 1)
			m := pg.AppliedCongruences[0].Members[0]
			d := engine[dir](translation(t, pg, "a", "b"))
			require.NotZero(t, d.X, "%s text=%v: the members sit side by side", dir, text)
			assert.InDelta(t, d.X, m.Dx, 1e-6, "%s text=%v", dir, text)
			assert.InDelta(t, d.Y, m.Dy, 1e-6, "%s text=%v", dir, text)
			assert.Equal(t, []int{1, 2}, pg.AppliedCongruences[0].RepEdges)
			assert.Equal(t, []int{4, 5}, m.Edges)
		}
	}
}

// threeDCs is a load balancer, fed by a client, feeding three congruent
// data centers and a monitoring node beside them (S12, Rule C): the
// monitoring wire takes a lane on one side of the fan only.
func threeDCs(t *testing.T) model.Graph {
	t.Helper()
	labels := map[string]string{"client": "Client", "lb": "Load Balancer", "mon": "Monitoring"}
	specs := []string{"client->lb"}
	var groups []model.Group
	for _, dc := range []string{"a", "b", "c"} {
		labels[dc+"_in"], labels[dc+"_app"] = "Ingress", "App Server"
		specs = append(specs, "lb->"+dc+"_in", dc+"_in->"+dc+"_app")
		groups = append(groups, model.Group{ID: dc, Label: "DC", Contains: []string{dc + "_in", dc + "_app"}})
	}
	g := grouped(graph(t, labels, append(specs, "lb->mon")...), groups...)
	for i := range g.Edges {
		g.Edges[i].Label = "http"
	}
	return g
}

func TestLayout_AFansRanksShareTheirLanes(t *testing.T) {
	g := threeDCs(t)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
				t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
			}
			require.Len(t, pg.AppliedCongruences, 1)
			assert.Len(t, pg.AppliedCongruences[0].FanOut, 3, "%s text=%v: the fan-out is reported", dir, text)
		}
	}
}

// TestLayout_ACongruenceNamesItsGroups pins S12's Out: each applied
// congruence names its representative's group and each member's, the
// groups its fan-out's runs enter (C17.2), in both profiles: the outer
// set of data centers, then the set of clusters inside each.
func TestLayout_ACongruenceNamesItsGroups(t *testing.T) {
	for _, text := range []bool{false, true} {
		cfg := screen()
		if text {
			cfg = TextConfig(model.Down)
		}
		pg, err := Layout(context.Background(), datacenters(t), cfg, nil)
		require.NoError(t, err)
		var got [][]string
		for _, ac := range pg.AppliedCongruences {
			names := []string{ac.RepGroup}
			for _, m := range ac.Members {
				names = append(names, m.Group)
			}
			got = append(got, names)
		}
		assert.Equal(t, [][]string{{"d1", "d2"}, {"d1p", "d1q"}, {"d2p", "d2q"}}, got, "text=%v", text)
	}
}

// fourDCs is a load balancer feeding four congruent data centers, a fan
// of two ranks (S12, Rule C): a and d, then b and c.
func fourDCs(t *testing.T) model.Graph {
	t.Helper()
	labels := map[string]string{"lb": "Load Balancer"}
	var specs []string
	var groups []model.Group
	for _, dc := range []string{"a", "b", "c", "d"} {
		labels[dc+"_in"], labels[dc+"_app"] = "Ingress", "App Server"
		specs = append(specs, "lb->"+dc+"_in", dc+"_in->"+dc+"_app")
		groups = append(groups, model.Group{ID: dc, Label: "DC", Contains: []string{dc + "_in", dc + "_app"}})
	}
	return grouped(graph(t, labels, specs...), groups...)
}

// spreadAt is where edge e's spread run lies on the flow axis of pg, in
// the output frame: its first segment across the flow axis beyond its
// source's box on that axis (C17.3).
func spreadAt(t *testing.T, pg *model.PositionedGraph, dir model.Direction, e int) float64 {
	t.Helper()
	ed := pg.Edges[e]
	src := positioned(t, pg, ed.From)
	flow := func(p model.Point) float64 { return p.Y }
	lo, hi := src.Y-src.Height/2, src.Y+src.Height/2
	if sideways(dir) {
		flow = func(p model.Point) float64 { return p.X }
		lo, hi = src.X-src.Width/2, src.X+src.Width/2
	}
	for i := 0; i+1 < len(ed.Points); i++ {
		p, q := ed.Points[i], ed.Points[i+1]
		if flow(p) == flow(q) && p != q && (flow(p) < lo || flow(p) > hi) {
			return flow(p)
		}
	}
	require.Failf(t, "no spread run", "%s: %v", ed.ID, ed.Points)
	return 0
}

// TestLayout_AFansOuterPairRunsNearestTheSource pins S12's Rule C on a fan
// of two ranks: each rank's two spread runs share one lane, the outer
// pair's nearer the source than the inner pair's, so no two cross (S8,
// C17.3).
func TestLayout_AFansOuterPairRunsNearestTheSource(t *testing.T) {
	g := fourDCs(t)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
				t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
			}
			require.Len(t, pg.AppliedCongruences, 1, "%s text=%v", dir, text)
			fan := pg.AppliedCongruences[0].FanOut
			require.Len(t, fan, 4, "%s text=%v: the fan-out is reported", dir, text)
			outer := [2]float64{spreadAt(t, pg, dir, fan[0]), spreadAt(t, pg, dir, fan[3])}
			inner := [2]float64{spreadAt(t, pg, dir, fan[1]), spreadAt(t, pg, dir, fan[2])}
			assert.InDelta(t, outer[0], outer[1], 0.01, "%s text=%v: the outer pair on one lane", dir, text)
			assert.InDelta(t, inner[0], inner[1], 0.01, "%s text=%v: the inner pair on one lane", dir, text)
			lb := positioned(t, pg, "lb")
			at := lb.Y
			if sideways(dir) {
				at = lb.X
			}
			assert.Less(t, math.Abs(outer[0]-at), math.Abs(inner[0]-at), "%s text=%v: the outer pair nearest the source", dir, text)
		}
	}
}

func TestLayout_TheFanOutIsSkippedWhenItIsNotOneFan(t *testing.T) {
	cases := []struct {
		name, reason string
		g            func(t *testing.T) model.Graph
	}{
		{"a member a layer lower", "layers", func(t *testing.T) model.Graph {
			g := twoDCs(t)
			more := graph(t, nil, "z->a_in", "y1->y2", "y2->b_in")
			g.Nodes = append(g.Nodes, more.Nodes[0], more.Nodes[2], more.Nodes[3])
			g.Edges = append(g.Edges, more.Edges...)
			return g
		}},
		{"a member fed from elsewhere where the representative is fed by the source", "fan_edges", func(t *testing.T) model.Graph {
			g := twoDCs(t)
			more := graph(t, nil, "z->a_in", "z->b_in")
			g.Nodes = append(g.Nodes, more.Nodes[0])
			g.Edges = append(g.Edges, more.Edges...)
			g.Edges[3], g.Edges[7] = g.Edges[7], g.Edges[3] // b's edge from z first
			return g
		}},
		{"a member fed twice by the source where the representative is fed once", "fan_edges", func(t *testing.T) model.Graph {
			// a's two edges in from above, lb's and z's, pair with b's two
			// from lb (S12), so the members correspond, but b holds more
			// edges from the source than a does
			g := twoDCs(t)
			more := graph(t, nil, "z->a_in", "lb->b_in", "lb->b_in")
			require.Equal(t, "lb->b_in#1", more.Edges[2].ID)
			g.Nodes = append(g.Nodes, more.Nodes[0])
			g.Edges = append(g.Edges, more.Edges[0], more.Edges[2])
			return g
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.g(t)
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			require.Len(t, pg.AppliedCongruences, 1)
			assert.Empty(t, pg.AppliedCongruences[0].FanOut)
			assert.Contains(t, decisions(t, buf, "congruence"), "congruence_fanout_skipped "+tc.reason)
		})
	}
}

// notOneFan is testdata/a-fan-that-is-not-one-fan.json: three groups, A,
// B and C, each an In over an Out; s feeds A's and C's In once and B's
// twice, and t feeds A's and C's once. The groups correspond, A the
// representative, but B holds more edges from s than A does, so the fan
// is not one fan (S12, fan_edges).
func notOneFan(t *testing.T) model.Graph {
	t.Helper()
	raw, err := os.ReadFile("testdata/a-fan-that-is-not-one-fan.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	return *g
}

// TestNesting_AFanThatIsNotOneFanGetsNoLanes pins S12's Rule C: route
// pairs the spread runs only of a fan whose fan-out can be reported, its
// members in one layer and each member's edges from the source the
// counterparts of the representative's. The root level of notOneFan hands
// route no fan (fan_edges), nor does twoDCs with b a layer lower than a
// (layers), once the root's layers are known: the test reads what the
// root's arrangement handed route (levelLayout.Fans). Controls: with t
// feeding B's In in place of s's second edge, the root hands route s's
// three edges; twoDCs as it is, lb's two.
func TestNesting_AFanThatIsNotOneFanGetsNoLanes(t *testing.T) {
	routed := func(t *testing.T, g model.Graph) [][]string {
		n := nestingOf(t, context.Background(), g, screen())
		l := n.levels[0]
		var out [][]string
		for _, fan := range l.out.Fans {
			var ids []string
			for _, le := range fan {
				ids = append(ids, n.g.Edges[l.carries[le]].ID)
			}
			out = append(out, ids)
		}
		return out
	}
	g := notOneFan(t)
	ctx, buf := layoutdbgtest.Capture()
	_, err := Layout(ctx, g, screen(), nil)
	require.NoError(t, err)
	require.Contains(t, decisions(t, buf, "congruence"), "congruence_fanout_skipped fan_edges")
	assert.Empty(t, routed(t, g), "fan_edges: s's fan gets no lanes")

	one := notOneFan(t)
	i := slices.IndexFunc(one.Edges, func(e model.Edge) bool { return e.ID == "s->b_in#1" })
	one.Edges[i].From, one.Edges[i].ID = "t", "t->b_in#0"
	assert.Equal(t, [][]string{{"s->a_in#0", "s->b_in#0", "s->c_in#0"}}, routed(t, one), "control: one fan, s's three edges")

	lower := twoDCs(t)
	more := graph(t, nil, "z->a_in", "y1->y2", "y2->b_in")
	lower.Nodes = append(lower.Nodes, more.Nodes[0], more.Nodes[2], more.Nodes[3])
	lower.Edges = append(lower.Edges, more.Edges...)
	assert.Empty(t, routed(t, lower), "layers: lb's fan gets no lanes")
	assert.Equal(t, [][]string{{"lb->a_in#0", "lb->b_in#0"}}, routed(t, twoDCs(t)), "control: lb's two edges")
}

// TestLayout_OnlyAGroupBesideTheMembersStandsInForTheSource pins S12's
// stand-in (Rule C): a source's group stands in for it only when it is a
// child of the members' parent that holds no set's group and copies no
// level. Each of these fans keeps its fan-out unreported, with
// source_outside: lb in a group inside a group of its own, a level too
// deep; lb in a group of its own beside a region that holds the members,
// outside their parent; two balancers, each in a group of its own, whose
// groups are themselves a set fed by t, the representative e1 and its
// member e2; and the proxy of a region that copies another (regions),
// whose group is a copy, where the proxy of the region it copies, the
// control, has its fan-out reported.
func TestLayout_OnlyAGroupBesideTheMembersStandsInForTheSource(t *testing.T) {
	cases := []struct {
		name, source string
		g            func(t *testing.T) model.Graph
		reported     string // a source whose fan-out is reported, the control; "" for none
	}{
		{"a source a level deeper", "lb", func(t *testing.T) model.Graph {
			g := twoDCs(t)
			return grouped(g, append(g.Groups,
				model.Group{ID: "inner", Contains: []string{"lb"}},
				model.Group{ID: "edge", Children: []string{"inner"}})...)
		}, ""},
		{"a source outside the members' parent", "lb", func(t *testing.T) model.Graph {
			g := twoDCs(t)
			return grouped(g, append(g.Groups,
				model.Group{ID: "edge", Contains: []string{"lb"}},
				model.Group{ID: "region", Children: []string{"a", "b"}})...)
		}, ""},
		{"a source whose group is a set's representative", "lb1", setsOfBalancers, ""},
		{"a source whose group is a set's member", "lb2", setsOfBalancers, ""},
		{"a source whose group is a copy", "p2", regions, "p1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, tc.g(t), screen(), nil)
			require.NoError(t, err)
			skipped := false
			for _, rec := range layoutdbgtest.Decode[struct{ Decision, Source, Reason string }](t, buf) {
				if rec.Decision == "congruence_fanout_skipped" && rec.Source == tc.source {
					assert.Equal(t, "source_outside", rec.Reason)
					skipped = true
				}
			}
			assert.True(t, skipped, "%s's fan-out skipped", tc.source)
			reported := false
			for _, ac := range pg.AppliedCongruences {
				for _, e := range ac.FanOut {
					assert.NotEqual(t, tc.source, pg.Edges[e].From, "%s's fan-out reported", tc.source)
					reported = reported || pg.Edges[e].From == tc.reported
				}
			}
			if tc.reported != "" {
				assert.True(t, reported, "control: %s's fan-out reported", tc.reported)
			}
		})
	}
}

// regions is lb feeding two congruent regions, o1 and o2 (S12), each a
// proxy p in a group of its own, pg, beside two groups it feeds, a and b,
// each an ingress over an app server: o2 copies o1, pg2 included (Rule A),
// and p1's group stands in for it beside a1 and b1.
func regions(t *testing.T) model.Graph {
	t.Helper()
	specs := []string{"lb->p1", "lb->p2"}
	labels := map[string]string{}
	var groups []model.Group
	for _, r := range []string{"1", "2"} {
		p, a, b := "p"+r, "a"+r, "b"+r
		specs = append(specs, p+"->"+a+"_in", a+"_in->"+a+"_app", p+"->"+b+"_in", b+"_in->"+b+"_app")
		labels[p], labels[a+"_in"], labels[b+"_in"], labels[a+"_app"], labels[b+"_app"] = "Proxy", "Ingress", "Ingress", "App", "App"
		groups = append(groups,
			model.Group{ID: "pg" + r, Label: "Edge", Contains: []string{p}},
			model.Group{ID: a, Label: "A", Contains: []string{a + "_in", a + "_app"}},
			model.Group{ID: b, Label: "B", Contains: []string{b + "_in", b + "_app"}},
			model.Group{ID: "o" + r, Label: "Region", Children: []string{"pg" + r, a, b}})
	}
	return grouped(graph(t, labels, specs...), groups...)
}

// setsOfBalancers is t feeding two balancers, lb1 in group e1 and lb2 in
// group e2, which are congruent (S12); lb1 feeds the congruent a and b,
// lb2 the congruent c and d, each an ingress over an app server.
func setsOfBalancers(t *testing.T) model.Graph {
	t.Helper()
	specs := []string{"t->lb1", "t->lb2"}
	var groups []model.Group
	for _, dc := range []string{"a", "b", "c", "d"} {
		lb := "lb1"
		if dc == "c" || dc == "d" {
			lb = "lb2"
		}
		specs = append(specs, lb+"->"+dc+"_in", dc+"_in->"+dc+"_app")
		groups = append(groups, model.Group{ID: dc, Label: strings.ToUpper(dc), Contains: []string{dc + "_in", dc + "_app"}})
	}
	g := graph(t, nil, specs...)
	return grouped(g, append(groups, model.Group{ID: "e1", Contains: []string{"lb1"}}, model.Group{ID: "e2", Contains: []string{"lb2"}})...)
}

// TestLayout_AGroupedSourcesFanBendsAsWithoutItsGroup pins S12's stand-in
// (Rule C) and S7's fan terminals (Separation) on
// testdata/a-fan-from-a-grouped-source.json: a load balancer in a group
// of its own, Edge, a child of the root, fans out to four congruent
// members, A to D. In every direction and both profiles each wire of the
// fan bends as often as with Edge removed, and under RIGHT and LEFT on
// screen lb->a_in and lb->d_in twice each, where the terminal gap set
// Edge's terminals wider than lb's face and both jogged inside Edge, four
// bends each. The fan-out is reported, with no congruence_fanout_skipped
// record, and the layout meets the output contract.
func TestLayout_AGroupedSourcesFanBendsAsWithoutItsGroup(t *testing.T) {
	g := groupedSource(t, nil)
	fanBendsAsWithoutEdge(t, g, func(t *testing.T, name string, pg *model.PositionedGraph, buf *bytes.Buffer) {
		require.Len(t, pg.AppliedCongruences, 1, name)
		assert.Len(t, pg.AppliedCongruences[0].FanOut, 4, "%s: the fan-out is reported", name)
		for _, d := range decisions(t, buf, "congruence") {
			assert.NotContains(t, d, "congruence_fanout_skipped", name)
		}
	})
}

// TestLayout_ADegradedSetsFanFromAGroupedSourceBendsAsWithoutItsGroup pins
// S12's stand-in for a set that degrades (Rule C) and S7's fan terminals
// (Separation): the grouped source's example with a database in C and in
// D, so that C does not correspond to A (node_count) and the set degrades.
// In every direction and both profiles each wire of lb's fan bends as
// often as with Edge removed, and under RIGHT and LEFT on screen lb->a_in
// and lb->d_in twice each, where the terminal gap set Edge's terminals
// wider than lb's face and both jogged inside Edge, four bends each. No
// congruence applies, and the layout meets the output contract.
func TestLayout_ADegradedSetsFanFromAGroupedSourceBendsAsWithoutItsGroup(t *testing.T) {
	g := groupedSource(t, func(spec map[string]any) {
		for _, dc := range []string{"c", "d"} {
			spec["nodes"] = append(spec["nodes"].([]any), map[string]any{"id": dc + "_db", "label": "DB"})
			spec["edges"] = append(spec["edges"].([]any), map[string]any{"from": dc + "_app", "to": dc + "_db"})
			for _, gr := range spec["groups"].([]any) {
				if m := gr.(map[string]any); m["id"] == dc {
					m["contains"] = append(m["contains"].([]any), dc+"_db")
				}
			}
		}
	})
	fanBendsAsWithoutEdge(t, g, func(t *testing.T, name string, pg *model.PositionedGraph, buf *bytes.Buffer) {
		assert.Empty(t, pg.AppliedCongruences, name)
		assert.Contains(t, decisions(t, buf, "congruence"), "congruence_degraded node_count", name)
	})
}

// groupedSource is testdata/a-fan-from-a-grouped-source.json, edited by
// edit when it is not nil: lb in a group of its own, Edge, the first
// group, feeds four groups, A to D, each an ingress over an app server.
func groupedSource(t *testing.T, edit func(spec map[string]any)) model.Graph {
	t.Helper()
	raw, err := os.ReadFile("testdata/a-fan-from-a-grouped-source.json")
	require.NoError(t, err)
	if edit != nil {
		var spec map[string]any
		require.NoError(t, json.Unmarshal(raw, &spec))
		edit(spec)
		raw, err = json.Marshal(spec)
		require.NoError(t, err)
	}
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	require.Equal(t, "edge", g.Groups[0].ID)
	return *g
}

// fanBendsAsWithoutEdge lays g, a grouped source's fan (groupedSource), out
// in every direction and both profiles, and asserts that each of lb's four
// wires bends as often as with Edge removed, that under RIGHT and LEFT on
// screen lb->a_in and lb->d_in bend twice, and that the layout meets the
// output contract; then check, given the layout and its debug records.
func fanBendsAsWithoutEdge(t *testing.T, g model.Graph, check func(t *testing.T, name string, pg *model.PositionedGraph, buf *bytes.Buffer)) {
	t.Helper()
	bare := g
	bare.Groups = g.Groups[1:]
	fan := []string{"lb->a_in#0", "lb->b_in#0", "lb->c_in#0", "lb->d_in#0"}
	for _, dir := range textDirs {
		for _, text := range []bool{false, true} {
			name := fmt.Sprintf("%s text=%v", dir, text)
			cfg, lim := screen(), contract.ScreenLimits()
			if text {
				cfg, lim = TextConfig(dir), contract.TextLimits(dir)
			}
			g.Direction, bare.Direction = dir, dir
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, cfg, nil)
			require.NoError(t, err, name)
			pb, err := Layout(context.Background(), bare, cfg, nil)
			require.NoError(t, err, name)
			for _, id := range fan {
				assert.Len(t, edge(t, pg, id).Points, len(edge(t, pb, id).Points), "%s: %s bends as without Edge", name, id)
			}
			if !text && (dir == model.Right || dir == model.Left) {
				for _, id := range []string{"lb->a_in#0", "lb->d_in#0"} {
					assert.Len(t, edge(t, pg, id).Points, 4, "%s: %s bends twice", name, id)
				}
			}
			check(t, name, pg, buf)
			assert.Empty(t, contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}), name)
		}
	}
}

// seed101 is the random-graph probe's congruent graph of seed 101
// (-probe.congruent): g0 and its copy g0_c0, each holding one
// parallelogram, fed by n2 and by the new node src, beside a chain of
// rounded nodes, a hexagon and a circle.
func seed101(t *testing.T) model.Graph {
	t.Helper()
	g := graph(t, map[string]string{"n0_c0": "n0"}, "n0:parallelogram", "n1:hexagon", "n2:rounded", "n3:rounded", "n4:circle", "src", "n0_c0:parallelogram",
		"n2->n4", "n1->n2", "n2->n0", "n3->n4", "n1->n3", "src->n0", "n2->n0_c0", "src->n0_c0")
	return grouped(g, model.Group{ID: "g0", Label: "G0", Contains: []string{"n0"}}, model.Group{ID: "g0_c0", Label: "G0", Contains: []string{"n0_c0"}})
}

// TestLayout_ProbeSeed101SpreadsItsFanOutInText pins S12's Rule C on the
// congruent probe graph of seed 101 under DOWN, in both profiles: the
// congruence is applied and its fan-out from src is spread, with no
// congruence_fanout_skipped record.
func TestLayout_ProbeSeed101SpreadsItsFanOutInText(t *testing.T) {
	g := seed101(t)
	for _, text := range []bool{false, true} {
		cfg := screen()
		if text {
			cfg = TextConfig(model.Down)
		}
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, cfg, nil)
		require.NoError(t, err)
		require.Len(t, pg.AppliedCongruences, 1, "text=%v", text)
		assert.Len(t, pg.AppliedCongruences[0].FanOut, 2, "text=%v: the fan-out from src is reported", text)
		for _, d := range decisions(t, buf, "congruence") {
			assert.NotContains(t, d, "congruence_fanout_skipped", "text=%v", text)
		}
	}
}

func TestFanShape(t *testing.T) {
	// A source s over two members' nodes m1 and m2, in the engine's frame.
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "s", X: 200, Y: 20, Width: 80, Height: 40},
			{ID: "m1", X: 100, Y: 200, Width: 80, Height: 40},
			{ID: "m2", X: 300, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "s", To: "m1", Points: []model.Point{{X: 190, Y: 40}, {X: 190, Y: 100}, {X: 100, Y: 100}, {X: 100, Y: 180}}},
			{From: "s", To: "m2", Points: []model.Point{{X: 210, Y: 40}, {X: 210, Y: 100}, {X: 300, Y: 100}, {X: 300, Y: 180}}},
		},
	}
	box := [2]float64{0, 40} // s's top and bottom
	assert.Empty(t, fanShape(pg, []int{0, 1}, box), "a pair on one lane")

	pg.Edges[1].Points[1].Y, pg.Edges[1].Points[2].Y = 108, 108
	assert.Equal(t, "lanes", fanShape(pg, []int{0, 1}, box), "a pair on two lanes")

	// Side exits: the first run across the flow axis lies inside the
	// source's box, the spread run below it.
	pg.Edges[0].Points = []model.Point{{X: 160, Y: 20}, {X: 140, Y: 20}, {X: 140, Y: 100}, {X: 100, Y: 100}, {X: 100, Y: 180}}
	pg.Edges[1].Points = []model.Point{{X: 240, Y: 20}, {X: 260, Y: 20}, {X: 260, Y: 100}, {X: 300, Y: 100}, {X: 300, Y: 180}}
	assert.Empty(t, fanShape(pg, []int{0, 1}, box), "side exits spreading on one lane")

	// A run across the flow axis less than congruentTol beyond the
	// source's box is no spread run, as C17.3 finds it: m1's spreads at
	// 100, on m2's lane.
	pg.Edges[0].Points = []model.Point{{X: 190, Y: 40}, {X: 190, Y: 40.005}, {X: 180, Y: 40.005}, {X: 180, Y: 100}, {X: 100, Y: 100}, {X: 100, Y: 180}}
	pg.Edges[1].Points = []model.Point{{X: 210, Y: 40}, {X: 210, Y: 100}, {X: 300, Y: 100}, {X: 300, Y: 180}}
	assert.Empty(t, fanShape(pg, []int{0, 1}, box), "a run within congruentTol of the box")

	pg.Edges[0].Points = []model.Point{{X: 190, Y: 40}, {X: 190, Y: 100}, {X: 320, Y: 100}, {X: 320, Y: 150}, {X: 100, Y: 150}, {X: 100, Y: 180}}
	pg.Edges[1].Points = []model.Point{{X: 210, Y: 40}, {X: 210, Y: 100}, {X: 300, Y: 100}, {X: 300, Y: 180}}
	assert.Equal(t, "crossing", fanShape(pg, []int{0, 1}, box), "a fan that crosses itself")
}

// TestCopyGraph turns a representative's layered graph onto a member's
// level (S12, Rule A): each vertex on its layer and in its place under the
// member's node and edge indices, a dummy on its edge's counterpart with
// that edge's slot (S13), each chain and reversal on the counterpart edge.
// The member declares its nodes and edges in another order, so every index
// moves. The copy takes no Bands: only S6's ordering reads them, and a
// copying level is laid out as a copy, never ordered.
func TestCopyGraph(t *testing.T) {
	rep := lgraphtest.Level(t, "a->b", "b->c", "c->a")
	reversed := []bool{false, false, true} // c->a runs down from a, past layer 1
	rg, err := lgraph.Build(rep, []int{0, 1, 2}, reversed, 10)
	require.NoError(t, err)
	require.Len(t, rg.Vertices, 4, "three nodes and c->a's dummy")

	member := lgraphtest.Level(t, "z", "x", "y", "y->z", "z->x", "x->y")
	nodeOf := []int{1, 2, 0} // a, b, c: x, y, z
	edgeOf := []int{2, 0, 1} // a->b, b->c, c->a: x->y, y->z, z->x
	g := copyGraph(rg, member, nodeOf, edgeOf)

	assert.Same(t, member, g.Level)
	assert.Equal(t, []lgraph.Vertex{
		{ID: "z", Node: 0, Edge: -1, Layer: 2, W: 80},
		{ID: "x", Node: 1, Edge: -1, Layer: 0, W: 80},
		{ID: "y", Node: 2, Edge: -1, Layer: 1, W: 80},
		{ID: "z->x#0@1", Node: -1, Edge: 1, Layer: 1, W: 10},
	}, g.Vertices)
	assert.Equal(t, [][]int{{1}, {2, 3}, {0}}, g.Layers)
	assert.Equal(t, [][]int{{2, 0}, {1, 3, 0}, {1, 2}}, g.Chains, "y->z, z->x from x down, x->y")
	assert.Equal(t, []bool{false, true, false}, g.Reversed)
	assert.Nil(t, g.Bands)
}

func TestCopyClasses_JoinCongruencesAcrossLevels(t *testing.T) {
	acs := []model.AppliedCongruence{
		{RepEdges: []int{1, 2}, Members: []model.AppliedCongruenceMember{{Edges: []int{5, 6}}}}, // the outer set
		{RepEdges: []int{1}, Members: []model.AppliedCongruenceMember{{Edges: []int{2}}}},       // a set inside its representative
		{RepEdges: []int{5}, Members: []model.AppliedCongruenceMember{{Edges: []int{6}}}},       // and inside its member
	}
	assert.Equal(t, map[int][]int{1: {2, 5, 6}}, copyClasses(8, acs), "one class, led by its first edge")
	assert.Empty(t, copyClasses(3, nil))
}

// TestLayout_CongruentLabelsThatOverlapAreAllMarkedUnresolved pins S10 on
// the labels of the edges a congruence pairs (S12): they place together,
// and when their boxes overlap at every spot all of them take the least
// overlap and are marked unresolved (C14.4). Under DOWN and UP a's middle
// label is far wider than the members' offset, so b's, moved as its wire
// is, lands on it at every spot: both keep a position, marked
// unresolved, on screen and in text. TestLayout_CongruenceLabelsPassC14
// checks the same layouts against the contract alone, which both labels
// dropped would pass too.
func TestLayout_CongruentLabelsThatOverlapAreAllMarkedUnresolved(t *testing.T) {
	g := wideAndNarrow(t)
	for _, dir := range []model.Direction{model.Down, model.Up} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			pg, err := Layout(context.Background(), g, cfg, nil)
			require.NoError(t, err)
			require.NotEmpty(t, pg.AppliedCongruences, "%s text=%v", dir, text)
			for _, id := range []string{g.Edges[1].ID, g.Edges[4].ID} {
				e := edge(t, pg, id)
				assert.NotNil(t, e.LabelPos, "%s text=%v: %s keeps a position", dir, text, id)
				assert.True(t, e.LabelUnresolved, "%s text=%v: %s is marked unresolved", dir, text, id)
			}
		}
	}
}

// wideAndNarrow is twoDCs with a's middle wire labelled far wider than
// the members' offset and b's counterpart labelled narrow: b's label,
// moved as its wire is from a's, lands on a's (S10, S12).
func wideAndNarrow(t *testing.T) model.Graph {
	t.Helper()
	g := twoDCs(t)
	g.Edges[1].Label = strings.Repeat("w", 74)
	g.Edges[4].Label = "x"
	return g
}

// TestLayout_CongruenceLabelsPassC14 lays out three congruence-heavy graphs
// (two and three data centers, and a pair whose representative's label is
// far wider than its members' offset) in every direction and profile and
// checks the result against the full C14, member and fan-out labels
// included.
func TestLayout_CongruenceLabelsPassC14(t *testing.T) {
	for _, g := range []model.Graph{datacenters(t), threeDCs(t), wideAndNarrow(t)} {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				g.Direction = dir
				cfg, lim := screen(), contract.ScreenLimits()
				if text {
					cfg, lim = TextConfig(dir), contract.TextLimits(dir)
				}
				pg, err := Layout(context.Background(), g, cfg, nil)
				require.NoError(t, err)
				require.NotEmpty(t, pg.AppliedCongruences)
				for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
					t.Errorf("%s text=%v: %s %s: %s", dir, text, v.Rule, v.Subject, v.Detail)
				}
			}
		}
	}
}

// zones is a load balancer feeding three congruent zones (S12), za, zb
// and zc, each holding one node, titled in turn by titles.
func zones(t *testing.T, titles ...string) model.Graph {
	t.Helper()
	g := graph(t, nil, "lb->a", "lb->b", "lb->c")
	for i, id := range []string{"a", "b", "c"} {
		g.Groups = append(g.Groups, model.Group{ID: "z" + id, Label: titles[i], Contains: []string{id}, Depth: 1})
	}
	return g
}

// podZones is a load balancer feeding two congruent zones (S12), za and
// zb, each holding a group, ia and ib, of one node; inner titles the two
// inner groups.
func podZones(t *testing.T, inner ...string) model.Graph {
	t.Helper()
	g := graph(t, nil, "lb->a", "lb->b")
	for i, id := range []string{"a", "b"} {
		g.Groups = append(g.Groups,
			model.Group{ID: "z" + id, Label: "Zone " + strings.ToUpper(id), Children: []string{"i" + id}, Depth: 1},
			model.Group{ID: "i" + id, Label: inner[i], Contains: []string{id}, Depth: 2})
	}
	return g
}

// TestLayout_CopiesShareTheTallestTitleBand pins S9's band for groups whose
// levels copy one level (S12): the largest reach below TitleMid among
// their titles, so that their boxes match and their content sits at the
// same offset in each, whichever of them has the title of more lines, the
// representative or a member, flat or nested, in every direction and both
// profiles; each keeps its own title's extents for C13, and the layout
// meets the contract.
func TestLayout_CopiesShareTheTallestTitleBand(t *testing.T) {
	cases := []struct {
		name  string
		g     model.Graph
		rep   string
		moved map[string][][2]string // per member group: its pairs with the representative's, groups and nodes
	}{
		{"a member's title has more lines", zones(t, "Zone A", "Zone B\nstandby", "Zone C"), "za",
			map[string][][2]string{"zb": {{"a", "b"}}, "zc": {{"a", "c"}}}},
		{"the representative's title has more lines", zones(t, "Zone A\nprimary", "Zone B", "Zone C"), "za",
			map[string][][2]string{"zb": {{"a", "b"}}, "zc": {{"a", "c"}}}},
		{"a nested member's title has more lines", podZones(t, "Pods", "Pods\nstandby\nthird line"), "za",
			map[string][][2]string{"zb": {{"ia", "ib"}, {"a", "b"}}}},
	}
	for _, tc := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				t.Run(tc.name+"/"+dir.String()+"/"+map[bool]string{false: "screen", true: "text"}[text], func(t *testing.T) {
					g := tc.g
					g.Direction = dir
					cfg, lim := screen(), contract.ScreenLimits()
					if text {
						cfg, lim = TextConfig(dir), contract.TextLimits(dir)
					}
					pg, err := Layout(context.Background(), g, cfg, nil)
					require.NoError(t, err)
					for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
						t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
					}
					require.Len(t, pg.AppliedCongruences, 1)
					for member, pairs := range tc.moved {
						// translation fails unless the two boxes match
						d := translation(t, pg, tc.rep, member)
						for _, p := range pairs {
							got := translation(t, pg, p[0], p[1])
							assert.InDelta(t, d.X, got.X, 0.01, "%s moves with %s", p[1], member)
							assert.InDelta(t, d.Y, got.Y, 0.01, "%s moves with %s", p[1], member)
						}
					}
					for _, gr := range g.Groups {
						_, h := size.Title(gr.Label, cfg.Size)
						if text {
							h *= cellH
						}
						assert.InDelta(t, h, group(t, pg, gr.ID).LabelHeight, 1e-9, "%s keeps its own title's height", gr.ID)
					}
				})
			}
		}
	}
}
