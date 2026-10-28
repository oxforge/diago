package sequence

import (
	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
)

// Profile holds the measurer and every spacing constant the timeline engine
// reads. ScreenProfile is the screen configuration, in px; TextProfile is the
// cell-multiple configuration for text art.
type Profile struct {
	MeasureText func(text string, sizePx float64, family string) (w, h float64)
	Fonts       LayoutFonts

	ActorPaddingX, ActorPaddingY  float64
	ActorMinWidth, ActorMinHeight float64
	ActorSpacing                  float64 // minimum center-to-center distance
	// FigureHeight is the height of the stick figure an actor-kind header
	// draws above its label, and FigureGap the gap between them (SQ4):
	// model.FigureHeight and model.FigureGap on screen, three rows and none
	// in text art.
	FigureHeight, FigureGap       float64
	ActorBoxGap                   float64
	InteractionSpacingY           float64
	SelfLoopWidth, SelfLoopHeight float64
	SelfLabelGap                  float64
	FragmentPaddingX              float64
	FragmentPaddingY              float64 // bottom padding, and the inset of a nested frame
	FragmentHeaderHeight          float64 // vertical room reserved above each section start, per frame
	FragmentFooterHeight          float64 // extra gap after the last interaction of each fragment that closes there
	SectionLabelPadding           float64
	// FragmentLifelineInset is the least distance from a frame's left side
	// to the first lifeline inside it: in text art seven cells, so that
	// lifeline crosses a header row on its eighth rune, past the operator's
	// first letters (╔══ alt [). Zero on screen.
	FragmentLifelineInset float64
	SectionTopInset       float64 // a section's line (frame top or divider) sits this far above its first interaction
	// The operator tab at a frame's top-left: its width is the operator's
	// text plus 2·FragmentTabPadX plus FragmentTabCut, its height the label
	// height plus 2·FragmentTabPadY, and its bottom-right corner is cut by
	// FragmentTabCut. Zero in text art, which draws its own inline tab.
	FragmentTabPadX, FragmentTabPadY, FragmentTabCut float64
	// FragmentGuardGap is the gap from the tab to the first guard, from
	// the frame's left side to a later guard, and from a header row to a
	// nested frame below it. Zero in text art.
	FragmentGuardGap float64
	// A note's box is its text block, measured at LabelSize, plus
	// NotePaddingX on either side and NotePaddingY above and below
	// (SQ3.1); in text art the padding is the border and, beside the
	// text, a blank column. NoteGap is the gap between a left or right
	// note and its actor's lifeline, and the least gap between a note's
	// box and a lifeline that does not run under it (SQ3.3, SQ3.4): on
	// screen wider than half an activation bar, so a depth-0 bar keeps
	// clear of the box, in text two cells, so a blank column lies between
	// a lifeline and the box.
	NotePaddingX, NotePaddingY, NoteGap float64
	ActivationWidth                     float64
	TopMargin, LeftMargin, BottomMargin float64
	NormalizeMargin                     float64

	CellW, CellH float64 // > 0 = text mode
}

func (p Profile) TextMode() bool { return p.CellW > 0 && p.CellH > 0 }

// ScreenProfile is the screen configuration, in px.
func ScreenProfile(fonts LayoutFonts) Profile {
	return Profile{
		MeasureText:          font.MeasureText,
		Fonts:                fonts,
		ActorPaddingX:        20,
		ActorPaddingY:        12,
		ActorMinWidth:        80,
		ActorMinHeight:       40,
		ActorSpacing:         120,
		FigureHeight:         model.FigureHeight,
		FigureGap:            model.FigureGap,
		ActorBoxGap:          20,
		InteractionSpacingY:  50,
		SelfLoopWidth:        40,
		SelfLoopHeight:       30,
		SelfLabelGap:         model.SelfMessageLabelGap,
		FragmentPaddingX:     14,
		FragmentPaddingY:     14,
		FragmentHeaderHeight: 36,
		FragmentFooterHeight: 14, // one bottom padding per closing frame, so stacked closes never reach the next message
		SectionLabelPadding:  16,
		SectionTopInset:      40,
		FragmentTabPadX:      6,
		FragmentTabPadY:      3,
		FragmentTabCut:       6,
		FragmentGuardGap:     8,
		NotePaddingX:         10,
		NotePaddingY:         8,
		NoteGap:              10,
		ActivationWidth:      10,
		TopMargin:            20,
		LeftMargin:           40,
		BottomMargin:         40,
		NormalizeMargin:      40,
	}
}

// TextProfile is the text art configuration: display-width measurement
// and cell multiples everywhere, so every lifeline, header edge, message
// row, activation and fragment edge lies on the 8 × 16 px cell grid.
func TextProfile() Profile {
	return Profile{
		MeasureText:           runeMeasure,
		Fonts:                 LayoutFonts{Family: "Inter", HeaderSize: 14, LabelSize: 12, FragLabelSize: 11},
		ActorPaddingX:         16,
		ActorPaddingY:         16,
		ActorMinWidth:         56,
		ActorMinHeight:        48,
		ActorSpacing:          96,
		FigureHeight:          3 * model.TextCellH,
		ActorBoxGap:           16,
		InteractionSpacingY:   32,
		SelfLoopWidth:         32,
		SelfLoopHeight:        32,
		SelfLabelGap:          16, // the renderer writes the label after a blank cell past the loop
		FragmentPaddingX:      8,
		FragmentLifelineInset: 56,
		FragmentPaddingY:      16,
		FragmentHeaderHeight:  16,
		FragmentFooterHeight:  16, // one row per closing frame, so the next message never lands on a ╚═╝ line
		SectionLabelPadding:   16,
		SectionTopInset:       16,
		NotePaddingX:          16, // the border column and a blank one
		NotePaddingY:          16, // the border row
		NoteGap:               16,
		ActivationWidth:       8,
		TopMargin:             16,
		LeftMargin:            16,
		BottomMargin:          32, // one lifeline row past the last message, then the footer
		NormalizeMargin:       16,
		CellW:                 model.TextCellW,
		CellH:                 model.TextCellH,
	}
}

// runeMeasure is the text profile's measure: a line's terminal display
// width in cells (cells.Width) and one row per line, in px, whatever the
// font family and size; the widest line sets the width.
func runeMeasure(text string, _ float64, _ string) (float64, float64) {
	widest, lines := cells.Block(text)
	return float64(widest) * model.TextCellW, float64(lines) * model.TextCellH
}
