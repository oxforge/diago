package size

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
)

// flow builds a graph of nodes, each "id" or "id:shape:label", and edges,
// each "from->to", "from=>to" for a flat one.
func flow(t *testing.T, nodes []string, edges ...string) model.Graph {
	t.Helper()
	var g model.Graph
	for _, spec := range nodes {
		id, rest, _ := strings.Cut(spec, ":")
		shape, label, ok := strings.Cut(rest, ":")
		n := model.Node{ID: id, Label: id}
		if ok {
			s, err := model.ParseShape(shape)
			require.NoError(t, err)
			n.Shape, n.Label = s, label
		}
		g.Nodes = append(g.Nodes, n)
	}
	for _, spec := range edges {
		from, to, flat := strings.Cut(spec, "=>")
		if !flat {
			from, to, _ = strings.Cut(spec, "->")
		}
		g.Edges = append(g.Edges, model.Edge{ID: spec, From: from, To: to, Flat: flat})
	}
	return g
}

// linesOf measures g and returns each node's label lines by id.
func linesOf(t *testing.T, g model.Graph, o Options) map[string][]string {
	t.Helper()
	sizes := Measure(context.Background(), g, o)
	out := map[string][]string{}
	for i, n := range g.Nodes {
		out[n.ID] = sizes[i].Lines
	}
	return out
}

// wrapped returns the siblings_wrapped records of measuring g.
func wrapped(t *testing.T, g model.Graph, o Options) []map[string]any {
	t.Helper()
	ctx, buf := layoutdbgtest.Capture()
	Measure(ctx, g, o)
	var out []map[string]any
	for _, rec := range layoutdbgtest.Records(t, buf) {
		if rec["decision"] == "siblings_wrapped" {
			out = append(out, rec)
		}
	}
	return out
}

// TestMeasure_ParallelLabelsWrapAlike pins S1's Parallel labels: a
// cascade of "Accept 0?", "Accept 1?" and "Accept 2?", compacted alone onto
// two lines, one line and two, sums to 475.9 px on one line and 470.8 on
// two, so the three take two lines, which cost "Accept 1?" 0.8%, under the
// 5% it needs to keep its own; so do the three as a fan out of one node.
// Every member's box is its balanced wrap's at that count. The control:
// each label alone.
func TestMeasure_ParallelLabelsWrapAlike(t *testing.T) {
	nodes := []string{"s", "d0:diamond:Accept 0?", "d1:diamond:Accept 1?", "d2:diamond:Accept 2?"}
	two := map[string][]string{"s": nil, "d0": {"Accept", "0?"}, "d1": {"Accept", "1?"}, "d2": {"Accept", "2?"}}
	alone := map[string][]string{}
	for _, n := range flow(t, nodes).Nodes {
		alone[n.ID] = one(screen, n).Lines
	}
	require.Equal(t, map[string][]string{"s": nil, "d0": {"Accept", "0?"}, "d1": nil, "d2": {"Accept", "2?"}}, alone, "alone, they wrap apart")

	for _, c := range []struct {
		name string
		g    model.Graph
	}{
		{"a cascade", flow(t, nodes, "s->d0", "d0->d1", "d1->d2")},
		{"a fan", flow(t, nodes, "s->d0", "s->d1", "s->d2")},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, two, linesOf(t, c.g, screen))
			sizes := Measure(context.Background(), c.g, screen)
			d1 := one(screen, model.Node{ID: "d1", Label: "Accept\n1?", Shape: model.ShapeDiamond})
			assert.Equal(t, [2]float64{d1.W, d1.H}, [2]float64{sizes[2].W, sizes[2].H}, "Accept 1?'s box is its two lines'")
			recs := wrapped(t, c.g, screen)
			require.Len(t, recs, 1)
			assert.Equal(t, "S1", recs[0]["spec_ref"])
			assert.Equal(t, []any{"d0", "d1", "d2"}, recs[0]["nodes"])
			assert.Equal(t, 1.0, recs[0]["first_lines"])
			assert.Equal(t, 2.0, recs[0]["lines"])
			assert.Equal(t, []any{}, recs[0]["kept"])
			sums, ok := recs[0]["sums"].([]any)
			require.True(t, ok)
			require.Len(t, sums, 2)
			assert.InDelta(t, 475.9, sums[0], 0.05)
			assert.InDelta(t, 470.8, sums[1], 0.05)
		})
	}
}

// fixed is a screen Options whose measurer returns the widths given, every
// other text 10 px a rune, by 10 px a line, with no padding or minimum: a
// circle's box is then its widest line or its height, whichever is larger.
// A run of words given must be no narrower than a run it holds, as S1's
// balanced wrap assumes.
func fixed(widths map[string]float64) Options {
	return Options{
		Measure: func(text string, _ float64, _ string) (float64, float64) {
			lines := strings.Split(text, "\n")
			w := 0.0
			for _, l := range lines {
				lw, ok := widths[l]
				if !ok {
					lw = 10 * float64(len(l))
				}
				w = max(w, lw)
			}
			return w, 10 * float64(len(lines))
		},
		WrapWidth: 1000,
	}
}

// A member keeps its own count when it gains at least 5% there: in a fan
// of circles where "a b" is 100 px on one line and 30 on two, the group
// takes two lines (sums 119.1 against 50), and of the circles 19.1, 19 and
// 18.9 px on one line, 20 on two, the first (4.5% narrower alone) takes
// two lines and the others (5% and 5.5%) keep one.
func TestMeasure_ParallelLabelsKeepAGainOfFivePercent(t *testing.T) {
	o := fixed(map[string]float64{"a b": 100, "a": 30, "b": 30,
		"c d": 19.1, "e f": 19, "g h": 18.9, "c": 5, "d": 5, "e": 5, "f": 5, "g": 5, "h": 5})
	for _, c := range []struct {
		label string
		lines []string
	}{{"c d", []string{"c", "d"}}, {"e f", nil}, {"g h", nil}} {
		t.Run(c.label, func(t *testing.T) {
			g := flow(t, []string{"p", "x:circle:a b", "y:circle:" + c.label}, "p->x", "p->y")
			got := linesOf(t, g, o)
			assert.Equal(t, []string{"a", "b"}, got["x"])
			assert.Equal(t, c.lines, got["y"])
			kept := []any{}
			if c.lines == nil {
				kept = []any{"y"}
			}
			recs := wrapped(t, g, o)
			require.Len(t, recs, 1)
			assert.Equal(t, kept, recs[0]["kept"])
		})
	}
}

// The group's count is the smallest sum; a sum within a millionth of a
// pixel per member of a fewer-line count's keeps fewer lines. Two lines
// stand 20 px tall, so "a b", 21 px on one line, is 20 on two, and "c d"
// is 19 on one, 20 on two: both counts sum to 40, so the two take one
// line, which costs "a b" 4.8%.
func TestMeasure_ParallelLabelsTieTowardFewerLines(t *testing.T) {
	o := fixed(map[string]float64{"a b": 21, "c d": 19})
	g := flow(t, []string{"p", "x:circle:a b", "y:circle:c d"}, "p->x", "p->y")
	alone := map[string][]string{"x": one(o, g.Nodes[1]).Lines, "y": one(o, g.Nodes[2]).Lines}
	require.Equal(t, map[string][]string{"x": {"a", "b"}, "y": nil}, alone, "alone, they wrap apart")
	got := linesOf(t, g, o)
	assert.Equal(t, map[string][]string{"p": nil, "x": nil, "y": nil}, got)
}

// Members that try no line count in common keep their own: under a 50 px
// wrap width, "a b c d e f g h", 15 px wide, keeps one line and tries up
// to four, while "A B C D E F G H", each word 100 px wide, wraps onto
// eight.
func TestMeasure_ParallelLabelsWithNoCountInCommonKeepTheirOwn(t *testing.T) {
	o := fixed(nil)
	o.Measure = func(text string, _ float64, _ string) (float64, float64) {
		w := 0.0
		for _, r := range text {
			w++
			if r >= 'A' && r <= 'Z' {
				w += 99
			}
		}
		return w, 10
	}
	o.WrapWidth = 50
	g := flow(t, []string{"p", "x:circle:a b c d e f g h", "y:circle:A B C D E F G H"}, "p->x", "p->y")
	got := linesOf(t, g, o)
	assert.Equal(t, one(o, g.Nodes[1]).Lines, got["x"])
	assert.Len(t, got["y"], 8)
	recs := wrapped(t, g, o)
	require.Len(t, recs, 1)
	assert.Equal(t, 0.0, recs[0]["lines"])
	assert.Equal(t, []any{}, recs[0]["sums"])
	assert.Equal(t, []any{"x", "y"}, recs[0]["kept"])
}

// Only candidates are siblings: a node whose label compacts, with exactly
// one in-edge, a forward edge from another node, in the same container,
// of the same shape and word count as its sibling. "Accept 0?" and
// "Accept 1?" fanned out of s wrap alike on two lines (the control); in
// every variant "Accept 1?" is no sibling and keeps its one line.
func TestMeasure_ParallelLabelsNeedSiblings(t *testing.T) {
	nodes := []string{"s", "a:diamond:Accept 0?", "b:diamond:Accept 1?", "x"}
	fan := flow(t, nodes, "s->a", "s->b")
	require.Equal(t, []string{"Accept", "1?"}, linesOf(t, fan, screen)["b"], "the control: b wraps with a")

	grouped := fan
	grouped.Groups = []model.Group{{ID: "g", Label: "G", Contains: []string{"b"}}}
	// declared first, b is where S2's search enters the cycle s, b, so
	// the edge into it closes the cycle; declared after s, it does not
	backFirst := flow(t, []string{"b:diamond:Accept 1?", "s", "a:diamond:Accept 0?"}, "s->a", "s->b", "b->s")
	require.Equal(t, []string{"Accept", "1?"}, linesOf(t, flow(t, nodes, "s->a", "s->b", "b->s"), screen)["b"],
		"the control: b's in-edge is forward when s is declared first")
	for _, c := range []struct {
		name string
		g    model.Graph
	}{
		{"two in-edges", flow(t, nodes, "s->a", "s->b", "x->b")},
		{"a flat second in-edge", flow(t, nodes, "s->a", "s->b", "x=>b")},
		{"a self-loop", flow(t, nodes, "s->a", "s->b", "b->b")},
		{"a flat in-edge", flow(t, nodes, "s->a", "s=>b")},
		{"a back edge in", backFirst},
		{"another container", grouped},
		{"another shape", flow(t, []string{"s", "a:diamond:Accept 0?", "b:hexagon:Accept 1?"}, "s->a", "s->b")},
		{"another word count", flow(t, []string{"s", "a:diamond:Accept 0?", "b:diamond:Accept 1 ?"}, "s->a", "s->b")},
		{"no shared parent", flow(t, nodes, "s->a", "x->b")},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b model.Node
			for _, n := range c.g.Nodes {
				if n.ID == "b" {
					b = n
				}
			}
			assert.Equal(t, one(screen, b).Lines, linesOf(t, c.g, screen)["b"], "b wraps as it does alone")
			assert.Empty(t, wrapped(t, c.g, screen), "no group")
		})
	}
}

// A chain links siblings through a candidate only: with a second edge
// into "Accept 1?", the cascade's middle, "Accept 0?" and "Accept 2?" are
// no siblings, and each wraps as it does alone.
func TestMeasure_ParallelLabelsChainThroughCandidates(t *testing.T) {
	nodes := []string{"s", "d0:diamond:Accept 0?", "d1:diamond:Accept 1?", "d2:diamond:Accept 2?", "x"}
	got := linesOf(t, flow(t, nodes, "s->d0", "d0->d1", "d1->d2", "x->d1"), screen)
	assert.Equal(t, map[string][]string{"s": nil, "d0": {"Accept", "0?"}, "d1": nil, "d2": {"Accept", "2?"}, "x": nil}, got)
	assert.Empty(t, wrapped(t, flow(t, nodes, "s->d0", "d0->d1", "d1->d2", "x->d1"), screen))
}

// The text profile has no compact labels, so no parallel labels.
func TestMeasure_ParallelLabelsNotInCells(t *testing.T) {
	g := flow(t, []string{"s", "d0:diamond:Accept 0?", "d1:diamond:Accept 1?", "d2:diamond:Accept 2?"}, "s->d0", "d0->d1", "d1->d2")
	assert.Equal(t, map[string][]string{"s": nil, "d0": nil, "d1": nil, "d2": nil}, linesOf(t, g, inCells))
	assert.Empty(t, wrapped(t, g, inCells))
}

// A node's container is the innermost group listing it: "Accept 0?" and
// "Accept 1?", fanned out of s, wrap alike when the inner group of two
// nested ones lists both, and apart when it lists one and the outer group
// the other.
func TestMeasure_ParallelLabelsTakeTheInnermostContainer(t *testing.T) {
	nodes := []string{"s", "a:diamond:Accept 0?", "b:diamond:Accept 1?"}
	for _, c := range []struct {
		name         string
		inner, outer []string
		b            []string
	}{
		{"both in the inner group", []string{"a", "b"}, nil, []string{"Accept", "1?"}},
		{"one in each", []string{"a"}, []string{"b"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := flow(t, nodes, "s->a", "s->b")
			g.Groups = []model.Group{
				{ID: "outer", Label: "Outer", Contains: c.outer, Children: []string{"inner"}, Depth: 1},
				{ID: "inner", Label: "Inner", Contains: c.inner, Depth: 2},
			}
			got := linesOf(t, g, screen)
			assert.Equal(t, []string{"Accept", "0?"}, got["a"])
			assert.Equal(t, c.b, got["b"])
		})
	}
}

// In a diff's union (Counts set) a compact label takes its version's line
// count and the graph forms no group of its own: the cascade, which wraps
// alike on two lines by itself, takes one line for "Accept 0?" and two for
// "Accept 1?" as its versions give them; "Accept 2?" keeps its own two
// lines under a count it never tries (five), and "Accept 3?", unlisted,
// its own too.
func TestMeasure_ParallelLabelsInADiffTakeTheirVersionsCounts(t *testing.T) {
	g := flow(t, []string{"s", "d0:diamond:Accept 0?", "d1:diamond:Accept 1?", "d2:diamond:Accept 2?", "d3:diamond:Accept 3?"},
		"s->d0", "d0->d1", "d1->d2", "d2->d3")
	o := screen
	o.Counts = map[string]int{"s": 1, "d0": 1, "d1": 2, "d2": 5}
	assert.Equal(t, map[string][]string{"s": nil, "d0": nil, "d1": {"Accept", "1?"}, "d2": {"Accept", "2?"}, "d3": one(screen, g.Nodes[4]).Lines},
		linesOf(t, g, o))
	ctx, buf := layoutdbgtest.Capture()
	Measure(ctx, g, o)
	versioned := map[string]any{}
	for _, rec := range layoutdbgtest.Records(t, buf) {
		require.NotEqual(t, "siblings_wrapped", rec["decision"], "no group in a diff's union")
		if rec["decision"] == "version_wrapped" {
			versioned[rec["node"].(string)] = []any{rec["lines"], rec["own_lines"]}
		}
	}
	assert.Equal(t, map[string]any{"d0": []any{1.0, 2.0}, "d1": []any{2.0, 1.0}}, versioned, "the counts that differ from each label's own")
}
