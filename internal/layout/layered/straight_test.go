package layered

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// TestLayout_TextTakesTheRouteWithFewerBends pins S8's two slides of the
// text profile in every direction (S8, Stops; S9). A port slides onto its
// wire's run of dummies however far, onto its face's corner cell where its
// node then grows there for room (S8, Room): in
// testdata/a-back-edge-off-its-run.json Lint and All green? hold Fix's
// back edge on Fix's corner column, and the edge leaves Fix's top under
// it, one bend, as on screen (under RIGHT and LEFT, the control, it takes
// one already). A port anchored on a group's face slides within its
// anchor's slide, the wire inside the group following it: in
// testdata/hops-between-groups.json each Sleep's wire runs straight into
// its Counter where that Counter's face holds a cell on the Sleep's row,
// fast->c1 under RIGHT and LEFT, its wire inside channel1 a run across a
// lane's channel, and slow->c2 under DOWN and UP, its wire inside channel2
// a single point beside a closed channel. The controls keep their two
// bends: fast->c1 under DOWN and UP, whose anchored ports lie two cells
// apart, wider than Span, and slow->c2 under RIGHT and LEFT, whose Sleep's
// row is its Counter's bottom border. Every layout meets the whole
// contract in the text profile, with no wire end on a corner cell (C8.6).
func TestLayout_TextTakesTheRouteWithFewerBends(t *testing.T) {
	cases := []struct {
		file, edge string
		bends      map[model.Direction]int
	}{
		{"a-back-edge-off-its-run.json", "fix->push#0", map[model.Direction]int{model.Down: 1, model.Up: 1, model.Right: 1, model.Left: 1}},
		{"hops-between-groups.json", "fast->c1#0", map[model.Direction]int{model.Down: 2, model.Up: 2, model.Right: 0, model.Left: 0}},
		{"hops-between-groups.json", "slow->c2#0", map[model.Direction]int{model.Down: 0, model.Up: 0, model.Right: 2, model.Left: 2}},
	}
	for _, tc := range cases {
		for _, dir := range textDirs {
			t.Run(fmt.Sprintf("%s/%s/%s", tc.file, tc.edge, dir), func(t *testing.T) {
				g, pg := example(t, tc.file, dir, nil)
				for _, v := range textCheck(g, pg, dir) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				assert.Empty(t, cornerEnds(pg), "no wire end on a corner cell")
				e := edge(t, pg, tc.edge)
				require.GreaterOrEqual(t, len(e.Points), 2)
				assert.Equal(t, tc.bends[dir], len(e.Points)-2, "bends: %v", e.Points)
			})
		}
	}
}

// TestLayout_DeterministicTextSlides is C1 for S8's two slides of the text
// profile (S8, Stops): a port onto its wire's run, its head tried before
// its tail, and a port anchored on a group's face, its wire inside the
// group following it. Each example of
// TestLayout_TextTakesTheRouteWithFewerBends repeats byte-identically, 50
// times, in every direction.
func TestLayout_DeterministicTextSlides(t *testing.T) {
	for _, file := range []string{"a-back-edge-off-its-run.json", "hops-between-groups.json"} {
		for _, dir := range textDirs {
			g, _ := example(t, file, dir, nil)
			first := runLayout(t, g, TextConfig(dir))
			for range 49 {
				require.Equal(t, first, runLayout(t, g, TextConfig(dir)), "%s %s", file, dir)
			}
		}
	}
}
