package mermaid

import (
	"testing"

	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestImport_LegalFormsImportOrFailByName holds the importer's promise
// for each legal Mermaid form its subset once lacked: the form translates
// exactly, translates to its nearest diago form with a report naming what
// is lost, or fails on its line with a message naming it. Each subtest
// imports the form's example of testdata/ beside a control, the
// neighbouring supported form, which imports with no report.
func TestImport_LegalFormsImportOrFailByName(t *testing.T) {
	// control imports src, checks that it reports nothing and that its
	// JSON holds every want.
	control := func(t *testing.T, src string, want ...string) {
		t.Helper()
		res, err := Parse([]byte(src))
		require.NoError(t, err, src)
		assert.Empty(t, res.Reports, src)
		for _, w := range want {
			assert.Contains(t, string(res.JSON), w, src)
		}
	}

	t.Run("init-directive", func(t *testing.T) {
		control(t, "flowchart TD\n    a --> b\n", `"to": "b"`)
		spec, reports := parseFlow(t, example(t, "init-directive.mmd"))
		assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
		assert.Empty(t, spec.Theme, "the directive's theme is not carried")
		assert.Equal(t, []Report{{1, "init directive ignored"}}, reports)
	})
	t.Run("long-link", func(t *testing.T) {
		control(t, "flowchart TD\n    a --> b\n", `"to": "b"`)
		spec, reports := parseFlow(t, example(t, "long-link.mmd"))
		assert.Equal(t, []schema.EdgeSpec{edge("a", "b")}, spec.Edges)
		assert.Equal(t, []Report{{2, "link length not kept"}}, reports)
	})
	for _, c := range []struct{ name, control, style string }{
		{"dotted-text-link", "flowchart TD\n    a -.->|text| b\n", "dotted"},
		{"thick-text-link", "flowchart TD\n    a ==>|text| b\n", "thick"},
	} {
		t.Run(c.name, func(t *testing.T) {
			control(t, c.control, `"to": "b"`, `"text"`)
			spec, reports := parseFlow(t, example(t, c.name+".mmd"))
			assert.Equal(t, []schema.EdgeSpec{{From: "a", To: "b", Label: "text", Style: c.style}}, spec.Edges)
			assert.Empty(t, reports)
		})
	}
	t.Run("inverted-trapezoid", func(t *testing.T) {
		control(t, "flowchart TD\n    a[/x/] --> b\n", `"label": "x"`)
		spec, reports := parseFlow(t, example(t, "inverted-trapezoid.mmd"))
		assert.Equal(t, []schema.NodeSpec{node("a", "x", "parallelogram"), node("b", "b", "")}, spec.Nodes)
		assert.Equal(t, []Report{{2, `inverted trapezoid "a" rendered as parallelogram`}}, reports)
	})
	t.Run("quoted-subgraph-title", func(t *testing.T) {
		control(t, "flowchart TD\n    subgraph s [My Title]\n        a --> b\n    end\n", `"label": "My Title"`)
		spec, reports := parseFlow(t, example(t, "quoted-subgraph-title.mmd"))
		assert.Equal(t, []schema.GroupSpec{{ID: "my-title", Label: "My Title", Contains: []string{"a", "b"}}}, spec.Groups)
		assert.Empty(t, reports)
	})
	t.Run("unicode-id", func(t *testing.T) {
		control(t, "flowchart TD\n    e --> b\n", `"to": "b"`)
		spec, reports := parseFlow(t, example(t, "unicode-id.mmd"))
		assert.Equal(t, []schema.NodeSpec{node("é", "é", ""), node("b", "b", "")}, spec.Nodes)
		assert.Equal(t, []schema.EdgeSpec{edge("é", "b")}, spec.Edges)
		assert.Empty(t, reports)
	})
	t.Run("header-only", func(t *testing.T) {
		control(t, "graph TD\n    a\n", `"id": "a"`)
		pe := errOf(t, example(t, "header-only.mmd"))
		assert.Equal(t, &ParseError{Line: 1, Message: "no statements after the header"}, pe)
	})
	for _, c := range []struct{ name, control, style string }{
		{"open-arrow", "sequenceDiagram\n    A->>B: hi\n", ""},
		{"dotted-open-arrow", "sequenceDiagram\n    A-->>B: hi\n", "dashed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			control(t, c.control)
			spec, reports := parseSeqSource(t, example(t, c.name+".mmd"))
			assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "hi", c.style)}, spec.Interactions)
			assert.Equal(t, []Report{{2, "open arrow drawn with a head"}}, reports)
		})
	}
	t.Run("dashed-link", func(t *testing.T) {
		control(t, "classDiagram\n    A ..> B\n")
		spec, reports := parseCls(t, example(t, "dashed-link.mmd"))
		no := false
		assert.Equal(t, []schema.RelationSpec{{From: "A", To: "B", Kind: "dependency", Directed: &no}}, spec.Relations)
		assert.Empty(t, reports, "a plain dashed line is exact")
	})
	t.Run("subgraph-reusing-parent-id", func(t *testing.T) {
		control(t, "flowchart TD\n    subgraph g\n        subgraph h\n            a\n        end\n    end\n", `"id": "h"`)
		pe := errOf(t, example(t, "subgraph-reusing-parent-id.mmd"))
		assert.Equal(t, &ParseError{Line: 3, Message: `subgraph "g" reuses the id of an enclosing subgraph`}, pe)
	})
	t.Run("dotted-async", func(t *testing.T) {
		control(t, "sequenceDiagram\n    A-)B: event\n", `"style": "async"`)
		spec, reports := parseSeqSource(t, example(t, "dotted-async.mmd"))
		assert.Equal(t, []schema.InteractionSpec{msg("A", "B", "event", "async")}, spec.Interactions)
		assert.Equal(t, []Report{{2, `dotted line of "--)" drawn solid`}}, reports)
	})
}

// A <br>, <br/> or <br /> tag in a label diago breaks into lines imports
// as a line break, "\n", and each source line that had tags is reported
// once. The control: the labels with no tag import as written, with no
// report.
func TestImport_BreakTagsBecomeLineBreaks(t *testing.T) {
	spec, reports := parseFlow(t, "flowchart TD\n    A[one two] -->|go now| B[three four]\n")
	assert.Equal(t, []schema.NodeSpec{node("A", "one two", ""), node("B", "three four", "")}, spec.Nodes)
	assert.Empty(t, reports)

	spec, reports = parseFlow(t, example(t, "break-tags.mmd"))
	assert.Equal(t, []schema.NodeSpec{node("A", "one\ntwo", ""), node("B", "three\nfour", "")}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{{From: "A", To: "B", Label: "go\nnow"}}, spec.Edges)
	assert.Equal(t, []Report{{2, "<br> tags drawn as line breaks"}}, reports)
}
