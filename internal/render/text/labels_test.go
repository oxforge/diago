package text

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/model"
)

// boxAt is the center of a one-row label box of n cells whose first cell
// is (col, row), with its width: where the layout puts a text label.
func boxAt(col, row, n int) (*model.Point, float64) {
	w := float64(n) * cellW
	return &model.Point{X: float64(col)*cellW + w/2, Y: float64(row)*cellH + cellH/2}, w
}

// cellAt is the rune the art shows in cell (col, row), a space past the
// end of a row.
func cellAt(t *testing.T, r Result, col, row int) rune {
	t.Helper()
	lines := strings.Split(r.Art, "\n")
	require.Less(t, row-r.TopRow, len(lines))
	rs := []rune(lines[row-r.TopRow])
	if col >= len(rs) {
		return ' '
	}
	return rs[col]
}

// textAt is the text the art shows on n cells from cell (col, row).
func textAt(t *testing.T, r Result, col, row, n int) string {
	t.Helper()
	var sb strings.Builder
	for i := range n {
		sb.WriteRune(cellAt(t, r, col+i, row))
	}
	return sb.String()
}

// turnGraph is a above b, right of it: a's wire leaves a's bottom face
// down column 3, runs right along row 5 to column 15 and down into b's
// top face. Row 5 right of column 16 is clear.
func turnGraph() *model.PositionedGraph {
	return &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3),
			cellNode("b", "B", model.ShapeRect, 12, 8, 7, 3),
		},
		Edges: []model.PositionedEdge{{ID: "e", From: "a", To: "b", Direction: model.EdgeForward,
			Points: []model.Point{{X: 28, Y: 48}, {X: 28, Y: 88}, {X: 124, Y: 88}, {X: 124, Y: 128}}}},
		Width: 26 * cellW, Height: 11 * cellH,
	}
}

func TestRender_AResolvedLabelIsDrawnAtItsBox(t *testing.T) {
	// the label's box and the cardinality's share row 5 with a run of
	// their own wire, a blank column past its end: a ladder refuses that
	// row, but a label S10 resolved is drawn at its box (S10 Text cells)
	pg := turnGraph()
	e := &pg.Edges[0]
	e.Label = "yes"
	e.LabelPos, e.LabelWidth = boxAt(19, 5, 3)
	e.LabelHeight = cellH
	pos, w := boxAt(17, 5, 1)
	e.FromCard = &model.EndLabel{Text: "1", Pos: pos, Width: w, Height: cellH}
	r := mustRender(t, pg)
	assert.Empty(t, r.DroppedLabels)
	assert.Equal(t, "1 yes", textAt(t, r, 17, 5, 5), "the cardinality at column 17, the label at columns 19..21 of row 5:\n%s", r.Art)
	assert.NotContains(t, strings.Split(r.Art, "\n")[4-r.TopRow], "yes", "not a row up")
}

func TestRender_AnUnresolvedLabelCannotMoveAResolvedOne(t *testing.T) {
	// e, first in edge order, has an unresolved label seeded on columns
	// 5..6 of row 4, which its ladder would take at once; f's label,
	// resolved on columns 5..7 of row 4, is drawn first, at its box, and
	// e's moves along its ladder instead
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("a", "A", model.ShapeRect, 0, 0, 7, 3), cellNode("b", "B", model.ShapeRect, 0, 7, 7, 3),
			cellNode("c", "C", model.ShapeRect, 12, 0, 7, 3), cellNode("d", "D", model.ShapeRect, 12, 7, 7, 3),
		},
		Edges: []model.PositionedEdge{
			{ID: "e", From: "a", To: "b", Direction: model.EdgeForward, Label: "no", LabelUnresolved: true,
				Points: []model.Point{{X: 28, Y: 48}, {X: 28, Y: 112}}},
			{ID: "f", From: "c", To: "d", Direction: model.EdgeForward, Label: "yes",
				Points: []model.Point{{X: 124, Y: 48}, {X: 124, Y: 112}}},
		},
		Width: 20 * cellW, Height: 10 * cellH,
	}
	pg.Edges[0].LabelPos, pg.Edges[0].LabelWidth = boxAt(5, 4, 2)
	pg.Edges[1].LabelPos, pg.Edges[1].LabelWidth = boxAt(5, 4, 3)
	r := mustRender(t, pg)
	assert.Empty(t, r.DroppedLabels)
	assert.Equal(t, "yes", textAt(t, r, 5, 4, 3), "f's label on its box:\n%s", r.Art)
	assert.Equal(t, 1, strings.Count(r.Art, "no"), "e's label drawn elsewhere, on its ladder:\n%s", r.Art)
}

func TestRender_AResolvedLabelOnInkIsDropped(t *testing.T) {
	// a resolved label or cardinality whose box holds ink is never drawn
	// over it, nor moved: it is dropped and reported (S10 Text cells)
	pg := chainGraph()
	e := &pg.Edges[0]
	e.ID, e.Label = "e", "yes"
	e.LabelPos, e.LabelWidth = boxAt(2, 3, 3) // column 3 of row 3 holds the wire
	pos, w := boxAt(1, 4, 5)                  // column 3 of row 4 holds the arrowhead
	e.ToCard = &model.EndLabel{Text: "0..*", Pos: pos, Width: w, Height: cellH}
	r := mustRender(t, pg)
	assert.Equal(t, []DroppedLabel{
		{ID: "e", From: "a", To: "b", Label: "0..*", End: "to"},
		{ID: "e", From: "a", To: "b", Label: "yes"},
	}, r.DroppedLabels)
	assert.NotContains(t, r.Art, "yes")
	assert.NotContains(t, r.Art, "0..*")
	assert.Equal(t, '│', cellAt(t, r, 3, 3), "the wire intact")
	assert.Equal(t, '▼', cellAt(t, r, 3, 4), "the arrowhead intact")
}

func TestRender_ASideEndKeepsItsRow(t *testing.T) {
	// a's wire leaves a's right face on its middle row, rises along
	// column 9 and enters b's left face on b's top border row; c's wire
	// rises along column 10 and enters b's left face on its middle row.
	// Each end is drawn where the layout puts it, its arrowhead flush
	// beside b: a's on b's corner row, c's on b's middle row, each run on
	// its own row. Moved one row in off the border row, a's last run would
	// share c's on the middle row, and the wires would merge in a junction
	// (S10 Text cells).
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			cellNode("a", "A", model.ShapeRect, 0, 0, 7, 5),
			cellNode("b", "B", model.ShapeRect, 12, 0, 7, 3),
			cellNode("c", "C", model.ShapeRect, 8, 6, 5, 3),
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Direction: model.EdgeForward,
				Points: []model.Point{{X: 56, Y: 40}, {X: 76, Y: 40}, {X: 76, Y: 8}, {X: 96, Y: 8}}},
			{From: "c", To: "b", Direction: model.EdgeForward,
				Points: []model.Point{{X: 84, Y: 96}, {X: 84, Y: 24}, {X: 96, Y: 24}}},
		},
		Width: 20 * cellW, Height: 9 * cellH,
	}
	r := mustRender(t, pg)
	assert.Equal(t, "┌─►┌", textAt(t, r, 9, 0, 4), "a's wire along row 0 into b's top border row:\n%s", r.Art)
	assert.Equal(t, "│┌►│", textAt(t, r, 9, 1, 4), "c's wire along row 1 into b's middle row, a's rising beside it:\n%s", r.Art)
	assert.Equal(t, "──┘│", textAt(t, r, 7, 2, 4), "a's end on its middle row, c's wire rising:\n%s", r.Art)
	for row := 3; row <= 5; row++ {
		assert.Equal(t, '│', cellAt(t, r, 10, row), "c's wire in column 10, row %d:\n%s", row, r.Art)
	}
	assert.False(t, strings.ContainsAny(r.Art, "┬┴┼├┤"), "no junction: the two wires never merge:\n%s", r.Art)
}

func TestRender_AResolvedLabelOverAFrameSideReplacesIt(t *testing.T) {
	// g's frame spans columns 20..25 and rows 2..9. A label the labels
	// stage resolved over its left side, which crosses the label's row,
	// is written over the side; one over a corner or along the top side
	// is dropped and reported, the frame intact (S10 Text cells)
	scene := func(col, row int) Result {
		pg := turnGraph()
		pg.Groups = []model.PositionedGroup{{ID: "g", X: 20 * cellW, Y: 2 * cellH, Width: 6 * cellW, Height: 8 * cellH, Depth: 1}}
		e := &pg.Edges[0]
		e.Label = "yes"
		e.LabelPos, e.LabelWidth = boxAt(col, row, 3)
		e.LabelHeight = cellH
		return mustRender(t, pg)
	}
	r := scene(19, 5)
	assert.Empty(t, r.DroppedLabels)
	assert.Equal(t, "yes", textAt(t, r, 19, 5, 3), "over the left side, column 20 of row 5:\n%s", r.Art)
	assert.Equal(t, '│', cellAt(t, r, 20, 4), "the side intact above")

	dropped := []DroppedLabel{{ID: "e", From: "a", To: "b", Label: "yes"}}
	r = scene(19, 2)
	assert.Equal(t, dropped, r.DroppedLabels, "the top left corner")
	assert.Equal(t, '┌', cellAt(t, r, 20, 2))

	r = scene(21, 9)
	assert.Equal(t, dropped, r.DroppedLabels, "the bottom side")
	assert.Equal(t, '─', cellAt(t, r, 22, 9))
}

func TestGrid_AFrameSideCrossedByAWireIsNoLongerOnlyASide(t *testing.T) {
	// g's frame spans columns 2..7 and rows 1..6; a wire crosses both its
	// sides along row 4. A label may replace a cell of the left side, but
	// not where the wire crosses it, nor a corner or the top side (S10
	// Text cells)
	g := newCharGrid(12, 8)
	g.frame(2, 1, 6, 6, "", 5, styleSolid)
	g.keepFrames()
	g.hline(0, 10, 4, styleSolid)
	assert.True(t, g.frameSide(2, 3), "the left side")
	assert.False(t, g.frameSide(2, 4), "the left side where the wire crosses it")
	assert.False(t, g.frameSide(2, 1), "the top left corner")
	assert.False(t, g.frameSide(4, 1), "the top side")
	assert.False(t, drawAt(g, cellPoint{x: 2, y: 4}, "y"), "a label over the crossing is not drawn")
	assert.True(t, drawAt(g, cellPoint{x: 1, y: 3}, "yes"), "a label over the plain side is")
	assert.Equal(t, 'e', g.runeAt(2, 3))
}

// TestPlaceText_ARunElsewhereInTheSeedsRowLeavesTheWireVertical: the wire
// runs down column 10 past the seed at (12, 2), and its last run lies in
// row 2 too, but at columns 30..40, under none of the text's cells; so
// the wire near the seed is vertical and the ladder writes the text at
// the seed, beside the wire, where a run under the text would send it a
// row up.
func TestPlaceText_ARunElsewhereInTheSeedsRowLeavesTheWireVertical(t *testing.T) {
	g := newCharGrid(45, 12)
	pts := []cellPoint{{10, 0}, {10, 8}, {30, 8}, {30, 2}, {40, 2}}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if a.x == b.x {
			g.vline(a.y, b.y, a.x, styleSolid)
		} else {
			g.hline(a.x, b.x, a.y, styleSolid)
		}
	}
	require.True(t, placeText(g, []cellEdge{{pts: pts}}, 0, cellPoint{12, 2}, "yes"))
	assert.Equal(t, "yes", string([]rune{g.glyphAt(12, 2), g.glyphAt(13, 2), g.glyphAt(14, 2)}), "at the seed:\n%s", g.String())
}

// A text is drawn in the cells of its display width: 数据 needs four, so
// a glyph in the fourth stops it, where one in the fifth does not.
func TestDrawAt_AWideTextNeedsTheCellsOfItsDisplayWidth(t *testing.T) {
	g := newCharGrid(6, 1)
	g.setGlyph(3, 0, 'x')
	assert.False(t, drawAt(g, cellPoint{x: 0, y: 0}, "数据"), "the fourth cell holds ink")
	g = newCharGrid(6, 1)
	g.setGlyph(4, 0, 'x')
	require.True(t, drawAt(g, cellPoint{x: 0, y: 0}, "数据"))
	assert.Equal(t, "数据x\n", g.String())
}

// The ladder looks for a run as wide as the text's display width, with a
// cell of slack each side.
func TestPlaceText_AWideTextTakesARunOfItsDisplayWidth(t *testing.T) {
	g := newCharGrid(12, 3)
	g.vline(0, 2, 2, styleSolid)
	g.setGlyph(9, 1, 'x') // the four cells from the seed and a slack cell each side are clear
	require.True(t, placeText(g, []cellEdge{{pts: []cellPoint{{2, 0}, {2, 2}}}}, 0, cellPoint{4, 1}, "数据"))
	assert.Equal(t, '数', g.runeAt(4, 1), "at the seed:\n%s", g.String())
	g = newCharGrid(12, 3)
	g.vline(0, 2, 2, styleSolid)
	g.setGlyph(8, 1, 'x') // no slack cell after the four at the seed
	require.True(t, placeText(g, []cellEdge{{pts: []cellPoint{{2, 0}, {2, 2}}}}, 0, cellPoint{4, 1}, "数据"))
	assert.NotEqual(t, '数', g.runeAt(4, 1), "not at the seed:\n%s", g.String())
}

// blockAt is the center of a label box of n cells by rows rows whose
// top-left cell is (col, row), with its width and height: where the layout
// puts a label of rows lines.
func blockAt(col, row, n, rows int) (*model.Point, float64, float64) {
	w, h := float64(n)*cellW, float64(rows)*cellH
	return &model.Point{X: float64(col)*cellW + w/2, Y: float64(row)*cellH + h/2}, w, h
}

// startColumn is the display column where s starts on grid row row of r, -1
// when the row does not hold it.
func startColumn(t *testing.T, r Result, row int, s string) int {
	t.Helper()
	lines := strings.Split(r.Art, "\n")
	require.Less(t, row-r.TopRow, len(lines))
	line := lines[row-r.TopRow]
	i := strings.Index(line, s)
	if i < 0 {
		return -1
	}
	return cells.Width(line[:i])
}

// TestRenderText_AWideMultiLineLabelStaysInItsBox: the label 数据\n库 has
// a box of four cells by two rows, columns 5..8 of rows 6 and 7, below
// the wire's run along row 5. Its lines are drawn one row each from the
// box's top row, each centered in the box's width by its display width
// (S10 Text cells): 数据 fills the top row, and 库, two cells, takes the
// middle two of the row below, the slack split one cell each side.
func TestRenderText_AWideMultiLineLabelStaysInItsBox(t *testing.T) {
	pg := turnGraph()
	e := &pg.Edges[0]
	e.Label = "数据\n库"
	e.LabelPos, e.LabelWidth, e.LabelHeight = blockAt(5, 6, 4, 2)
	left, right := px2col(e.LabelPos.X-e.LabelWidth/2), px2col(e.LabelPos.X+e.LabelWidth/2)
	top, bottom := px2row(e.LabelPos.Y-e.LabelHeight/2), px2row(e.LabelPos.Y+e.LabelHeight/2)
	require.Equal(t, [4]int{5, 9, 6, 8}, [4]int{left, right, top, bottom}, "the box, LabelPos ± its extents")
	r := mustRender(t, pg)
	assert.Empty(t, r.DroppedLabels)
	for _, l := range []struct {
		text      string
		row, from int
	}{{"数据", 6, 5}, {"库", 7, 6}} {
		col := startColumn(t, r, l.row, l.text)
		assert.Equal(t, l.from, col, "%q on row %d from column %d:\n%s", l.text, l.row, l.from, r.Art)
		assert.True(t, col >= left && col+cells.Width(l.text) <= right && l.row >= top && l.row < bottom, "%q inside the box", l.text)
		assert.Equal(t, 1, strings.Count(r.Art, l.text), "%q drawn once:\n%s", l.text, r.Art)
	}
}

// A cardinality of two lines is drawn as a label is: 0..1 on its box's top
// row, opt centered on the row below, its slack of one cell on its right.
func TestRenderText_AMultiLineCardinalityIsDrawnAtItsBox(t *testing.T) {
	pg := turnGraph()
	pos, w, h := blockAt(5, 6, 4, 2)
	pg.Edges[0].FromCard = &model.EndLabel{Text: "0..1\nopt", Pos: pos, Width: w, Height: h}
	r := mustRender(t, pg)
	assert.Empty(t, r.DroppedLabels)
	assert.Equal(t, "0..1", textAt(t, r, 5, 6, 4), "the top row:\n%s", r.Art)
	assert.Equal(t, "opt ", textAt(t, r, 5, 7, 4), "the row below:\n%s", r.Art)
}

// A block of lines needs every cell of its box, the rectangle of its widest
// line by its line count, the cells a shorter line leaves blank included
// (C14.5), and it writes the whole rectangle but a group frame's side under
// a blank cell of it, which stays: a line's text writes over the side, a
// shorter line's blank keeps it.
func TestDrawAt_ABlockNeedsEveryCellOfItsRectangle(t *testing.T) {
	block := "数据\n库"
	g := newCharGrid(6, 2)
	g.setGlyph(3, 1, 'x') // a blank cell of the second line
	assert.False(t, drawAt(g, cellPoint{x: 0, y: 0}, block), "the box's last cell on its second row holds ink")

	g = newCharGrid(6, 2)
	g.setGlyph(4, 1, 'x') // past the box
	require.True(t, drawAt(g, cellPoint{x: 0, y: 0}, block))
	assert.Equal(t, "数据\n 库 x\n", g.String())

	// g's frame spans columns 1..6 and rows 0..4, its left side rows 1..3
	g = newCharGrid(8, 5)
	g.frame(1, 0, 6, 5, "", 4, styleSolid)
	g.keepFrames()
	require.True(t, drawAt(g, cellPoint{x: 1, y: 1}, "abc\nd"), "over the frame's left side")
	assert.Equal(t, [3]rune{'a', '│', '│'}, [3]rune{g.runeAt(1, 1), g.runeAt(1, 2), g.runeAt(1, 3)},
		"the side gives way under a, and stays under the blank before d and below the box:\n%s", g.String())
	assert.Equal(t, 'd', g.runeAt(2, 2), "d centered, its slack of two split one each side")
}

// TestDrawAt_AShorterLinesBlankKeepsAFrameSide: g's frame spans columns
// 1..6 and rows 0..4, its right side column 6. The block abc over d is
// drawn from (4, 1), over the right side: c writes over the side on row
// 1, and d, centered, leaves its slack of two one cell each side, the
// right one on the side, which keeps its glyph (S10 Text cells). The cell
// is still the box's: a label that could replace the side there cannot.
func TestDrawAt_AShorterLinesBlankKeepsAFrameSide(t *testing.T) {
	g := newCharGrid(10, 5)
	g.frame(1, 0, 6, 5, "", 4, styleSolid)
	g.keepFrames()
	require.True(t, drawAt(g, cellPoint{x: 4, y: 1}, "abc\nd"))
	assert.Equal(t, [3]rune{'c', '│', '│'}, [3]rune{g.runeAt(6, 1), g.runeAt(6, 2), g.runeAt(6, 3)},
		"c over the side, the side kept under d's blank and below the box:\n%s", g.String())
	assert.Equal(t, [2]rune{' ', 'd'}, [2]rune{g.runeAt(4, 2), g.runeAt(5, 2)}, "d centered, a blank before it:\n%s", g.String())
	assert.False(t, drawAt(g, cellPoint{x: 6, y: 2}, "x"), "the side under d's blank is the box's: no other label takes it")
}

// An unresolved block takes a spot of the ladder only where every one of
// its rows fits: here ink on the seed's second row sends it a row up. The
// first spot along the row clear of the ink on both rows, three cells
// along, lies four blank columns from the wire, past the two cells a
// label keeps within (S10 Text cells).
func TestPlaceText_ABlockFitsOnEveryRow(t *testing.T) {
	scene := func(ink bool) *charGrid {
		g := newCharGrid(12, 4)
		g.vline(0, 3, 1, styleSolid)
		if ink {
			g.setGlyph(4, 2, 'x')
		}
		return g
	}
	g := scene(false)
	require.True(t, placeText(g, []cellEdge{{pts: []cellPoint{{1, 0}, {1, 3}}}}, 0, cellPoint{3, 1}, "ab\nc"))
	assert.Equal(t, [2]rune{'a', 'c'}, [2]rune{g.runeAt(3, 1), g.runeAt(3, 2)}, "at the seed, the control:\n%s", g.String())

	g = scene(true)
	require.True(t, placeText(g, []cellEdge{{pts: []cellPoint{{1, 0}, {1, 3}}}}, 0, cellPoint{3, 1}, "ab\nc"))
	assert.Equal(t, [2]rune{'a', 'c'}, [2]rune{g.runeAt(3, 0), g.runeAt(3, 1)}, "a row up, clear of the ink on both rows:\n%s", g.String())
}

// TestPlaceText_ABlockAboveAHorizontalWireEndsNextToIt: a horizontal wire
// runs along row 6 under the seed, the box's top row, and every row below
// it holds ink, so the only room is above. Along a horizontal wire the
// ladder counts rows from the wire's: the block above it, its last row
// next to the wire, then below it, so a block of two rows and one of three
// both end on row 5.
func TestPlaceText_ABlockAboveAHorizontalWireEndsNextToIt(t *testing.T) {
	for _, tc := range []struct {
		text string
		top  int
	}{{"ab\ncd", 4}, {"ab\ncd\nef", 3}} {
		g := newCharGrid(20, 12)
		g.hline(0, 19, 6, styleSolid)
		for y := 7; y < 12; y++ {
			for x := range 20 {
				g.setGlyph(x, y, 'x')
			}
		}
		require.True(t, placeText(g, []cellEdge{{pts: []cellPoint{{0, 6}, {19, 6}}}}, 0, cellPoint{5, 6}, tc.text), "%q:\n%s", tc.text, g.String())
		lines := strings.Split(tc.text, "\n")
		for i, l := range lines {
			assert.Equal(t, rune(l[0]), g.runeAt(5, tc.top+i), "%q: line %d on row %d:\n%s", tc.text, i, tc.top+i, g.String())
		}
		assert.Equal(t, 5, tc.top+len(lines)-1, "its last row next to the wire")
	}
}

// wired is a grid of cols by rows with each of edges' wires drawn, solid,
// along its polyline.
func wired(cols, rows int, edges []cellEdge) *charGrid {
	g := newCharGrid(cols, rows)
	for _, ce := range edges {
		ce.style = styleSolid
		drawEdgeRuns(g, ce)
	}
	return g
}

// TestPlaceText_KeepsWithinTwoCellsOfItsWire: the ladder takes a spot a
// blank column or a blank row from its edge's wire, and refuses one two
// blank columns or two blank rows from it (S10 Text cells), moving on to
// the next spot of its ladder. Across: the wire runs down column 2, and
// abc, seeded at column 4, a blank column from it, is drawn there; seeded
// at column 5, two blank columns from it, it is drawn at column 4, the
// first spot of its ladder within two cells. Along: the wire runs down
// column 4 and ends on row 3, and abc, over its column, seeded on row 5, a
// blank row below its end, is drawn there; seeded on row 6, two blank
// rows below it, it is drawn a row up, on row 5.
func TestPlaceText_KeepsWithinTwoCellsOfItsWire(t *testing.T) {
	for _, tc := range []struct {
		name   string
		wire   []cellPoint
		seed   cellPoint
		drawn  cellPoint
		cols   int
		blanks string
	}{
		{"a blank column", []cellPoint{{2, 0}, {2, 6}}, cellPoint{4, 3}, cellPoint{4, 3}, 14, "column"},
		{"two blank columns", []cellPoint{{2, 0}, {2, 6}}, cellPoint{5, 3}, cellPoint{4, 3}, 14, "column"},
		{"a blank row", []cellPoint{{4, 0}, {4, 3}}, cellPoint{3, 5}, cellPoint{3, 5}, 10, "row"},
		{"two blank rows", []cellPoint{{4, 0}, {4, 3}}, cellPoint{3, 6}, cellPoint{3, 5}, 10, "row"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edges := []cellEdge{{pts: tc.wire}}
			g := wired(tc.cols, 9, edges)
			require.True(t, placeText(g, edges, 0, tc.seed, "abc"), "%s:\n%s", tc.name, g.String())
			assert.Equal(t, "abc", string([]rune{g.runeAt(tc.drawn.x, tc.drawn.y), g.runeAt(tc.drawn.x+1, tc.drawn.y), g.runeAt(tc.drawn.x+2, tc.drawn.y)}),
				"drawn from %v, a %s at most from its wire:\n%s", tc.drawn, tc.blanks, g.String())
		})
	}
}

// TestPlaceText_ATieReadsAsItsOwnWire: e's wire runs down column 2 and
// f's down column 7, and ab, seeded on columns 4..5, lies a blank column
// from each: text has no own-wire slack, so a tie reads as e's and the
// ladder draws ab at its seed (S10 Text cells).
func TestPlaceText_ATieReadsAsItsOwnWire(t *testing.T) {
	edges := []cellEdge{{pts: []cellPoint{{2, 0}, {2, 6}}}, {pts: []cellPoint{{7, 0}, {7, 6}}}}
	g := wired(12, 7, edges)
	require.True(t, placeText(g, edges, 0, cellPoint{4, 3}, "ab"), "%s", g.String())
	assert.Equal(t, [2]rune{'a', 'b'}, [2]rune{g.runeAt(4, 3), g.runeAt(5, 3)}, "at the seed:\n%s", g.String())
}

// TestPlaceText_ReadsEachLinesCells: a block is read on the cells of its
// lines, not on its whole box (S10 Text cells). long over ab, seeded at
// (6, 2), takes columns 6..9 of row 2 and, centered, 7..8 of row 3; e's
// wire runs down column 11, a blank column from long. f's wire runs along
// row 4 to column 5, diagonally next to the box's blank corner cell,
// (6, 3), but a blank column from ab and a blank row from long: as near
// the lines as e's wire, a tie, so the block is e's and drawn at its
// seed, where the whole box would lie nearer f's wire.
func TestPlaceText_ReadsEachLinesCells(t *testing.T) {
	edges := []cellEdge{{pts: []cellPoint{{11, 0}, {11, 6}}}, {pts: []cellPoint{{0, 4}, {5, 4}}}}
	g := wired(14, 7, edges)
	require.True(t, placeText(g, edges, 0, cellPoint{6, 2}, "long\nab"), "%s", g.String())
	assert.Equal(t, [2]rune{'l', 'a'}, [2]rune{g.runeAt(6, 2), g.runeAt(7, 3)}, "at the seed:\n%s", g.String())
}
