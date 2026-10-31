package text

import (
	"math"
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
// (C14.4) for edges[e] at the first candidate box, its widest line's
// display width by one row per line, whose every row fits (rowFits:
// empty, with one cell of slack each side) and that a reader takes for
// that edge's (readBlock), sweeping outward from seed, the box's top-left
// cell. Beside a vertical wire: at the seed's row and then a row up and
// down at a time, at the seed's column, nudged along the row, then on the
// wire's other side. Along a horizontal wire, the rows counted from the
// wire's, whatever the block's height: above it, the block's last row
// next to the wire, then below it, its first row next to the wire, then
// one row farther out on each side, each row sliding along the wire.
// The edge's polyline decides whether the wire runs vertical or
// horizontal near seed. Returns false when no candidate fits and reads as
// the edge's (the caller then reports the text as dropped, never drawn
// over ink nor beside another edge's wire, S10 Text cells).
func placeText(g *charGrid, edges []cellEdge, e int, seed cellPoint, text string) bool {
	pts := edges[e].pts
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
			if at := (cellPoint{seed.x + dx, y}); fits(at.x, at.y) && readBlock(edges, e, at, text).beside() {
				writeBlock(g, at, text)
				return true
			}
		}
	}
	return false
}

// cellRect is a block of cells: columns x to x+w-1 of rows y to y+h-1.
type cellRect struct{ x, y, w, h int }

// lineCells is the cells the lines of text written from at take
// (writeBlock): each line's on its own row, as wide as its display width
// and centered in the block's width with half the slack, rounded down, on
// its left; a blank line has none. With no line of any width, the whole
// block.
func lineCells(at cellPoint, text string) []cellRect {
	w, rows := cells.Block(text)
	var out []cellRect
	for dy, l := range strings.Split(text, "\n") {
		if n := cells.Width(l); n > 0 {
			out = append(out, cellRect{at.x + (w-n)/2, at.y + dy, n, 1})
		}
	}
	if len(out) == 0 {
		out = append(out, cellRect{at.x, at.y, w, rows})
	}
	return out
}

// runCells is the cells a wire's run from a to b is drawn in
// (drawEdgeRuns), the one cell a when b is a.
func runCells(a, b cellPoint) cellRect {
	x, y := min(a.x, b.x), min(a.y, b.y)
	return cellRect{x, y, max(a.x, b.x) - x + 1, max(a.y, b.y) - y + 1}
}

// blanks is how many blank columns and rows lie between the cells a and
// b, 0 where they touch or overlap.
func blanks(a, b cellRect) (dc, dr int) {
	return max(a.x-(b.x+b.w), b.x-(a.x+a.w), 0), max(a.y-(b.y+b.h), b.y-(a.y+a.h), 0)
}

// reading is how a reader takes a block of text for an edge's (S10 Text
// cells): own and other are the squares of the text distance,
// hypot(dc, 2·dr) with dc and dr the blank columns and rows between them
// (a row is twice as tall as a column is wide), from the cells of the
// block's lines to the edge's wire and to the nearest other edge's,
// math.MaxInt when there is none; near is whether a cell of a line lies
// within two cells of the edge's wire, a blank column and a blank row
// between them at most.
type reading struct {
	own, other int
	near       bool
}

// beside reports whether the block reads as its edge's: its own wire
// within two cells of it, and no other edge's wire strictly nearer to it
// (text has no own-wire slack: a tie reads as its own).
func (r reading) beside() bool { return r.near && r.own <= r.other }

// readBlock reads the block of text written from at for edges[e] against
// the cells every edge's wire is drawn in: each run of its polyline, or
// the one cell of a wire collapsed to it (drawGapCell).
func readBlock(edges []cellEdge, e int, at cellPoint, text string) reading {
	ls := lineCells(at, text)
	r := reading{own: math.MaxInt, other: math.MaxInt}
	for j, ce := range edges {
		first := 1 // the end of the first run
		if len(ce.pts) == 1 {
			first = 0
		}
		for k := first; k < len(ce.pts); k++ {
			run := runCells(ce.pts[max(k-1, 0)], ce.pts[k])
			for _, l := range ls {
				dc, dr := blanks(l, run)
				d := dc*dc + 4*dr*dr
				if j != e {
					r.other = min(r.other, d)
					continue
				}
				r.own = min(r.own, d)
				r.near = r.near || dc <= 1 && dr <= 1
			}
		}
	}
	return r
}

// placeLabel draws the edge-name label of edges[e]: at its box when the
// labels stage resolved it, else on the ladder from its box.
func placeLabel(g *charGrid, edges []cellEdge, e int) bool {
	ce := edges[e]
	if ce.labelAt == nil || len(ce.pts) < 2 {
		return false
	}
	if !ce.unresolved {
		return drawAt(g, *ce.labelAt, ce.label)
	}
	return placeText(g, edges, e, *ce.labelAt, ce.label)
}

// placeCard draws a cardinality of edges[e]: at its box when the labels
// stage resolved it, else on the ladder from its box.
func placeCard(g *charGrid, edges []cellEdge, e int, c *cellCard) bool {
	if !c.unresolved {
		return drawAt(g, c.at, c.text)
	}
	return placeText(g, edges, e, c.at, c.text)
}
