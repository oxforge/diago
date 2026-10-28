package schema

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// SequenceSpec is the JSON-tagged input struct for sequence diagram specs.
type SequenceSpec struct {
	Type         string            `json:"type" jsonschema:"minLength=1"`
	Title        string            `json:"title,omitempty" jsonschema:"description=Diagram title\\, rendered as a band above the diagram. A \\n starts a new line."`
	Actors       []ActorSpec       `json:"actors" jsonschema:"minItems=1"`
	Interactions []InteractionSpec `json:"interactions"`
	Fragments    []FragmentSpec    `json:"fragments,omitempty"`
	Activations  *bool             `json:"activations,omitempty"` // default true
	Theme        string            `json:"theme,omitempty" jsonschema:"enum=default,enum=dark,enum=midnight,enum=sketch,description=Theme the render uses unless the -theme flag overrides it. Defaults to the default theme."`
	Ignore       []string          `json:"ignore,omitempty" jsonschema:"minLength=1,description=Advisory rules to silence for this spec (see diago check). Each entry must be a rule name."`
}

// ActorSpec is the JSON representation of a sequence diagram actor.
type ActorSpec struct {
	ID    string `json:"id" jsonschema:"minLength=1"`
	Label string `json:"label" jsonschema:"minLength=1,description=Text shown in the actor's header (its box\\, or under its figure). A \\n starts a new line."`
	Kind  string `json:"kind,omitempty" jsonschema:"enum=participant,enum=actor,description=How the header is drawn: participant (the default) a box with the label in it; actor a stick figure with the label under it."`
	Color string `json:"color,omitempty"`
}

// InteractionSpec is the JSON representation of a step of a sequence
// diagram's timeline: a message (from, to and its fields) or a note (note,
// actors, place), never both.
type InteractionSpec struct {
	From  string `json:"from,omitempty" jsonschema:"description=A message's sender: an actor id."`
	To    string `json:"to,omitempty" jsonschema:"description=A message's receiver: an actor id\\, the sender's own for a self-message."`
	Label string `json:"label,omitempty" jsonschema:"description=Text shown on the message's arrow. A \\n starts a new line."`
	Style string `json:"style,omitempty" jsonschema:"enum=solid,enum=dashed,enum=async"` // solid (default), dashed, async
	Color string `json:"color,omitempty"`
	// Activate and Deactivate set a message's activation bars (SQ5.2).
	Activate   bool   `json:"activate,omitempty" jsonschema:"description=Activates the message's receiver at this message\\, opening an activation bar on its lifeline\\, nested in one already open. When any message sets activate or deactivate\\, the bars come from these flags only."`
	Deactivate bool   `json:"deactivate,omitempty" jsonschema:"description=Deactivates the message's sender at this message\\, closing the innermost bar open on it\\, before activate opens one. The sender must be active."`
	Note       string `json:"note,omitempty" jsonschema:"description=A note's text\\, drawn in a box on the timeline instead of a message. A \\n starts a new line."`
	// Actors is the actors a note lies on.
	Actors []string `json:"actors,omitempty" jsonschema:"minItems=1,minLength=1,description=The actors a note lies on: one or two for over (spanning both)\\, exactly one for left and right."`
	Place  string   `json:"place,omitempty" jsonschema:"enum=over,enum=left,enum=right,description=Where a note lies: over its actors' lifelines (the default)\\, or left or right of its actor's."`
}

// FragmentSpec is the JSON representation of a sequence diagram fragment.
type FragmentSpec struct {
	Type     string                `json:"type" jsonschema:"enum=alt,enum=opt,enum=loop,enum=par,enum=break"`
	Over     []string              `json:"over" jsonschema:"minItems=1,minLength=1"`
	Sections []FragmentSectionSpec `json:"sections" jsonschema:"minItems=1"`
}

// FragmentSectionSpec is the JSON representation of one section within a fragment.
type FragmentSectionSpec struct {
	Label string `json:"label" jsonschema:"description=The section's guard\\, drawn in brackets. A \\n starts a new line."`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// ParseSequence parses and validates a JSON sequence diagram spec.
// Returns a model.SequenceDiagram on success, or ValidationErrors if the spec is invalid.
// Multiple validation errors are collected and returned together.
func ParseSequence(data []byte) (*model.SequenceDiagram, error) {
	var spec SequenceSpec
	if err := decode(data, &spec); err != nil {
		return nil, err
	}

	var errs ValidationErrors

	// Validate type field.
	if spec.Type != "sequence" {
		errs = append(errs, ValidationError{
			Field:   "type",
			Message: fmt.Sprintf("must be %q, got %q", "sequence", spec.Type),
		})
	}

	actors, actorIDs, actorErrs := validateActors(spec.Actors)
	errs = append(errs, actorErrs...)

	interactions, interactionErrs := validateInteractions(spec.Interactions, actorIDs)
	errs = append(errs, interactionErrs...)
	errs = append(errs, validateDeactivations(interactions, actorIDs)...)

	fragments, fragmentErrs := validateFragments(spec.Fragments, sectionBounds(data), actorIDs, len(spec.Interactions))
	errs = append(errs, fragmentErrs...)

	errs = append(errs, validateIgnore(spec.Ignore)...)

	if len(errs) > 0 {
		return nil, errs
	}

	activations := true
	if spec.Activations != nil {
		activations = *spec.Activations
	}

	return &model.SequenceDiagram{
		Title:        optionalLines(strings.TrimSpace(spec.Title)),
		Actors:       actors,
		Interactions: interactions,
		Fragments:    fragments,
		Activations:  activations,
	}, nil
}

// givenBounds holds a fragment section's bounds as the spec gives them: nil
// for a bound it leaves out or sets to null.
type givenBounds struct {
	Start *int `json:"start"`
	End   *int `json:"end"`
}

// sectionBounds returns the bounds each fragment section in data gives, by
// fragment and then section index: decoded into an int, a missing or null
// bound would read as 0. Keys match case-insensitively, as in the spec
// decode. ParseSequence calls it on data it decoded, so this decode succeeds
// too.
func sectionBounds(data []byte) [][]givenBounds {
	var given struct {
		Fragments []struct {
			Sections []givenBounds `json:"sections"`
		} `json:"fragments"`
	}
	_ = json.Unmarshal(data, &given)
	bounds := make([][]givenBounds, len(given.Fragments))
	for i, f := range given.Fragments {
		bounds[i] = f.Sections
	}
	return bounds
}

// validateActors validates the actors and returns them with the set of
// their ids.
func validateActors(specs []ActorSpec) ([]model.Actor, map[string]bool, ValidationErrors) {
	var errs ValidationErrors
	if len(specs) == 0 {
		errs = append(errs, ValidationError{
			Field:   "actors",
			Message: "must have at least one actor",
		})
	}

	actorIDs := make(map[string]bool, len(specs))
	actors := make([]model.Actor, 0, len(specs))
	for i, a := range specs {
		field := fmt.Sprintf("actors[%d]", i)
		if a.ID == "" {
			errs = append(errs, ValidationError{
				Field:   field + ".id",
				Message: "must not be empty",
			})
		} else if actorIDs[a.ID] {
			errs = append(errs, ValidationError{
				Field:   field + ".id",
				Message: fmt.Sprintf("duplicate actor id %q", a.ID),
			})
		} else {
			actorIDs[a.ID] = true
		}
		if msg := idProblem(a.ID, false); a.ID != "" && msg != "" {
			errs = append(errs, ValidationError{Field: field + ".id", Message: msg})
		}

		if a.Label == "" {
			errs = append(errs, ValidationError{
				Field:   field + ".label",
				Message: "must not be empty",
			})
		}

		kind, kindErr := model.ParseActorKind(a.Kind)
		if kindErr != nil {
			errs = append(errs, ValidationError{
				Field:   field + ".kind",
				Message: fmt.Sprintf("unknown actor kind %q", a.Kind),
			})
		}

		if err := validateColor(field+".color", a.Color); err != nil {
			errs = append(errs, *err)
		}

		actors = append(actors, model.Actor{
			ID:    a.ID,
			Label: multiLine(a.Label),
			Kind:  kind,
			Color: a.Color,
		})
	}
	return actors, actorIDs, errs
}

// validateInteractions validates the steps against the actor ids and
// returns them, an unknown style read as solid: each is a message or a
// note (SQ3), and a step that is both, or neither, is an error on the step.
func validateInteractions(specs []InteractionSpec, actorIDs map[string]bool) ([]model.Interaction, ValidationErrors) {
	var errs ValidationErrors
	interactions := make([]model.Interaction, 0, len(specs))
	for i, it := range specs {
		field := fmt.Sprintf("interactions[%d]", i)

		message, note := it.From != "" || it.To != "", it.Note != "" || it.Actors != nil || it.Place != ""
		if message == note {
			msg := "must be a message (from, to) or a note (note, actors, place)"
			if message {
				msg += ", not both"
			}
			errs = append(errs, ValidationError{Field: field, Message: msg})
			interactions = append(interactions, model.Interaction{})
			continue
		}
		if note {
			n, noteErrs := validateNote(field, it, actorIDs)
			errs = append(errs, noteErrs...)
			interactions = append(interactions, n)
			continue
		}

		for _, end := range [...]struct{ key, id string }{{"from", it.From}, {"to", it.To}} {
			if end.id == "" {
				errs = append(errs, ValidationError{
					Field:   field + "." + end.key,
					Message: "must not be empty",
				})
			} else if !actorIDs[end.id] {
				errs = append(errs, ValidationError{
					Field:   field + "." + end.key,
					Message: fmt.Sprintf("references unknown actor id %q", end.id),
				})
			}
		}

		style, styleErr := model.ParseInteractionStyle(it.Style)
		if styleErr != nil {
			errs = append(errs, ValidationError{
				Field:   field + ".style",
				Message: fmt.Sprintf("unknown interaction style %q", it.Style),
			})
			style = model.InteractionSolid
		}

		if err := validateColor(field+".color", it.Color); err != nil {
			errs = append(errs, *err)
		}

		interactions = append(interactions, model.Interaction{
			From:       it.From,
			To:         it.To,
			Label:      optionalLines(it.Label),
			Style:      style,
			Color:      it.Color,
			Activate:   it.Activate,
			Deactivate: it.Deactivate,
		})
	}
	return interactions, errs
}

// validateDeactivations reports every message that deactivates its from
// actor while no activation of it is open, counting the flags of every
// step before it in array order, and a message's own deactivation before
// its own activation (SQ5.2, SQ5.6), on the message's deactivate. A
// message from an unknown actor has its own error and adds none.
func validateDeactivations(interactions []model.Interaction, actorIDs map[string]bool) ValidationErrors {
	var errs ValidationErrors
	open := map[string]int{}
	for i, it := range interactions {
		if it.Deactivate && actorIDs[it.From] {
			if open[it.From] == 0 {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("interactions[%d].deactivate", i),
					Message: fmt.Sprintf("deactivates %q, which has no activation open: an earlier message's activate opens one", it.From),
				})
			} else {
				open[it.From]--
			}
		}
		if it.Activate {
			open[it.To]++
		}
	}
	return errs
}

// validateNote validates the note step it, at field, against the actor
// ids and returns it: its text is not empty; left and right take exactly
// one actor and over one or two, each a known actor named once; the
// message fields, the activation flags among them (SQ3.7), are not set.
func validateNote(field string, it InteractionSpec, actorIDs map[string]bool) (model.Interaction, ValidationErrors) {
	var errs ValidationErrors
	if it.Note == "" {
		errs = append(errs, ValidationError{Field: field + ".note", Message: "must not be empty"})
	}

	place, placeErr := model.ParseNotePlace(it.Place)
	if placeErr != nil {
		errs = append(errs, ValidationError{
			Field:   field + ".place",
			Message: fmt.Sprintf("unknown note place %q", it.Place),
		})
	}
	switch n := len(it.Actors); {
	case placeErr != nil:
	case place == model.NoteOver && (n < 1 || n > 2):
		errs = append(errs, ValidationError{
			Field:   field + ".actors",
			Message: fmt.Sprintf("a note over actors takes one or two actors, got %d", n),
		})
	case place != model.NoteOver && n != 1:
		errs = append(errs, ValidationError{
			Field:   field + ".actors",
			Message: fmt.Sprintf("a note %s of an actor takes exactly one actor, got %d", place, n),
		})
	}
	for j, id := range it.Actors {
		f := fmt.Sprintf("%s.actors[%d]", field, j)
		switch {
		case !actorIDs[id]:
			errs = append(errs, ValidationError{Field: f, Message: fmt.Sprintf("references unknown actor id %q", id)})
		case slices.Contains(it.Actors[:j], id):
			errs = append(errs, ValidationError{Field: f, Message: fmt.Sprintf("names actor %q twice", id)})
		}
	}

	for _, set := range [...]struct {
		key string
		set bool
	}{{"label", it.Label != ""}, {"style", it.Style != ""}, {"color", it.Color != ""}, {"activate", it.Activate}, {"deactivate", it.Deactivate}} {
		if set.set {
			errs = append(errs, ValidationError{
				Field:   field + "." + set.key,
				Message: fmt.Sprintf("a note takes no %s: it is a message's field", set.key),
			})
		}
	}

	return model.Interaction{
		Note:   multiLine(it.Note),
		Actors: it.Actors,
		Place:  place,
	}, errs
}

// validateFragments validates the fragments against the actor ids, the
// bounds each section gives (sectionBounds) and the number of interactions,
// and returns them, an unknown type read as alt. Fragments nest or stay
// apart: two whose spans cross would draw one frame through the other.
func validateFragments(specs []FragmentSpec, bounds [][]givenBounds, actorIDs map[string]bool, interactionCount int) ([]model.Fragment, ValidationErrors) {
	var errs ValidationErrors
	fragments := make([]model.Fragment, 0, len(specs))
	spans := make([][2]int, 0, len(specs))
	for i, f := range specs {
		field := fmt.Sprintf("fragments[%d]", i)

		fragType, typeErr := model.ParseFragmentType(f.Type)
		if typeErr != nil {
			errs = append(errs, ValidationError{
				Field:   field + ".type",
				Message: fmt.Sprintf("unknown fragment type %q", f.Type),
			})
			fragType = model.FragmentAlt
		}

		if len(f.Over) == 0 {
			errs = append(errs, ValidationError{
				Field:   field + ".over",
				Message: "must reference at least one actor",
			})
		}
		for j, actorID := range f.Over {
			if !actorIDs[actorID] {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("%s.over[%d]", field, j),
					Message: fmt.Sprintf("references unknown actor id %q", actorID),
				})
			}
		}

		if len(f.Sections) == 0 {
			errs = append(errs, ValidationError{
				Field:   field + ".sections",
				Message: "must have at least one section",
			})
		}

		sections, sectionErrs := validateSections(field, f.Sections, bounds[i], interactionCount)
		errs = append(errs, sectionErrs...)

		fragments = append(fragments, model.Fragment{
			Type:     fragType,
			Over:     f.Over,
			Sections: sections,
		})
		span := [2]int{-1, -1}
		if len(sections) > 0 && len(sections) == len(f.Sections) {
			span = [2]int{sections[0].Start, sections[len(sections)-1].End}
		}
		spans = append(spans, span)
	}
	return fragments, append(errs, crossingFragments(spans)...)
}

// validateSections validates the sections of fragment field against the
// bounds each gives and the number of interactions, and returns those that
// give both.
func validateSections(field string, specs []FragmentSectionSpec, bounds []givenBounds, interactionCount int) ([]model.FragmentSection, ValidationErrors) {
	var errs ValidationErrors
	sections := make([]model.FragmentSection, 0, len(specs))
	prevEnd := -1
	for j, sec := range specs {
		secField := fmt.Sprintf("%s.sections[%d]", field, j)
		missing := false
		for _, b := range []struct {
			name  string
			given *int
		}{{"start", bounds[j].Start}, {"end", bounds[j].End}} {
			if b.given == nil {
				errs = append(errs, ValidationError{Field: secField + "." + b.name, Message: "must be given"})
				missing = true
			}
		}
		if missing {
			continue
		}

		errs = append(errs, validateSection(secField, sec, interactionCount, prevEnd)...)
		prevEnd = max(prevEnd, sec.End)

		sections = append(sections, model.FragmentSection{
			Label: optionalLines(sec.Label),
			Start: sec.Start,
			End:   sec.End,
		})
	}
	return sections, errs
}

// validateSection checks a section that gives both bounds: each is an
// interaction index, start is no later than end, and the section starts
// after prevEnd, where the sections before it end.
func validateSection(secField string, sec FragmentSectionSpec, interactionCount, prevEnd int) ValidationErrors {
	var errs ValidationErrors
	if interactionCount == 0 {
		errs = append(errs, ValidationError{
			Field:   secField,
			Message: "fragment sections require at least one interaction",
		})
	} else {
		if sec.Start < 0 || sec.Start >= interactionCount {
			errs = append(errs, ValidationError{
				Field:   secField + ".start",
				Message: fmt.Sprintf("interaction index %d is out of bounds (0..%d)", sec.Start, interactionCount-1),
			})
		}
		if sec.End < 0 || sec.End >= interactionCount {
			errs = append(errs, ValidationError{
				Field:   secField + ".end",
				Message: fmt.Sprintf("interaction index %d is out of bounds (0..%d)", sec.End, interactionCount-1),
			})
		}
	}
	if sec.Start > sec.End {
		errs = append(errs, ValidationError{
			Field:   secField + ".start",
			Message: fmt.Sprintf("start %d must be <= end %d", sec.Start, sec.End),
		})
	}

	if sec.Start <= prevEnd {
		errs = append(errs, ValidationError{
			Field:   secField + ".start",
			Message: fmt.Sprintf("must come after the previous section's end (%d): sections run in order without overlapping", prevEnd),
		})
	}
	return errs
}

// crossingFragments reports every pair of fragments whose spans cross,
// under the later one. A fragment without a span ({-1, -1}: no sections,
// or one that did not give both bounds) crosses none.
func crossingFragments(spans [][2]int) ValidationErrors {
	var errs ValidationErrors
	for j, b := range spans {
		for i, a := range spans[:j] {
			if a[0] < 0 || b[0] < 0 {
				continue
			}
			if (a[0] < b[0] && b[0] <= a[1] && a[1] < b[1]) || (b[0] < a[0] && a[0] <= b[1] && b[1] < a[1]) {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("fragments[%d]", j),
					Message: fmt.Sprintf("spans interactions %d..%d, which cross fragments[%d]'s %d..%d: fragments must nest or stay apart", b[0], b[1], i, a[0], a[1]),
				})
			}
		}
	}
	return errs
}
