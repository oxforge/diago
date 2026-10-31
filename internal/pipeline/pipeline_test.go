package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/layout/layered"
	"github.com/oxforge/diago/internal/layout/layered/size"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

func TestRenderFlowValidInput(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"direction": "DOWN",
		"nodes": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	out, err := renderSVG(context.Background(), input, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<?xml"), "output should be XML")
	assert.Contains(t, out, "xmlns=\"http://www.w3.org/2000/svg\"")
}

func TestRenderFlowValidationError(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A", "shape": "octagon"}]
	}`)
	_, err := renderSVG(context.Background(), input, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shape", "error should mention the invalid field")
}

func TestRenderFlowInvalidJSON(t *testing.T) {
	_, err := renderSVG(context.Background(), []byte(`not json`), "")
	require.Error(t, err)
}

func TestRenderAutoDetectFlow(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	out, err := renderSVG(context.Background(), input, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<?xml"), "auto-detect should render flow diagram")
	assert.Contains(t, out, "<polyline", "a flow diagram draws its wire")
}

func TestRenderAutoDetectSequence(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"interactions": [{"from": "a", "to": "b", "label": "msg"}]
	}`)
	out, err := renderSVG(context.Background(), input, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<?xml"), "auto-detect should render sequence diagram")
	assert.Contains(t, out, ">msg<", "the interaction's label")
}

func TestRenderAutoDetectUnknown(t *testing.T) {
	input := []byte(`{"type": "mindmap", "nodes": []}`)
	_, err := renderSVG(context.Background(), input, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown diagram type")
}

func TestRenderSequenceValidInput(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "a", "label": "A"},
			{"id": "b", "label": "B"}
		],
		"interactions": [{"from": "a", "to": "b", "label": "hello"}]
	}`)
	out, err := renderSVG(context.Background(), input, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<?xml"), "output should be XML")
	assert.Contains(t, out, `xmlns="http://www.w3.org/2000/svg"`)
}

func TestRenderSequenceValidationError(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [],
		"interactions": []
	}`)
	_, err := renderSVG(context.Background(), input, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "actors")
}

func TestThemesProduceDifferentOutput(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b", "label": "test"}]
	}`)

	defaultSVG, err := renderSVG(context.Background(), input, "default")
	require.NoError(t, err)
	midnightSVG, err := renderSVG(context.Background(), input, "midnight")
	require.NoError(t, err)
	sketchSVG, err := renderSVG(context.Background(), input, "sketch")
	require.NoError(t, err)

	assert.NotEqual(t, defaultSVG, midnightSVG, "default and midnight should differ")
	assert.NotEqual(t, defaultSVG, sketchSVG, "default and sketch should differ")
	assert.NotEqual(t, midnightSVG, sketchSVG, "midnight and sketch should differ")
}

func TestSketchThemeHasPangolinFont(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	svg, err := renderSVG(context.Background(), input, "sketch")
	require.NoError(t, err)
	assert.Contains(t, svg, "Pangolin")
	assert.Contains(t, svg, "font-family: 'Pangolin'")
}

func TestSketchThemeHasWobblyEdges(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	svg, err := renderSVG(context.Background(), input, "sketch")
	require.NoError(t, err)
	// Sketch edges use subdivided L commands in a <path> instead of <polyline>.
	assert.Contains(t, svg, "<path d=\"M", "sketch edges should use path elements")
}

func TestDefaultThemeHasNoSketchEffects(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	svg, err := renderSVG(context.Background(), input, "default")
	require.NoError(t, err)
	assert.NotContains(t, svg, "Pangolin")
}

func TestRenderWithOptionsThemeOnly(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)
	data, err := RenderWithOptions(context.Background(), input, Options{Theme: "midnight"})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data), "<?xml"))
	assert.Contains(t, string(data), "#0f0f14", "midnight's background")
}

// themedSpecs are one spec per diagram type, each with a theme field and
// without one. The flow node's color is what the exporters take from a
// theme.
var themedSpecs = []struct{ kind, plain, themed string }{
	{"flow",
		`{"type":"flow","nodes":[{"id":"a","label":"A","color":"red"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"x"}]}`,
		`{"type":"flow","theme":"midnight","nodes":[{"id":"a","label":"A","color":"red"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"x"}]}`},
	{"class",
		`{"type":"class","classes":[{"id":"a"},{"id":"b"}],"relations":[{"from":"a","to":"b"}]}`,
		`{"type":"class","theme":"midnight","classes":[{"id":"a"},{"id":"b"}],"relations":[{"from":"a","to":"b"}]}`},
	{"sequence",
		`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"hi"}]}`,
		`{"type":"sequence","theme":"midnight","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"hi"}]}`},
}

// TestRenderWithOptions_SpecTheme: a render uses the Theme option when set,
// else the spec's theme field, else default, in every format a theme
// reaches.
func TestRenderWithOptions_SpecTheme(t *testing.T) {
	ctx := context.Background()
	for _, s := range themedSpecs {
		formats := []string{"svg"}
		if s.kind == "flow" {
			formats = append(formats, "drawio", "excalidraw")
		}
		for _, format := range formats {
			t.Run(s.kind+"/"+format, func(t *testing.T) {
				render := func(spec, theme string) string {
					t.Helper()
					out, err := RenderWithOptions(ctx, []byte(spec), Options{Format: format, Theme: theme})
					require.NoError(t, err)
					return string(out)
				}
				midnight := render(s.plain, "midnight")
				assert.NotEqual(t, render(s.plain, ""), midnight, "the two themes draw differently")
				assert.Equal(t, midnight, render(s.themed, ""), "the spec's field, without the option")
				assert.Equal(t, render(s.plain, "dark"), render(s.themed, "dark"), "the option over the field")
				assert.Equal(t, render(s.plain, "default"), render(s.plain, ""), "default, without either")
			})
		}
	}
}

// TestRenderWithOptions_UnknownSpecTheme: a theme the spec names that does
// not load is a validation error on the spec's field, in text art too. A
// theme the option names stays an error of the invocation.
func TestRenderWithOptions_UnknownSpecTheme(t *testing.T) {
	ctx := context.Background()
	for _, s := range themedSpecs {
		t.Run(s.kind, func(t *testing.T) {
			spec := []byte(strings.Replace(s.themed, `"midnight"`, `"nope"`, 1))
			_, err := RenderWithOptions(ctx, spec, Options{})
			var ve schema.ValidationErrors
			require.ErrorAs(t, err, &ve)
			require.Len(t, ve, 1)
			assert.Equal(t, "theme", ve[0].Field)
			assert.Contains(t, ve[0].Message, `"nope"`)

			_, err = RenderWithOptions(ctx, spec, Options{Format: "text"})
			require.ErrorAs(t, err, &ve)
			assert.Equal(t, "theme", ve[0].Field)
			_, err = RenderWithOptions(ctx, spec, Options{Theme: "default"})
			require.NoError(t, err, "the option over a field that does not load")

			_, err = RenderWithOptions(ctx, []byte(s.plain), Options{Theme: "nope"})
			require.Error(t, err)
			assert.False(t, errors.As(err, &ve), "an unknown option is not a spec error: %v", err)
		})
	}
}

func TestSpecThemeName(t *testing.T) {
	for _, tt := range []struct {
		name, spec, override, want string
	}{
		{"override over field", `{"theme":"dark"}`, "sketch", "sketch"},
		{"field", `{"theme":"dark"}`, "", "dark"},
		{"neither", `{"type":"flow"}`, "", "default"},
		{"empty field", `{"theme":""}`, "", "default"},
		{"invalid JSON", `nope`, "", "default"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, specThemeName([]byte(tt.spec), tt.override))
		})
	}
}

// TestRenderTheme: the theme name a render uses, checked as the render
// checks it, in every format; none for text art, which takes no theme.
func TestRenderTheme(t *testing.T) {
	name, err := RenderTheme([]byte(`{"theme":"dark"}`), "svg", "")
	require.NoError(t, err)
	assert.Equal(t, "dark", name)
	name, err = RenderTheme([]byte(`{"theme":"dark"}`), "txt", "")
	require.NoError(t, err)
	assert.Empty(t, name, "text art takes no theme")

	for _, format := range []string{"png", "text", "txt"} {
		_, err = RenderTheme([]byte(`{"theme":"nope"}`), format, "")
		var ve schema.ValidationErrors
		require.ErrorAs(t, err, &ve, format)
		assert.Equal(t, "theme", ve[0].Field, format)
	}
	for _, format := range []string{"svg", "text"} {
		_, err = RenderTheme([]byte(`{}`), format, "nope")
		require.Error(t, err, format)
		var ve schema.ValidationErrors
		assert.False(t, errors.As(err, &ve), "%s: an unknown override is not a spec error: %v", format, err)
	}
}

func TestRenderWithOptionsSketchTheme(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)
	data, err := RenderWithOptions(context.Background(), input, Options{Theme: "sketch"})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data), "<?xml"))
	assert.Contains(t, string(data), "Pangolin", "sketch's face")
}

// TestRenderWithOptions_ExportsASequence: both exports lay a sequence spec
// out and draw its actors, messages and title, the same bytes on every
// export; a -previous is discarded with the warning, as in every sequence
// render.
func TestRenderWithOptions_ExportsASequence(t *testing.T) {
	spec := []byte(`{"type":"sequence","title":"Greeting","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"}],` +
		`"interactions":[{"from":"a","to":"b","label":"hello"},{"from":"b","to":"a","label":"hi","style":"async"}]}`)
	for _, format := range []string{"drawio", "excalidraw"} {
		t.Run(format, func(t *testing.T) {
			out, err := RenderWithOptions(context.Background(), spec, Options{Format: format})
			require.NoError(t, err)
			for _, s := range []string{"Alice", "Bob", "hello", "hi", "Greeting", "m#1"} {
				assert.Contains(t, string(out), s)
			}
			again, err := RenderWithOptions(context.Background(), spec, Options{Format: format})
			require.NoError(t, err)
			assert.Equal(t, string(out), string(again), "a re-export gives the same bytes")

			var warnings []string
			anchored, err := RenderWithOptions(context.Background(), spec, Options{Format: format, PreviousData: spec, Warnings: &warnings})
			require.NoError(t, err)
			assert.Equal(t, []string{PreviousIgnoredSequence}, warnings)
			assert.Equal(t, string(out), string(anchored), "the previous changes nothing")
		})
	}
}

// TestRenderWithOptions_ASequenceExportTakesTheSpecTheme: a sequence
// export takes the spec's theme, as its SVG does: under sketch, its
// Excalidraw text is in the hand-drawn face, and a theme that does not load
// is an error.
func TestRenderWithOptions_ASequenceExportTakesTheSpecTheme(t *testing.T) {
	spec := []byte(`{"type":"sequence","theme":"sketch","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"}],` +
		`"interactions":[{"from":"a","to":"b","label":"hello"}]}`)
	out, err := RenderWithOptions(context.Background(), spec, Options{Format: "excalidraw"})
	require.NoError(t, err)
	assert.Contains(t, string(out), `"fontFamily": 1`, "sketch's hand-drawn face")
	_, err = RenderWithOptions(context.Background(), []byte(`{"type":"sequence","theme":"nope","actors":[{"id":"a","label":"A"}]}`), Options{Format: "drawio"})
	require.Error(t, err, "a theme that does not load")
}

// TestRenderWithOptions_ExportsAClass: both exports lay a class spec out
// and draw its record boxes, the same bytes on every export, and an export
// honours -previous and fills the LayoutHints sink as a flow export does.
func TestRenderWithOptions_ExportsAClass(t *testing.T) {
	spec := []byte(`{"type":"class","classes":[{"id":"order","label":"Order","attributes":[{"visibility":"-","text":"id: string"}]},` +
		`{"id":"item","label":"LineItem"}],"relations":[{"from":"order","to":"item","kind":"composition","from_card":"1","to_card":"*"}]}`)
	for _, format := range []string{"drawio", "excalidraw"} {
		t.Run(format, func(t *testing.T) {
			var fresh, anchored model.LayoutHints
			out, err := RenderWithOptions(context.Background(), spec, Options{Format: format, LayoutHints: &fresh})
			require.NoError(t, err)
			for _, s := range []string{"Order", "LineItem", "id: string"} {
				assert.Contains(t, string(out), s)
			}
			again, err := RenderWithOptions(context.Background(), spec, Options{Format: format})
			require.NoError(t, err)
			assert.Equal(t, string(out), string(again), "a re-export gives the same bytes")
			require.NotEmpty(t, fresh.Scopes, "the class layout's carrier")
			_, err = RenderWithOptions(context.Background(), spec, Options{Format: format, Previous: &fresh, LayoutHints: &anchored})
			require.NoError(t, err)
			assert.Equal(t, fresh, anchored)
		})
	}
}

// TestRenderWithOptionsExportAnchored: an export honours -previous and
// fills the LayoutHints sink like the SVG path.
func TestRenderWithOptionsExportAnchored(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)
	var fresh, anchored model.LayoutHints
	_, err := RenderWithOptions(context.Background(), input, Options{Format: "drawio", LayoutHints: &fresh})
	require.NoError(t, err)
	require.NotEmpty(t, fresh.Scopes)
	_, err = RenderWithOptions(context.Background(), input, Options{Format: "excalidraw", Previous: &fresh, LayoutHints: &anchored})
	require.NoError(t, err)
	assert.Equal(t, fresh, anchored)
}

// TestRenderWithOptionsFormat covers the accepted format names and, more
// importantly, that an unrecognised one is rejected, never rendered as SVG
// with exit 0.
func TestRenderWithOptionsFormat(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)

	tests := []struct {
		format     string
		wantErr    string
		wantPrefix string
	}{
		{format: "", wantPrefix: "<svg"},
		{format: "svg", wantPrefix: "<svg"},
		{format: "text", wantPrefix: ""}, // text art, asserted below
		{format: "txt", wantPrefix: ""},  // alias for text
		{format: "drawio", wantPrefix: "<mxfile"},
		{format: "excalidraw", wantPrefix: `"type": "excalidraw"`},
		{format: "bogus", wantErr: "unsupported format"},
		{format: "SVG", wantErr: "unsupported format"},
	}

	for _, tt := range tests {
		t.Run("format="+tt.format, func(t *testing.T) {
			data, err := RenderWithOptions(context.Background(), input, Options{Format: tt.format})
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.Contains(t, err.Error(), "svg, png, text, drawio, or excalidraw",
					"the error should name the valid formats")
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, data)
			if tt.wantPrefix != "" {
				assert.Contains(t, string(data[:min(len(data), 200)]), tt.wantPrefix)
			} else {
				assert.NotContains(t, string(data), "<svg", "text output must not be SVG")
			}
		})
	}
}

func TestRenderWithOptionsPNGFormat(t *testing.T) {
	if _, err := exec.LookPath("resvg"); err != nil {
		t.Skip("resvg not installed, skipping")
	}

	input := []byte(`{
		"type": "flow",
		"nodes": [{"id": "a", "label": "A"}, {"id": "b", "label": "B"}],
		"edges": [{"from": "a", "to": "b"}]
	}`)
	data, err := RenderWithOptions(context.Background(), input, Options{Format: "png"})
	require.NoError(t, err)
	require.True(t, len(data) > 8, "PNG output should not be empty")
	// PNG magic bytes
	assert.Equal(t, byte(0x89), data[0])
	assert.Equal(t, byte('P'), data[1])
}

// --- Integration tests (Task 11) ---

func TestThemeDoesNotChangeGeometry(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)

	dataDefault, err := RenderWithOptions(context.Background(), input, Options{Theme: "default"})
	require.NoError(t, err)
	dataMidnight, err := RenderWithOptions(context.Background(), input, Options{Theme: "midnight"})
	require.NoError(t, err)
	svgDefault := string(dataDefault)
	svgMidnight := string(dataMidnight)

	assert.NotEqual(t, svgDefault, svgMidnight, "different themes should produce different SVGs")

	extractViewBox := func(svg string) string {
		start := strings.Index(svg, `viewBox="`)
		if start == -1 {
			return ""
		}
		start += len(`viewBox="`)
		end := strings.Index(svg[start:], `"`)
		if end == -1 {
			return ""
		}
		return svg[start : start+end]
	}
	assert.Equal(t, extractViewBox(svgDefault), extractViewBox(svgMidnight),
		"different themes should produce the same geometry (viewBox)")
}

func TestLayoutFlow(t *testing.T) {
	input := []byte(`{
		"type": "flow",
		"direction": "DOWN",
		"nodes": [
			{"id": "a", "label": "Node A"},
			{"id": "b", "label": "Node B"},
			{"id": "c", "label": "Node C"}
		],
		"edges": [
			{"from": "a", "to": "b", "label": "edge1"},
			{"from": "b", "to": "c", "label": "edge2"}
		]
	}`)

	pg, err := LayoutGraphForFormat(context.Background(), input, schema.ParseFlow, "svg", nil)
	require.NoError(t, err)
	require.NotNil(t, pg)

	assert.Len(t, pg.Nodes, 3, "should have 3 positioned nodes")
	assert.Len(t, pg.Edges, 2, "should have 2 positioned edges")
	assert.Greater(t, pg.Width, 0.0, "width should be positive")
	assert.Greater(t, pg.Height, 0.0, "height should be positive")

	// Verify node IDs are present.
	ids := make(map[string]bool)
	for _, n := range pg.Nodes {
		ids[n.ID] = true
		assert.Greater(t, n.Width, 0.0, "node %s width should be positive", n.ID)
		assert.Greater(t, n.Height, 0.0, "node %s height should be positive", n.ID)
	}
	assert.True(t, ids["a"], "node a should be present")
	assert.True(t, ids["b"], "node b should be present")
	assert.True(t, ids["c"], "node c should be present")
}

func TestLayoutFlowInvalidSpec(t *testing.T) {
	input := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A","shape":"octagon"}]}`)
	_, err := LayoutGraphForFormat(context.Background(), input, schema.ParseFlow, "svg", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shape")
}

func TestLayoutFlowInvalidJSON(t *testing.T) {
	_, err := LayoutGraphForFormat(context.Background(), []byte(`not json`), schema.ParseFlow, "svg", nil)
	require.Error(t, err)
}

// layoutSequenceForTest parses a sequence spec and lays it out under the
// default theme's screen profile.
func layoutSequenceForTest(input []byte) (*model.PositionedSequence, error) {
	diagram, err := schema.ParseSequence(input)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	th, err := resolveTheme("default")
	if err != nil {
		return nil, fmt.Errorf("theme: %w", err)
	}
	return layoutSequenceScreen(*diagram, th), nil
}

func TestLayoutSequence(t *testing.T) {
	input := []byte(`{
		"type": "sequence",
		"actors": [
			{"id": "client", "label": "Client"},
			{"id": "server", "label": "Server"},
			{"id": "db", "label": "Database"}
		],
		"interactions": [
			{"from": "client", "to": "server", "label": "request", "style": "solid"},
			{"from": "server", "to": "db", "label": "query", "style": "solid"},
			{"from": "db", "to": "server", "label": "result", "style": "dashed"},
			{"from": "server", "to": "client", "label": "response", "style": "dashed"}
		]
	}`)

	ps, err := layoutSequenceForTest(input)
	require.NoError(t, err)
	require.NotNil(t, ps)

	assert.Len(t, ps.Actors, 3, "should have 3 positioned actors")
	assert.Len(t, ps.Interactions, 4, "should have 4 positioned interactions")
	assert.Greater(t, ps.Width, 0.0, "width should be positive")
	assert.Greater(t, ps.Height, 0.0, "height should be positive")

	// Verify actor IDs are present and lifelines are set.
	ids := make(map[string]bool)
	for _, a := range ps.Actors {
		ids[a.ID] = true
		assert.Greater(t, a.BoxW, 0.0, "actor %s box width should be positive", a.ID)
		assert.Greater(t, a.BoxH, 0.0, "actor %s box height should be positive", a.ID)
		assert.Greater(t, a.LineBottom, a.LineTop, "actor %s lifeline should span downward", a.ID)
	}
	assert.True(t, ids["client"], "client actor should be present")
	assert.True(t, ids["server"], "server actor should be present")
	assert.True(t, ids["db"], "db actor should be present")
}

func TestLayoutSequenceInvalidSpec(t *testing.T) {
	input := []byte(`{"type":"sequence","actors":[],"interactions":[]}`)
	_, err := layoutSequenceForTest(input)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "actors")
}

func TestLayoutSequenceInvalidJSON(t *testing.T) {
	_, err := layoutSequenceForTest([]byte(`not json`))
	require.Error(t, err)
}

// TestReportContract_DebugWiring verifies that when a DEBUG-armed logger is
// attached via layoutdbg.NewContext, reportContract runs the output-contract
// checker (internal/layout/contract) and emits one "contract_violation"
// decision per violation with phase/module/spec_ref/subject/detail keys —
// and that nothing contract-related is emitted (or computed) when debug is
// not armed.
func TestReportContract_DebugWiring(t *testing.T) {
	// Synthetic positioned graph with a guaranteed violation (an unrouted
	// edge, C2.1) so the armed path deterministically has output regardless
	// of layout engine behavior.
	pg := &model.PositionedGraph{
		Width:  200,
		Height: 200,
		Nodes: []model.PositionedNode{
			{ID: "a", Shape: model.ShapeRect, X: 100, Y: 100, Width: 40, Height: 40},
		},
		Edges: []model.PositionedEdge{
			// Unrouted edge: guaranteed C2.1 violation.
			{ID: "a->a#0", From: "a", To: "a"},
		},
	}
	g := model.Graph{
		Direction: model.Down,
		Nodes:     []model.Node{{ID: "a"}},
		Edges:     []model.Edge{{ID: "a->a#0", From: "a", To: "a"}},
	}

	ctx, buf := layoutdbgtest.Capture()

	reportContract(ctx, pg, g, false)

	out := buf.String()
	require.Contains(t, out, `"decision":"contract_violation"`, "armed context")
	for _, key := range []string{`"phase":"contract"`, `"module":"diago"`, `"spec_ref":"C2.1"`, `"subject":"a->a#0"`, `"detail":`} {
		assert.Contains(t, out, key, "decision record")
	}

	// Unarmed: no logger on ctx — nothing may be emitted.
	buf.Reset()
	reportContract(context.Background(), pg, g, false)
	assert.Empty(t, buf.String(), "unarmed context")

	// Armed end-to-end through LayoutGraphForFormat on a clean spec: no violations,
	// so no contract_violation records — but the call must not fail.
	buf.Reset()
	spec := []byte(`{"type":"flow","direction":"DOWN","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)
	_, err := LayoutGraphForFormat(ctx, spec, schema.ParseFlow, "svg", nil)
	require.NoError(t, err)
	assert.NotContains(t, buf.String(), `"decision":"contract_violation"`, "a clean two-node spec")
}

// TestReportContract_TextLimits verifies that reportContract checks a text
// layout against contract.TextLimits rather than contract.ScreenLimits.
// PositionedNode.X is the node's center, so a node 40 px wide at X=38 has
// its left edge at 18 px from the canvas's left edge: inside the screen
// profile's 20 px margin (C16.1) but outside the text profile's 16 px one.
func TestReportContract_TextLimits(t *testing.T) {
	pg := &model.PositionedGraph{
		Width:  200,
		Height: 200,
		Nodes: []model.PositionedNode{
			{ID: "a", Shape: model.ShapeRect, X: 38, Y: 50, Width: 40, Height: 40},
		},
	}
	g := model.Graph{Direction: model.Down, Nodes: []model.Node{{ID: "a"}}}

	run := func(text bool) string {
		ctx, buf := layoutdbgtest.Capture()
		reportContract(ctx, pg, g, text)
		return buf.String()
	}

	assert.Contains(t, run(false), `"spec_ref":"C16.1"`, "screen limits (margin 20): a node 18 px from the edge")
	assert.NotContains(t, run(true), `"spec_ref":"C16.1"`, "text limits (margin 16): a node 18 px from the edge")
}

// TestReportContract_ChecksTheLayoutsDirection pins that the -debug
// contract check and the layout agree on the direction: the one
// reportContract resolves for its check (contractOptions) is the one the
// layout records (S11), for an AUTO flow and class spec resolving either
// way, in the screen and the text profile.
func TestReportContract_ChecksTheLayoutsDirection(t *testing.T) {
	for _, tt := range []struct {
		name  string
		spec  string
		parse graphParser
		want  model.Direction
	}{
		{"flow resolving RIGHT", `{"type":"flow","direction":"AUTO","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"},{"id":"d","label":"D"}],"edges":[{"from":"a","to":"b"}]}`, schema.ParseFlow, model.Right},
		{"flow resolving DOWN", `{"type":"flow","direction":"AUTO","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`, schema.ParseFlow, model.Down},
		{"class resolving DOWN", `{"type":"class","direction":"AUTO","classes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"relations":[{"from":"a","to":"b"}]}`, schema.ParseClass, model.Down},
	} {
		for _, format := range []string{"svg", "text"} {
			t.Run(tt.name+"/"+format, func(t *testing.T) {
				g, err := tt.parse([]byte(tt.spec))
				require.NoError(t, err)
				require.Equal(t, model.Auto, g.Direction)
				pg, err := LayoutGraphForFormat(context.Background(), []byte(tt.spec), tt.parse, format, nil)
				require.NoError(t, err)
				assert.Equal(t, tt.want, pg.Direction, "the layout records the resolved direction")
				assert.Equal(t, pg.Direction, contractOptions(*g, format == "text").Direction, "the -debug check resolves the same")
			})
		}
	}
}

// TestRender_DebugResolvesAutoOnce pins end-to-end the guarantee
// ResolveQuiet exists for: a --debug-armed render of an AUTO spec emits
// exactly one "direction_resolved" record, never two. The layout run
// itself resolves AUTO with frame.Resolve, which logs; reportContract
// resolves the same graph again, with ResolveQuiet, to orient the rules it
// checks, and must not log a second time. Checked in both the screen and
// text profiles, for a flow spec and, since AUTO is a valid class
// direction too (schemas/class.json), a class one.
func TestRender_DebugResolvesAutoOnce(t *testing.T) {
	flowSpec := []byte(`{"type":"flow","direction":"AUTO","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}`)
	classSpec := []byte(`{"type":"class","direction":"AUTO","classes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"relations":[{"from":"a","to":"b"}]}`)

	for _, tt := range []struct {
		name   string
		spec   []byte
		format string
	}{
		{"flow svg", flowSpec, "svg"},
		{"flow text", flowSpec, "text"},
		{"class svg", classSpec, "svg"},
		{"class text", classSpec, "text"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, buf := layoutdbgtest.Capture()

			_, err := RenderWithOptions(ctx, tt.spec, Options{Format: tt.format})
			require.NoError(t, err)

			got := strings.Count(buf.String(), `"decision":"direction_resolved"`)
			assert.Equal(t, 1, got, "expected exactly one direction_resolved record, got: %s", buf.String())
		})
	}
}

// TestRenderWithOptions_SketchCarriesNoFilter: a sketch render of every
// diagram type carries no SVG filter, so resvg rasterizes it as fast as
// the clean themes.
func TestRenderWithOptions_SketchCarriesNoFilter(t *testing.T) {
	for typ, spec := range map[string]string{
		"flow": `{"type":"flow","nodes":[{"id":"a","label":"A","shape":"cylinder"},{"id":"b","label":"B","shape":"diamond"},{"id":"c","label":"C","shape":"hexagon"}],` +
			`"edges":[{"from":"a","to":"b","label":"x"},{"from":"b","to":"c"}],"groups":[{"id":"g","label":"G","contains":["b","c"]}]}`,
		"sequence": `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],` +
			`"interactions":[{"from":"a","to":"b","label":"hi"},{"from":"b","to":"b","label":"self"}]}`,
		"class": `{"type":"class","classes":[{"id":"a","label":"A","attributes":[{"text":"x: int"}]},{"id":"b","label":"B"}],` +
			`"relations":[{"from":"a","to":"b","kind":"inheritance"}],"legend":true}`,
	} {
		t.Run(typ, func(t *testing.T) {
			out, err := RenderWithOptions(context.Background(), []byte(spec), Options{Theme: "sketch"})
			require.NoError(t, err)
			assert.NotContains(t, string(out), "<filter")
			assert.NotContains(t, string(out), "filter=")
		})
	}
}

// Control characters print as escapes: an edge label's tab stays on its
// row in text art, and a node label's bell leaves the SVG well-formed.
func TestRenderWithOptions_ControlCharactersPrintAsEscapes(t *testing.T) {
	spec := []byte(`{"type":"flow","direction":"RIGHT","nodes":[{"id":"a","label":"A \u0007 bell"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"two\tcells"}]}`)
	art, err := RenderWithOptions(context.Background(), spec, Options{Format: "text"})
	require.NoError(t, err)
	assert.Contains(t, string(art), `two\tcells`, "the edge label prints its tab as an escape, on one row")

	svg, err := RenderWithOptions(context.Background(), spec, Options{})
	require.NoError(t, err)
	assert.Contains(t, string(svg), `A \u0007 bell`)
	dec := xml.NewDecoder(bytes.NewReader(svg))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		require.NoError(t, err, "the SVG is well-formed XML")
	}
}

// A crossing point takes one hop, however many edges cross there: n7->n9
// crosses the run n3->n8 and n6->n8 share into diamond n8, two crossings
// at one point, and draws one arc there; n5->n10, crossing one edge, one.
func TestRenderWithOptions_ACrossingPointTakesOneHop(t *testing.T) {
	spec, err := os.ReadFile("testdata/crossing-shared-run.json")
	require.NoError(t, err)
	out, err := RenderWithOptions(context.Background(), spec, Options{})
	require.NoError(t, err)
	for _, id := range []string{"edge-n7-n9", "edge-n5-n10"} {
		m := regexp.MustCompile(`<g id="` + id + `"><path d="([^"]*)"`).FindSubmatch(out)
		require.NotNil(t, m, "no path for %s", id)
		arcs := regexp.MustCompile(`A[^A-Z]*`).FindAllString(string(m[1]), -1)
		require.NotEmpty(t, arcs, "%s hops", id)
		seen := map[string]bool{}
		for _, a := range arcs {
			a = strings.TrimSpace(a)
			assert.False(t, seen[a], "%s draws %q twice: %v", id, a, arcs)
			seen[a] = true
		}
	}
}

// Every SVG element id is unique, though a spec's ids may name two alike;
// a spec where none collide keeps every id as it was.
func TestRenderWithOptions_SVGElementIDsAreUnique(t *testing.T) {
	idRE := regexp.MustCompile(`\bid="([^"]*)"`)
	ids := func(t *testing.T, spec string) []string {
		out, err := RenderWithOptions(context.Background(), []byte(spec), Options{})
		require.NoError(t, err)
		var all []string
		for _, m := range idRE.FindAllSubmatch(out, -1) {
			all = append(all, string(m[1]))
		}
		return all
	}
	for _, tc := range []struct{ name, spec string }{
		{"explicit edge id", `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],"edges":[{"from":"a","to":"b"},{"id":"a-b","from":"b","to":"c"}]}`},
		{"hyphenated node ids", `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"a-b","label":"AB"},{"id":"b-c","label":"BC"},{"id":"c","label":"C"}],"edges":[{"from":"a","to":"b-c"},{"from":"a-b","to":"c"}]}`},
		{"group named like a title", `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[],"groups":[{"id":"g","label":"G","contains":["a"]},{"id":"title-g","label":"T","contains":["b"]}]}`},
		{"edge named like a label", `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"go"},{"id":"label-a-b","from":"b","to":"a","label":"back"}]}`},
		{"a claimed suffix taken", `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],"edges":[{"from":"a","to":"b"},{"id":"a-b","from":"b","to":"c"},{"id":"a-b-2","from":"a","to":"c"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := map[string]bool{}
			for _, id := range ids(t, tc.spec) {
				assert.False(t, seen[id], "duplicate id %q", id)
				seen[id] = true
			}
		})
	}
	plain := ids(t, `{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"go"}],"groups":[{"id":"g","label":"G","contains":["a"]}]}`)
	// A spec without a collision keeps every id, in render order.
	assert.Equal(t, []string{"diago-arrow", "diago-arrow-thick", "diago-layout", "group-g", "edge-a-b", "node-a", "node-b", "group-title-g"}, plain)
}

// A diff render names edge labels, so an edge id like another's label id
// must not repeat it.
func TestRenderDiff_EdgeLabelIDsAreUnique(t *testing.T) {
	spec := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","label":"go"},{"id":"label-a-b","from":"b","to":"a","label":"back"}]}`)
	out, err := RenderDiff(context.Background(), spec, spec, DiffOptions{})
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\bid="([^"]*)"`).FindAllSubmatch(out, -1) {
		assert.False(t, seen[string(m[1])], "duplicate id %q", m[1])
		seen[string(m[1])] = true
	}
	assert.True(t, seen["edge-label-a-b"])
}

// renderSVG renders input to SVG under theme ("" = the spec's own) through
// RenderWithOptions, the entry point the CLI uses.
func renderSVG(ctx context.Context, input []byte, theme string) (string, error) {
	out, err := RenderWithOptions(ctx, input, Options{Theme: theme})
	return string(out), err
}

// A wide character takes two cells in text art: testdata/wide-characters.json
// labels the node db 数据库服务, five East Asian wide characters a terminal
// draws two columns each, and the label row's right side stands under the
// box's top-right corner, in terminal columns. The control is the ASCII node
// App Server.
func TestRender_AWideCharacterTakesTwoCellsInTextArt(t *testing.T) {
	out, err := RenderWithOptions(context.Background(), example(t, "wide-characters.json"), Options{Format: "text"})
	require.NoError(t, err)
	art := strings.Split(string(out), "\n")
	for _, label := range []string{"App Server", "数据库服务"} {
		t.Run(label, func(t *testing.T) {
			for i := 1; i < len(art); i++ {
				if !strings.Contains(art[i], label) {
					continue
				}
				top, row := art[i-1], art[i]
				corner, side := strings.LastIndex(top, "┐"), strings.LastIndex(row, "│")
				require.True(t, corner >= 0 && side >= 0, "no box around %q: %q over %q", label, top, row)
				assert.Equal(t, cells.Width(top[:corner]), cells.Width(row[:side]),
					"the top-right corner and the right side of the %q row, in terminal columns:\n%s", label, out)
				return
			}
			t.Fatalf("%q is not drawn:\n%s", label, out)
		})
	}
}

// TestRender_ABlankLabelIsNoLabel: an edge label or a group title of
// newlines alone, or of a lone combining mark, draws nothing, so the
// schema reads it as none: in every direction, on screen and in text
// art, the render breaks no contract rule (no title without extents, C13)
// and reports no label it could not place (text-label-dropped).
func TestRender_ABlankLabelIsNoLabel(t *testing.T) {
	const spec = `{"type":"flow","direction":%q,"nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
"edges":[{"from":"a","to":"b","label":"\n"},{"from":"b","to":"c","label":"\u0301"}],
"groups":[{"id":"g","label":"\n","contains":["a","b"]},{"id":"h","label":"\u0301","contains":["c"]}]}`
	for _, dir := range []string{"DOWN", "UP", "RIGHT", "LEFT"} {
		for _, format := range []string{"svg", "text"} {
			t.Run(dir+"/"+format, func(t *testing.T) {
				ctx, buf := layoutdbgtest.Capture()
				var advs []schema.Advisory
				_, err := RenderWithOptions(ctx, []byte(fmt.Sprintf(spec, dir)), Options{Format: format, Advisories: &advs})
				require.NoError(t, err)
				var violations []string
				for l := range strings.SplitSeq(buf.String(), "\n") {
					if strings.Contains(l, `"decision":"contract_violation"`) {
						violations = append(violations, l)
					}
				}
				assert.Empty(t, violations, "contract violations")
				assert.Empty(t, advs, "advisories")
			})
		}
	}
}

// stackedArt reports whether art draws first on one row and second on the
// next, their centers at most one terminal column apart, as a node's
// two-line label is drawn.
func stackedArt(art []string, first, second string) (bool, string) {
	for i := 0; i+1 < len(art); i++ {
		a := strings.Index(art[i], first)
		if a < 0 {
			continue
		}
		b := strings.Index(art[i+1], second)
		if b < 0 {
			return false, fmt.Sprintf("%q is on row %d, %q not on the next: %q", first, i, second, art[i+1])
		}
		// centers doubled, so a half column stays whole
		ca := 2*cells.Width(art[i][:a]) + cells.Width(first)
		cb := 2*cells.Width(art[i+1][:b]) + cells.Width(second)
		return ca-cb <= 2 && cb-ca <= 2, fmt.Sprintf("%q centered at column %.1f, %q below it at column %.1f", first, float64(ca)/2, second, float64(cb)/2)
	}
	return false, fmt.Sprintf("%q is not drawn", first)
}

// stackedSVG reports whether svg draws first and second as the two lines
// of one text element: a tspan each, the second one line below the first,
// both centered on the same x.
func stackedSVG(svg, first, second string) (bool, string) {
	re := regexp.MustCompile(`<tspan x="([^"]*)" y="[^"]*">` + regexp.QuoteMeta(first) + `</tspan><tspan x="([^"]*)" y="[^"]*">` + regexp.QuoteMeta(second) + `</tspan>`)
	m := re.FindStringSubmatch(svg)
	if m == nil {
		return false, fmt.Sprintf("no tspan %q followed by a tspan %q", first, second)
	}
	return m[1] == m[2], fmt.Sprintf("%q at x %s, %q at x %s", first, m[1], second, m[2])
}

// Every label breaks at "\n": testdata/multi-line-labels.json gives the
// edge write the label "write\norder", drawn as two lines centered on each
// other, and the group data the title "Data\nplane", drawn as two lines
// from one column, the first on the frame's top side, and
// testdata/multi-line-labels-sequence.json gives a message the label
// "save\nretry", drawn as two lines centered on each other, in text art and
// in SVG, and an alt's guard "valid\ntoken", drawn as "[valid" over
// "token]" from one column, the first on the frame's top row; each subtest
// is one field that breaks. The control is the node label "API\nGateway"
// of the same spec.
func TestRender_EveryLabelBreaksAtANewline(t *testing.T) {
	flow := example(t, "multi-line-labels.json")
	text, err := RenderWithOptions(context.Background(), flow, Options{Format: "text"})
	require.NoError(t, err)
	art := strings.Split(string(text), "\n")
	raw, err := RenderWithOptions(context.Background(), flow, Options{Format: "svg"})
	require.NoError(t, err)
	svg := string(raw)
	ok, detail := stackedArt(art, "API", "Gateway")
	assert.True(t, ok, "the node label in text art: %s\n%s", detail, text)
	ok, detail = stackedSVG(svg, "API", "Gateway")
	assert.True(t, ok, "the node label in svg: %s", detail)

	t.Run("edge label in text art", func(t *testing.T) {
		ok, detail := stackedArt(art, "write", "order")
		assert.True(t, ok, "%s\n%s", detail, text)
	})
	t.Run("edge label in svg", func(t *testing.T) {
		ok, detail := stackedSVG(svg, "write", "order")
		assert.True(t, ok, "%s", detail)
	})
	t.Run("group title in text art", func(t *testing.T) {
		row := slices.IndexFunc(art, func(l string) bool { return strings.Contains(l, "┌─ Data ─") })
		require.GreaterOrEqual(t, row, 0, "Data on the frame's top side:\n%s", text)
		require.Less(t, row+1, len(art))
		at := cells.Width(art[row][:strings.Index(art[row], "Data")])
		next := strings.Index(art[row+1], "plane")
		require.GreaterOrEqual(t, next, 0, "plane on the row below:\n%s", text)
		assert.Equal(t, at, cells.Width(art[row+1][:next]), "from Data's column:\n%s", text)
	})
	t.Run("group title in svg", func(t *testing.T) {
		ok, detail := stackedSVG(svg, "Data", "plane")
		assert.True(t, ok, "%s", detail)
	})
	seq := example(t, "multi-line-labels-sequence.json")
	t.Run("message in text art", func(t *testing.T) {
		text, err := RenderWithOptions(context.Background(), seq, Options{Format: "text"})
		require.NoError(t, err)
		ok, detail := stackedArt(strings.Split(string(text), "\n"), "save", "retry")
		assert.True(t, ok, "%s\n%s", detail, text)
	})
	t.Run("message in svg", func(t *testing.T) {
		raw, err := RenderWithOptions(context.Background(), seq, Options{Format: "svg"})
		require.NoError(t, err)
		ok, detail := stackedSVG(string(raw), "save", "retry")
		assert.True(t, ok, "%s", detail)
	})
	guarded := []byte(`{"type":"sequence","actors":[{"id":"client","label":"Client"},{"id":"api","label":"API"}],
"interactions":[{"from":"client","to":"api","label":"login"},{"from":"api","to":"client","label":"200 OK"}],
"fragments":[{"type":"alt","over":["client","api"],"sections":[{"label":"valid\ntoken","start":1,"end":1}]}]}`)
	t.Run("guard in text art", func(t *testing.T) {
		text, err := RenderWithOptions(context.Background(), guarded, Options{Format: "text"})
		require.NoError(t, err)
		art := strings.Split(string(text), "\n")
		row := slices.IndexFunc(art, func(l string) bool { return strings.Contains(l, "╔══ alt [valid ══") })
		require.GreaterOrEqual(t, row, 0, "valid on the frame's top row:\n%s", text)
		require.Less(t, row+2, len(art))
		at := cells.Width(art[row][:strings.Index(art[row], "valid")])
		next := strings.Index(art[row+1], "token]")
		require.GreaterOrEqual(t, next, 0, "token] on the row below:\n%s", text)
		assert.Equal(t, at, cells.Width(art[row+1][:next]), "from valid's column:\n%s", text)
		assert.Contains(t, art[row+2], "200 OK", "the section's message right below the guard:\n%s", text)
	})
	t.Run("guard in svg", func(t *testing.T) {
		raw, err := RenderWithOptions(context.Background(), guarded, Options{Format: "svg"})
		require.NoError(t, err)
		ok, detail := stackedSVG(string(raw), "[valid", "token]")
		assert.True(t, ok, "%s", detail)
	})
}

// A draw.io node cell carries html=1, so its value is HTML-escaped; the
// edge's cell is plain text, its value the label as written.
func TestRender_ADrawioNodeLabelShowsAsWritten(t *testing.T) {
	spec, err := os.ReadFile("testdata/drawio-html-labels.json")
	require.NoError(t, err)
	out, err := RenderWithOptions(context.Background(), spec, Options{Format: "drawio"})
	require.NoError(t, err)
	var doc struct {
		Cells []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:"value,attr"`
		} `xml:"diagram>mxGraphModel>root>mxCell"`
	}
	require.NoError(t, xml.Unmarshal(out, &doc))
	values := map[string]string{}
	for _, c := range doc.Cells {
		values[c.ID] = c.Value
	}
	assert.Equal(t, "of <T>", values["e:gen->list#0"])
	assert.Equal(t, "Map&lt;K,V&gt;", values["n:gen"])
}

// An export draws the diagram's title above the diagram. The control in
// each format is that the first node's label is in the document.
func TestRender_AnExportDrawsTheTitle(t *testing.T) {
	spec := []byte(`{"type":"flow","title":"Pipeline v2","nodes":[{"id":"a","label":"Alpha"},{"id":"b","label":"Beta"}],"edges":[{"from":"a","to":"b"}]}`)
	for _, format := range []string{"drawio", "excalidraw"} {
		t.Run(format, func(t *testing.T) {
			out, err := RenderWithOptions(context.Background(), spec, Options{Format: format})
			require.NoError(t, err)
			assert.Contains(t, string(out), "Alpha", "the nodes are exported")
			assert.Contains(t, string(out), "Pipeline v2", "the title is exported")
		})
	}
}

// exportPair is a flow pair: Gamma removed with its dashed edge b->c, and
// Delta added with b->d.
func exportPair() (before, after []byte) {
	const head = `"direction":"DOWN","nodes":[{"id":"a","label":"Alpha"},{"id":"b","label":"Beta"},`
	before = []byte(`{"type":"flow","title":"Pipeline",` + head + `{"id":"c","label":"Gamma"}],"edges":[{"id":"ab","from":"a","to":"b"},{"id":"bc","from":"b","to":"c","style":"dashed"}]}`)
	after = []byte(`{"type":"flow","title":"Pipeline v2",` + head + `{"id":"d","label":"Delta"}],"edges":[{"id":"ab","from":"a","to":"b"},{"id":"bd","from":"b","to":"d"}]}`)
	return before, after
}

// Both exports cover a flow, a class and a sequence spec, and a diff of a
// flow, a class and a sequence pair, with its change rows; a re-export of
// a diff gives the same bytes.
func TestRender_ExportsCoverClassSequenceAndDiff(t *testing.T) {
	const classSpec = `{"type":"class","classes":[{"id":"order","label":"Order","methods":[{"visibility":"+","text":"total(): Money"}]},{"id":"item","label":"Item"}],"relations":[{"from":"order","to":"item","kind":"composition"}]}`
	const seqSpec = `{"type":"sequence","actors":[{"id":"a","label":"Client"},{"id":"b","label":"Server"}],"interactions":[{"from":"a","to":"b","label":"ping"}]}`
	flowBefore, flowAfter := exportPair()
	ctx := context.Background()
	for _, format := range []string{"drawio", "excalidraw"} {
		for _, c := range []struct{ name, spec, want string }{
			{"flow", string(flowAfter), "Delta"},
			{"class", classSpec, "Order"},
			{"sequence", seqSpec, "Client"},
		} {
			t.Run(format+"_"+c.name, func(t *testing.T) {
				out, err := RenderWithOptions(ctx, []byte(c.spec), Options{Format: format})
				require.NoError(t, err)
				assert.Contains(t, string(out), c.want)
			})
		}
		for _, p := range []struct {
			name          string
			before, after []byte
			want          []string
		}{
			{"flow", flowBefore, flowAfter, []string{"Gamma", "Delta", "removed: node Gamma"}},
			{"class", example(t, "class-library.json"), example(t, "class-library-v2.json"), []string{"Hold", "amount: Money", "added: class Hold"}},
			{"sequence", example(t, "sequence-checkout-v1.json"), example(t, "sequence-checkout-v2.json"), []string{"Ledger", "added: actor Ledger"}},
		} {
			t.Run(format+"_diff_"+p.name, func(t *testing.T) {
				opts := DiffOptions{Format: format, Caption: DiffCaption("v1", "v2")}
				out, err := RenderDiff(ctx, p.before, p.after, opts)
				require.NoError(t, err)
				for _, s := range p.want {
					assert.Contains(t, string(out), s)
				}
				assert.Contains(t, string(out), `"ch#0"`, "a change row")
				assert.Contains(t, string(out), "v1 → v2", "the caption")
				again, err := RenderDiff(ctx, p.before, p.after, opts)
				require.NoError(t, err)
				assert.Equal(t, string(out), string(again), "a re-export gives the same bytes")
			})
		}
	}
}

// drawioStyles maps a draw.io file's cells to their styles and values.
func drawioStyles(t *testing.T, data []byte) (styles, values map[string]string) {
	t.Helper()
	var doc struct {
		Cells []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:"value,attr"`
			Style string `xml:"style,attr"`
		} `xml:"diagram>mxGraphModel>root>mxCell"`
	}
	require.NoError(t, xml.Unmarshal(data, &doc))
	styles, values = map[string]string{}, map[string]string{}
	for _, c := range doc.Cells {
		styles[c.ID], values[c.ID] = c.Style, c.Value
	}
	return styles, values
}

// A diff export takes each element's status from the union, as the SVG
// does: an added node and edge in the added color, a removed one faded,
// dashed and struck through, an unchanged one dimmed, a class's changed
// and removed member lines marked; one change row per change.
func TestRenderDiff_ExportsCarryTheStatuses(t *testing.T) {
	ctx := context.Background()
	th, err := resolveTheme("default")
	require.NoError(t, err)
	before, after := exportPair()
	out, err := RenderDiff(ctx, before, after, DiffOptions{Format: "drawio"})
	require.NoError(t, err)
	styles, values := drawioStyles(t, out)
	assert.Contains(t, styles["n:d"], "strokeColor="+th.Diff.Added+";", "Delta, added")
	assert.Contains(t, styles["e:bd"], "strokeColor="+th.Diff.Added+";", "b->d, added")
	assert.Contains(t, styles["n:c"], "opacity=60;", "Gamma, removed")
	assert.Contains(t, styles["e:bc"], "strokeColor="+th.Diff.Removed+";", "b->c, removed")
	assert.Contains(t, styles["n:a"], "opacity=50;", "Alpha, the same")
	text, err := RenderDiff(ctx, before, after, DiffOptions{Format: "text"})
	require.NoError(t, err)
	for _, line := range []string{"added: node Delta", "removed: node Gamma"} {
		require.Contains(t, string(text), line)
	}
	rows := 0
	for id := range values {
		if strings.HasPrefix(id, "ch#") {
			rows++
		}
	}
	assert.Equal(t, 4, rows, "a row per change: two nodes, two edges")

	out, err = RenderDiff(ctx, example(t, "class-library.json"), example(t, "class-library-v2.json"), DiffOptions{Format: "drawio"})
	require.NoError(t, err)
	styles, values = drawioStyles(t, out)
	assert.Contains(t, values["n/attrs:copy"], `<font color="`+th.Diff.Changed+`">+ fee: Money</font>`, "BookCopy's changed attribute")
	assert.Contains(t, values["n/attrs:fine"], `<s>- amount: Money</s>`, "Fine's removed attribute")
	assert.Contains(t, styles["n:hold"], "strokeColor="+th.Diff.Added+";", "Hold, added")
	assert.Contains(t, styles["n:work"], "opacity=50;", "Title, the same")

	out, err = RenderDiff(ctx, example(t, "sequence-checkout-v1.json"), example(t, "sequence-checkout-v2.json"), DiffOptions{Format: "excalidraw"})
	require.NoError(t, err)
	assert.Regexp(t, `"id": "a:ledger",[^}]*"strokeColor": "`+th.Diff.Added+`"`, string(out), "Ledger, added")
}

// TestRender_ATitleDrawsWhereTheLayoutPutsIt pins every renderer to the
// title spot the layout chose (C13, S9, S10): one wire into the left one
// of two nodes under DOWN, its group's title too long for either slot
// beside the wire, so on screen the box grows on its right (S9, Title
// room) and the title takes the right slot, clear of the wire. SVG,
// draw.io and Excalidraw draw it LabelOffset from the group's left side,
// its first line centered TitleMid (16 px) below its top side. The text art, laid
// out in its own profile, where a shorter title fits the right slot
// beside the wire, writes it on the frame's top row from the column
// LabelOffset reaches.
func TestRender_ATitleDrawsWhereTheLayoutPutsIt(t *testing.T) {
	const title = "Backend services and the long-running background workers"
	specOf := func(title string) []byte {
		return []byte(`{"type":"flow","direction":"DOWN",
			"nodes":[{"id":"client","label":"Client"},{"id":"api","label":"API"},{"id":"worker","label":"Background worker pool"}],
			"edges":[{"from":"client","to":"api"}],
			"groups":[{"id":"backend","label":"` + title + `","contains":["api","worker"]}]}`)
	}
	spec := specOf(title)
	ctx := context.Background()
	pg, err := LayoutGraphForFormat(ctx, spec, schema.ParseFlow, "svg", nil)
	require.NoError(t, err)
	gr := pg.Groups[0]
	require.False(t, gr.LabelBlocked, "the title is clear of the wire")
	sc := layered.ScreenConfig(size.Font{}, size.Font{}, size.Font{}, size.Font{})
	x, y := gr.X+gr.LabelOffset, gr.Y+sc.TitleMid
	require.InDelta(t, gr.Width-sc.TitleInset-gr.LabelWidth, gr.LabelOffset, 1e-6, "the right slot, TitleInset from the right side")
	num := `(-?[0-9.]+)`
	near := func(t *testing.T, want float64, got string, what string) {
		t.Helper()
		v, err := strconv.ParseFloat(got, 64)
		require.NoError(t, err)
		assert.InDelta(t, want, v, 0.01, what)
	}

	t.Run("svg", func(t *testing.T) {
		out, err := RenderWithOptions(ctx, spec, Options{Format: "svg"})
		require.NoError(t, err)
		m := regexp.MustCompile(`<text x="` + num + `" y="` + num + `"[^>]*>` + title + `</text>`).FindStringSubmatch(string(out))
		require.NotNil(t, m, "the title's text element")
		near(t, x, m[1], "x")
		near(t, y, m[2], "y: its middle TitleMid below the top side")
	})
	t.Run("drawio", func(t *testing.T) {
		out, err := RenderWithOptions(ctx, spec, Options{Format: "drawio"})
		require.NoError(t, err)
		m := regexp.MustCompile(`value="` + title + `"[^>]*>\s*<mxGeometry x="` + num + `" y="` + num + `" width="` + num + `" height="` + num + `"`).FindStringSubmatch(string(out))
		require.NotNil(t, m, "the title's cell")
		near(t, x, m[1], "x")
		h, err := strconv.ParseFloat(m[4], 64)
		require.NoError(t, err)
		near(t, y-h/2, m[2], "y: its middle TitleMid below the top side")
	})
	t.Run("excalidraw", func(t *testing.T) {
		out, err := RenderWithOptions(ctx, spec, Options{Format: "excalidraw"})
		require.NoError(t, err)
		var doc struct {
			Elements []struct {
				Type   string  `json:"type"`
				Text   string  `json:"text"`
				X      float64 `json:"x"`
				Y      float64 `json:"y"`
				Height float64 `json:"height"`
			} `json:"elements"`
		}
		require.NoError(t, json.Unmarshal(out, &doc))
		found := false
		for _, e := range doc.Elements {
			if e.Type == "text" && e.Text == title {
				found = true
				assert.InDelta(t, x, e.X, 0.01, "x")
				assert.InDelta(t, y, e.Y+e.Height/2, 0.01, "y: its middle TitleMid below the top side")
			}
		}
		assert.True(t, found, "the title's text element")
	})
	t.Run("text", func(t *testing.T) {
		const title = "Backend services and workers"
		spec := specOf(title)
		tg, err := LayoutGraphForFormat(ctx, spec, schema.ParseFlow, "text", nil)
		require.NoError(t, err)
		tgr := tg.Groups[0]
		require.False(t, tgr.LabelBlocked, "the title is clear of the wire")
		inset := layered.TextConfig(model.Down).TitleInset * model.TextCellW
		require.InDelta(t, tgr.Width-inset-tgr.LabelWidth, tgr.LabelOffset, 1e-6, "the right slot, TitleInset from the right side")
		res, _, _, err := renderFlowText(ctx, spec, nil)
		require.NoError(t, err)
		lines := strings.Split(res.Art, "\n")
		row, col := int(tgr.Y/model.TextCellH)-res.TopRow, int((tgr.X+tgr.LabelOffset)/model.TextCellW)
		require.Less(t, row, len(lines))
		got := []rune(lines[row])
		require.GreaterOrEqual(t, len(got), col+len([]rune(title)), "the frame's top row reaches the title")
		assert.Equal(t, title, string(got[col:col+len([]rune(title))]), "the title on the frame's top row, from LabelOffset")
	})
}
