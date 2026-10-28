package sequence_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- Notes (SQ3) ---

const eps = 1e-9

// noteSpec is three actors, a message from a to b, the note step, then a
// message from b to c.
func noteSpec(note string) string {
	return `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"}],
"interactions":[{"from":"a","to":"b","label":"hello"},` + note + `,{"from":"b","to":"c","label":"pass on"}]}`
}

// noteBox is a positioned note's box.
func noteBox(it model.PositionedInteraction) box {
	return box{it.NoteX, it.NoteY, it.NoteX + it.NoteW, it.NoteY + it.NoteH}
}

// noteText is a note text's block size under p.
func noteText(text string, p seqlayout.Profile) (w, h float64) {
	return p.MeasureText(text, p.Fonts.LabelSize, p.Fonts.Family)
}

// noteBottom is where a note's bottom lies (SQ3.2): its box's bottom side
// on screen, the top of its bottom row in text.
func noteBottom(it model.PositionedInteraction, p seqlayout.Profile) float64 {
	if p.TextMode() {
		return it.NoteY + it.NoteH - p.CellH
	}
	return it.NoteY + it.NoteH
}

// onCells reports whether v lies on a cell boundary of size c.
func onCells(v, c float64) bool { return math.Abs(v/c-math.Round(v/c)) < 1e-9 }

// SQ3.1-SQ3.3: a note's box is its text block plus NotePaddingX and
// NotePaddingY, its top at its step's Y; over one actor it is centered on
// the lifeline (an even number of cells in text), over two it runs from
// NotePaddingX left of the leftmost lifeline to NotePaddingX right of the
// rightmost, and left or right of an actor it lies NoteGap from the
// lifeline. In text every side lies on a cell boundary and NoteGap leaves
// a blank column between the lifeline and the box. The next step lies
// InteractionSpacingY below the note's bottom.
func TestLayout_NotePlacement(t *testing.T) {
	const text = "checks the cache"
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			tw, th := noteText(text, p)
			if p.TextMode() {
				assert.Equal(t, 2*p.CellW, p.NotePaddingX, "a border column and a blank one")
				assert.Equal(t, p.CellH, p.NotePaddingY, "a border row")
				assert.Equal(t, 2*p.CellW, p.NoteGap, "a blank column, then the box")
			} else {
				assert.Greater(t, p.NoteGap, p.ActivationWidth/2, "a depth-0 bar keeps clear of the box")
			}
			for _, tc := range []struct {
				name, note string
				x0, x1     func(ps *model.PositionedSequence) float64
			}{
				{"over one", `{"note":"` + text + `","actors":["b"]}`,
					func(ps *model.PositionedSequence) float64 { return ps.Actors[1].LineX - wantOver(tw, p)/2 },
					func(ps *model.PositionedSequence) float64 { return ps.Actors[1].LineX + wantOver(tw, p)/2 }},
				{"over two", `{"note":"` + text + `","actors":["c","b"]}`,
					func(ps *model.PositionedSequence) float64 { return ps.Actors[1].LineX - p.NotePaddingX },
					func(ps *model.PositionedSequence) float64 { return ps.Actors[2].LineX + p.NotePaddingX }},
				{"left", `{"note":"` + text + `","actors":["b"],"place":"left"}`,
					func(ps *model.PositionedSequence) float64 {
						return ps.Actors[1].LineX - p.NoteGap - tw - 2*p.NotePaddingX
					},
					func(ps *model.PositionedSequence) float64 { return ps.Actors[1].LineX - p.NoteGap }},
				{"right", `{"note":"` + text + `","actors":["b"],"place":"right"}`,
					func(ps *model.PositionedSequence) float64 { return ps.Actors[1].LineX + p.NoteGap },
					func(ps *model.PositionedSequence) float64 {
						return ps.Actors[1].LineX + p.NoteGap + tw + 2*p.NotePaddingX
					}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ps := layOut(t, noteSpec(tc.note), p)
					n := ps.Interactions[1]
					require.True(t, n.IsNote())
					assert.Equal(t, text, n.Note)
					assert.InDelta(t, tc.x0(ps), n.NoteX, eps, "left side")
					assert.InDelta(t, tc.x1(ps), n.NoteX+n.NoteW, eps, "right side")
					assert.InDelta(t, th+2*p.NotePaddingY, n.NoteH, eps, "the text block and the vertical padding")
					assert.GreaterOrEqual(t, n.NoteW, tw+2*p.NotePaddingX-eps, "the box holds the text and its padding")
					assert.InDelta(t, n.Y, n.NoteY, eps, "the box's top at the step's Y")
					assert.InDelta(t, noteBottom(n, p)+p.InteractionSpacingY, ps.Interactions[2].Y, eps,
						"the next step InteractionSpacingY below the note's bottom")
					assert.InDelta(t, ps.Interactions[0].Y+p.InteractionSpacingY, n.Y, eps, "the note's row comes after the message's")
					if p.TextMode() {
						for _, v := range []float64{n.NoteX, n.NoteX + n.NoteW} {
							assert.True(t, onCells(v, p.CellW), "the box's side %v lies on a column boundary", v)
						}
						for _, v := range []float64{n.NoteY, n.NoteY + n.NoteH} {
							assert.True(t, onCells(v, p.CellH), "the box's side %v lies on a row boundary", v)
						}
						// A lifeline is drawn in the cell right of its LineX, a
						// box's right border in the cell left of its right side.
						switch tc.name {
						case "right":
							assert.GreaterOrEqual(t, n.NoteX-ps.Actors[1].LineX, 2*p.CellW-eps,
								"a blank column between the lifeline and the box's left border")
						case "left":
							assert.GreaterOrEqual(t, ps.Actors[1].LineX-(n.NoteX+n.NoteW), p.CellW-eps,
								"a blank column between the box's right border and the lifeline")
						}
					}
				})
			}
		})
	}
}

// wantOver is the width of a note over one actor with a text block tw
// wide: the block and NotePaddingX on either side, rounded up to an even
// number of cells in text.
func wantOver(tw float64, p seqlayout.Profile) float64 {
	w := tw + 2*p.NotePaddingX
	if p.TextMode() {
		w = math.Ceil(w/(2*p.CellW)) * 2 * p.CellW
	}
	return w
}

// SQ3.4: only an over note's own lifelines, and those between its two
// actors, run under its box; every other lifeline lies at least NoteGap
// beyond the box's nearer side, the actors moving apart for it: a right
// note fits between its actor and the next, a left note between the
// previous actor and its own, an over note on one actor between both its
// neighbors. An over note's two lifelines move apart until its text fits
// between them. The control: a short note moves no actor.
func TestLayout_AnOverNoteClearsItsNeighbors(t *testing.T) {
	const wide = "a note far wider than the gap between two neighboring actors"
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			tw, _ := noteText(wide, p)
			plain := layOut(t, noteSpec(`{"from":"b","to":"b"}`), p)
			for _, tc := range []struct{ name, note string }{
				{"over one", `{"note":"` + wide + `","actors":["b"]}`},
				{"over two", `{"note":"` + wide + `","actors":["a","b"]}`},
				{"over two, the last", `{"note":"` + wide + `","actors":["b","c"]}`},
				{"left", `{"note":"` + wide + `","actors":["b"],"place":"left"}`},
				{"right", `{"note":"` + wide + `","actors":["b"],"place":"right"}`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ps := layOut(t, noteSpec(tc.note), p)
					n := ps.Interactions[1]
					nb := noteBox(n)
					var under []int
					for i := range n.Actors {
						under = append(under, actorAt(ps, n.Actors[i]))
					}
					lo, hi := under[0], under[len(under)-1]
					if lo > hi {
						lo, hi = hi, lo
					}
					if n.Place != model.NoteOver {
						lo, hi = lo+1, lo-1 // no lifeline runs under a left or right note
					}
					for i, a := range ps.Actors {
						switch {
						case i >= lo && i <= hi:
							assert.True(t, a.LineX > nb.x0 && a.LineX < nb.x1, "%s's lifeline runs under the box", a.ID)
						case a.LineX < nb.x0:
							assert.GreaterOrEqual(t, nb.x0-a.LineX, p.NoteGap-eps, "%s's lifeline lies NoteGap left of the box", a.ID)
						default:
							assert.GreaterOrEqual(t, a.LineX-nb.x1, p.NoteGap-eps, "%s's lifeline lies NoteGap right of the box", a.ID)
						}
					}
					if len(n.Actors) == 2 {
						assert.GreaterOrEqual(t, ps.Actors[hi].LineX-ps.Actors[lo].LineX, tw-eps, "the text fits between the two lifelines")
					}
					assert.Greater(t, ps.Width, plain.Width, "the actors moved apart for the note")
				})
			}

			short := layOut(t, noteSpec(`{"note":"ok","actors":["b"],"place":"right"}`), p)
			for i := range short.Actors {
				assert.InDelta(t, plain.Actors[i].LineX, short.Actors[i].LineX, eps, "a short note moves no actor")
			}
		})
	}
}

// actorAt is the index of actor id in ps.
func actorAt(ps *model.PositionedSequence, id string) int {
	for i, a := range ps.Actors {
		if a.ID == id {
			return i
		}
	}
	return -1
}

// SQ3.4: the diagram's bounds take every note's box, with NormalizeMargin
// beyond it: a left note on the first actor and a right note on the last
// move no actor and grow the bounds, and nothing is clipped.
func TestLayout_NotesAtTheEdgesGrowTheBounds(t *testing.T) {
	const text = "a long note at the edge of the diagram"
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			plain := layOut(t, noteSpec(`{"from":"a","to":"b","label":"x"}`), p)
			for _, tc := range []struct {
				name, note string
				left       bool // the box sets the left bound, else the right one
				still      bool // the note moves no actor
			}{
				{"left of the first", `{"note":"` + text + `","actors":["a"],"place":"left"}`, true, true},
				{"right of the last", `{"note":"` + text + `","actors":["c"],"place":"right"}`, false, true},
				{"over the first", `{"note":"` + text + `","actors":["a"]}`, true, false},
				{"over the last", `{"note":"` + text + `","actors":["c"]}`, false, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ps := layOut(t, noteSpec(tc.note), p)
					nb := noteBox(ps.Interactions[1])
					m := p.NormalizeMargin
					assert.GreaterOrEqual(t, nb.x0, m-eps, "the margin left of the box")
					assert.GreaterOrEqual(t, nb.y0, m-eps, "the margin above the box")
					assert.LessOrEqual(t, nb.x1, ps.Width-m+eps, "the margin right of the box")
					assert.LessOrEqual(t, nb.y1, ps.Height-m+eps, "the margin below the box")
					assert.Greater(t, ps.Width, plain.Width, "the bounds grow for the note")
					if tc.still {
						d0 := ps.Actors[0].LineX - plain.Actors[0].LineX
						for i := range ps.Actors {
							assert.InDelta(t, plain.Actors[i].LineX+d0, ps.Actors[i].LineX, eps, "the note moves no actor apart")
						}
					}
					if tc.left {
						assert.InDelta(t, m, nb.x0, eps, "the box sets the left bound")
					} else {
						assert.InDelta(t, ps.Width-m, nb.x1, eps, "the box sets the right bound")
					}
				})
			}

			// A note that is the last step ends the lifelines BottomMargin
			// below its bottom (SQ3.2).
			last := layOut(t, `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
"interactions":[{"from":"a","to":"b","label":"m"},{"note":"two\nlines","actors":["a","b"]}]}`, p)
			n := last.Interactions[1]
			for _, a := range last.Actors {
				assert.InDelta(t, noteBottom(n, p)+p.BottomMargin, a.LineBottom, eps, "%s's lifeline ends BottomMargin below the note", a.ID)
			}
		})
	}
}

// SQ3.7: a note takes no part in activations: it opens and closes no bar,
// and a bar open on its actor runs on through its row; its bars are those
// of the same diagram without the note, the note's row aside.
func TestLayout_NotesTakeNoActivation(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			for _, place := range []string{"over", "left", "right"} {
				t.Run(place, func(t *testing.T) {
					ps := layOut(t, noteSpec(`{"note":"thinking","actors":["b"],"place":"`+place+`"}`), p)
					n, next := ps.Interactions[1], ps.Interactions[2]
					// a -> b opens b's bar at the first message; b -> c
					// closes it and opens c's, which stays open after it.
					require.Len(t, ps.Activations, 2)
					b, c := ps.Activations[0], ps.Activations[1]
					assert.Equal(t, "b", b.ActorID)
					assert.InDelta(t, ps.Interactions[0].Y, b.Y, eps, "b's bar opens at the message to it")
					assert.InDelta(t, next.Y, b.Y+b.Height, eps, "b's bar runs on through the note's row and closes at b's next message")
					assert.Less(t, b.Y, n.NoteY)
					assert.Equal(t, "c", c.ActorID)
					assert.InDelta(t, next.Y, c.Y, eps)
					assert.InDelta(t, p.InteractionSpacingY, c.Height, eps, "the stub of a bar still open after the last step")
				})
			}

			// The control: a self-message on b in the note's place touches
			// no bar either, and the bars are the same.
			self := layOut(t, noteSpec(`{"from":"b","to":"b","label":"thinking"}`), p)
			require.Len(t, self.Activations, 2)
			assert.Equal(t, []string{"b", "c"}, []string{self.Activations[0].ActorID, self.Activations[1].ActorID})

			// With explicit bars (SQ5.2) too: b's bar, from its activation to
			// its deactivation, runs on through the note's row, and the note
			// opens or closes none.
			for _, place := range []string{"over", "left", "right"} {
				t.Run("explicit "+place, func(t *testing.T) {
					ps := layOut(t, `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"}],
"interactions":[{"from":"a","to":"b","label":"hello","activate":true},{"note":"thinking","actors":["b"],"place":"`+place+`"},
{"from":"b","to":"c","label":"pass on","deactivate":true}]}`, p)
					n, next := ps.Interactions[1], ps.Interactions[2]
					require.Len(t, ps.Activations, 1)
					b := ps.Activations[0]
					assert.Equal(t, "b", b.ActorID)
					assert.InDelta(t, ps.Interactions[0].Y, b.Y, eps)
					assert.InDelta(t, next.Y, b.Y+b.Height, eps, "b's bar runs on through the note's row to its deactivation")
					assert.Less(t, b.Y, n.NoteY)
					assert.Greater(t, b.Y+b.Height, n.NoteY+n.NoteH)
				})
			}
		})
	}
}

// SQ3, SQ3.5: a note counts as a step in a section's start and end, and a
// note in a section's range lies inside its frame: the frame spans the
// note's actors, reaches past its box by the frame's padding on either
// side, closes FragmentPaddingY below the note's bottom when the note
// ends its range, and the section's line sits above a note that starts its
// range as above a message. A note inside an alt section moves with it.
func TestLayout_ANoteInsideASection(t *testing.T) {
	spec := `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"}],
"interactions":[{"from":"a","to":"b","label":"hello"},{"note":"first","actors":["b"],"place":"right"},
{"from":"b","to":"a","label":"bye"},{"note":"a much longer second note","actors":["a"],"place":"left"}],
"fragments":[{"type":"alt","over":["a"],"sections":[{"label":"ok","start":1,"end":2},{"label":"no","start":3,"end":3}]}]}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			ps := layOut(t, spec, p)
			require.Len(t, ps.Fragments, 1)
			f := ps.Fragments[0]
			fb := frameBox(f)
			first, second := ps.Interactions[1], ps.Interactions[3]
			for _, n := range []model.PositionedInteraction{first, second} {
				assert.True(t, noteBox(n).within(box{fb.x0, fb.y0, fb.x1, fb.y1 + 1e6}, p.FragmentPaddingX-eps),
					"the frame reaches past %q's box by its padding: %+v in %+v", n.Note, noteBox(n), fb)
			}
			assert.InDelta(t, first.Y-p.SectionTopInset, f.Sections[0].Y, eps, "the section's line above the note that starts it")
			assert.InDelta(t, second.Y-p.SectionTopInset, f.Sections[1].Y, eps, "the divider above the note that starts its section")
			assert.InDelta(t, noteBottom(second, p)+p.FragmentPaddingY, fb.y1, eps, "the frame closes FragmentPaddingY below the note ending it")
			assert.Less(t, f.X, ps.Actors[0].LineX)
			assert.Greater(t, fb.x1, ps.Actors[1].LineX, "the frame spans the right note's actor b, past over")

			// Moving the section: the note keeps its place in the section,
			// the frame follows it.
			moved := layOut(t, strings.Replace(spec, `"start":1,"end":2},{"label":"no","start":3`, `"start":0,"end":1},{"label":"no","start":2`, 1), p)
			mf := moved.Fragments[0]
			assert.InDelta(t, moved.Interactions[0].Y-p.SectionTopInset, mf.Sections[0].Y, eps)
			assert.InDelta(t, moved.Interactions[2].Y-p.SectionTopInset, mf.Sections[1].Y, eps)
			assert.GreaterOrEqual(t, mf.Y+mf.Height, noteBottom(moved.Interactions[1], p)+p.FragmentPaddingY-eps,
				"the frame still holds the first note")
		})
	}
}

// SQ3.5 with SQ1.1: a frame widened by a note on its leftmost actor or past
// its rightmost one keeps its sides clear of the lifelines beside it, the
// actors moving apart. The control: the same frame around a message keeps
// its narrower span.
func TestLayout_AFrameHoldsItsNotes(t *testing.T) {
	spec := func(step string) string {
		return `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"},{"id":"d","label":"Dave"}],
"interactions":[{"from":"a","to":"b","label":"hello"},` + step + `,{"from":"c","to":"d","label":"on"}],
"fragments":[{"type":"opt","over":["b","c"],"sections":[{"label":"maybe","start":1,"end":1}]}]}`
	}
	const text = "a note wide enough to push the frame out"
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			clearance := p.FragmentPaddingX + p.ActivationWidth/2
			side := 0.0
			if p.TextMode() {
				clearance, side = 3*p.CellW, p.CellW
			}
			plain := layOut(t, spec(`{"from":"b","to":"c","label":"x"}`), p)
			for _, tc := range []struct{ name, step string }{
				{"left of the leftmost", `{"note":"` + text + `","actors":["b"],"place":"left"}`},
				{"right of the rightmost", `{"note":"` + text + `","actors":["c"],"place":"right"}`},
				{"over the leftmost", `{"note":"` + text + `","actors":["b"]}`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ps := layOut(t, spec(tc.step), p)
					f := ps.Fragments[0]
					nb := noteBox(ps.Interactions[1])
					assert.LessOrEqual(t, f.X, nb.x0-p.FragmentPaddingX+eps, "the frame reaches past the box on the left")
					assert.GreaterOrEqual(t, f.X+f.Width, nb.x1+p.FragmentPaddingX-eps, "the frame reaches past the box on the right")
					for _, a := range ps.Actors {
						for _, s := range []float64{f.X, f.X + f.Width - side} {
							if a.ID == "b" || a.ID == "c" {
								continue
							}
							assert.GreaterOrEqual(t, math.Abs(a.LineX-s), clearance-eps, "%s's lifeline keeps clear of the frame's side %v", a.ID, s)
						}
					}
					assert.Greater(t, f.Width, plain.Fragments[0].Width, "the note widens the frame")
				})
			}
		})
	}
}

// noteSteps is a spec of n notes over and beside two actors, for the
// determinism check.
func noteSteps(n int) string {
	var steps []string
	places := []string{`"actors":["a"]`, `"actors":["a","b"]`, `"actors":["b"],"place":"left"`, `"actors":["b"],"place":"right"`}
	for i := range n {
		steps = append(steps, fmt.Sprintf(`{"note":"note %d",%s}`, i, places[i%len(places)]))
	}
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[` + strings.Join(steps, ",") + `]}`
}

// Notes alone lay out, one row each in array order.
func TestLayout_NotesAloneTakeARowEach(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			ps := layOut(t, noteSteps(4), np.p)
			require.Len(t, ps.Interactions, 4)
			for i := 1; i < 4; i++ {
				prev, n := ps.Interactions[i-1], ps.Interactions[i]
				assert.InDelta(t, noteBottom(prev, np.p)+np.p.InteractionSpacingY, n.Y, eps, "note %d", i)
			}
			assert.Empty(t, ps.Activations)
		})
	}
}
