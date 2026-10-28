package schema

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/invopop/jsonschema"
)

// optionalProperties lists, per definition, the properties a spec may leave
// out although their struct fields have no omitempty: diago accepts a spec
// without them, and the importer still writes them, empty, so its output
// stays a complete spec.
var optionalProperties = map[string][]string{
	"FlowSpec":            {"edges"},
	"GroupSpec":           {"contains"},
	"SequenceSpec":        {"interactions"},
	"FragmentSectionSpec": {"label"},
}

// JSONSchemaExtend makes a sequence step either a message, which needs from
// and to and sets none of a note's fields, or a note, which needs its text
// and its actors and sets none of a message's: the schema takes one or the
// other, never both, as validation does (SQ3). A message's from and to and
// a note's text must not be empty in that alternative only: in the other
// one an empty value reads as unset.
func (InteractionSpec) JSONSchemaExtend(s *jsonschema.Schema) {
	s.OneOf = []*jsonschema.Schema{
		notEmpty(&jsonschema.Schema{Required: []string{"from", "to"}, Not: setsAny(s, "note", "actors", "place")}, "from", "to"),
		notEmpty(&jsonschema.Schema{Required: []string{"note", "actors"}, Not: setsAny(s, "from", "to", "label", "style", "color", "activate", "deactivate")}, "note"),
	}
}

// notEmpty returns alt with each of the keys, when set, required to be a
// string of at least one character.
func notEmpty(alt *jsonschema.Schema, keys ...string) *jsonschema.Schema {
	one := uint64(1)
	if alt.Properties == nil {
		alt.Properties = jsonschema.NewProperties()
	}
	for _, key := range keys {
		alt.Properties.Set(key, &jsonschema.Schema{Type: "string", MinLength: &one})
	}
	return alt
}

// setsAny is a schema an object matches when it sets any of the keys of
// s's properties as validation reads a step: a string that is not empty,
// a boolean that is true, an array of any length.
func setsAny(s *jsonschema.Schema, keys ...string) *jsonschema.Schema {
	one := uint64(1)
	sets := make([]*jsonschema.Schema, 0, len(keys))
	for _, key := range keys {
		set := &jsonschema.Schema{Required: []string{key}}
		var value *jsonschema.Schema
		if prop, ok := s.Properties.Get(key); ok {
			switch prop.Type {
			case "string":
				value = &jsonschema.Schema{MinLength: &one}
			case "boolean":
				value = &jsonschema.Schema{Const: true}
			}
		}
		if value != nil {
			set.Properties = jsonschema.NewProperties()
			set.Properties.Set(key, value)
		}
		sets = append(sets, set)
	}
	return &jsonschema.Schema{AnyOf: sets}
}

// strictnessDescription is each schema's root description. The schemas keep
// additionalProperties false on every object although diago itself ignores
// unknown and removed keys with a warning: an editor then flags a typo
// before the CLI is run. The text says so, so a user who sees the schema
// reject a spec diago renders knows it is by design.
const strictnessDescription = "This schema is stricter than diago: it rejects unknown and removed keys " +
	"so an editor flags a typo, while diago warns about them and renders the diagram anyway."

// GenerateJSONSchema generates a JSON Schema document for the given diagram type.
// Returns the schema as indented JSON bytes.
func GenerateJSONSchema(diagramType string) ([]byte, error) {
	var s *jsonschema.Schema
	r := new(jsonschema.Reflector)

	switch diagramType {
	case "flow":
		s = r.Reflect(&FlowSpec{})
	case "sequence":
		s = r.Reflect(&SequenceSpec{})
	case "class":
		s = r.Reflect(&ClassSpec{})
	default:
		return nil, fmt.Errorf("unknown diagram type: %q", diagramType)
	}
	s.Description = strictnessDescription
	for name, def := range s.Definitions {
		def.Required = slices.DeleteFunc(def.Required, func(p string) bool {
			return slices.Contains(optionalProperties[name], p)
		})
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal schema: %w", err)
	}
	return data, nil
}
