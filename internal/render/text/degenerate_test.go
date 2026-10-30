package text_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/render/text"
)

// degBox is a rect node covering w by h cells from cell (col, row).
func degBox(id string, col, row, w, h int) model.PositionedNode {
	return model.PositionedNode{
		ID: id, Label: strings.ToUpper(id), Shape: model.ShapeRect,
		X: float64(col*8) + float64(w*8)/2, Y: float64(row*16) + float64(h*16)/2,
		Width: float64(w * 8), Height: float64(h * 16),
	}
}

// degRows is the art of a render, one string per line, padded so every
// cell index below 20 exists.
func degRows(r text.Result) []string {
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	for i := range lines {
		lines[i] += strings.Repeat(" ", 20)
	}
	return lines
}

// degAcrossGraph is a wire from a's right face to b's left face, b at
// column bCol.
func degAcrossGraph(bCol int, dir model.EdgeDirection) *model.PositionedGraph {
	return &model.PositionedGraph{
		Nodes: []model.PositionedNode{degBox("a", 0, 0, 7, 3), degBox("b", bCol, 0, 7, 3)},
		Edges: []model.PositionedEdge{{ID: "a->b#0", From: "a", To: "b", Direction: dir, Style: model.EdgeSolid,
			Points: []model.Point{{X: 56, Y: 24}, {X: float64(bCol * 8), Y: 24}}}},
		Width: float64(bCol*8 + 56), Height: 48,
	}
}

// degAcross renders degAcrossGraph and returns the rows of the art.
func degAcross(t *testing.T, bCol int, dir model.EdgeDirection) ([]string, error) {
	t.Helper()
	r, err := text.Render(degAcrossGraph(bCol, dir))
	if err != nil {
		return nil, err
	}
	return degRows(r), nil
}

// degCorner renders a wire leaving a's right face along row y (pixels),
// right to x = 108, then down into d, and returns the rows of the art.
func degCorner(t *testing.T, y float64) []string {
	t.Helper()
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{degBox("a", 0, 0, 7, 3), degBox("d", 10, 5, 7, 3)},
		Edges: []model.PositionedEdge{{ID: "a->d#0", From: "a", To: "d", Direction: model.EdgeForward, Style: model.EdgeSolid,
			Points: []model.Point{{X: 56, Y: y}, {X: 108, Y: y}, {X: 108, Y: 80}}}},
		Width: 144, Height: 128,
	}
	r, err := text.Render(pg)
	require.NoError(t, err)
	return degRows(r)
}

func TestRender_ADegenerateWireMeetsItsBox(t *testing.T) {
	t.Run("a two-column gap holds the wire and its head", func(t *testing.T) {
		rows, err := degAcross(t, 9, model.EdgeForward)
		require.NoError(t, err)
		assert.Equal(t, "─►", string([]rune(rows[1])[7:9]))
	})
	t.Run("a one-column gap holds the arrowhead", func(t *testing.T) {
		rows, err := degAcross(t, 8, model.EdgeForward)
		require.NoError(t, err)
		assert.Equal(t, '►', []rune(rows[1])[7])
	})
	t.Run("a one-column gap holds a backward head", func(t *testing.T) {
		rows, err := degAcross(t, 8, model.EdgeBackward)
		require.NoError(t, err)
		assert.Equal(t, '◄', []rune(rows[1])[7])
	})
	t.Run("a one-column gap holds an undirected wire's run", func(t *testing.T) {
		rows, err := degAcross(t, 8, model.EdgeNone)
		require.NoError(t, err)
		assert.Equal(t, '─', []rune(rows[1])[7])
	})
	t.Run("an end one row up leaves on the box's last row", func(t *testing.T) {
		rows := degCorner(t, 40)
		assert.Equal(t, [2]rune{'─', ' '}, [2]rune{[]rune(rows[2])[7], []rune(rows[3])[7]})
	})
	t.Run("an end on the bottom corner point leaves beside the last row", func(t *testing.T) {
		rows := degCorner(t, 48)
		assert.Equal(t, [2]rune{'─', ' '}, [2]rune{[]rune(rows[2])[7], []rune(rows[3])[7]})
		assert.Equal(t, '┐', []rune(rows[2])[13])
	})
}

// TestRender_AWireThatCannotBeDrawnIsReported: a wire that collapses to
// one cell the renderer cannot draw it in is an error naming the edge,
// never a wire left out: two heads in the one cell of a one-column gap,
// an adorned relation's end there, and a wire between a bottom and a top
// face with no row between them, which collapses to one cell with no side
// gap to hold it.
func TestRender_AWireThatCannotBeDrawnIsReported(t *testing.T) {
	t.Run("two heads in one cell", func(t *testing.T) {
		_, err := degAcross(t, 8, model.EdgeBoth)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "a->b collapses to one cell")
	})
	t.Run("an adorned relation's end in one cell", func(t *testing.T) {
		pg := degAcrossGraph(8, model.EdgeNone)
		pg.Edges[0].Relation = model.RelationComposition
		_, err := text.Render(pg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "a->b collapses to one cell")
		pg.Edges[0].Relation = model.RelationAssociation
		_, err = text.Render(pg)
		require.NoError(t, err, "an association has no adornment: its run fits the cell")
	})
	t.Run("no row between a bottom and a top face", func(t *testing.T) {
		pg := &model.PositionedGraph{
			Nodes: []model.PositionedNode{degBox("a", 0, 0, 7, 3), degBox("b", 0, 3, 7, 3)},
			Edges: []model.PositionedEdge{{ID: "a->b#0", From: "a", To: "b", Direction: model.EdgeForward, Style: model.EdgeSolid,
				Points: []model.Point{{X: 28, Y: 48}, {X: 28, Y: 48}}}},
			Width: 56, Height: 96,
		}
		_, err := text.Render(pg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "a->b collapses to one cell")
	})
}
