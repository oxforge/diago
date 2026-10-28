package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requiredSamples are specs that hold every object kind of their type,
// most with their optional properties set, so the walk below meets every
// property the schema describes.
var requiredSamples = map[string]string{
	"flow": `{"type":"flow","title":"T","theme":"default","direction":"DOWN",
		"nodes":[{"id":"a","label":"A","shape":"rect","color":"red"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
		"edges":[{"id":"e1","from":"a","to":"b","label":"x","style":"dashed","direction":"both","color":"blue","flat":false}],
		"groups":[{"id":"g","label":"G","contains":["b","h"],"color":"gray"},{"id":"h","label":"H","contains":["c"]}],
		"ignore":["isolated-node"]}`,
	"sequence": `{"type":"sequence","title":"T","theme":"default","activations":true,
		"actors":[{"id":"a","label":"A","color":"red"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"hi","style":"solid","color":"blue"},{"from":"b","to":"a","label":"ok"},
			{"note":"n","actors":["a"],"place":"left"}],
		"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"yes","start":0,"end":0},{"label":"no","start":1,"end":1}]}],
		"ignore":["vague-edge-label"]}`,
	"class": `{"type":"class","title":"T","theme":"default","direction":"DOWN",
		"classes":[{"id":"o","label":"Order","stereotype":"entity","type_params":["T"],"color":"blue",
			"attributes":[{"visibility":"-","text":"id: string"}],
			"methods":[{"visibility":"+","text":"total(): Money","static":true,"abstract":false}]},
			{"id":"i","label":"Item"}],
		"relations":[{"id":"r1","from":"o","to":"i","kind":"composition","label":"has","from_card":"1","to_card":"*","color":"red"}],
		"packages":[{"id":"p","label":"P","contains":["o","i"],"color":"gray"}],
		"legend":true,"legend_labels":{"composition":"has"},"ignore":["god-class"]}`,
}

// instance is an object of the sample spec, the JSON path to it and the
// schema definition that describes it.
type instance struct {
	path []any // string keys and int indexes
	def  string
}

// fieldPath renders path the way validation errors name fields:
// nodes[0].label.
func fieldPath(path []any) string {
	var b strings.Builder
	for _, p := range path {
		switch p := p.(type) {
		case int:
			fmt.Fprintf(&b, "[%d]", p)
		case string:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(p)
		}
	}
	return b.String()
}

// refName returns the definition a property schema points at, directly
// or through its items, or "".
func refName(prop map[string]any) string {
	if ref, ok := prop["$ref"].(string); ok {
		return strings.TrimPrefix(ref, "#/$defs/")
	}
	if items, ok := prop["items"].(map[string]any); ok {
		return refName(items)
	}
	return ""
}

// walk collects every object of node that the schema describes, from
// definition def down.
func walk(defs map[string]any, def string, node any, path []any, out *[]instance) {
	obj, ok := node.(map[string]any)
	if !ok {
		return
	}
	*out = append(*out, instance{path: path, def: def})
	props, _ := defs[def].(map[string]any)["properties"].(map[string]any)
	for key, val := range obj {
		prop, ok := props[key].(map[string]any)
		if !ok {
			continue
		}
		ref := refName(prop)
		if ref == "" {
			continue
		}
		child := append(append([]any{}, path...), key)
		if arr, ok := val.([]any); ok {
			for i, el := range arr {
				walk(defs, ref, el, append(append([]any{}, child...), i), out)
			}
			continue
		}
		walk(defs, ref, val, child, out)
	}
}

// objectAt returns the object at path in doc, a decoded JSON value.
func objectAt(doc any, path []any) map[string]any {
	node := doc
	for _, p := range path {
		switch p := p.(type) {
		case int:
			node = node.([]any)[p]
		case string:
			node = node.(map[string]any)[p]
		}
	}
	return node.(map[string]any)
}

// without returns a deep copy of doc with key deleted from the object at
// path.
func without(t *testing.T, doc string, path []any, key string) []byte {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal([]byte(doc), &v))
	delete(objectAt(v, path), key)
	out, err := json.Marshal(v)
	require.NoError(t, err)
	return out
}

func parseFor(specType string, data []byte) error {
	var err error
	switch specType {
	case "flow":
		_, err = ParseFlow(data)
	case "sequence":
		_, err = ParseSequence(data)
	case "class":
		_, err = ParseClass(data)
	}
	return err
}

// errorsOn returns the validation errors of err whose field is field or
// lies under it.
func errorsOn(err error, field string) []string {
	var ve ValidationErrors
	if !errors.As(err, &ve) {
		if err != nil {
			return []string{err.Error()}
		}
		return nil
	}
	var out []string
	for _, e := range ve {
		if e.Field == field || strings.HasPrefix(e.Field, field+".") || strings.HasPrefix(e.Field, field+"[") {
			out = append(out, e.Field+": "+e.Message)
		}
	}
	return out
}

// requiredOf is the properties def requires of obj: those its required
// list names, and those of each oneOf alternative whose required
// properties obj all sets, the alternative obj is.
func requiredOf(def, obj map[string]any) map[string]bool {
	required := map[string]bool{}
	reqList, _ := def["required"].([]any)
	for _, r := range reqList {
		required[r.(string)] = true
	}
	alts, _ := def["oneOf"].([]any)
	for _, a := range alts {
		altList, _ := a.(map[string]any)["required"].([]any)
		all := true
		for _, r := range altList {
			_, present := obj[r.(string)]
			all = all && present
		}
		for _, r := range altList {
			if all {
				required[r.(string)] = true
			}
		}
	}
	return required
}

// requiredLists is every list of required properties def holds: its own
// and each oneOf alternative's.
func requiredLists(def map[string]any) [][]any {
	reqList, _ := def["required"].([]any)
	lists := [][]any{reqList}
	alts, _ := def["oneOf"].([]any)
	for _, a := range alts {
		altList, _ := a.(map[string]any)["required"].([]any)
		lists = append(lists, altList)
	}
	return lists
}

// TestJSONSchema_RequiredMatchesValidation: the schema marks a property
// required exactly when diago rejects a spec without it. Every object of a
// sample spec loses each of its properties in turn: a required one must
// draw a validation error on its field, an optional one none. A property
// a oneOf alternative requires is required of an object that is that
// alternative, one setting every property it requires: a sequence step's
// from and to for a message, its note and actors for a note.
func TestJSONSchema_RequiredMatchesValidation(t *testing.T) {
	for _, specType := range []string{"flow", "sequence", "class"} {
		t.Run(specType, func(t *testing.T) {
			sample := requiredSamples[specType]
			require.NoError(t, parseFor(specType, []byte(sample)), "the sample is valid")
			data, err := GenerateJSONSchema(specType)
			require.NoError(t, err)
			var raw map[string]any
			require.NoError(t, json.Unmarshal(data, &raw))
			defs := raw["$defs"].(map[string]any)
			root := strings.TrimPrefix(raw["$ref"].(string), "#/$defs/")
			var doc any
			require.NoError(t, json.Unmarshal([]byte(sample), &doc))
			var objs []instance
			walk(defs, root, doc, nil, &objs)

			seen := map[string]bool{}
			for _, o := range objs {
				def := defs[o.def].(map[string]any)
				obj := objectAt(doc, o.path)
				required := requiredOf(def, obj)
				var keys []string
				for k := range def["properties"].(map[string]any) {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, key := range keys {
					if _, present := obj[key]; !present {
						continue
					}
					seen[o.def+"."+key] = true
					field := fieldPath(append(append([]any{}, o.path...), key))
					got := errorsOn(parseFor(specType, without(t, sample, o.path, key)), field)
					if required[key] {
						assert.NotEmpty(t, got, "%s.%s is required in the schema, but a spec without %s parses", o.def, key, field)
					} else {
						assert.Empty(t, got, "%s.%s is optional in the schema, but a spec without %s fails", o.def, key, field)
					}
				}
			}
			for name, d := range defs {
				for _, reqList := range requiredLists(d.(map[string]any)) {
					for _, r := range reqList {
						assert.True(t, seen[name+"."+r.(string)], "the %s sample never sets required %s.%s", specType, name, r)
					}
				}
			}
		})
	}
}

// TestJSONSchema_FilesAreCurrent: schemas/*.json is what `just schemas`
// writes from the spec structs.
func TestJSONSchema_FilesAreCurrent(t *testing.T) {
	for _, specType := range []string{"flow", "sequence", "class"} {
		want, err := GenerateJSONSchema(specType)
		require.NoError(t, err)
		got, err := os.ReadFile(filepath.Join("..", "..", "schemas", specType+".json"))
		require.NoError(t, err)
		assert.Equal(t, string(want)+"\n", string(got), "schemas/%s.json is stale: run just schemas", specType)
	}
}

// matches reports whether v, a decoded JSON value, matches s, a schema
// of the generated files, a $ref resolved in defs (nil when s holds
// none), under the keywords those files use. A keyword applies only to
// the values it constrains, as in JSON Schema: minLength to a string,
// minItems and items to an array, required, properties and
// additionalProperties to an object. Any other keyword fails the test, so
// the check cannot pass by ignoring one; every subschema is evaluated,
// even under a verdict already false, so none hides one.
func matches(t *testing.T, defs map[string]any, s map[string]any, v any) bool {
	t.Helper()
	obj, isObject := v.(map[string]any)
	arr, isArray := v.([]any)
	ok := true
	for key, val := range s {
		switch key {
		case "$schema", "$id", "$defs", "description":
			// Annotations, or definitions $ref reaches: none asserts.
		case "$ref":
			name := strings.TrimPrefix(val.(string), "#/$defs/")
			def, found := defs[name].(map[string]any)
			require.True(t, found, "matches finds no definition %s", name)
			ok = matches(t, defs, def, v) && ok
		case "type":
			ok = hasType(t, v, val.(string)) && ok
		case "enum":
			ok = ok && slices.ContainsFunc(val.([]any), func(e any) bool { return reflect.DeepEqual(e, v) })
		case "const":
			ok = ok && reflect.DeepEqual(v, val)
		case "minLength":
			if str, isString := v.(string); isString {
				ok = ok && float64(utf8.RuneCountInString(str)) >= val.(float64)
			}
		case "minItems":
			if isArray {
				ok = ok && float64(len(arr)) >= val.(float64)
			}
		case "items":
			for _, el := range arr {
				ok = matches(t, defs, val.(map[string]any), el) && ok
			}
		case "required":
			if isObject {
				for _, r := range val.([]any) {
					_, present := obj[r.(string)]
					ok = ok && present
				}
			}
		case "properties":
			for name, prop := range val.(map[string]any) {
				if el, present := obj[name]; present {
					ok = matches(t, defs, prop.(map[string]any), el) && ok
				}
			}
		case "additionalProperties":
			declared, _ := s["properties"].(map[string]any)
			for name, el := range obj {
				if _, known := declared[name]; known {
					continue
				}
				switch extra := val.(type) {
				case bool:
					ok = ok && extra
				case map[string]any:
					ok = matches(t, defs, extra, el) && ok
				default:
					t.Fatalf("matches does not evaluate additionalProperties %v", val)
				}
			}
		case "not":
			ok = !matches(t, defs, val.(map[string]any), v) && ok
		case "anyOf":
			ok = matching(t, defs, val.([]any), v) > 0 && ok
		case "oneOf":
			ok = matching(t, defs, val.([]any), v) == 1 && ok
		default:
			t.Fatalf("matches does not evaluate %s", key)
		}
	}
	return ok
}

// matching counts the schemas of alts that v matches.
func matching(t *testing.T, defs map[string]any, alts []any, v any) int {
	t.Helper()
	n := 0
	for _, alt := range alts {
		if matches(t, defs, alt.(map[string]any), v) {
			n++
		}
	}
	return n
}

// hasType reports whether v, a decoded JSON value, is of the JSON Schema
// type typ.
func hasType(t *testing.T, v any, typ string) bool {
	t.Helper()
	switch typ {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f)
	}
	t.Fatalf("matches does not evaluate type %s", typ)
	return false
}

// TestJSONSchema_AStepIsAMessageOrANote: the schema takes a sequence step
// exactly when diago does, the step matching one alternative of its oneOf:
// a message (from and to) that sets none of a note's fields, or a note
// (note and actors) that sets none of a message's. A note with from, a
// label or an activation flag, a message with a place, and a message with
// an empty from or to or a note with an empty text, are rejected by both;
// an empty string or a false flag of the other alternative sets nothing,
// in both.
func TestJSONSchema_AStepIsAMessageOrANote(t *testing.T) {
	data, err := GenerateJSONSchema("sequence")
	require.NoError(t, err)
	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	alts := raw["$defs"].(map[string]any)["InteractionSpec"].(map[string]any)["oneOf"].([]any)
	require.Len(t, alts, 2)
	for _, tc := range []struct {
		step  string
		valid bool
	}{
		{`{"from":"a","to":"b"}`, true},
		{`{"from":"a","to":"b","label":"x","style":"dashed","color":"red","activate":true}`, true},
		{`{"from":"a","to":"b","note":""}`, true},
		{`{"note":"n","actors":["a"]}`, true},
		{`{"note":"n","actors":["a","b"],"place":"over"}`, true},
		{`{"note":"n","actors":["a"],"from":"","label":"","activate":false,"deactivate":false}`, true},
		{`{"note":"n","actors":["a"],"from":"a"}`, false},
		{`{"note":"n","actors":["a"],"to":"b"}`, false},
		{`{"note":"n","actors":["a"],"label":"x"}`, false},
		{`{"note":"n","actors":["a"],"style":"dashed"}`, false},
		{`{"note":"n","actors":["a"],"color":"red"}`, false},
		{`{"note":"n","actors":["a"],"activate":true}`, false},
		{`{"note":"n","actors":["a"],"deactivate":true}`, false},
		{`{"from":"a","to":"b","note":"n"}`, false},
		{`{"from":"a","to":"b","actors":["a"]}`, false},
		{`{"from":"a","to":"b","actors":[]}`, false},
		{`{"from":"a","to":"b","place":"left"}`, false},
		{`{"from":"","to":"b"}`, false},
		{`{"from":"a","to":""}`, false},
		{`{"note":"","actors":["a"]}`, false},
		{`{"label":"x"}`, false},
		{`{}`, false},
	} {
		t.Run(tc.step, func(t *testing.T) {
			spec := `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[` + tc.step + `]}`
			assert.Equal(t, tc.valid, errorsOn(parseFor("sequence", []byte(spec)), "interactions[0]") == nil, "diago's verdict")
			var obj map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.step), &obj))
			n := 0
			for _, alt := range alts {
				if matches(t, nil, alt.(map[string]any), obj) {
					n++
				}
			}
			assert.Equal(t, tc.valid, n == 1, "the schema's verdict: the step matches %d alternatives", n)
		})
	}
}

// TestJSONSchema_RejectsWhatTheCheckerWarnsAbout pins the decided
// difference: the schema is stricter than the CLI. A key diago ignores
// with an unknown-field or removed-field warning is a schema error, so an
// editor flags it, while diago still warns and renders.
func TestJSONSchema_RejectsWhatTheCheckerWarnsAbout(t *testing.T) {
	body := map[string]string{
		"flow":     `"nodes":[{"id":"a","label":"A"}],"edges":[]`,
		"sequence": `"actors":[{"id":"a","label":"A"}],"interactions":[]`,
		"class":    `"classes":[{"id":"a","label":"A"}]`,
	}
	for _, specType := range []string{"flow", "sequence", "class"} {
		t.Run(specType, func(t *testing.T) {
			data, err := GenerateJSONSchema(specType)
			require.NoError(t, err)
			var raw map[string]any
			require.NoError(t, json.Unmarshal(data, &raw))
			defs := raw["$defs"].(map[string]any)
			accepts := func(spec []byte) bool {
				var doc any
				require.NoError(t, json.Unmarshal(spec, &doc))
				return matches(t, defs, raw, doc)
			}
			mk := func(extra string) []byte {
				return []byte(`{"type":"` + specType + `",` + extra + body[specType] + `}`)
			}

			// style is a removed field on flow and class, unknown on sequence.
			rule := RuleRemovedField
			if specType == "sequence" {
				rule = RuleUnknownField
			}
			for key, want := range map[string]string{"style": rule, "bogus": RuleUnknownField} {
				spec := mk(`"` + key + `":"x",`)
				adv, err := Check(spec, CheckOptions{})
				require.NoError(t, err)
				var rules []string
				for _, a := range adv {
					if a.Field == key {
						rules = append(rules, a.Rule)
					}
				}
				assert.Equal(t, []string{want}, rules, "%s is advised", key)
				require.NoError(t, parseFor(specType, spec), "%s is no parse error", key)
				assert.False(t, accepts(spec), "the schema takes %s, which the checker warns about", key)
			}
			require.True(t, accepts(mk(``)), "the schema rejects a clean spec")
		})
	}
}

// TestJSONSchema_SaysWhyItIsStricter: every schema's root description
// tells an editor user why it flags keys diago accepts.
func TestJSONSchema_SaysWhyItIsStricter(t *testing.T) {
	for _, specType := range []string{"flow", "sequence", "class"} {
		t.Run(specType, func(t *testing.T) {
			got, err := os.ReadFile(filepath.Join("..", "..", "schemas", specType+".json"))
			require.NoError(t, err)
			var raw struct {
				Description string `json:"description"`
			}
			require.NoError(t, json.Unmarshal(got, &raw))
			assert.Contains(t, raw.Description, "an empty enum value")
			assert.Contains(t, raw.Description, "diago warns about an unknown")
			assert.Contains(t, raw.Description, "reads an empty enum value as its default and renders")
			if specType == "sequence" {
				assert.NotContains(t, raw.Description, "removed")
			} else {
				assert.Contains(t, raw.Description, "rejects unknown and removed keys")
				assert.Contains(t, raw.Description, "an unknown or removed key")
			}
		})
	}
}

// TestJSONSchema_SequenceStepIsStrictModeClean: a step's alternatives type
// every property they test and declare every property they require, as a
// validator in strict mode demands.
func TestJSONSchema_SequenceStepIsStrictModeClean(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("..", "..", "schemas", "sequence.json"))
	require.NoError(t, err)
	var doc struct {
		Defs map[string]struct {
			OneOf []struct {
				Not struct {
					AnyOf []struct {
						Properties map[string]struct {
							Type string `json:"type"`
						} `json:"properties"`
						Required []string `json:"required"`
					} `json:"anyOf"`
				} `json:"not"`
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"oneOf"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(got, &doc))
	step := doc.Defs["InteractionSpec"]
	require.Len(t, step.OneOf, 2)
	for i, alt := range step.OneOf {
		for _, key := range alt.Required {
			assert.Contains(t, alt.Properties, key, "alternative %d requires %s without declaring it", i, key)
		}
		require.NotEmpty(t, alt.Not.AnyOf)
		for _, set := range alt.Not.AnyOf {
			require.Len(t, set.Required, 1)
			key := set.Required[0]
			assert.Contains(t, set.Properties, key, "alternative %d: the %s test declares no property", i, key)
			assert.NotEmpty(t, set.Properties[key].Type, "alternative %d: the %s test has no type", i, key)
		}
	}
}
