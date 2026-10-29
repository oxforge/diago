package place

import (
	"context"
	"slices"
	"testing"

	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layout/layered/ports"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// faceFixture is the level of specs, widths overriding node widths by id,
// with its one back edge's chain and the Options of a second pass whose
// replay attaches that edge's head (the chain's upper end) at a side and
// keeps its tail on its node's face.
func faceFixture(t *testing.T, widths map[string]float64, specs ...string) (*lgraph.Graph, Options, []int) {
	t.Helper()
	g := ordered(t, context.Background(), level(t, widths, specs...))
	back := slices.Index(g.Reversed, true)
	require.GreaterOrEqual(t, back, 0, "the fixture reverses an edge")
	o := screen
	o.InLaneGap = 8
	o.Side = make([][2]ports.Vertex, len(g.Level.Edges))
	o.Side[back][ports.Head] = ports.Right
	return g, o, g.Chains[back]
}

// faceLinked returns the face_linked records among recs.
func faceLinked(t *testing.T, recs []map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, r := range recs {
		if r["decision"] == "face_linked" {
			out = append(out, r)
		}
	}
	return out
}

// TestPlace_AFaceLinkMovesTheBackEdgesDummiesOntoItsPort pins S7's face
// links: c->a runs back from c's in-face, which the replay keeps, to a's
// side, and its dummy lies over c's port, x(c) plus the port's offset on
// the in-face, which c, 400 px wide, shares with b->c: far enough out for
// the dummy to keep its separation from b, above c's center. Moved off the
// port by hand, the dummy moves back onto it, logged as moved, and nothing
// else moves. With b too close to the port for the dummy's minimum
// separation, it stays, and the record names b. With both of the back
// edge's ends attached at a side, or both on a face, there is no face
// link, nor in the first pass.
func TestPlace_AFaceLinkMovesTheBackEdgesDummiesOntoItsPort(t *testing.T) {
	g, o, chain := faceFixture(t, map[string]float64{"c": 400}, "a->b", "b->c", "c->a")
	require.Len(t, chain, 3, "a back edge with one dummy")
	c, d := chain[2], chain[1]
	e := slices.Index(g.Reversed, true)
	p := newPlacer(g, o)
	port := p.offset(c, e, ports.Tail)
	require.NotZero(t, port, "c's port lies off its center")

	x := Place(context.Background(), g, o)
	assert.InDelta(t, x[c]+port, x[d], 1e-9, "the dummy lies over c's port")

	// the dummy's neighbor in its layer, and the side away from it
	layer := g.Layers[g.Vertices[d].Layer]
	i := slices.Index(layer, d)
	require.Len(t, layer, 2, "the dummy shares its layer with b")
	b, away := layer[1-i], 1.0
	if i == 0 {
		away = -1
	}

	t.Run("moves back", func(t *testing.T) {
		off := slices.Clone(x)
		off[d] += away * 30
		ctx, buf := layoutdbgtest.Capture()
		p.faceLinks(ctx, off)
		for v := range x {
			assert.InDelta(t, x[v], off[v], 1e-9, "vertex %s", g.Vertices[v].ID)
		}
		recs := faceLinked(t, layoutdbgtest.Records(t, buf))
		require.Len(t, recs, 1)
		assert.Equal(t, true, recs[0]["moved"])
		assert.Equal(t, "tail", recs[0]["end"])
		assert.InDelta(t, -away*30, recs[0]["shift"], 1e-9)
	})
	t.Run("a neighbor holds it", func(t *testing.T) {
		held := slices.Clone(x)
		held[d] += away * 30
		if i == 0 {
			held[b] = x[d] + p.sep(d, b) - 10
		} else {
			held[b] = x[d] - p.sep(b, d) + 10
		}
		want := slices.Clone(held)
		ctx, buf := layoutdbgtest.Capture()
		p.faceLinks(ctx, held)
		assert.Equal(t, want, held, "nothing moves")
		recs := faceLinked(t, layoutdbgtest.Records(t, buf))
		require.Len(t, recs, 1)
		assert.Equal(t, false, recs[0]["moved"])
		assert.Equal(t, g.Vertices[b].ID, recs[0]["blocking"])
	})
	t.Run("no face link", func(t *testing.T) {
		for name, side := range map[string][][2]ports.Vertex{
			"both ends at a side": func() [][2]ports.Vertex {
				s := slices.Clone(o.Side)
				s[e] = [2]ports.Vertex{ports.Right, ports.Left}
				return s
			}(),
			"both ends on a face": make([][2]ports.Vertex, len(o.Side)),
			"the first pass":      nil,
		} {
			oo := o
			oo.Side = side
			off := slices.Clone(x)
			off[d] += away * 30
			want := slices.Clone(off)
			ctx, buf := layoutdbgtest.Capture()
			newPlacer(g, oo).faceLinks(ctx, off)
			assert.Equal(t, want, off, "%s: nothing moves", name)
			assert.Empty(t, faceLinked(t, layoutdbgtest.Records(t, buf)), name)
		}
	})
}

// TestPlace_AFaceLinkMovesOnlyDummiesOnOneX pins the face link's run: a
// back edge's dummies move only together, all on one x. Two dummies on
// different x stay where they are, logged as not aligned.
func TestPlace_AFaceLinkMovesOnlyDummiesOnOneX(t *testing.T) {
	g, o, chain := faceFixture(t, map[string]float64{"d": 400}, "a->b", "b->c", "c->d", "d->a")
	require.Len(t, chain, 4, "a back edge with two dummies")
	p := newPlacer(g, o)
	x := Place(context.Background(), g, o)
	end, d1, d2 := chain[3], chain[1], chain[2]
	e := slices.Index(g.Reversed, true)
	assert.InDelta(t, x[end]+p.offset(end, e, ports.Tail), x[d2], 1e-9, "the dummies lie over d's port")
	assert.InDelta(t, x[d1], x[d2], 1e-9, "on one x")

	bent := slices.Clone(x)
	bent[d1] += 200 // far out, past every neighbor of its layer
	bent[d2] += 230
	want := slices.Clone(bent)
	ctx, buf := layoutdbgtest.Capture()
	p.faceLinks(ctx, bent)
	assert.Equal(t, want, bent, "nothing moves")
	recs := faceLinked(t, layoutdbgtest.Records(t, buf))
	require.Len(t, recs, 1)
	assert.Equal(t, false, recs[0]["aligned"])
	assert.Equal(t, false, recs[0]["moved"])
	assert.Equal(t, "", recs[0]["blocking"])
}

// TestPlace_AFaceLinkMovesARunOfDummiesAsOne pins S7's face links on a
// back edge with two dummies, d->a, whose run lies over d's port, beside b
// in its first layer and c in its second. Moved off the port together by
// hand, on one x, they move back as one, logged as moved. With c too close
// to the second dummy for its minimum separation, while b leaves the first
// room, neither moves, and the record names c.
func TestPlace_AFaceLinkMovesARunOfDummiesAsOne(t *testing.T) {
	g, o, chain := faceFixture(t, map[string]float64{"d": 400}, "a->b", "b->c", "c->d", "d->a")
	require.Len(t, chain, 4, "a back edge with two dummies")
	p := newPlacer(g, o)
	x := Place(context.Background(), g, o)
	d1, d2 := chain[1], chain[2]
	require.InDelta(t, x[d1], x[d2], 1e-9, "the dummies lie on one x")

	// each dummy's neighbor in its layer, and the side away from it
	neighbor := func(d int) (int, float64) {
		layer := g.Layers[g.Vertices[d].Layer]
		require.Len(t, layer, 2, "dummy %s shares its layer with one node", g.Vertices[d].ID)
		i := slices.Index(layer, d)
		if i == 0 {
			return layer[1], -1
		}
		return layer[0], 1
	}
	b, away := neighbor(d1)
	c, away2 := neighbor(d2)
	require.Equal(t, "b", g.Vertices[b].ID)
	require.Equal(t, "c", g.Vertices[c].ID)
	require.Equal(t, away, away2, "b and c lie on one side of the run")

	t.Run("moves back", func(t *testing.T) {
		off := slices.Clone(x)
		off[d1] += away * 30
		off[d2] += away * 30
		ctx, buf := layoutdbgtest.Capture()
		p.faceLinks(ctx, off)
		for v := range x {
			assert.InDelta(t, x[v], off[v], 1e-9, "vertex %s", g.Vertices[v].ID)
		}
		recs := faceLinked(t, layoutdbgtest.Records(t, buf))
		require.Len(t, recs, 1)
		assert.Equal(t, true, recs[0]["aligned"])
		assert.Equal(t, true, recs[0]["moved"])
		assert.InDelta(t, -away*30, recs[0]["shift"], 1e-9)
	})
	t.Run("held in its second layer", func(t *testing.T) {
		held := slices.Clone(x)
		held[d1] += away * 30
		held[d2] += away * 30
		if away < 0 { // c right of the run
			held[c] = x[d2] + p.sep(d2, c) - 10
		} else {
			held[c] = x[d2] - p.sep(c, d2) + 10
		}
		require.Equal(t, -1, p.holds(held, chain[1:2], layerIndex(g), -away*30), "b leaves the first dummy its room")
		want := slices.Clone(held)
		ctx, buf := layoutdbgtest.Capture()
		p.faceLinks(ctx, held)
		assert.Equal(t, want, held, "nothing moves")
		recs := faceLinked(t, layoutdbgtest.Records(t, buf))
		require.Len(t, recs, 1)
		assert.Equal(t, true, recs[0]["aligned"])
		assert.Equal(t, false, recs[0]["moved"])
		assert.Equal(t, "c", recs[0]["blocking"])
	})
}

// layerIndex is each vertex's place in its layer.
func layerIndex(g *lgraph.Graph) []int {
	out := make([]int, len(g.Vertices))
	for _, layer := range g.Layers {
		for i, v := range layer {
			out[v] = i
		}
	}
	return out
}

// TestPlace_ATextFaceLinkMovesNothingUnderOneCell pins S7's face links in
// the text profile: the router runs a wire whose stops spread no wider
// than Span, one cell there, straight (S8, Stops), so c->a's dummy, put
// half a cell off c's port, stays there, and no record is logged; put a
// cell and a half off, it moves onto the port, logged as moved. The
// control: on screen, half a px off, the dummy moves onto the port.
func TestPlace_ATextFaceLinkMovesNothingUnderOneCell(t *testing.T) {
	g, o, chain := faceFixture(t, map[string]float64{"c": 400}, "a->b", "b->c", "c->a")
	c, d := chain[2], chain[1]
	e := slices.Index(g.Reversed, true)
	layer := g.Layers[g.Vertices[d].Layer]
	away := 1.0 // away from b, the dummy's neighbor in its layer
	if slices.Index(layer, d) == 0 {
		away = -1
	}
	text := o
	text.Text, text.Gap, text.Span, text.Reach, text.Clearance, text.InLaneGap = true, 5, 1, 3, 2, 2
	for _, tc := range []struct {
		name  string
		o     Options
		by    float64
		moved bool
	}{
		{"text, half a cell", text, 0.5, false},
		{"text, a cell and a half", text, 1.5, true},
		{"screen, half a px", o, 0.5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPlacer(g, tc.o)
			x := Place(context.Background(), g, tc.o)
			port := x[c] + p.offset(c, e, ports.Tail)
			off := slices.Clone(x)
			off[d] = port + away*tc.by
			ctx, buf := layoutdbgtest.Capture()
			p.faceLinks(ctx, off)
			recs := faceLinked(t, layoutdbgtest.Records(t, buf))
			if !tc.moved {
				assert.InDelta(t, port+away*tc.by, off[d], 1e-9, "the dummy stays")
				assert.Empty(t, recs, "no record")
				return
			}
			assert.InDelta(t, port, off[d], 1e-9, "the dummy moves onto its port")
			require.Len(t, recs, 1)
			assert.Equal(t, true, recs[0]["moved"])
		})
	}
}
