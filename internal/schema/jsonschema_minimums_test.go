package schema

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// minimumSamples are the specs whose string and array properties
// TestJSONSchema_MinimumsMatchValidation empties in turn: requiredSamples,
// the sequence one with two more steps that set a key to "", which reads
// as unset there: a message's note, and a note's from and to.
var minimumSamples = map[string]string{
	"flow": requiredSamples["flow"],
	"sequence": `{"type":"sequence","title":"T","theme":"default","activations":true,
		"actors":[{"id":"a","label":"A","kind":"actor","color":"red"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"hi","style":"solid","color":"blue"},{"from":"b","to":"a","label":"ok"},
			{"note":"n","actors":["a"],"place":"left"},
			{"from":"a","to":"b","note":""},
			{"note":"m","actors":["a","b"],"from":"","to":""}],
		"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"yes","start":0,"end":0},{"label":"no","start":1,"end":1}]}],
		"ignore":["vague-edge-label"]}`,
	"class": requiredSamples["class"],
}

// emptyOf is the empty value the minimums test gives a property of
// schema prop: "" for a string without an enum, [] for an array, nil for
// any other.
func emptyOf(prop map[string]any) any {
	switch prop["type"] {
	case "string":
		if _, enum := prop["enum"]; !enum {
			return ""
		}
	case "array":
		return []any{}
	}
	return nil
}

// with returns a deep copy of doc with key set to value in the object at
// path.
func with(t *testing.T, doc string, path []any, key string, value any) []byte {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal([]byte(doc), &v))
	objectAt(v, path)[key] = value
	out, err := json.Marshal(v)
	require.NoError(t, err)
	return out
}

// TestJSONSchema_MinimumsMatchValidation: the schema rejects an empty
// string or an empty array, with minLength 1 or minItems 1, exactly where
// diago reports one. Every object of a sample spec has each of its string
// and array properties set empty in turn, to "" or []: diago's verdict is
// an error on that field, the schema's the mutated spec against the whole
// schema. A minimum that holds in one alternative of a sequence step
// stands in that alternative, so a note's empty from and a message's
// empty note read as unset in both. An enum property is left out: no enum
// lists "", so the schema rejects an empty one by its enum, where diago
// rejects it too (a fragment's type) or reads it as the default (a shape,
// a place), and a minimum would change nothing.
func TestJSONSchema_MinimumsMatchValidation(t *testing.T) {
	// skipped lists the definitions no valid spec reaches, with the
	// reason; the samples reach every one today.
	skipped := map[string]string{}
	// rejected are specs diago rejects for an empty array or string, each
	// of which the schema rejects too.
	rejected := map[string][]string{
		"flow":     {`{"type":"flow","nodes":[]}`, `{"type":"flow","nodes":[{"id":"","label":""}]}`},
		"sequence": {`{"type":"sequence","actors":[]}`},
		"class":    {`{"type":"class","classes":[]}`},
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

			for _, spec := range rejected[specType] {
				require.Error(t, parseFor(specType, []byte(spec)), "diago rejects %s", spec)
				assert.False(t, accepts([]byte(spec)), "the schema takes %s, which diago rejects", spec)
			}

			sample := minimumSamples[specType]
			require.NoError(t, parseFor(specType, []byte(sample)), "the sample is valid")
			require.True(t, accepts([]byte(sample)), "the schema rejects the sample, which diago takes")
			var doc any
			require.NoError(t, json.Unmarshal([]byte(sample), &doc))
			var objs []instance
			walk(defs, strings.TrimPrefix(raw["$ref"].(string), "#/$defs/"), doc, nil, &objs)
			sort.Slice(objs, func(i, j int) bool { return fieldPath(objs[i].path) < fieldPath(objs[j].path) })

			reached, emptied := map[string]bool{}, map[string]bool{}
			for _, o := range objs {
				reached[o.def] = true
				props := defs[o.def].(map[string]any)["properties"].(map[string]any)
				obj := objectAt(doc, o.path)
				keys := make([]string, 0, len(obj))
				for key := range obj {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					empty := emptyOf(props[key].(map[string]any))
					if empty == nil {
						continue
					}
					emptied[o.def+"."+key] = true
					field := fieldPath(append(append([]any{}, o.path...), key))
					mutated := with(t, sample, o.path, key, empty)
					diagoRejects := len(errorsOn(parseFor(specType, mutated), field)) > 0
					schemaRejects := !accepts(mutated)
					keyword := "minLength"
					if _, isArray := empty.([]any); isArray {
						keyword = "minItems"
					}
					switch {
					case diagoRejects && !schemaRejects:
						t.Errorf("diago rejects an empty %s and the schema takes it: %s.%s lacks %s 1", field, o.def, key, keyword)
					case schemaRejects && !diagoRejects:
						t.Errorf("the schema rejects an empty %s and diago takes it: %s.%s has a minimum diago does not enforce", field, o.def, key)
					}
				}
			}
			for name, d := range defs {
				if _, skip := skipped[name]; skip {
					continue
				}
				assert.True(t, reached[name], "the %s sample never reaches %s", specType, name)
				for key, prop := range d.(map[string]any)["properties"].(map[string]any) {
					if emptyOf(prop.(map[string]any)) != nil {
						assert.True(t, emptied[name+"."+key], "the %s sample never sets %s.%s", specType, name, key)
					}
				}
			}
		})
	}
}
