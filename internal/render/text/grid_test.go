package text

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCharGrid_JunctionTable(t *testing.T) {
	// Every NESW combination resolves to its junction glyph.
	cases := []struct {
		name string
		draw func(g *charGrid)
		want rune
	}{
		{"N|S", func(g *charGrid) { g.vline(0, 2, 1, styleSolid) }, '│'},
		{"E|W", func(g *charGrid) { g.hline(0, 2, 1, styleSolid) }, '─'},
		{"N|E", func(g *charGrid) { g.vline(0, 1, 1, styleSolid); g.hline(1, 2, 1, styleSolid) }, '└'},
		{"N|W", func(g *charGrid) { g.vline(0, 1, 1, styleSolid); g.hline(0, 1, 1, styleSolid) }, '┘'},
		{"S|E", func(g *charGrid) { g.vline(1, 2, 1, styleSolid); g.hline(1, 2, 1, styleSolid) }, '┌'},
		{"S|W", func(g *charGrid) { g.vline(1, 2, 1, styleSolid); g.hline(0, 1, 1, styleSolid) }, '┐'},
		{"N|E|S", func(g *charGrid) { g.vline(0, 2, 1, styleSolid); g.hline(1, 2, 1, styleSolid) }, '├'},
		{"N|S|W", func(g *charGrid) { g.vline(0, 2, 1, styleSolid); g.hline(0, 1, 1, styleSolid) }, '┤'},
		{"E|S|W", func(g *charGrid) { g.hline(0, 2, 1, styleSolid); g.vline(1, 2, 1, styleSolid) }, '┬'},
		{"N|E|W", func(g *charGrid) { g.hline(0, 2, 1, styleSolid); g.vline(0, 1, 1, styleSolid) }, '┴'},
		{"N|E|S|W", func(g *charGrid) { g.hline(0, 2, 1, styleSolid); g.vline(0, 2, 1, styleSolid) }, '┼'},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newCharGrid(3, 3)
			tc.draw(g)
			if got := g.runeAt(1, 1); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestCharGrid_GlyphWinsOverFlags(t *testing.T) {
	g := newCharGrid(3, 1)
	g.hline(0, 2, 0, styleSolid)
	g.setGlyph(1, 0, 'X')
	if got := g.String(); got != "─X─\n" {
		t.Fatalf("got %q", got)
	}
}

func TestCharGrid_StyledRuns(t *testing.T) {
	g := newCharGrid(3, 3)
	g.hline(0, 2, 0, styleDashed)
	g.vline(0, 2, 0, styleDotted)
	g.hline(0, 2, 2, styleThick)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	// (0,0) is a junction of two styles: light solid corner. (1,0) pure dashed, (0,1) pure dotted, (1,2) pure thick.
	if lines[0] != "┌╌╌" {
		t.Fatalf("row 0 = %q", lines[0])
	}
	if []rune(lines[1])[0] != '┊' {
		t.Fatalf("(0,1) = %q, want ┊", []rune(lines[1])[0])
	}
	if lines[2] != "└━━" {
		t.Fatalf("row 2 = %q", lines[2])
	}
}

func TestCharGrid_SolidPlusDashedFallsBackToLight(t *testing.T) {
	g := newCharGrid(3, 1)
	g.hline(0, 2, 0, styleSolid)
	g.hline(0, 2, 0, styleDashed)
	if got := g.String(); got != "───\n" {
		t.Fatalf("got %q", got)
	}
}

func TestCharGrid_ThickKeepsHeavyGlyphThroughCrossing(t *testing.T) {
	g := newCharGrid(3, 3)
	g.hline(0, 2, 1, styleThick)
	g.vline(0, 2, 1, styleSolid)
	g.setGlyph(1, 1, '┃') // crossing rule: the vertical wins the cell (Task 5 stamps this)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if lines[1] != "━┃━" {
		t.Fatalf("row 1 = %q", lines[1])
	}
}

func TestCharGrid_BoxFramesAndLabel(t *testing.T) {
	g := newCharGrid(7, 3)
	g.box(0, 0, 7, 3, []string{"hi"}, boxFrame{}, styleSolid)
	if got := g.String(); got != "┌─────┐\n│ hi  │\n└─────┘\n" {
		t.Fatalf("plain box:\n%s", got)
	}
	g = newCharGrid(7, 3)
	g.box(0, 0, 7, 3, nil, boxFrame{Rounded: true}, styleSolid)
	if got := g.String(); got != "╭─────╮\n│     │\n╰─────╯\n" {
		t.Fatalf("rounded box:\n%s", got)
	}
	g = newCharGrid(7, 3)
	g.box(0, 0, 7, 3, nil, boxFrame{Top: '═'}, styleSolid)
	if got := g.String(); got != "╒═════╕\n│     │\n└─────┘\n" {
		t.Fatalf("cylinder box:\n%s", got)
	}
}

func TestCharGrid_BoxLabelClipsAtBorders(t *testing.T) {
	g := newCharGrid(5, 3)
	g.box(0, 0, 5, 3, []string{"a", "b", "c", "d"}, boxFrame{}, styleSolid)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if len(lines) != 3 || lines[0] != "┌───┐" || lines[2] != "└───┘" {
		t.Fatalf("borders overwritten:\n%s", g.String())
	}
}

func TestCharGrid_FrameEmbedsTitleAndLetsWiresThrough(t *testing.T) {
	g := newCharGrid(9, 5)
	g.frame(0, 0, 9, 5, "T", 3, styleSolid)
	g.vline(0, 4, 6, styleSolid) // a wire crossing top and bottom sides
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if lines[0] != "┌─ T ─┬─┐" {
		t.Fatalf("top = %q", lines[0])
	}
	if lines[4] != "└─────┴─┘" {
		t.Fatalf("bottom = %q", lines[4])
	}
	if lines[2] != "│     │ │" {
		t.Fatalf("mid = %q", lines[2])
	}
}

// TestGrid_AMultiLineFrameTitle: a title broken at "\n" writes its first
// line on the frame's top side, as a one-line title is, and each further
// line on the row below the one before, inside the frame, from the same
// column, with a blank cell on each side (C13, S10 Text cells). A mark
// that opens a line is dropped, as on the top side; a line that would
// reach the bottom side is not written.
func TestGrid_AMultiLineFrameTitle(t *testing.T) {
	g := newCharGrid(14, 5)
	g.frame(0, 0, 14, 5, "Back\nend", 3, styleSolid)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	assert.Equal(t, "┌─ Back ─────┐", lines[0], "the first line on the top side")
	assert.Equal(t, "│  end       │", lines[1], "the second on the row below")
	assert.False(t, g.isEmpty(2, 1), "the blank before it is written")
	assert.False(t, g.isEmpty(6, 1), "the blank after it is written")
	assert.True(t, g.isEmpty(7, 1), "the cell past the blank stays empty")
	assert.Equal(t, "│            │", lines[2], "nothing more")

	g = newCharGrid(14, 4)
	g.frame(0, 0, 14, 4, "Back\ńend\nmore\nlost", 3, styleSolid)
	lines = strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	assert.Equal(t, []string{"┌─ Back ─────┐", "│  end       │", "│  more      │", "└────────────┘"}, lines,
		"a line-initial mark dropped; the fourth line would lie on the bottom side")
}

func TestCharGrid_FrameTruncatesTitleToRoomRightOfColumn(t *testing.T) {
	// at = 6 sits far right of a 12-wide frame; the room right of it is
	// 0 + 12 - 3 - 6 = 3 runes, so "ABCDEFGH" truncates to "ABC", written
	// " ABC " from column 5, leaving the frame's own "─" in column 10 and
	// the right corner "┐" in column 11.
	g := newCharGrid(12, 3)
	g.frame(0, 0, 12, 3, "ABCDEFGH", 6, styleSolid)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if lines[0] != "┌──── ABC ─┐" {
		t.Fatalf("top = %q", lines[0])
	}
}

func TestCharGrid_StringTrimsAndDropsBlankRows(t *testing.T) {
	g := newCharGrid(5, 4)
	g.setGlyph(1, 1, 'x')
	if got := g.String(); got != " x\n" {
		t.Fatalf("got %q", got)
	}
}

func TestCharGrid_IsEmptyAndGlyphAt(t *testing.T) {
	g := newCharGrid(3, 2)
	if !g.isEmpty(1, 1) {
		t.Fatal("fresh cell should be empty")
	}
	g.hline(0, 2, 0, styleSolid)
	if g.isEmpty(1, 0) {
		t.Fatal("a cell with line flags is not empty")
	}
	g.setGlyph(2, 1, 'z')
	if g.isEmpty(2, 1) || g.glyphAt(2, 1) != 'z' {
		t.Fatal("glyph cell should report its glyph and not be empty")
	}
	if g.glyphAt(9, 9) != 0 || g.isEmpty(9, 9) {
		t.Fatal("out of bounds: glyphAt 0, isEmpty false")
	}
}

// A wide rune takes its cell and a continuation cell to its right, which
// resolves to the same rune and prints nothing of its own.
func TestGrid_AWideRuneTakesTwoCells(t *testing.T) {
	g := newCharGrid(3, 1)
	if n := g.writeText(0, 0, "数a"); n != 3 {
		t.Fatalf("writeText took %d cells, want 3", n)
	}
	if got := g.String(); got != "数a\n" {
		t.Fatalf("got %q", got)
	}
	if g.runeAt(1, 0) != '数' || g.runeAt(2, 0) != 'a' {
		t.Fatalf("cells resolve to %q %q, want 数 a", g.runeAt(1, 0), g.runeAt(2, 0))
	}
	if g.isEmpty(1, 0) {
		t.Fatal("the continuation cell is occupied by its rune")
	}
	g.hline(0, 2, 0, styleSolid) // a line through the row leaves the rune whole
	if got := g.String(); got != "数a\n" {
		t.Fatalf("after a line through it: %q", got)
	}
	g = newCharGrid(3, 1)
	if n := g.writeText(2, 0, "数"); n != 2 {
		t.Fatalf("writeText took %d cells, want 2", n)
	}
	if g.glyphAt(2, 0) != ' ' {
		t.Fatalf("a wide rune whose right half leaves the grid is a space, got %q", g.glyphAt(2, 0))
	}
}

// Writing over either half of a wide rune clears the other half to a space.
func TestGrid_OverwritingHalfAWideRuneClearsTheOther(t *testing.T) {
	g := newCharGrid(2, 1)
	g.writeText(0, 0, "数")
	g.setGlyph(1, 0, 'x')
	if got := g.String(); got != " x\n" {
		t.Fatalf("over the right half: %q", got)
	}
	g = newCharGrid(3, 1)
	g.writeText(0, 0, "数b")
	g.setGlyph(0, 0, 'x')
	if got := g.String(); got != "x b\n" {
		t.Fatalf("over the left half: %q", got)
	}
	g = newCharGrid(4, 1)
	g.writeText(0, 0, "数据")
	g.writeText(1, 0, "库")
	if got := g.String(); got != " 库\n" {
		t.Fatalf("a wide rune over the halves of two: %q", got)
	}
}

// A zero-width rune belongs to the cell before it and prints right after
// that cell's glyph; writing over the cell drops it.
func TestGrid_AMarkFollowsItsCell(t *testing.T) {
	g := newCharGrid(2, 1)
	if n := g.writeText(0, 0, "e\u0301x"); n != 2 {
		t.Fatalf("writeText took %d cells, want 2", n)
	}
	if got := g.String(); got != "e\u0301x\n" {
		t.Fatalf("got %q", got)
	}
	g.setGlyph(0, 0, 'o')
	if got := g.String(); got != "ox\n" {
		t.Fatalf("the overwritten cell keeps its mark: %q", got)
	}
	g = newCharGrid(3, 1)
	g.writeText(0, 0, "数\u0301a")
	if got := g.String(); got != "数\u0301a\n" {
		t.Fatalf("a mark after a wide rune: %q", got)
	}
}

// A zero-width rune that opens a write has no cell before it in that
// write: it is dropped, never attached to the border beside it.
func TestGrid_ALineInitialMarkIsDropped(t *testing.T) {
	g := newCharGrid(3, 1)
	g.setGlyph(0, 0, '│')
	if n := g.writeText(1, 0, "\u0301a"); n != 1 {
		t.Fatalf("writeText took %d cells, want 1", n)
	}
	if got := g.String(); got != "│a\n" {
		t.Fatalf("got %q", got)
	}
}

// writeAround never splits a wide rune around a cell it skips: a rune
// whose second cell would take the skipped one goes on whole past it. A
// zero-width rune after a rune written past a skipped cell goes onto that
// rune's new cell, never onto the skipped glyph, and one after a rune that
// went off the grid is dropped with it.
func TestGrid_WriteAroundSkipsACellWhole(t *testing.T) {
	bar := func(g *charGrid) func(x, y int) bool {
		return func(x, y int) bool { return g.glyphAt(x, y) == '│' }
	}
	for _, tc := range []struct {
		name      string
		cols, bar int
		at        int
		s, want   string
	}{
		{"a wide rune's second cell", 6, 2, 1, "数a", "  │数a\n"},
		{"a wide rune's first cell", 6, 1, 1, "数a", " │数a\n"},
		{"a mark after a rune past the cell", 5, 1, 0, "ae\u0301", "a│e\u0301\n"},
		{"a mark after a rune off the grid", 3, 2, 1, "ab\u0301", " a│\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newCharGrid(tc.cols, 1)
			g.setGlyph(tc.bar, 0, '│')
			g.writeAround(tc.at, 0, tc.s, bar(g))
			assert.Equal(t, tc.want, g.String())
		})
	}
}

// Truncation never splits a wide rune: it stops before one that does not
// fit and pads with a space.
func TestGrid_TruncationNeverSplitsAWideRune(t *testing.T) {
	g := newCharGrid(5, 3)
	g.box(0, 0, 5, 3, []string{"数据库"}, boxFrame{}, styleSolid)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if lines[1] != "│数 │" {
		t.Fatalf("box row = %q", lines[1])
	}
	// the frame's title room right of column 6 is 3 cells, as in
	// TestCharGrid_FrameTruncatesTitleToRoomRightOfColumn
	g = newCharGrid(12, 3)
	g.frame(0, 0, 12, 3, "数据库服务", 6, styleSolid)
	lines = strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	if lines[0] != "┌──── 数  ─┐" {
		t.Fatalf("frame top = %q", lines[0])
	}
}

// A dashed box draws its sides with the dashed run's glyphs, its corners
// as a solid box's; a rounded one keeps its round corners, a cylinder its
// double cap, which has no dashed form, and a label sits as in a solid box.
func TestGrid_ADashedBox(t *testing.T) {
	g := newCharGrid(6, 3)
	g.box(0, 0, 6, 3, nil, boxFrame{}, styleDashed)
	assert.Equal(t, "┌╌╌╌╌┐\n╎    ╎\n└╌╌╌╌┘\n", g.String())

	g = newCharGrid(7, 3)
	g.box(0, 0, 7, 3, []string{"hi"}, boxFrame{Rounded: true}, styleDashed)
	assert.Equal(t, "╭╌╌╌╌╌╮\n╎ hi  ╎\n╰╌╌╌╌╌╯\n", g.String())

	g = newCharGrid(7, 3)
	g.box(0, 0, 7, 3, nil, boxFrame{Top: '═'}, styleDashed)
	assert.Equal(t, "╒═════╕\n╎     ╎\n└╌╌╌╌╌┘\n", g.String())
}

// A dashed frame draws its sides as dashed runs, its corners and title as
// a solid frame's; a solid wire through a side still makes a junction.
func TestGrid_ADashedFrame(t *testing.T) {
	g := newCharGrid(9, 5)
	g.frame(0, 0, 9, 5, "T", 3, styleDashed)
	g.vline(0, 4, 6, styleSolid)
	lines := strings.Split(strings.TrimRight(g.String(), "\n"), "\n")
	assert.Equal(t, []string{"┌╌ T ╌┬╌┐", "╎     │ ╎", "╎     │ ╎", "╎     │ ╎", "└╌╌╌╌╌┴╌┘"}, lines)
}
