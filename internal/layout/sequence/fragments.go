package sequence

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// fragmentPlan is the part of a fragment's geometry that needs no position:
// its message range, its actor span, the sizes of its header and the
// fragments it contains.
type fragmentPlan struct {
	origIdx     int
	frag        model.Fragment
	first, last int // the interaction range across all sections
	// leftIdx and rightIdx are the leftmost and rightmost actors the frame
	// spans: "over", every actor a message or a note in its range touches
	// (SQ3.5), and the span of every fragment it contains.
	leftIdx, rightIdx int
	tabW, tabH        float64   // the operator tab; zero in text art
	guardW            []float64 // each section's guard ("[label]") width; zero without a label and in text art
	// headerW is the widest header row: the tab, then the first guard
	// after FragmentGuardGap, or a later guard after FragmentGuardGap from
	// the frame's left side. Zero in text art, which writes its header on
	// the frame's rows.
	headerW float64
	// textW is, in text art, the narrowest frame its header rows fit
	// (textFrameWidth).
	textW float64
	inner []int // the plans (indexes into the plan list) this one contains
}

// planFragments plans every fragment with sections and actors, smallest
// message range first, so a plan's inner fragments precede it.
//
// A fragment contains every smaller one whose range shares a message with
// its own. The sort is by range length, ties by declaration order with the
// later-declared fragment first, so of two frames of equal length (the same
// range, or overlapping ranges) the later-declared one is the inner one, as
// an importer that lists blocks by their opening line writes them.
func planFragments(fragments []model.Fragment, interactions []model.Interaction, actorIndex map[string]int, p Profile) []fragmentPlan {
	plans := make([]fragmentPlan, 0, len(fragments))
	for i, f := range fragments {
		if len(f.Sections) == 0 || len(f.Over) == 0 {
			continue
		}
		pl := fragmentPlan{origIdx: i, frag: f, first: f.Sections[0].Start, last: f.Sections[0].End}
		for _, sec := range f.Sections[1:] {
			pl.first, pl.last = min(pl.first, sec.Start), max(pl.last, sec.End)
		}
		plans = append(plans, pl)
	}
	sort.SliceStable(plans, func(i, j int) bool {
		si, sj := plans[i].last-plans[i].first, plans[j].last-plans[j].first
		if si != sj {
			return si < sj
		}
		return plans[i].origIdx > plans[j].origIdx
	})

	for i := range plans {
		pl := &plans[i]
		f := pl.frag

		// The actor span: "over", widened to every actor a message or a
		// note in the range touches, so no message runs out of its frame,
		// and to every inner frame's span.
		pl.leftIdx, pl.rightIdx = actorIndex[f.Over[0]], actorIndex[f.Over[0]]
		widen := func(idx int) {
			pl.leftIdx, pl.rightIdx = min(pl.leftIdx, idx), max(pl.rightIdx, idx)
		}
		for _, id := range f.Over {
			widen(actorIndex[id])
		}
		for k := pl.first; k <= pl.last; k++ {
			if it := interactions[k]; it.IsNote() {
				lo, hi := noteSpan(it, actorIndex)
				widen(lo)
				widen(hi)
				continue
			}
			widen(actorIndex[interactions[k].From])
			widen(actorIndex[interactions[k].To])
		}
		for j := range i {
			if in := plans[j]; in.last >= pl.first && in.first <= pl.last {
				pl.inner = append(pl.inner, j)
				widen(in.leftIdx)
				widen(in.rightIdx)
			}
		}

		// The header. On screen the tab and each guard are measured; text
		// art writes its own on the frame's rows (textFrameWidth).
		pl.guardW = make([]float64, len(f.Sections))
		if p.TextMode() {
			pl.textW = textFrameWidth(f, p)
		} else {
			ow, oh := p.MeasureText(f.Type.String(), p.Fonts.FragLabelSize, p.Fonts.Family)
			pl.tabW = ow + 2*p.FragmentTabPadX + p.FragmentTabCut
			pl.tabH = oh + 2*p.FragmentTabPadY
			for k, sec := range f.Sections {
				row := 0.0
				if k == 0 {
					row = pl.tabW
				}
				if sec.Label != "" {
					pl.guardW[k], _ = p.MeasureText("["+sec.Label+"]", p.Fonts.FragLabelSize, p.Fonts.Family)
					row += p.FragmentGuardGap + pl.guardW[k]
				}
				pl.headerW = max(pl.headerW, row)
			}
		}
	}
	return plans
}

// textFrameWidth is the narrowest frame text art fits its header rows in:
// both corners, FragmentHeaderMargin border runes on each side, and the
// widest header row, the top row's (model.FragmentHeader) or a later
// guard's (model.FragmentGuard), or a further row of a guard of several
// lines, which starts in the column of its first line's text (SQ2.3).
func textFrameWidth(f model.Fragment, p Profile) float64 {
	widest := func(rows []string, lead string) float64 {
		indent, _ := p.MeasureText(lead, p.Fonts.FragLabelSize, p.Fonts.Family)
		w := 0.0
		for i, row := range rows {
			rw, _ := p.MeasureText(row, p.Fonts.FragLabelSize, p.Fonts.Family)
			if i > 0 {
				rw += indent
			}
			w = max(w, rw)
		}
		return w
	}
	first := ""
	if len(f.Sections) > 0 {
		first = f.Sections[0].Label
	}
	w := widest(model.FragmentHeader(f.Type, first))
	for _, sec := range f.Sections[min(1, len(f.Sections)):] {
		if sec.Label != "" {
			w = max(w, widest(model.FragmentGuard(sec.Label)))
		}
	}
	return w + 2*(1+model.FragmentHeaderMargin)*p.CellW
}

// frameClearance is the least distance between a frame's side and a
// lifeline: on screen FragmentPaddingX and half an activation bar, in text
// art three cells, so two blank columns lie between them.
func frameClearance(p Profile) float64 {
	if p.TextMode() {
		return 3 * p.CellW
	}
	return p.FragmentPaddingX + p.ActivationWidth/2
}

// sideWidth is how far left of a frame's right edge its right side is
// drawn: text art draws it in the cell left of the edge.
func sideWidth(p Profile) float64 {
	if p.TextMode() {
		return p.CellW
	}
	return 0
}

// clearRightOfLifelines moves a text frame's right edge right a cell at a
// time until its right side, drawn in the cell left of the edge, keeps
// frameClearance from every lifeline, passing one that is in the way.
func clearRightOfLifelines(rightEdge float64, centerX []float64, p Profile) float64 {
	clear := frameClearance(p)
	for slices.ContainsFunc(centerX, func(c float64) bool { return math.Abs(c-(rightEdge-sideWidth(p))) < clear }) {
		rightEdge += p.CellW
	}
	return rightEdge
}

// headerRoom is how far below a frame's line (its top, or a divider) an
// inner frame opening there starts: the frame's header row and a gap on
// screen, one row in text art; the further lines of a guard of several
// lines take their room below that (guardRoom).
func (pl fragmentPlan) headerRoom(p Profile) float64 {
	return max(p.FragmentPaddingY, pl.tabH+p.FragmentGuardGap)
}

// guardRoom is how much further below its line a section's content starts
// for a guard of several lines than for a one-line guard (SQ2.3): its
// block's height past its first line's, one line height per extra line on
// screen, one row per extra line in text art. Zero for a guard of one line
// or none.
func guardRoom(label string, p Profile) float64 {
	first, _, multi := strings.Cut(label, "\n")
	if !multi {
		return 0
	}
	_, h := p.MeasureText(label, p.Fonts.FragLabelSize, p.Fonts.Family)
	_, one := p.MeasureText(first, p.Fonts.FragLabelSize, p.Fonts.Family)
	return h - one
}

// spaceForFragmentHeaders moves actors right until every frame's sides keep
// frameClearance from the lifelines beside its span, which the frame does
// not cover: its left side out in the gutter its header rows need left of
// its leftmost lifeline on screen, and past the box of a note on that
// lifeline, its right side out past the self-message loops and labels and
// the note boxes in its range (SQ3.5). Text art has no gutter, and a
// header wider than the span moves the frame's right side instead
// (computeFragments). In text art every shift is whole cells.
func spaceForFragmentHeaders(plans []fragmentPlan, interactions []model.Interaction, notes []noteSize, actorIndex map[string]int, boxW, centerX []float64, p Profile) {
	if len(centerX) < 2 {
		return
	}
	clearance := frameClearance(p)

	// leftExt is how far a frame's left side reaches left of its leftmost
	// lifeline, as computeFragments places it once no frame crosses the
	// lifeline left of its span; needLeft is the room an actor needs from
	// its left neighbor's lifeline for the frames it starts. A note on a
	// lifeline right of the leftmost one lies right of it (SQ3.4), so only
	// the notes on the leftmost one reach past it.
	leftExt := make([]float64, len(plans))
	needLeft := make([]float64, len(centerX))
	for i, pl := range plans {
		e := max(boxW[pl.leftIdx]/2+p.FragmentPaddingX, p.FragmentLifelineInset)
		if pl.headerW > 0 {
			e = max(e, p.SectionLabelPadding+pl.headerW)
		}
		for _, j := range pl.inner {
			if plans[j].leftIdx == pl.leftIdx {
				e = max(e, leftExt[j]+p.FragmentPaddingX)
			}
		}
		for k := pl.first; k <= pl.last; k++ {
			if it := interactions[k]; it.IsNote() {
				if lo, hi := noteSpan(it, actorIndex); lo == pl.leftIdx {
					left, _ := noteReach(it, notes[k], lo, hi, p)
					e = max(e, left+p.FragmentPaddingX)
				}
			}
		}
		leftExt[i] = e
		needLeft[pl.leftIdx] = max(needLeft[pl.leftIdx], e+clearance)
	}

	// rightEdge is a frame's right side as computeFragments places it; it
	// reads only the lifelines up to the frame's rightmost one.
	// Memoized per plan: every call comes after the lifelines up to the
	// frame's rightmost one are final, so the value never changes, and a
	// chain of nested frames costs one pass instead of a call per path.
	rightMemo := make([]float64, len(plans))
	rightDone := make([]bool, len(plans))
	var rightEdge func(i int) float64
	rightEdge = func(i int) float64 {
		if rightDone[i] {
			return rightMemo[i]
		}
		pl := plans[i]
		r := centerX[pl.rightIdx] + boxW[pl.rightIdx]/2 + p.FragmentPaddingX
		for k := pl.first; k <= pl.last; k++ {
			switch it := interactions[k]; {
			case it.IsNote():
				_, x1 := noteBox(it, notes[k], actorIndex, centerX, p)
				r = max(r, x1+p.FragmentPaddingX)
			case it.From == it.To:
				r = max(r, selfMessageRight(it, centerX[actorIndex[it.From]], p)+p.FragmentPaddingX)
			}
		}
		for _, j := range pl.inner {
			r = max(r, rightEdge(j)+p.FragmentPaddingX)
		}
		rightMemo[i], rightDone[i] = r, true
		return r
	}

	// Left to right, so every lifeline a frame's right side depends on is
	// final by the time its right neighbor is placed.
	for a := 1; a < len(centerX); a++ {
		need := needLeft[a]
		for i, pl := range plans {
			if pl.rightIdx == a-1 {
				need = max(need, rightEdge(i)-sideWidth(p)+clearance-centerX[a-1])
			}
		}
		if gap := centerX[a] - centerX[a-1]; gap < need {
			shift := need - gap
			if p.TextMode() {
				shift = math.Ceil(shift/p.CellW) * p.CellW
			}
			for j := a; j < len(centerX); j++ {
				centerX[j] += shift
			}
		}
	}
}

// computeFragments positions the planned fragments and returns them in
// declaration order (layout rule SQ1). A frame spans its plan's actors and
// the self-message loops and labels and the note boxes in its range, the
// frame's padding past each (SQ3.5), runs from SectionTopInset above its
// first step to FragmentPaddingY below its last (below that message's
// loop, or that note's bottom), both further by the reach of a multi-line
// label's block (labelReach), and contains its inner frames,
// which the plans list before it. On screen its header sits in the gutter
// left of its leftmost lifeline, which spaceForFragmentHeaders made room
// for; text art writes the header on the frame's rows and leaves the tab
// and guard fields zero.
//
// Precondition: every section's Start and End is a valid index into
// interactionY, which schema validation guarantees (schema.ParseSequence).
func computeFragments(
	plans []fragmentPlan,
	interactions []model.Interaction,
	notes []noteSize,
	interactionY []float64,
	actorIndex map[string]int,
	centerX []float64,
	posActors []model.PositionedActor,
	p Profile,
) []model.PositionedFragment {
	if len(plans) == 0 {
		return nil
	}

	placed := make([]model.PositionedFragment, len(plans))
	for i, pl := range plans {
		f := pl.frag

		leftEdge := min(posActors[pl.leftIdx].BoxX-p.FragmentPaddingX, centerX[pl.leftIdx]-p.FragmentLifelineInset)
		if pl.headerW > 0 {
			leftEdge = min(leftEdge, centerX[pl.leftIdx]-p.SectionLabelPadding-pl.headerW)
		}
		rightEdge := posActors[pl.rightIdx].BoxX + posActors[pl.rightIdx].BoxW + p.FragmentPaddingX
		for k := pl.first; k <= pl.last; k++ {
			switch it := interactions[k]; {
			case it.IsNote():
				x0, x1 := noteBox(it, notes[k], actorIndex, centerX, p)
				leftEdge = min(leftEdge, x0-p.FragmentPaddingX)
				rightEdge = max(rightEdge, x1+p.FragmentPaddingX)
			case it.From == it.To:
				rightEdge = max(rightEdge, selfMessageRight(it, centerX[actorIndex[it.From]], p)+p.FragmentPaddingX)
			}
		}

		// A section's line sits SectionTopInset above its first message's
		// row, and the bottom FragmentPaddingY below the last one's, each
		// further by the reach of that message's label block past a
		// one-line label's (SQ2.2), and a line further by the room its
		// guard's further lines take below it (SQ2.3).
		lineAbove := func(k int) float64 {
			above, _ := stepReach(interactions[k], p)
			return interactionY[k] - p.SectionTopInset - above
		}
		guards := make([]float64, len(f.Sections))
		for k, sec := range f.Sections {
			guards[k] = guardRoom(sec.Label, p)
		}
		topY := lineAbove(pl.first) - guards[0]
		last := interactions[pl.last]
		_, below := stepReach(last, p)
		bottomY := interactionY[pl.last] + p.FragmentPaddingY + below
		switch {
		case last.IsNote():
			bottomY += noteDepth(notes[pl.last], p)
		case last.From == last.To:
			bottomY += p.SelfLoopHeight
		}
		lineY := make([]float64, len(f.Sections))
		for k, sec := range f.Sections {
			lineY[k] = lineAbove(sec.Start) - guards[k]
		}

		// Contain the inner frames. Above one, the line it opens under (the
		// top, or a divider starting on the same message) keeps this
		// frame's header row, and its guard's further lines, clear of it.
		room := pl.headerRoom(p)
		for _, j := range pl.inner {
			ib := placed[j]
			leftEdge = min(leftEdge, ib.X-p.FragmentPaddingX)
			rightEdge = max(rightEdge, ib.X+ib.Width+p.FragmentPaddingX)
			topY = min(topY, ib.Y-room-guards[0])
			bottomY = max(bottomY, ib.Y+ib.Height+p.FragmentPaddingY)
			for k := 1; k < len(f.Sections); k++ {
				if f.Sections[k].Start == plans[j].first {
					lineY[k] = min(lineY[k], ib.Y-room-guards[k])
				}
			}
		}
		lineY[0] = topY

		// Text art: the frame is as wide as its header rows, and its right
		// side keeps frameClearance from every lifeline, passing one in its
		// way (layout rule SQ1); spaceForFragmentHeaders keeps the left side
		// clear.
		if p.TextMode() {
			rightEdge = clearRightOfLifelines(max(rightEdge, leftEdge+pl.textW), centerX, p)
		}

		// Sections: the first one's line is the frame top, every later
		// one's a divider. On screen the first guard shares the tab's row,
		// a later guard sits just below its divider: the first line of
		// either on that row, its further lines below it (SQ2.3), so the
		// block's center is half its further lines' height lower.
		sections := make([]model.PositionedFragmentSection, len(f.Sections))
		for k, sec := range f.Sections {
			s := model.PositionedFragmentSection{Label: sec.Label, Y: lineY[k]}
			if !p.TextMode() && sec.Label != "" {
				s.LabelX = leftEdge + p.FragmentGuardGap
				if k == 0 {
					s.LabelX += pl.tabW
				}
				s.LabelY = lineY[k] + pl.tabH/2 + guards[k]/2
				s.LabelWidth = pl.guardW[k]
			}
			sections[k] = s
		}

		placed[i] = model.PositionedFragment{
			Type:      f.Type,
			X:         leftEdge,
			Y:         topY,
			Width:     rightEdge - leftEdge,
			Height:    bottomY - topY,
			Sections:  sections,
			TabWidth:  pl.tabW,
			TabHeight: pl.tabH,
			TabCut:    p.FragmentTabCut,
		}
	}

	// Return in declaration order.
	order := make([]int, len(plans))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return plans[order[a]].origIdx < plans[order[b]].origIdx })
	result := make([]model.PositionedFragment, len(plans))
	for i, k := range order {
		result[i] = placed[k]
	}
	return result
}

// selfMessageRight is the right end of a self-message drawn on the lifeline
// at x: its loop, and the label beside the loop.
func selfMessageRight(it model.Interaction, x float64, p Profile) float64 {
	right := x + p.SelfLoopWidth
	if it.Label != "" {
		lw, _ := p.MeasureText(it.Label, p.Fonts.LabelSize, p.Fonts.Family)
		right += p.SelfLabelGap + lw
	}
	return right
}
