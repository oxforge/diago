package layered

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	textrender "github.com/oxforge/diago/internal/render/text"
	"github.com/oxforge/diago/internal/schema"
)

// fanOutPath is a labelled fan in both faces of a bundle: four labelled
// edges from a to b and two labelled ones back, so a's out-face and b's
// in-face each hold six chain ends, every one labelled.
const fanOutPath = "testdata/a-labelled-fan-out.json"

// fanPitchPx is the pitch, in px, that the ports of a labelled text fan
// whose labels are labels keep under dir (S8, Shape ports): under DOWN and
// UP the widest display width and three columns, the wire's own and a
// blank on each side of the label; under RIGHT and LEFT the most rows and
// two, the wire's row and a blank before the next wire.
func fanPitchPx(dir model.Direction, labels ...string) float64 {
	wide, rows := 0, 0
	for _, l := range labels {
		lines := strings.Split(l, "\n")
		rows = max(rows, len(lines))
		for _, line := range lines {
			wide = max(wide, cells.Width(line))
		}
	}
	if dir == model.Right || dir == model.Left {
		return float64(rows+2) * cellH
	}
	return float64(wide+3) * cellW
}

// TestLayout_ATextFanOutsLabelsGetRoom pins S8 (Shape ports) for a
// labelled fan in the text profile, in every direction: on
// testdata/a-labelled-fan-out.json a's out-face and b's in-face spread
// their ports at least a pitch apart, the widest label's extent across the
// flow with its blanks and the wire's cell (fanPitchPx); a, a node as
// narrow as its one-letter label, grows across the flow to seven pitches
// for its six ends, as wide as the spread needs, with no cap; and the
// channel between a and b holds the widest label along the
// flow, under RIGHT and LEFT its display width and a blank at each end. So
// every label resolves (S10), each between the two nodes beside its own
// wire, no other wire nearer it, and the text renderer draws every one:
// none is dropped (text-label-dropped). A label of two lines takes room
// for its whole block. The control: the same graph unlabelled, whose
// faces widen for their ends alone, to two cells more than them (S8,
// Shape ports), and whose ports keep that spacing, closer than the pitch.
func TestLayout_ATextFanOutsLabelsGetRoom(t *testing.T) {
	cases := []struct {
		name    string
		relabel map[string]string
	}{
		{"one line", nil},
		{"two lines", map[string]string{"three": "thirty\nthree"}},
	}
	for _, c := range cases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"_"+dir.String(), func(t *testing.T) {
				g := hemmedGraph(t, fanOutPath, schema.ParseFlow, "", "", dir)
				var labels []string
				for i := range g.Edges {
					if l, ok := c.relabel[g.Edges[i].ID]; ok {
						g.Edges[i].Label = l
					}
					labels = append(labels, g.Edges[i].Label)
				}
				ctx, buf := layoutdbgtest.Capture()
				pg, err := Layout(ctx, g, TextConfig(dir), nil)
				require.NoError(t, err)
				checkText(t, g, pg)
				pitch := fanPitchPx(dir, labels...)

				a, b := positioned(t, pg, "a"), positioned(t, pg, "b")
				for _, face := range [][]float64{fanPorts(pg, dir, true), fanPorts(pg, dir, false)} {
					require.Len(t, face, 4)
					for k := 1; k < len(face); k++ {
						assert.GreaterOrEqual(t, face[k]-face[k-1], pitch-1e-6, "ports %d and %d a pitch apart: %v", k-1, k, face)
					}
				}
				_, aw := flowAxis(model.Point{X: a.Width, Y: a.Height}, dir)
				assert.GreaterOrEqual(t, aw, 7*pitch-1e-6, "a grows to seven pitches for its six ends")
				widened := 0.0
				for _, rec := range layoutdbgtest.Records(t, buf) {
					if rec["decision"] == "face_widened" && rec["node"] == "a" {
						widened, _ = rec["pitch"].(float64)
					}
				}
				assert.InDelta(t, pitch/cellOf(dir), widened, 1e-6, "face_widened logs the pitch, in cells")

				lo, hi := channel(a, b, dir)
				wide := 0
				for _, l := range labels {
					for _, line := range strings.Split(l, "\n") {
						wide = max(wide, cells.Width(line))
					}
				}
				if dir == model.Right || dir == model.Left {
					assert.GreaterOrEqual(t, hi-lo, float64(wide+2)*cellW-1e-6, "the channel holds the widest label and its blanks")
				}
				for i, e := range pg.Edges {
					require.NotNil(t, e.LabelPos, e.ID)
					assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
					box := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
					assert.LessOrEqual(t, nearerOther(pg, i, box), 1e-6, "%s: another wire lies nearer", e.ID)
					if e.From != "a" {
						continue // five and six run round the side
					}
					along := [2]float64{box[1], box[3]}
					if dir == model.Right || dir == model.Left {
						along = [2]float64{box[0], box[2]}
					}
					assert.GreaterOrEqual(t, along[0], lo-1e-6, "%s: between a and b", e.ID)
					assert.LessOrEqual(t, along[1], hi+1e-6, "%s: between a and b", e.ID)
				}
				res, err := textrender.Render(pg)
				require.NoError(t, err)
				assert.Empty(t, res.DroppedLabels, "no label dropped")

				// the control: unlabelled, the faces widen for their ends alone
				for i := range g.Edges {
					g.Edges[i].Label = ""
				}
				ctx, buf = layoutdbgtest.Capture()
				plain, err := Layout(ctx, g, TextConfig(dir), nil)
				require.NoError(t, err)
				checkText(t, g, plain)
				for _, rec := range layoutdbgtest.Records(t, buf) {
					if rec["decision"] == "face_widened" {
						assert.Equal(t, 8.0, rec["to"], "%s: two cells more than its six ends", rec["node"])
						assert.Equal(t, 0.0, rec["pitch"], "%s: no labelled fan", rec["node"])
					}
				}
				ports := fanPorts(plain, dir, true)
				require.Len(t, ports, 4)
				closest := math.Inf(1)
				for k := 1; k < len(ports); k++ {
					closest = min(closest, ports[k]-ports[k-1])
				}
				assert.Less(t, closest, pitch, "unlabelled, the ports keep the spread of their ends alone: %v", ports)
			})
		}
	}
}

// checkText fails t on every contract violation of pg, g's text layout.
func checkText(t *testing.T, g model.Graph, pg *model.PositionedGraph) {
	t.Helper()
	for _, v := range contract.Check(pg, contract.Options{Limits: contract.TextLimits(g.Direction), Direction: g.Direction, EdgeIDs: ids(g), Text: true}) {
		t.Errorf("text: %s %s: %s", v.Rule, v.Subject, v.Detail)
	}
}

// fanPorts returns, sorted across the flow, the ports of a's four edges to
// b on a's face (out) or on b's (not out).
func fanPorts(pg *model.PositionedGraph, dir model.Direction, out bool) []float64 {
	var ports []float64
	for _, e := range pg.Edges {
		if e.From != "a" {
			continue
		}
		p := e.Points[len(e.Points)-1]
		if out {
			p = e.Points[0]
		}
		_, across := flowAxis(p, dir)
		ports = append(ports, across)
	}
	slices.Sort(ports)
	return ports
}

// channel returns the stretch along the flow, in the output frame,
// between boxes a and b, a upstream of b in direction dir.
func channel(a, b model.PositionedNode, dir model.Direction) (lo, hi float64) {
	switch dir {
	case model.Up:
		return b.Y + b.Height/2, a.Y - a.Height/2
	case model.Right:
		return a.X + a.Width/2, b.X - b.Width/2
	case model.Left:
		return b.X + b.Width/2, a.X - a.Width/2
	}
	return a.Y + a.Height/2, b.Y - b.Height/2
}

// cellOf is the text cell across the flow under dir, in px: a column under
// DOWN and UP, a row under RIGHT and LEFT.
func cellOf(dir model.Direction) float64 {
	if dir == model.Right || dir == model.Left {
		return cellH
	}
	return cellW
}

// TestLayout_ALabelledFanReproducesOnItsOwnCarrier is C18.1 for a labelled
// fan in the text profile (S8, Shape ports): the example anchored on its
// own carrier lays out the same, in every direction.
func TestLayout_ALabelledFanReproducesOnItsOwnCarrier(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g := hemmedGraph(t, fanOutPath, schema.ParseFlow, "", "", dir)
		fresh, err := Layout(context.Background(), g, TextConfig(dir), nil)
		require.NoError(t, err)
		again, err := Layout(context.Background(), g, TextConfig(dir), fresh.LayoutHints)
		require.NoError(t, err)
		assert.Equal(t, layoutJSON(t, fresh), layoutJSON(t, again), "%s", dir)
	}
}
