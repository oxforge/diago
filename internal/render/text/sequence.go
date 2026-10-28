package text

import (
	"sort"
	"strings"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/model"
)

// RenderSequence converts a text-profile PositionedSequence into text art.
// Every endpoint tied to an actor resolves through one shared, once-rounded
// column per actor (colOf), never through a rounded FromX/ToX.
func RenderSequence(ps *model.PositionedSequence, showActivations bool) Result {
	return RenderSequenceWithOptions(ps, showActivations, nil)
}

// RenderSequenceWithOptions is RenderSequence with opts; a nil opts is
// RenderSequence.
func RenderSequenceWithOptions(ps *model.PositionedSequence, showActivations bool, opts *Options) Result {
	if opts == nil {
		opts = &Options{}
	}
	cols := px2col(ps.Width) + 1
	rows := px2row(ps.Height) + 1
	// The footer boxes are a text-only feature: make room for them below
	// the lifelines.
	for _, a := range ps.Actors {
		if r := px2row(a.LineBottom+a.BoxH) + 1; r > rows {
			rows = r
		}
	}
	g := newCharGrid(cols, rows)
	if len(ps.Actors) == 0 {
		return Result{Art: g.String()}
	}

	colOf := make(map[string]int, len(ps.Actors))
	for _, a := range ps.Actors {
		colOf[a.ID] = px2col(a.LineX)
	}

	// 1. Lifelines.
	for _, a := range ps.Actors {
		g.vline(px2row(a.LineTop), px2row(a.LineBottom)-1, colOf[a.ID], styleOf(opts.RemovedActors, a.ID, styleSolid))
	}

	// 2. Activation bars, every depth in its lifeline's column: text art
	// has no half cells (SQ5.3).
	active := map[string]map[int]bool{}
	if showActivations {
		for _, act := range ps.Activations {
			col := colOf[act.ActorID]
			rowsOf := active[act.ActorID]
			if rowsOf == nil {
				rowsOf = map[int]bool{}
				active[act.ActorID] = rowsOf
			}
			for y := px2row(act.Y); y <= px2row(act.Y+act.Height)-1; y++ {
				g.setGlyph(col, y, '┃')
				rowsOf[y] = true
			}
		}
	}

	// 3. Fragments, outer first.
	frags := make([]model.PositionedFragment, len(ps.Fragments))
	copy(frags, ps.Fragments)
	sort.SliceStable(frags, func(i, j int) bool { return frags[i].Width*frags[i].Height > frags[j].Width*frags[j].Height })
	for _, f := range frags {
		drawFragment(g, f, colOf)
	}

	// 4. Messages and notes, a note over the lifelines and bars it covers.
	for i, m := range ps.Interactions {
		if m.IsNote() {
			drawNote(g, m, opts.RemovedMessages[i])
			continue
		}
		drawMessage(g, m, colOf, active, opts.RemovedMessages[i])
	}

	// 5. Actor headers top and bottom, last so they win, each label's
	// lines broken at "\n" (SQ2.1): a box, or an actor-kind header's
	// figure (SQ4.2, SQ4.3), which has no border for a removed actor to
	// dash.
	for _, a := range ps.Actors {
		w := px2col(a.BoxX+a.BoxW) - px2col(a.BoxX)
		h := px2row(a.BoxY+a.BoxH) - px2row(a.BoxY)
		left := colOf[a.ID] - w/2
		lines := strings.Split(a.Label, "\n")
		if a.Kind == model.ActorActor {
			drawFigure(g, colOf[a.ID], w, px2row(a.BoxY)+h-len(stickFigure)-len(lines), lines, false)
			drawFigure(g, colOf[a.ID], w, px2row(a.LineBottom), lines, true)
			continue
		}
		st := styleOf(opts.RemovedActors, a.ID, styleSolid)
		g.box(left, px2row(a.BoxY), w, h, lines, boxFrame{}, st)
		g.box(left, px2row(a.LineBottom), w, h, lines, boxFrame{}, st)
	}

	art, top := g.render()
	titledArt, titleLines := withTitle(art, ps.Title)
	return Result{Art: titledArt, TopRow: top - titleLines}
}

// stickFigure is an actor-kind header's figure in text art, row by row,
// its middle column on the lifeline (SQ4.2).
var stickFigure = [...]string{" o ", `/|\`, `/ \`}

// drawFigure paints an actor-kind header or footer from row top: the
// figure's three rows on column col, then the label's lines, or for a
// footer the lines first and the figure, upright, under them (SQ4.3).
// Each line, cut to the header's w columns less one on either side, is
// centered on the figure's axis by display width: its middle cell, the
// right-hand one of the two middle cells for an even width, on column col
// (SQ4.2). The header's spare rows, above a header's figure and below a
// footer's, stay as they are.
func drawFigure(g *charGrid, col, w, top int, lines []string, footer bool) {
	figTop, labelTop := top, top+len(stickFigure)
	if footer {
		figTop, labelTop = top+len(lines), top
	}
	for i, row := range stickFigure {
		g.writeText(col-1, figTop+i, row)
	}
	for i, line := range lines {
		line = fit(line, max(0, w-2))
		g.writeText(col-cells.Width(line)/2, labelTop+i, line)
	}
}

// drawFragment paints the double-line frame, ╪ at every lifeline on frame
// and divider rows, the dividers, and the header rows: ══ type [guard] ══
// from the top-left corner and ╌╌ [guard] ╌╌ from each divider's left end,
// written over any lifeline they cross.
func drawFragment(g *charGrid, f model.PositionedFragment, colOf map[string]int) {
	// The frame's top row is the row above the first message (f.Y sits one
	// row above it); the bottom edge f.Y+f.Height is one row below the last
	// message, so the closing line is drawn ON that row (inclusive), never
	// through the message.
	x, y := px2col(f.X), px2row(f.Y)
	w := px2col(f.X+f.Width) - x
	right, bottom := x+w-1, px2row(f.Y+f.Height)
	for cx := x; cx <= right; cx++ {
		g.setGlyph(cx, y, '═')
		g.setGlyph(cx, bottom, '═')
	}
	for cy := y + 1; cy < bottom; cy++ {
		g.setGlyph(x, cy, '║')
		g.setGlyph(right, cy, '║')
	}
	g.setGlyph(x, y, '╔')
	g.setGlyph(right, y, '╗')
	g.setGlyph(x, bottom, '╚')
	g.setGlyph(right, bottom, '╝')

	var pierce []int
	for _, c := range colOf {
		if c > x && c < right {
			pierce = append(pierce, c)
		}
	}
	pierceRow := func(row int) {
		for _, c := range pierce {
			g.setGlyph(c, row, '╪')
		}
	}
	// The guards drop a zero-width rune that opens them (cells.TrimMarks),
	// which the bracket before them would take. header writes a header's
	// first row (model.FragmentHeader, model.FragmentGuard) on row after
	// FragmentHeaderMargin border runes, then that many more, never past
	// the frame's right side: a run wider than the room is cut to it in
	// cells, never splitting a wide rune (fit). Each further row of a guard
	// of several lines goes on a row of its own below, from the column of
	// the first line's text: its text alone, without the blanks that end
	// it, so it writes over the lifelines and activation bars its text
	// crosses and no others, a blank line over none, and stops short of
	// the right side (SQ2.3). A zero-width rune that opens it is dropped
	// (writeIn), as nothing in the row comes before it.
	header := func(row int, border rune, rows []string, lead string) {
		run := strings.Repeat(string(border), model.FragmentHeaderMargin) + rows[0] +
			strings.Repeat(string(border), model.FragmentHeaderMargin)
		g.writeText(x+1, row, fit(run, max(0, right-x-1)))
		col := x + 1 + model.FragmentHeaderMargin + cells.Width(lead)
		for i, line := range rows[1:] {
			g.writeIn(col, row+1+i, strings.TrimRight(line, " "), x+1, right-1)
		}
	}

	pierceRow(y)
	pierceRow(bottom)
	first := ""
	if len(f.Sections) > 0 {
		first = cells.TrimMarks(f.Sections[0].Label)
	}
	rows, lead := model.FragmentHeader(f.Type, first)
	header(y, '═', rows, lead)
	for _, s := range f.Sections[min(1, len(f.Sections)):] {
		row := px2row(s.Y)
		g.setGlyph(x, row, '╟')
		g.setGlyph(right, row, '╢')
		for cx := x + 1; cx < right; cx++ {
			g.setGlyph(cx, row, '╌')
		}
		pierceRow(row)
		if label := cells.TrimMarks(s.Label); label != "" {
			rows, lead := model.FragmentGuard(label)
			header(row, '╌', rows, lead)
		}
	}
}

// drawNote paints a note (SQ3.6) at its layout box: rounded corners ╭╮╰╯
// joined by ─ and │, dashed sides for a removed note, the interior
// cleared over the lifelines and activation bars it covers, and its
// text's lines, broken at "\n", each without the zero-width runes that
// open it (cells.TrimMarks), one row each between the border rows,
// centered by display width as an actor's label is in its box.
func drawNote(g *charGrid, n model.PositionedInteraction, removed bool) {
	left, top := px2col(n.NoteX), px2row(n.NoteY)
	w, h := px2col(n.NoteX+n.NoteW)-left, px2row(n.NoteY+n.NoteH)-top
	lines := strings.Split(n.Note, "\n")
	for i := range lines {
		lines[i] = cells.TrimMarks(lines[i])
	}
	st := styleSolid
	if removed {
		st = styleDashed
	}
	g.box(left, top, w, h, lines, boxFrame{Rounded: true}, st)
}

// drawMessage paints one message: a run between the two columns, dashed
// for a dashed message and for a removed one whatever its style, a head at
// the destination, a ┠/┨ departure when leaving an active bar, a ╂ on
// each bar it crosses between its two actors (SQ5.3), and the label's
// lines (labelBlock), each centered by its display width in the
// message's label gap (labelGap), which the layout keeps wide enough for
// them: the line on the wire row written over the wire between a blank on
// each side, the others on the rows above and below it. A self-message's
// lines go right of its loop after a blank, centered on its middle row. A
// zero-width rune that opens a line is dropped (cells.TrimMarks), not put
// on the blank before it. Every line is written around a lifeline, an
// activation bar or a frame's side it still meets on a layout that left it
// no room (upright, writeAround), so the glyph stays and no letter is lost
// (SQ2.2).
func drawMessage(g *charGrid, m model.PositionedInteraction, colOf map[string]int, active map[string]map[int]bool, removed bool) {
	filled := m.Style != model.InteractionAsync
	st := styleSolid
	if m.Style == model.InteractionDashed || removed {
		st = styleDashed
	}
	if m.IsSelf && len(m.SelfPoints) == 4 {
		col := colOf[m.From]
		yTop, yBottom := px2row(m.SelfPoints[0].Y), px2row(m.SelfPoints[2].Y)
		xRight := px2col(m.SelfPoints[1].X)
		g.hline(col, xRight, yTop, st)
		g.vline(yTop, yBottom, xRight, st)
		g.hline(xRight, col, yBottom, st)
		if filled {
			g.setGlyph(col, yBottom, '◄')
		} else {
			g.setGlyph(col, yBottom, '◁')
		}
		top, lines := labelBlock(m.Label, (yTop+yBottom)/2)
		for i, line := range lines {
			if line != "" {
				g.writeAround(xRight+1, top+i, " "+line, g.upright)
			}
		}
		return
	}
	fromCol, toCol := colOf[m.From], colOf[m.To]
	y := px2row(m.Y)
	g.hline(fromCol, toCol, y, st)
	dir := 1
	if toCol < fromCol {
		dir = -1
	}
	switch {
	case filled && dir == 1:
		g.setGlyph(toCol, y, '►')
	case filled:
		g.setGlyph(toCol, y, '◄')
	case dir == 1:
		g.setGlyph(toCol, y, '▷')
	default:
		g.setGlyph(toCol, y, '◁')
	}
	if active[m.From][y] {
		if dir == 1 {
			g.setGlyph(fromCol, y, '┠')
		} else {
			g.setGlyph(fromCol, y, '┨')
		}
	}
	// a bar the wire crosses between its two actors shows the crossing,
	// as a lifeline with no bar shows ┼ (SQ5.3)
	for id, c := range colOf {
		if (c-fromCol)*(c-toCol) < 0 && active[id][y] {
			g.setGlyph(c, y, '╂')
		}
	}
	lo, hi := labelGap(fromCol, toCol, colOf)
	top, lines := labelBlock(m.Label, y)
	for i, line := range lines {
		if line == "" {
			continue
		}
		if top+i == y {
			line = " " + line + " "
		}
		// the wire's ends, the source junction and the head, are on their
		// lifelines, so the line keeps them too
		g.writeAround(max(0, (lo+hi)/2-cells.Width(line)/2), top+i, line, g.upright)
	}
}

// labelGap is the columns of the two lifelines around a straight
// message's label gap (SQ2.2), the lower first: its to actor's and the
// nearest one toward its from actor, the from actor's own when no
// lifeline lies between them.
func labelGap(fromCol, toCol int, colOf map[string]int) (lo, hi int) {
	near := fromCol
	for _, c := range colOf {
		if (c-near)*(c-toCol) < 0 { // c lies strictly between near and to
			near = c
		}
	}
	return min(near, toCol), max(near, toCol)
}

// upright reports whether cell (x, y) holds a lifeline, an activation bar
// or a frame's side, which a label line keeps (SQ2.2): ink running north
// or south, whatever glyph covers it there (a bar, a head, a junction, a
// letter), or the frame's double-line border, which is drawn in glyphs
// only.
func (g *charGrid) upright(x, y int) bool {
	i, ok := g.idx(x, y)
	if !ok {
		return false
	}
	if g.flags[i]&(flagN|flagS) != 0 {
		return true
	}
	switch g.resolve(i) {
	case '║', '╟', '╢', '╔', '╗', '╚', '╝':
		return true
	}
	return false
}

// labelBlock is a message label's lines, broken at "\n", each without the
// zero-width runes that open it (cells.TrimMarks), and the row of the
// first: one row each, centered on row mid, the extra line of an even
// count above it (SQ2.2). A blank line keeps its row and draws nothing.
func labelBlock(label string, mid int) (top int, lines []string) {
	lines = strings.Split(label, "\n")
	for i := range lines {
		lines[i] = cells.TrimMarks(lines[i])
	}
	return mid - len(lines)/2, lines
}
