package text

import (
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/cells"
)

// Direction flags per cell.
const (
	flagN uint8 = 1
	flagE uint8 = 2
	flagS uint8 = 4
	flagW uint8 = 8
)

// lineStyle bits. Solid claims its own bit so a cell shared by a solid run
// and a styled run has no pure-style entry and falls back to light solid.
type lineStyle uint8

const (
	styleDashed lineStyle = 1
	styleDotted lineStyle = 2
	styleThick  lineStyle = 4
	styleSolid  lineStyle = 8
)

// styledRuns maps a pure single style to its [horizontal, vertical] glyphs.
var styledRuns = map[lineStyle][2]rune{
	styleDashed: {'╌', '╎'},
	styleDotted: {'┈', '┊'},
	styleThick:  {'━', '┃'},
}

// lineChars is the junction table indexed by the NESW flag bitmask.
var lineChars = [16]rune{
	' ', '│', '─', '└', '│', '│', '┌', '├',
	'─', '┘', '─', '┴', '┐', '┤', '┬', '┼',
}

// boxFrame selects a node box's corner and top-edge decoration.
type boxFrame struct {
	Rounded bool
	Top     rune // 0 = '─'; '═' = cylinder cap
}

// cont is the glyph of the cell right of a wide rune, its continuation:
// the cell is occupied by that rune (runeAt), and render prints nothing
// for it, since the rune's own cell prints two terminal columns.
const cont rune = -1

// charGrid is a character grid with NESW line flags per cell, glyph
// overrides, and style bits. Lines OR their
// direction flags into cells so junctions and crossings resolve from the
// table; glyphs (borders, labels, arrowheads) always win over flags. Text
// takes cells by its terminal display width (writeText): a wide rune its
// own cell and a continuation cell (cont), a zero-width rune none, kept
// in marks on the cell before it.
type charGrid struct {
	cols, rows int
	flags      []uint8
	glyphs     []rune
	style      []uint8
	frames     []uint8        // per cell, the flags the group frames set, kept once they are drawn (keepFrames); nil before
	marks      map[int][]rune // per cell, the zero-width runes printed right after its glyph
}

func newCharGrid(cols, rows int) *charGrid {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	n := cols * rows
	return &charGrid{cols: cols, rows: rows, flags: make([]uint8, n), glyphs: make([]rune, n), style: make([]uint8, n)}
}

func (g *charGrid) idx(x, y int) (int, bool) {
	if x < 0 || y < 0 || x >= g.cols || y >= g.rows {
		return 0, false
	}
	return y*g.cols + x, true
}

// hline and vline OR line flags into cells and never change a glyph, so
// a line through either half of a wide rune leaves it whole: the
// continuation cell stays its rune's.
func (g *charGrid) hline(x1, x2, y int, st lineStyle) {
	lo, hi := x1, x2
	if lo > hi {
		lo, hi = hi, lo
	}
	for x := lo; x <= hi; x++ {
		i, ok := g.idx(x, y)
		if !ok {
			continue
		}
		var f uint8
		if x > lo {
			f |= flagW
		}
		if x < hi {
			f |= flagE
		}
		g.flags[i] |= f
		g.style[i] |= uint8(st)
	}
}

func (g *charGrid) vline(y1, y2, x int, st lineStyle) {
	lo, hi := y1, y2
	if lo > hi {
		lo, hi = hi, lo
	}
	for y := lo; y <= hi; y++ {
		i, ok := g.idx(x, y)
		if !ok {
			continue
		}
		var f uint8
		if y > lo {
			f |= flagN
		}
		if y < hi {
			f |= flagS
		}
		g.flags[i] |= f
		g.style[i] |= uint8(st)
	}
}

// setGlyph writes r, a rune one cell wide, into cell (x, y); text goes
// through writeText. The zero-width runes on the cell go, and when the
// cell held either half of a wide rune, the other half becomes a space.
func (g *charGrid) setGlyph(x, y int, r rune) {
	if i, ok := g.idx(x, y); ok {
		g.release(i)
		g.glyphs[i] = r
	}
}

// release readies cell i for a new glyph: it drops the zero-width runes
// on it, and clears the other half of a wide rune it holds half of to a
// space. A continuation never opens a row, and one always follows its
// rune, so the halves are i-1 and i, or i and i+1.
func (g *charGrid) release(i int) {
	delete(g.marks, i)
	switch {
	case g.glyphs[i] == cont:
		g.glyphs[i-1] = ' '
		delete(g.marks, i-1)
	case (i+1)%g.cols != 0 && g.glyphs[i+1] == cont:
		g.glyphs[i+1] = ' '
	}
}

// glyphAt is cell (x, y)'s glyph, 0 for none; a continuation cell's is
// its wide rune.
func (g *charGrid) glyphAt(x, y int) rune {
	if i, ok := g.idx(x, y); ok {
		return g.resolve(i)
	}
	return 0
}

// resolve is cell i's glyph, its wide rune's for a continuation cell.
func (g *charGrid) resolve(i int) rune {
	if g.glyphs[i] == cont {
		return g.glyphs[i-1]
	}
	return g.glyphs[i]
}

// isEmpty reports whether cell (x, y) is on the grid and holds no ink: a
// continuation cell holds its wide rune's.
func (g *charGrid) isEmpty(x, y int) bool {
	i, ok := g.idx(x, y)
	return ok && g.glyphs[i] == 0 && g.flags[i] == 0
}

// keepFrames records the flags the group frames have set, once they are
// drawn and before anything else is (frameSide).
func (g *charGrid) keepFrames() { g.frames = slices.Clone(g.flags) }

// frameSide reports whether the only ink in cell (x, y) is a group
// frame's vertical side, which crosses a label's row: no glyph, and the
// frame's own flags, north and south, with nothing drawn into the cell
// since (S10 Text cells). A continuation cell holds its wide rune, so it
// is never only a side.
func (g *charGrid) frameSide(x, y int) bool {
	i, ok := g.idx(x, y)
	return ok && g.frames != nil && g.glyphs[i] == 0 && g.frames[i] == flagN|flagS && g.flags[i] == flagN|flagS
}

// writeText writes s along row y from column x, each rune in as many
// cells as its display width (writeIn), and returns the cells s takes. A
// wide rune whose right half would leave the grid is a space.
func (g *charGrid) writeText(x, y int, s string) int {
	return g.writeIn(x, y, s, 0, g.cols-1)
}

// writeIn writes s along row y from column x into the columns lo to hi
// only. A rune takes as many cells as its display width: a wide rune its
// cell and a continuation cell. A rune with a cell outside lo to hi is
// not written, and its cells inside become spaces, so a wide rune is
// never split. A zero-width rune goes with the rune before it in s, onto
// that rune's cell; with none before it in s, or when that rune was not
// written, it is dropped. Returns the cells s takes from x.
func (g *charGrid) writeIn(x, y int, s string, lo, hi int) int {
	lo, hi = max(lo, 0), min(hi, g.cols-1)
	cx, base := x, -1 // base: the cell of the last rune written, -1 for none
	for _, r := range s {
		w := cells.RuneWidth(r)
		if w == 0 {
			if base >= 0 {
				if g.marks == nil {
					g.marks = map[int][]rune{}
				}
				g.marks[base] = append(g.marks[base], r)
			}
			continue
		}
		base = -1
		if i, ok := g.idx(cx, y); ok && cx >= lo && cx+w-1 <= hi {
			g.setGlyph(cx, y, r)
			if w == 2 {
				g.setGlyph(cx+1, y, cont)
			}
			base = i
		} else {
			for c := max(cx, lo); c <= min(cx+w-1, hi); c++ {
				g.setGlyph(c, y, ' ')
			}
		}
		cx += w
	}
	return cx - x
}

// writeAround writes s along row y from column x as writeText does, but
// around the cells skip reports: a rune whose cells would take one goes
// on in the next cells skip leaves free, so each of those cells keeps its
// ink and every rune of s is written, in order. A zero-width rune goes
// with the rune before it in s, onto that rune's cell. A rune with a cell
// off the grid is not written, and its cells on the grid become spaces.
// skip is never asked about a cell off the grid.
func (g *charGrid) writeAround(x, y int, s string, skip func(x, y int) bool) {
	taken := func(cx, w int) bool {
		for c := cx; c < cx+w; c++ {
			if _, ok := g.idx(c, y); ok && skip(c, y) {
				return true
			}
		}
		return false
	}
	cx, base := x, -1 // base: the cell of the last rune written, -1 for none
	for _, r := range s {
		w := cells.RuneWidth(r)
		if w == 0 {
			if base >= 0 {
				if g.marks == nil {
					g.marks = map[int][]rune{}
				}
				g.marks[base] = append(g.marks[base], r)
			}
			continue
		}
		for taken(cx, w) {
			cx++
		}
		base = -1
		if i, ok := g.idx(cx, y); ok && cx+w-1 < g.cols {
			g.setGlyph(cx, y, r)
			if w == 2 {
				g.setGlyph(cx+1, y, cont)
			}
			base = i
		} else {
			for c := max(cx, 0); c <= min(cx+w-1, g.cols-1); c++ {
				g.setGlyph(c, y, ' ')
			}
		}
		cx += w
	}
}

// fit cuts s to room cells when it is wider: it keeps the runes that end
// within room, so a wide rune is never split, and pads the cut with
// spaces to room cells.
func fit(s string, room int) string {
	if cells.Width(s) <= room {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		w := cells.RuneWidth(r)
		if n+w > room {
			break
		}
		b.WriteRune(r)
		n += w
	}
	return b.String() + strings.Repeat(" ", room-n)
}

// runeAt resolves one cell exactly as String does; a continuation cell
// resolves to its wide rune.
func (g *charGrid) runeAt(x, y int) rune {
	i, ok := g.idx(x, y)
	if !ok {
		return ' '
	}
	if r := g.resolve(i); r != 0 {
		return r
	}
	f := g.flags[i]
	ch := lineChars[f&15]
	if pair, styled := styledRuns[lineStyle(g.style[i])]; styled && f != 0 {
		if f&(flagN|flagS) == 0 {
			ch = pair[0]
		} else if f&(flagE|flagW) == 0 {
			ch = pair[1]
		}
	}
	return ch
}

// runGlyphs is the [horizontal, vertical] glyphs of a run in style st:
// its styledRuns pair, or the light solid lines for a style without one.
func runGlyphs(st lineStyle) (rune, rune) {
	if pair, ok := styledRuns[st]; ok {
		return pair[0], pair[1]
	}
	return '─', '│'
}

// box draws a filled node box: border glyphs by frame, its sides in style
// st (runGlyphs) and its corners and a cylinder's cap as frame sets them,
// interior cleared with spaces, label lines block-centered with row 1 as
// the ceiling so a too-tall block clips at the borders instead of
// overwriting them. Each line is centered by its display width, and one
// wider than the interior is cut to it (fit), never splitting a wide rune.
func (g *charGrid) box(x, y, w, h int, lines []string, frame boxFrame, st lineStyle) {
	tl, tr, bl, br := '┌', '┐', '└', '┘'
	horiz, vert := runGlyphs(st)
	top := horiz
	switch {
	case frame.Rounded:
		tl, tr, bl, br = '╭', '╮', '╰', '╯'
	case frame.Top == '═':
		tl, tr = '╒', '╕'
		top = '═'
	}
	right, bottom := x+w-1, y+h-1
	for cx := x; cx <= right; cx++ {
		for cy := y; cy <= bottom; cy++ {
			ch := ' '
			switch {
			case cx == x && cy == y:
				ch = tl
			case cx == right && cy == y:
				ch = tr
			case cx == x && cy == bottom:
				ch = bl
			case cx == right && cy == bottom:
				ch = br
			case cy == y:
				ch = top
			case cy == bottom:
				ch = horiz
			case cx == x || cx == right:
				ch = vert
			}
			g.setGlyph(cx, cy, ch)
		}
	}
	if len(lines) == 0 {
		return
	}
	startRow := y + max(1, (h-len(lines))/2)
	for li, line := range lines {
		row := startRow + li
		if row >= bottom {
			break
		}
		line = fit(line, max(0, w-2))
		g.writeText(x+max(1, (w-cells.Width(line))/2), row, line)
	}
}

// frame draws a group frame: sides as line flags in style st (so wires can
// punch through and resolve to junctions), corners and the embedded title
// as glyphs (which always win). The title's lines, broken at "\n", start in
// column at, the first on the top side and each further one on the row
// below the one before, inside the frame (C13), each with a blank on
// either side and a zero-width rune that opens it dropped (cells.TrimMarks)
// rather than put on the blank; a blank line writes nothing, and a line
// that would reach the bottom side is not written. Each line is truncated
// to the room right of its column, in cells and never splitting a wide
// rune (fit), so it stops two columns short of the right border
// regardless of at; for the default column (three columns in) that is the
// frame's own width minus six. The rest of the interior is untouched.
func (g *charGrid) frame(x, y, w, h int, title string, at int, st lineStyle) {
	right, bottom := x+w-1, y+h-1
	g.hline(x, right, y, st)
	g.hline(x, right, bottom, st)
	g.vline(y, bottom, x, st)
	g.vline(y, bottom, right, st)
	g.setGlyph(x, y, '┌')
	g.setGlyph(right, y, '┐')
	g.setGlyph(x, bottom, '└')
	g.setGlyph(right, bottom, '┘')
	if title == "" {
		return
	}
	for i, line := range strings.Split(title, "\n") {
		row := y + i
		if i > 0 && row >= bottom {
			break
		}
		if line = cells.TrimMarks(line); line != "" {
			g.writeText(at-1, row, " "+fit(line, max(0, x+w-3-at))+" ")
		}
	}
}

// String resolves every cell (glyph wins, then junction table, then styled
// substitute for pure runs), each followed by its zero-width runes and a
// continuation cell printing nothing, right-trims rows, drops leading and
// trailing blank rows, and ends with exactly one newline.
func (g *charGrid) String() string {
	art, _ := g.render()
	return art
}

// render is String plus the number of leading blank rows it dropped, so a
// caller can map art rows back to grid rows.
func (g *charGrid) render() (string, int) {
	lines := make([]string, 0, g.rows)
	for y := 0; y < g.rows; y++ {
		var sb strings.Builder
		for x := 0; x < g.cols; x++ {
			i := y*g.cols + x
			if g.glyphs[i] == cont {
				continue
			}
			sb.WriteRune(g.runeAt(x, y))
			for _, m := range g.marks[i] {
				sb.WriteRune(m)
			}
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	dropped := 0
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
		dropped++
	}
	if len(lines) == 0 {
		return "", dropped
	}
	return strings.Join(lines, "\n") + "\n", dropped
}
