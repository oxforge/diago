package pipeline

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
	textrender "github.com/oxforge/diago/internal/render/text"
	"github.com/oxforge/diago/internal/schema"
)

// TestRender_AnArrowheadEnteringAGroupFromBelowTouchesItsNode: in text art
// an edge that crosses a group's frame to a node inside it ends in its
// arrowhead on the cell next to the node's border, and the frame keeps a
// junction where the wire crosses it, through the bottom side as through
// the top side. testdata/group-entries.json enters the group core from
// above (edge -> app under DOWN) and from below (sessions -> orders), the
// two trading sides under UP, and under RIGHT and LEFT, where no wire
// crosses a top or bottom side but a flat edge, through the left and
// right sides. testdata/group-entries-nested.json nests core in cloud,
// so that both wires cross cloud's frame and then core's, a junction on
// each. The titled top side is the control.
func TestRender_AnArrowheadEnteringAGroupFromBelowTouchesItsNode(t *testing.T) {
	for _, ex := range []struct {
		file   string
		groups []string
	}{{"group-entries.json", []string{"core"}}, {"group-entries-nested.json", []string{"core", "cloud"}}} {
		for _, dir := range []string{"DOWN", "UP", "RIGHT", "LEFT"} {
			t.Run(ex.file+"/"+dir, func(t *testing.T) {
				pg, at := textArt(t, inDirection(t, example(t, ex.file), dir))
				crossed := map[string]int{}
				for _, s := range checkGroupEntries(t, pg, at) {
					crossed[s]++
				}
				sides := [2]string{"bottom", "top"}
				if dir == "RIGHT" || dir == "LEFT" {
					sides = [2]string{"left", "right"}
				}
				for _, g := range ex.groups {
					for _, s := range sides {
						assert.Positive(t, crossed[g+" "+s], "an arrowhead enters group %s through its %s side: %v", g, s, crossed)
					}
				}
			})
		}
	}
}

// inDirection is the spec raw with its direction replaced.
func inDirection(t *testing.T, raw []byte, dir string) []byte {
	t.Helper()
	var spec map[string]any
	require.NoError(t, json.Unmarshal(raw, &spec))
	spec["direction"] = dir
	out, err := json.Marshal(spec)
	require.NoError(t, err)
	return out
}

// textArt lays the flow spec raw out in the text profile and renders it,
// returning the layout and the rune the art draws at each cell (column,
// row) of the layout's 8 × 16 px grid, a blank off the art.
func textArt(t *testing.T, raw []byte) (*model.PositionedGraph, func(c, r int) rune) {
	t.Helper()
	pg, err := LayoutGraphForFormat(context.Background(), raw, schema.ParseFlow, "text", nil)
	require.NoError(t, err)
	res, err := textrender.Render(pg)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimRight(res.Art, "\n"), "\n")
	grid := make([][]rune, len(lines))
	for i, l := range lines {
		grid[i] = []rune(l)
	}
	return pg, func(c, r int) rune {
		r -= res.TopRow
		if r < 0 || r >= len(grid) || c < 0 || c >= len(grid[r]) {
			return ' '
		}
		return grid[r][c]
	}
}

// checkGroupEntries checks every edge whose last segment crosses a side
// of a group holding its target: its arrowhead is drawn on the cell next
// to the target's border, and the frame holds a junction where the wire
// crosses it. It returns the group and the side each such edge crossed,
// as "<group> <side>", one per frame it crosses.
func checkGroupEntries(t *testing.T, pg *model.PositionedGraph, at func(c, r int) rune) []string {
	t.Helper()
	col := func(x float64) int { return int(math.Floor(x / model.TextCellW)) }
	row := func(y float64) int { return int(math.Floor(y / model.TextCellH)) }
	nodes := map[string]model.PositionedNode{}
	for _, n := range pg.Nodes {
		nodes[n.ID] = n
	}
	var sides []string
	for _, e := range pg.Edges {
		n, end, next := nodes[e.To], e.Points[len(e.Points)-1], e.Points[len(e.Points)-2]
		for _, g := range pg.Groups {
			left, top, right, bottom := col(g.X), row(g.Y), col(g.X+g.Width)-1, row(g.Y+g.Height)-1
			var side string
			var head rune
			var headAt, frameAt [2]int
			switch {
			case end.X == next.X && next.Y > g.Y+g.Height && end.Y < g.Y+g.Height:
				side, head = "bottom", '▲'
				headAt, frameAt = [2]int{col(end.X), row(n.Y + n.Height/2)}, [2]int{col(end.X), bottom}
			case end.X == next.X && next.Y < g.Y && end.Y > g.Y:
				side, head = "top", '▼'
				headAt, frameAt = [2]int{col(end.X), row(n.Y-n.Height/2) - 1}, [2]int{col(end.X), top}
			case end.Y == next.Y && next.X > g.X+g.Width && end.X < g.X+g.Width:
				side, head = "right", '◄'
				headAt, frameAt = [2]int{col(n.X + n.Width/2), row(end.Y)}, [2]int{right, row(end.Y)}
			case end.Y == next.Y && next.X < g.X && end.X > g.X:
				side, head = "left", '►'
				headAt, frameAt = [2]int{col(n.X-n.Width/2) - 1, row(end.Y)}, [2]int{left, row(end.Y)}
			default:
				continue
			}
			assert.Equal(t, string(head), string(at(headAt[0], headAt[1])), "%s through %s's %s side: the arrowhead at (%d, %d), next to %s's border", e.ID, g.ID, side, headAt[0], headAt[1], e.To)
			assert.Equal(t, "┼", string(at(frameAt[0], frameAt[1])), "%s through %s's %s side: the frame's junction at (%d, %d)", e.ID, g.ID, side, frameAt[0], frameAt[1])
			sides = append(sides, g.ID+" "+side)
		}
	}
	return sides
}
