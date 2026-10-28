package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// rect is an 80 x 40 rectangle centered on (x, y).
func rect(id string, x, y float64) model.PositionedNode {
	return model.PositionedNode{ID: id, Shape: model.ShapeRect, X: x, Y: y, Width: 80, Height: 40}
}

func shaped(id string, s model.Shape, x, y, w, h float64) model.PositionedNode {
	return model.PositionedNode{ID: id, Shape: s, X: x, Y: y, Width: w, Height: h}
}

// wire is an edge from→to through the points (x0,y0), (x1,y1), ...
func wire(from, to string, xy ...float64) model.PositionedEdge {
	e := model.PositionedEdge{ID: from + "->" + to + "#0", From: from, To: to}
	for i := 0; i+1 < len(xy); i += 2 {
		e.Points = append(e.Points, model.Point{X: xy[i], Y: xy[i+1]})
	}
	return e
}

func layout(w, h float64, nodes []model.PositionedNode, edges ...model.PositionedEdge) *model.PositionedGraph {
	return &model.PositionedGraph{Width: w, Height: h, Nodes: nodes, Edges: edges}
}

func check(pg *model.PositionedGraph) []Violation {
	return Check(pg, Options{Limits: ScreenLimits(), Direction: model.Down})
}

// chain is the smallest clean layout: a above b, one straight wire.
func chain() *model.PositionedGraph {
	return layout(120, 180,
		[]model.PositionedNode{rect("a", 60, 40), rect("b", 60, 140)},
		wire("a", "b", 60, 60, 60, 120))
}

// clean is a layout that satisfies every rule: a feeds diamond d, whose
// side vertices feed b and c inside group g; the d->c wire has a label.
func clean() *model.PositionedGraph {
	pg := layout(300, 350,
		[]model.PositionedNode{
			rect("a", 150, 40),
			shaped("d", model.ShapeDiamond, 150, 143, 80, 46),
			rect("b", 100, 290),
			rect("c", 220, 290),
		},
		wire("a", "d", 150, 60, 150, 120),
		wire("d", "b", 110, 143, 90, 143, 90, 270),
		wire("d", "c", 190, 143, 220, 143, 220, 270),
	)
	pg.Groups = []model.PositionedGroup{{
		ID: "g", Label: "Pool", X: 20, Y: 220, Width: 260, Height: 110,
		Contains: []string{"b", "c"}, Depth: 1, LabelWidth: 40, LabelHeight: 14,
	}}
	pg.Edges[2].Label = "yes"
	pg.Edges[2].LabelPos = &model.Point{X: 239, Y: 200}
	pg.Edges[2].LabelWidth, pg.Edges[2].LabelHeight = 24, 14
	return pg
}

func TestCheck_CleanLayouts(t *testing.T) {
	assert.Empty(t, check(chain()))
	assert.Empty(t, check(clean()))
	assert.Nil(t, Check(nil, Options{Limits: ScreenLimits()}))
}

// skips keeps the findings of vs that report a clause the check skipped:
// the ones about the whole layout, subject "layout".
func skips(vs []Violation) []string {
	var out []string
	for _, v := range vs {
		if v.Subject == "layout" {
			out = append(out, v.Rule)
		}
	}
	return out
}

// TestCheck_ACheckWithoutADirectionDoesNotSkipSilently pins C8 and
// C17.3's skip. Check takes its direction from its caller
// (Options.Direction) or else from the layout (PositionedGraph.Direction);
// with neither, it skips the clauses that need the flow axis, C8.2–C8.5
// and C17.3's pairing, and reports each one it skipped, once, subject
// "layout". Each subtest is a hand-built DOWN layout with one defect only
// a direction finds: a forward edge entering diamond d at its left vertex
// (C8.2), and a fan-out pair whose spread runs lie on two tracks (C17.3).
func TestCheck_ACheckWithoutADirectionDoesNotSkipSilently(t *testing.T) {
	noDir := Options{Limits: ScreenLimits()}
	down := Options{Limits: ScreenLimits(), Direction: model.Down}
	t.Run("C8.2-C8.5", func(t *testing.T) {
		intoLeft := func() *model.PositionedGraph {
			return fan(model.ShapeDiamond, wire("a", "d", 100, 60, 100, 80, 40, 80, 40, 143, 60, 143))
		}
		want := check(intoLeft())
		require.Equal(t, []string{"C8.2"}, rules(want), "under DOWN, one violation: %v", want)
		require.True(t, has(want, "C8.2", "a->d#0"), "under DOWN, C8.2: %v", want)

		vs := Check(intoLeft(), noDir)
		assert.Equal(t, []string{"C8.2", "C8.3", "C8.4", "C8.5"}, skips(vs), "without a direction, each skipped clause once: %v", vs)
		assert.Equal(t, []string{"C8.2", "C8.3", "C8.4", "C8.5"}, rules(vs), "and nothing else: %v", vs)

		recorded := intoLeft()
		recorded.Direction = model.Down
		assert.Equal(t, want, Check(recorded, noDir), "the layout's recorded direction")

		up := intoLeft()
		up.Direction = model.Up
		assert.Empty(t, skips(Check(up, noDir)), "the recorded UP is a direction")
		assert.False(t, has(Check(up, noDir), "C8.2", "a->d#0"), "under the recorded UP, a->d is a back edge at a cross-axis vertex")
		assert.Equal(t, want, Check(up, down), "Options.Direction overrides the recorded one")
	})
	t.Run("C17.3", func(t *testing.T) {
		twoTracks := func() *model.PositionedGraph {
			pg := siblings()
			pg.Edges[1].Points[1].Y, pg.Edges[1].Points[2].Y = 108, 108
			return pg
		}
		want := check(twoTracks())
		require.Equal(t, []string{"C17.3"}, congruenceRules(want), "under DOWN, one C17 violation: %v", want)
		require.True(t, has(want, "C17.3", "s->m2#0"), "under DOWN, C17.3: %v", want)

		// a layout with edges and a fan-out: every skipped clause
		vs := Check(twoTracks(), noDir)
		assert.Equal(t, []string{"C8.2", "C8.3", "C8.4", "C8.5", "C17.3"}, skips(vs), "without a direction, each skipped clause once: %v", vs)
		assert.Equal(t, []string{"C17.3"}, congruenceRules(vs), "the pairing skipped, the crossings checked: %v", vs)

		recorded := twoTracks()
		recorded.Direction = model.Down
		assert.Equal(t, want, Check(recorded, noDir), "the layout's recorded direction")

		right := twoTracks()
		right.Direction = model.Right
		assert.Empty(t, skips(Check(right, noDir)), "the recorded RIGHT is a direction")
		assert.False(t, has(Check(right, noDir), "C17.3", "s->m2#0"), "under the recorded RIGHT, s->m2 has no spread run")
		assert.Equal(t, want, Check(right, down), "Options.Direction overrides the recorded one")
	})
}

// TestCheck_NoDirectionNoFindingWhenNothingSkipped pins the skip's
// condition: a check without a direction reports a clause it skipped only
// when the clause had something to check, an edge other than a self-loop
// for C8.2–C8.5 and a fan-out of two or more routed edges for C17.3's
// pairing (a lone edge has nothing to pair).
func TestCheck_NoDirectionNoFindingWhenNothingSkipped(t *testing.T) {
	noDir := Options{Limits: ScreenLimits()}
	assert.Empty(t, Check(layout(120, 80, []model.PositionedNode{rect("a", 60, 40)}), noDir), "no edges")

	loop := layout(200, 80, []model.PositionedNode{rect("a", 60, 40)},
		wire("a", "a", 100, 30, 140, 30, 140, 50, 100, 50))
	assert.Empty(t, skips(Check(loop, noDir)), "a self-loop only")

	assert.Equal(t, []string{"C8.2", "C8.3", "C8.4", "C8.5"}, skips(Check(chain(), noDir)), "an edge, no fan-out")

	pairSkipped := func(pg *model.PositionedGraph) bool { return has(Check(pg, noDir), "C17.3", "layout") }
	assert.True(t, pairSkipped(siblings()), "a fan-out of two routed edges")
	lone := siblings()
	lone.AppliedCongruences[0].FanOut = []int{0}
	assert.False(t, pairSkipped(lone), "a fan-out of one edge")
	unrouted := siblings()
	unrouted.Edges[1].Points = unrouted.Edges[1].Points[:1]
	assert.False(t, pairSkipped(unrouted), "a fan-out of two edges, one unrouted")
}

// rules lists the rule of each violation of vs, in order.
func rules(vs []Violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Rule)
	}
	return out
}

func TestRuleIDs_AreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range RuleIDs {
		require.False(t, seen[id], "duplicate rule id %s", id)
		seen[id] = true
	}
}

// TestRuleIDs_MatchEmitters reads every non-test .go file in the package
// and collects the id of each c.add(...) call, so an emitted id missing
// from RuleIDs, or a RuleIDs entry nothing emits, fails.
func TestRuleIDs_MatchEmitters(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	re := regexp.MustCompile(`c\.add\("([^"]+)"`)
	emitted := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, m := range re.FindAllSubmatch(src, -1) {
			emitted[string(m[1])] = true
		}
	}
	want := map[string]bool{}
	for _, id := range RuleIDs {
		want[id] = true
	}
	assert.Equal(t, want, emitted)
}

func TestTextLimits(t *testing.T) {
	down := Limits{
		NodeClearance: 16, TrackGap: 16, PortGap: 8, StubMin: 24, NodeGap: 40,
		LabelGap: 8, Margin: 16, EnvelopeDepth: 8, EnvelopeHalf: 8, TitleInsetX: 24, TitleCenterY: 8, TitlePad: 8,
		CellW: 8, CellH: 16,
	}
	assert.Equal(t, down, TextLimits(model.Down))
	assert.Equal(t, down, TextLimits(model.Up))
	sideways := down
	sideways.PortGap, sideways.NodeGap = 16, 32
	assert.Equal(t, sideways, TextLimits(model.Right))
	assert.Equal(t, sideways, TextLimits(model.Left))
}

func TestCheck_TextReadsEveryShapeAsABox(t *testing.T) {
	// a enters diamond d on its top side 20 px left of the top vertex: off
	// the drawn diamond, but on the box the text profile draws.
	pg := layout(120, 250,
		[]model.PositionedNode{rect("a", 40, 40), shaped("d", model.ShapeDiamond, 60, 183, 80, 46)},
		wire("a", "d", 40, 60, 40, 160))
	screen := check(pg)
	assert.True(t, has(screen, "C2.2", "a->d#0"), "on screen the end misses the diamond's outline")
	assert.True(t, has(screen, "C8.1", "a->d#0"), "on screen the end misses the diamond's vertices")

	text := Check(pg, Options{Limits: ScreenLimits(), Direction: model.Down, Text: true})
	assert.False(t, has(text, "C2.2", "a->d#0"))
	assert.False(t, has(text, "C8.1", "a->d#0"))
	assert.Equal(t, model.ShapeDiamond, pg.Nodes[1].Shape, "the check leaves the layout untouched")
}
