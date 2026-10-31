package text

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/layout/layered"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// cellNode builds a node whose box covers cells [col, col+w) x [row, row+h).
func cellNode(id, label string, shape model.Shape, col, row, w, h int) model.PositionedNode {
	return model.PositionedNode{
		ID: id, Label: label, Shape: shape,
		X: float64(col*8) + float64(w*8)/2, Y: float64(row*16) + float64(h*16)/2,
		Width: float64(w * 8), Height: float64(h * 16),
	}
}

func rows(t *testing.T, r Result) []string {
	t.Helper()
	return strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
}

func mustRender(t *testing.T, pg *model.PositionedGraph) Result {
	t.Helper()
	r, err := Render(pg)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return r
}

// A vertical chain: a (rows 0-2) -> b (rows 5-7), wire in column 3.
func chainGraph() *model.PositionedGraph {
	a := cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3)
	b := cellNode("b", "B", model.ShapeRect, 0, 5, 7, 3)
	return &model.PositionedGraph{
		Nodes: []model.PositionedNode{a, b},
		Edges: []model.PositionedEdge{{
			From: "a", To: "b", Direction: model.EdgeForward, Style: model.EdgeSolid,
			Points: []model.Point{{X: 28, Y: 48}, {X: 28, Y: 80}},
		}},
		Width: 56, Height: 128,
	}
}

func TestRender_ChainStaysInOneColumn(t *testing.T) {
	r := mustRender(t, chainGraph())
	lines := rows(t, r)
	// rows 3 and 4 are the gap: wire then arrowhead, both in column 3
	if []rune(lines[3])[3] != '│' {
		t.Fatalf("row 3 col 3 = %q, want │\n%s", []rune(lines[3])[3], r.Art)
	}
	if []rune(lines[4])[3] != '▼' {
		t.Fatalf("row 4 col 3 = %q, want ▼\n%s", []rune(lines[4])[3], r.Art)
	}
	if !strings.HasPrefix(lines[5], "┌─────┐") {
		t.Fatalf("target top border damaged: %q", lines[5])
	}
}

func TestRender_SiblingsShareTopRow(t *testing.T) {
	a := cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3)
	b := cellNode("b", "B", model.ShapeRect, 9, 0, 7, 3)
	r := mustRender(t, &model.PositionedGraph{Nodes: []model.PositionedNode{a, b}, Width: 128, Height: 48})
	lines := rows(t, r)
	if lines[0] != "┌─────┐  ┌─────┐" {
		t.Fatalf("top row = %q", lines[0])
	}
}

func TestRender_NoTrailingWhitespaceNoUndefinedGlyph(t *testing.T) {
	r := mustRender(t, chainGraph())
	for i, l := range rows(t, r) {
		if strings.HasSuffix(l, " ") {
			t.Fatalf("row %d has trailing whitespace: %q", i, l)
		}
		if strings.ContainsRune(l, 0) || strings.ContainsRune(l, '�') {
			t.Fatalf("row %d has an undefined glyph: %q", i, l)
		}
	}
}

func TestRender_CrossingRendersVerticalThrough(t *testing.T) {
	// horizontal wire on row 2 from col 0..8, vertical wire in col 4 rows 0..4, crossing at (4,2)
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("l", "L", model.ShapeRect, 0, 6, 7, 3), cellNode("r", "R", model.ShapeRect, 10, 6, 7, 3),
			cellNode("t", "T", model.ShapeRect, 1, 8, 7, 3),
		},
		Edges: []model.PositionedEdge{
			{From: "l", To: "r", Direction: model.EdgeForward, Points: []model.Point{{X: 4, Y: 40}, {X: 68, Y: 40}},
				Crossings: []model.Crossing{{SegmentIndex: 0, T: 0.5}}},
			{From: "t", To: "t", Direction: model.EdgeForward, Points: []model.Point{{X: 36, Y: 8}, {X: 36, Y: 72}}},
		},
		Width: 160, Height: 200,
	}
	r := mustRender(t, pg)
	lines := rows(t, r)
	if []rune(lines[2])[4] != '│' {
		t.Fatalf("crossing cell = %q, want │ (vertical wins)\n%s", []rune(lines[2])[4], r.Art)
	}
	if strings.ContainsRune(lines[2], '┼') {
		t.Fatalf("crossing must not render ┼:\n%s", r.Art)
	}
}

func TestRender_DiamondDecoratesMiddleLineOnly(t *testing.T) {
	d := cellNode("d", "Check\nAgain", model.ShapeDiamond, 0, 0, 15, 4)
	d.Lines = []string{"Check", "Again"}
	r := mustRender(t, &model.PositionedGraph{Nodes: []model.PositionedNode{d}, Width: 120, Height: 64})
	art := r.Art
	if strings.Count(art, "◇") != 2 {
		t.Fatalf("want exactly one ◇ pair:\n%s", art)
	}
	lines := rows(t, r)
	if !strings.Contains(lines[1], "◇ Check ◇") || strings.Contains(lines[2], "◇") {
		t.Fatalf("decoration must be on the middle (first of two) line only:\n%s", art)
	}
}

func TestRender_SideArrivalFlushOnMiddleRow(t *testing.T) {
	// a at cols 0-6 rows 0-2, b at cols 12-18 rows 0-2; wire arrives on b's left face.
	a := cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3)
	b := cellNode("b", "B", model.ShapeRect, 12, 0, 7, 3)
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{a, b},
		Edges: []model.PositionedEdge{{From: "a", To: "b", Direction: model.EdgeForward,
			Points: []model.Point{{X: 56, Y: 24}, {X: 96, Y: 24}}}},
		Width: 160, Height: 48,
	}
	r := mustRender(t, pg)
	lines := rows(t, r)
	if []rune(lines[1])[11] != '►' {
		t.Fatalf("arrowhead should sit flush at col 11 on the middle row, got %q\n%s", []rune(lines[1])[11], r.Art)
	}
	if []rune(lines[1])[12] != '│' {
		t.Fatalf("target border must be intact at col 12:\n%s", r.Art)
	}
}

func TestRender_BothAndBackwardHeads(t *testing.T) {
	g := chainGraph()
	g.Edges[0].Direction = model.EdgeBoth
	r := mustRender(t, g)
	lines := rows(t, r)
	if []rune(lines[3])[3] != '▲' || []rune(lines[4])[3] != '▼' {
		t.Fatalf("both: want ▲ at row 3 and ▼ at row 4\n%s", r.Art)
	}
	g.Edges[0].Direction = model.EdgeBackward
	r = mustRender(t, g)
	lines = rows(t, r)
	if []rune(lines[3])[3] != '▲' || []rune(lines[4])[3] != '│' {
		t.Fatalf("backward: want ▲ at row 3 only\n%s", r.Art)
	}
}

func TestRender_AnUnresolvedLabelTakesTheLadder(t *testing.T) {
	// seeded on the wire, a label the labels stage left unresolved moves
	// along the renderer's ladder to the first empty run of cells beside it
	g := chainGraph()
	g.Height = 160
	g.Nodes[1] = cellNode("b", "B", model.ShapeRect, 0, 7, 7, 3)
	g.Edges[0].Points = []model.Point{{X: 28, Y: 48}, {X: 28, Y: 112}}
	g.Edges[0].Label = "yes"
	g.Edges[0].LabelPos = &model.Point{X: 28, Y: 80}
	g.Edges[0].LabelUnresolved = true
	r := mustRender(t, g)
	if len(r.DroppedLabels) != 0 {
		t.Fatalf("label should fit: %+v", r.DroppedLabels)
	}
	if !strings.Contains(r.Art, "│ yes") && !strings.Contains(r.Art, "│yes") {
		t.Fatalf("label not beside the wire:\n%s", r.Art)
	}
}

func TestRender_LabelThatFitsNowhereIsReported(t *testing.T) {
	g := chainGraph()
	g.Edges[0].Label = "this label is far too long for a two-row gap"
	g.Edges[0].LabelPos = &model.Point{X: 28, Y: 64}
	g.Edges[0].LabelUnresolved = true
	r := mustRender(t, g)
	if len(r.DroppedLabels) != 1 || r.DroppedLabels[0].From != "a" || r.DroppedLabels[0].To != "b" {
		t.Fatalf("want one dropped label, got %+v\n%s", r.DroppedLabels, r.Art)
	}
	if strings.Contains(r.Art, "far too long") {
		t.Fatalf("dropped label must not be drawn:\n%s", r.Art)
	}
}

// flowText lays the flow spec testdata/name out in the text profile under
// dir, with ctx's debug logger when it has one, and renders it.
func flowText(t *testing.T, ctx context.Context, name string, dir model.Direction) (*model.PositionedGraph, Result) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	g.Direction = dir
	tg, cfg := layered.ForText(ctx, *g)
	pg, err := layered.Layout(ctx, tg, cfg, nil)
	require.NoError(t, err)
	return pg, mustRender(t, pg)
}

// edgeByID is pg's edge id.
func edgeByID(t *testing.T, pg *model.PositionedGraph, id string) model.PositionedEdge {
	t.Helper()
	i := slices.IndexFunc(pg.Edges, func(e model.PositionedEdge) bool { return e.ID == id })
	require.GreaterOrEqual(t, i, 0, "edge %s", id)
	return pg.Edges[i]
}

// artCells is a block of cells of the art: columns x to x+w-1 of rows y
// to y+h-1.
type artCells struct{ x, y, w, h int }

// findOnce is the cells the art of r draws s in, a text of one line that
// must occur in it once.
func findOnce(t *testing.T, r Result, s string) artCells {
	t.Helper()
	var at []artCells
	for row, line := range strings.Split(r.Art, "\n") {
		for off := 0; ; {
			i := strings.Index(line[off:], s)
			if i < 0 {
				break
			}
			at = append(at, artCells{cells.Width(line[:off+i]), row + r.TopRow, cells.Width(s), 1})
			off += i + len(s)
		}
	}
	require.Len(t, at, 1, "%q must occur once in the art:\n%s", s, r.Art)
	return at[0]
}

// wiresRead is how a reader of the art takes the cells of a label's lines
// (S10 Text cells), measured apart from the renderer, on the cells each
// segment of a wire of the layout takes, a point on a cell boundary in the
// cell right of it or below it: by edge id, how far the lines lie from
// its wire, hypot(dc, 2·dr), dc and dr the blank columns and rows between
// them; and how many cells from its own wire they lie, the larger of the
// column and the row differences of their nearest cells (1 beside it).
type wiresRead struct {
	dist  map[string]float64
	reach int
}

// readWires reads the cells ls of a label of edge id against pg's wires.
func readWires(pg *model.PositionedGraph, id string, ls []artCells) wiresRead {
	w := wiresRead{dist: map[string]float64{}, reach: math.MaxInt}
	for _, e := range pg.Edges {
		d := math.Inf(1)
		for k := 1; k < len(e.Points); k++ {
			a, b := e.Points[k-1], e.Points[k]
			x0, y0 := px2col(min(a.X, b.X)), px2row(min(a.Y, b.Y))
			seg := artCells{x0, y0, px2col(max(a.X, b.X)) - x0 + 1, px2row(max(a.Y, b.Y)) - y0 + 1}
			for _, l := range ls {
				cols := max(l.x-(seg.x+seg.w-1), seg.x-(l.x+l.w-1), 0)
				rows := max(l.y-(seg.y+seg.h-1), seg.y-(l.y+l.h-1), 0)
				d = min(d, math.Hypot(float64(max(cols-1, 0)), 2*float64(max(rows-1, 0))))
				if e.ID == id {
					w.reach = min(w.reach, max(cols, rows))
				}
			}
		}
		w.dist[e.ID] = d
	}
	return w
}

// beside reports whether w reads as edge id's: within two cells of its
// wire, and no other edge's wire nearer.
func (w wiresRead) beside(id string) bool {
	for k, d := range w.dist {
		if k != id && d < w.dist[id] {
			return false
		}
	}
	return w.reach <= 2
}

// TestRender_AnUnresolvedLabelStaysBesideItsOwnWire: the renderer's
// ladder draws a label or a cardinality S10 left unresolved only where a
// reader takes it for its own edge's, measured on the cells it draws each
// line of the text and each run of a wire in: within two cells of its own
// wire, and no other edge's wire strictly nearer; where its ladder holds
// no such spot it drops the text and reports it (S10 Text cells).
func TestRender_AnUnresolvedLabelStaysBesideItsOwnWire(t *testing.T) {
	t.Run("a label between two loops", func(t *testing.T) {
		// testdata/three-labels-between-two-nodes.json: forward's
		// "advance" runs from a to b between the loops of back and retry,
		// both b to a, one on either side. S10 leaves it unresolved, and
		// the ladder once drew it beside back's wire, eleven cells from
		// its own. back's "restart" and retry's "refresh", which S10
		// resolved, are the controls.
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(dir.String(), func(t *testing.T) {
				pg, r := flowText(t, context.Background(), "three-labels-between-two-nodes.json", dir)
				require.True(t, edgeByID(t, pg, "forward").LabelUnresolved, "S10 leaves advance unresolved")
				for _, id := range []string{"back", "retry"} {
					e := edgeByID(t, pg, id)
					w := readWires(pg, id, []artCells{findOnce(t, r, e.Label)})
					assert.True(t, w.beside(id), "%q beside its own wire: %+v\n%s", e.Label, w, r.Art)
				}
				if slices.Contains(r.DroppedLabels, DroppedLabel{ID: "forward", From: "a", To: "b", Label: "advance"}) {
					assert.NotContains(t, r.Art, "advance", "a dropped label is not drawn")
					return
				}
				w := readWires(pg, "forward", []artCells{findOnce(t, r, "advance")})
				assert.True(t, w.beside("forward"), "advance beside its own wire, or dropped: %+v\n%s", w, r.Art)
			})
		}
	})
	t.Run("the plugin example", func(t *testing.T) {
		// testdata/architecture.v2.json, the plugin's worked example:
		// "reads old + new" (e-cmd-decode) once fell back under
		// decodeDocument, nearer the "IR graphs" wire (e-decode-diff)
		// than its own
		pg, r := flowText(t, context.Background(), "architecture.v2.json", model.Down)
		w := readWires(pg, "e-cmd-decode", []artCells{findOnce(t, r, "reads old + new")})
		assert.LessOrEqual(t, w.dist["e-cmd-decode"], w.dist["e-decode-diff"], "%+v\n%s", w, r.Art)
		assert.True(t, w.beside("e-cmd-decode"), "%+v\n%s", w, r.Art)
	})
	t.Run("a cardinality", func(t *testing.T) {
		// e's wire runs down column 6 and f's down column 16. f's label
		// "ok", resolved on columns 8..9 of row 4, takes the seed of e's
		// unresolved cardinality "1..*": the first spot of the ladder
		// with room, columns 11..14, lies beside f's wire; the next,
		// mirrored to the other side of e's wire, columns 1..4, is e's.
		pos, w := boxAt(8, 4, 4)
		okPos, okW := boxAt(8, 4, 2)
		pg := &model.PositionedGraph{
			Edges: []model.PositionedEdge{
				{ID: "e", Points: []model.Point{{X: 52, Y: 8}, {X: 52, Y: 184}},
					ToCard: &model.EndLabel{Text: "1..*", Pos: pos, Width: w, Height: cellH, Unresolved: true}},
				{ID: "f", Points: []model.Point{{X: 132, Y: 8}, {X: 132, Y: 184}},
					Label: "ok", LabelPos: okPos, LabelWidth: okW, LabelHeight: cellH},
			},
			Width: 20 * cellW, Height: 12 * cellH,
		}
		r := mustRender(t, pg)
		require.Empty(t, r.DroppedLabels)
		assert.Equal(t, "ok", textAt(t, r, 8, 4, 2), "f's label at its box:\n%s", r.Art)
		at := findOnce(t, r, "1..*")
		assert.Equal(t, artCells{1, 4, 4, 1}, at, "the cardinality left of e's wire:\n%s", r.Art)
		assert.True(t, readWires(pg, "e", []artCells{at}).beside("e"), "%s", r.Art)
	})
	t.Run("a label of two lines", func(t *testing.T) {
		// e's wire runs down column 8 and f's along row 6 from column 10.
		// At the seed, columns 10..13 of rows 4 and 5, the label's first
		// line lies nearer e's wire, but its second, on row 5, right above
		// f's wire, lies nearer f's: every line counts, so the ladder
		// moves on to the first spot both lines read as e's, mirrored to
		// the other side of e's wire. The control: a label of one line at
		// the same seed, on row 4, is drawn there.
		scene := func(label string, rows int) (*model.PositionedGraph, Result) {
			pos, w, h := blockAt(10, 4, 4, rows)
			pg := &model.PositionedGraph{
				Edges: []model.PositionedEdge{
					{ID: "e", Points: []model.Point{{X: 68, Y: 8}, {X: 68, Y: 184}},
						Label: label, LabelPos: pos, LabelWidth: w, LabelHeight: h, LabelUnresolved: true},
					{ID: "f", Points: []model.Point{{X: 84, Y: 104}, {X: 204, Y: 104}}},
				},
				Width: 28 * cellW, Height: 12 * cellH,
			}
			return pg, mustRender(t, pg)
		}
		pg, r := scene("long", 1)
		require.Empty(t, r.DroppedLabels)
		assert.Equal(t, "long", textAt(t, r, 10, 4, 4), "one line at the seed:\n%s", r.Art)
		assert.True(t, readWires(pg, "e", []artCells{{10, 4, 4, 1}}).beside("e"))

		pg, r = scene("ab\nlong", 2)
		require.Empty(t, r.DroppedLabels)
		assert.Equal(t, [2]artCells{{4, 4, 2, 1}, {3, 5, 4, 1}}, [2]artCells{findOnce(t, r, "ab"), findOnce(t, r, "long")},
			"both lines left of e's wire:\n%s", r.Art)
		assert.True(t, readWires(pg, "e", []artCells{{4, 4, 2, 1}, {3, 5, 4, 1}}).beside("e"))
	})
}

// TestRender_ReadsTheNearestWireAsTheLabelsStageDoes pins the renderer's
// reading of a block (readBlock) to S10's text measure, each on the cells
// it draws: where S10 leaves a label unresolved, label_unresolved records
// how much nearer than its own wire another edge's lies to the box it
// falls back to (nearer), and the renderer, reading the block at that
// box, the seed of its ladder, finds the same. In
// testdata/three-labels-between-two-nodes.json forward's "advance" falls
// back under every direction: under DOWN and UP back's wire lies a column
// nearer; under RIGHT and LEFT, where every spot of its own wire covers a
// node or another label, it takes the least overlap below the nodes, two
// blank rows from its own wire and one from retry's, 2 nearer, a row
// counting twice a column. In
// testdata/five-labels-among-three-nodes.json e2's "publish" falls back
// under DOWN and UP 2 nearer e3's wire than its own: under DOWN e3's wire
// lies a blank column from it and its own three; under UP e3's a blank
// row and its own four blank columns, a row counting twice a column (as
// wide as one, it would lie 3 nearer).
func TestRender_ReadsTheNearestWireAsTheLabelsStageDoes(t *testing.T) {
	for _, tc := range []struct {
		spec, edge string
		dir        model.Direction
		nearer     float64
	}{
		{"three-labels-between-two-nodes.json", "forward", model.Down, 1},
		{"three-labels-between-two-nodes.json", "forward", model.Up, 1},
		{"three-labels-between-two-nodes.json", "forward", model.Right, 2},
		{"three-labels-between-two-nodes.json", "forward", model.Left, 2},
		{"five-labels-among-three-nodes.json", "e2", model.Down, 2},
		{"five-labels-among-three-nodes.json", "e2", model.Up, 2},
	} {
		t.Run(tc.spec+"/"+tc.dir.String(), func(t *testing.T) {
			ctx, log := layoutdbgtest.Capture()
			pg, _ := flowText(t, ctx, tc.spec, tc.dir)
			recs := slices.DeleteFunc(layoutdbgtest.Records(t, log), func(r map[string]any) bool {
				return r["decision"] != "label_unresolved" || r["edge"] != tc.edge
			})
			require.Len(t, recs, 1, "S10 leaves %s's label unresolved", tc.edge)
			require.InDelta(t, tc.nearer, recs[0]["nearer"], 1e-9, "S10's measure at its box")

			nodes := make(map[string]model.PositionedNode, len(pg.Nodes))
			for _, n := range pg.Nodes {
				nodes[n.ID] = n
			}
			edges := make([]cellEdge, len(pg.Edges))
			for i, e := range pg.Edges {
				ce, err := toCellEdge(e, nodes)
				require.NoError(t, err)
				edges[i] = ce
			}
			i := slices.IndexFunc(edges, func(ce cellEdge) bool { return ce.id == tc.edge })
			r := readBlock(edges, i, *edges[i].labelAt, edges[i].label)
			assert.InDelta(t, tc.nearer, max(math.Sqrt(float64(r.own))-math.Sqrt(float64(r.other)), 0), 1e-9, "the renderer's at its seed: %+v", r)
		})
	}
}

func TestRender_GroupTitleSurvivesWireCrossing(t *testing.T) {
	// group covers cols 0-10 rows 0-7 with title "G"; node n inside (rows 3-5), one padding row,
	// border row 7; s below the group; the wire from s's top face rises through the group's
	// bottom side at col 5 and arrives on n's bottom face.
	n := cellNode("n", "N", model.ShapeRect, 2, 3, 7, 3)
	pg := &model.PositionedGraph{
		Nodes:  []model.PositionedNode{n, cellNode("s", "S", model.ShapeRect, 3, 10, 7, 3)},
		Groups: []model.PositionedGroup{{ID: "g", Label: "G", X: 0, Y: 0, Width: 88, Height: 128, Contains: []string{"n"}}},
		Edges: []model.PositionedEdge{{From: "s", To: "n", Direction: model.EdgeForward,
			Points: []model.Point{{X: 52, Y: 160}, {X: 52, Y: 136}, {X: 44, Y: 136}, {X: 44, Y: 96}}}},
		Width: 160, Height: 224,
	}
	r := mustRender(t, pg)
	lines := rows(t, r)
	if !strings.HasPrefix(lines[0], "┌─ G ─") {
		t.Fatalf("title damaged: %q", lines[0])
	}
	if []rune(lines[7])[5] != '┼' {
		t.Fatalf("wire through the group bottom side should be ┼, got %q\n%s", []rune(lines[7])[5], r.Art)
	}
	if []rune(lines[6])[5] != '▲' {
		t.Fatalf("arrowhead should sit in the padding row under n, got %q\n%s", []rune(lines[6])[5], r.Art)
	}
}

// TestRender_GroupTitleAtItsOffset pins a group title where the layout
// placed it: its first rune LabelOffset from the frame's left side, a blank
// on either side, and a wire through the renderer's default slot left
// whole.
func TestRender_GroupTitleAtItsOffset(t *testing.T) {
	// s above the group (rows 0-2); the group covers cols 0-10 rows 4-11,
	// its title "G" placed in col 7; n inside (rows 7-9). The wire from s
	// down to n crosses the group's top side in col 3, the default slot's
	// first rune.
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{cellNode("s", "S", model.ShapeRect, 0, 0, 7, 3), cellNode("n", "N", model.ShapeRect, 2, 7, 7, 3)},
		Groups: []model.PositionedGroup{{ID: "g", Label: "G", X: 0, Y: 64, Width: 88, Height: 128, Contains: []string{"n"},
			LabelWidth: 8, LabelHeight: 16, LabelOffset: 56}},
		Edges: []model.PositionedEdge{{From: "s", To: "n", Direction: model.EdgeForward,
			Points: []model.Point{{X: 28, Y: 48}, {X: 28, Y: 112}}}},
		Width: 160, Height: 224,
	}
	r := mustRender(t, pg)
	top := []rune(rows(t, r)[4])
	if got := string(top[6:9]); got != " G " {
		t.Fatalf("title should sit in cols 6-8, got %q\n%s", got, r.Art)
	}
	if top[3] != '┼' {
		t.Fatalf("the wire through the top side should be ┼, got %q\n%s", top[3], r.Art)
	}
}

func TestRender_NonAxisAlignedSegmentIsAnError(t *testing.T) {
	g := chainGraph()
	g.Edges[0].Points = []model.Point{{X: 28, Y: 48}, {X: 60, Y: 80}}
	if _, err := Render(g); err == nil {
		t.Fatal("want an error for a diagonal segment")
	}
}

func TestRender_ADirectEdgeKeepsItsRow(t *testing.T) {
	// a: cols 0-6 rows 0-2; b: cols 12-18 rows 2-4. The wire runs along
	// row 2, a's bottom border row and b's top one: it is drawn there, from
	// a's corner to its arrowhead flush beside b's, with no jog (S10 Text
	// cells)
	a := cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3)
	b := cellNode("b", "B", model.ShapeRect, 12, 2, 7, 3)
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{a, b},
		Edges: []model.PositionedEdge{{From: "a", To: "b", Direction: model.EdgeForward,
			Points: []model.Point{{X: 56, Y: 40}, {X: 96, Y: 40}}}},
		Width: 160, Height: 80,
	}
	r := mustRender(t, pg)
	lines := rows(t, r)
	if got := string([]rune(lines[2])[6:13]); got != "┘────►┌" {
		t.Fatalf("row 2 = %q, want the wire from a's corner to b's:\n%s", got, r.Art)
	}
	for _, row := range []int{1, 3} {
		if strings.ContainsAny(lines[row], "─►") {
			t.Fatalf("row %d holds a run of the wire:\n%s", row, r.Art)
		}
	}
}

// A vertical wire keeps its style where a later horizontal wire, which
// carries the crossing, passes over it.
func TestRender_AStyledVerticalKeepsItsStyleAtALaterCrossing(t *testing.T) {
	for _, tc := range []struct {
		style model.EdgeStyle
		want  rune
	}{{model.EdgeSolid, '│'}, {model.EdgeDashed, '╎'}, {model.EdgeDotted, '┊'}, {model.EdgeThick, '┃'}} {
		pg := &model.PositionedGraph{
			Nodes: []model.PositionedNode{
				cellNode("l", "L", model.ShapeRect, 0, 6, 7, 3), cellNode("r", "R", model.ShapeRect, 10, 6, 7, 3),
				cellNode("t", "T", model.ShapeRect, 1, 8, 7, 3),
			},
			Edges: []model.PositionedEdge{
				{From: "t", To: "t", Style: tc.style, Direction: model.EdgeForward, Points: []model.Point{{X: 36, Y: 8}, {X: 36, Y: 72}}},
				{From: "l", To: "r", Direction: model.EdgeForward, Points: []model.Point{{X: 4, Y: 40}, {X: 68, Y: 40}},
					Crossings: []model.Crossing{{SegmentIndex: 0, T: 0.5}}},
			},
			Width: 160, Height: 200,
		}
		r := mustRender(t, pg)
		assert.Equal(t, string(tc.want), string([]rune(rows(t, r)[2])[4]), "%v vertical at the crossing:\n%s", tc.style, r.Art)
	}
}

// A zero-width rune that opens a text has nothing to mark: it is dropped
// on every write path, also where the renderer writes the text after a
// pad, a bracket or a decoration, and never attaches to that prefix.
func TestRender_ALineInitialMarkIsDroppedOnEveryWritePath(t *testing.T) {
	const mark = "\u0301"
	t.Run("frame title", func(t *testing.T) {
		g := newCharGrid(12, 3)
		g.frame(0, 0, 12, 3, mark+"AB", 3, styleSolid)
		assert.Equal(t, "┌─ AB ─────┐", strings.Split(g.String(), "\n")[0])
	})
	t.Run("message label", func(t *testing.T) {
		ps := twoActorSeq()
		ps.Interactions[0].Label = mark + "hi"
		art := RenderSequence(ps, true).Art
		assert.Contains(t, strings.Split(art, "\n")[5], " hi ", art)
		assert.NotContains(t, art, mark)
	})
	t.Run("self-message label", func(t *testing.T) {
		ps := twoActorSeq()
		ps.Interactions = []model.PositionedInteraction{{From: "a", To: "a", Label: mark + "tick", Style: model.InteractionSolid, IsSelf: true, Y: 96,
			FromX: 28, ToX: 28, SelfPoints: []model.Point{{X: 28, Y: 96}, {X: 60, Y: 96}, {X: 60, Y: 128}, {X: 28, Y: 128}}}}
		art := RenderSequence(ps, true).Art
		assert.Contains(t, art, "│ tick", art)
		assert.NotContains(t, art, mark)
	})
	t.Run("fragment guards", func(t *testing.T) {
		ps := twoActorSeq()
		ps.Fragments = []model.PositionedFragment{{
			Type: model.FragmentAlt, X: 0, Y: 80, Width: 176, Height: 64,
			Sections: []model.PositionedFragmentSection{{Label: mark + "ok", Y: 80}, {Label: mark + "else", Y: 112}},
		}}
		art := RenderSequence(ps, true).Art
		assert.Contains(t, art, " alt [ok] ", art)
		assert.Contains(t, art, " [else] ", art)
		assert.NotContains(t, art, mark)
	})
	t.Run("diamond decoration", func(t *testing.T) {
		n := cellNode("a", mark+"ab", model.ShapeDiamond, 1, 1, 12, 3)
		res, err := Render(&model.PositionedGraph{Width: 14 * cellW, Height: 5 * cellH, Nodes: []model.PositionedNode{n}})
		require.NoError(t, err)
		assert.Contains(t, res.Art, "◇ ab ◇", res.Art)
		assert.NotContains(t, res.Art, mark)
	})
	t.Run("diagram title", func(t *testing.T) {
		art := "┌──────────┐\n│ A        │\n└──────────┘\n"
		got, lines := withTitle(art, mark+"Hi")
		assert.Equal(t, "     Hi\n\n"+art, got)
		assert.Equal(t, 2, lines)
	})
	t.Run("legend label", func(t *testing.T) {
		assert.Equal(t, []string{"◁── is-a"}, legendRows([]model.LegendEntry{{Kind: "inheritance", Label: mark + "is-a"}}))
	})
}

// dashedAsSolid is art with every dashed run glyph drawn solid.
var dashedAsSolid = strings.NewReplacer("╌", "─", "╎", "│")

// mustRenderWith renders pg with opts, failing the test on an error.
func mustRenderWith(t *testing.T, pg *model.PositionedGraph, opts *Options) Result {
	t.Helper()
	r, err := RenderWithOptions(pg, opts)
	require.NoError(t, err)
	return r
}

// A removed node's box is dashed, its corners and label as in a plain
// render; an added node's box beside it stays solid. Without the removed
// set, nil or empty, the render is the plain one.
func TestRenderText_ARemovedNodeIsDashed(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("c", "- Gamma", model.ShapeRect, 0, 0, 11, 3),
			cellNode("d", "+ Delta", model.ShapeRect, 13, 0, 11, 3),
		},
		Width: 24 * cellW, Height: 3 * cellH,
	}
	r := mustRenderWith(t, pg, &Options{RemovedNodes: map[string]bool{"c": true}})
	assert.Equal(t, []string{
		"┌╌╌╌╌╌╌╌╌╌┐  ┌─────────┐",
		"╎ - Gamma ╎  │ + Delta │",
		"└╌╌╌╌╌╌╌╌╌┘  └─────────┘",
	}, rows(t, r), r.Art)

	plain := mustRender(t, pg)
	assert.Equal(t, dashedAsSolid.Replace(r.Art), plain.Art, "the removed box is the plain one, dashed")
	assert.NotContains(t, plain.Art, "╌")
	assert.Equal(t, plain, mustRenderWith(t, pg, nil))
	assert.Equal(t, plain, mustRenderWith(t, pg, &Options{}))
}

// A removed group's frame is dashed, its corners and title as in a plain
// render, and a wire through its side still makes a junction; the node
// inside it, removed too, is dashed, and the members the diff hoisted out
// of it, not removed, keep solid boxes.
func TestRenderText_ARemovedGroupFrameIsDashed(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("old", "- Old", model.ShapeRect, 3, 2, 10, 3),
			cellNode("beta", "~ Beta", model.ShapeRect, 20, 2, 10, 3),
		},
		Groups: []model.PositionedGroup{{ID: "svc", Label: "- Services", X: 0, Y: 0, Width: 16 * cellW, Height: 7 * cellH, Contains: []string{"old"}}},
		Width:  30 * cellW, Height: 7 * cellH,
	}
	r := mustRenderWith(t, pg, &Options{RemovedNodes: map[string]bool{"old": true}, RemovedGroups: map[string]bool{"svc": true}})
	assert.Equal(t, []string{
		"┌╌ - Services ╌┐",
		"╎              ╎",
		"╎  ┌╌╌╌╌╌╌╌╌┐  ╎    ┌────────┐",
		"╎  ╎ - Old  ╎  ╎    │ ~ Beta │",
		"╎  └╌╌╌╌╌╌╌╌┘  ╎    └────────┘",
		"╎              ╎",
		"└╌╌╌╌╌╌╌╌╌╌╌╌╌╌┘",
	}, rows(t, r), r.Art)
	assert.Equal(t, mustRender(t, pg).Art, dashedAsSolid.Replace(r.Art))

	// a wire through the bottom side of a removed frame: the junction is a
	// plain render's
	g := &model.PositionedGraph{
		Nodes:  []model.PositionedNode{cellNode("n", "N", model.ShapeRect, 2, 3, 7, 3), cellNode("s", "S", model.ShapeRect, 3, 10, 7, 3)},
		Groups: []model.PositionedGroup{{ID: "g", Label: "G", X: 0, Y: 0, Width: 88, Height: 128, Contains: []string{"n"}}},
		Edges: []model.PositionedEdge{{From: "s", To: "n", Direction: model.EdgeForward,
			Points: []model.Point{{X: 52, Y: 160}, {X: 52, Y: 136}, {X: 44, Y: 136}, {X: 44, Y: 96}}}},
		Width: 160, Height: 224,
	}
	lines := rows(t, mustRenderWith(t, g, &Options{RemovedGroups: map[string]bool{"g": true}}))
	assert.True(t, strings.HasPrefix(lines[0], "┌╌ G ╌"), lines[0])
	assert.Equal(t, "└╌╌╌╌┼╌╌╌╌┘", lines[7])
}

// A removed node's wide or multi-line label draws as in a solid box: every
// row of the box spans the same terminal columns, its sides lined up.
func TestRenderText_ARemovedWideLabelBoxLinesUp(t *testing.T) {
	n := cellNode("db", "- 数据库\n服务", model.ShapeRect, 0, 0, 12, 4)
	n.Lines = []string{"- 数据库", "服务"}
	pg := &model.PositionedGraph{Nodes: []model.PositionedNode{n}, Width: 12 * cellW, Height: 4 * cellH}
	r := mustRenderWith(t, pg, &Options{RemovedNodes: map[string]bool{"db": true}})
	assert.Equal(t, []string{
		"┌╌╌╌╌╌╌╌╌╌╌┐",
		"╎ - 数据库 ╎",
		"╎   服务   ╎",
		"└╌╌╌╌╌╌╌╌╌╌┘",
	}, rows(t, r), r.Art)
	for i, row := range rows(t, r) {
		assert.Equal(t, 12, cells.Width(row), "row %d spans the box's columns", i)
	}
	assert.Equal(t, mustRender(t, pg).Art, dashedAsSolid.Replace(r.Art))
}

// A removed class's record box is dashed, its sides and its top and
// bottom borders, its corners and lines as in a plain render; the
// compartment separators stay solid, as on screen: they divide the box and
// are not its border.
func TestRenderText_ARemovedClassIsDashed(t *testing.T) {
	n := cellNode("order", "- Order", model.ShapeRect, 0, 0, 22, 8)
	n.Members = &model.PositionedMembers{
		Header:           []model.PositionedLine{{Text: "«entity»", Stereotype: true}, {Text: "- Order"}},
		Attributes:       []model.PositionedLine{{Text: "- id: string"}},
		Methods:          []model.PositionedLine{{Text: "+ total(): Money *", Italic: true}},
		HeaderLineHeight: 16, MemberLineHeight: 16,
	}
	pg := &model.PositionedGraph{Nodes: []model.PositionedNode{n}, Width: 22 * cellW, Height: 8 * cellH}
	r := mustRenderWith(t, pg, &Options{RemovedNodes: map[string]bool{"order": true}})
	lines := rows(t, r)
	assert.Equal(t, []string{
		"┌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┐",
		"╎      «entity»      ╎",
		"╎      - Order       ╎",
		"├────────────────────┤",
		"╎ - id: string       ╎",
		"├────────────────────┤",
		"╎ + total(): Money * ╎",
		"└╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌┘",
	}, lines, r.Art)
	for _, i := range []int{3, 5} {
		assert.NotContains(t, lines[i], "╌", "separator row %d stays solid", i)
	}
	assert.Equal(t, mustRender(t, pg).Art, dashedAsSolid.Replace(r.Art), "the removed box is the plain one, dashed")
}

// A removed edge's wire is dashed, horizontal and vertical runs alike,
// its head as in a plain render, and so is its glyph where it crosses
// another wire.
func TestRenderText_ARemovedEdgeIsDashed(t *testing.T) {
	g := chainGraph()
	g.Edges[0].ID = "ab"
	lines := rows(t, mustRenderWith(t, g, &Options{RemovedEdges: map[string]bool{"ab": true}}))
	assert.Equal(t, "╎", string([]rune(lines[3])[3]))
	assert.Equal(t, "▼", string([]rune(lines[4])[3]))
	assert.Equal(t, "│", string([]rune(rows(t, mustRender(t, g))[3])[3]), "the plain wire is solid")

	side := &model.PositionedGraph{
		Nodes: []model.PositionedNode{cellNode("l", "L", model.ShapeRect, 0, 0, 7, 3), cellNode("r", "R", model.ShapeRect, 12, 0, 7, 3)},
		Edges: []model.PositionedEdge{{ID: "lr", From: "l", To: "r", Direction: model.EdgeForward, Style: model.EdgeThick,
			Points: []model.Point{{X: 56, Y: 24}, {X: 96, Y: 24}}}},
		Width: 160, Height: 48,
	}
	lines = rows(t, mustRenderWith(t, side, &Options{RemovedEdges: map[string]bool{"lr": true}}))
	assert.Equal(t, "│  L  │╌╌╌╌►│  R  │", lines[1], "a removed thick wire is dashed too")

	cross := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("l", "L", model.ShapeRect, 0, 6, 7, 3), cellNode("r", "R", model.ShapeRect, 10, 6, 7, 3),
			cellNode("t", "T", model.ShapeRect, 1, 8, 7, 3),
		},
		Edges: []model.PositionedEdge{
			{ID: "tt", From: "t", To: "t", Direction: model.EdgeForward, Points: []model.Point{{X: 36, Y: 8}, {X: 36, Y: 72}}},
			{ID: "lr", From: "l", To: "r", Direction: model.EdgeForward, Points: []model.Point{{X: 4, Y: 40}, {X: 68, Y: 40}},
				Crossings: []model.Crossing{{SegmentIndex: 0, T: 0.5}}},
		},
		Width: 160, Height: 200,
	}
	lines = rows(t, mustRenderWith(t, cross, &Options{RemovedEdges: map[string]bool{"tt": true}}))
	assert.Equal(t, "╎", string([]rune(lines[2])[4]), "the removed vertical keeps its dashes at the crossing")
}
