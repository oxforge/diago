package mermaid

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The header forms Sniff recognizes, plus the frontmatter and comment-only
// forms.
func TestSniff(t *testing.T) {
	cases := []struct {
		src  string
		want Kind
	}{
		{"sequenceDiagram\nA->>B: x", KindSequence},
		{"---\ntitle: t\n---\nsequenceDiagram", KindSequence},
		{"graph TD\na-->b", KindFlowchart},
		{"\ufeffgraph TD\na-->b", KindFlowchart},
		{"flowchart TD\na-->b", KindFlowchart},
		{"flowchart BT\na-->b", KindFlowchart},
		{"%% comment\n\n  classDiagram\n", KindClass},
		{`{ "nodes": [] }`, ""},
		{"", ""},
		{"%% only a comment\n", ""},
		{"---\ntitle: unclosed\ngraph TD", ""},
		{"graphs TD", ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, Sniff([]byte(c.src)), c.src)
	}
}

func TestSplitLines(t *testing.T) {
	got := splitLines([]byte("graph TD\r\n  a --> b %% trailing\n\n%% whole\n"))
	require.Len(t, got, 5)
	assert.Equal(t, line{1, "graph TD"}, got[0])
	assert.Equal(t, line{2, "a --> b"}, got[1])
	assert.Equal(t, line{3, ""}, got[2])
	assert.Equal(t, line{4, ""}, got[3])
	assert.Equal(t, line{5, ""}, got[4])
}

func TestSplitLines_BOM(t *testing.T) {
	got := splitLines([]byte("\ufeffgraph TD\n  a --> b\n"))
	require.NotEmpty(t, got)
	assert.Equal(t, line{1, "graph TD"}, got[0])
}

func TestUnquote(t *testing.T) {
	assert.Equal(t, `Quoted [label]`, unquote(`"Quoted [label]"`))
	assert.Equal(t, `plain`, unquote(` plain `))
	assert.Equal(t, `"`, unquote(`"`))
}

func TestParseFrontmatter(t *testing.T) {
	title, body, err := parseFrontmatter(splitLines([]byte("---\ntitle: Deploy pipeline\n---\ngraph TD\n")))
	require.NoError(t, err)
	assert.Equal(t, line{2, "Deploy pipeline"}, title, "the title keeps its line")
	// The trailing blank line (the split artifact of the source's final
	// "\n") is kept so later error line numbers match the source.
	require.Len(t, body, 2)
	assert.Equal(t, line{4, "graph TD"}, body[0])
	assert.Equal(t, line{5, ""}, body[1])

	title, _, err = parseFrontmatter(splitLines([]byte("---\ntitle: \"Order: states\"\n---\ngraph TD")))
	require.NoError(t, err)
	assert.Equal(t, line{2, "Order: states"}, title)

	title, body, err = parseFrontmatter(splitLines([]byte("graph TD\n  a --> b")))
	require.NoError(t, err)
	assert.Equal(t, line{}, title)
	assert.Len(t, body, 2)

	_, _, err = parseFrontmatter(splitLines([]byte("---\ntitle: Ok\nconfig: nope\n---\ngraph TD")))
	var pe *ParseError
	require.True(t, errors.As(err, &pe))
	assert.Equal(t, 3, pe.Line)
	assert.Contains(t, pe.Message, "config: nope")

	_, _, err = parseFrontmatter(splitLines([]byte("---\ntitle: Dangling\ngraph TD")))
	require.True(t, errors.As(err, &pe))
	assert.Equal(t, 1, pe.Line)
	assert.Equal(t, `unclosed frontmatter block (missing closing "---")`, pe.Message)
}

func TestParse_NotMermaid(t *testing.T) {
	for _, src := range []string{`{"type":"flow"}`, "", "%% only a comment\n", "---\ntitle: t\n---\n\n"} {
		res, err := Parse([]byte(src))
		assert.Nil(t, res)
		var pe *ParseError
		require.True(t, errors.As(err, &pe), src)
		assert.Equal(t, 1, pe.Line)
		assert.Equal(t, "not a Mermaid source", pe.Message)
		assert.Equal(t, "line 1: not a Mermaid source", err.Error())
	}
}

// TestParse_UnregisteredDialect pins the dispatch shape for a dialect that
// has no registered parser, by temporarily removing one. It mutates the
// package-level dialects map, so it must never run in parallel with the
// dialect tests; nothing in this package calls t.Parallel.
func TestParse_UnregisteredDialect(t *testing.T) {
	saved := dialects[KindFlowchart]
	delete(dialects, KindFlowchart)
	t.Cleanup(func() {
		if saved != nil {
			dialects[KindFlowchart] = saved
		}
	})
	_, err := Parse([]byte("graph TD\n  a --> b"))
	var pe *ParseError
	require.True(t, errors.As(err, &pe))
	assert.Equal(t, "the flowchart dialect is not supported", pe.Message)
}

// requireValid asserts the importer's JSON passes the dialect's parser and
// the advisory checker without error: the importer can never emit an
// invalid spec.
func requireValid(t *testing.T, kind Kind, js []byte) {
	t.Helper()
	var err error
	switch kind {
	case KindFlowchart:
		_, err = schema.ParseFlow(js)
	case KindSequence:
		_, err = schema.ParseSequence(js)
	case KindClass:
		_, err = schema.ParseClass(js)
	}
	require.NoError(t, err, string(js))
	_, err = schema.Check(js, schema.CheckOptions{})
	require.NoError(t, err)
}

// TestCorpus_InlineSourcesAreValid is a smoke check on a handful of inline
// sources: the property itself is carried by parseFlow, parseSeq and
// parseCls, which call requireValid on every source they translate.
func TestCorpus_InlineSourcesAreValid(t *testing.T) {
	for _, src := range []string{
		"graph TD\n  a --> b\n", zooSrc,
		"sequenceDiagram\nA->>B: x\nloop l\n  B-->>A: y\nend\n",
	} {
		res, err := Parse([]byte(src))
		require.NoError(t, err)
		requireValid(t, res.Kind, res.JSON)
	}
}

// splitLines strips a %% comment only outside a double-quoted run; a line
// with an unbalanced quote keeps its tail.
func TestSplitLines_PercentPercentInsideQuotes(t *testing.T) {
	got := splitLines([]byte("flowchart TD\n  A[\"50%% done\"] --> B[\"a %% b\"] %% real comment\n  C --> D %% tail\n%% whole line\n  A->>B: say \"hi %% x\n"))
	assert.Equal(t, `A["50%% done"] --> B["a %% b"]`, got[1].text)
	assert.Equal(t, "C --> D", got[2].text)
	assert.Equal(t, "", got[3].text)
	assert.Equal(t, `A->>B: say "hi %% x`, got[4].text)
}

// The import JSON keeps <, > and & as written.
func TestParse_TheSpecKeepsAngleBracketsAndAmpersands(t *testing.T) {
	res, err := Parse([]byte("classDiagram\n  class Repo {\n    +List~T~ items\n  }\n"))
	require.NoError(t, err)
	assert.Contains(t, string(res.JSON), "List<T> items")
	res, err = Parse([]byte("flowchart LR\n  a[a & b] --> c\n"))
	require.NoError(t, err)
	assert.Contains(t, string(res.JSON), `"a & b"`)
	assert.NotContains(t, string(res.JSON), `\u00`)
}

// strp returns a pointer to s, for an optional id field.
func strp(s string) *string { return &s }

// example reads a Mermaid source of testdata/.
func example(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(src)
}

// An %%{init: …}%% directive configures Mermaid itself (theme, fonts,
// layout), which has no diago meaning: it is dropped as a comment is, with
// a report on its line, in every dialect.
func TestMermaid_InitDirectiveIsReported(t *testing.T) {
	res, err := Parse([]byte(example(t, "init-directive.mmd")))
	require.NoError(t, err)
	assert.Equal(t, []Report{{1, "init directive ignored"}}, res.Reports)
	assert.NotContains(t, string(res.JSON), "dark", "the directive's theme is not carried")

	// after the header, as "initialize", in any case, in a sequence diagram
	res, err = Parse([]byte("sequenceDiagram\n  %%{ Initialize: {\"wrap\": true} }%%\n  A->>B: hi\n"))
	require.NoError(t, err)
	assert.Equal(t, []Report{{2, "init directive ignored"}}, res.Reports)

	// in a class diagram, after a frontmatter block, merged in line order
	// with the dialect's own reports
	res, err = Parse([]byte("---\ntitle: T\n---\n%%{init: {}}%%\nclassDiagram\n  class A {\n    +f~T()\n  }\n"))
	require.NoError(t, err)
	assert.Equal(t, []Report{{4, "init directive ignored"}, {7, `unbalanced "~" generic in "f~T()" left as written`}}, res.Reports)

	// the control: a comment that only mentions init reports nothing
	res, err = Parse([]byte("flowchart TD\n  %% {init: x} is a comment\n  a --> b\n"))
	require.NoError(t, err)
	assert.Empty(t, res.Reports)
}

// A directive written over several lines, from a line opening "%%{" to
// the first line holding "}%%", is dropped whole, as the one-line form
// is, and an init directive is reported on its first line; the lines
// after it keep their numbers. One never closed fails on its first line.
func TestMermaid_MultiLineDirective(t *testing.T) {
	src := "%%{\n  init: {\n    \"theme\": \"dark\"\n  }\n}%%\nflowchart TD\n  a --> b\n"
	assert.Equal(t, KindFlowchart, Sniff([]byte(src)))
	spec, reports := parseFlow(t, src)
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
	assert.Empty(t, spec.Theme, "the directive's theme is not carried")
	assert.Equal(t, []Report{{1, "init directive ignored"}}, reports)

	// opening on the keyword, after the header, as "initialize", in a
	// sequence diagram; a line after it fails on its own number
	res, err := Parse([]byte("sequenceDiagram\n  %%{ Initialize: {\n    \"wrap\": true } }%%\n  A->>B: hi\n"))
	require.NoError(t, err)
	assert.Equal(t, []Report{{2, "init directive ignored"}}, res.Reports)
	pe := errOf(t, "classDiagram\n%%{init: {\n  \"theme\": \"dark\"\n}}%%\n  A <|-- B\n  ???\n")
	assert.Equal(t, 6, pe.Line)

	// another directive is dropped with no report, as on one line
	spec, reports = parseFlow(t, "flowchart TD\n  %%{\n    wrap\n  }%%\n  a --> b\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
	assert.Empty(t, reports)

	// never closed: an error on its first line, before or after the header
	for _, c := range []struct {
		src  string
		line int
	}{
		{"%%{\n  init: {}\nflowchart TD\n  a --> b\n", 1},
		{"flowchart TD\n  a --> b\n  %%{init: {\"theme\": \"dark\"}\n  b --> c\n", 3},
	} {
		pe := errOf(t, c.src)
		assert.Equal(t, &ParseError{Line: c.line, Message: `unclosed "%%{" directive (missing closing "}%%")`}, pe, c.src)
	}
}

// A source with a header and no statement is an importer error on the
// header's line, in every dialect: diago has no empty diagram, and the
// importer never invents an element.
func TestMermaid_HeaderOnlyIsAnError(t *testing.T) {
	pe := errOf(t, example(t, "header-only.mmd"))
	assert.Equal(t, 1, pe.Line)
	assert.Equal(t, "no statements after the header", pe.Message)
	for _, c := range []struct {
		src  string
		line int
	}{
		{"flowchart LR\n\n  %% a comment\n", 1},
		{"%% c\ngraph TD;\n", 2},
		{"graph TD\n  %%{init: {\"theme\": \"dark\"}}%%\n", 1},
		{"---\ntitle: T\n---\nsequenceDiagram\n", 4},
		{"%%{\n  init: {}\n}%%\nflowchart LR\n", 4},
		{"classDiagram", 1},
	} {
		pe := errOf(t, c.src)
		assert.Equal(t, c.line, pe.Line, c.src)
		assert.Equal(t, "no statements after the header", pe.Message, c.src)
	}
	// a header the dialect rejects keeps its own error
	pe = errOf(t, "graph XX\n")
	assert.Equal(t, `direction "XX" is not supported (supported: TD, TB, LR, BT, RL)`, pe.Message)
	// the control: one statement is enough
	spec, _ := parseFlow(t, "graph TD\n  a\n")
	assert.Equal(t, []schema.NodeSpec{node("a", "a", "")}, spec.Nodes)
}

// Ids take Unicode letters, digits and marks and "_", as diago ids do, in every
// dialect: a flowchart node, a sequence participant and a class name. A
// keyword the importer rejects ends where an id character cannot continue
// it, so a participant whose id starts with one is a participant.
func TestUnicodeIds_AllDialects(t *testing.T) {
	flow, reports := parseFlow(t, example(t, "unicode-id.mmd"))
	assert.Equal(t, []schema.EdgeSpec{edge("é", "b")}, flow.Edges)
	assert.Empty(t, reports)

	seq, reports := parseSeq(t, "participant 数据 as Data\nactor Ωmega_٣\n数据->>+Ωmega_٣: hi\nΩmega_٣-->>-ü.ber-1: ok\n"+
		"Note right of ü.ber-1: seen\nactivate 数据\nboxé->>数据: x\nü.ber-1->数据: open")
	omega := actor("Ωmega_٣", "Ωmega_٣")
	omega.Kind = "actor"
	assert.Equal(t, []schema.ActorSpec{actor("数据", "Data"), omega, actor("ü.ber-1", "ü.ber-1"), actor("boxé", "boxé")}, seq.Actors)
	assert.Equal(t, []schema.InteractionSpec{
		activated(msg("数据", "Ωmega_٣", "hi", "")), deactivated(msg("Ωmega_٣", "ü.ber-1", "ok", "dashed")),
		note("seen", "right", "ü.ber-1"), msg("boxé", "数据", "x", ""), msg("ü.ber-1", "数据", "open", ""),
	}, seq.Interactions)
	assert.Equal(t, []Report{
		{7, `"activate 数据" dropped: the step before it is not a message to "数据"`},
		{9, "open arrow drawn with a head"},
	}, reports)
	// the control: an ASCII keyword prefix still names the keyword
	assert.Equal(t, `"box" is not supported by diago's sequence subset`, errOf(t, "sequenceDiagram\nbox-a->>B: x").Message)

	cls, reports := parseCls(t, "classDiagram\n  class Заказ~T~ {\n    +id: string\n  }\n  Заказ <|-- 特別注文\n  Заказ \"1\" .. \"*\" ü_2 : has\n"+
		"  ü_2 : +total() Money\n  <<entity>> 特別注文\n  class Ωmega_٣\n")
	assert.Empty(t, reports)
	ids := make([]string, 0, len(cls.Classes))
	for _, c := range cls.Classes {
		ids = append(ids, c.ID)
	}
	assert.Equal(t, []string{"Заказ", "特別注文", "ü_2", "Ωmega_٣"}, ids)
	assert.Equal(t, []string{"T"}, cls.Classes[0].TypeParams)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "id: string"}}, cls.Classes[0].Attributes)
	assert.Equal(t, "entity", cls.Classes[1].Stereotype)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "total() Money"}}, cls.Classes[2].Methods)
	no := false
	assert.Equal(t, []schema.RelationSpec{
		rel("特別注文", "Заказ", "inheritance"),
		{From: "Заказ", To: "ü_2", Kind: "dependency", FromCard: "1", ToCard: "*", Label: "has", Directed: &no},
	}, cls.Relations)
}

// Ids that need a combining mark import whole in every dialect, as diago
// ids hold them: a Devanagari or Thai word, whose vowel signs and viramas
// are marks, and a decomposed é ("e" and U+0301). A quoted subgraph title
// keeps its marks in the id derived from it. The control: the same
// sources in precomposed Latin import alike.
func TestUnicodeIds_CombiningMarks(t *testing.T) {
	const hindi, thai, nfd = "नमस्ते", "สวัสดี", "résu"
	flow, reports := parseFlow(t, "flowchart LR\n  "+hindi+" --> "+thai+"\n  "+nfd+" --> "+hindi+"-दो\n"+
		"  subgraph \"हिन्दी समूह\"\n    "+hindi+"\n  end\n")
	assert.Equal(t, []schema.NodeSpec{node(hindi, hindi, ""), node(thai, thai, ""), node(nfd, nfd, ""), node(hindi+"-दो", hindi+"-दो", "")}, flow.Nodes)
	assert.Equal(t, []schema.EdgeSpec{edge(hindi, thai), edge(nfd, hindi+"-दो")}, flow.Edges)
	assert.Equal(t, []schema.GroupSpec{{ID: "हिन्दी-समूह", Label: "हिन्दी समूह", Contains: []string{hindi}}}, flow.Groups)
	assert.Empty(t, reports)

	seq, reports := parseSeq(t, "participant "+hindi+" as Hello\n"+hindi+"->>"+thai+": hi\n"+nfd+"-->>"+hindi+": ok\n")
	assert.Equal(t, []schema.ActorSpec{actor(hindi, "Hello"), actor(thai, thai), actor(nfd, nfd)}, seq.Actors)
	assert.Equal(t, []schema.InteractionSpec{msg(hindi, thai, "hi", ""), msg(nfd, hindi, "ok", "dashed")}, seq.Interactions)
	assert.Empty(t, reports)

	cls, reports := parseCls(t, "classDiagram\n  class हिन्दी {\n    +id: int\n  }\n  हिन्दी <|-- "+thai+"\n  "+nfd+" --> हिन्दी\n")
	ids := make([]string, 0, len(cls.Classes))
	for _, c := range cls.Classes {
		ids = append(ids, c.ID)
	}
	assert.Equal(t, []string{"हिन्दी", thai, nfd}, ids)
	assert.Equal(t, []schema.RelationSpec{rel(thai, "हिन्दी", "inheritance"), {From: nfd, To: "हिन्दी", Kind: "association", Directed: boolp(true)}}, cls.Relations)
	assert.Empty(t, reports)

	// the control: precomposed é needs no mark
	flow, reports = parseFlow(t, "flowchart LR\n  résu --> b\n")
	assert.Equal(t, []schema.EdgeSpec{edge("résu", "b")}, flow.Edges)
	assert.Empty(t, reports)
}
