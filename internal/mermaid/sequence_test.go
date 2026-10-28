package mermaid

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseSeq imports body under a sequenceDiagram header, the body's first
// line being line 2.
func parseSeq(t *testing.T, body string) (schema.SequenceSpec, []Report) {
	t.Helper()
	return parseSeqSource(t, "sequenceDiagram\n"+body)
}

// parseSeqSource imports a whole sequence source into a valid spec.
func parseSeqSource(t *testing.T, src string) (schema.SequenceSpec, []Report) {
	t.Helper()
	res, err := Parse([]byte(src))
	require.NoError(t, err)
	require.Equal(t, KindSequence, res.Kind)
	requireValid(t, res.Kind, res.JSON)
	var spec schema.SequenceSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	return spec, res.Reports
}

func actor(id, label string) schema.ActorSpec { return schema.ActorSpec{ID: id, Label: label} }
func msg(from, to, label, style string) schema.InteractionSpec {
	return schema.InteractionSpec{From: from, To: to, Label: label, Style: style}
}
func section(label string, start, end int) schema.FragmentSectionSpec {
	return schema.FragmentSectionSpec{Label: label, Start: start, End: end}
}

func TestSequence_Participants(t *testing.T) {
	// participants, actor, as-labels, implicit declaration
	spec, reports := parseSeq(t, "participant W as Web App\nactor U as User\nU->>W: hi\nW-->>X: seen")
	assert.Equal(t, "sequence", spec.Type)
	user := actor("U", "User")
	user.Kind = "actor"
	assert.Equal(t, []schema.ActorSpec{actor("W", "Web App"), user, actor("X", "X")}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{msg("U", "W", "hi", ""), msg("W", "X", "seen", "dashed")}, spec.Interactions)
	assert.Empty(t, reports)
	// duplicate explicit participant
	pe := errOf(t, "sequenceDiagram\nparticipant A\nparticipant A")
	assert.Equal(t, 3, pe.Line)
	assert.Equal(t, `duplicate participant "A"`, pe.Message)
}

// SQ4: an `actor` declaration imports as an actor of the actor kind, its
// label kept, and reports nothing: diago draws it as a stick figure. The
// control: a `participant` imports with no kind and reports nothing too.
func TestTranslate_ActorKindWithoutAReport(t *testing.T) {
	res, err := Parse([]byte("sequenceDiagram\n    participant U as User\n    participant S\n    U->>S: request\n"))
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "a participant reports nothing")
	assert.NotContains(t, string(res.JSON), `"kind"`, "a participant names no kind")

	src, err := os.ReadFile(filepath.Join("testdata", "actor-kind.mmd"))
	require.NoError(t, err)
	res, err = Parse(src)
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "an actor reports nothing")
	requireValid(t, res.Kind, res.JSON)
	var spec schema.SequenceSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	assert.Equal(t, []schema.ActorSpec{{ID: "U", Label: "User", Kind: "actor"}, {ID: "S", Label: "Server"}}, spec.Actors)
	d, err := schema.ParseSequence(res.JSON)
	require.NoError(t, err)
	assert.Equal(t, "actor", d.Actors[0].Kind.String(), "the spec draws U as an actor")
}

func TestSequence_ArrowsAndActivations(t *testing.T) {
	// arrow kinds and activation marks; -) async arrow without dashes; the
	// dotted --) loses its dots (TestSequence_DottedAsyncIsReported)
	spec, reports := parseSeq(t, "A->>+B: q\nB--)C: fyi\nB-->>-A: r\nA-)B: ping")
	q, r := msg("A", "B", "q", ""), msg("B", "A", "r", "dashed")
	q.Activate, r.Deactivate = true, true
	assert.Equal(t, []schema.InteractionSpec{q, msg("B", "C", "fyi", "async"), r, msg("A", "B", "ping", "async")}, spec.Interactions)
	assert.Equal(t, []Report{{3, `dotted line of "--)" drawn solid`}}, reports)

	// sender/receiver ids containing "-" must not be mistaken for a lost-message arrow
	spec, reports = parseSeq(t, "web-app->>db: q\nsvc-xyz-->>web-app: r")
	assert.Equal(t, []schema.ActorSpec{actor("web-app", "web-app"), actor("db", "db"), actor("svc-xyz", "svc-xyz")}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{msg("web-app", "db", "q", ""), msg("svc-xyz", "web-app", "r", "dashed")}, spec.Interactions)
	assert.Empty(t, reports)
}

// Mermaid's open arrows draw no arrowhead: "->" on a solid line, "-->" on
// a dotted one. A diago message always has a head, so each imports as the
// nearest message, "->" solid and "-->" dashed, and reports the head on
// its line. Activation marks ride on them as on the other arrows, and an
// id may hold "-". The control: the headed "->>" and "-->>" report
// nothing.
func TestSequence_OpenArrows(t *testing.T) {
	const report = "open arrow drawn with a head"
	spec, reports := parseSeqSource(t, example(t, "open-arrow.mmd"))
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "hi", "")}, spec.Interactions)
	assert.Equal(t, reportsOn(report, 2), reports)

	spec, reports = parseSeqSource(t, example(t, "dotted-open-arrow.mmd"))
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "hi", "dashed")}, spec.Interactions)
	assert.Equal(t, reportsOn(report, 2), reports)

	spec, reports = parseSeq(t, "A->+B: q\nB-->-A: r\nweb-app->db-1: x\ndb-1 --> web-app : y\nA->>B: headed\nB-->>A: headed")
	assert.Equal(t, []schema.ActorSpec{actor("A", "A"), actor("B", "B"), actor("web-app", "web-app"), actor("db-1", "db-1")}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{
		activated(msg("A", "B", "q", "")), deactivated(msg("B", "A", "r", "dashed")),
		msg("web-app", "db-1", "x", ""), msg("db-1", "web-app", "y", "dashed"),
		msg("A", "B", "headed", ""), msg("B", "A", "headed", "dashed"),
	}, spec.Interactions)
	assert.Equal(t, reportsOn(report, 2, 3, 4, 5), reports)
}

// Mermaid's "--)" is an async message on a dotted line. diago has no
// dashed async style, so it imports as an async message, solid, and
// reports the lost dots on its line. The control: the solid "-)" imports
// as the same message and reports nothing.
func TestSequence_DottedAsyncIsReported(t *testing.T) {
	spec, reports := parseSeqSource(t, example(t, "dotted-async.mmd"))
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "event", "async")}, spec.Interactions)
	assert.Equal(t, []Report{{2, `dotted line of "--)" drawn solid`}}, reports)

	spec, reports = parseSeq(t, "A-)B: event\nB--)+A: back\nA-)-B: done")
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "event", "async"), activated(msg("B", "A", "back", "async")),
		deactivated(msg("A", "B", "done", "async"))}, spec.Interactions)
	assert.Equal(t, []Report{{3, `dotted line of "--)" drawn solid`}}, reports)
}

// A message's sender never ends in "-", as a Mermaid actor name cannot,
// so an arrow with an extra dash is not read as an actor "A-" and a known
// arrow. An arrow the importer does not know, between a sender and a
// receiver with a label, fails on its line, naming it. A line with no
// arrow keeps the generic error. The controls: "-->" and "-->>" are sent
// by A, and a "-" mark after an arrow still deactivates.
func TestSequence_UnknownArrowIsNamed(t *testing.T) {
	for _, c := range []struct{ src, arrow string }{
		{"A--->B: x", "--->"},
		{"A--->>B: x", "--->>"},
		{"A--->-B: x", "--->"},
		{"web-app ---) db: x", "---)"},
		{"A->>>B: x", "->>>"},
		{"A<<->>B: x", "<<->>"},
	} {
		pe := errOf(t, "sequenceDiagram\nA->>+B: first\n"+c.src)
		assert.Equal(t, 3, pe.Line, c.src)
		assert.Equal(t, `unsupported arrow "`+c.arrow+`"`, pe.Message, c.src)
	}
	for _, src := range []string{"A-B: x", "-->>B: x", "A->>B"} {
		pe := errOf(t, "sequenceDiagram\n"+src)
		assert.Equal(t, `expected a message, note, participant, block, or end near "`+src+`"`, pe.Message, src)
	}

	spec, reports := parseSeq(t, "A->>+B: q\nB-->-A: r\nA-->B: t\nA-->>B: s")
	assert.Equal(t, []schema.ActorSpec{actor("A", "A"), actor("B", "B")}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{activated(msg("A", "B", "q", "")), deactivated(msg("B", "A", "r", "dashed")),
		msg("A", "B", "t", "dashed"), msg("A", "B", "s", "dashed")}, spec.Interactions)
	assert.Equal(t, reportsOn("open arrow drawn with a head", 3, 4), reports)
}

// activated is m with its activate flag, deactivated with its deactivate
// flag.
func activated(m schema.InteractionSpec) schema.InteractionSpec   { m.Activate = true; return m }
func deactivated(m schema.InteractionSpec) schema.InteractionSpec { m.Deactivate = true; return m }

// SQ5.2: Mermaid's + and - marks and its activate and deactivate lines
// translate to the messages' activation flags with no report. In
// testdata/explicit-activations.mmd A->>+B activates the Server, B-->>-A
// deactivates it, and the activate A and deactivate A that follow, which
// would draw a bar of no height, cancel. The control: the same messages
// with no marks report nothing either.
func TestTranslate_ExplicitActivationsWithoutALossyReport(t *testing.T) {
	res, err := Parse([]byte("sequenceDiagram\n    participant A\n    participant B\n    A->>B: request\n    B-->>A: response\n"))
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "no marks, no report")

	src, err := os.ReadFile(filepath.Join("testdata", "explicit-activations.mmd"))
	require.NoError(t, err)
	res, err = Parse(src)
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "the activations report nothing")
	requireValid(t, res.Kind, res.JSON)
	var spec schema.SequenceSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	assert.Equal(t, []schema.InteractionSpec{activated(msg("A", "B", "request", "")), deactivated(msg("B", "A", "response", "dashed"))},
		spec.Interactions)
	d, err := schema.ParseSequence(res.JSON)
	require.NoError(t, err)
	assert.True(t, d.Interactions[0].Activate, "the spec carries the activation")
	assert.True(t, d.Interactions[1].Deactivate, "and the deactivation")
}

// SQ5.6: a - mark or a deactivate line on an actor with no activation
// open, as the importer reads it, is an error on its line, as Mermaid
// itself rejects it: the importer never writes a spec that deactivates an
// inactive actor. The control: the same deactivation after an activation
// imports.
func TestTranslate_DeactivateInactiveIsAnError(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		line      int
		actor     string
	}{
		{"a mark, never activated", "A->>B: x\nB-->>-A: y", 3, "B"},
		{"a mark past its activations", "A->>+B: x\nB-->>-A: y\nB-->>-A: z", 4, "B"},
		{"a line, never activated", "A->>B: x\ndeactivate A", 3, "A"},
		{"a line first", "deactivate A", 2, "A"},
		{"a line past its activations", "A->>B: x\nactivate B\nB-->>A: y\ndeactivate B\nB-->>A: z\ndeactivate B", 7, "B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pe := errOf(t, "sequenceDiagram\n"+tc.src)
			assert.Equal(t, tc.line, pe.Line)
			assert.Equal(t, "deactivate "+tc.actor+": "+tc.actor+" is not active", pe.Message)
		})
	}
	spec, reports := parseSeq(t, "A->>+B: x\nB-->>-A: y")
	assert.Equal(t, []schema.InteractionSpec{activated(msg("A", "B", "x", "")), deactivated(msg("B", "A", "y", "dashed"))}, spec.Interactions)
	assert.Empty(t, reports)
}

// A deactivate line right after an activation of the same actor at the
// same step, which Mermaid would draw as a bar of no height, cancels it:
// the flag is cleared and nothing is reported, whether the activation was
// an activate line or a + mark. The control: with a message from the
// actor between them, each maps onto its message.
func TestTranslate_ActivateThenDeactivateCancels(t *testing.T) {
	spec, reports := parseSeq(t, "A->>B: x\nactivate B\ndeactivate B\nB-->>A: y")
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "x", ""), msg("B", "A", "y", "dashed")}, spec.Interactions)
	assert.Empty(t, reports)

	spec, reports = parseSeq(t, "A->>+B: x\ndeactivate B")
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "x", "")}, spec.Interactions, "a + mark cancels too")
	assert.Empty(t, reports)

	spec, reports = parseSeq(t, "A->>B: x\nactivate B\nB-->>A: y\ndeactivate B")
	assert.Equal(t, []schema.InteractionSpec{activated(msg("A", "B", "x", "")), deactivated(msg("B", "A", "y", "dashed"))}, spec.Interactions)
	assert.Empty(t, reports)
}

// An activate line maps onto the step just before it when that step is a
// message to its actor, and a deactivate line onto the step just before
// it when that step is a message from its actor. Any other placement is
// dropped with a report naming the actor, and a later deactivation of a
// dropped activation, a line or a - mark, is dropped with it, so the
// spec never deactivates an inactive actor. A deactivation dropped while
// its activation was kept leaves that bar open to the end.
func TestSequence_ActivationPlacements(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []schema.InteractionSpec
		reports   []Report
	}{
		{"nothing before it", "activate B\nA->>B: x\ndeactivate B",
			[]schema.InteractionSpec{msg("A", "B", "x", "")},
			[]Report{{2, `"activate B" dropped: the step before it is not a message to "B"`}, {4, `"deactivate B" dropped with the activation it closes`}}},
		{"both before any step", "activate B\ndeactivate B\nA->>B: x",
			[]schema.InteractionSpec{msg("A", "B", "x", "")},
			[]Report{{2, `"activate B" dropped: the step before it is not a message to "B"`}, {3, `"deactivate B" dropped with the activation it closes`}}},
		{"a note before it", "A->>B: x\nNote over B: n\nactivate B\nB-->>-A: y",
			[]schema.InteractionSpec{msg("A", "B", "x", ""), note("n", "", "B"), msg("B", "A", "y", "dashed")},
			[]Report{{4, `"activate B" dropped: the step before it is not a message to "B"`}, {5, `deactivation of "B" dropped with the activation it closes`}}},
		{"a message from the actor before it", "B->>A: x\nactivate B",
			[]schema.InteractionSpec{msg("B", "A", "x", "")},
			[]Report{{3, `"activate B" dropped: the step before it is not a message to "B"`}}},
		{"the message before it already activates", "A->>+B: x\nactivate B\nB-->>-A: y\nB-->>A: z",
			[]schema.InteractionSpec{activated(msg("A", "B", "x", "")), msg("B", "A", "y", "dashed"), msg("B", "A", "z", "dashed")},
			[]Report{{3, `"activate B" dropped: the message before it already activates "B"`}, {4, `deactivation of "B" dropped with the activation it closes`}}},
		{"a deactivate after a message to the actor", "A->>+B: x\nA->>B: again\ndeactivate B",
			[]schema.InteractionSpec{activated(msg("A", "B", "x", "")), msg("A", "B", "again", "")},
			[]Report{{4, `"deactivate B" dropped: the step before it is not a message from "B"`}}},
		{"the message before it already deactivates", "A->>+B: x\nA->>+B: y\nB-->>-A: r\ndeactivate B",
			[]schema.InteractionSpec{activated(msg("A", "B", "x", "")), activated(msg("A", "B", "y", "")), deactivated(msg("B", "A", "r", "dashed"))},
			[]Report{{5, `"deactivate B" dropped: the message before it already deactivates "B"`}}},
		{"a self-message", "A->>+A: think\nA->>-A: done\nactivate A\nA->>A: again\ndeactivate A",
			[]schema.InteractionSpec{activated(msg("A", "A", "think", "")), activated(deactivated(msg("A", "A", "done", ""))), deactivated(msg("A", "A", "again", ""))},
			nil},
		{"inside a block", "A->>B: x\nloop poll\n  activate B\n  B-->>A: y\n  deactivate B\nend",
			[]schema.InteractionSpec{activated(msg("A", "B", "x", "")), deactivated(msg("B", "A", "y", "dashed"))},
			nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, reports := parseSeq(t, tc.src) // parseSeq requires a valid spec
			assert.Equal(t, tc.want, spec.Interactions)
			assert.Equal(t, tc.reports, reports)
		})
	}
}

// note is a note step on actors, at place ("" for over, the default).
func note(text, place string, actors ...string) schema.InteractionSpec {
	return schema.InteractionSpec{Note: text, Actors: actors, Place: place}
}

// SQ3: a Mermaid note translates to a note step of its own, in timeline
// order among the messages, and reports nothing: no "note folded" line,
// and its text is in no message's label. The control: the same source
// without the note reports nothing either.
func TestTranslate_NotesWithoutALossyReport(t *testing.T) {
	res, err := Parse([]byte("sequenceDiagram\n    participant A\n    participant B\n    A->>B: ping\n    B-->>A: pong\n"))
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "the control has no note and no report")

	src, err := os.ReadFile(filepath.Join("testdata", "notes.mmd"))
	require.NoError(t, err)
	res, err = Parse(src)
	require.NoError(t, err)
	assert.Empty(t, res.Reports, "a note reports nothing")
	requireValid(t, res.Kind, res.JSON)
	var spec schema.SequenceSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "ping", ""), note("checks the cache", "right", "B"), msg("B", "A", "pong", "dashed")},
		spec.Interactions)
	assert.NotContains(t, string(res.JSON), "(note:", "no message label carries the note")
	d, err := schema.ParseSequence(res.JSON)
	require.NoError(t, err)
	assert.True(t, d.Interactions[1].IsNote(), "the spec draws a note")
}

// Every note placement translates: over one actor or two, as written,
// left of and right of one, the keyword in either case; a note before any
// message is kept, and an actor a note names alone is declared. A note
// counts in its blocks' ranges, so a block holding only a note is kept,
// over the note's actors, and a note in a branch widens it. A note over
// one actor twice is over it once; an empty note, which diago cannot
// draw, is dropped with a report.
func TestSequence_Notes(t *testing.T) {
	spec, reports := parseSeq(t, "Note over A: early\nA->>B: x\nNote over B , A: both\nnote left of A: l\nNote right of C: r\nNote over B,B: once")
	assert.Empty(t, reports)
	assert.Equal(t, []schema.ActorSpec{actor("A", "A"), actor("B", "B"), actor("C", "C")}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{
		note("early", "", "A"), msg("A", "B", "x", ""), note("both", "", "B", "A"), note("l", "left", "A"),
		note("r", "right", "C"), note("once", "", "B"),
	}, spec.Interactions)

	spec, reports = parseSeq(t, "A->>B: x\nloop wait\n  Note over B: thinking\nend\nalt a\n  A->>B: y\n  Note left of A: n\nelse b\n  Note right of C: m\nend")
	assert.Empty(t, reports, "no block is empty")
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "loop", Over: []string{"B"}, Sections: []schema.FragmentSectionSpec{section("wait", 1, 1)}},
		{Type: "alt", Over: []string{"A", "B", "C"}, Sections: []schema.FragmentSectionSpec{section("a", 2, 3), section("b", 4, 4)}},
	}, spec.Fragments)

	spec, reports = parseSeq(t, "A->>B: x\nNote over A:\nopt maybe\n  Note over B:   \nend")
	assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "x", "")}, spec.Interactions)
	assert.Empty(t, spec.Fragments)
	assert.Equal(t, []Report{
		{3, "empty note dropped"},
		{4, `empty "opt" block dropped`},
		{5, "empty note dropped"},
	}, reports)

	pe := errOf(t, "sequenceDiagram\nA->>B: x\nNote left of A,B: two")
	assert.Equal(t, 3, pe.Line)
	assert.Equal(t, `a note left of an actor takes one actor, got "A,B"`, pe.Message)
	pe = errOf(t, "sequenceDiagram\nNote right of A,A: one")
	assert.Equal(t, 2, pe.Line)
	assert.Equal(t, `a note right of an actor takes one actor, got "A,A"`, pe.Message)
}

func TestSequence_Blocks(t *testing.T) {
	// loop, opt, nested alt/else
	spec, reports := parseSeq(t, strings.Join([]string{
		"loop every 30s", "  A->>B: poll", "  alt fresh", "    B-->>A: data", "  else stale", "    B-->>A: 304", "  end", "end",
	}, "\n"))
	assert.Empty(t, reports)
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "loop", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("every 30s", 0, 2)}},
		{Type: "alt", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("fresh", 1, 1), section("stale", 2, 2)}},
	}, spec.Fragments)

	// par/and and break (extensions), opt, over restricted to the block's actors
	spec, _ = parseSeq(t, "A->>B: x\nC->>D: y\npar first\n  A->>B: p\nand second\n  A->>B: q\nend\nbreak on error\n  B->>A: e\nend\nopt maybe\n  C->>D: z\nend")
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "par", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("first", 2, 2), section("second", 3, 3)}},
		{Type: "break", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("on error", 4, 4)}},
		{Type: "opt", Over: []string{"C", "D"}, Sections: []schema.FragmentSectionSpec{section("maybe", 5, 5)}},
	}, spec.Fragments)

	// empty branches and empty blocks are dropped with a report
	spec, reports = parseSeq(t, "alt a\n  A->>B: x\nelse b\nend\nloop nothing\nend")
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "alt", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("a", 0, 0)}},
	}, spec.Fragments)
	assert.Equal(t, []Report{
		{4, `empty "else" branch dropped`},
		{6, `empty "loop" block dropped`},
	}, reports)

	// a block keyword needs whitespace or end of line after it, so a
	// participant named "opt" starting a message line stays a participant
	spec, reports = parseSeq(t, "opt->>B: x\nloop\n  B-->>opt: y\nend")
	assert.Equal(t, []schema.InteractionSpec{msg("opt", "B", "x", ""), msg("B", "opt", "y", "dashed")}, spec.Interactions)
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "loop", Over: []string{"opt", "B"}, Sections: []schema.FragmentSectionSpec{section("", 1, 1)}},
	}, spec.Fragments)
	assert.Empty(t, reports)
}

func TestSequence_Frontmatter(t *testing.T) {
	res, err := Parse([]byte("---\ntitle: Flow\n---\nsequenceDiagram\nA->>B: x"))
	require.NoError(t, err)
	var spec schema.SequenceSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	assert.Equal(t, "Flow", spec.Title)
}

func TestSequence_Errors(t *testing.T) {
	// rejections name the construct and line
	assert.Contains(t, errOf(t, "sequenceDiagram\nautonumber\nA->>B: y").Message, `"autonumber" is not supported by diago's sequence subset`)
	assert.Contains(t, errOf(t, "sequenceDiagram\ncritical x\nA->>B: y\nend").Message, `"critical"`)
	pe := errOf(t, "sequenceDiagram\nA-xB: gone")
	assert.Equal(t, 2, pe.Line)
	assert.Equal(t, "lost-message arrows (-x) are not supported", pe.Message)
	pe = errOf(t, "sequenceDiagram\nA--xB: gone")
	assert.Equal(t, 2, pe.Line)
	assert.Equal(t, "lost-message arrows (-x) are not supported", pe.Message)
	assert.Equal(t, `"else" outside an "alt" block`, errOf(t, "sequenceDiagram\nelse lonely").Message)
	assert.Equal(t, `"and" outside a "par" block`, errOf(t, "sequenceDiagram\nand lonely").Message)
	assert.Equal(t, `"end" without an open block`, errOf(t, "sequenceDiagram\nend").Message)
	pe = errOf(t, "sequenceDiagram\nloop x\nA->>B: y\n")
	assert.Equal(t, `unclosed "loop" block`, pe.Message)
	assert.Equal(t, 2, pe.Line)
	pe = errOf(t, "sequenceDiagram\nwhat is this")
	assert.Equal(t, `expected a message, note, participant, block, or end near "what is this"`, pe.Message)
	// a source that starts with a message has no header and is not Mermaid
	assert.Equal(t, "not a Mermaid source", errOf(t, "A->>B: x").Message)
}

// The importer never writes a spec diago rejects (SQ5.6): every source of
// up to four lines drawn from messages with and without marks,
// self-messages, notes and activate and deactivate lines on two declared
// actors either fails on a line or imports into a valid spec.
func TestSequence_ActivationsNeverMakeAnInvalidSpec(t *testing.T) {
	alphabet := []string{"A->>B: m", "A->>+B: m", "B-->>-A: m", "B-->>A: m", "B->>+A: m", "A->>-B: m",
		"A->>A: s", "A->>+A: s", "A->>-A: s", "Note over A: n", "activate A", "activate B", "deactivate A", "deactivate B"}
	var walk func(lines []string)
	imported, failed := 0, 0
	walk = func(lines []string) {
		if len(lines) > 0 {
			res, err := Parse([]byte("sequenceDiagram\nparticipant A\nparticipant B\n" + strings.Join(lines, "\n")))
			if err != nil {
				var pe *ParseError
				require.ErrorAs(t, err, &pe, "%q", lines)
				failed++
			} else {
				_, err := schema.ParseSequence(res.JSON)
				require.NoError(t, err, "%q imports into %s", lines, res.JSON)
				imported++
			}
		}
		if len(lines) == 4 {
			return
		}
		for _, l := range alphabet {
			walk(append(lines[:len(lines):len(lines)], l))
		}
	}
	walk(nil)
	assert.Positive(t, imported)
	assert.Positive(t, failed)
}

// A <br> tag breaks every sequence text diago breaks into lines: an
// actor's alias, a message's label, a note's text, every block's and
// branch's guard, and the title. One report per source line that had
// tags.
func TestSequence_BreakTags(t *testing.T) {
	spec, reports := parseSeqSource(t, strings.Join([]string{
		"---", "title: Log<br>in", "---", "sequenceDiagram",
		"participant A as Web <br> App", "actor U as End<br/>user",
		"U->>A: sign<br>in<br>now", "Note over A,U: checks<BR>the cache",
		"alt valid<br />token", "  A-->>U: ok", "else bad<br>token", "  A-->>U: 401<br>retry", "end",
		"par one<br>way", "  A->>U: x", "and other<br>way", "  A->>U: y", "end",
		"loop every<br>30 s", "  A->>U: poll", "end",
		"opt maybe<br>later", "  A->>U: z", "end",
		"break on<br>error", "  A->>U: e", "end",
		"A->>U: plain",
	}, "\n"))
	assert.Equal(t, "Log\nin", spec.Title)
	user := actor("U", "End\nuser")
	user.Kind = "actor"
	assert.Equal(t, []schema.ActorSpec{actor("A", "Web\nApp"), user}, spec.Actors)
	assert.Equal(t, []schema.InteractionSpec{
		msg("U", "A", "sign\nin\nnow", ""), note("checks\nthe cache", "", "A", "U"),
		msg("A", "U", "ok", "dashed"), msg("A", "U", "401\nretry", "dashed"),
		msg("A", "U", "x", ""), msg("A", "U", "y", ""), msg("A", "U", "poll", ""),
		msg("A", "U", "z", ""), msg("A", "U", "e", ""), msg("A", "U", "plain", ""),
	}, spec.Interactions)
	over := []string{"A", "U"}
	assert.Equal(t, []schema.FragmentSpec{
		{Type: "alt", Over: over, Sections: []schema.FragmentSectionSpec{section("valid\ntoken", 2, 2), section("bad\ntoken", 3, 3)}},
		{Type: "par", Over: over, Sections: []schema.FragmentSectionSpec{section("one\nway", 4, 4), section("other\nway", 5, 5)}},
		{Type: "loop", Over: over, Sections: []schema.FragmentSectionSpec{section("every\n30 s", 6, 6)}},
		{Type: "opt", Over: over, Sections: []schema.FragmentSectionSpec{section("maybe\nlater", 7, 7)}},
		{Type: "break", Over: over, Sections: []schema.FragmentSectionSpec{section("on\nerror", 8, 8)}},
	}, spec.Fragments)
	assert.Equal(t, reportsOn("<br> tags drawn as line breaks", 2, 5, 6, 7, 8, 9, 11, 12, 14, 16, 19, 22, 25), reports)

	// the control: the same texts with no tag report nothing
	_, reports = parseSeq(t, "participant A as Web App\nA->>B: sign in\nNote over A: checks\nalt valid token\n  B-->>A: ok\nend")
	assert.Empty(t, reports)
}

// The guard of a branch or a block that is dropped as empty never
// reaches the spec, so its <br> tags are not reported; a kept branch's
// guard is.
func TestSequence_BreakTagsOfADroppedGuard(t *testing.T) {
	spec, reports := parseSeq(t, "alt one<br>way\n  A->>B: x\nelse other<br>way\nend\nopt never<br>here\nend\nA->>B: y\n")
	assert.Equal(t, []schema.FragmentSpec{{Type: "alt", Over: []string{"A", "B"}, Sections: []schema.FragmentSectionSpec{section("one\nway", 0, 0)}}}, spec.Fragments)
	assert.Equal(t, []Report{
		{2, "<br> tags drawn as line breaks"},
		{4, `empty "else" branch dropped`},
		{6, `empty "opt" block dropped`},
	}, reports)
}
