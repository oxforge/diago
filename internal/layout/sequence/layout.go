// Package sequence implements the timeline layout engine for sequence diagrams.
// The layout is a strict vertical timeline: actors are positioned left-to-right,
// interactions are spaced top-to-bottom in declaration order.
package sequence

import (
	"math"
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// LayoutFonts holds the font family and sizes used during sequence diagram layout.
type LayoutFonts struct {
	Family        string
	HeaderSize    float64
	LabelSize     float64
	FragLabelSize float64
}

// LayoutOptions parameterizes LayoutWithOptions.
type LayoutOptions struct {
	// InactiveInteractions marks interactions (by index) that keep their
	// row but neither open nor close an activation bar: a diff render's
	// removed messages. nil, or shorter than the list, means all active.
	InactiveInteractions []bool
}

// LayoutWithProfile computes the positions for all actors, interactions,
// activation boxes, and fragments in a sequence diagram under the given
// Profile. It is LayoutWithOptions with no options. The diagram's Width and
// Height are NormalizeSequenceWithProfile's, which callers run next.
func LayoutWithProfile(diagram model.SequenceDiagram, p Profile) *model.PositionedSequence {
	return LayoutWithOptions(diagram, p, LayoutOptions{})
}

// LayoutWithOptions is LayoutWithProfile with an activation mask.
func LayoutWithOptions(diagram model.SequenceDiagram, p Profile, opts LayoutOptions) *model.PositionedSequence {
	if len(diagram.Actors) == 0 {
		return &model.PositionedSequence{}
	}

	actorIndex := make(map[string]int, len(diagram.Actors))
	for i, a := range diagram.Actors {
		actorIndex[a.ID] = i
	}
	notes := measureNotes(diagram.Interactions, actorIndex, p)
	plans := planFragments(diagram.Fragments, diagram.Interactions, actorIndex, p)

	// 1. Position actors.
	posActors, centerX, maxHeaderH := layoutActors(diagram, actorIndex, plans, notes, p)

	// 2. Position the steps vertically: route the messages, place the notes.
	posInteractions, interactionY := layoutInteractions(diagram, actorIndex, centerX, maxHeaderH, notes, p)

	// 3. Compute activation boxes (if enabled).
	var posActivations []model.PositionedActivation
	if diagram.Activations {
		posActivations = computeActivations(diagram.Interactions, interactionY, notes, actorIndex, posActors, p, opts.InactiveInteractions)
	}

	// 4. Compute fragment bounds.
	posFragments := computeFragments(plans, diagram.Interactions, notes, interactionY, actorIndex, centerX, posActors, p)

	// 5. End the lifelines.
	setLineBottoms(diagram, posActors, posFragments, interactionY, maxHeaderH, notes, p)

	return &model.PositionedSequence{
		Title:        diagram.Title,
		Actors:       posActors,
		Interactions: posInteractions,
		Fragments:    posFragments,
		Activations:  posActivations,
	}
}

type actorSize struct {
	w, h float64
}

// layoutActors computes the header box sizes and X-coordinates for each
// actor: far enough apart for their boxes, the labels of their messages
// (SQ2.2), their notes (SQ3.4) and the fragment headers (plans), which
// reach past the notes in their ranges (SQ3.5). An actor-kind header is as
// wide as a participant's box with its label, and its own height is its
// figure's, the gap and its label block's (SQ4); every header takes the
// tallest one's height (SQ2.1).
func layoutActors(
	diagram model.SequenceDiagram,
	actorIndex map[string]int,
	plans []fragmentPlan,
	notes []noteSize,
	p Profile,
) ([]model.PositionedActor, []float64, float64) {
	sizes := make([]actorSize, len(diagram.Actors))
	maxHeaderH := 0.0
	for i, a := range diagram.Actors {
		tw, th := p.MeasureText(a.Label, p.Fonts.HeaderSize, p.Fonts.Family)
		w := tw + p.ActorPaddingX*2
		h := th + p.ActorPaddingY*2
		if w < p.ActorMinWidth {
			w = p.ActorMinWidth
		}
		if h < p.ActorMinHeight {
			h = p.ActorMinHeight
		}
		if a.Kind == model.ActorActor {
			h = p.FigureHeight + p.FigureGap + th
		}
		// In text mode, the box is centered on the lifeline (BoxX = centerX -
		// w/2), so w must be an even number of cells or the half-width would
		// land off-grid and drag centerX, which the text profile keeps on a
		// cell boundary, off-grid too.
		if p.TextMode() {
			evenCell := 2 * p.CellW
			w = math.Ceil(w/evenCell) * evenCell
		}
		sizes[i] = actorSize{w, h}
		if h > maxHeaderH {
			maxHeaderH = h
		}
	}

	centerX := make([]float64, len(diagram.Actors))
	centerX[0] = p.LeftMargin + sizes[0].w/2

	for i := 1; i < len(diagram.Actors); i++ {
		minGap := (sizes[i-1].w+sizes[i].w)/2.0 + p.ActorBoxGap
		if minGap < p.ActorSpacing {
			minGap = p.ActorSpacing
		}
		centerX[i] = centerX[i-1] + minGap
	}

	maxLabelW := make([]float64, len(diagram.Actors))
	// selfNeed[i] is the room a self-message on actor i takes to its right:
	// its loop, the label beside it and the actor padding before the next
	// lifeline.
	selfNeed := make([]float64, len(diagram.Actors))
	for _, it := range diagram.Interactions {
		if it.IsNote() {
			continue
		}
		if it.From == it.To {
			i := actorIndex[it.From]
			if need := selfMessageRight(it, 0, p) + p.ActorPaddingX; need > selfNeed[i] {
				selfNeed[i] = need
			}
			continue
		}
		fi, ti := actorIndex[it.From], actorIndex[it.To]
		if fi > ti {
			fi, ti = ti, fi
		}
		lw, _ := p.MeasureText(it.Label, p.Fonts.LabelSize, p.Fonts.Family)
		if ti == fi+1 && lw > maxLabelW[fi] {
			maxLabelW[fi] = lw
		}
	}

	for i := 1; i < len(diagram.Actors); i++ {
		neededForLabel := maxLabelW[i-1] + p.ActorPaddingX*2
		minCenter := centerX[i-1] + math.Max(neededForLabel, selfNeed[i-1])
		if centerX[i] < minCenter {
			diff := minCenter - centerX[i]
			for j := i; j < len(diagram.Actors); j++ {
				centerX[j] += diff
			}
		}
	}

	// A message across several actors needs its label's room, its widest
	// line plus the padding on either side (SQ2.2). On screen the room lies
	// between its own lifelines, the shortfall going into the span's last
	// gap; in text it lies in its label gap, between its to actor and the
	// next actor toward its from actor, so no line crosses a lifeline.
	for _, it := range diagram.Interactions {
		fi, ti := actorIndex[it.From], actorIndex[it.To]
		lo, hi := min(fi, ti), max(fi, ti)
		if it.IsNote() || hi-lo < 2 {
			continue
		}
		if p.TextMode() {
			lo, hi = ti-1, ti
			if ti < fi {
				lo, hi = ti, ti+1
			}
		}
		lw, _ := p.MeasureText(it.Label, p.Fonts.LabelSize, p.Fonts.Family)
		if short := centerX[lo] + lw + p.ActorPaddingX*2 - centerX[hi]; short > 0 {
			for j := hi; j < len(centerX); j++ {
				centerX[j] += short
			}
		}
	}

	spaceForNotes(diagram.Interactions, notes, actorIndex, centerX, p)

	boxW := make([]float64, len(sizes))
	for i, sz := range sizes {
		boxW[i] = sz.w
	}
	spaceForFragmentHeaders(plans, diagram.Interactions, notes, actorIndex, boxW, centerX, p)

	actorBoxY := p.TopMargin
	posActors := make([]model.PositionedActor, len(diagram.Actors))
	for i, a := range diagram.Actors {
		bw := sizes[i].w
		bh := maxHeaderH
		bx := centerX[i] - bw/2
		posActors[i] = model.PositionedActor{
			ID:      a.ID,
			Label:   a.Label,
			BoxX:    bx,
			BoxY:    actorBoxY,
			BoxW:    bw,
			BoxH:    bh,
			LineX:   centerX[i],
			LineTop: actorBoxY + bh,
			Kind:    a.Kind,
			Color:   a.Color,
		}
	}

	return posActors, centerX, maxHeaderH
}

// layoutInteractions computes the vertical positions of the steps and
// the point coordinates of the messages, and places the notes (SQ3.2,
// SQ3.3): a note's box takes its own row, its top at its step's Y, and the
// next step lies InteractionSpacingY below the note's bottom.
func layoutInteractions(
	diagram model.SequenceDiagram,
	actorIndex map[string]int,
	centerX []float64,
	maxHeaderH float64,
	notes []noteSize,
	p Profile,
) ([]model.PositionedInteraction, []float64) {
	// fragmentSectionStarts counts the sections that start at each
	// interaction, over every fragment: each one draws its own header row
	// (a frame top or a divider) above that message, so frames opening on
	// the same message each reserve their room.
	fragmentSectionStarts := make(map[int]int)
	// guardRooms sums, at each interaction, the further room the guards of
	// several lines of the sections starting there take below their lines
	// (guardRoom).
	guardRooms := make(map[int]float64)
	// fragmentEnds counts the fragments whose last section ends at each
	// interaction: every one of them closes a frame below that message, and
	// nested frames close on successive rows.
	fragmentEnds := make(map[int]int)
	for _, f := range diagram.Fragments {
		for _, sec := range f.Sections {
			fragmentSectionStarts[sec.Start]++
			guardRooms[sec.Start] += guardRoom(sec.Label, p)
		}
		if len(f.Sections) > 0 {
			fragmentEnds[f.Sections[len(f.Sections)-1].End]++
		}
	}

	// A message whose label block reaches past a one-line label's moves
	// down by its reach above, and the next one by its reach below, so
	// every block keeps the clearance one-line labels keep (SQ2.2). A
	// section's first message moves down by the further lines of its
	// guard, and its line stays (SQ2.3).
	firstInteractionY := p.TopMargin + maxHeaderH + p.InteractionSpacingY
	interactionY := make([]float64, len(diagram.Interactions))
	currentY := firstInteractionY
	for i, it := range diagram.Interactions {
		above, below := stepReach(it, p)
		currentY += float64(fragmentSectionStarts[i]) * p.FragmentHeaderHeight
		currentY += guardRooms[i]
		currentY += above
		interactionY[i] = currentY
		switch {
		case it.IsNote():
			currentY += noteDepth(notes[i], p) + p.InteractionSpacingY
		case it.From == it.To:
			currentY += p.SelfLoopHeight + p.InteractionSpacingY
		default:
			currentY += p.InteractionSpacingY
		}
		currentY += below
		currentY += float64(fragmentEnds[i]) * p.FragmentFooterHeight
	}

	posInteractions := make([]model.PositionedInteraction, len(diagram.Interactions))
	for i, it := range diagram.Interactions {
		y := interactionY[i]
		if it.IsNote() {
			x0, x1 := noteBox(it, notes[i], actorIndex, centerX, p)
			posInteractions[i] = model.PositionedInteraction{
				Y:      y,
				Note:   it.Note,
				Actors: slices.Clone(it.Actors),
				Place:  it.Place,
				NoteX:  x0,
				NoteY:  y,
				NoteW:  x1 - x0,
				NoteH:  notes[i].h,
			}
			continue
		}
		fromIdx := actorIndex[it.From]
		toIdx := actorIndex[it.To]
		fromX := centerX[fromIdx]
		toX := centerX[toIdx]

		pi := model.PositionedInteraction{
			From:  it.From,
			To:    it.To,
			Label: it.Label,
			Style: it.Style,
			Y:     y,
			Color: it.Color,
		}

		if it.From == it.To {
			pi.IsSelf = true
			lx := centerX[fromIdx]
			pi.SelfPoints = []model.Point{
				{X: lx, Y: y},
				{X: lx + p.SelfLoopWidth, Y: y},
				{X: lx + p.SelfLoopWidth, Y: y + p.SelfLoopHeight},
				{X: lx, Y: y + p.SelfLoopHeight},
			}
			pi.FromX = lx
			pi.ToX = lx
		} else {
			pi.IsSelf = false
			pi.FromX = fromX
			pi.ToX = toX
		}

		posInteractions[i] = pi
	}

	return posInteractions, interactionY
}

// setLineBottoms ends every lifeline BottomMargin below the lowest of the
// last step (its loop's bottom for a self-message, the note's bottom for a
// note, and the reach of a message's label block below a one-line
// label's; the first step's row when there is none) and every fragment's
// frame.
func setLineBottoms(
	diagram model.SequenceDiagram,
	posActors []model.PositionedActor,
	posFragments []model.PositionedFragment,
	interactionY []float64,
	maxHeaderH float64,
	notes []noteSize,
	p Profile,
) {
	firstInteractionY := p.TopMargin + maxHeaderH + p.InteractionSpacingY
	maxY := firstInteractionY
	if n := len(interactionY); n > 0 {
		lastIt := diagram.Interactions[n-1]
		maxY = stepBottom(lastIt, interactionY[n-1], notes[n-1], p)
		_, below := stepReach(lastIt, p)
		maxY += below
	}

	for _, pf := range posFragments {
		bottom := pf.Y + pf.Height
		if bottom > maxY {
			maxY = bottom
		}
	}

	lineBottom := maxY + p.BottomMargin
	for i := range posActors {
		posActors[i].LineBottom = lineBottom
	}
}

// stepBottom is the bottom of step it at y, its size sz for a note: a
// message's Y, a self-message's loop's bottom, a note's bottom (noteDepth,
// SQ3.2).
func stepBottom(it model.Interaction, y float64, sz noteSize, p Profile) float64 {
	switch {
	case it.IsNote():
		return y + noteDepth(sz, p)
	case it.From == it.To:
		return y + p.SelfLoopHeight
	}
	return y
}

// labelReach is how far a message's label block reaches above and below
// the block a one-line label makes in its place (SQ2.2): on screen the
// block is centered on its arrow (a self-message's on its loop's middle),
// so half its extra height each way; in text art one row per extra line,
// the extra line of an even count above the wire row. Both are zero for a
// one-line label.
func labelReach(label string, p Profile) (above, below float64) {
	extra := strings.Count(label, "\n")
	if extra == 0 {
		return 0, 0
	}
	if p.TextMode() {
		return float64((extra+1)/2) * p.CellH, float64(extra/2) * p.CellH
	}
	first, _, _ := strings.Cut(label, "\n")
	_, h := p.MeasureText(label, p.Fonts.LabelSize, p.Fonts.Family)
	_, one := p.MeasureText(first, p.Fonts.LabelSize, p.Fonts.Family)
	return (h - one) / 2, (h - one) / 2
}
