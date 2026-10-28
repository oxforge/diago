package sequence_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/font"
	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixedMeasure is a deterministic text measurer that returns width based on string length.
func fixedMeasure(text string, _ float64, _ string) (float64, float64) {
	return float64(len(text)) * 8.0, 16.0
}

// fixedProfile is the screen profile measuring text with fixedMeasure.
func fixedProfile() seqlayout.Profile {
	return seqlayout.ScreenProfileMeasuring(fixedMeasure, seqlayout.LayoutFonts{Family: "Inter", HeaderSize: 14.0, LabelSize: 12.0, FragLabelSize: 11.0})
}

func twoActorDiagram(interactions []model.Interaction) model.SequenceDiagram {
	return model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: interactions,
		Activations:  true,
	}
}

func TestLayoutBasicTwoActors(t *testing.T) {
	diag := twoActorDiagram([]model.Interaction{
		{From: "a", To: "b", Label: "hello"},
	})
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.NotNil(t, result)

	assert.Len(t, result.Actors, 2)
	assert.Len(t, result.Interactions, 1)

	actorA := result.Actors[0]
	actorB := result.Actors[1]

	// Actor A should be to the left of B.
	assert.Less(t, actorA.LineX, actorB.LineX, "actor A should be left of B")

	// Header boxes should be at the top.
	assert.Equal(t, actorA.BoxY, actorB.BoxY, "both actors start at same Y")

	// Lifeline starts below the header box.
	assert.Equal(t, actorA.BoxY+actorA.BoxH, actorA.LineTop)

	// There should be one interaction.
	it := result.Interactions[0]
	assert.Equal(t, "a", it.From)
	assert.Equal(t, "b", it.To)
	assert.False(t, it.IsSelf)
	assert.Greater(t, it.Y, actorA.LineTop, "interaction should be below header")

	// Dimension sanity.
	seqlayout.NormalizeSequenceWithProfile(result, fixedProfile())
	assert.Greater(t, result.Width, 0.0)
	assert.Greater(t, result.Height, 0.0)
}

func TestLayoutActorSpacing(t *testing.T) {
	// Actors should not overlap even when labels are long.
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A Very Long Actor Name"},
			{ID: "b", Label: "Another Very Long Name"},
		},
		Interactions: []model.Interaction{
			{From: "a", To: "b", Label: "request"},
		},
		Activations: false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.NotNil(t, result)

	// The right edge of actor A should not overlap the left edge of actor B.
	actorA := result.Actors[0]
	actorB := result.Actors[1]
	aRight := actorA.BoxX + actorA.BoxW
	bLeft := actorB.BoxX
	assert.LessOrEqual(t, aRight, bLeft, "actor boxes should not overlap")
}

func TestLayoutInteractionOrdering(t *testing.T) {
	diag := twoActorDiagram([]model.Interaction{
		{From: "a", To: "b", Label: "first"},
		{From: "b", To: "a", Label: "second"},
		{From: "a", To: "b", Label: "third"},
	})
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())

	// Interactions should be strictly ordered top-to-bottom.
	y0 := result.Interactions[0].Y
	y1 := result.Interactions[1].Y
	y2 := result.Interactions[2].Y
	assert.Less(t, y0, y1, "interaction 0 should be above 1")
	assert.Less(t, y1, y2, "interaction 1 should be above 2")
}

func TestLayoutSelfMessage(t *testing.T) {
	diag := twoActorDiagram([]model.Interaction{
		{From: "a", To: "a", Label: "process()"},
	})
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.NotNil(t, result)

	it := result.Interactions[0]
	assert.True(t, it.IsSelf, "interaction should be marked as self")
	assert.Len(t, it.SelfPoints, 4, "self-message should have 4 waypoints")

	// The U-shape: first point and last point should share the same X.
	assert.Equal(t, it.SelfPoints[0].X, it.SelfPoints[3].X, "first and last X should be equal (same lifeline)")
	// Second and third point should be to the right (the rightward extension).
	assert.Greater(t, it.SelfPoints[1].X, it.SelfPoints[0].X, "second point should be right of first")
	assert.Greater(t, it.SelfPoints[2].Y, it.SelfPoints[1].Y, "third point should be below second (going down)")
}

func TestLayoutSelfMessageSpacing(t *testing.T) {
	// The interaction after a self-message should be below the self-loop bottom.
	diag := twoActorDiagram([]model.Interaction{
		{From: "a", To: "a", Label: "self"},
		{From: "a", To: "b", Label: "next"},
	})
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())

	selfIt := result.Interactions[0]
	nextIt := result.Interactions[1]
	selfBottom := selfIt.SelfPoints[3].Y
	assert.Greater(t, nextIt.Y, selfBottom, "next interaction must be below self-loop bottom")
}

func TestLayoutActivationBoxes(t *testing.T) {
	// request/response pair: actor B should get an activation box.
	diag := twoActorDiagram([]model.Interaction{
		{From: "a", To: "b", Label: "request"},
		{From: "b", To: "a", Label: "response"},
	})
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.NotNil(t, result)
	require.NotEmpty(t, result.Activations, "should have at least one activation box")

	// Find activation for actor b.
	var bActivation *model.PositionedActivation
	for i := range result.Activations {
		if result.Activations[i].ActorID == "b" {
			bActivation = &result.Activations[i]
			break
		}
	}
	require.NotNil(t, bActivation, "actor b should have an activation box")
	assert.Greater(t, bActivation.Height, 0.0, "activation box height should be positive")
}

func TestLayoutActivationsDisabled(t *testing.T) {
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: []model.Interaction{
			{From: "a", To: "b", Label: "request"},
			{From: "b", To: "a", Label: "response"},
		},
		Activations: false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	assert.Empty(t, result.Activations, "no activation boxes when disabled")
}

func TestLayoutFragmentBounds(t *testing.T) {
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: []model.Interaction{
			{From: "a", To: "b", Label: "msg1"},
			{From: "b", To: "a", Label: "msg2"},
		},
		Fragments: []model.Fragment{
			{
				Type: model.FragmentOpt,
				Over: []string{"a", "b"},
				Sections: []model.FragmentSection{
					{Label: "if ready", Start: 0, End: 1},
				},
			},
		},
		Activations: false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.Len(t, result.Fragments, 1)

	frag := result.Fragments[0]
	assert.Greater(t, frag.Width, 0.0, "fragment width should be positive")
	assert.Greater(t, frag.Height, 0.0, "fragment height should be positive")

	// Fragment should vertically bracket the interactions.
	it0 := result.Interactions[0]
	it1 := result.Interactions[1]
	assert.Less(t, frag.Y, it0.Y, "fragment top should be above first interaction")
	assert.Greater(t, frag.Y+frag.Height, it1.Y, "fragment bottom should be below last interaction")

	// Fragment should horizontally span both actors.
	actorA := result.Actors[0]
	actorB := result.Actors[1]
	assert.LessOrEqual(t, frag.X, actorA.LineX, "fragment left edge should be at or left of actor A lifeline")
	assert.GreaterOrEqual(t, frag.X+frag.Width, actorB.LineX, "fragment right edge should cover actor B lifeline")
}

func TestLayoutFragmentSections(t *testing.T) {
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: []model.Interaction{
			{From: "a", To: "b", Label: "msg1"},
			{From: "b", To: "a", Label: "msg2"},
			{From: "a", To: "b", Label: "msg3"},
			{From: "b", To: "a", Label: "msg4"},
		},
		Fragments: []model.Fragment{
			{
				Type: model.FragmentAlt,
				Over: []string{"a", "b"},
				Sections: []model.FragmentSection{
					{Label: "success", Start: 0, End: 1},
					{Label: "failure", Start: 2, End: 3},
				},
			},
		},
		Activations: false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.Len(t, result.Fragments, 1)
	frag := result.Fragments[0]
	require.Len(t, frag.Sections, 2)

	// First section Y should equal fragment Y.
	assert.Equal(t, frag.Y, frag.Sections[0].Y, "first section Y should equal fragment Y")

	// Second section Y (divider) should be between the two section ranges.
	assert.Greater(t, frag.Sections[1].Y, frag.Sections[0].Y, "divider should be below first section top")
	assert.Less(t, frag.Sections[1].Y, frag.Y+frag.Height, "divider should be above fragment bottom")
}

func TestLayoutNestedFragments(t *testing.T) {
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: []model.Interaction{
			{From: "a", To: "b", Label: "msg1"},
			{From: "b", To: "a", Label: "msg2"},
			{From: "a", To: "b", Label: "msg3"},
			{From: "b", To: "a", Label: "msg4"},
		},
		Fragments: []model.Fragment{
			// Outer: covers all 4 interactions.
			{
				Type: model.FragmentLoop,
				Over: []string{"a", "b"},
				Sections: []model.FragmentSection{
					{Label: "retry", Start: 0, End: 3},
				},
			},
			// Inner: covers just interactions 1-2.
			{
				Type: model.FragmentOpt,
				Over: []string{"a", "b"},
				Sections: []model.FragmentSection{
					{Label: "if ready", Start: 1, End: 2},
				},
			},
		},
		Activations: false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.Len(t, result.Fragments, 2)

	outer := result.Fragments[0]
	inner := result.Fragments[1]

	// Outer should fully contain inner.
	assert.LessOrEqual(t, outer.Y, inner.Y, "outer fragment should start above inner")
	outerBottom := outer.Y + outer.Height
	innerBottom := inner.Y + inner.Height
	assert.GreaterOrEqual(t, outerBottom, innerBottom, "outer fragment should end below inner")
}

func TestLayoutEmptyInteractions(t *testing.T) {
	diag := model.SequenceDiagram{
		Actors: []model.Actor{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		Interactions: []model.Interaction{},
		Activations:  false,
	}
	result := seqlayout.LayoutWithProfile(diag, fixedProfile())
	require.NotNil(t, result)
	assert.Len(t, result.Actors, 2)
	assert.Empty(t, result.Interactions)
	assert.Empty(t, result.Activations)
	seqlayout.NormalizeSequenceWithProfile(result, fixedProfile())
	assert.Greater(t, result.Width, 0.0)
	assert.Greater(t, result.Height, 0.0)
}

// TestLayout_LifelinesEndBelowTheLastRow: every lifeline ends BottomMargin
// below the lowest of the last message (its loop's bottom for a
// self-message; the first message row when there is none) and every
// fragment's frame, under both profiles.
func TestLayout_LifelinesEndBelowTheLastRow(t *testing.T) {
	opt := []model.Fragment{{
		Type:     model.FragmentOpt,
		Over:     []string{"a", "b"},
		Sections: []model.FragmentSection{{Label: "ready", Start: 0, End: 0}},
	}}
	for _, np := range screenAndText() {
		p := np.p
		for _, tt := range []struct {
			name         string
			interactions []model.Interaction
			fragments    []model.Fragment
			lowest       func(ps *model.PositionedSequence) float64
		}{
			{"no message", nil, nil, func(ps *model.PositionedSequence) float64 {
				return ps.Actors[0].LineTop + p.InteractionSpacingY
			}},
			{"a message", []model.Interaction{{From: "a", To: "b", Label: "go"}, {From: "b", To: "a", Label: "back"}}, nil,
				func(ps *model.PositionedSequence) float64 { return ps.Interactions[1].Y }},
			{"a self-message", []model.Interaction{{From: "a", To: "b", Label: "go"}, {From: "b", To: "b", Label: "work"}}, nil,
				func(ps *model.PositionedSequence) float64 { return ps.Interactions[1].Y + p.SelfLoopHeight }},
			{"a frame", []model.Interaction{{From: "a", To: "b", Label: "go"}}, opt,
				func(ps *model.PositionedSequence) float64 { return ps.Fragments[0].Y + ps.Fragments[0].Height }},
		} {
			t.Run(np.name+" "+tt.name, func(t *testing.T) {
				diag := twoActorDiagram(tt.interactions)
				diag.Fragments = tt.fragments
				ps := seqlayout.LayoutWithProfile(diag, p)
				for _, a := range ps.Actors {
					assert.Equal(t, tt.lowest(ps)+p.BottomMargin, a.LineBottom, a.ID)
				}
			})
		}
	}
}

// --- Fragment frames: header band, coverage, self-messages, nesting, gutter ---

var fragFonts = seqlayout.LayoutFonts{Family: "Inter", HeaderSize: 14, LabelSize: 12, FragLabelSize: 11}

type namedProfile struct {
	name string
	p    seqlayout.Profile
}

func screenAndText() []namedProfile {
	return []namedProfile{{"screen", seqlayout.ScreenProfile(fragFonts)}, {"text", seqlayout.TextProfile()}}
}

// layOut parses spec and lays it out, normalized, under p.
func layOut(t *testing.T, spec string, p seqlayout.Profile) *model.PositionedSequence {
	t.Helper()
	d, err := schema.ParseSequence([]byte(spec))
	require.NoError(t, err)
	ps := seqlayout.LayoutWithProfile(*d, p)
	seqlayout.NormalizeSequenceWithProfile(ps, p)
	return ps
}

// box is an axis-aligned rectangle by its corners.
type box struct{ x0, y0, x1, y1 float64 }

func (b box) intersects(o box) bool {
	return b.x0 < o.x1 && o.x0 < b.x1 && b.y0 < o.y1 && o.y0 < b.y1
}

// within reports whether b lies inside o with at least inset on every side.
func (b box) within(o box, inset float64) bool {
	const eps = 1e-9
	return b.x0-o.x0 >= inset-eps && o.x1-b.x1 >= inset-eps && b.y0-o.y0 >= inset-eps && o.y1-b.y1 >= inset-eps
}

func frameBox(f model.PositionedFragment) box { return box{f.X, f.Y, f.X + f.Width, f.Y + f.Height} }

func tabBox(f model.PositionedFragment) box {
	return box{f.X, f.Y, f.X + f.TabWidth, f.Y + f.TabHeight}
}

// guardBox is the box of a section's guard text, measured with the profile.
func guardBox(s model.PositionedFragmentSection, p seqlayout.Profile) box {
	_, h := p.MeasureText("["+s.Label+"]", p.Fonts.FragLabelSize, p.Fonts.Family)
	return box{s.LabelX, s.LabelY - h/2, s.LabelX + s.LabelWidth, s.LabelY + h/2}
}

// messageLabelBox is the box of a message's label, measured with the
// profile: centered on the arrow, or right of a self-message's loop.
func messageLabelBox(it model.PositionedInteraction, p seqlayout.Profile) (box, bool) {
	if it.Label == "" {
		return box{}, false
	}
	w, h := p.MeasureText(it.Label, p.Fonts.LabelSize, p.Fonts.Family)
	if it.IsSelf {
		left := it.SelfPoints[1].X + p.SelfLabelGap
		cy := (it.SelfPoints[0].Y + it.SelfPoints[2].Y) / 2
		return box{left, cy - h/2, left + w, cy + h/2}, true
	}
	cx := (it.FromX + it.ToX) / 2
	return box{cx - w/2, it.Y - h/2, cx + w/2, it.Y + h/2}, true
}

// nestTop is how far below an outer frame's line an inner frame's top must
// sit: the outer's header row and a gap on screen, one row in text art,
// and below them the further lines of the guard of the outer's section
// opening on that line (SQ2.3).
func nestTop(p seqlayout.Profile, outer model.PositionedFragment, section int) float64 {
	extra := float64(strings.Count(outer.Sections[section].Label, "\n"))
	lh := p.CellH
	if !p.TextMode() {
		lh = font.LineHeight(p.Fonts.FragLabelSize)
	}
	return max(p.FragmentPaddingY, outer.TabHeight+p.FragmentGuardGap) + extra*lh
}

const reproSpec = `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Shop"},{"id":"w","label":"Warehouse"}],
"interactions":[{"from":"c","to":"s","label":"order"},{"from":"s","to":"w","label":"reserve"},
{"from":"w","to":"s","label":"ok"},{"from":"s","to":"c","label":"out of stock"}],
"fragments":[{"type":"alt","over":["s","w"],"sections":[{"label":"in stock","start":1,"end":2},{"label":"out of stock","start":3,"end":3}]}]}`

// headerSpec has a three-section alt whose sections start on a plain
// message, a self-message and a message to an actor outside over, and an
// opt nested in its first section.
const headerSpec = `{"type":"sequence","actors":[{"id":"u","label":"User"},{"id":"w","label":"Web App"},{"id":"a","label":"API"}],
"interactions":[{"from":"u","to":"w","label":"submit the order form"},{"from":"w","to":"a","label":"create order"},
{"from":"a","to":"w","label":"201 created"},{"from":"w","to":"w","label":"validate the cart"},{"from":"w","to":"u","label":"rejected"},
{"from":"a","to":"u","label":"timed out"}],
"fragments":[{"type":"alt","over":["w","a"],"sections":[{"label":"accepted","start":1,"end":2},{"label":"invalid cart","start":3,"end":4},{"start":5,"end":5}]},
{"type":"opt","over":["w","a"],"sections":[{"label":"created","start":2,"end":2}]}]}`

// multiHeaderSpec is headerSpec with guards of two and three lines.
var multiHeaderSpec = strings.NewReplacer(`"accepted"`, `"accepted\nby the API"`, `"invalid cart"`, `"invalid\ncart\nitems"`,
	`"created"`, `"created\nnow"`).Replace(headerSpec)

// A section's line (the frame top or its divider) sits at least
// SectionTopInset above the section's first message, and that message's
// label clears the section's guard, of one line or several, and the
// operator tab.
func TestLayoutFragment_SectionHeaderClearsItsFirstMessage(t *testing.T) {
	p := seqlayout.ScreenProfile(fragFonts)
	for name, spec := range map[string]string{"one-line guards": headerSpec, "multi-line guards": multiHeaderSpec} {
		t.Run(name, func(t *testing.T) {
			ps := layOut(t, spec, p)
			starts := [][]int{{1, 3, 5}, {2}}
			require.Len(t, ps.Fragments, len(starts))
			for fi, f := range ps.Fragments {
				require.Len(t, f.Sections, len(starts[fi]))
				assert.Positive(t, f.TabWidth, "fragment %d has a tab", fi)
				assert.Positive(t, f.TabHeight, "fragment %d has a tab", fi)
				for k, s := range f.Sections {
					m := ps.Interactions[starts[fi][k]]
					assert.GreaterOrEqual(t, m.Y-s.Y, p.SectionTopInset,
						"fragment %d section %d: first message at %g, line at %g", fi, k, m.Y, s.Y)
					lb, ok := messageLabelBox(m, p)
					require.True(t, ok)
					if k == 0 {
						assert.False(t, lb.intersects(tabBox(f)), "fragment %d: the tab %+v meets the label %+v of %q", fi, tabBox(f), lb, m.Label)
					}
					if s.Label != "" {
						assert.Positive(t, s.LabelWidth, "fragment %d section %d guard width", fi, k)
						assert.False(t, lb.intersects(guardBox(s, p)), "fragment %d section %d: the guard %+v meets the label %+v of %q", fi, k, guardBox(s, p), lb, m.Label)
					}
				}
			}
		})
	}
}

// The frame covers both ends of every message in its sections,
// Client included though over leaves it out, and no message label lands
// on a guard.
func TestLayoutFragment_FrameCoversEveryMessageInItsSections(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			ps := layOut(t, reproSpec, np.p)
			require.Len(t, ps.Fragments, 1)
			f := ps.Fragments[0]
			for i := 1; i <= 3; i++ {
				m := ps.Interactions[i]
				assert.Less(t, f.X, min(m.FromX, m.ToX), "message %d %q starts inside the frame", i, m.Label)
				assert.Greater(t, f.X+f.Width, max(m.FromX, m.ToX), "message %d %q ends inside the frame", i, m.Label)
			}
			if np.name != "screen" {
				return
			}
			for i, m := range ps.Interactions {
				lb, ok := messageLabelBox(m, np.p)
				if !ok {
					continue
				}
				for k, s := range f.Sections {
					assert.False(t, lb.intersects(guardBox(s, np.p)), "message %d %q meets section %d's guard", i, m.Label, k)
				}
			}
		})
	}
}

// selfSpec ends an alt's first section, and the alt itself, on a
// self-message, and puts a self-message alone in an opt over its actor.
const selfSpec = `{"type":"sequence","actors":[{"id":"u","label":"User"},{"id":"w","label":"Web App"},{"id":"a","label":"API"}],
"interactions":[{"from":"u","to":"w","label":"open"},{"from":"w","to":"a","label":"fetch"},
{"from":"w","to":"w","label":"render the whole list"},{"from":"a","to":"w","label":"stale"},{"from":"w","to":"w","label":"cache it"},
{"from":"w","to":"w","label":"render list"},{"from":"u","to":"w","label":"done"}],
"fragments":[{"type":"alt","over":["w","a"],"sections":[{"label":"fresh","start":1,"end":2},{"label":"stale","start":3,"end":4}]},
{"type":"opt","over":["w"],"sections":[{"label":"items found","start":5,"end":5}]}]}`

// A self-message's loop and its label lie inside its frame, and
// above the next section's divider.
func TestLayoutFragment_FrameHoldsASelfMessageAndItsLabel(t *testing.T) {
	ranges := [][2]int{{1, 4}, {5, 5}}
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			ps := layOut(t, selfSpec, np.p)
			require.Len(t, ps.Fragments, len(ranges))
			for fi, f := range ps.Fragments {
				fb := frameBox(f)
				for i := ranges[fi][0]; i <= ranges[fi][1]; i++ {
					m := ps.Interactions[i]
					if !m.IsSelf {
						continue
					}
					loop := box{m.SelfPoints[0].X, m.SelfPoints[0].Y, m.SelfPoints[1].X, m.SelfPoints[2].Y}
					assert.True(t, loop.within(fb, 1e-6), "fragment %d: the loop of %q %+v sticks out of the frame %+v", fi, m.Label, loop, fb)
					lb, _ := messageLabelBox(m, np.p)
					assert.True(t, lb.within(fb, 1e-6), "fragment %d: the label of %q %+v sticks out of the frame %+v", fi, m.Label, lb, fb)
				}
			}
			alt := ps.Fragments[0]
			self := ps.Interactions[2]
			lb, _ := messageLabelBox(self, np.p)
			assert.Less(t, max(self.SelfPoints[2].Y, lb.y1), alt.Sections[1].Y, "the loop ending the first section stays above the divider")
		})
	}
}

// nestedCase is an outer frame with one inner frame; divider is the outer's
// section starting on the inner's first message, or -1.
type nestedCase struct {
	name         string
	spec         string
	outer, inner int
	divider      int
}

var nestedCases = []nestedCase{
	{"an opt over fewer actors", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
		"interactions":[{"from":"a","to":"b","label":"one"},{"from":"b","to":"c","label":"two"},{"from":"c","to":"b","label":"three","style":"dashed"},{"from":"b","to":"a","label":"four","style":"dashed"}],
		"fragments":[{"type":"loop","over":["a","b","c"],"sections":[{"label":"each","start":0,"end":3}]},
		{"type":"opt","over":["b","c"],"sections":[{"label":"maybe","start":1,"end":2}]}]}`, 0, 1, -1},
	{"an opt over the same actors with a longer guard", `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"}],
		"interactions":[{"from":"c","to":"s","label":"submit job"},{"from":"c","to":"s","label":"poll status"},{"from":"s","to":"c","label":"result","style":"dashed"}],
		"fragments":[{"type":"loop","over":["c","s"],"sections":[{"label":"until done","start":1,"end":2}]},
		{"type":"opt","over":["c","s"],"sections":[{"label":"job finished","start":2,"end":2}]}]}`, 0, 1, -1},
	{"two frames starting on the same message", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"hello"},{"from":"a","to":"b","label":"one"},{"from":"b","to":"a","label":"two"},{"from":"a","to":"b","label":"three"}],
		"fragments":[{"type":"loop","over":["a","b"],"sections":[{"label":"each","start":1,"end":3}]},
		{"type":"opt","over":["a","b"],"sections":[{"label":"first only","start":1,"end":2}]}]}`, 0, 1, -1},
	{"an opt starting the outer's second section", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"one"},{"from":"b","to":"a","label":"two"},{"from":"a","to":"b","label":"three"},{"from":"b","to":"a","label":"four"}],
		"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"ok","start":0,"end":1},{"label":"retry","start":2,"end":3}]},
		{"type":"opt","over":["a","b"],"sections":[{"label":"again","start":2,"end":3}]}]}`, 0, 1, 1},
	{"two frames starting on the same message, with two-line guards", multiNestedSpec, 0, 1, -1},
	{"an opt starting the outer's second section, with two-line guards", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"one"},{"from":"b","to":"a","label":"two"},{"from":"a","to":"b","label":"three"},{"from":"b","to":"a","label":"four"}],
		"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"ok\nnow","start":0,"end":1},{"label":"retry\nlater","start":2,"end":3}]},
		{"type":"opt","over":["a","b"],"sections":[{"label":"again\nonce","start":2,"end":3}]}]}`, 0, 1, 1},
}

// An outer frame contains each inner frame with FragmentPaddingX left and
// right, FragmentPaddingY below and its header row above; a divider of
// the outer above an inner frame starting there keeps the same room; and
// the outer's guards and tab stay off the inner frame.
func TestLayoutFragment_NestedFrameIsInsetInItsParent(t *testing.T) {
	for _, c := range nestedCases {
		for _, np := range screenAndText() {
			t.Run(c.name+"/"+np.name, func(t *testing.T) {
				p := np.p
				ps := layOut(t, c.spec, p)
				outer, inner := ps.Fragments[c.outer], ps.Fragments[c.inner]
				ob, ib := frameBox(outer), frameBox(inner)
				const eps = 1e-9
				assert.GreaterOrEqual(t, ib.x0-ob.x0, p.FragmentPaddingX-eps, "left inset: outer %+v inner %+v", ob, ib)
				assert.GreaterOrEqual(t, ob.x1-ib.x1, p.FragmentPaddingX-eps, "right inset: outer %+v inner %+v", ob, ib)
				assert.GreaterOrEqual(t, ob.y1-ib.y1, p.FragmentPaddingY-eps, "bottom inset: outer %+v inner %+v", ob, ib)
				assert.GreaterOrEqual(t, ib.y0-ob.y0, nestTop(p, outer, 0)-eps, "top inset: outer %+v inner %+v", ob, ib)
				if c.divider >= 0 {
					d := outer.Sections[c.divider]
					assert.GreaterOrEqual(t, ib.y0-d.Y, nestTop(p, outer, c.divider)-eps, "the divider at %g sits above the inner top %g", d.Y, ib.y0)
				}
				if np.name == "screen" {
					assert.False(t, tabBox(outer).intersects(ib), "the outer's tab meets the inner frame")
					for k, s := range outer.Sections {
						if s.Label != "" {
							assert.False(t, guardBox(s, p).intersects(ib), "the outer's guard %d meets the inner frame", k)
						}
					}
				}
			})
		}
	}
}

// Every frame starting on a message reserves its own header room: two
// frames opening on the same message sit as far below the previous one
// as a lone frame does.
func TestLayoutFragment_FramesOpeningTogetherEachGetHeaderRoom(t *testing.T) {
	c := nestedCases[2]
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			ps := layOut(t, c.spec, p)
			prev := ps.Interactions[0]
			lone := p.InteractionSpacingY + p.FragmentHeaderHeight - p.SectionTopInset
			assert.GreaterOrEqual(t, ps.Fragments[c.outer].Y-prev.Y, lone-1e-9,
				"the outer frame opens %g below the previous message, a lone frame %g", ps.Fragments[c.outer].Y-prev.Y, lone)
		})
	}
}

// The tab and every guard lie inside the frame and left of the leftmost
// lifeline the frame spans; the first guard sits right of the tab.
func TestLayoutFragment_HeaderSitsLeftOfTheLeftmostSpannedLifeline(t *testing.T) {
	p := seqlayout.ScreenProfile(fragFonts)
	for name, spec := range map[string]string{"repro": reproSpec, "header": headerSpec, "self": selfSpec, "nested": nestedCases[1].spec,
		"multi-line header": multiHeaderSpec, "multi-line nested": multiNestedSpec, "multi-line guards": multiGuardSpec(12)} {
		t.Run(name, func(t *testing.T) {
			ps := layOut(t, spec, p)
			for fi, f := range ps.Fragments {
				leftmost := f.X + f.Width
				for _, a := range ps.Actors {
					if a.LineX > f.X && a.LineX < f.X+f.Width {
						leftmost = min(leftmost, a.LineX)
					}
				}
				assert.Less(t, f.X+f.TabWidth, leftmost, "fragment %d: the tab ends left of the lifeline at %g", fi, leftmost)
				for k, s := range f.Sections {
					if s.Label == "" {
						continue
					}
					assert.Greater(t, s.LabelX, f.X, "fragment %d section %d: the guard starts inside the frame", fi, k)
					assert.Less(t, s.LabelX+s.LabelWidth, leftmost, "fragment %d section %d: the guard ends left of the lifeline at %g", fi, k, leftmost)
					if k == 0 {
						assert.GreaterOrEqual(t, s.LabelX, f.X+f.TabWidth, "fragment %d: the first guard sits right of the tab", fi)
					}
				}
			}
		})
	}
}

// showcaseSpec has frames whose span starts right of the first actor: a
// loop over web..db holding a par over api..db, an opt over web alone with
// a self-message, an alt over web and api.
const showcaseSpec = `{"type":"sequence","actors":[{"id":"user","label":"User"},{"id":"web","label":"Web App"},{"id":"api","label":"API"},{"id":"db","label":"Database"}],
"interactions":[{"from":"user","to":"web","label":"open catalog"},{"from":"web","to":"api","label":"GET /items"},{"from":"api","to":"db","label":"SELECT items"},
{"from":"db","to":"api","label":"rows","style":"dashed"},{"from":"api","to":"web","label":"200 items","style":"dashed"},{"from":"web","to":"web","label":"render list"},
{"from":"user","to":"web","label":"click buy"},{"from":"web","to":"api","label":"POST /orders"},{"from":"api","to":"web","label":"409 conflict"},{"from":"api","to":"web","label":"201 created"}],
"fragments":[{"type":"loop","over":["web","db"],"sections":[{"label":"each page","start":1,"end":4}]},
{"type":"par","over":["api","db"],"sections":[{"label":"query","start":2,"end":2},{"label":"result","start":3,"end":3}]},
{"type":"opt","over":["web"],"sections":[{"label":"items found","start":5,"end":5}]},
{"type":"alt","over":["web","api"],"sections":[{"label":"out of stock","start":8,"end":8},{"label":"in stock","start":9,"end":9}]}]}`

// A frame's left side, out in the gutter its header needs on screen, and
// its right side, out past a self-message's label, keep clear of the
// lifelines beside its span: FragmentPaddingX and half an activation bar
// on screen, three columns in text art (SQ1.1). The actors move apart to
// make room. In text art a header wider than the span may carry the right
// side past a lifeline beside it (SQ1.3), so only the left side is checked
// there; TestLayoutFragment_TextFrameSidesKeepTwoColumnsFromEveryLifeline
// checks both.
func TestLayoutFragment_FrameClearsTheLifelinesBesideItsSpan(t *testing.T) {
	for _, np := range screenAndText() {
		p := np.p
		clearance := p.FragmentPaddingX + p.ActivationWidth/2
		if p.TextMode() {
			clearance = 3 * p.CellW
		}
		for name, spec := range map[string]string{"showcase": showcaseSpec, "self": selfSpec, "nested": nestedCases[0].spec, "header": headerSpec} {
			t.Run(np.name+"/"+name, func(t *testing.T) {
				d, err := schema.ParseSequence([]byte(spec))
				require.NoError(t, err)
				ps := layOut(t, spec, p)
				for fi, f := range ps.Fragments {
					// The actors the frame spans: over and every actor its
					// messages touch (no case here nests a wider frame).
					leftmost, rightmost := len(d.Actors), -1
					spanned := func(id string) {
						for i, a := range d.Actors {
							if a.ID == id {
								leftmost, rightmost = min(leftmost, i), max(rightmost, i)
							}
						}
					}
					fr := d.Fragments[fi]
					for _, id := range fr.Over {
						spanned(id)
					}
					for i := fr.Sections[0].Start; i <= fr.Sections[len(fr.Sections)-1].End; i++ {
						spanned(d.Interactions[i].From)
						spanned(d.Interactions[i].To)
					}
					for _, a := range ps.Actors[:leftmost] {
						assert.GreaterOrEqual(t, f.X-a.LineX, clearance-1e-9,
							"fragment %d (%s): its left side at %g is %g right of the %s lifeline", fi, f.Type, f.X, f.X-a.LineX, a.ID)
					}
					if p.TextMode() {
						continue
					}
					for _, a := range ps.Actors[rightmost+1:] {
						assert.GreaterOrEqual(t, a.LineX-(f.X+f.Width), clearance-1e-9,
							"fragment %d (%s): its right side at %g is %g left of the %s lifeline", fi, f.Type, f.X+f.Width, a.LineX-(f.X+f.Width), a.ID)
					}
				}
			})
		}
	}
}

// Three frames closing together on a message, a self-message or not, keep
// the next message and its label below the outermost frame's bottom, and
// a frame opening on that next message below it too.
func TestLayoutFragment_FramesClosingTogetherClearTheNextMessage(t *testing.T) {
	for _, self := range []bool{false, true} {
		to := "b"
		if self {
			to = "a"
		}
		spec := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
			"interactions":[{"from":"a","to":"b","label":"one"},{"from":"a","to":"` + to + `","label":"two"},{"from":"b","to":"a","label":"the next message"},{"from":"a","to":"b","label":"four"}],
			"fragments":[{"type":"loop","over":["a","b"],"sections":[{"label":"each","start":0,"end":1}]},
			{"type":"opt","over":["a","b"],"sections":[{"label":"maybe","start":1,"end":1}]},
			{"type":"break","over":["a","b"],"sections":[{"label":"stop","start":1,"end":1}]},
			{"type":"opt","over":["a","b"],"sections":[{"label":"after","start":3,"end":3}]}]}`
		for _, np := range screenAndText() {
			t.Run(fmt.Sprintf("self=%v/%s", self, np.name), func(t *testing.T) {
				ps := layOut(t, spec, np.p)
				outer := ps.Fragments[0]
				bottom := outer.Y + outer.Height
				next := ps.Interactions[2]
				lb, _ := messageLabelBox(next, np.p)
				assert.Less(t, bottom, lb.y0, "the outer frame closes at %g, above the next label at %g", bottom, lb.y0)
				assert.Less(t, bottom, ps.Fragments[3].Y, "the outer frame closes above the next frame")
			})
		}
	}
}

// A chain of coincident frames costs a pass, not a call per nesting path:
// 40 opt frames over the same two actors and message lay out at once, each
// inside the one declared before it.
func TestLayoutFragment_CoincidentFramesLayOutQuickly(t *testing.T) {
	const n = 40
	frags := make([]string, n)
	for i := range frags {
		frags[i] = `{"type":"opt","over":["a","b"],"sections":[{"label":"f","start":0,"end":0}]}`
	}
	spec := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
		"interactions":[{"from":"a","to":"b","label":"one"},{"from":"b","to":"c","label":"two"}],
		"fragments":[` + strings.Join(frags, ",") + `]}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			start := time.Now()
			ps := layOut(t, spec, np.p)
			assert.Less(t, time.Since(start), 2*time.Second)
			require.Len(t, ps.Fragments, n)
			for i := 1; i < n; i++ {
				o, in := ps.Fragments[i-1], ps.Fragments[i]
				assert.Less(t, o.X, in.X, "fragment %d lies inside fragment %d (left)", i, i-1)
				assert.Greater(t, o.X+o.Width, in.X+in.Width, "fragment %d lies inside fragment %d (right)", i, i-1)
				assert.Less(t, o.Y, in.Y, "fragment %d lies inside fragment %d (top)", i, i-1)
				assert.Greater(t, o.Y+o.Height, in.Y+in.Height, "fragment %d lies inside fragment %d (bottom)", i, i-1)
			}
		})
	}
}

// A message across several actors gets its label's room between its own
// lifelines, as a message between neighbors does.
func TestLayout_AMessageAcrossActorsHasRoomForItsLabel(t *testing.T) {
	const label = "fetch the whole user profile now"
	const spec = `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
"interactions":[{"from":"a","to":"c","label":"` + label + `"},{"from":"c","to":"a","label":"profile"}]}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			ps := layOut(t, spec, np.p)
			lw, _ := np.p.MeasureText(label, np.p.Fonts.LabelSize, np.p.Fonts.Family)
			assert.GreaterOrEqual(t, ps.Actors[2].LineX-ps.Actors[0].LineX, lw+2*np.p.ActorPaddingX)
		})
	}
}

// guardSpec is three actors and an alt over the first two whose first
// guard is n runes long and its second 2n: as n grows the header rows
// outgrow the span, and some end just left of the third lifeline, some on
// it, some past it.
func guardSpec(n int) string {
	guard := strings.Repeat("x", n)
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],` +
		`"interactions":[{"from":"a","to":"b","label":"go"},{"from":"b","to":"a","label":"back"},{"from":"b","to":"c","label":"on"}],` +
		`"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"` + guard + `","start":0,"end":0},{"label":"` + guard + guard + `","start":1,"end":1}]}]}`
}

// deepSpec nests seven frames over the second and third of three actors,
// each a column left of the one inside it: without the actors moving
// apart, the outermost one's left side would come within two columns of
// the first lifeline.
func deepSpec() string {
	frames := make([]string, 7)
	for i := range frames {
		frames[i] = `{"type":"loop","over":["b","c"],"sections":[{"start":0,"end":0}]}`
	}
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],` +
		`"interactions":[{"from":"b","to":"c","label":"m"}],"fragments":[` + strings.Join(frames, ",") + `]}`
}

// textFrameSpecs are the specs the text-art frame rules (SQ1) are checked
// on: the frame cases above, deepSpec, and guardSpec's and multiGuardSpec's
// sweeps.
func textFrameSpecs() map[string]string {
	specs := map[string]string{"showcase": showcaseSpec, "self": selfSpec, "nested": nestedCases[0].spec, "header": headerSpec, "deep": deepSpec(),
		"multi-line nested": multiNestedSpec}
	for n := 0; n <= 40; n++ {
		specs[fmt.Sprintf("guard %d", n)] = guardSpec(n)
		specs[fmt.Sprintf("multi-line guard %d", n)] = multiGuardSpec(n)
	}
	return specs
}

// SQ1.1: in text art two blank columns lie between each side of a frame and
// every lifeline, inside the frame or outside it.
func TestLayoutFragment_TextFrameSidesKeepTwoColumnsFromEveryLifeline(t *testing.T) {
	p := seqlayout.TextProfile()
	for name, spec := range textFrameSpecs() {
		t.Run(name, func(t *testing.T) {
			ps := layOut(t, spec, p)
			for fi, f := range ps.Fragments {
				// Each side's column, by its left edge: the right side is
				// drawn in the cell left of the frame's right edge.
				for _, side := range []float64{f.X, f.X + f.Width - p.CellW} {
					for _, a := range ps.Actors {
						assert.GreaterOrEqual(t, math.Abs(a.LineX-side), 3*p.CellW,
							"fragment %d (%s): a side at column %g, the %s lifeline at %g", fi, f.Type, side/p.CellW, a.ID, a.LineX/p.CellW)
					}
				}
			}
		})
	}
}

// SQ1.5: in text art a frame's left side lies at least seven columns left
// of the first lifeline inside it, six blank columns between them, so that
// lifeline crosses a header row past its first runes: ╔══ alt [ on the
// space after a three-rune type.
func TestLayoutFragment_TextFrameLeftSideKeepsSevenColumnsFromItsFirstLifeline(t *testing.T) {
	p := seqlayout.TextProfile()
	for name, spec := range textFrameSpecs() {
		t.Run(name, func(t *testing.T) {
			ps := layOut(t, spec, p)
			for fi, f := range ps.Fragments {
				first := math.Inf(1)
				for _, a := range ps.Actors {
					if a.LineX > f.X {
						first = min(first, a.LineX)
					}
				}
				assert.GreaterOrEqual(t, first-f.X, 7*p.CellW,
					"fragment %d (%s): its left side at column %g, the first lifeline inside at %g", fi, f.Type, f.X/p.CellW, first/p.CellW)
			}
		})
	}
}

// SQ1.2, SQ2.3: a text frame is at least as wide as its header rows: both
// corners, two border runes on each side, and its top row's or a divider's
// text, and each further row of a guard of several lines, which starts in
// the column of the first line's text.
func TestLayoutFragment_TextFrameFitsItsHeaderRows(t *testing.T) {
	p := seqlayout.TextProfile()
	for name, spec := range textFrameSpecs() {
		t.Run(name, func(t *testing.T) {
			ps := layOut(t, spec, p)
			for fi, f := range ps.Fragments {
				type header struct {
					rows []string
					lead string
				}
				var headers []header
				rows, lead := model.FragmentHeader(f.Type, f.Sections[0].Label)
				headers = append(headers, header{rows, lead})
				for _, s := range f.Sections[1:] {
					if s.Label != "" {
						rows, lead := model.FragmentGuard(s.Label)
						headers = append(headers, header{rows, lead})
					}
				}
				for _, h := range headers {
					for i, r := range h.rows {
						w := cells.Width(r)
						if i > 0 {
							w += cells.Width(h.lead)
						}
						need := float64(w+2*(1+model.FragmentHeaderMargin)) * p.CellW
						assert.GreaterOrEqual(t, f.Width, need, "fragment %d (%s): row %d %q", fi, f.Type, i, r)
					}
				}
			}
		})
	}
}

// SQ1.3: text art never moves the actors for a frame's header: the
// lifelines stand where they do with no guard, whatever the guards' length
// or line count.
func TestLayoutFragment_TextHeadersNeverMoveTheActors(t *testing.T) {
	p := seqlayout.TextProfile()
	lines := func(ps *model.PositionedSequence) []float64 {
		var x []float64
		for _, a := range ps.Actors {
			x = append(x, a.LineX)
		}
		return x
	}
	want := lines(layOut(t, guardSpec(0), p))
	for n := 1; n <= 40; n++ {
		assert.Equal(t, want, lines(layOut(t, guardSpec(n), p)), "guards of %d and %d runes", n, 2*n)
		assert.Equal(t, want, lines(layOut(t, multiGuardSpec(n), p)), "guards of two lines, the second of %d and %d runes", n, 2*n)
	}
}

// --- Text blocks: multi-line actors and messages (SQ2) ---

// SQ2.1: an actor's header box is its label's block plus the actor
// padding, and every header takes the tallest one's height, so every
// lifeline starts level and the footers, drawn at the headers' height,
// match.
func TestLayout_ActorHeadersShareTheTallestHeight(t *testing.T) {
	const spec = `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"g","label":"API\nGateway"}],
"interactions":[{"from":"c","to":"g","label":"call"}]}`
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			header := func(label string) float64 {
				_, h := p.MeasureText(label, p.Fonts.HeaderSize, p.Fonts.Family)
				return max(h+2*p.ActorPaddingY, p.ActorMinHeight)
			}
			want := header("API\nGateway")
			require.Greater(t, want, header("Client"), "the two-line header is the taller one")
			ps := layOut(t, spec, p)
			for _, a := range ps.Actors {
				assert.InDelta(t, want, a.BoxH, 1e-9, "%s's header takes the two-line header's height", a.ID)
				assert.InDelta(t, ps.Actors[0].LineTop, a.LineTop, 1e-9, "%s's lifeline starts level", a.ID)
			}
		})
	}
}

// blockSpec is three messages between two actors, the first and the last
// labelled label and the middle one "reply"; the first and the last are
// self-messages on a when self, and when framed an alt holds the first two
// in one section and the last in another.
func blockSpec(label string, self, framed bool) string {
	end := "b"
	if self {
		end = "a"
	}
	s := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[` +
		`{"from":"a","to":"` + end + `","label":"` + label + `"},{"from":"b","to":"a","label":"reply"},` +
		`{"from":"a","to":"` + end + `","label":"` + label + `"}]`
	if framed {
		s += `,"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"first","start":0,"end":1},{"label":"then","start":2,"end":2}]}]`
	}
	return s + "}"
}

// labelBlock is the top and the bottom of a message's label block as SQ2.2
// places it: on screen centered on the arrow, or on a self-message's loop's
// middle; in text one row per line, centered on that row, the extra line
// above it for an even count.
func labelBlock(it model.PositionedInteraction, p seqlayout.Profile) (top, bottom float64) {
	mid := it.Y
	if it.IsSelf {
		mid = (it.SelfPoints[0].Y + it.SelfPoints[2].Y) / 2
	}
	if p.TextMode() {
		n := strings.Count(it.Label, "\n") + 1
		return mid - float64(n/2)*p.CellH, mid + float64((n-1)/2+1)*p.CellH
	}
	_, h := p.MeasureText(it.Label, p.Fonts.LabelSize, p.Fonts.Family)
	return mid - h/2, mid + h/2
}

// clearances lists, top to bottom, the room between consecutive things a
// message's label block keeps clear of: the header boxes' bottom, every
// label block, every section's line (the frame's top or a divider), every
// frame's bottom line and the lifelines' bottom. In text art a frame's
// line takes its row.
func clearances(ps *model.PositionedSequence, p seqlayout.Profile) []float64 {
	type span struct{ top, bottom float64 }
	row := 0.0
	if p.TextMode() {
		row = p.CellH
	}
	spans := []span{{ps.Actors[0].LineTop, ps.Actors[0].LineTop}, {ps.Actors[0].LineBottom, ps.Actors[0].LineBottom}}
	for _, it := range ps.Interactions {
		top, bottom := labelBlock(it, p)
		spans = append(spans, span{top, bottom})
	}
	for _, f := range ps.Fragments {
		for _, s := range f.Sections {
			spans = append(spans, span{s.Y, s.Y + row})
		}
		spans = append(spans, span{f.Y + f.Height, f.Y + f.Height + row})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].top < spans[j].top })
	gaps := make([]float64, len(spans)-1)
	for i := range gaps {
		gaps[i] = spans[i+1].top - spans[i].bottom
	}
	return gaps
}

// SQ2.2: a step grows so that a multi-line message's label block keeps
// from its neighbors (the headers, the other messages' blocks, a frame's
// lines, the lifelines' end) the clearance a one-line label keeps there.
// On screen the block is centered on its arrow, so the step before it and
// the step after it each grow by half the extra height; in text art by
// one row per extra line on the side the block extends to, the extra line
// of an even count above.
func TestLayout_AMultiLineMessageMakesRoom(t *testing.T) {
	for _, np := range screenAndText() {
		p := np.p
		for _, n := range []int{2, 3, 4} {
			for _, self := range []bool{false, true} {
				for _, framed := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%d lines/self=%v/framed=%v", np.name, n, self, framed), func(t *testing.T) {
						ps := layOut(t, blockSpec(strings.Repeat(`line\n`, n-1)+"line", self, framed), p)
						ctl := layOut(t, blockSpec("line", self, framed), p)
						assert.InDeltaSlice(t, clearances(ctl, p), clearances(ps, p), 1e-9,
							"every block keeps the clearance a one-line label keeps")

						above, below := 0.0, 0.0
						if p.TextMode() {
							above, below = float64(n/2)*p.CellH, float64((n-1)/2)*p.CellH
						} else {
							_, h := p.MeasureText(strings.Repeat("line\n", n-1)+"line", p.Fonts.LabelSize, p.Fonts.Family)
							_, h1 := p.MeasureText("line", p.Fonts.LabelSize, p.Fonts.Family)
							above, below = (h-h1)/2, (h-h1)/2
						}
						require.Positive(t, above, "the block extends above its row")
						steps := func(ps *model.PositionedSequence) []float64 {
							its := ps.Interactions
							return []float64{its[0].Y - ps.Actors[0].LineTop, its[1].Y - its[0].Y, its[2].Y - its[1].Y, ps.Actors[0].LineBottom - its[2].Y}
						}
						got, want := steps(ps), steps(ctl)
						for i, grow := range []float64{above, below, above, below} {
							assert.InDelta(t, want[i]+grow, got[i], 1e-9, "step %d grows by %g", i, grow)
						}
					})
				}
			}
		}
	}
}

// --- Text blocks: multi-line guards (SQ2.3) ---

// guardedSpec is three messages between two actors and an alt holding the
// last two, the first section guarded first and the second second.
func guardedSpec(first, second string) string {
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],` +
		`"interactions":[{"from":"a","to":"b","label":"login"},{"from":"b","to":"a","label":"token"},{"from":"b","to":"a","label":"retry"}],` +
		`"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"` + first + `","start":1,"end":1},{"label":"` + second + `","start":2,"end":2}]}]}`
}

// SQ2.3: a guard of several lines puts its section's first message one
// line height lower per extra line (one row in text art) than a one-line
// guard does, and everything after it too, while the line it hangs from,
// the frame's top or a divider, stays where it was: the room grows under
// the line. The operator tab stays one line tall, and on screen the
// guard's first line sits where the one-line guard sits.
func TestLayout_AMultiLineGuardPushesItsSection(t *testing.T) {
	for _, np := range screenAndText() {
		p := np.p
		lh := p.CellH
		if !p.TextMode() {
			lh = font.LineHeight(p.Fonts.FragLabelSize)
		}
		for _, tc := range []struct {
			name, first, second string
			section, extra      int // the multi-line section, and its extra lines
		}{
			{"first section, two lines", `valid\ntoken`, "expired", 0, 1},
			{"first section, three lines", `valid\nsigned\ntoken`, "expired", 0, 2},
			{"later section, two lines", "valid", `expired\ntoken`, 1, 1},
		} {
			t.Run(np.name+"/"+tc.name, func(t *testing.T) {
				one := func(s string) string { l, _, _ := strings.Cut(s, `\n`); return l }
				ps := layOut(t, guardedSpec(tc.first, tc.second), p)
				ctl := layOut(t, guardedSpec(one(tc.first), one(tc.second)), p)
				f, cf := ps.Fragments[0], ctl.Fragments[0]
				grow := float64(tc.extra) * lh

				assert.InDelta(t, cf.TabHeight, f.TabHeight, 1e-9, "the tab stays one line tall")
				assert.InDelta(t, ctl.Interactions[0].Y, ps.Interactions[0].Y, 1e-9, "the message before the frame stays")
				for k := range f.Sections {
					want := cf.Sections[k].Y
					if k > tc.section {
						want += grow
					}
					assert.InDelta(t, want, f.Sections[k].Y, 1e-9, "section %d's line", k)
				}
				for i := 1; i < len(ps.Interactions); i++ {
					want := ctl.Interactions[i].Y
					if i > tc.section {
						want += grow
					}
					assert.InDelta(t, want, ps.Interactions[i].Y, 1e-9, "message %d", i)
				}
				assert.InDelta(t, cf.Y+cf.Height+grow, f.Y+f.Height, 1e-9, "the frame's bottom moves down with its content")
				if !p.TextMode() {
					s, cs := f.Sections[tc.section], cf.Sections[tc.section]
					assert.InDelta(t, cs.LabelY, s.LabelY-grow/2, 1e-9, "the guard's first line sits where the one-line guard sits")
				}
			})
		}
	}
}

// multiGuardSpec is guardSpec with guards of two lines, "g" over n runes
// and "h" over 2n: as n grows the further rows outgrow the span.
func multiGuardSpec(n int) string {
	guard := strings.Repeat("x", n)
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],` +
		`"interactions":[{"from":"a","to":"b","label":"go"},{"from":"b","to":"a","label":"back"},{"from":"b","to":"c","label":"on"}],` +
		`"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"g\n` + guard + `","start":0,"end":0},{"label":"h\n` + guard + guard + `","start":1,"end":1}]}]}`
}

// multiNestedSpec is two frames opening on the same message, both with a
// guard of two lines.
const multiNestedSpec = `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],
"interactions":[{"from":"a","to":"b","label":"hello"},{"from":"a","to":"b","label":"one"},{"from":"b","to":"a","label":"two"},{"from":"a","to":"b","label":"three"}],
"fragments":[{"type":"loop","over":["a","b"],"sections":[{"label":"each\nitem","start":1,"end":3}]},
{"type":"opt","over":["a","b"],"sections":[{"label":"first\nonly","start":1,"end":2}]}]}`

func TestLayout_ASelfMessageLabelEndsBeforeTheNextLifeline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "self-label-spacing.json"))
	require.NoError(t, err)
	const long = "a fairly long self message label"
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			check := func(t *testing.T, spec string) {
				ps := layOut(t, spec, np.p)
				lb, ok := messageLabelBox(ps.Interactions[1], np.p)
				require.True(t, ok)
				assert.LessOrEqual(t, lb.x1+np.p.ActorPaddingX, ps.Actors[2].LineX,
					"the label ends ActorPaddingX before the next lifeline")
			}
			check(t, string(raw))
			// A multi-line label takes its widest line.
			check(t, strings.Replace(string(raw), long, "ok\\na fairly long self message label\\nx", 1))

			// Control: a self-message on the last actor moves no actor.
			last := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"m"},%s]}`
			base := layOut(t, fmt.Sprintf(last, `{"from":"a","to":"b","label":"n"}`), np.p)
			self := layOut(t, fmt.Sprintf(last, `{"from":"b","to":"b","label":"`+long+`"}`), np.p)
			assert.Equal(t, base.Actors[1].LineX, self.Actors[1].LineX)
		})
	}
}

// SQ2.2: in text, a message that crosses lifelines reserves its label's
// room, the widest line plus 2·ActorPaddingX, in its label gap: the gap
// next to its to actor, the last in the direction it travels. Web App to
// Audit Log crosses Auth Service, so the room lies between Auth Service
// and Audit Log; Audit Log to Web App puts it between Web App and Auth
// Service. The screen profile keeps the room between the message's own
// lifelines, which already hold it here, so the label moves no actor.
func TestLayout_ALongMessageReservesItsLabelInOneGap(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "crossing-label.json"))
	require.NoError(t, err)
	right := string(raw)
	left := strings.Replace(right, `"from": "web", "to": "audit"`, `"from": "audit", "to": "web"`, 1)
	require.NotEqual(t, right, left)
	const widest = "record a failed login"

	t.Run("text", func(t *testing.T) {
		p := seqlayout.TextProfile()
		lw, _ := p.MeasureText(widest, p.Fonts.LabelSize, p.Fonts.Family)
		room := lw + 2*p.ActorPaddingX
		for _, tc := range []struct {
			name, spec string
			gap        int // the label gap lies between actors gap and gap+1
		}{
			{"rightward", right, 1},
			{"leftward", left, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ps := layOut(t, tc.spec, p)
				assert.GreaterOrEqual(t, ps.Actors[tc.gap+1].LineX-ps.Actors[tc.gap].LineX, room,
					"the gap next to the message's to actor holds its widest line and the padding")
			})
		}
	})

	t.Run("screen control", func(t *testing.T) {
		p := seqlayout.ScreenProfile(fragFonts)
		lw, _ := p.MeasureText(widest, p.Fonts.LabelSize, p.Fonts.Family)
		room := lw + 2*p.ActorPaddingX
		unlabelled := layOut(t, strings.Replace(right, `record a failed login\nattempt`, "", 1), p)
		for _, spec := range []string{right, left} {
			ps := layOut(t, spec, p)
			assert.GreaterOrEqual(t, ps.Actors[2].LineX-ps.Actors[0].LineX, room, "the message's own lifelines hold the room")
			assert.Less(t, ps.Actors[2].LineX-ps.Actors[1].LineX, room, "no single gap is widened for it")
			for i := range ps.Actors {
				assert.Equal(t, unlabelled.Actors[i].LineX, ps.Actors[i].LineX, "the label moves no actor on screen")
			}
		}
	})
}

// SQ2.2 with SQ1.1: in text, a message across three gaps, from its first
// actor to its fourth or back, reserves its label's room, the widest line
// plus 2·ActorPaddingX, in the gap next to its to actor and no other: the
// other two gaps are the unlabelled message's. Inside a frame over all four
// actors the room is the same, and the frame's sides keep two blank
// columns from every lifeline.
func TestLayout_ACrossingLabelOverThreeGaps(t *testing.T) {
	p := seqlayout.TextProfile()
	const label = "a label wider than any gap"
	lw, _ := p.MeasureText(label, p.Fonts.LabelSize, p.Fonts.Family)
	room := lw + 2*p.ActorPaddingX
	spec := func(from, to, label, fragments string) string {
		return fmt.Sprintf(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"},{"id":"d","label":"D"}],
"interactions":[{"from":%q,"to":%q,"label":%q},{"from":"b","to":"c","label":"next"}],"fragments":[%s]}`, from, to, label, fragments)
	}
	gaps := func(ps *model.PositionedSequence) []float64 {
		var out []float64
		for i := 1; i < len(ps.Actors); i++ {
			out = append(out, ps.Actors[i].LineX-ps.Actors[i-1].LineX)
		}
		return out
	}
	for _, tc := range []struct {
		name, from, to string
		gap            int // the label gap lies between actors gap and gap+1
	}{
		{"rightward", "a", "d", 2},
		{"leftward", "d", "a", 0},
	} {
		for _, frame := range []string{"", `{"type":"opt","over":["a","d"],"sections":[{"label":"once","start":0,"end":0}]}`} {
			name := tc.name
			if frame != "" {
				name += " in a frame"
			}
			t.Run(name, func(t *testing.T) {
				ps := layOut(t, spec(tc.from, tc.to, label, frame), p)
				plain := layOut(t, spec(tc.from, tc.to, "", frame), p)
				got, want := gaps(ps), gaps(plain)
				require.Less(t, want[tc.gap], room, "the unlabelled gap is too narrow for the label")
				assert.GreaterOrEqual(t, got[tc.gap], room, "the gap next to the to actor holds the label and its padding")
				for i := range got {
					if i != tc.gap {
						assert.InDelta(t, want[i], got[i], 1e-9, "gap %d is the unlabelled message's", i)
					}
				}
				for fi, f := range ps.Fragments {
					for _, side := range []float64{f.X, f.X + f.Width - p.CellW} {
						for _, a := range ps.Actors {
							assert.GreaterOrEqual(t, math.Abs(a.LineX-side), 3*p.CellW,
								"fragment %d: a side at column %g, the %s lifeline at %g", fi, side/p.CellW, a.ID, a.LineX/p.CellW)
						}
					}
				}
			})
		}
	}
}

// --- Actor kind (SQ4) ---

// actorKindSpec is a participant Client, an actor labelled User of the
// given kind and a participant labelled gateway, a message between each
// pair of neighbors.
func actorKindSpec(kind, gateway string) string {
	return fmt.Sprintf(`{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"u","label":"User","kind":%q},{"id":"g","label":%q}],
"interactions":[{"from":"u","to":"c","label":"open"},{"from":"c","to":"g","label":"call"}]}`, kind, gateway)
}

// SQ4, SQ4.1, SQ4.2 and SQ2.1: an actor-kind header is as wide as a
// participant's box with the same label, so the actors are spaced as for
// participants, and its own height is the figure's, the gap and its label
// block's: three rows and one per label line in text. Every header takes
// the tallest header's height, the figure's beside one-line participants
// and a taller participant's beside the figure, so every lifeline starts
// level, under the headers.
func TestLayout_ActorKindSharesTheHeaderHeight(t *testing.T) {
	for _, np := range screenAndText() {
		t.Run(np.name, func(t *testing.T) {
			p := np.p
			block := func(label string) float64 {
				_, h := p.MeasureText(label, p.Fonts.HeaderSize, p.Fonts.Family)
				return h
			}
			box := func(label string) float64 { return max(block(label)+2*p.ActorPaddingY, p.ActorMinHeight) }
			figure := p.FigureHeight + p.FigureGap + block("User")
			if p.TextMode() {
				assert.InDelta(t, 4*p.CellH, figure, 1e-9, "a figure of three rows over a one-line label")
			}
			require.Greater(t, figure, box("Gateway"), "the figure is taller than a one-line box")

			ps := layOut(t, actorKindSpec("actor", "Gateway"), p)
			plain := layOut(t, actorKindSpec("participant", "Gateway"), p)
			assert.Equal(t, []model.ActorKind{model.ActorParticipant, model.ActorActor, model.ActorParticipant},
				[]model.ActorKind{ps.Actors[0].Kind, ps.Actors[1].Kind, ps.Actors[2].Kind})
			for i, a := range ps.Actors {
				assert.InDelta(t, figure, a.BoxH, 1e-9, "%s's header takes the figure's height", a.ID)
				assert.InDelta(t, a.BoxY+a.BoxH, a.LineTop, 1e-9, "%s's lifeline starts under its header", a.ID)
				assert.InDelta(t, ps.Actors[0].LineTop, a.LineTop, 1e-9, "%s's lifeline starts level", a.ID)
				assert.InDelta(t, plain.Actors[i].BoxW, a.BoxW, 1e-9, "%s's header is as wide as a participant's", a.ID)
				assert.InDelta(t, plain.Actors[i].LineX, a.LineX, 1e-9, "%s's lifeline is where a participant's is", a.ID)
			}
			assert.InDelta(t, plain.Actors[0].BoxH, box("Client"), 1e-9, "the control: participants alone keep their boxes' height")

			tall := layOut(t, actorKindSpec("actor", "API\nGateway\nService"), p)
			want := box("API\nGateway\nService")
			require.Greater(t, want, figure, "the three-line box is taller than the figure")
			for _, a := range tall.Actors {
				assert.InDelta(t, want, a.BoxH, 1e-9, "%s's header takes the three-line box's height", a.ID)
				assert.InDelta(t, tall.Actors[0].LineTop, a.LineTop, 1e-9, "%s's lifeline starts level", a.ID)
			}
		})
	}
}
