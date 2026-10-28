package mermaid

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseFlow(t *testing.T, src string) (schema.FlowSpec, []Report) {
	t.Helper()
	res, err := Parse([]byte(src))
	require.NoError(t, err)
	require.Equal(t, KindFlowchart, res.Kind)
	requireValid(t, res.Kind, res.JSON)
	var spec schema.FlowSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	return spec, res.Reports
}

func errOf(t *testing.T, src string) *ParseError {
	t.Helper()
	_, err := Parse([]byte(src))
	var pe *ParseError
	require.True(t, errors.As(err, &pe), "want ParseError, got %v", err)
	return pe
}

func node(id, label, shape string) schema.NodeSpec {
	return schema.NodeSpec{ID: id, Label: label, Shape: shape}
}
func edge(from, to string) schema.EdgeSpec { return schema.EdgeSpec{From: from, To: to} }

func TestFlowchart_Basics(t *testing.T) {
	// parses a minimal graph with direction
	spec, reports := parseFlow(t, "graph TD\n  a --> b\n")
	assert.Equal(t, "flow", spec.Type)
	assert.Equal(t, "DOWN", spec.Direction)
	assert.Equal(t, []schema.NodeSpec{node("a", "a", ""), node("b", "b", "")}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
	assert.Empty(t, reports)
	assert.Empty(t, spec.Groups)

	// accepts flowchart header and LR direction; plus the BT/RL extension
	spec, _ = parseFlow(t, "flowchart LR\n  x --> y\n")
	assert.Equal(t, "RIGHT", spec.Direction)
	spec, _ = parseFlow(t, "flowchart BT\n  x --> y\n")
	assert.Equal(t, "UP", spec.Direction)
	spec, _ = parseFlow(t, "graph RL\n  x --> y\n")
	assert.Equal(t, "LEFT", spec.Direction)

	// parses node shapes and labels
	spec, _ = parseFlow(t, "graph TD\n  a[Plain box]\n  b(Rounded box)\n  c{Decision?}\n  d((Circle))\n  a --> b\n")
	assert.Equal(t, []schema.NodeSpec{node("a", "Plain box", ""), node("b", "Rounded box", "rounded"),
		node("c", "Decision?", "diamond"), node("d", "Circle", "circle")}, spec.Nodes)

	// parses inline node defs inside edge lines
	spec, _ = parseFlow(t, "graph TD\n  start[Begin] --> stop[End]\n")
	assert.Equal(t, []schema.NodeSpec{node("start", "Begin", ""), node("stop", "End", "")}, spec.Nodes)

	// strips quotes from labels
	spec, _ = parseFlow(t, "graph TD\n  a[\"Quoted [label]\"] --> b\n")
	assert.Equal(t, "Quoted [label]", spec.Nodes[0].Label)

	// ids with inner dashes and no spaces around the arrow
	spec, _ = parseFlow(t, "graph TD\na-->b\nmy-node-->x.y\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b"), edge("my-node", "x.y")}, spec.Edges)

	// a trailing ";" terminator on the header or a statement is ignored
	spec, reports = parseFlow(t, "graph TD;\n  a-->b;\n  b --> c;\n")
	assert.Equal(t, "DOWN", spec.Direction)
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b"), edge("b", "c")}, spec.Edges)
	assert.Empty(t, reports)
}

func TestFlowchart_Edges(t *testing.T) {
	// edge labels via pipes and via inline dashes
	spec, _ := parseFlow(t, "graph TD\n  gate -->|yes| go\n  gate -- no --> stop")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "gate", To: "go", Label: "yes"},
		{From: "gate", To: "stop", Label: "no"},
	}, spec.Edges)

	// inline dash labels may contain hyphens themselves; the label ends at
	// the first " -->", not at the first "-"
	spec, _ = parseFlow(t, "graph TD\n  gate -- non-2xx --> err\n  a -- re-try --> b")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "gate", To: "err", Label: "non-2xx"},
		{From: "a", To: "b", Label: "re-try"},
	}, spec.Edges)

	// undirected, dotted and thick arrows; plus the extensions
	spec, _ = parseFlow(t, "graph TD\n  a --- b\n  b -.-> c\n  c ==> d\n  d <--> e\n  e -.- f\n  f === g")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Direction: "none"},
		{From: "b", To: "c", Style: "dotted"},
		{From: "c", To: "d", Style: "thick"},
		{From: "d", To: "e", Direction: "both"},
		{From: "e", To: "f", Style: "dotted", Direction: "none"},
		{From: "f", To: "g", Style: "thick", Direction: "none"},
	}, spec.Edges)

	// chained edges create one edge per hop
	spec, _ = parseFlow(t, "graph TD\n  a --> b --> c --> d\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b"), edge("b", "c"), edge("c", "d")}, spec.Edges)

	// ampersand fans out to multiple endpoints
	spec, _ = parseFlow(t, "graph TD\n  a & b --> c & d\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "c"), edge("a", "d"), edge("b", "c"), edge("b", "d")}, spec.Edges)

	// a quoted pipe label is unquoted, like a node label
	spec, _ = parseFlow(t, "graph TD\n  a -->|\"yes, go\"| b")
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Label: "yes, go"}}, spec.Edges)

	// maps ==> to a thick directed edge, label preserved
	spec, _ = parseFlow(t, "graph TD\n  a ==>|hot path| b")
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Style: "thick", Label: "hot path"}}, spec.Edges)

	// plain --> and --- edges carry no style key
	res, err := Parse([]byte("graph TD\n  a --> b\n  a --- c"))
	require.NoError(t, err)
	assert.NotContains(t, string(res.JSON), `"style"`)
	assert.NotContains(t, string(res.JSON), `"shape"`)
}

func TestFlowchart_EdgeIDs(t *testing.T) {

	// an id before the arrow, in each arrow form, becomes the edge's id
	spec, reports := parseFlow(t, "flowchart LR\n  a e1@--> b\n  b e-2@-->|yes| c\n  c e3@-- no --> d\n  d e4@==> e\n  e e5@-.- f\n  f e6@<--> g\n  g --> a")
	assert.Equal(t, []schema.EdgeSpec{
		{ID: strp("e1"), From: "a", To: "b"},
		{ID: strp("e-2"), From: "b", To: "c", Label: "yes"},
		{ID: strp("e3"), From: "c", To: "d", Label: "no"},
		{ID: strp("e4"), From: "d", To: "e", Style: "thick"},
		{ID: strp("e5"), From: "e", To: "f", Style: "dotted", Direction: "none"},
		{ID: strp("e6"), From: "f", To: "g", Direction: "both"},
		edge("g", "a"),
	}, spec.Edges)
	assert.Empty(t, reports)

	// each hop of a chain takes its own id; without spaces around the arrow too
	spec, _ = parseFlow(t, "graph TD\n  a e1@--> b --> c e3@-->d\n")
	assert.Equal(t, []schema.EdgeSpec{{ID: strp("e1"), From: "a", To: "b"}, edge("b", "c"), {ID: strp("e3"), From: "c", To: "d"}}, spec.Edges)

	// on a fan-out, the id goes to the edge from the last source to the
	// first target, as Mermaid gives it; the others have none
	spec, _ = parseFlow(t, "graph TD\n  a & b e1@--> c & d\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "c"), edge("a", "d"), {ID: strp("e1"), From: "b", To: "c"}, edge("b", "d")}, spec.Edges)

	// a repeated id stays with its first edge; the later one has none, as
	// in Mermaid, and the importer says so
	spec, reports = parseFlow(t, "graph TD\n  a e1@--> b\n  b e1@--> c\n")
	assert.Equal(t, []schema.EdgeSpec{{ID: strp("e1"), From: "a", To: "b"}, edge("b", "c")}, spec.Edges)
	assert.Equal(t, []Report{{Line: 3, Message: `edge id "e1" already used on line 2, b->c imported without one`}}, reports)

	// an edge's properties (animation, curve) have no diago meaning: dropped
	// with a report, the edge kept
	spec, reports = parseFlow(t, "graph TD\n  a e1@--> b\n  e1@{ animate: true }\n  e1@{ curve: linear };\n")
	assert.Equal(t, []schema.EdgeSpec{{ID: strp("e1"), From: "a", To: "b"}}, spec.Edges)
	assert.Equal(t, []Report{
		{Line: 3, Message: `properties of edge "e1" ignored, diago draws no edge animation or curve`},
		{Line: 4, Message: `properties of edge "e1" ignored, diago draws no edge animation or curve`},
	}, reports)
	// "@{" after an id no edge has stays unsupported
	assert.Equal(t, `expected an arrow near "@{ animate: true }"`, errOf(t, "graph TD\n  a e1@--> b\n  e2@{ animate: true }\n").Message)
}

func TestFlowchart_Subgraphs(t *testing.T) {
	// subgraph nodes become children of a group
	spec, _ := parseFlow(t, strings.Join([]string{"graph TD", "  gw --> api", "  subgraph backend[Backend]", "    api --> db", "  end"}, "\n"))
	assert.Equal(t, []schema.GroupSpec{{ID: "backend", Label: "Backend", Contains: []string{"api", "db"}}}, spec.Groups)
	assert.Equal(t, []schema.NodeSpec{node("gw", "gw", ""), node("api", "api", ""), node("db", "db", "")}, spec.Nodes)

	// a subgraph without a bracket title is labelled by its id; nesting
	spec, _ = parseFlow(t, "graph TD\nsubgraph outer\n  subgraph inner\n    a --> b\n  end\n  c\nend\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "outer", Label: "outer", Contains: []string{"inner", "c"}},
		{ID: "inner", Label: "inner", Contains: []string{"a", "b"}},
	}, spec.Groups)

	// the fourth level is flattened into the depth-3 ancestor, reported
	spec, reports := parseFlow(t, "graph TD\nsubgraph l1\nsubgraph l2\nsubgraph l3\nsubgraph l4\n  a --> b\nend\n  c\nend\nend\nend\n")
	assert.Equal(t, []Report{{5, `subgraph "l4" flattened into "l3", depth limit 3`}}, reports)
	assert.Equal(t, []string{"a", "b", "c"}, spec.Groups[2].Contains)
	assert.Len(t, spec.Groups, 3)

	// comments and blank lines are ignored
	spec, _ = parseFlow(t, "graph TD\n\n  %% a comment\n  a --> b %% trailing\n")
	assert.Len(t, spec.Edges, 1)

	// an edge to a subgraph id is rejected
	pe := errOf(t, "graph TD\n  subgraph s\n    a\n  end\n  x --> s\n")
	assert.Equal(t, 5, pe.Line)
	assert.Equal(t, `edges to a subgraph are not supported ("s")`, pe.Message)
}

func TestFlowchart_LossyShapes(t *testing.T) {
	// cylinder, stadium and subroutine brackets parse with clean labels;
	// maps every shape bracket, the four lossy ones reported
	src := "graph TD\n  a[Rect]\n  b(Round)\n  c([Stadium])\n  d{Diamond}\n  e((Circle))\n  f(((Double)))\n  g[(Cylinder)]\n  h[[Subroutine]]\n  i{{Hexagon}}\n  j[/Slant/]\n  k[/Trap\\]\n  a --> b"
	spec, reports := parseFlow(t, src)
	want := []schema.NodeSpec{node("a", "Rect", ""), node("b", "Round", "rounded"), node("c", "Stadium", "rounded"),
		node("d", "Diamond", "diamond"), node("e", "Circle", "circle"), node("f", "Double", "circle"),
		node("g", "Cylinder", "cylinder"), node("h", "Subroutine", ""), node("i", "Hexagon", "hexagon"),
		node("j", "Slant", "parallelogram"), node("k", "Trap", "parallelogram")}
	assert.Equal(t, want, spec.Nodes)
	assert.Equal(t, []Report{
		{4, `stadium "c" rendered as rounded`},
		{7, `doublecircle "f" rendered as circle`},
		{9, `subroutine "h" rendered as rect`},
		{12, `trapezoid "k" rendered as parallelogram`},
	}, reports)
}

func TestFlowchart_Frontmatter(t *testing.T) {
	spec, _ := parseFlow(t, "---\ntitle: Deploy pipeline\n---\ngraph TD\n  a --> b\n")
	assert.Equal(t, "Deploy pipeline", spec.Title)
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
	spec, _ = parseFlow(t, "---\ntitle: \"Order: states\"\n---\ngraph TD\n  a --> b\n")
	assert.Equal(t, "Order: states", spec.Title)
	spec, _ = parseFlow(t, "graph TD\n  a --> b\n")
	assert.Equal(t, "", spec.Title)
	// undirected --- edges still parse when frontmatter is present
	spec, _ = parseFlow(t, "---\ntitle: T\n---\ngraph TD\n  a --- b\n")
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Direction: "none"}}, spec.Edges)
}

func TestFlowchart_Errors(t *testing.T) {
	// missing header (sniffed as not Mermaid at all)
	assert.Equal(t, "not a Mermaid source", errOf(t, "a --> b").Message)
	// unsupported direction reports the line (BT is accepted)
	pe := errOf(t, "graph XX\n a --> b")
	assert.Equal(t, 1, pe.Line)
	assert.Equal(t, `direction "XX" is not supported (supported: TD, TB, LR, BT, RL)`, pe.Message)
	// unsupported directives fail with a clear message
	for _, d := range []string{"classDef foo fill:#f9f", "style a fill:#bbf", "click a callback", "linkStyle 0 stroke:red", "direction LR"} {
		pe := errOf(t, "graph TD\n  a --> b\n  "+d)
		assert.Equal(t, 3, pe.Line, d)
		assert.Contains(t, pe.Message, "is not supported by diago's flowchart subset", d)
		assert.Contains(t, pe.Message, `"`+strings.Fields(d)[0]+`"`, d)
	}
	// unparseable line reports its content and number
	pe = errOf(t, "graph TD\n  a --> b\n  ???")
	assert.Equal(t, 3, pe.Line)
	assert.Equal(t, `expected a node reference near "???"`, pe.Message)
	pe = errOf(t, "graph TD\n  a b")
	assert.Equal(t, `expected an arrow near "b"`, pe.Message)
	// unbalanced end, unclosed subgraph, duplicate header
	assert.Equal(t, `"end" without a matching "subgraph"`, errOf(t, "graph TD\n  end").Message)
	pe = errOf(t, "graph TD\n  subgraph s\n  a --> b\n")
	assert.Equal(t, `unclosed subgraph "s"`, pe.Message)
	assert.Equal(t, 4, pe.Line)
	assert.Equal(t, "duplicate graph header", errOf(t, "graph TD\ngraph LR\n").Message)
}

// An @ inside a node's label is not an edge id: only an id shaped like a
// node id, right before the arrow, is one.
func TestFlowchart_AnAtSignInALabelIsNotAnEdgeID(t *testing.T) {
	spec, reports := parseFlow(t, "flowchart LR\n  a-->d[me@x.org]\n  b e1@--> c")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "d"), {ID: strp("e1"), From: "b", To: "c"}}, spec.Edges)
	labels := map[string]string{}
	for _, n := range spec.Nodes {
		labels[n.ID] = n.Label
	}
	assert.Equal(t, "me@x.org", labels["d"])
	assert.Empty(t, reports)
}

// A %% inside a quoted label is text, not a comment.
func TestFlowchart_PercentPercentInAQuotedLabelIsText(t *testing.T) {
	spec, _ := parseFlow(t, "flowchart TD\n  A[\"50%% done\"] --> B %% a real comment")
	assert.Equal(t, "50%% done", spec.Nodes[0].Label)
	assert.Len(t, spec.Nodes, 2)
}

// reports repeats msg once per line in lines.
func reportsOn(msg string, lines ...int) []Report {
	out := make([]Report, 0, len(lines))
	for _, n := range lines {
		out = append(out, Report{Line: n, Message: msg})
	}
	return out
}

// A link longer than its normal form translates as that form does, in
// each line style, headless or headed, "<-->" too. Mermaid's extra length
// asks for a longer rank span, which diago has no form for: each long link
// reports it once.
func TestFlowchart_LongLinks(t *testing.T) {
	spec, reports := parseFlow(t, example(t, "long-link.mmd"))
	assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
	assert.Equal(t, reportsOn("link length not kept", 2), reports)

	spec, reports = parseFlow(t, "graph TD\n  a ---> b\n  b ---- c\n  c -..-> d\n  d -...- e\n  e ===> f\n  f ==== g\n  g <---> h\n  h ----->|far| i\n  i e1@---> j\n  j---->k\n")
	assert.Equal(t, []schema.EdgeSpec{
		edge("a", "b"),
		{From: "b", To: "c", Direction: "none"},
		{From: "c", To: "d", Style: "dotted"},
		{From: "d", To: "e", Style: "dotted", Direction: "none"},
		{From: "e", To: "f", Style: "thick"},
		{From: "f", To: "g", Style: "thick", Direction: "none"},
		{From: "g", To: "h", Direction: "both"},
		{From: "h", To: "i", Label: "far"},
		{ID: strp("e1"), From: "i", To: "j"},
		edge("j", "k"),
	}, spec.Edges)
	assert.Equal(t, reportsOn("link length not kept", 2, 3, 4, 5, 6, 7, 8, 9, 10, 11), reports)

	// one report per link: a chain of two long links reports twice, a
	// fan-out over one long link once
	spec, reports = parseFlow(t, "graph TD\n  a & b ---> c ---> d\n")
	assert.Equal(t, []schema.EdgeSpec{edge("a", "c"), edge("b", "c"), edge("c", "d")}, spec.Edges)
	assert.Equal(t, reportsOn("link length not kept", 2, 2), reports)

	// the control: the normal lengths report nothing
	_, reports = parseFlow(t, "graph TD\n  a --> b\n  b --- c\n  c -.-> d\n  d -.- e\n  e ==> f\n  f === g\n  g <--> h\n")
	assert.Empty(t, reports)
}

// Text inside a link labels the edge in each line style, headless or
// headed: "-- t -->", "-- t ---", "-. t .->", "-. t .-", "== t ==>" and
// "== t ===". The translation is exact: no report.
func TestFlowchart_TextInLinks(t *testing.T) {
	for _, c := range []struct{ file, style string }{
		{"dotted-text-link.mmd", "dotted"},
		{"thick-text-link.mmd", "thick"},
	} {
		spec, reports := parseFlow(t, example(t, c.file))
		assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Label: "text", Style: c.style}}, spec.Edges, c.file)
		assert.Empty(t, reports, c.file)
	}

	spec, reports := parseFlow(t, "graph TD\n  a -- go --> b\n  b -- link --- c\n  c -. maybe .-> d\n  d -. maybe not .- e\n  e == hot ==> f\n  f == hot path === g\n  g -. v1.2 -.-> h\n  h e1@== id ==> i\n  i --tight--> j\n  j == a=b ==> k\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Label: "go"},
		{From: "b", To: "c", Label: "link", Direction: "none"},
		{From: "c", To: "d", Label: "maybe", Style: "dotted"},
		{From: "d", To: "e", Label: "maybe not", Style: "dotted", Direction: "none"},
		{From: "e", To: "f", Label: "hot", Style: "thick"},
		{From: "f", To: "g", Label: "hot path", Style: "thick", Direction: "none"},
		{From: "g", To: "h", Label: "v1.2", Style: "dotted"},
		{ID: strp("e1"), From: "h", To: "i", Label: "id", Style: "thick"},
		{From: "i", To: "j", Label: "tight"},
		{From: "j", To: "k", Label: "a=b", Style: "thick"},
	}, spec.Edges)
	assert.Empty(t, reports)

	// quoted text is unquoted, a closing link inside the quotes is text;
	// only a whole quoted text loses its quotes
	spec, reports = parseFlow(t, "graph TD\n  a -- \"yes, go\" --> b\n  b -. \"maybe\" .-> c\n  c == \"hot\" ==> d\n  d -- \"x --> y\" --> e\n  e -- \"q\" r --> f\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Label: "yes, go"},
		{From: "b", To: "c", Label: "maybe", Style: "dotted"},
		{From: "c", To: "d", Label: "hot", Style: "thick"},
		{From: "d", To: "e", Label: "x --> y"},
		{From: "e", To: "f", Label: `"q" r`},
	}, spec.Edges)
	assert.Empty(t, reports)

	// a text link in a chain, then a plain one
	spec, _ = parseFlow(t, "graph LR\n  a -. retry .-> b --> c\n")
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Label: "retry", Style: "dotted"}, edge("b", "c")}, spec.Edges)

	// the text ends at the first link that closes it, as Mermaid's lexer
	// ends it: a link written inside it is one, spaced or not
	spec, _ = parseFlow(t, "graph LR\n  a -- x --- y --> b\n  c -- u-->v --> d\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "y", Label: "x", Direction: "none"}, edge("y", "b"),
		{From: "c", To: "v", Label: "u"}, edge("v", "d"),
	}, spec.Edges)
}

// A long text-in-link is labelled as its normal form is and reports the
// length once.
func TestFlowchart_LongTextLink(t *testing.T) {
	spec, reports := parseFlow(t, "graph TD\n  a -- text ----> b\n  b -. text ..-> c\n  c == text ====> d\n  d -- text ---- e\n  e -. text ...- f\n  f == text ==== g\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Label: "text"},
		{From: "b", To: "c", Label: "text", Style: "dotted"},
		{From: "c", To: "d", Label: "text", Style: "thick"},
		{From: "d", To: "e", Label: "text", Direction: "none"},
		{From: "e", To: "f", Label: "text", Style: "dotted", Direction: "none"},
		{From: "f", To: "g", Label: "text", Style: "thick", Direction: "none"},
	}, spec.Edges)
	assert.Equal(t, reportsOn("link length not kept", 2, 3, 4, 5, 6, 7), reports)
}

// The inverted trapezoid [\x/] and the left-leaning parallelogram [\x\]
// have no diago shape: each is a parallelogram with a report, as the
// trapezoid [/x\] is.
func TestFlowchart_TrapezoidVariants(t *testing.T) {
	spec, reports := parseFlow(t, example(t, "inverted-trapezoid.mmd"))
	assert.Equal(t, []schema.NodeSpec{node("a", "x", "parallelogram"), node("b", "b", "")}, spec.Nodes)
	assert.Equal(t, []Report{{2, `inverted trapezoid "a" rendered as parallelogram`}}, reports)

	spec, reports = parseFlow(t, "graph TD\n  a[\\Lean left\\] --> b[\\\"Quoted [x]\"/]\n  c[/Trap\\]\n  d[/Slant/]\n")
	assert.Equal(t, []schema.NodeSpec{node("a", "Lean left", "parallelogram"), node("b", "Quoted [x]", "parallelogram"),
		node("c", "Trap", "parallelogram"), node("d", "Slant", "parallelogram")}, spec.Nodes)
	assert.Equal(t, []Report{
		{2, `left-leaning parallelogram "a" rendered as parallelogram`},
		{2, `inverted trapezoid "b" rendered as parallelogram`},
		{3, `trapezoid "c" rendered as parallelogram`},
	}, reports)
}

// A quoted subgraph title is the group's label; its id is derived from
// the title: lowercased, each run of characters an id cannot hold one
// "-", "group" when nothing is left. Messages name the subgraph by its
// title.
func TestFlowchart_QuotedSubgraphTitle(t *testing.T) {
	spec, reports := parseFlow(t, example(t, "quoted-subgraph-title.mmd"))
	assert.Equal(t, []schema.GroupSpec{{ID: "my-title", Label: "My Title", Contains: []string{"a", "b"}}}, spec.Groups)
	assert.Empty(t, reports)

	// nested, Unicode, punctuation runs, a title with no id character
	spec, _ = parseFlow(t, "graph TD\n  subgraph \"Région: Europe / Ouest\"\n    subgraph \"API v2.1\"\n      a\n    end\n    subgraph \"!!!\"\n      b\n    end\n  end\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "région-europe-ouest", Label: "Région: Europe / Ouest", Contains: []string{"api-v2.1", "group"}},
		{ID: "api-v2.1", Label: "API v2.1", Contains: []string{"a"}},
		{ID: "group", Label: "!!!", Contains: []string{"b"}},
	}, spec.Groups)

	// an empty title is labelled by the id it gets
	spec, _ = parseFlow(t, "graph TD\n  subgraph \"\"\n    a\n  end\n")
	assert.Equal(t, []schema.GroupSpec{{ID: "group", Label: "group", Contains: []string{"a"}}}, spec.Groups)

	// an unclosed one and a flattened one, by title
	pe := errOf(t, "graph TD\n  subgraph \"My Title\"\n    a\n")
	assert.Equal(t, `unclosed subgraph "My Title"`, pe.Message)
	_, reports = parseFlow(t, "graph TD\nsubgraph l1\nsubgraph l2\nsubgraph \"Level 3\"\nsubgraph \"Level 4\"\n  a\nend\nend\nend\nend\n")
	assert.Equal(t, []Report{{5, `subgraph "Level 4" flattened into "Level 3", depth limit 3`}}, reports)
}

// An unquoted title of several words, which Mermaid reads as a title
// with a generated id, translates as a quoted one does: the group's label,
// an id derived from it and unique, no report, and messages naming the
// group by it. The controls: one word stays the id, and a bracket or
// quotes make the title.
func TestFlowchart_UnquotedSubgraphTitle(t *testing.T) {
	spec, reports := parseFlow(t, "graph TD\n  my-title --> x\n  subgraph My Title\n    a\n  end\n  subgraph Région  Europe: Ouest\n    b\n  end\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "my-title-2", Label: "My Title", Contains: []string{"a"}},
		{ID: "région-europe-ouest", Label: "Région  Europe: Ouest", Contains: []string{"b"}},
	}, spec.Groups)
	assert.Empty(t, reports)
	pe := errOf(t, "graph TD\n  subgraph My Title\n    a\n")
	assert.Equal(t, `unclosed subgraph "My Title"`, pe.Message)

	spec, reports = parseFlow(t, "graph TD\n  subgraph backend\n    a\n  end\n  subgraph s [My Title]\n    b\n  end\n  subgraph \"My Title\"\n    c\n  end\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "backend", Label: "backend", Contains: []string{"a"}},
		{ID: "s", Label: "My Title", Contains: []string{"b"}},
		{ID: "my-title", Label: "My Title", Contains: []string{"c"}},
	}, spec.Groups)
	assert.Empty(t, reports)
}

// A quoted title's derived id is unique against every id the source
// names, nodes and groups alike, before or after it: "-2", "-3"… are added.
func TestFlowchart_QuotedSubgraphIdIsUnique(t *testing.T) {
	ids := func(spec schema.FlowSpec) []string {
		var out []string
		for _, g := range spec.Groups {
			out = append(out, g.ID)
		}
		return out
	}
	// a node before it, and a second title deriving the same id
	spec, _ := parseFlow(t, "graph TD\n  my-title --> x\n  subgraph \"My Title\"\n    a\n  end\n  subgraph \"my title\"\n    b\n  end\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "my-title-2", Label: "My Title", Contains: []string{"a"}},
		{ID: "my-title-3", Label: "my title", Contains: []string{"b"}},
	}, spec.Groups)
	assert.Equal(t, "my-title", spec.Nodes[0].ID)

	// a node after it
	spec, _ = parseFlow(t, "graph TD\n  subgraph \"Cache\"\n    a\n  end\n  a --> cache\n")
	assert.Equal(t, []string{"cache-2"}, ids(spec))

	// an ordinary subgraph declared after it
	spec, _ = parseFlow(t, "graph TD\n  subgraph \"Web\"\n    a\n  end\n  subgraph web\n    b\n  end\n")
	assert.Equal(t, []string{"web-2", "web"}, ids(spec))

	// a suffixed id the source already names is skipped
	spec, _ = parseFlow(t, "graph TD\n  db & db-2 --> x\n  subgraph \"DB\"\n    a\n  end\n")
	assert.Equal(t, []string{"db-3"}, ids(spec))
}

// Node and subgraph ids take Unicode letters and digits, as diago ids do
// (marks too: TestUnicodeIds_CombiningMarks).
func TestFlowchart_UnicodeIds(t *testing.T) {
	spec, reports := parseFlow(t, example(t, "unicode-id.mmd"))
	assert.Equal(t, []schema.NodeSpec{node("é", "é", ""), node("b", "b", "")}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{edge("é", "b")}, spec.Edges)
	assert.Empty(t, reports)

	spec, reports = parseFlow(t, "flowchart LR\n  数据[Data store] --> 服务-一\n  Ωmega_٣ e边@--> ü.ber\n  classé --> 数据\n  subgraph 区域[Zone]\n    数据\n  end\n")
	assert.Equal(t, []schema.NodeSpec{node("数据", "Data store", ""), node("服务-一", "服务-一", ""),
		node("Ωmega_٣", "Ωmega_٣", ""), node("ü.ber", "ü.ber", ""), node("classé", "classé", "")}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{edge("数据", "服务-一"), {ID: strp("e边"), From: "Ωmega_٣", To: "ü.ber"}, edge("classé", "数据")}, spec.Edges)
	assert.Equal(t, []schema.GroupSpec{{ID: "区域", Label: "Zone", Contains: []string{"数据"}}}, spec.Groups)
	assert.Empty(t, reports)
}

// A nested subgraph that reuses the id of an enclosing one fails on its
// own line, the inner subgraph's.
func TestFlowchart_SubgraphReusingParentIdFailsOnItsLine(t *testing.T) {
	pe := errOf(t, example(t, "subgraph-reusing-parent-id.mmd"))
	assert.Equal(t, 3, pe.Line)
	assert.Equal(t, `subgraph "g" reuses the id of an enclosing subgraph`, pe.Message)

	// a grandparent's id, with a title bracket
	pe = errOf(t, "graph TD\n  subgraph g\n    subgraph h\n      subgraph g[Again]\n        a\n      end\n    end\n  end\n")
	assert.Equal(t, 4, pe.Line)
	assert.Equal(t, `subgraph "g" reuses the id of an enclosing subgraph`, pe.Message)

	// the control: a sibling whose namesake is closed is merged into it
	spec, _ := parseFlow(t, "graph TD\n  subgraph g\n    a\n  end\n  subgraph g\n    b\n  end\n")
	assert.Equal(t, []schema.GroupSpec{{ID: "g", Label: "g", Contains: []string{"a", "b"}}}, spec.Groups)
}

// A link the importer has no translation for, between two node
// references, fails on its line naming the link; a line it cannot
// delimit a link in keeps the generic message.
func TestFlowchart_UnknownLinkIsNamed(t *testing.T) {
	for _, c := range []struct{ src, link string }{
		{"a ~~~ b", "~~~"},
		{"a --x b", "--x"},
		{"a --o b", "--o"},
		{"a o--o b", "o--o"},
		{"a <==> b", "<==>"},
		{"a => b", "=>"},
		{"a -> b", "->"},
		{"a--xb", "--x"},
		{"a e1@~~~ b", "~~~"},
		{"a ~~~|hidden| b", "~~~"},
		{"a --> b ~~~ c", "~~~"},
		{"a ~~~ b --> c", "~~~"},
		{"a & b ~~~ c & d", "~~~"},
		{"a --x b --> c", "--x"},
		{"a -- t --x b", "-- t --x"},
		{"a -- t --x b --> c", "-- t --x"},
		{"a -- t --o b --> c", "-- t --o"},
		{"a == t ==x b ==> c", "== t ==x"},
		{"a == t ==o b ==> c", "== t ==o"},
		{"a -- t ---x b", "-- t ---x"},
		{"a -. t .-x b", "-. t .-x"},
		{"a -. t .-x b -.-> c", "-. t .-x"},
		{"p-.q[L] -- see --> r", "-."},
		{"a -- t ==> b", "-- t ==>"},
		{"a <-- t --> b", "<-- t -->"},
		{"a -.-x b", "-.-x"},
		{"a ---o|t| b", "---o"},
		{"a ===x b --> c", "===x"},
		// an x or o written against a headless link ends it, as Mermaid's
		// lexer reads it, whatever follows: a circle or cross edge
		{"A---oB", "---o"},
		{"C---xD", "---x"},
		{"E-.-oF", "-.-o"},
		{"G===xH", "===x"},
		{"a ----ob", "----o"},
		{"a -..-xb", "-..-x"},
		{"a ====ob", "====o"},
		{"a .-ob", ".-o"},
		{"a---ok", "---o"},
		{"a ---obj", "---o"},
		{"b -.-xb", "-.-x"},
		{"c ---x & d", "---x"},
		{"e ---o --> f", "---o"},
		{"g ---x", "---x"},
	} {
		pe := errOf(t, "graph TD\n  x --> y\n  "+c.src+"\n")
		assert.Equal(t, 3, pe.Line, c.src)
		assert.Equal(t, `unsupported link "`+c.link+`"`, pe.Message, c.src)
	}
	// the control: after a space, or after a head, an x or o starts a
	// node, as it does in Mermaid
	spec, _ := parseFlow(t, "graph TD\n  A---B\n  a --- obj\n  b -.- xb\n  c --- x & d\n  e --- o --> f\n  g -->ok\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "A", To: "B", Direction: "none"},
		{From: "a", To: "obj", Direction: "none"},
		{From: "b", To: "xb", Style: "dotted", Direction: "none"},
		{From: "c", To: "x", Direction: "none"}, {From: "c", To: "d", Direction: "none"},
		{From: "e", To: "o", Direction: "none"}, edge("o", "f"),
		edge("g", "ok"),
	}, spec.Edges)
	for _, c := range []struct{ src, msg string }{
		{"a ~~~", `expected an arrow near "~~~"`},
		{"a ~~~ b c", `expected an arrow near "~~~ b c"`},
		{"a --x --> b", `expected an arrow near "--x --> b"`},
		{"a -. t .-x --> b", `expected an arrow near "-. t .-x --> b"`},
		{"a -- t --x", `expected an arrow near "-- t --x"`},
		{"a -- text b", `expected an arrow near "-- text b"`},
		{"a b", `expected an arrow near "b"`},
	} {
		pe := errOf(t, "graph TD\n  "+c.src+"\n")
		assert.Equal(t, 2, pe.Line, c.src)
		assert.Equal(t, c.msg, pe.Message, c.src)
	}
}

// A dotted link written against its ends, as Mermaid's own docs write it
// ("A-.->B"), splits from the ids: "-" continues an id only before a
// character other than ">", "-" and ".", Mermaid's rule, so "a-b", "a.b"
// and "a.-b" stay whole.
func TestFlowchart_UnspacedDottedLinks(t *testing.T) {
	spec, reports := parseFlow(t, "flowchart LR\n  A-.->B\n  B-..->C\n  C-. text .->D\n  D-.text.->E\n  E-.-F\n  a-b.c-->x.-y\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "A", To: "B", Style: "dotted"},
		{From: "B", To: "C", Style: "dotted"},
		{From: "C", To: "D", Label: "text", Style: "dotted"},
		{From: "D", To: "E", Label: "text", Style: "dotted"},
		{From: "E", To: "F", Style: "dotted", Direction: "none"},
		edge("a-b.c", "x.-y"),
	}, spec.Edges)
	var ids []string
	for _, n := range spec.Nodes {
		ids = append(ids, n.ID)
	}
	assert.Equal(t, []string{"A", "B", "C", "D", "E", "F", "a-b.c", "x.-y"}, ids)
	assert.Equal(t, reportsOn("link length not kept", 3), reports)
}

// A dotted link may open on its dot, as Mermaid's lexer reads it: ".->"
// and ".-" are "-.->" and "-.-", exact, and their long forms report the
// length as "-..->" does.
func TestFlowchart_LeadingDotDottedLinks(t *testing.T) {
	spec, reports := parseFlow(t, "flowchart LR\n  a .-> b\n  b .- c\n  c[C].->d\n  d e1@.-> e\n  e .->|go| f\n  f --> g .-> h\n")
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Style: "dotted"},
		{From: "b", To: "c", Style: "dotted", Direction: "none"},
		{From: "c", To: "d", Style: "dotted"},
		{ID: strp("e1"), From: "d", To: "e", Style: "dotted"},
		{From: "e", To: "f", Label: "go", Style: "dotted"},
		edge("f", "g"), {From: "g", To: "h", Style: "dotted"},
	}, spec.Edges)
	assert.Empty(t, reports)

	spec, reports = parseFlow(t, "flowchart LR\n  a ..-> b\n  b ...- c\n")
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Style: "dotted"}, {From: "b", To: "c", Style: "dotted", Direction: "none"}}, spec.Edges)
	assert.Equal(t, reportsOn("link length not kept", 2, 3), reports)
}

// A <br> tag breaks every flowchart text diago breaks into lines: a node,
// an edge and a group label, and the title. One report per source line
// that had tags, however many tags and fields it holds; a lossy bracket
// on the same line keeps its own report. A tag's "/" does not end a
// slanted bracket's text, and a quoted title's id is derived from the
// label it gets.
func TestFlowchart_BreakTags(t *testing.T) {
	spec, reports := parseFlow(t, "---\ntitle: Order<br>flow\n---\nflowchart TD\n"+
		"  a[one<br>two] -->|go<br>now| b{three<BR/>four} --> c[\\x<br>y/]\n"+
		"  subgraph s[Back<br />end]\n    b\n  end\n"+
		"  subgraph \"My<br>Title\"\n    c\n  end\n"+
		"  c --> d[plain]\n"+
		"  d --> e[/in<br/>put/] --> f[\\out<br />put\\]\n")
	assert.Equal(t, "Order\nflow", spec.Title)
	assert.Equal(t, []schema.NodeSpec{
		node("a", "one\ntwo", ""), node("b", "three\nfour", "diamond"),
		node("c", "x\ny", "parallelogram"), node("d", "plain", ""),
		node("e", "in\nput", "parallelogram"), node("f", "out\nput", "parallelogram"),
	}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Label: "go\nnow"}, edge("b", "c"), edge("c", "d"), edge("d", "e"), edge("e", "f")}, spec.Edges)
	assert.Equal(t, []schema.GroupSpec{
		{ID: "s", Label: "Back\nend", Contains: []string{"b"}},
		{ID: "my-title", Label: "My\nTitle", Contains: []string{"c"}},
	}, spec.Groups)
	assert.Equal(t, []Report{
		{2, "<br> tags drawn as line breaks"},
		{5, "<br> tags drawn as line breaks"},
		{5, `inverted trapezoid "c" rendered as parallelogram`},
		{6, "<br> tags drawn as line breaks"},
		{9, "<br> tags drawn as line breaks"},
		{13, "<br> tags drawn as line breaks"},
		{13, `left-leaning parallelogram "f" rendered as parallelogram`},
	}, reports)

	// the control: the same source with no tag reports nothing
	_, reports = parseFlow(t, "---\ntitle: Order flow\n---\nflowchart TD\n  a[one two] -->|go now| b{three four}\n  subgraph s[Back end]\n    b\n  end\n")
	assert.Empty(t, reports)
}

// A <br> tag is reported only where its text reaches the spec: not in
// the label of a node that already has one, nor of a mention that names
// a group, nor in the title of a subgraph flattened past the depth limit
// or of one a later declaration of the same id relabels; there the
// report is on the line whose label is kept. A message names a titled
// group by its title as written.
func TestFlowchart_BreakTagsReportedWhereKept(t *testing.T) {
	spec, reports := parseFlow(t, "graph TD\n  a[x] --> b\n  a[y<br>z] --> c\n  subgraph s\n    d\n  end\n  s[p<br>q]\n")
	assert.Equal(t, []schema.NodeSpec{node("a", "x", ""), node("b", "b", ""), node("c", "c", ""), node("d", "d", "")}, spec.Nodes)
	assert.Empty(t, reports)

	_, reports = parseFlow(t, "graph TD\nsubgraph l1\nsubgraph l2\nsubgraph \"Level<br>3\"\nsubgraph l4 [A<br>B]\n  a\nend\nsubgraph \"Level<br>4\"\n  b\nend\nend\nend\nend\n")
	assert.Equal(t, []Report{
		{4, "<br> tags drawn as line breaks"},
		{5, `subgraph "l4" flattened into "Level<br>3", depth limit 3`},
		{8, `subgraph "Level<br>4" flattened into "Level<br>3", depth limit 3`},
	}, reports)

	spec, reports = parseFlow(t, "graph TD\n  subgraph g[A<br>B]\n    a\n  end\n  subgraph g[C]\n    b\n  end\n  subgraph h[D]\n    c\n  end\n  subgraph h[E<br>F]\n    d\n  end\n")
	assert.Equal(t, []schema.GroupSpec{
		{ID: "g", Label: "C", Contains: []string{"a", "b"}},
		{ID: "h", Label: "E\nF", Contains: []string{"c", "d"}},
	}, spec.Groups)
	assert.Equal(t, []Report{{11, "<br> tags drawn as line breaks"}}, reports)

	// the control: a node's first label and a kept title report their tags
	_, reports = parseFlow(t, "graph TD\n  a[y<br>z] --> c\n  a[x] --> b\n  subgraph g[A<br>B]\n    a\n  end\n")
	assert.Equal(t, reportsOn("<br> tags drawn as line breaks", 2, 4), reports)
}
