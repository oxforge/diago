package pipeline

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePrevious_Errors(t *testing.T) {
	ctx := context.Background()
	cases := map[string][]byte{
		"garbage":          []byte("hello"),
		"svg without meta": []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		"wrong version":    []byte(`{"version":7,"scopes":{},"reversed":[]}`),
		"sequence spec":    []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"}],"interactions":[]}`),
		"invalid spec":     []byte(`{"type":"flow","nodes":[{"id":"","label":""}],"edges":[]}`),
		// a carrier's held labels of the wrong JSON type (C18, held)
		"held not an object":    []byte(`{"version":1,"scopes":{},"reversed":[],"held":"label"}`),
		"held entry not a list": []byte(`{"version":1,"scopes":{},"reversed":[],"held":{"a->b#0":"label"}}`),
		"held name not a text":  []byte(`{"version":1,"scopes":{},"reversed":[],"held":{"a->b#0":[1]}}`),
	}
	svg, err := RenderWithOptions(ctx, []byte(hemmedSpec), Options{})
	require.NoError(t, err)
	require.Regexp(t, heldField, string(svg))
	cases["svg with held a list"] = heldField.ReplaceAll(svg, []byte(`,&quot;held&quot;:[&quot;label&quot;]`))
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParsePrevious(ctx, data, "flow", "", "")
			var ve schema.ValidationErrors
			require.True(t, errors.As(err, &ve), "want ValidationErrors, got %v", err)
			assert.Equal(t, "previous", ve[0].Field)
			if strings.Contains(name, "held") {
				assert.Contains(t, ve[0].Message, "LayoutHints.held", "the held field is the one refused")
			}
		})
	}
	ok := `{"version":1,"scopes":{},"reversed":[],"held":{"a->b#0":["label"]}}`
	h, err := ParsePrevious(ctx, []byte(ok), "flow", "", "")
	require.NoError(t, err, "the control: held labels of the right types")
	assert.Equal(t, map[string][]string{"a->b#0": {model.HeldLabel}}, h.Held)
}

// TestParsePrevious_ASequenceRender: a sequence render discards its
// previous, so ParsePrevious only checks the file's kind for it: an SVG,
// a carrier or a valid sequence spec; anything else, a spec of another
// type or an invalid sequence spec, is an error on field "previous".
func TestParsePrevious_ASequenceRender(t *testing.T) {
	ctx := context.Background()
	seq := `{"type":"sequence","actors":[{"id":"a","label":"A"}],"interactions":[]}`
	for name, data := range map[string]string{
		"sequence spec":    seq,
		"svg without meta": `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		"carrier":          `{"version":1,"scopes":{},"reversed":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h, err := ParsePrevious(ctx, []byte(data), "sequence", "", "")
			require.NoError(t, err)
			assert.NotNil(t, h)
		})
	}
	for name, data := range map[string]string{
		"garbage":          "hello",
		"flow spec":        `{"type":"flow","nodes":[{"id":"a","label":"A"}],"edges":[]}`,
		"invalid sequence": `{"type":"sequence","actors":[]}`,
		"wrong version":    `{"version":7,"scopes":{},"reversed":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParsePrevious(ctx, []byte(data), "sequence", "", "")
			var ve schema.ValidationErrors
			require.True(t, errors.As(err, &ve), "want ValidationErrors, got %v", err)
			assert.Equal(t, "previous", ve[0].Field)
		})
	}
}

// flatByProfileSpec has a flat edge, e6 (edges[6]), that the screen
// layout ranks and the text layout routes (S9, Flat edges).
const flatByProfileSpec = `{"type":"flow","direction":"DOWN","nodes":[{"id":"start","label":"Start","shape":"circle"},` +
	`{"id":"d1","label":"Valid?","shape":"diamond"},{"id":"d2","label":"Cached?","shape":"diamond"},{"id":"ok","label":"Serve"},` +
	`{"id":"err","label":"Reject"},{"id":"fetch","label":"Fetch"},{"id":"stop","label":"Stop","shape":"circle"}],` +
	`"edges":[{"from":"start","to":"d1","id":"e0"},{"from":"d1","to":"d2","label":"yes","id":"e1"},` +
	`{"from":"d1","to":"err","label":"no","id":"e2"},{"from":"d2","to":"ok","label":"yes","id":"e3"},` +
	`{"from":"d2","to":"fetch","label":"no","id":"e4"},{"from":"ok","to":"stop","id":"e5"},` +
	`{"from":"d1","to":"d2","label":"retry","flat":true,"id":"e6"},{"from":"err","to":"fetch","flat":true,"id":"e7"}]}`

// flatByThemeSpec has a flat edge, edges[0], that the default theme's
// screen layout ranks, n3 between its ends, and the sketch theme's routes
// as a Z past n3: the two themes' layouts differ only in their fonts'
// widths, which size diamond n1 differently.
const flatByThemeSpec = `{"type":"flow","direction":"DOWN","nodes":[{"id":"n1","label":"Node 1 long name","shape":"diamond"},` +
	`{"id":"n3","label":"Node 3","shape":"rounded"},{"id":"n8","label":"Node 8","shape":"hexagon"}],` +
	`"edges":[{"from":"n1","to":"n8","flat":true}],"ignore":["isolated-node"]}`

// rankedAdvisories are advs' flat-edge-ranked findings.
func rankedAdvisories(advs []schema.Advisory) []schema.Advisory {
	var out []schema.Advisory
	for _, a := range advs {
		if a.Rule == schema.RuleFlatEdgeRanked {
			out = append(out, a)
		}
	}
	return out
}

// TestParsePrevious_ASpecLaysOutAsTheRenderDoes: a previous spec is laid
// out as the render anchored on it lays out its own spec (S13): under the
// text profile for a text render, else under the screen profile of the
// render's theme. So its carrier is the fresh render's own, and a render
// anchored on its own spec draws what the fresh render draws, with the
// fallbacks that layout has and no other: in text none, though the screen
// layout ranks e6; under sketch none, though the default theme's ranks
// edges[0]; on screen e6's, kept.
func TestParsePrevious_ASpecLaysOutAsTheRenderDoes(t *testing.T) {
	kept := []schema.Advisory{{Rule: schema.RuleFlatEdgeRanked, Field: "edges[6]",
		Message: "kept as an ordinary edge from the previous layout (-previous); a render without it tries a side route again"}}
	for _, tt := range []struct {
		name, spec, format, theme string
		otherRanks                string // the field a layout in another profile or theme ranks
		want                      []schema.Advisory
	}{
		{"text", flatByProfileSpec, "text", "", "edges[6]", nil},
		{"sketch", flatByThemeSpec, "svg", "sketch", "edges[0]", nil},
		{"screen", flatByProfileSpec, "svg", "", "", kept},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			spec := []byte(tt.spec)
			if tt.otherRanks != "" {
				var advs []schema.Advisory
				_, err := RenderWithOptions(ctx, spec, Options{Advisories: &advs})
				require.NoError(t, err)
				require.Len(t, rankedAdvisories(advs), 1, "the default screen layout ranks a flat edge")
				require.Equal(t, tt.otherRanks, rankedAdvisories(advs)[0].Field)
			}
			var own model.LayoutHints
			var freshAdvs []schema.Advisory
			fresh, err := RenderWithOptions(ctx, spec, Options{Format: tt.format, Theme: tt.theme, LayoutHints: &own, Advisories: &freshAdvs})
			require.NoError(t, err)

			previous, err := ParsePrevious(ctx, spec, "flow", tt.format, tt.theme)
			require.NoError(t, err)
			assert.Equal(t, &own, previous, "the previous spec's carrier is the render's own layout's")
			var advs []schema.Advisory
			anchored, err := RenderWithOptions(ctx, spec, Options{Format: tt.format, Theme: tt.theme, Previous: previous, Advisories: &advs})
			require.NoError(t, err)
			assert.Equal(t, string(fresh), string(anchored), "anchored on its own spec, the render is the fresh one")
			assert.Equal(t, tt.want, rankedAdvisories(advs))
			assert.Len(t, rankedAdvisories(freshAdvs), len(tt.want), "the fresh render ranks the same edges")
		})
	}
}

// TestRenderWithOptions_PreviousData: a -previous file given as
// PreviousData anchors the render as the carrier ParsePrevious makes of it
// does, and is parsed only once the spec is checked: a spec with a field
// error reports that error, whatever the file, and an empty file is a
// -previous all the same.
func TestRenderWithOptions_PreviousData(t *testing.T) {
	ctx := context.Background()
	spec := []byte(flatByProfileSpec)
	previous, err := ParsePrevious(ctx, spec, "flow", "svg", "default")
	require.NoError(t, err)
	var wantAdvs, advs []schema.Advisory
	want, err := RenderWithOptions(ctx, spec, Options{Previous: previous, Advisories: &wantAdvs})
	require.NoError(t, err)
	got, err := RenderWithOptions(ctx, spec, Options{PreviousData: spec, Advisories: &advs})
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	assert.Equal(t, wantAdvs, advs, "anchored as with Previous, e6 kept")

	badField := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A","shape":"octagon"}],"edges":[]}`)
	for _, data := range [][]byte{[]byte("nope"), {}} {
		var ve schema.ValidationErrors
		_, err = RenderWithOptions(ctx, badField, Options{PreviousData: data})
		require.True(t, errors.As(err, &ve), "want ValidationErrors, got %v", err)
		assert.Equal(t, "nodes[0].shape", ve[0].Field)
		_, err = RenderWithOptions(ctx, spec, Options{PreviousData: data})
		require.True(t, errors.As(err, &ve), "want ValidationErrors, got %v", err)
		assert.Equal(t, "previous", ve[0].Field)
	}
}

// hemmedSpec has a label that finds no clear spot beside its straight
// wire under RIGHT, shorter than the label along the flow, so its layout
// runs again keeping room for it and keeps that run (S8, Label room).
const hemmedSpec = `{"type":"flow","direction":"RIGHT","nodes":[{"id":"svc","label":"Order Service"},
{"id":"db","label":"Orders DB","shape":"cylinder"},{"id":"cache","label":"Cache","shape":"cylinder"},{"id":"audit","label":"Audit Log"}],
"edges":[{"from":"svc","to":"db"},{"from":"svc","to":"cache","label":"async refresh"},{"from":"svc","to":"audit"}]}`

// heldField is the carrier's held labels as an SVG's metadata writes them.
var heldField = regexp.MustCompile(`,&quot;held&quot;:\{[^}]*\}`)

// TestRenderWithOptions_AnSVGHoldsTheLabelRoomItKept pins C18's held and
// S13 (Label room) through the SVG: the SVG of a layout whose label room
// kept its second run names the label it kept room for in its carrier,
// and a render anchored on it reproduces it byte for byte (C18.1). The
// same SVG without the field, as written before it existed, anchors as a
// carrier that held nothing: no held label is read, the second run is
// compared with the first and wins, as on the fresh render, so the render
// is the SVG the field was stripped from. A text render anchored on the SVG ignores the
// held label: the label room is screen-only, so the text art is the one
// anchored on the SVG without it.
func TestRenderWithOptions_AnSVGHoldsTheLabelRoomItKept(t *testing.T) {
	spec := []byte(hemmedSpec)
	svg, err := RenderWithOptions(context.Background(), spec, Options{})
	require.NoError(t, err)
	carrier, err := ParsePrevious(context.Background(), svg, "flow", "svg", "")
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"svc->cache#0": {model.HeldLabel}}, carrier.Held)
	again, err := RenderWithOptions(context.Background(), spec, Options{PreviousData: svg})
	require.NoError(t, err)
	assert.Equal(t, string(svg), string(again), "C18.1: anchored on its own SVG, the render reproduces")

	old := heldField.ReplaceAll(svg, nil)
	require.NotEqual(t, string(svg), string(old), "the field is stripped")
	t.Run("an SVG without held labels", func(t *testing.T) {
		ctx, log := layoutdbgtest.Capture()
		onOld, err := RenderWithOptions(ctx, spec, Options{PreviousData: old})
		require.NoError(t, err)
		assert.Equal(t, string(svg), string(onOld), "anchored as before: the second run wins on its measures, as fresh, and holds the label again")
		var kept []map[string]any
		for _, r := range layoutdbgtest.Records(t, log) {
			assert.NotEqual(t, "previous_held", r["decision"], "no held label to read")
			if r["decision"] == "label_room" {
				assert.Nil(t, r["held"], "no room kept for a held label")
			}
			if r["decision"] == "label_room_kept" {
				kept = append(kept, r)
			}
		}
		require.Len(t, kept, 1)
		assert.EqualValues(t, 0, kept[0]["held"], "the second run is compared with the first")
	})
	t.Run("a text render ignores held labels", func(t *testing.T) {
		ctx, log := layoutdbgtest.Capture()
		text, err := RenderWithOptions(ctx, spec, Options{Format: "text", PreviousData: svg})
		require.NoError(t, err)
		for _, r := range layoutdbgtest.Records(t, log) {
			assert.NotEqual(t, "previous_held", r["decision"])
		}
		without, err := RenderWithOptions(context.Background(), spec, Options{Format: "text", PreviousData: old})
		require.NoError(t, err)
		assert.Equal(t, string(without), string(text))
	})
}
