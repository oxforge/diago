package sequence

import (
	"math"

	"github.com/oxforge/diago/internal/model"
)

// noteSize is a note's text block and its box before placement (SQ3.1).
// It is zero for a message.
type noteSize struct {
	textW, textH float64 // the text block
	w, h         float64 // the box
}

// measureNotes sizes every note of the timeline, index-parallel to
// interactions: its text block at the label size, NotePaddingX on either
// side and NotePaddingY above and below. Over one actor in text art its
// width rounds up to an even number of cells, so it centers on the
// lifeline as a header box does (SQ3.3).
func measureNotes(interactions []model.Interaction, actorIndex map[string]int, p Profile) []noteSize {
	sizes := make([]noteSize, len(interactions))
	for i, it := range interactions {
		if !it.IsNote() {
			continue
		}
		tw, th := p.MeasureText(it.Note, p.Fonts.LabelSize, p.Fonts.Family)
		sz := noteSize{textW: tw, textH: th, w: tw + 2*p.NotePaddingX, h: th + 2*p.NotePaddingY}
		if lo, hi := noteSpan(it, actorIndex); p.TextMode() && it.Place == model.NoteOver && lo == hi {
			evenCell := 2 * p.CellW
			sz.w = math.Ceil(sz.w/evenCell) * evenCell
		}
		sizes[i] = sz
	}
	return sizes
}

// noteSpan is the indexes of a note's leftmost and rightmost actors, the
// same one for a note on one actor.
func noteSpan(it model.Interaction, actorIndex map[string]int) (lo, hi int) {
	if len(it.Actors) == 0 {
		return 0, 0
	}
	lo, hi = actorIndex[it.Actors[0]], actorIndex[it.Actors[0]]
	for _, id := range it.Actors[1:] {
		lo, hi = min(lo, actorIndex[id]), max(hi, actorIndex[id])
	}
	return lo, hi
}

// noteReach is how far a note's box reaches left of its leftmost actor's
// lifeline and right of its rightmost one's, negative for a side that lies
// beyond the lifeline (SQ3.3): over one actor half its width each way,
// over two NotePaddingX past either lifeline, left of an actor its whole
// width and NoteGap to the left, right of one the same to the right.
func noteReach(it model.Interaction, sz noteSize, lo, hi int, p Profile) (left, right float64) {
	switch {
	case it.Place == model.NoteLeft:
		return p.NoteGap + sz.w, -p.NoteGap
	case it.Place == model.NoteRight:
		return -p.NoteGap, p.NoteGap + sz.w
	case lo != hi:
		return p.NotePaddingX, p.NotePaddingX
	}
	return sz.w / 2, sz.w / 2
}

// noteBox is a note's box across the lifelines at centerX: its left and
// right sides.
func noteBox(it model.Interaction, sz noteSize, actorIndex map[string]int, centerX []float64, p Profile) (x0, x1 float64) {
	lo, hi := noteSpan(it, actorIndex)
	left, right := noteReach(it, sz, lo, hi, p)
	return centerX[lo] - left, centerX[hi] + right
}

// noteDepth is how far below its step's Y a note's bottom lies (SQ3.2):
// its box's bottom side on screen, the top of its bottom row, its ╰╯
// border, in text art, as a self-message loop's bottom is its bottom row.
func noteDepth(sz noteSize, p Profile) float64 {
	if p.TextMode() {
		return sz.h - p.CellH
	}
	return sz.h
}

// stepReach is labelReach for a step: a message's label block's, none for
// a note, whose text its box holds.
func stepReach(it model.Interaction, p Profile) (above, below float64) {
	if it.IsNote() {
		return 0, 0
	}
	return labelReach(it.Label, p)
}

// spaceForNotes moves actors right until every note has its room (SQ3.4):
// every lifeline that does not run under a note's box lies at least
// NoteGap beyond the box's nearer side, the gap between that lifeline and
// the nearest of the note's actors growing, and an over note's two
// lifelines lie at least its text block's width apart, the shortfall in
// the rightmost gap of their span. Every shift moves an actor and every
// actor right of it, so no gap shrinks. A left note on the first actor and
// a right note on the last move no actor; the bounds take them.
func spaceForNotes(interactions []model.Interaction, notes []noteSize, actorIndex map[string]int, centerX []float64, p Profile) {
	shift := func(from int, short float64) {
		if short <= 0 {
			return
		}
		for j := from; j < len(centerX); j++ {
			centerX[j] += short
		}
	}
	for i, it := range interactions {
		if !it.IsNote() {
			continue
		}
		lo, hi := noteSpan(it, actorIndex)
		left, right := noteReach(it, notes[i], lo, hi, p)
		if lo > 0 {
			shift(lo, centerX[lo-1]+p.NoteGap+left-centerX[lo])
		}
		if lo != hi {
			shift(hi, centerX[lo]+notes[i].textW-centerX[hi])
		}
		if hi+1 < len(centerX) {
			shift(hi+1, centerX[hi]+right+p.NoteGap-centerX[hi+1])
		}
	}
}
