package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSingleLine_EscapesEveryControlCharacter(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"plain", "plain"},
		{"two\nlines", `two\nlines`},
		{"a\tb", `a\tb`},
		{"a\r\nb", `a\r\nb`},
		{"bell \u0007", `bell \u0007`},
		{"del \u007f", `del \u007f`},
		{"x\ufffe", `x\ufffe`},
		{"x\uffff", `x\uffff`},
		{"日本 é → ✓", "日本 é → ✓"},
	} {
		assert.Equal(t, tc.want, singleLine(tc.in), "%q", tc.in)
	}
}

func TestMultiLine_KeepsLineBreaks(t *testing.T) {
	assert.Equal(t, "API\nGateway", multiLine("API\nGateway"))
	assert.Equal(t, "API\nGateway", multiLine("API\r\nGateway"), "a CRLF breaks the line like LF")
	assert.Equal(t, `a\tb`+"\n"+`c\u0007`, multiLine("a\tb\nc\u0007"))
	assert.Equal(t, "a\n\nb\n", multiLine("a\n\nb\n"), "a blank line and a trailing one stay")
}

// controlSuffix gives a text field a bell, a tab and a newline, as JSON escapes.
const controlSuffix = `\u0007\t\n`

// TestParse_NoControlCharacterReachesTheModel gives every text field of each
// diagram type a bell, a tab and a newline, then walks the parsed model: a
// flow node's, edge's and group's label, a class relation's label and
// cardinalities and a package's label, and a sequence actor's and message's
// label and a section's guard keep their "\n"; every other field, a class
// member's text among them, escapes it.
func TestParse_NoControlCharacterReachesTheModel(t *testing.T) {
	const x = controlSuffix
	flow := `{"type":"flow","title":"T` + x + `","nodes":[{"id":"a","label":"A` + x + `"},{"id":"b","label":"B"}],` +
		`"edges":[{"from":"a","to":"b","label":"E` + x + `"}],"groups":[{"id":"g","label":"G` + x + `","contains":["a"]}]}`
	class := `{"type":"class","title":"T` + x + `","legend_labels":{"inheritance":"L` + x + `"},` +
		`"classes":[{"id":"a","label":"A` + x + `","stereotype":"S` + x + `","type_params":["P` + x + `"],` +
		`"attributes":[{"text":"f` + x + `"}],"methods":[{"text":"m` + x + `"}]},{"id":"b"}],` +
		`"relations":[{"from":"a","to":"b","kind":"inheritance","label":"R` + x + `","from_card":"1` + x + `","to_card":"2` + x + `"}],` +
		`"packages":[{"id":"p","label":"P` + x + `","contains":["a"]}]}`
	seq := `{"type":"sequence","title":"T` + x + `","actors":[{"id":"a","label":"A` + x + `"},{"id":"b","label":"B"}],` +
		`"interactions":[{"from":"a","to":"b","label":"M` + x + `"}],` +
		`"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":"S` + x + `","start":0,"end":0}]}]}`

	// a field that keeps its line break prints the bell and the tab as
	// escapes, and keeps the "\n"
	const kept = `\u0007\t` + "\n"
	g, err := ParseFlow([]byte(flow))
	require.NoError(t, err)
	assertNoControls(t, reflect.ValueOf(g), "flow", func(path string) bool {
		return (strings.HasPrefix(path, "flow.Nodes[") || strings.HasPrefix(path, "flow.Edges[") || strings.HasPrefix(path, "flow.Groups[")) &&
			strings.HasSuffix(path, ".Label")
	})
	assert.Equal(t, "E"+kept, g.Edges[0].Label, "an edge label keeps its \\n")
	assert.Equal(t, "G"+kept, g.Groups[0].Label, "a group label keeps its \\n")
	c, err := ParseClass([]byte(class))
	require.NoError(t, err)
	assertNoControls(t, reflect.ValueOf(c), "class", func(path string) bool {
		if strings.HasPrefix(path, "class.Groups[") {
			return strings.HasSuffix(path, ".Label")
		}
		if !strings.HasPrefix(path, "class.Edges[") {
			return false
		}
		return strings.HasSuffix(path, ".Label") || strings.HasSuffix(path, ".FromCard") || strings.HasSuffix(path, ".ToCard")
	})
	assert.Equal(t, "P"+kept, c.Groups[0].Label, "a package label keeps its \\n")
	// inheritance stores the relation with its ends exchanged, its
	// cardinalities with them
	assert.Equal(t, [3]string{"R" + kept, "2" + kept, "1" + kept}, [3]string{c.Edges[0].Label, c.Edges[0].FromCard, c.Edges[0].ToCard},
		"a relation label and its cardinalities keep their \\n")
	assert.Equal(t, `f\u0007\t\n`, c.Nodes[0].Members.Attributes[0].Text, "a class member still escapes it")
	s, err := ParseSequence([]byte(seq))
	require.NoError(t, err)
	assertNoControls(t, reflect.ValueOf(s), "sequence", func(path string) bool {
		return (strings.HasPrefix(path, "sequence.Actors[") || strings.HasPrefix(path, "sequence.Interactions[") ||
			strings.HasPrefix(path, "sequence.Fragments[")) && strings.HasSuffix(path, ".Label")
	})
	assert.Equal(t, [3]string{"A" + kept, "M" + kept, "S" + kept}, [3]string{s.Actors[0].Label, s.Interactions[0].Label, s.Fragments[0].Sections[0].Label},
		"an actor label, a message label and a section guard keep their \\n")
}

// assertNoControls walks v and fails on a string holding a control
// character; at a path keepsNewline accepts, a "\n" is allowed.
func assertNoControls(t *testing.T, v reflect.Value, path string, keepsNewline func(string) bool) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			assertNoControls(t, v.Elem(), path, keepsNewline)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			assertNoControls(t, v.Field(i), path+"."+v.Type().Field(i).Name, keepsNewline)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			assertNoControls(t, v.Index(i), fmt.Sprintf("%s[%d]", path, i), keepsNewline)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			assertNoControls(t, it.Value(), fmt.Sprintf("%s[%v]", path, it.Key()), keepsNewline)
		}
	case reflect.String:
		s := v.String()
		if keepsNewline(path) {
			s = strings.ReplaceAll(s, "\n", "")
		}
		assert.False(t, strings.ContainsFunc(s, unicode.IsControl), "%s = %q", path, v.String())
	}
}

// blankTexts are texts with no display width once their spaces are
// trimmed: newlines alone, blank lines, a combining mark, a joiner, a
// zero-width space.
var blankTexts = []string{"\n", "\n\n", " \n ", "\u0301", "\u200d", " \u0301 \n\u200b"}

// textFields parses one spec of each type whose every text field is v,
// the node's and the actor's labels included, and returns the parsed
// fields by name.
func textFields(t *testing.T, v string) map[string]string {
	t.Helper()
	q, err := json.Marshal(v)
	require.NoError(t, err)
	x := string(q)
	flow := `{"type":"flow","title":` + x + `,"nodes":[{"id":"a","label":` + x + `},{"id":"b","label":"B"}],` +
		`"edges":[{"from":"a","to":"b","label":` + x + `}],"groups":[{"id":"g","label":` + x + `,"contains":["a"]}]}`
	class := `{"type":"class","title":` + x + `,"classes":[{"id":"a"},{"id":"b"}],` +
		`"relations":[{"from":"a","to":"b","label":` + x + `,"from_card":` + x + `,"to_card":` + x + `}],` +
		`"packages":[{"id":"p","label":` + x + `,"contains":["a"]}]}`
	seq := `{"type":"sequence","title":` + x + `,"actors":[{"id":"a","label":` + x + `},{"id":"b","label":"B"}],` +
		`"interactions":[{"from":"a","to":"b","label":` + x + `}],` +
		`"fragments":[{"type":"alt","over":["a","b"],"sections":[{"label":` + x + `,"start":0,"end":0}]}]}`
	g, err := ParseFlow([]byte(flow))
	require.NoError(t, err, "%q", v)
	c, err := ParseClass([]byte(class))
	require.NoError(t, err, "%q", v)
	s, err := ParseSequence([]byte(seq))
	require.NoError(t, err, "%q", v)
	return map[string]string{
		"flow title":     g.Title,
		"node label":     g.Nodes[0].Label,
		"edge label":     g.Edges[0].Label,
		"group label":    g.Groups[0].Label,
		"class title":    c.Title,
		"relation label": c.Edges[0].Label,
		"from_card":      c.Edges[0].FromCard,
		"to_card":        c.Edges[0].ToCard,
		"package label":  c.Groups[0].Label,
		"sequence title": s.Title,
		"actor label":    s.Actors[0].Label,
		"message label":  s.Interactions[0].Label,
		"guard":          s.Fragments[0].Sections[0].Label,
	}
}

// TestParse_ATextOfNoDisplayWidthIsNone: a text field that may stand for
// none, an edge's, a relation's or a message's label, a cardinality, a
// group's or a package's title, a guard or the diagram title, parses as
// none when every line of it has no display width once its spaces are
// trimmed, so no stage sees a box with nothing to draw in it. A node's and
// an actor's label, which their own boxes hold whatever it reads, keep
// their lines. The control: a text with ink keeps every line, a blank and
// a trailing one included, and a tab prints as its escape, which is ink.
func TestParse_ATextOfNoDisplayWidthIsNone(t *testing.T) {
	for _, v := range blankTexts {
		for field, got := range textFields(t, v) {
			if field == "node label" || field == "actor label" {
				assert.Equal(t, multiLine(v), got, "%s %q keeps its lines", field, v)
				continue
			}
			assert.Empty(t, got, "%s %q is none", field, v)
		}
	}
	for _, v := range []string{"a\n", "\na", "\t"} {
		want := multiLine(v)
		for field, got := range textFields(t, v) {
			if strings.HasSuffix(field, "title") {
				assert.Equal(t, multiLine(strings.TrimSpace(v)), got, "%s %q, its spaces trimmed", field, v)
				continue
			}
			assert.Equal(t, want, got, "%s %q", field, v)
		}
	}
}

// TestParse_ATitleKeepsItsLines: the diagram title of each type keeps an
// interior "\n" (a CRLF read as one), and a blank line inside it, its
// spaces and newlines trimmed only at its two ends.
func TestParse_ATitleKeepsItsLines(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{" Order\npipeline \n", "Order\npipeline"},
		{"Order\r\npipeline", "Order\npipeline"},
		{"a\n\nb", "a\n\nb"},
	} {
		got := textFields(t, tc.in)
		for _, field := range []string{"flow title", "class title", "sequence title"} {
			assert.Equal(t, tc.want, got[field], "%s %q", field, tc.in)
		}
	}
}
