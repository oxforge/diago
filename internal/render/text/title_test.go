package text

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/model"
)

// The title is centered over the art's width on the first
// line, followed by one blank line; no trailing whitespace anywhere.
func TestWithTitle(t *testing.T) {
	art := "┌──────────┐\n│ A        │\n└──────────┘\n"
	none, lines := withTitle(art, "")
	assert.Equal(t, art, none)
	assert.Equal(t, 0, lines)
	got, lines := withTitle(art, "Hi")
	assert.Equal(t, "     Hi\n\n"+art, got)
	assert.Equal(t, 2, lines)
	for _, l := range strings.Split(got, "\n") {
		assert.Equal(t, l, strings.TrimRight(l, " "))
	}
	long, lines := withTitle(art, "a title wider than the art itself")
	assert.Equal(t, "a title wider than the art itself\n\n"+art, long)
	assert.Equal(t, 2, lines)
}

func TestRender_TitleLine(t *testing.T) {
	// Node placed at cell (1,1), 7 cells wide by 3 tall, with a 1-cell
	// margin on every side of the 9x5-cell canvas (cellNode is text_test.go's
	// col/row/w/h-based builder, mirroring class_test.go's approach).
	n := cellNode("a", "A", model.ShapeRect, 1, 1, 7, 3)
	pg := &model.PositionedGraph{Width: 9 * cellW, Height: 5 * cellH, Title: "Top", Nodes: []model.PositionedNode{n}}
	res, err := Render(pg)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(res.Art, "  Top\n\n"), res.Art)
}

// The title is centered by display width over the art's display width.
func TestWithTitle_CentersByDisplayWidth(t *testing.T) {
	art := "┌──────────┐\n│ 数据库   │\n└──────────┘\n"
	got, _ := withTitle(art, "数据")
	assert.Equal(t, "    数据\n\n"+art, got, "four cells of a twelve-cell art: four cells of pad")
	wide := "数据库服务\n"
	got, _ = withTitle(wide, "ab")
	assert.Equal(t, "    ab\n\n"+wide, got, "the art is ten cells wide")
}

func TestWithTitle_OneRowPerLine(t *testing.T) {
	art := "0123456789012\nxx"
	got, n := withTitle(art, "Top\nline two")
	assert.Equal(t, 3, n)
	assert.Equal(t, "     Top\n  line two\n\n"+art, got)
}
