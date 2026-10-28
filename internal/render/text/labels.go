package text

import (
	"strings"

	"github.com/oxforge/diago/internal/cells"
)

// writeBlock writes a label's or a cardinality's text in its box from at,
// as the block of lines its "\n" break it into, a blank line included
// (S10 Text cells): one row per line from the box's top row, each line
// centered in the box's width (cells.Block) with half the slack, rounded
// down, on its left, the slack written as blanks, so that the whole box is
// the block's (C14.5). A line's text writes over a group frame's side; a
// blank keeps the side there, pinned as the cell's glyph, so the cell is
// still the box's (fill). A zero-width rune that opens a line is dropped
// (cells.TrimMarks): the blank before the line would carry it.
func writeBlock(g *charGrid, at cellPoint, text string) {
	w, _ := cells.Block(text)
	for dy, l := range strings.Split(text, "\n") {
		y, slack := at.y+dy, w-cells.Width(l)
		fill(g, at.x, y, slack/2)
		g.writeText(at.x+slack/2, y, cells.TrimMarks(l))
		fill(g, at.x+w-(slack-slack/2), y, slack-slack/2)
	}
}

// fill writes n blank cells along row y from column x, a label's slack: a
// blank cell, or the glyph of a group frame's side the cell holds alone
// (frameSide), which the blank keeps and which no other label may then
// replace.
func fill(g *charGrid, x, y, n int) {
	for i := range n {
		if g.frameSide(x+i, y) {
			g.setGlyph(x+i, y, g.runeAt(x+i, y))
			continue
		}
		g.setGlyph(x+i, y, ' ')
	}
}

// drawAt writes a block of lines in its box from at, the box the labels
// stage resolved for it (S10 Text cells): its widest line's display width
// by one row per line, the cells a shorter line leaves blank included
// (C14.5), when every cell of the box is on the grid and empty or holds
// only a group frame's side, which the block replaces. Returns false,
// drawing nothing, otherwise: the caller reports the text as dropped,
// never drawn over other ink nor moved.
func drawAt(g *charGrid, at cellPoint, text string) bool {
	w, rows := cells.Block(text)
	for dy := range rows {
		for i := range w {
			if !g.isEmpty(at.x+i, at.y+dy) && !g.frameSide(at.x+i, at.y+dy) {
				return false
			}
		}
	}
	writeBlock(g, at, text)
	return true
}

// rowFits reports whether the n cells from (x, y) along row y are on the
// grid and empty, and so are the cell before and the cell after them
// where they are on the grid (one cell of slack each side).
func rowFits(g *charGrid, x, y, n int) bool {
	for i := -1; i <= n; i++ {
		cx := x + i
		offGrid := cx < 0 || cx >= g.cols || y < 0 || y >= g.rows
		// The text's own cells (0..n-1) must be on-grid and empty. A
		// slack cell (i == -1 or i == n) that falls off the grid has no
		// ink to collide with, so it trivially satisfies the slack
		// requirement instead of blocking placement outright.
		if i >= 0 && i < n {
			if offGrid || !g.isEmpty(cx, y) {
				return false
			}
			continue
		}
		if offGrid {
			continue
		}
		if !g.isEmpty(cx, y) {
			return false
		}
	}
	return true
}

// placeText writes a block of lines the labels stage left unresolved
// (C14.4) at the first candidate box, its widest line's display width by
// one row per line, whose every row fits (rowFits: empty, with one cell
// of slack each side), sweeping outward from seed, the box's top-left
// cell. Beside a vertical wire: at the seed's row and then a row up and
// down at a time, at the seed's column, nudged along the row, then on the
// wire's other side. Along a horizontal wire, the rows counted from the
// wire's, whatever the block's height: above it, the block's last row
// next to the wire, then below it, its first row next to the wire, then
// one row farther out on each side, each row sliding along the wire.
// pts is the edge's polyline, used to decide whether the wire runs
// vertical or horizontal near seed. Returns false when no candidate fits
// (the caller then reports the text as dropped, never drawn over ink).
func placeText(g *charGrid, pts []cellPoint, seed cellPoint, text string) bool {
	n, rows := cells.Block(text)
	fits := func(x, y int) bool {
		for dy := range rows {
			if !rowFits(g, x, y+dy, n) {
				return false
			}
		}
		return true
	}
	// Is the wire near the seed vertical or horizontal? It is horizontal
	// when one of its runs lies in a row of the box under some of its
	// cells, the wire's row; vertical otherwise.
	vertical, wireRow := true, 0
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if a.y == b.y && a.y >= seed.y && a.y < seed.y+rows && min(a.x, b.x) < seed.x+n && max(a.x, b.x) >= seed.x {
			vertical, wireRow = false, a.y
			break
		}
	}
	var dxs, tops []int // the columns from the seed's and the top rows tried
	if vertical {
		// at the seed, nudge along the row, then mirror to the wire's other
		// side (the seed is the resolver's left edge, normally already clear)
		dxs = []int{0, 1, -1, 2, -2, 3, -3, -(n + 2), -(n + 3), -(n + 4)}
		for _, dy := range []int{0, -1, 1, -2, 2, -3, 3} {
			tops = append(tops, seed.y+dy)
		}
	} else {
		// above the wire, its last row next to it, then below, its first
		// row next to it, a row farther out each time, sliding along it
		dxs = []int{0, 1, -1, 2, -2, 3, -3, 4, -4}
		for k := range 2 {
			tops = append(tops, wireRow-rows-k, wireRow+1+k)
		}
	}
	for _, y := range tops {
		for _, dx := range dxs {
			if x := seed.x + dx; fits(x, y) {
				writeBlock(g, cellPoint{x, y}, text)
				return true
			}
		}
	}
	return false
}

// placeLabel draws the edge-name label: at its box when the labels stage
// resolved it, else on the ladder from its box.
func placeLabel(g *charGrid, ce cellEdge) bool {
	if ce.labelAt == nil || len(ce.pts) < 2 {
		return false
	}
	if !ce.unresolved {
		return drawAt(g, *ce.labelAt, ce.label)
	}
	return placeText(g, ce.pts, *ce.labelAt, ce.label)
}

// placeCard draws a cardinality: at its box when the labels stage resolved
// it, else on the ladder from its box.
func placeCard(g *charGrid, ce cellEdge, c *cellCard) bool {
	if !c.unresolved {
		return drawAt(g, c.at, c.text)
	}
	return placeText(g, ce.pts, c.at, c.text)
}
