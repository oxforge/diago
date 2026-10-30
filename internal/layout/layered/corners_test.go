package layered

import (
	"context"
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

var textDirs = []model.Direction{model.Down, model.Up, model.Right, model.Left}

// example reads the flow spec testdata/file and lays it out in direction
// dir, in the text profile.
func example(t *testing.T, file string, dir model.Direction, edit func(*model.Graph)) (model.Graph, *model.PositionedGraph) {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + file)
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	g.Direction = dir
	if edit != nil {
		edit(g)
	}
	pg, err := Layout(context.Background(), *g, TextConfig(dir), nil)
	require.NoError(t, err)
	return *g, pg
}

// textCheck checks pg against the whole output contract in the text
// profile.
func textCheck(g model.Graph, pg *model.PositionedGraph, dir model.Direction) []contract.Violation {
	return contract.Check(pg, contract.Options{Limits: contract.TextLimits(dir), Direction: dir, EdgeIDs: ids(g), Text: true})
}

// cornerEnds lists the wire ends of pg on a corner cell of their node's box
// (C8.6), merged ones and those on crowded nodes included: an end whose
// terminal segment is vertical on the box's first or last column, one
// whose terminal segment is horizontal on its first or last row, a point
// on a cell boundary in the cell right of it or below it.
func cornerEnds(pg *model.PositionedGraph) []string {
	cell := func(v, size float64) float64 { return math.Floor(v/size + 1e-9) }
	nodes := map[string]model.PositionedNode{}
	for _, n := range pg.Nodes {
		nodes[n.ID] = n
	}
	var out []string
	for _, e := range pg.Edges {
		last := len(e.Points) - 1
		for _, end := range []struct {
			name, node string
			at, next   model.Point
		}{{"source", e.From, e.Points[0], e.Points[1]}, {"target", e.To, e.Points[last], e.Points[last-1]}} {
			n := nodes[end.node]
			at, lo, hi := cell(end.at.Y, model.TextCellH), cell(n.Y-n.Height/2, model.TextCellH), cell(n.Y+n.Height/2, model.TextCellH)-1
			if end.at.Y != end.next.Y {
				at, lo, hi = cell(end.at.X, model.TextCellW), cell(n.X-n.Width/2, model.TextCellW), cell(n.X+n.Width/2, model.TextCellW)-1
			}
			if at <= lo || at >= hi {
				out = append(out, fmt.Sprintf("%s %s on %s", e.ID, end.name, end.node))
			}
		}
	}
	return out
}

// TestLayout_NoWireEndOnATextFacesCorner pins S8's room for a text face's
// ports (C8.6) in every direction: no wire end lands on a corner cell of
// its node's box, where the wire would meet the box at its corner, and the
// layout meets the whole contract in the text profile. The examples hold
// both causes a corner end had: a port that gives way, or snaps, onto the
// corner cell of its face, its node then growing by a cell there (two
// under DOWN and UP), in place or before placement
// (a-small-node-many-edges-reach.json, a node five edges reach,
// six-sources-into-one-node.json, Hub's six in-ends, and
// a-node-whose-out-face-fills.json, n1's out-face full under RIGHT and
// LEFT, a three-row box grown past twice its height, and
// a-node-grown-at-both-corners.json, n3 under RIGHT and LEFT, whose row
// keeps it from growing in place at either corner, growing before
// placement at its low corner, then, placed again, at its high one, once
// at each); and a reversed
// edge's side column aimed over the center of a node of an even number of
// rows, a cell line, where the port that meets it drew in the node's
// corner row (a-back-edge-into-an-even-face.json under RIGHT and LEFT),
// the column now on a cell's middle.
func TestLayout_NoWireEndOnATextFacesCorner(t *testing.T) {
	for _, file := range []string{
		"a-small-node-many-edges-reach.json", "a-back-edge-into-an-even-face.json",
		"six-sources-into-one-node.json", "a-node-whose-out-face-fills.json",
		"a-node-grown-at-both-corners.json",
	} {
		for _, dir := range textDirs {
			t.Run(file+"/"+dir.String(), func(t *testing.T) {
				g, pg := example(t, file, dir, nil)
				for _, v := range textCheck(g, pg, dir) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				assert.Empty(t, cornerEnds(pg), "ends on a corner cell")
			})
		}
	}
	// the column of the back edge n2 -> n3 into n3, four rows tall, runs
	// on a cell's middle under RIGHT and LEFT, not on the line through
	// n3's center
	for _, dir := range []model.Direction{model.Right, model.Left} {
		_, pg := example(t, "a-back-edge-into-an-even-face.json", dir, nil)
		e := edge(t, pg, "n2->n3#0")
		y := last(e.Points).Y / model.TextCellH
		assert.Equal(t, 0.5, y-math.Floor(y), "%s: n2 -> n3 meets n3 on a cell's middle: %v", dir, e.Points)
	}
	// n3 grows before placement at each corner once: a row at its low
	// corner, then one at its high corner, from seven rows to nine, under
	// RIGHT and LEFT
	for _, dir := range []model.Direction{model.Right, model.Left} {
		raw, err := os.ReadFile("testdata/a-node-grown-at-both-corners.json")
		require.NoError(t, err)
		spec, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		spec.Direction = dir
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, *spec, TextConfig(dir), nil)
		require.NoError(t, err)
		var grown [][2]any
		for _, entry := range layoutdbgtest.Records(t, buf) {
			if entry["decision"] == "face_roomed" && entry["node"] == "n3" {
				grown = append(grown, [2]any{entry["low"], entry["high"]})
			}
		}
		assert.Equal(t, [][2]any{{1.0, 0.0}, {1.0, 1.0}}, grown, "%s: n3 grows before placement low, then high", dir)
		assert.Equal(t, 9.0, positioned(t, pg, "n3").Height/model.TextCellH, "%s: n3's rows", dir)
	}
	// a face that its ends fill grows past twice its label's size: n1, a
	// one-line box of three rows, takes four ends on its out-face under
	// RIGHT and LEFT
	for _, dir := range []model.Direction{model.Right, model.Left} {
		_, pg := example(t, "a-node-whose-out-face-fills.json", dir, nil)
		for _, n := range pg.Nodes {
			if n.ID == "n1" {
				assert.Greater(t, n.Height/model.TextCellH, 6.0, "%s: n1 grows past six rows", dir)
			}
		}
	}
}

// TestLayout_ABackEdgesEndsTakeASideBothMayTake pins S8's side for a
// one-hop back edge's ends (Side attachments) in the text profile, every
// direction (a-back-edge-into-a-node-with-a-loop.json): Retry?, four rows
// under RIGHT and LEFT, sends again back to Run job, which lies beside it
// on its row's axis, and holds its own self-loop on its right face. The
// first end to attach, Run job's, takes the side both ends may take, the
// left, where the right is Retry?'s loop's: both ends attach there and
// the wire runs out, along and back in, two bends, its column on a cell's
// middle (C8.6).
func TestLayout_ABackEdgesEndsTakeASideBothMayTake(t *testing.T) {
	for _, dir := range textDirs {
		t.Run(dir.String(), func(t *testing.T) {
			g, pg := example(t, "a-back-edge-into-a-node-with-a-loop.json", dir, nil)
			assert.Empty(t, textCheck(g, pg, dir))
			e := edge(t, pg, "retry->run#0")
			assert.Len(t, e.Points, 4, "out, along and back in: %v", e.Points)
			// both terminal segments run across the flow, to one side
			p := e.Points
			out := model.Point{X: p[1].X - p[0].X, Y: p[1].Y - p[0].Y}
			in := model.Point{X: p[2].X - p[3].X, Y: p[2].Y - p[3].Y}
			if dir == model.Down || dir == model.Up {
				assert.Zero(t, out.Y, "%v", p)
				assert.Equal(t, math.Signbit(out.X), math.Signbit(in.X), "one side: %v", p)
			} else {
				assert.Zero(t, out.X, "%v", p)
				assert.Equal(t, math.Signbit(out.Y), math.Signbit(in.Y), "one side: %v", p)
			}
		})
	}
}
