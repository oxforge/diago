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

// merged groups the edges of pg by the point their targets meet at, where
// two or more meet at one point of one node: a merged port (S8, Merged
// ends).
func merged(pg *model.PositionedGraph) [][]string {
	at := map[string][]string{}
	var keys []string
	for _, e := range pg.Edges {
		p := e.Points[len(e.Points)-1]
		k := fmt.Sprintf("%s %.3f %.3f", e.To, p.X, p.Y)
		if _, ok := at[k]; !ok {
			keys = append(keys, k)
		}
		at[k] = append(at[k], e.ID)
	}
	var out [][]string
	for _, k := range keys {
		if len(at[k]) > 1 {
			out = append(out, at[k])
		}
	}
	return out
}

// TestLayout_NoWireEndOnATextFacesCorner pins S8's room for a text face's
// ports (C8.6) in every direction: no wire end lands on a corner cell of
// its node's box, where the wire would meet the box at its corner, and the
// layout meets the whole contract in the text profile. The examples hold
// both causes a corner end had: a port that gives way, or snaps, onto the
// corner cell of its face (a-small-node-many-edges-reach.json, a node five
// edges reach, and six-sources-into-one-node.json), its node then growing
// by a cell there (two under DOWN and UP), in place or before placement;
// and a reversed edge's side column aimed over the center of a node of an
// even number of rows, a cell line, where the port that meets it drew in
// the node's corner row (a-back-edge-into-an-even-face.json under RIGHT
// and LEFT), the column now on a cell's middle. No node of these is
// crowded: none of their faces reaches its cap.
func TestLayout_NoWireEndOnATextFacesCorner(t *testing.T) {
	for _, file := range []string{"a-small-node-many-edges-reach.json", "a-back-edge-into-an-even-face.json", "six-sources-into-one-node.json"} {
		for _, dir := range textDirs {
			t.Run(file+"/"+dir.String(), func(t *testing.T) {
				g, pg := example(t, file, dir, nil)
				for _, v := range textCheck(g, pg, dir) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				exempt := map[string]bool{}
				for _, m := range merged(pg) {
					for _, id := range m {
						exempt[id+" target on "+edge(t, pg, id).To] = true
					}
				}
				ends := slices.DeleteFunc(cornerEnds(pg), func(e string) bool { return exempt[e] })
				assert.Empty(t, ends, "ends on a corner cell")
				for _, n := range pg.Nodes {
					assert.False(t, n.Crowded, "%s", n.ID)
				}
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
}

// TestLayout_ACrowdedTextFaceMergesItsEnds pins S8's merged ends in every
// direction: where the widening for its ports takes a text box past its
// cap (S1: twice its label-driven size), the longest run of adjacent ends
// on its in-face of edges that enter it there, alike in style, color and
// arrowhead, merges into one port, as many as the face lacks cells inside
// its corners, and the box keeps its cap. Under RIGHT and LEFT Hub, three
// rows by its label, takes six ends on its in-face, four cells at its cap
// of six rows: three of them merge (six-sources-into-one-node.json), each
// edge keeping its own route up to the shared run; and the node five edges
// reach in a-small-node-many-edges-reach.json merges two. Under DOWN and
// UP the faces lie below their caps and no end merges. The controls: the
// same Hub with every other wire dashed, or red, merges none and grows
// past its cap, two rows more than its ends, where the port that gives
// way onto its corner cell, as it did before Hub could grow for it, keeps
// its corner end, legal (Crowded, C8.6); and a node whose ends cannot
// merge (a-node-at-its-cap.json, n1's out-face, its wires leaving it)
// keeps the end its cap leaves on a corner cell under RIGHT and LEFT,
// legal too, and none under DOWN and UP.
func TestLayout_ACrowdedTextFaceMergesItsEnds(t *testing.T) {
	rows := func(pg *model.PositionedGraph, id string, dir model.Direction) float64 {
		for _, n := range pg.Nodes {
			if n.ID == id {
				if dir == model.Right || dir == model.Left {
					return n.Height / model.TextCellH
				}
				return n.Width / model.TextCellW
			}
		}
		require.Failf(t, "no node", "%s", id)
		return 0
	}
	for _, dir := range textDirs {
		sideways := dir == model.Right || dir == model.Left
		t.Run("hub/"+dir.String(), func(t *testing.T) {
			g, pg := example(t, "six-sources-into-one-node.json", dir, nil)
			assert.Empty(t, textCheck(g, pg, dir))
			if !sideways {
				assert.Empty(t, merged(pg), "below its cap")
				return
			}
			assert.Equal(t, [][]string{{"a->hub#0", "b->hub#0", "c->hub#0"}}, merged(pg))
			assert.Equal(t, 6.0, rows(pg, "hub", dir), "Hub keeps its cap")
			a, b := edge(t, pg, "a->hub#0").Points, edge(t, pg, "b->hub#0").Points
			assert.NotEqual(t, a[0], b[0], "each keeps its own route up to the shared run")
		})
		t.Run("a node five edges reach/"+dir.String(), func(t *testing.T) {
			g, pg := example(t, "a-small-node-many-edges-reach.json", dir, nil)
			assert.Empty(t, textCheck(g, pg, dir))
			if !sideways {
				assert.Empty(t, merged(pg))
				return
			}
			assert.Equal(t, [][]string{{"n6->n0#0", "n2->n0#0"}}, merged(pg))
		})
		for _, c := range []struct {
			name string
			edit func(*model.Graph)
		}{
			{"every other wire dashed", func(g *model.Graph) {
				for i := range g.Edges {
					if i%2 == 1 {
						g.Edges[i].Style = model.EdgeDashed
					}
				}
			}},
			{"every other wire red", func(g *model.Graph) {
				for i := range g.Edges {
					if i%2 == 1 {
						g.Edges[i].Color = "red"
					}
				}
			}},
		} {
			t.Run("hub, "+c.name+"/"+dir.String(), func(t *testing.T) {
				g, pg := example(t, "six-sources-into-one-node.json", dir, c.edit)
				assert.Empty(t, textCheck(g, pg, dir), "a crowded node's corner end is legal")
				assert.Empty(t, merged(pg), "wires that differ never merge")
				if !sideways {
					assert.Empty(t, cornerEnds(pg))
					return
				}
				assert.Equal(t, 8.0, rows(pg, "hub", dir), "Hub grows past its cap, two rows more than its six ends")
				// past its cap Hub cannot grow by a corner's room: the end a
				// port that gives way takes there is legal
				assert.Equal(t, []string{"a->hub#0 target on hub"}, cornerEnds(pg))
				for _, n := range pg.Nodes {
					assert.Equal(t, n.ID == "hub", n.Crowded, "%s", n.ID)
				}
			})
		}
		t.Run("a node at its cap/"+dir.String(), func(t *testing.T) {
			g, pg := example(t, "a-node-at-its-cap.json", dir, nil)
			assert.Empty(t, textCheck(g, pg, dir), "a crowded node's corner end is legal")
			var crowded []string
			for _, n := range pg.Nodes {
				if n.Crowded {
					crowded = append(crowded, n.ID)
				}
			}
			if !sideways {
				assert.Empty(t, crowded)
				assert.Empty(t, cornerEnds(pg))
				return
			}
			assert.Equal(t, []string{"n1"}, crowded)
			assert.Equal(t, []string{"n1->n3#0 source on n1"}, cornerEnds(pg))
			assert.Equal(t, 6.0, rows(pg, "n1", dir), "n1 at its cap")
			assert.Empty(t, merged(pg))
		})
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
