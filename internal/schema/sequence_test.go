package schema_test

import (
	"errors"
	"testing"

	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSequenceValid(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "client", "label": "Client"},
			{"id": "server", "label": "Server"}
		],
		"interactions": [
			{"from": "client", "to": "server", "label": "request", "style": "solid"},
			{"from": "server", "to": "client", "label": "response", "style": "dashed"}
		],
		"fragments": [
			{
				"type": "opt",
				"over": ["client", "server"],
				"sections": [{"label": "retry", "start": 0, "end": 1}]
			}
		]
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	require.NotNil(t, got)

	assert.Len(t, got.Actors, 2)
	assert.Equal(t, "client", got.Actors[0].ID)
	assert.Equal(t, "Client", got.Actors[0].Label)

	assert.Len(t, got.Interactions, 2)
	assert.Equal(t, "client", got.Interactions[0].From)
	assert.Equal(t, "server", got.Interactions[0].To)
	assert.Equal(t, "request", got.Interactions[0].Label)
	assert.Equal(t, model.InteractionSolid, got.Interactions[0].Style)
	assert.Equal(t, model.InteractionDashed, got.Interactions[1].Style)

	assert.Len(t, got.Fragments, 1)
	assert.Equal(t, model.FragmentOpt, got.Fragments[0].Type)
	assert.Equal(t, []string{"client", "server"}, got.Fragments[0].Over)
	assert.Len(t, got.Fragments[0].Sections, 1)
	assert.Equal(t, "retry", got.Fragments[0].Sections[0].Label)
	assert.Equal(t, 0, got.Fragments[0].Sections[0].Start)
	assert.Equal(t, 1, got.Fragments[0].Sections[0].End)
}

func TestParseSequenceMinimal(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [{"id": "a", "label": "A"}],
		"interactions": [{"from": "a", "to": "a", "label": "ping"}]
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Len(t, got.Actors, 1)
	assert.Len(t, got.Interactions, 1)
	assert.Empty(t, got.Fragments)
	assert.True(t, got.Activations)
}

func TestParseSequenceSelfMessage(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "server", "label": "Server"}
		],
		"interactions": [
			{"from": "server", "to": "server", "label": "process()"}
		]
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.Equal(t, "server", got.Interactions[0].From)
	assert.Equal(t, "server", got.Interactions[0].To)
}

func TestParseSequenceActivationsDefault(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [{"id": "a", "label": "A"}],
		"interactions": []
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.True(t, got.Activations)
}

func TestParseSequenceActivationsDisabled(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [{"id": "a", "label": "A"}],
		"interactions": [],
		"activations": false
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.False(t, got.Activations)
}

func TestParseSequenceEmptyInteractions(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "client", "label": "Client"},
			{"id": "server", "label": "Server"}
		],
		"interactions": []
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.Empty(t, got.Interactions)
}

func TestParseSequenceInvalidType(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"actors": [{"id": "a", "label": "A"}],
		"interactions": []
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	var ve schema.ValidationErrors
	require.True(t, errors.As(err, &ve))
	assert.Len(t, ve, 1)
	assert.Equal(t, "type", ve[0].Field)
}

func TestParseSequenceNoActors(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [],
		"interactions": []
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	var ve schema.ValidationErrors
	require.True(t, errors.As(err, &ve))
	assert.Contains(t, ve.Error(), "actors")
}

func TestParseSequenceBadActorRef(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [{"id": "client", "label": "Client"}],
		"interactions": [
			{"from": "client", "to": "unknown_actor", "label": "msg"}
		]
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown_actor")
}

func TestParseSequenceBadFragmentRange(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [
			{"from": "a", "to": "b", "label": "msg"}
		],
		"fragments": [
			{
				"type": "loop",
				"over": ["a", "b"],
				"sections": [{"label": "loop", "start": 1, "end": 0}]
			}
		]
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "start")
}

func TestParseSequenceOutOfBoundsRange(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [
			{"from": "a", "to": "b", "label": "msg"}
		],
		"fragments": [
			{
				"type": "loop",
				"over": ["a", "b"],
				"sections": [{"label": "loop", "start": 0, "end": 5}]
			}
		]
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "out of bounds")
}

func TestParseSequenceOverlappingSections(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [
			{"from": "a", "to": "b", "label": "msg1"},
			{"from": "b", "to": "a", "label": "msg2"},
			{"from": "a", "to": "b", "label": "msg3"}
		],
		"fragments": [
			{
				"type": "alt",
				"over": ["a", "b"],
				"sections": [
					{"label": "case1", "start": 0, "end": 1},
					{"label": "case2", "start": 1, "end": 2}
				]
			}
		]
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "overlap")
}

func TestParseSequenceMultipleErrors(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [],
		"interactions": [
			{"from": "unknown", "to": "also_unknown", "label": "msg", "style": "bad_style"}
		]
	}`)
	_, err := schema.ParseSequence(input)
	require.Error(t, err)
	var ve schema.ValidationErrors
	require.True(t, errors.As(err, &ve))
	// Should have: no actors + from ref + to ref + style errors
	assert.Greater(t, len(ve), 1)
}

func TestParseSequenceAsyncStyle(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [
			{"from": "a", "to": "b", "label": "fire and forget", "style": "async"}
		]
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.Equal(t, model.InteractionAsync, got.Interactions[0].Style)
}

func TestParseSequenceStyleFieldIgnored(t *testing.T) {
	// Style field in JSON is silently ignored for sequence diagrams.
	input := []byte(`{"type":"sequence","style":"lawful","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"msg"}]}`)
	d, err := schema.ParseSequence(input)
	require.NoError(t, err)
	assert.NotNil(t, d)
}

func TestParseSequence_ActorColor(t *testing.T) {
	spec := `{"type":"sequence","actors":[{"id":"a","label":"A","color":"green"}],"interactions":[]}`
	d, err := schema.ParseSequence([]byte(spec))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Actors[0].Color != "green" {
		t.Errorf("expected color %q, got %q", "green", d.Actors[0].Color)
	}
}

func TestParseSequence_InteractionColor(t *testing.T) {
	spec := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","color":"red"}]}`
	d, err := schema.ParseSequence([]byte(spec))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Interactions[0].Color != "red" {
		t.Errorf("expected color %q, got %q", "red", d.Interactions[0].Color)
	}
}

func TestParseSequenceAltMultipleSections(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [
			{"from": "a", "to": "b", "label": "msg1"},
			{"from": "b", "to": "a", "label": "msg2"},
			{"from": "a", "to": "b", "label": "msg3"},
			{"from": "b", "to": "a", "label": "msg4"}
		],
		"fragments": [
			{
				"type": "alt",
				"over": ["a", "b"],
				"sections": [
					{"label": "success", "start": 0, "end": 1},
					{"label": "failure", "start": 2, "end": 3}
				]
			}
		]
	}`)
	got, err := schema.ParseSequence(input)
	require.NoError(t, err)
	require.Len(t, got.Fragments, 1)
	assert.Equal(t, model.FragmentAlt, got.Fragments[0].Type)
	assert.Len(t, got.Fragments[0].Sections, 2)
	assert.Equal(t, "success", got.Fragments[0].Sections[0].Label)
	assert.Equal(t, "failure", got.Fragments[0].Sections[1].Label)
}

func TestParseSequence_Title(t *testing.T) {
	d, err := schema.ParseSequence([]byte(`{"type":"sequence","title":" Login ","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"hi"}]}`))
	require.NoError(t, err)
	assert.Equal(t, "Login", d.Title)
}

// seqWithFragments is a two-actor, five-message sequence spec whose
// fragments are the JSON array fragments.
func seqWithFragments(fragments string) string {
	return `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[` +
		`{"from":"a","to":"b"},{"from":"b","to":"a"},{"from":"a","to":"b"},{"from":"b","to":"a"},{"from":"a","to":"b"}],` +
		`"fragments":` + fragments + `}`
}

func TestParseSequence_FragmentRangesMustNotCross(t *testing.T) {
	for _, tc := range []struct{ name, fragments, field, msg string }{
		{"sections out of order", `[{"type":"alt","over":["a"],"sections":[{"label":"late","start":2,"end":3},{"label":"early","start":0,"end":1}]}]`,
			"fragments[0].sections[1].start", "must come after the previous section's end (3)"},
		{"sections overlapping", `[{"type":"alt","over":["a"],"sections":[{"label":"x","start":0,"end":2},{"label":"y","start":2,"end":3}]}]`,
			"fragments[0].sections[1].start", "must come after the previous section's end (2)"},
		{"fragments crossing", `[{"type":"loop","over":["a"],"sections":[{"start":0,"end":1}]},{"type":"opt","over":["b"],"sections":[{"start":1,"end":3}]}]`,
			"fragments[1]", "cross fragments[0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := schema.ParseSequence([]byte(seqWithFragments(tc.fragments)))
			var ve schema.ValidationErrors
			require.True(t, errors.As(err, &ve), "a validation error, got %v", err)
			require.Len(t, ve, 1, "%v", ve)
			assert.Equal(t, tc.field, ve[0].Field)
			assert.Contains(t, ve[0].Message, tc.msg)
		})
	}
}

func TestParseSequence_FragmentsMayNestOrCoincide(t *testing.T) {
	for _, fragments := range []string{
		`[{"type":"loop","over":["a"],"sections":[{"start":0,"end":3}]},{"type":"opt","over":["b"],"sections":[{"start":1,"end":2}]}]`,
		`[{"type":"loop","over":["a"],"sections":[{"start":0,"end":2}]},{"type":"opt","over":["b"],"sections":[{"start":0,"end":2}]}]`,
		`[{"type":"loop","over":["a"],"sections":[{"start":0,"end":1}]},{"type":"opt","over":["b"],"sections":[{"start":2,"end":4}]}]`,
		`[{"type":"alt","over":["a"],"sections":[{"label":"x","start":0,"end":1},{"label":"y","start":3,"end":4}]}]`,
	} {
		_, err := schema.ParseSequence([]byte(seqWithFragments(fragments)))
		assert.NoError(t, err, fragments)
	}
}

// Section bounds are read like every other key: case-insensitively, and a
// null bound counts as not given.
func TestParseSequence_SectionBoundsReadLikeOtherKeys(t *testing.T) {
	spec := func(section string) []byte {
		return []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],` +
			`"interactions":[{"from":"a","to":"b","label":"x"},{"from":"b","to":"a","label":"y"}],` +
			`"fragments":[{"type":"loop","over":["a","b"],"sections":[` + section + `]}]}`)
	}
	d, err := schema.ParseSequence(spec(`{"Start":0,"END":1}`))
	require.NoError(t, err)
	assert.Equal(t, 1, d.Fragments[0].Sections[0].End)

	_, err = schema.ParseSequence(spec(`{"start":null,"end":1}`))
	var ve schema.ValidationErrors
	require.True(t, errors.As(err, &ve), "%v", err)
	require.Len(t, ve, 1)
	assert.Equal(t, "fragments[0].sections[0].start", ve[0].Field)
	assert.Equal(t, "must be given", ve[0].Message)
}

// TestParseSequence_ActorAndColorErrors pins the actors' and the
// interactions' validation errors, each on its field: an empty or
// repeated actor id, an empty label, and a color neither named nor
// #rrggbb hex.
func TestParseSequence_ActorAndColorErrors(t *testing.T) {
	for _, tc := range []struct {
		name, spec, field, msg string
	}{
		{"empty actor id", `{"type":"sequence","actors":[{"id":"","label":"A"}],"interactions":[]}`,
			"actors[0].id", "must not be empty"},
		{"duplicate actor id", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"a","label":"B"}],"interactions":[]}`,
			"actors[1].id", `duplicate actor id "a"`},
		{"empty actor label", `{"type":"sequence","actors":[{"id":"a","label":""}],"interactions":[]}`,
			"actors[0].label", "must not be empty"},
		{"unknown actor color", `{"type":"sequence","actors":[{"id":"a","label":"A","color":"mauve"}],"interactions":[]}`,
			"actors[0].color", `unknown color "mauve"`},
		{"unknown interaction color", `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","color":"#abc"}]}`,
			"interactions[0].color", `unknown color "#abc"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := schema.ParseSequence([]byte(tc.spec))
			var ve schema.ValidationErrors
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve, 1, "%v", ve)
			assert.Equal(t, tc.field, ve[0].Field)
			assert.Contains(t, ve[0].Message, tc.msg)
		})
	}
}

// SQ4: an actor's kind is participant unless the spec says actor, and any
// other value is a validation error on the actor's kind.
func TestParseSequence_ActorKind(t *testing.T) {
	d, err := schema.ParseSequence([]byte(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"u","label":"User","kind":"actor"},{"id":"p","label":"P","kind":"participant"}],"interactions":[]}`))
	require.NoError(t, err)
	assert.Equal(t, model.ActorParticipant, d.Actors[0].Kind, "no kind is a participant")
	assert.Equal(t, model.ActorActor, d.Actors[1].Kind)
	assert.Equal(t, model.ActorParticipant, d.Actors[2].Kind)

	_, err = schema.ParseSequence([]byte(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"u","label":"User","kind":"boundary"}],"interactions":[]}`))
	var ve schema.ValidationErrors
	require.ErrorAs(t, err, &ve)
	require.Len(t, ve, 1, "%v", ve)
	assert.Equal(t, "actors[1].kind", ve[0].Field)
	assert.Equal(t, `unknown actor kind "boundary"`, ve[0].Message)
}

// SQ3: a note is a step of interactions, over one actor or two, or left or
// right of one; place defaults to over. Its text keeps its lines.
func TestParseSequence_Notes(t *testing.T) {
	const actors = `"actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}]`
	d, err := schema.ParseSequence([]byte(`{"type":"sequence",` + actors + `,"interactions":[
		{"from":"a","to":"b","label":"call"},
		{"note":"checks\nthe cache","actors":["b"]},
		{"note":"over two","actors":["c","a"],"place":"over"},
		{"note":"left","actors":["a"],"place":"left"},
		{"note":"right","actors":["c"],"place":"right"}],
		"fragments":[{"type":"opt","over":["a"],"sections":[{"label":"x","start":1,"end":2}]}]}`))
	require.NoError(t, err)
	require.Len(t, d.Interactions, 5, "a note counts as a step")
	assert.False(t, d.Interactions[0].IsNote(), "a message is no note")
	for i, want := range []model.Interaction{
		{Note: "checks\nthe cache", Actors: []string{"b"}, Place: model.NoteOver},
		{Note: "over two", Actors: []string{"c", "a"}, Place: model.NoteOver},
		{Note: "left", Actors: []string{"a"}, Place: model.NoteLeft},
		{Note: "right", Actors: []string{"c"}, Place: model.NoteRight},
	} {
		got := d.Interactions[i+1]
		assert.True(t, got.IsNote(), "step %d is a note", i+1)
		assert.Equal(t, want, got, "step %d", i+1)
	}
	assert.Equal(t, []string{"over", "left", "right"}, model.NotePlaceValues())

	for _, tc := range []struct {
		name, step, field, msg string
	}{
		{"left of two", `{"note":"n","actors":["a","b"],"place":"left"}`, "interactions[0].actors", "exactly one actor"},
		{"right of none", `{"note":"n","actors":[],"place":"right"}`, "interactions[0].actors", "exactly one actor"},
		{"over three", `{"note":"n","actors":["a","b","c"]}`, "interactions[0].actors", "one or two actors"},
		{"over none", `{"note":"n"}`, "interactions[0].actors", "one or two actors"},
		{"over one twice", `{"note":"n","actors":["a","a"]}`, "interactions[0].actors[1]", `names actor "a" twice`},
		{"an unknown actor", `{"note":"n","actors":["a","z"]}`, "interactions[0].actors[1]", `references unknown actor id "z"`},
		{"an unknown place", `{"note":"n","actors":["a"],"place":"under"}`, "interactions[0].place", `unknown note place "under"`},
		{"no text", `{"actors":["a"],"place":"left"}`, "interactions[0].note", "must not be empty"},
		{"both a message and a note", `{"from":"a","to":"b","note":"n","actors":["a"]}`, "interactions[0]", "a message (from, to) or a note (note, actors, place), not both"},
		{"a message with a place", `{"from":"a","to":"b","place":"left"}`, "interactions[0]", "not both"},
		{"neither", `{"label":"x"}`, "interactions[0]", "a message (from, to) or a note (note, actors, place)"},
		{"a note with a label", `{"note":"n","actors":["a"],"label":"x"}`, "interactions[0].label", "a note takes no label"},
		{"a note with a style", `{"note":"n","actors":["a"],"style":"dashed"}`, "interactions[0].style", "a note takes no style"},
		{"a note with a color", `{"note":"n","actors":["a"],"color":"red"}`, "interactions[0].color", "a note takes no color"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := schema.ParseSequence([]byte(`{"type":"sequence",` + actors + `,"interactions":[` + tc.step + `]}`))
			var ve schema.ValidationErrors
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve, 1, "%v", ve)
			assert.Equal(t, tc.field, ve[0].Field)
			assert.Contains(t, ve[0].Message, tc.msg)
		})
	}

	// The control: a message keeps its own errors on from and to.
	_, err = schema.ParseSequence([]byte(`{"type":"sequence",` + actors + `,"interactions":[{"from":"a"}]}`))
	var ve schema.ValidationErrors
	require.ErrorAs(t, err, &ve)
	require.Len(t, ve, 1, "%v", ve)
	assert.Equal(t, "interactions[0].to", ve[0].Field)
}

// SQ5.2, SQ5.5, SQ5.6: a message's activate and deactivate flags parse
// onto it, whatever its style, a self-message's included, and a note
// takes neither. A deactivate on a message whose from actor has no bar
// open, counting the flags of every step before it in array order, a
// message's own deactivate before its own activate, is an error on the
// flag, with the activation bars hidden too. The control: a note between
// an activation and its deactivation counts for nothing.
func TestParseSequence_ActivationFlags(t *testing.T) {
	const actors = `"actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}]`
	spec := func(steps string) []byte {
		return []byte(`{"type":"sequence",` + actors + `,"interactions":[` + steps + `]}`)
	}
	d, err := schema.ParseSequence(spec(`
		{"from":"a","to":"b","label":"call","activate":true},
		{"from":"a","to":"b","label":"again","style":"async","activate":true},
		{"note":"n","actors":["b"]},
		{"from":"b","to":"b","label":"self","deactivate":true,"activate":true},
		{"from":"b","to":"a","label":"done","style":"dashed","deactivate":true},
		{"from":"b","to":"a","label":"bye","deactivate":true},
		{"from":"a","to":"b","label":"plain"}`))
	require.NoError(t, err)
	type flags struct{ activate, deactivate bool }
	var got []flags
	for _, it := range d.Interactions {
		got = append(got, flags{it.Activate, it.Deactivate})
	}
	assert.Equal(t, []flags{{true, false}, {true, false}, {false, false}, {true, true}, {false, true}, {false, true}, {false, false}}, got)

	for _, tc := range []struct {
		name, steps, field, msg string
		hidden                  bool
	}{
		{name: "no bar open", steps: `{"from":"a","to":"b","deactivate":true}`,
			field: "interactions[0].deactivate", msg: `deactivates "a", which has no activation open`},
		{name: "more deactivations than activations", steps: `{"from":"a","to":"b","activate":true},{"from":"b","to":"a","deactivate":true},{"from":"b","to":"a","deactivate":true}`,
			field: "interactions[2].deactivate", msg: `deactivates "b", which has no activation open`},
		{name: "the bar is on the other actor", steps: `{"from":"a","to":"b","activate":true},{"from":"a","to":"b","deactivate":true}`,
			field: "interactions[1].deactivate", msg: `deactivates "a"`},
		{name: "its own activate comes after", steps: `{"from":"a","to":"a","activate":true,"deactivate":true}`,
			field: "interactions[0].deactivate", msg: `deactivates "a"`},
		{name: "with the bars hidden", steps: `{"from":"a","to":"b","deactivate":true}`, hidden: true,
			field: "interactions[0].deactivate", msg: `deactivates "a"`},
		{name: "a note's activate", steps: `{"note":"n","actors":["a"],"activate":true}`,
			field: "interactions[0].activate", msg: "a note takes no activate"},
		{name: "a note's deactivate", steps: `{"from":"b","to":"a","activate":true},{"note":"n","actors":["a"],"deactivate":true}`,
			field: "interactions[1].deactivate", msg: "a note takes no deactivate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := spec(tc.steps)
			if tc.hidden {
				src = []byte(`{"type":"sequence","activations":false,` + actors + `,"interactions":[` + tc.steps + `]}`)
			}
			_, err := schema.ParseSequence(src)
			var ve schema.ValidationErrors
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve, 1, "%v", ve)
			assert.Equal(t, tc.field, ve[0].Field)
			assert.Contains(t, ve[0].Message, tc.msg)
		})
	}

	// An unknown sender is its own error, and its deactivate adds none.
	_, err = schema.ParseSequence(spec(`{"from":"z","to":"a","deactivate":true}`))
	var ve schema.ValidationErrors
	require.ErrorAs(t, err, &ve)
	require.Len(t, ve, 1, "%v", ve)
	assert.Equal(t, "interactions[0].from", ve[0].Field)
}
