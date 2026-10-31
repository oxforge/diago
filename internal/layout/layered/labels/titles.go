package labels

import (
	"context"
	"math"

	"github.com/oxforge/diago/internal/layoutdbg"
)

// noise is the float tolerance of a title's fit, a millionth of a unit: a
// title may end exactly a gap from a blocked span; and of a text spot's
// snap to whole cells (S10).
const noise = 1e-6

// Span is an interval of a group's title band, from the group's left side
// in the output frame.
type Span struct{ Lo, Hi float64 }

// Band is one group's title band (S10): the group's width and its title's,
// both along the band, and the spans covered by whatever crosses the
// title's row.
type Band struct {
	ID      string
	Width   float64
	Title   float64
	Blocked []Span
}

// TitleOptions carries the title values from the Config (S14).
type TitleOptions struct {
	Inset float64 // a slot's distance from its group's left or right side
	Gap   float64 // the clear space a title keeps from a blocked span
	Text  bool    // the text profile: whole cells
}

// Title is where band b's title starts, from its group's left side (S10),
// and whether it is blocked: where Fit puts it when a spot is free;
// failing that, the title stays in its left slot, Inset from the left
// side, blocked, recorded as group_title_blocked with the free spans.
func Title(ctx context.Context, b Band, o TitleOptions) (float64, bool) {
	if x, ok := Fit(b, o); ok {
		return x, false
	}
	layoutdbg.Decision(ctx, "group_title_blocked",
		"phase", "labels", "module", "diago", "spec_ref", "S10",
		"group", b.ID, "width", b.Width, "title", b.Title, "free", spans(free(b, o)))
	return o.Inset, true
}

// Fit is where band b's title starts, from its group's left side, and
// whether a spot is free (S10): the left slot, Inset from the left side,
// when it is free; else the right slot, Inset from the right side; else
// the middle of the widest free span that holds it, the leftmost of
// equals. A spot is free when it keeps Gap from every blocked span; in the
// text profile a span covers the whole cells it is drawn in (cells) and
// the middle rounds down to a whole cell.
func Fit(b Band, o TitleOptions) (float64, bool) {
	left, right := o.Inset, b.Width-o.Inset-b.Title
	room := free(b, o)
	fits := func(x float64) bool {
		for _, f := range room {
			if x >= f.Lo-noise && x+b.Title <= f.Hi+noise {
				return true
			}
		}
		return false
	}
	if fits(left) {
		return left, true
	}
	if fits(right) {
		return right, true
	}
	widest := -1
	for i, f := range room {
		if f.Hi-f.Lo >= b.Title-noise && (widest < 0 || f.Hi-f.Lo > room[widest].Hi-room[widest].Lo+noise) {
			widest = i
		}
	}
	if widest < 0 {
		return left, false
	}
	x := (room[widest].Lo + room[widest].Hi - b.Title) / 2
	if o.Text {
		x = math.Floor(x + noise)
	}
	return x, true
}

// free is band b's free spans: between Inset from either side, less each
// blocked span and Gap beside it.
func free(b Band, o TitleOptions) []Span {
	out := []Span{{o.Inset, b.Width - o.Inset}}
	for _, s := range b.Blocked {
		if o.Text {
			s = cells(s)
		}
		out = cut(out, Span{s.Lo - o.Gap, s.Hi + o.Gap})
	}
	return out
}

// cells is span s in the text profile: the whole cells it is drawn in,
// at least one.
func cells(s Span) Span {
	lo := math.Floor(s.Lo + noise)
	return Span{lo, math.Max(math.Ceil(s.Hi-noise), lo+1)}
}

// spans lists free as [lo, hi] pairs, for a debug record.
func spans(free []Span) [][2]float64 {
	out := make([][2]float64, len(free))
	for i, f := range free {
		out[i] = [2]float64{f.Lo, f.Hi}
	}
	return out
}

// cut removes span s from the free spans.
func cut(free []Span, s Span) []Span {
	out := make([]Span, 0, len(free)+1)
	for _, f := range free {
		if s.Hi <= f.Lo || s.Lo >= f.Hi {
			out = append(out, f)
			continue
		}
		if s.Lo > f.Lo {
			out = append(out, Span{f.Lo, s.Lo})
		}
		if s.Hi < f.Hi {
			out = append(out, Span{s.Hi, f.Hi})
		}
	}
	return out
}
