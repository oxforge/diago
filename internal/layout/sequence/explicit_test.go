package sequence_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// --- Activations (SQ5) ---

// flagSpec is three actors, Alice (a), Bob (b) and Carol (c), and steps;
// top holds further top-level fields, each followed by a comma.
func flagSpec(top, steps string) string {
	return `{"type":"sequence",` + top + `"actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"}],
"interactions":[` + steps + `]}`
}

// bar is an activation bar by its actor, its depth and its vertical
// extent.
type bar struct {
	actor       string
	depth       int
	top, bottom float64
}

// barsOf is ps's bars in list order, and checks each one's horizontal
// place under p: ActivationWidth wide at every depth, centered on its
// actor's lifeline at depth 0, depth·ActivationWidth/2 right of that on
// screen and not offset in text (SQ5.3).
func barsOf(t *testing.T, ps *model.PositionedSequence, p seqlayout.Profile) []bar {
	t.Helper()
	lineX := map[string]float64{}
	for _, a := range ps.Actors {
		lineX[a.ID] = a.LineX
	}
	out := make([]bar, 0, len(ps.Activations))
	for _, act := range ps.Activations {
		want := lineX[act.ActorID] - p.ActivationWidth/2
		if !p.TextMode() {
			want += float64(act.Depth) * p.ActivationWidth / 2
		}
		assert.InDelta(t, want, act.X, eps, "%s's bar at depth %d", act.ActorID, act.Depth)
		assert.InDelta(t, p.ActivationWidth, act.Width, eps, "%s's bar at depth %d", act.ActorID, act.Depth)
		out = append(out, bar{act.ActorID, act.Depth, act.Y, act.Y + act.Height})
	}
	return out
}

// SQ5.2: when any message sets a flag, every bar comes from the flags and
// none from the engine. Between a's activation of b and b's deactivation
// the messages to and from c open and close no bar, as they would on the
// engine's bars; and a flag works whatever the message's style, on an
// async message, which the engine never activates on, and on a
// self-message, which it skips.
func TestLayout_ExplicitActivationsReplaceTheEngine(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			ps := layOut(t, flagSpec("", `{"from":"a","to":"b","label":"call","activate":true},
{"from":"b","to":"c","label":"query"},{"from":"c","to":"b","label":"rows","style":"dashed"},
{"from":"b","to":"a","label":"result","style":"dashed","deactivate":true}`), p)
			y := func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"b", 0, y(0), y(3)}}, barsOf(t, ps, p))

			ps = layOut(t, flagSpec("", `{"from":"a","to":"b","label":"fire","style":"async","activate":true},
{"from":"c","to":"c","label":"think","activate":true},{"from":"b","to":"a","label":"done","style":"async","deactivate":true}`), p)
			y = func(i int) float64 { return ps.Interactions[i].Y }
			end := y(2) + p.InteractionSpacingY/2
			assert.Equal(t, []bar{{"b", 0, y(0), y(2)}, {"c", 0, y(1), end}}, barsOf(t, ps, p),
				"an async message's flags and a self-message's count")
		})
	}
}

// SQ5.3: activating an active actor nests a bar one depth deeper, and
// deactivating closes the innermost one: activate b twice, then
// deactivate it twice, and its bars lie at depths 0 and 1, the inner one
// from the second activation to the first deactivation, listed after the
// outer one so it is drawn over it. Three deep, the innermost lies
// 2·ActivationWidth/2 right on screen. A message with both flags
// deactivates first: its bar closes at its Y, and one at the same depth
// opens there.
func TestLayout_NestedExplicitActivations(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			ps := layOut(t, flagSpec("", `{"from":"a","to":"b","label":"call","activate":true},
{"from":"a","to":"b","label":"again","activate":true},{"from":"b","to":"a","label":"back","style":"dashed","deactivate":true},
{"from":"b","to":"a","label":"done","style":"dashed","deactivate":true}`), p)
			y := func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"b", 0, y(0), y(3)}, {"b", 1, y(1), y(2)}}, barsOf(t, ps, p))

			ps = layOut(t, flagSpec("", `{"from":"a","to":"b","label":"one","activate":true},
{"from":"a","to":"b","label":"two","activate":true},{"from":"a","to":"b","label":"three","activate":true},
{"from":"b","to":"a","label":"x","deactivate":true},{"from":"b","to":"a","label":"y","deactivate":true},
{"from":"b","to":"a","label":"z","deactivate":true}`), p)
			y = func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"b", 0, y(0), y(5)}, {"b", 1, y(1), y(4)}, {"b", 2, y(2), y(3)}}, barsOf(t, ps, p),
				"three deep")

			ps = layOut(t, flagSpec("", `{"from":"a","to":"b","label":"call","activate":true},
{"from":"b","to":"b","label":"retry","deactivate":true,"activate":true},{"from":"b","to":"a","label":"done","deactivate":true}`), p)
			y = func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"b", 0, y(0), y(1)}, {"b", 0, y(1), y(2)}}, barsOf(t, ps, p),
				"both flags: the bar closes at the message, and the new one opens there")
		})
	}
}

// SQ5.4: an explicit bar still open after the last step runs to
// InteractionSpacingY/2 below that step's bottom: its Y for a message, its
// loop's bottom for a self-message, the note's bottom for a note (the top
// of its bottom row in text, SQ3.2), every depth alike, and the lifelines
// run on past it. A bar opened by the last message is half a spacing tall
// on screen; in text, where that half is the message's own row, it is a
// whole spacing tall, as the engine's stub, so it shows below the head.
func TestLayout_AnOpenExplicitBarRunsToTheEnd(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			half := p.InteractionSpacingY / 2
			for _, tc := range []struct {
				name, last string
				bottom     func(it model.PositionedInteraction) float64
			}{
				{"a message", `{"from":"c","to":"a","label":"late"}`, func(it model.PositionedInteraction) float64 { return it.Y }},
				{"a self-message", `{"from":"b","to":"b","label":"think"}`, func(it model.PositionedInteraction) float64 { return it.SelfPoints[2].Y }},
				{"a note", `{"note":"thinking\nhard","actors":["b"],"place":"right"}`, func(it model.PositionedInteraction) float64 {
					if p.TextMode() {
						return it.NoteY + it.NoteH - p.CellH
					}
					return it.NoteY + it.NoteH
				}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ps := layOut(t, flagSpec("", `{"from":"a","to":"b","label":"call","activate":true},
{"from":"a","to":"b","label":"again","activate":true},`+tc.last), p)
					end := tc.bottom(ps.Interactions[2]) + half
					y := func(i int) float64 { return ps.Interactions[i].Y }
					assert.Equal(t, []bar{{"b", 0, y(0), end}, {"b", 1, y(1), end}}, barsOf(t, ps, p))
					for _, a := range ps.Actors {
						assert.Greater(t, a.LineBottom, end, "%s's lifeline runs past the bars", a.ID)
					}
				})
			}

			// A bar opened by the last message: half a spacing tall on
			// screen, a whole one in text.
			ps := layOut(t, flagSpec("", `{"from":"a","to":"b","label":"call","activate":true}`), p)
			tall := half
			if p.TextMode() {
				tall = p.InteractionSpacingY
			}
			assert.Equal(t, []bar{{"b", 0, ps.Interactions[0].Y, ps.Interactions[0].Y + tall}}, barsOf(t, ps, p))
		})
	}
}

// SQ5.5: "activations": false hides the explicit bars as it hides the
// engine's, and lays the rest out as with them.
func TestLayout_ActivationsFalseHidesExplicitBars(t *testing.T) {
	const steps = `{"from":"a","to":"b","label":"call","activate":true},{"from":"b","to":"b","label":"think","activate":true},
{"from":"b","to":"a","label":"done","deactivate":true}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			shown := layOut(t, flagSpec("", steps), p)
			require.NotEmpty(t, shown.Activations)
			hidden := layOut(t, flagSpec(`"activations":false,`, steps), p)
			assert.Empty(t, hidden.Activations)
			assert.Equal(t, shown.Actors, hidden.Actors)
			assert.Equal(t, shown.Interactions, hidden.Interactions)
			assert.Empty(t, layOut(t, flagSpec(`"activations":false,`, `{"from":"a","to":"b","label":"call"}`), p).Activations,
				"nor the engine's")
		})
	}
}

// SQ5.1, SQ5.4: a spec that sets no flag to true keeps the engine's bars:
// a message neither async nor a self-message closes the bar open on its
// from actor and opens one on its to actor, none nests, and one still open
// after the last step keeps its InteractionSpacingY stub. Flags spelled
// out as false lay out byte for byte as no flags.
func TestLayout_EngineBarsUnchangedWithoutFlags(t *testing.T) {
	const plain = `{"from":"a","to":"b","label":"call"},{"from":"b","to":"c","label":"query"},
{"from":"c","to":"b","label":"rows","style":"dashed"},{"from":"b","to":"a","label":"result","style":"dashed"}`
	const falseFlags = `{"from":"a","to":"b","label":"call","activate":false},{"from":"b","to":"c","label":"query","deactivate":false},
{"from":"c","to":"b","label":"rows","style":"dashed","activate":false,"deactivate":false},{"from":"b","to":"a","label":"result","style":"dashed"}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			ps := layOut(t, flagSpec("", plain), p)
			y := func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{
				{"b", 0, y(0), y(1)}, {"c", 0, y(1), y(2)}, {"b", 0, y(2), y(3)}, {"a", 0, y(3), y(3) + p.InteractionSpacingY},
			}, barsOf(t, ps, p))

			a, err := json.Marshal(ps)
			require.NoError(t, err)
			b, err := json.Marshal(layOut(t, flagSpec("", falseFlags), p))
			require.NoError(t, err)
			assert.Equal(t, string(a), string(b))
		})
	}
}

// SQ5.6: a diff render's removed messages (InactiveInteractions) keep
// their rows, and their flags neither make the diagram explicit nor open
// or close a bar: a masked activate leaves the engine's bars as they are
// without it; a kept deactivate whose activation was masked closes none;
// and a masked deactivate leaves the bar open.
func TestLayout_MaskedFlagsTakeNoPart(t *testing.T) {
	layOutMasked := func(t *testing.T, steps string, mask []bool, p seqlayout.Profile) *model.PositionedSequence {
		t.Helper()
		d, err := schema.ParseSequence([]byte(flagSpec("", steps)))
		require.NoError(t, err)
		ps := seqlayout.LayoutWithOptions(*d, p, seqlayout.LayoutOptions{InactiveInteractions: mask})
		seqlayout.NormalizeSequenceWithProfile(ps, p)
		return ps
	}
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			mask := []bool{true, false, false}
			flagged := layOutMasked(t, `{"from":"a","to":"b","label":"call","activate":true},
{"from":"b","to":"a","label":"reply"},{"from":"a","to":"c","label":"next"}`, mask, p)
			plain := layOutMasked(t, `{"from":"a","to":"b","label":"call"},
{"from":"b","to":"a","label":"reply"},{"from":"a","to":"c","label":"next"}`, mask, p)
			require.NotEmpty(t, plain.Activations)
			assert.Equal(t, plain.Activations, flagged.Activations, "the engine's bars, the masked flag aside")

			ps := layOutMasked(t, `{"from":"a","to":"b","label":"call","activate":true},
{"from":"a","to":"c","label":"ask","activate":true},{"from":"b","to":"a","label":"stray","deactivate":true},
{"from":"c","to":"a","label":"answer","deactivate":true}`, []bool{true}, p)
			y := func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"c", 0, y(1), y(3)}}, barsOf(t, ps, p), "the stray deactivate closes nothing")

			ps = layOutMasked(t, `{"from":"a","to":"b","label":"call","activate":true},
{"from":"b","to":"a","label":"gone","deactivate":true},{"from":"a","to":"c","label":"next"}`, []bool{false, true}, p)
			y = func(i int) float64 { return ps.Interactions[i].Y }
			assert.Equal(t, []bar{{"b", 0, y(0), y(2) + p.InteractionSpacingY/2}}, barsOf(t, ps, p),
				"the masked deactivate leaves b's bar open to the end")
		})
	}
}
