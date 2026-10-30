package layered

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// TestLayout_TextTakesTheRouteWithFewerBends pins S8's slides of the text
// profile in every direction (S8, Stops; S9). A port slides onto its
// wire's run of dummies however far, onto its face's corner cell where its
// node then grows there for room (S8, Room): in
// testdata/a-back-edge-off-its-run.json Lint and All green? hold Fix's
// back edge on Fix's corner column, and the edge leaves Fix's top under
// it, one bend, as on screen (under RIGHT and LEFT, the control, it takes
// one already). A port anchored on a group's face slides within its
// anchor's slide, the wire inside the group following it, however far: in
// testdata/hops-between-groups.json, unlabelled so that each face spreads
// for its ends alone (its two labelled back edges make labelled fans of
// QueueControl's face and the Counters', S8 Shape ports, and with them
// slow->c2 takes two bends under RIGHT and LEFT), each Sleep's wire runs straight into
// its Counter under RIGHT and LEFT, fast->c1 with its wire inside channel1
// a run across a lane's channel, slow->c2 with its wire inside channel2 a
// single point beside a closed channel, where c2, its out-port to asm2
// given way onto its corner cell, grew a row for room and so holds a cell
// on slow's row; under DOWN and UP fast->c1 runs straight too, and so does
// slow->c2, its anchored ports four columns apart, wider than Span. A
// port slides onto an anchored port that may not slide, however far: in
// testdata/a-wire-out-of-a-nested-group.json the wire from Cache 1, which
// leaves Rack 1 and Zone 1, runs straight into Primary DB under DOWN and
// UP, Primary DB's in-port sliding three columns onto Zone 1's port, whose
// wire inside leaves a group of its own and so has no slide; in
// testdata/a-wire-into-a-nested-group.json, the mirror, Primary DB's
// out-port slides two columns onto Zone 1's in-port, and the wire runs
// straight into Cache 1 (under RIGHT and LEFT, the control, both run
// straight already); in testdata/a-wire-from-a-nested-group-onto-a-corner.json
// Shared collector's in-port slides onto its corner cell under Outer's
// port, and the node grows two cells there, from 20 to 22 columns, so the
// end lies inside its corners (S8, Room; under RIGHT and LEFT, the control,
// Outer's port lies off its box and the wire keeps its two bends, the node
// its 20 columns). Every layout meets the whole contract in the text
// profile, with no wire end on a corner cell (C8.6).
func TestLayout_TextTakesTheRouteWithFewerBends(t *testing.T) {
	cases := []struct {
		file, edge string
		bends      map[model.Direction]int
		node       string                      // a node whose width in columns width pins, if any
		width      map[model.Direction]float64 // node's width in columns per direction
		bare       bool                        // every edge label cleared
	}{
		{"a-back-edge-off-its-run.json", "fix->push#0", map[model.Direction]int{model.Down: 1, model.Up: 1, model.Right: 1, model.Left: 1}, "", nil, false},
		{"hops-between-groups.json", "fast->c1#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 0, model.Left: 0}, "", nil, true},
		{"hops-between-groups.json", "slow->c2#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 0, model.Left: 0}, "", nil, true},
		{"a-wire-out-of-a-nested-group.json", "cache->db#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 0, model.Left: 0}, "", nil, false},
		{"a-wire-into-a-nested-group.json", "db->cache#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 0, model.Left: 0}, "", nil, false},
		{"a-wire-from-a-nested-group-onto-a-corner.json", "n->p#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 2, model.Left: 2},
			"p", map[model.Direction]float64{model.Down: 22, model.Up: 22, model.Right: 20, model.Left: 20}, false},
	}
	for _, tc := range cases {
		for _, dir := range textDirs {
			t.Run(fmt.Sprintf("%s/%s/%s", tc.file, tc.edge, dir), func(t *testing.T) {
				var edit func(*model.Graph)
				if tc.bare {
					edit = func(g *model.Graph) { *g = unlabelled(*g) }
				}
				g, pg := example(t, tc.file, dir, edit)
				for _, v := range textCheck(g, pg, dir) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				assert.Empty(t, cornerEnds(pg), "no wire end on a corner cell")
				e := edge(t, pg, tc.edge)
				require.GreaterOrEqual(t, len(e.Points), 2)
				assert.Equal(t, tc.bends[dir], len(e.Points)-2, "bends: %v", e.Points)
				if tc.node != "" {
					assert.Equal(t, tc.width[dir], positioned(t, pg, tc.node).Width/model.TextCellW, "%s's width in columns", tc.node)
				}
			})
		}
	}
}
