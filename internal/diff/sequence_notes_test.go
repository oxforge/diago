package diff

import (
	"strconv"
	"testing"

	"github.com/oxforge/diago/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noteActors are the actors of the note diffs: Client, Server and Queue.
const noteActors = `"actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"},{"id":"q","label":"Queue"}]`

// noteSeq is a sequence over noteActors whose interactions are steps.
func noteSeq(t *testing.T, steps string) *model.SequenceDiagram {
	t.Helper()
	return parseSeq(t, `{"type":"sequence",`+noteActors+`,"interactions":[`+steps+`]}`)
}

// SQ3: a note aligns on its strong key, its place, its actors and its
// text, then within a gap on its weak key, its place and its actors: the
// same note is the same, a note whose text changed is changed, a note only
// one side has is added or removed, and two notes that differ in place or
// actors never align as one, nor does a note with a message. A note over
// two actors names them in either order: its box spans both whichever
// comes first. The control is a plain message beside every note, which
// stays the same throughout.
func TestDiff_NoteAlignment(t *testing.T) {
	const (
		submit = `{"from":"c","to":"s","label":"submit"},`
		ok     = `{"from":"s","to":"c","label":"ok"}`
	)
	note := func(text, place string, actors ...string) string {
		s := `{"note":"` + text + `","actors":[`
		for i, a := range actors {
			if i > 0 {
				s += ","
			}
			s += `"` + a + `"`
		}
		s += `]`
		if place != "" {
			s += `,"place":"` + place + `"`
		}
		return s + `},`
	}
	for _, tc := range []struct {
		name          string
		before, after string
		want          [][3]any
	}{
		{"the same note", submit + note("validates", "", "s") + ok, submit + note("validates", "", "s") + ok,
			[][3]any{{Same, 0, 0}, {Same, 1, 1}, {Same, 2, 2}}},
		{"over two, in either order", submit + note("both", "", "c", "s") + ok, submit + note("both", "over", "s", "c") + ok,
			[][3]any{{Same, 0, 0}, {Same, 1, 1}, {Same, 2, 2}}},
		{"its text changed", submit + note("validates", "right", "s") + ok, submit + note("validates payload", "right", "s") + ok,
			[][3]any{{Same, 0, 0}, {Changed, 1, 1}, {Same, 2, 2}}},
		{"added", submit + ok, submit + note("queued", "left", "q") + ok,
			[][3]any{{Same, 0, 0}, {Added, -1, 1}, {Same, 1, 2}}},
		{"removed", submit + note("queued", "left", "q") + ok, submit + ok,
			[][3]any{{Same, 0, 0}, {Removed, 1, -1}, {Same, 2, 1}}},
		{"another place", submit + note("validates", "left", "s") + ok, submit + note("validates", "right", "s") + ok,
			[][3]any{{Same, 0, 0}, {Removed, 1, -1}, {Added, -1, 1}, {Same, 2, 2}}},
		{"another actor", submit + note("validates", "", "s") + ok, submit + note("validates", "", "q") + ok,
			[][3]any{{Same, 0, 0}, {Removed, 1, -1}, {Added, -1, 1}, {Same, 2, 2}}},
		{"two notes in one gap pair on place and actors", submit + note("a", "", "c") + note("b", "", "s") + ok,
			submit + note("b2", "", "s") + ok,
			[][3]any{{Same, 0, 0}, {Removed, 1, -1}, {Changed, 2, 1}, {Same, 3, 2}}},
		{"a note in a message's place", submit + note("checks", "", "s") + ok, submit + `{"from":"s","to":"s","label":"checks"},` + ok,
			[][3]any{{Same, 0, 0}, {Removed, 1, -1}, {Added, -1, 1}, {Same, 2, 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := noteSeq(t, tc.before), noteSeq(t, tc.after)
			assert.Equal(t, tc.want, steps(alignSequences(before, after)))
			u := BuildUnionSequence(before, after)
			for i, st := range u.Alignment.Steps {
				want := after.Interactions
				idx := st.AfterIdx
				if st.Status == Removed {
					want, idx = before.Interactions, st.BeforeIdx
				}
				assert.Equal(t, want[idx], u.Diagram.Interactions[i], "union step %d carries its side's content", i)
			}
		})
	}
}

// SQ3: a note counts in the interaction index a section's range names, so
// the union remaps a section holding a note through the alignment like one
// holding messages: a message added before the frame moves the section,
// and the note, changed or kept, stays inside it; a note added inside a
// section lies in the union's section, and a note removed from one stays
// inside the frame, before the next section's divider, as a removed
// message does.
func TestDiff_ANoteInsideASection(t *testing.T) {
	const before = `{"from":"c","to":"s","label":"submit"},{"from":"s","to":"c","label":"ok"},
 {"note":"shows a receipt","actors":["c"],"place":"left"},{"from":"s","to":"c","label":"rejected"}`
	alt := func(acceptedEnd int) string {
		return `"fragments":[{"type":"alt","over":["c","s"],"sections":[{"label":"accepted","start":1,"end":` +
			strconv.Itoa(acceptedEnd) + `},{"label":"rejected","start":` + strconv.Itoa(acceptedEnd+1) + `,"end":` + strconv.Itoa(acceptedEnd+1) + `}]}]`
	}
	seq := func(steps, frags string) *model.SequenceDiagram {
		return parseSeq(t, `{"type":"sequence",`+noteActors+`,"interactions":[`+steps+`],`+frags+`}`)
	}
	sectionSteps := func(u UnionSequence, k int) []string {
		require.Len(t, u.Diagram.Fragments, 1)
		sec := u.Diagram.Fragments[0].Sections[k]
		var out []string
		for i := sec.Start; i <= sec.End; i++ {
			it := u.Diagram.Interactions[i]
			out = append(out, it.Label+it.Note)
		}
		return out
	}

	t.Run("a message added before the frame, the note's text changed", func(t *testing.T) {
		after := seq(`{"from":"c","to":"s","label":"hello"},{"from":"c","to":"s","label":"submit"},{"from":"s","to":"c","label":"ok"},
 {"note":"shows the receipt","actors":["c"],"place":"left"},{"from":"s","to":"c","label":"rejected"}`,
			`"fragments":[{"type":"alt","over":["c","s"],"sections":[{"label":"accepted","start":2,"end":3},{"label":"rejected","start":4,"end":4}]}]`)
		u := BuildUnionSequence(seq(before, alt(2)), after)
		assert.Equal(t, []Status{Added, Same, Same, Changed, Same}, u.Interactions)
		assert.Equal(t, FragmentStatus{Status: Same, Sections: []Status{Same, Same}}, u.Fragments[0])
		assert.Equal(t, []string{"ok", "shows the receipt"}, sectionSteps(u, 0), "the changed note moves with its section")
		assert.Equal(t, []string{"rejected"}, sectionSteps(u, 1))
	})
	t.Run("a note added inside a section", func(t *testing.T) {
		u := BuildUnionSequence(seq(`{"from":"c","to":"s","label":"submit"},{"from":"s","to":"c","label":"ok"},{"from":"s","to":"c","label":"rejected"}`, alt(1)),
			seq(before, alt(2)))
		assert.Equal(t, []Status{Same, Same, Added, Same}, u.Interactions)
		assert.Equal(t, []string{"ok", "shows a receipt"}, sectionSteps(u, 0))
	})
	t.Run("a note removed from a section", func(t *testing.T) {
		u := BuildUnionSequence(seq(before, alt(2)),
			seq(`{"from":"c","to":"s","label":"submit"},{"from":"s","to":"c","label":"ok"},{"from":"s","to":"c","label":"rejected"}`, alt(1)))
		assert.Equal(t, []Status{Same, Same, Removed, Same}, u.Interactions)
		assert.Equal(t, []bool{false, false, true, false}, u.Removed, "the mask marks the removed note")
		assert.Equal(t, []string{"ok"}, sectionSteps(u, 0), "a kept section takes after's range, as with a removed message")
		assert.Equal(t, []string{"rejected"}, sectionSteps(u, 1), "the removed note stays inside the frame, before the next section's divider")
	})
}

// SQ3: the change list words a note by its place and its actors' labels,
// then its text quoted, one line each: `note over Server "text"`, `note
// over Client, Server "text"` across two, `note left of Client "text"`,
// `note right of Queue "text"`; a removed note names its actors by their
// before labels, as a removed message names its ends; a changed note lists
// its text as the field `note`. A note is a box in the change list, not a
// wire. The control: a message among them keeps its wording.
func TestSequenceChanges_NoteWording(t *testing.T) {
	before := parseSeq(t, `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"},{"id":"q","label":"Old Queue"}],
 "interactions":[{"from":"c","to":"s","label":"submit"},{"note":"checks cache","actors":["s"],"place":"right"},
  {"note":"gone","actors":["q"]},{"from":"s","to":"c","label":"ok"}]}`)
	after := parseSeq(t, `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"},{"id":"q","label":"Queue"}],
 "interactions":[{"from":"c","to":"s","label":"submit"},{"note":"validates","actors":["s"]},{"note":"retries\nevery 5s","actors":["c","s"]},
  {"note":"checks the cache","actors":["s"],"place":"right"},{"note":"waits","actors":["c"],"place":"left"},
  {"from":"s","to":"q","label":"enqueue"},{"note":"queued","actors":["q"],"place":"right"},{"from":"s","to":"c","label":"ok"}]}`)
	changes := SequenceChanges(BuildUnionSequence(before, after))
	assert.Equal(t, []string{
		`added: note over Server "validates"`,
		`added: note over Client, Server "retries\nevery 5s"`,
		`added: note left of Client "waits"`,
		`added: message Server -> Queue "enqueue"`,
		`added: note right of Queue "queued"`,
		`removed: note over Old Queue "gone"`,
		`changed: actor Queue: label "Old Queue" → "Queue"`,
		`changed: note right of Server: note "checks cache" → "checks the cache"`,
	}, Texts(changes))
	for _, c := range changes {
		assert.Equal(t, c.Text == `added: message Server -> Queue "enqueue"`, c.Wire, "%s: only the message is a wire", c.Text)
	}
}

// A text diff stamps a note's text with its status prefix, as it stamps a
// message's label: the note's text, never its empty label, so the box is
// sized for the prefix. The control: a same note and the union itself keep
// their text.
func TestStampSequenceLabels_StampsANotesText(t *testing.T) {
	before := noteSeq(t, `{"note":"kept","actors":["c"]},{"note":"old","actors":["s"],"place":"right"},{"note":"gone","actors":["q"]}`)
	after := noteSeq(t, `{"note":"kept","actors":["c"]},{"note":"new\ntext","actors":["s"],"place":"right"},{"note":"fresh","actors":["q"],"place":"left"}`)
	u := BuildUnionSequence(before, after)
	require.Equal(t, []Status{Same, Changed, Removed, Added}, u.Interactions)
	d := StampSequenceLabels(u)
	var notes, labels []string
	for _, it := range d.Interactions {
		notes, labels = append(notes, it.Note), append(labels, it.Label)
	}
	assert.Equal(t, []string{"kept", "~ new\ntext", "- gone", "+ fresh"}, notes)
	assert.Equal(t, []string{"", "", "", ""}, labels, "a note takes no label")
	assert.Equal(t, "new\ntext", u.Diagram.Interactions[1].Note, "the union itself is untouched")
}
