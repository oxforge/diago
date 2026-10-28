package text

import (
	"strings"

	"github.com/oxforge/diago/internal/cells"
)

// block is a label's or a cardinality's text as the lines its "\n" break
// it into, a blank line included: one row each in its box (S10 Text
// cells).
func block(text string) []string { return strings.Split(text, "\n") }

// blockWidth is the width of the box a block of lines is drawn in, its
// widest line's display width.
func blockWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, cells.Width(l))
	}
	return w
}

// writeBlock writes a block of lines in its box from at: one row per line
// from the box's top row, each line centered in the box's width with half
// the slack, rounded down, on its left, the slack written as blanks, so
// that the whole box is the block's (S10 Text cells, C14.5). A zero-width
// rune that opens a line is dropped (cells.TrimMarks): the blank before
// the line would carry it.
func writeBlock(g *charGrid, at cellPoint, lines []string) {
	w := blockWidth(lines)
	for dy, l := range lines {
		slack := w - cells.Width(l)
		g.writeText(at.x, at.y+dy, strings.Repeat(" ", slack/2)+cells.TrimMarks(l)+strings.Repeat(" ", slack-slack/2))
	}
}

// drawAt writes a block of lines in its box from at, the box the labels
// stage resolved for it (S10 Text cells): its widest line's display width
// by one row per line, the cells a shorter line leaves blank included
// (C14.5), when every cell of the box is on the grid and empty or holds
// only a group frame's side, which the block replaces. Returns false,
// drawing nothing, otherwise: the caller reports the text as dropped,
// never drawn over other ink nor moved.
func drawAt(g *charGrid, at cellPoint, lines []string) bool {
	w := blockWidth(lines)
	for dy := range lines {
		for i := range w {
			if !g.isEmpty(at.x+i, at.y+dy) && !g.frameSide(at.x+i, at.y+dy) {
				return false
			}
		}
	}
	writeBlock(g, at, lines)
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
// cell: beside the wire first, sliding along it, then the mirrored side.
// pts is the edge's polyline, used to decide whether the wire runs
// vertical or horizontal near seed. Returns false when no candidate fits
// (the caller then reports the text as dropped, never drawn over ink).
func placeText(g *charGrid, pts []cellPoint, seed cellPoint, lines []string) bool {
	n, rows := blockWidth(lines), len(lines)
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
	// cells; vertical otherwise.
	vertical := true
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if a.y == b.y && a.y >= seed.y && a.y < seed.y+rows && min(a.x, b.x) < seed.x+n && max(a.x, b.x) >= seed.x {
			vertical = false
			break
		}
	}
	base := seed
	var dxs, dys []int
	if vertical {
		// at the seed, nudge along the row, then mirror to the wire's other
		// side (the seed is the resolver's left edge, normally already clear)
		dxs = []int{0, 1, -1, 2, -2, 3, -3, -(n + 2), -(n + 3), -(n + 4)}
		dys = []int{0, -1, 1, -2, 2, -3, 3}
	} else {
		// above the wire, slide along it, then mirror below
		dxs = []int{0, 1, -1, 2, -2, 3, -3, 4, -4}
		dys = []int{-1, 1, -2, 2}
	}
	for _, dy := range dys {
		for _, dx := range dxs {
			x, y := base.x+dx, base.y+dy
			if fits(x, y) {
				writeBlock(g, cellPoint{x, y}, lines)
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
		return drawAt(g, *ce.labelAt, block(ce.label))
	}
	return placeText(g, ce.pts, *ce.labelAt, block(ce.label))
}

// placeCard draws a cardinality: at its box when the labels stage resolved
// it, else on the ladder from its box.
func placeCard(g *charGrid, ce cellEdge, c *cellCard) bool {
	if !c.unresolved {
		return drawAt(g, c.at, block(c.text))
	}
	return placeText(g, ce.pts, c.at, block(c.text))
}
