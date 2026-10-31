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

// fanOutPath is a labelled fan on both faces of a bundle: four labelled
// edges from a to b and two labelled ones back, so a's out-face and b's
// in-face each hold six chain ends, every one labelled; the two back
// edges attach at the sides.
const fanOutPath = "testdata/a-labelled-fan-out.json"

// labelCells is a label's display width and its rows.
func labelCells(label string) (wide, rows int) {
	lines := strings.Split(label, "\n")
	for _, line := range lines {
		wide = max(wide, cells.Width(line))
	}
	return wide, len(lines)
}

// fanPitchPx is the pitch, in px, that the gap right of a labelled port of
// a text fan keeps under dir for label (S8, Shape ports): under DOWN and
// UP its display width and three columns, the wire's own and a blank on
// each side of the label; under RIGHT and LEFT its rows and two, the
// wire's row and a blank before the next wire.
func fanPitchPx(dir model.Direction, label string) float64 {
	wide, rows := labelCells(label)
	if dir == model.Right || dir == model.Left {
		return float64(rows+2) * cellH
	}
	return float64(wide+3) * cellW
}

// TestLayout_ATextFanOutsLabelsGetRoom pins S8 (Shape ports) for a
// labelled fan in the text profile, in every direction, on
// testdata/a-labelled-fan-out.json: the gap right of each labelled port of
// a's out-face and of b's in-face grows to its own label's pitch
// (fanPitchPx), exactly, the spread of the face's ends being narrower, and
// no more: the least room. The ends the router attaches at a side, the
// two back edges', hold no slot, so the gaps are the four wires' alone
// (fan_gaps_widened on the second pass). The bundle's two faces spread
// alike, so its four wires run straight; a, a node as narrow as its
// one-letter label, grows by the gaps; and the channel between a and b
// holds the widest label along the flow with a blank at each end. So every
// label resolves (S10), each between the two nodes beside its own wire, no
// other wire nearer it, and the text renderer draws every one: none is
// dropped (text-label-dropped). A label of two lines takes room for its
// whole block. The control: the same graph unlabelled keeps the spread of
// its ends, and nothing grows for gaps.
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
				wide, rows := 0, 0
				for i := range g.Edges {
					if l, ok := c.relabel[g.Edges[i].ID]; ok {
						g.Edges[i].Label = l
					}
					w, r := labelCells(g.Edges[i].Label)
					wide, rows = max(wide, w), max(rows, r)
				}
				ctx, buf := layoutdbgtest.Capture()
				pg, err := Layout(ctx, g, TextConfig(dir), nil)
				require.NoError(t, err)
				checkText(t, g, pg)

				for _, out := range []bool{true, false} {
					face := fanPorts(pg, dir, out)
					require.Len(t, face, 4)
					for k := 0; k+1 < len(face); k++ {
						assert.InDelta(t, fanPitchPx(dir, face[k].label), face[k+1].at-face[k].at, 1e-6,
							"out=%v: the gap right of %q is its pitch", out, face[k].label)
					}
				}
				for _, e := range pg.Edges {
					if e.From == "a" {
						assert.Len(t, e.Points, 2, "%s: the bundle's faces spread alike, its wire straight", e.ID)
					}
				}
				var last map[string]any
				for _, rec := range layoutdbgtest.Records(t, buf) {
					if rec["decision"] == "fan_gaps_widened" && rec["node"] == "a" {
						last = rec
					}
				}
				require.NotNil(t, last, "a grows for its gaps")
				assert.Equal(t, true, last["replay"], "kept afresh once the back edges attach at the sides")
				assert.Equal(t, []any{"one", "two", "three"}, last["edges"], "the gaps right of the labelled ports with a port right of them")
				a, b := positioned(t, pg, "a"), positioned(t, pg, "b")
				_, aw := flowAxis(model.Point{X: a.Width, Y: a.Height}, dir)
				assert.InDelta(t, last["to"].(float64)*cellOf(dir), aw, 1e-6, "a, narrow as its label, grows by its gaps")

				lo, hi := channel(a, b, dir)
				along := float64(rows+2) * cellH
				if dir == model.Right || dir == model.Left {
					along = float64(wide+2) * cellW
				}
				assert.GreaterOrEqual(t, hi-lo, along-1e-6, "the channel holds the widest label and a blank at each end")
				for i, e := range pg.Edges {
					require.NotNil(t, e.LabelPos, e.ID)
					assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
					box := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
					assert.LessOrEqual(t, nearerOther(pg, i, box), 1e-6, "%s: another wire lies nearer", e.ID)
					if e.From != "a" {
						continue // five and six run round the side
					}
					span := [2]float64{box[1], box[3]}
					if dir == model.Right || dir == model.Left {
						span = [2]float64{box[0], box[2]}
					}
					assert.GreaterOrEqual(t, span[0], lo-1e-6, "%s: between a and b", e.ID)
					assert.LessOrEqual(t, span[1], hi+1e-6, "%s: between a and b", e.ID)
				}
				res, err := textrender.Render(pg)
				require.NoError(t, err)
				assert.Empty(t, res.DroppedLabels, "no label dropped")

				// the control: unlabelled, nothing grows for gaps
				ctx, buf = layoutdbgtest.Capture()
				plain, err := Layout(ctx, unlabelled(g), TextConfig(dir), nil)
				require.NoError(t, err)
				checkText(t, g, plain)
				for _, rec := range layoutdbgtest.Records(t, buf) {
					assert.NotEqual(t, "fan_gaps_widened", rec["decision"], "%v", rec["node"])
				}
				pa := positioned(t, plain, "a")
				_, paw := flowAxis(model.Point{X: pa.Width, Y: pa.Height}, dir)
				assert.Less(t, paw, aw, "unlabelled, a keeps the width of its ends")
			})
		}
	}
}

// TestLayout_ABundlesTwoFacesSpreadAlike pins S8 (Shape ports): a's
// three edges to b, a bundle whose first edge carries a label, share a's
// out-face with an edge to c, and b is wider than a, so the two faces
// spread their ends apart unlike: the bundle's gaps grow alike on both
// faces, each to the wider, so in every direction its wires keep one
// spacing at both ends, the labelled one's gap at least its pitch, and no
// label falls back or is dropped. Without it, under DOWN and UP, a's gaps
// are its spread's and b's the label's pitch and its own spread's.
func TestLayout_ABundlesTwoFacesSpreadAlike(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, map[string]string{"b": "B node wide label"}, "a->b", "a->b", "a->b", "a->c")
			g.Direction = dir
			g.Edges[0].Label = "x"
			pg, err := Layout(context.Background(), g, TextConfig(dir), nil)
			require.NoError(t, err)
			checkText(t, g, pg)
			var out, in []fanPort
			for _, e := range pg.Edges[:3] {
				_, at := flowAxis(e.Points[0], dir)
				_, to := flowAxis(e.Points[len(e.Points)-1], dir)
				out, in = append(out, fanPort{at, e.Label}), append(in, fanPort{to, e.Label})
			}
			for _, face := range [][]fanPort{out, in} {
				slices.SortFunc(face, func(x, y fanPort) int { return int(math.Copysign(1, x.at-y.at)) })
			}
			require.Equal(t, "x", out[0].label, "the labelled edge leads the bundle")
			for k := range 2 {
				assert.InDelta(t, out[k+1].at-out[k].at, in[k+1].at-in[k].at, 1e-6, "gap %d alike on both faces: %v %v", k, out, in)
			}
			assert.GreaterOrEqual(t, out[1].at-out[0].at, fanPitchPx(dir, "x")-1e-6, "the labelled gap holds its pitch")
			for _, e := range pg.Edges {
				assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
			}
			res, err := textrender.Render(pg)
			require.NoError(t, err)
			assert.Empty(t, res.DroppedLabels)
		})
	}
}

// TestLayout_ALongEdgesLabelKeepsNoGap pins S8 (Shape ports): only a
// one-hop edge's label keeps a gap beside its port. Two labelled edges
// from a to b skip m's layer, so their labels lie beside their runs
// between the layers they skip, and a's face, which they share with a's
// edge to m, keeps its spread: nothing grows for gaps.
func TestLayout_ALongEdgesLabelKeepsNoGap(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Right} {
		g := graph(t, nil, "a->m", "m->b", "a->b", "a->b")
		g.Direction = dir
		g.Edges[2].Label, g.Edges[3].Label = "skips", "skips too"
		ctx, buf := layoutdbgtest.Capture()
		_, err := Layout(ctx, g, TextConfig(dir), nil)
		require.NoError(t, err)
		for _, rec := range layoutdbgtest.Records(t, buf) {
			assert.NotEqual(t, "fan_gaps_widened", rec["decision"], "%s: %v", dir, rec["node"])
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

// fanPort is a port across the flow and its edge's label.
type fanPort struct {
	at    float64
	label string
}

// fanPorts returns, sorted across the flow, the ports of a's edges to b
// on a's face (out) or on b's (not out).
func fanPorts(pg *model.PositionedGraph, dir model.Direction, out bool) []fanPort {
	var ports []fanPort
	for _, e := range pg.Edges {
		if e.From != "a" {
			continue
		}
		p := e.Points[len(e.Points)-1]
		if out {
			p = e.Points[0]
		}
		_, across := flowAxis(p, dir)
		ports = append(ports, fanPort{across, e.Label})
	}
	slices.SortFunc(ports, func(x, y fanPort) int { return int(math.Copysign(1, x.at-y.at)) })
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
