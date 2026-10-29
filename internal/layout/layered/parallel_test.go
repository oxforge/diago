package layered

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// TestLayout_ParallelDecisionLabelsWrapAlike pins S1's Parallel labels
// through Layout, in every direction. A cascade of three decisions,
// "Accept 0?", "Accept 1?" and "Accept 2?", whose labels compact alone
// onto two lines, one and two, wraps alike on two lines (cascade); so do
// the same three fed by one node (fan) and the cascade inside a group
// (grouped). The controls: relabelled "Accept 4?" to "Accept 6?", which
// compact alone onto two lines each, they keep them; a lone decision,
// "All green?", compacts onto two lines for a 1.3% gain, under the 5% a
// member of a group needs to wrap on its own, as it does alone; and in
// text no label compacts.
func TestLayout_ParallelDecisionLabelsWrapAlike(t *testing.T) {
	raw, err := os.ReadFile("testdata/a-cascade-of-parallel-decisions.json")
	require.NoError(t, err)
	cascade, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	control := *cascade
	control.Nodes = slices.Clone(cascade.Nodes)
	renumber := strings.NewReplacer("0", "4", "1", "5", "2", "6")
	for i, n := range control.Nodes {
		if n.Shape == model.ShapeDiamond {
			control.Nodes[i].Label = renumber.Replace(n.Label)
		}
	}
	grouped := *cascade
	grouped.Groups = []model.Group{{ID: "checks", Label: "Checks", Contains: []string{"d0", "x0", "d1", "x1", "d2", "x2"}}}
	accept := map[string]string{"d0": "Accept 0?", "d1": "Accept 1?", "d2": "Accept 2?"}
	fan := graph(t, accept, "s:rounded->d0:diamond", "s->d1:diamond", "s->d2:diamond", "d0->x0", "d1->x1", "d2->x2")
	lone := graph(t, map[string]string{"gate": "All green?"}, "s->gate:diamond", "gate->ok", "gate->fix")

	lines := func(t *testing.T, pg *model.PositionedGraph, ids ...string) [][]string {
		t.Helper()
		var out [][]string
		for _, id := range ids {
			out = append(out, positioned(t, pg, id).Lines)
		}
		return out
	}
	twoLines := func(digits ...string) [][]string {
		var out [][]string
		for _, d := range digits {
			out = append(out, []string{"Accept", d + "?"})
		}
		return out
	}
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, c := range []struct {
			name string
			g    model.Graph
		}{{"cascade", *cascade}, {"fan", fan}, {"grouped", grouped}} {
			t.Run(dir.String()+"/"+c.name, func(t *testing.T) {
				pg, _ := layLogged(t, c.g, dir, false)
				assert.Equal(t, twoLines("0", "1", "2"), lines(t, pg, "d0", "d1", "d2"), "the three wrap alike")
			})
		}
		t.Run(dir.String()+"/control", func(t *testing.T) {
			pg, _ := layLogged(t, control, dir, false)
			assert.Equal(t, twoLines("4", "5", "6"), lines(t, pg, "d0", "d1", "d2"), "each keeps its own two lines")
		})
		t.Run(dir.String()+"/lone", func(t *testing.T) {
			pg, _ := layLogged(t, lone, dir, false)
			assert.Equal(t, []string{"All", "green?"}, positioned(t, pg, "gate").Lines, "a lone decision compacts as it does alone")
		})
		t.Run(dir.String()+"/text", func(t *testing.T) {
			pg, _ := layLogged(t, *cascade, dir, true)
			assert.Equal(t, [][]string{nil, nil, nil}, lines(t, pg, "d0", "d1", "d2"), "no label compacts in text")
		})
	}
}
