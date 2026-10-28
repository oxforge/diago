package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/schema"
	"github.com/oxforge/diago/internal/theme"
)

// example reads the fixture name under testdata/.
func example(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return b
}

func TestRenderDiff_SVGStatuses(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "flow-shop-v1.json"), example(t, "flow-shop-v2.json"), DiffOptions{})
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, `<g id="node-search" class="added">`)
	assert.Contains(t, s, `<g id="node-notify" class="removed">`)
	assert.Contains(t, s, `<g id="node-app" class="changed">`)
	assert.Contains(t, s, `<g id="node-browser" class="dimmed">`)
	assert.Contains(t, s, `<g id="edge-app-notify" class="removed">`)
	assert.Contains(t, s, `<g id="edge-app-search" class="added">`)
	assert.Contains(t, s, `url(#diago-arrow-added)`)
	assert.Contains(t, s, ".dimmed { opacity: 0.5; }")
	assert.NotContains(t, s, `<metadata`, "diff SVGs carry no anchoring carrier (they are not a render to anchor on)")
	assert.Contains(t, s, `<g id="changes">`)
	assert.Contains(t, s, "changed: node App Service: label &quot;App Server&quot; → &quot;App Service&quot;")
}

func TestRenderDiff_TextPrefixesAndLegend(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "flow-shop-v1.json"), example(t, "flow-shop-v2.json"), DiffOptions{Format: "text"})
	require.NoError(t, err)
	s := string(out)
	// The text profile wraps a node label across the lines of its box, so a
	// stamped label shows as its prefix plus the first wrapped word
	// ("+ Search" / "Index"); the prefix is what the stamping guarantees.
	assert.Contains(t, s, "+ Search")
	assert.Contains(t, s, "- Notifier")
	assert.Contains(t, s, "~ App")
	art, legend, found := strings.Cut(s, "\n\n")
	require.True(t, found, "a blank line separates art and legend")
	assert.NotContains(t, art, "added:")
	assert.Equal(t, []string{
		"added: node Search Index",
		"added: node Event Bus",
		"added: node Billing Worker",
		"added: node Ledger",
		"added: edge App Service -> Search Index",
		"added: edge App Service -> Event Bus",
		"added: edge Event Bus -> Billing Worker",
		"added: edge Billing Worker -> Ledger",
		"removed: node Notifier",
		"removed: edge App Server -> Notifier",
		`changed: node App Service: label "App Server" → "App Service"`,
	}, strings.Split(strings.TrimRight(legend, "\n"), "\n"))
}

func TestRenderDiff_IdenticalHasNoLegend(t *testing.T) {
	v1 := example(t, "flow-shop-v1.json")
	out, err := RenderDiff(context.Background(), v1, v1, DiffOptions{Format: "text"})
	require.NoError(t, err)
	assert.NotContains(t, string(out), "\n\nadded")
	assert.NotContains(t, string(out), "+ ")
	svgOut, err := RenderDiff(context.Background(), v1, v1, DiffOptions{})
	require.NoError(t, err)
	assert.Contains(t, string(svgOut), `class="dimmed"`)
	assert.NotContains(t, string(svgOut), `class="added"`)
}

func TestRenderDiff_Errors(t *testing.T) {
	v1 := example(t, "flow-shop-v1.json")
	seq := example(t, "sequence-relay.json")
	cases := []struct {
		name            string
		before, after   []byte
		opts            DiffOptions
		field, contains string
	}{
		{"mixed types", v1, seq, DiffOptions{}, "after.type", "must match"},
		{"invalid after", v1, []byte(`{"type":"flow","nodes":[{"id":"","label":""}],"edges":[]}`), DiffOptions{}, "after.nodes[0].id", ""},
		{"invalid before", []byte(`{"type":"flow","nodes":[{"id":"a","label":"A","shape":"octagon"}],"edges":[]}`), v1, DiffOptions{}, "before.nodes[0].shape", ""},
		{"invalid JSON before", []byte(`{not json`), v1, DiffOptions{}, "before", "invalid JSON"},
		{"invalid JSON after", v1, []byte(`{not json`), DiffOptions{}, "after", "invalid JSON"},
		{"unknown type before", []byte(`{"type":"gantt"}`), v1, DiffOptions{}, "before.type", "unknown diagram type"},
		{"unknown type after", v1, []byte(`{"type":"gantt"}`), DiffOptions{}, "after.type", "unknown diagram type"},
		{"invalid class before", []byte(`{"type":"class","classes":[{"id":"a","label":"A"}],"relations":[{"from":"a","to":"zz"}]}`), []byte(`{"type":"class","classes":[{"id":"a","label":"A"}]}`), DiffOptions{}, "before.relations[0].to", "unknown"},
		{"invalid class after", []byte(`{"type":"class","classes":[{"id":"a","label":"A"}]}`), []byte(`{"type":"class","classes":[{"id":"a","label":"A"}],"relations":[{"from":"a","to":"zz"}]}`), DiffOptions{}, "after.relations[0].to", "unknown"},
		{"invalid before sequence", []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"}],"interactions":[{"from":"a","to":"zz"}]}`), seq, DiffOptions{}, "before.interactions[0].to", "unknown actor"},
		{"invalid after sequence", seq, []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"}],"interactions":[{"from":"a","to":"zz"}]}`), DiffOptions{}, "after.interactions[0].to", "unknown actor"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RenderDiff(context.Background(), tc.before, tc.after, tc.opts)
			var ve schema.ValidationErrors
			require.True(t, errors.As(err, &ve), "want ValidationErrors, got %v", err)
			found := false
			for _, e := range ve {
				if e.Field == tc.field && strings.Contains(e.Message, tc.contains) {
					found = true
				}
			}
			assert.True(t, found, "want field %q containing %q in %v", tc.field, tc.contains, ve)
		})
	}

	_, err := RenderDiff(context.Background(), v1, v1, DiffOptions{Format: "bogus"})
	require.ErrorContains(t, err, `unsupported format "bogus": want svg, png, text, drawio, or excalidraw`)
	var ve schema.ValidationErrors
	assert.False(t, errors.As(err, &ve), "an unsupported format is a usage error, not the spec's")
}

// TestRenderDiff_SpecTheme: a diff uses the Theme option when set, else the
// after spec's theme field, else default; the before spec's field is not
// read. A theme the after spec names that does not load is a validation
// error on after.theme, in text art too.
func TestRenderDiff_SpecTheme(t *testing.T) {
	ctx := context.Background()
	v1, v2 := example(t, "flow-shop-v1.json"), example(t, "flow-shop-v2.json")
	withTheme := func(spec []byte, theme string) []byte {
		return []byte(strings.Replace(string(spec), "{", `{"theme":"`+theme+`",`, 1))
	}
	render := func(before, after []byte, theme string) string {
		t.Helper()
		out, err := RenderDiff(ctx, before, after, DiffOptions{Theme: theme})
		require.NoError(t, err)
		return string(out)
	}
	midnight := render(v1, v2, "midnight")
	assert.NotEqual(t, render(v1, v2, ""), midnight, "the two themes draw differently")
	assert.Equal(t, midnight, render(v1, withTheme(v2, "midnight"), ""), "the after spec's field")
	assert.Equal(t, render(v1, v2, ""), render(withTheme(v1, "midnight"), v2, ""), "not the before spec's")
	assert.Equal(t, render(v1, v2, "dark"), render(v1, withTheme(v2, "midnight"), "dark"), "the option over the field")

	_, err := RenderDiff(ctx, v1, withTheme(v2, "nope"), DiffOptions{})
	var ve schema.ValidationErrors
	require.ErrorAs(t, err, &ve)
	require.Len(t, ve, 1)
	assert.Equal(t, "after.theme", ve[0].Field)
	_, err = RenderDiff(ctx, v1, withTheme(v2, "nope"), DiffOptions{Format: "text"})
	require.ErrorAs(t, err, &ve, "text art takes no theme, but the name must load")
	assert.Equal(t, "after.theme", ve[0].Field)
}

// The union layout's property: removed elements take real space, so no
// removed node overlaps any other node.
func TestRenderDiff_NoRemovedNodeOverlaps(t *testing.T) {
	pairs := [][2]string{{"flow-shop-v1.json", "flow-shop-v2.json"}, {"flow-shop-v2.json", "flow-shop-v3.json"}, {"flow-shop-v3.json", "flow-shop-v1.json"}}
	for _, p := range pairs {
		for _, text := range []bool{false, true} {
			in, err := parseDiffInputs(example(t, p[0]), example(t, p[1]))
			require.NoError(t, err)
			require.Equal(t, "flow", in.kind)
			u := diff.BuildUnion(in.flowBefore, in.flowAfter)
			th, _ := resolveTheme("default")
			pg, _, err := layoutFlowDiff(context.Background(), u, in.flowBefore, in.flowAfter, th, text)
			require.NoError(t, err)
			for _, a := range pg.Nodes {
				if u.Nodes[a.ID] != diff.Removed {
					continue
				}
				for _, b := range pg.Nodes {
					if a.ID == b.ID {
						continue
					}
					overlap := a.X-a.Width/2 < b.X+b.Width/2 && b.X-b.Width/2 < a.X+a.Width/2 &&
						a.Y-a.Height/2 < b.Y+b.Height/2 && b.Y-b.Height/2 < a.Y+a.Height/2
					assert.False(t, overlap, "%s: removed %s overlaps %s (text=%v)", p, a.ID, b.ID, text)
				}
			}
		}
	}
}

func TestRenderDiff_SequenceSVGStatuses(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "sequence-checkout-v1.json"), example(t, "sequence-checkout-v2.json"), DiffOptions{})
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, `<g id="actor-ledger" class="added">`)
	assert.Contains(t, s, `<g id="lifeline-ledger" class="added">`)
	assert.Contains(t, s, `<g id="actor-shopper" class="dimmed">`)
	assert.Contains(t, s, `<g id="interaction-0" class="changed">`)
	assert.Contains(t, s, `<g id="interaction-5" class="added">`)
	assert.Contains(t, s, `<g id="interaction-1" class="dimmed">`)
	assert.Contains(t, s, `<g id="fragment-0" class="changed">`)
	assert.Contains(t, s, `<g id="fragment-0-section-0">`)
	assert.Contains(t, s, `<g id="fragment-0-section-2" class="added">`)
	assert.Contains(t, s, `url(#diago-arrow-open-added)`)
	assert.Contains(t, s, `url(#diago-arrow-changed)`)
	assert.Contains(t, s, ".added line {")
	assert.NotContains(t, s, "<metadata")
	assert.Contains(t, s, "changed: message Shopper -&gt; Storefront: label &quot;checkout&quot; → &quot;confirm checkout&quot;")

	// Reversed: v2 -> v1 pins the removed actor, message and section.
	out, err = RenderDiff(context.Background(), example(t, "sequence-checkout-v2.json"), example(t, "sequence-checkout-v1.json"), DiffOptions{})
	require.NoError(t, err)
	s = string(out)
	assert.Contains(t, s, `<g id="actor-ledger" class="removed">`)
	assert.Contains(t, s, `<g id="lifeline-ledger" class="removed">`)
	assert.Contains(t, s, `<g id="interaction-5" class="removed">`)
	assert.Contains(t, s, `<g id="fragment-0-section-2" class="removed">`)
	assert.Contains(t, s, "url(#diago-arrow-open-removed)", "a removed async message takes the removed open marker")
}

func TestRenderDiff_SequenceTextPrefixesAndLegend(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "sequence-checkout-v1.json"), example(t, "sequence-checkout-v2.json"), DiffOptions{Format: "text"})
	require.NoError(t, err)
	s := string(out)
	for _, want := range []string{"+ Ledger", "~ confirm checkout", "+ record sale", "+ card on hold", "[~ approved]", "[+ flagged]", "[refused]"} {
		assert.Contains(t, s, want)
	}
	art, legend, found := strings.Cut(s, "\n\n")
	require.True(t, found)
	assert.NotContains(t, art, "added:")
	assert.Equal(t, []string{
		"added: actor Ledger",
		`added: message Storefront -> Ledger "record sale"`,
		`added: message Payment API -> Storefront "flagged"`,
		`added: message Storefront -> Shopper "card on hold"`,
		"added: section [flagged] of alt",
		`changed: message Shopper -> Storefront: label "checkout" → "confirm checkout"`,
	}, strings.Split(strings.TrimRight(legend, "\n"), "\n"))
}

// noteDiffBefore and noteDiffAfter differ in three notes, every other
// step the same: the note right of Server changes its text (interaction
// 1), a note over Client is removed (2) and a note left of Queue added
// (3).
const (
	noteDiffBefore = `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"},{"id":"q","label":"Queue"}],
 "interactions":[{"from":"c","to":"s","label":"submit"},{"note":"checks cache","actors":["s"],"place":"right"},
  {"note":"waits","actors":["c"]},{"from":"s","to":"q","label":"enqueue"}]}`
	noteDiffAfter = `{"type":"sequence","actors":[{"id":"c","label":"Client"},{"id":"s","label":"Server"},{"id":"q","label":"Queue"}],
 "interactions":[{"from":"c","to":"s","label":"submit"},{"note":"checks the cache","actors":["s"],"place":"right"},
  {"note":"queued","actors":["q"],"place":"left"},{"from":"s","to":"q","label":"enqueue"}]}`
)

// SQ3: a diff carries each note's status by its union index into every
// format: the SVG classes its note group, the text art stamps its text and
// dashes the removed note's box, the exports paint its cell, and every
// change list words it. The control: the unchanged messages stay dimmed.
func TestRenderDiff_SequenceNotes(t *testing.T) {
	render := func(format string) string {
		t.Helper()
		out, err := RenderDiff(context.Background(), []byte(noteDiffBefore), []byte(noteDiffAfter), DiffOptions{Format: format})
		require.NoError(t, err)
		return string(out)
	}
	legend := []string{
		`added: note left of Queue "queued"`,
		`removed: note over Client "waits"`,
		`changed: note right of Server: note "checks cache" → "checks the cache"`,
	}

	t.Run("svg", func(t *testing.T) {
		s := render("svg")
		assert.Contains(t, s, `<g id="interaction-0" class="dimmed">`, "the control")
		assert.Contains(t, s, `<g id="interaction-1" class="changed">`)
		assert.Contains(t, s, `<g id="interaction-2" class="removed">`)
		assert.Contains(t, s, `<g id="interaction-3" class="added">`)
		assert.Contains(t, s, `<g id="interaction-4" class="dimmed">`, "the control")
		for _, l := range legend {
			assert.Contains(t, s, strings.ReplaceAll(l, `"`, "&quot;"))
		}
	})
	t.Run("text", func(t *testing.T) {
		art, foot, found := strings.Cut(render("text"), "\n\n")
		require.True(t, found)
		for _, want := range []string{"~ checks the cache", "- waits", "+ queued"} {
			assert.Contains(t, art, want)
		}
		assert.Equal(t, legend, strings.Split(strings.TrimRight(foot, "\n"), "\n"))
		var removed string
		for _, row := range strings.Split(art, "\n") {
			if strings.Contains(row, "- waits") {
				removed = row
			}
		}
		assert.Contains(t, removed, "╎", "the removed note's sides are dashed: %q", removed)
	})
	th, err := resolveTheme("default")
	require.NoError(t, err)
	stroke := map[int]string{1: th.Diff.Changed, 2: th.Diff.Removed, 3: th.Diff.Added}
	t.Run("drawio", func(t *testing.T) {
		s := render("drawio")
		for i, want := range stroke {
			cell := cellStyle(t, s, "note#"+strconv.Itoa(i))
			assert.Contains(t, cell, "shape=note;")
			assert.Contains(t, cell, "strokeColor="+want+";", "note#%d", i)
		}
		assert.Contains(t, s, `value="checks the cache"`)
	})
	t.Run("excalidraw", func(t *testing.T) {
		var doc struct {
			Elements []struct {
				ID, Type, Text, StrokeColor string
			} `json:"elements"`
		}
		require.NoError(t, json.Unmarshal([]byte(render("excalidraw")), &doc))
		got := map[string]string{}
		for _, el := range doc.Elements {
			got[el.ID] = el.Type + " " + el.StrokeColor + " " + el.Text
		}
		for i, want := range stroke {
			id := "note#" + strconv.Itoa(i)
			assert.Equal(t, "rectangle "+want+" ", got[id], id)
		}
		assert.Equal(t, "text "+th.Diff.Changed+" checks the cache", got["note#1/text"])
	})
}

// cellStyle is the style of the draw.io cell id in an exported file.
func cellStyle(t *testing.T, file, id string) string {
	t.Helper()
	_, rest, found := strings.Cut(file, `id="`+id+`"`)
	require.True(t, found, "no cell %s", id)
	_, rest, found = strings.Cut(rest, `style="`)
	require.True(t, found, "cell %s has no style", id)
	style, _, _ := strings.Cut(rest, `"`)
	return style
}

func TestRenderDiff_SequenceIdenticalHasNoLegend(t *testing.T) {
	v1 := example(t, "sequence-checkout-v1.json")
	out, err := RenderDiff(context.Background(), v1, v1, DiffOptions{Format: "text"})
	require.NoError(t, err)
	assert.NotContains(t, string(out), "\n\nadded")
	assert.NotContains(t, string(out), "+ ")
	svgOut, err := RenderDiff(context.Background(), v1, v1, DiffOptions{})
	require.NoError(t, err)
	assert.Contains(t, string(svgOut), `class="dimmed"`)
	assert.NotContains(t, string(svgOut), `class="added"`)
}

func TestRenderDiff_ClassSVGStatuses(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "class-library.json"), example(t, "class-library-v2.json"), DiffOptions{})
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, `<g id="node-hold"><g class="added">`)
	assert.Contains(t, s, `url(#diago-uml-diamond-added)`, "the added aggregation carries a status-coloured adornment")
	assert.Contains(t, s, "text.member.removed { fill: #e03131; text-decoration: line-through; }")
	assert.NotContains(t, s, `<metadata`, "diff SVGs carry no anchoring carrier")
	assert.Contains(t, s, `<g id="changes">`)

	assert.Contains(t, nodeGroup(t, s, "fine"), `class="member removed"`)
	assert.Contains(t, nodeGroup(t, s, "copy"), `class="member changed"`)
	hold := nodeGroup(t, s, "hold")
	assert.Contains(t, hold, `class="members"`)
	assert.Contains(t, hold, `class="member added"`)
	assert.NotContains(t, hold, `class="member removed"`)
}

// nodeGroup returns the <g id="node-<id>"> subtree of an SVG.
func nodeGroup(t *testing.T, svg, id string) string {
	t.Helper()
	_, rest, found := strings.Cut(svg, `<g id="node-`+id+`">`)
	require.True(t, found, "node-%s not found", id)
	end := strings.Index(rest, `<g id="node-`)
	if end < 0 {
		end = len(rest)
	}
	return rest[:end]
}

func TestRenderDiff_ClassTextMarksAndFooter(t *testing.T) {
	out, err := RenderDiff(context.Background(), example(t, "class-library.json"), example(t, "class-library-v2.json"), DiffOptions{Format: "text"})
	require.NoError(t, err)
	s := string(out)
	art, legend, found := strings.Cut(s, "\n\n")
	require.True(t, found, "a blank line separates art and legend")
	assert.Contains(t, art, "- - amount: Money", "a removed member keeps its line with a removed column")
	assert.Contains(t, art, "~ + fee: Money", "a changed member shows the after side with a changed column")
	assert.Contains(t, art, "  - id: string", "an unchanged member gets a blank column")
	assert.Contains(t, art, "+ Hold")
	assert.Equal(t, []string{
		"added: class Hold",
		"added: relation Loan -> Hold",
		`changed: relation Member -> LibraryCard: to_card "1..*" → "0..*"`,
		"changed: class BookCopy, changed attribute + fee: Money",
		"changed: class Fine, removed attribute - amount: Money",
	}, strings.Split(strings.TrimRight(legend, "\n"), "\n"))
}

// A text diff writes an element's label after its status prefix; a
// zero-width rune that opens the label is dropped there, never put on the
// prefix's blank. The check reads the art, above the change list.
func TestRenderDiff_TextDropsALeadingMarkAfterTheStatusPrefix(t *testing.T) {
	const mark = "\u0301"
	t.Run("flow", func(t *testing.T) {
		before := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"}],"groups":[{"id":"g","label":"G","contains":["a"]}]}`)
		after := []byte(`{"type":"flow","nodes":[{"id":"a","label":"A"},{"id":"b","label":"` + mark + `db"}],` +
			`"edges":[{"from":"a","to":"b"}],"groups":[{"id":"g","label":"G","contains":["a"]},{"id":"h","label":"` + mark + `store","contains":["b"]}]}`)
		out, err := RenderDiff(context.Background(), before, after, DiffOptions{Format: "text"})
		require.NoError(t, err)
		art, _, _ := strings.Cut(string(out), "\n\n")
		assert.Contains(t, art, "+ db", art)
		assert.Contains(t, art, "+ store", art)
		assert.NotContains(t, art, mark)
	})
	t.Run("sequence", func(t *testing.T) {
		before := []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[{"from":"a","to":"b","label":"hi"}]}`)
		after := []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"` + mark + `svc"}],` +
			`"interactions":[{"from":"a","to":"b","label":"hi"},{"from":"b","to":"c","label":"` + mark + `call"},` +
			`{"note":"` + mark + `waits","actors":["a"]}],` +
			`"fragments":[{"type":"opt","over":["b","c"],"sections":[{"label":"` + mark + `ok","start":1,"end":1}]}]}`)
		out, err := RenderDiff(context.Background(), before, after, DiffOptions{Format: "text"})
		require.NoError(t, err)
		art, _, _ := strings.Cut(string(out), "\n\n")
		assert.Contains(t, art, "+ svc", art)
		assert.Contains(t, art, "+ call", art)
		assert.Contains(t, art, "[+ ok]", art)
		assert.Contains(t, art, "+ waits", art)
		assert.NotContains(t, art, mark)
	})
}

// withoutTitle returns spec without its top-level title line.
func withoutTitle(t *testing.T, spec []byte) []byte {
	t.Helper()
	var out []string
	for _, l := range strings.Split(string(spec), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), `"title"`) {
			out = append(out, l)
		}
	}
	require.NotEqual(t, len(out), len(strings.Split(string(spec), "\n")), "the spec had a title")
	return []byte(strings.Join(out, "\n"))
}

// The diff draws the after spec's title and never the before one's, in
// every format and every diagram type. Each before title is a prefix of
// its after title, so the titled run may hold it only inside the after
// one.
func TestRenderDiff_TitleIsTheAfterOne(t *testing.T) {
	pairs := []struct{ kind, beforeTitle, afterTitle string }{
		{"flow", "Pipeline", "Pipeline v2"},
		{"sequence", "Checkout", "Checkout v2"},
		{"class", "Catalog", "Catalog v2"},
	}
	for _, p := range pairs {
		before, after := example(t, "diff-title-"+p.kind+"-v1.json"), example(t, "diff-title-"+p.kind+"-v2.json")
		for _, format := range []string{"svg", "text", "drawio", "excalidraw"} {
			t.Run(p.kind+"/"+format, func(t *testing.T) {
				run := func(b, a []byte) string {
					out, err := RenderDiff(context.Background(), b, a, DiffOptions{Format: format})
					require.NoError(t, err)
					return string(out)
				}
				// The diff draws the after title, and the render of after
				// is the control that draws it in this format.
				plain, err := RenderWithOptions(context.Background(), after, Options{Format: format})
				require.NoError(t, err)
				require.Contains(t, string(plain), p.afterTitle)
				got := run(before, after)
				assert.Contains(t, got, p.afterTitle)
				// The before title is never drawn: it shows only as the
				// after title's prefix.
				assert.Equal(t, strings.Count(got, p.afterTitle), strings.Count(got, p.beforeTitle), "before title")
				if format == "text" {
					rows := strings.SplitN(got, "\n", 3)
					require.GreaterOrEqual(t, len(rows), 2, got)
					assert.Contains(t, rows[0]+rows[1], p.afterTitle, "first rows")
				}
				// Asymmetric: an untitled after has no title, though before has one.
				untitled := run(before, withoutTitle(t, after))
				assert.NotContains(t, untitled, p.beforeTitle, "no title when after has none")
				// And a titled after has it, though before has none.
				assert.Contains(t, run(withoutTitle(t, before), after), p.afterTitle)
			})
		}
	}
}

// svgHeight is the height attribute of an SVG document's root element.
func svgHeight(t *testing.T, svg string) float64 {
	t.Helper()
	_, root, ok := strings.Cut(svg, "<svg ")
	require.True(t, ok, "an svg root")
	_, rest, ok := strings.Cut(root, ` height="`)
	require.True(t, ok, "a root height")
	v, _, _ := strings.Cut(rest, `"`)
	h, err := strconv.ParseFloat(v, 64)
	require.NoError(t, err)
	return h
}

// An untitled diff draws no title band: in SVG it is shorter than the
// same diff with the after title by exactly the band, and in text its
// first row is the art. It renders the same on every run.
func TestRenderDiff_AnUntitledDiffIsUnchanged(t *testing.T) {
	th, err := theme.Load("default")
	require.NoError(t, err)
	for _, c := range []struct {
		kind, afterTitle string
		font             theme.FontStyle
	}{
		{"flow", "Pipeline v2", th.Node.Font},
		{"sequence", "Checkout v2", th.Actor.Font},
		{"class", "Catalog v2", th.Node.Font},
	} {
		titledAfter := example(t, "diff-title-"+c.kind+"-v2.json")
		before := withoutTitle(t, example(t, "diff-title-"+c.kind+"-v1.json"))
		after := withoutTitle(t, titledAfter)
		run := func(format string, a []byte) string {
			out, err := RenderDiff(context.Background(), before, a, DiffOptions{Format: format})
			require.NoError(t, err)
			return string(out)
		}
		svg := run("svg", after)
		_, band, _ := font.TitleBand(c.afterTitle, c.font.Size, c.font.Family)
		require.Positive(t, band, c.kind)
		assert.InDelta(t, svgHeight(t, run("svg", titledAfter))-band, svgHeight(t, svg), 1e-9, "%s: no title band", c.kind)
		assert.Equal(t, svg, run("svg", after), c.kind)
		text := run("text", after)
		first := strings.SplitN(text, "\n", 2)[0]
		assert.NotEmpty(t, strings.TrimSpace(first), c.kind)
		assert.True(t, strings.ContainsAny(first, "┌╭─│┐╮"), "%s: the first row is the art: %q", c.kind, first)
		assert.Equal(t, text, run("text", after), c.kind)
	}
}

// textDiffArt is the text diff of the testdata files before and after,
// without its change list: the art, under its title when after has one.
func textDiffArt(t *testing.T, before, after string) string {
	t.Helper()
	out, err := RenderDiff(context.Background(), example(t, before), example(t, after), DiffOptions{Format: "text"})
	require.NoError(t, err)
	s := string(out)
	end := strings.LastIndex(s, "\n\n")
	require.Positive(t, end, "a change list follows the art:\n%s", s)
	return s[:end]
}

// boxRows is, for each line of art holding label, the cells of the line dy
// rows from it that span the label and two columns on either side: for a
// label in a box, its border above (dy -1), its sides (0) or below (1); a
// line with no row dy from it in the art gives none. The art's runes are
// one column each.
func boxRows(t *testing.T, art, label string, dy int) []string {
	t.Helper()
	lines := strings.Split(art, "\n")
	var out []string
	for i, l := range lines {
		at := strings.Index(l, label)
		if at < 0 || i+dy < 0 || i+dy >= len(lines) {
			continue
		}
		col := len([]rune(l[:at]))
		row := []rune(lines[i+dy])
		out = append(out, string(row[min(max(col-2, 0), len(row)):min(col+len([]rune(label))+2, len(row))]))
	}
	require.NotEmpty(t, out, "no line holds %q:\n%s", label, art)
	return out
}

// A text diff draws a removed node's box dashed, where the label prefix
// alone told it apart before; an added node's box stays solid. The
// sequence subtest checks a removed actor's header and footer, its
// lifeline and its removed message.
func TestRender_ARemovedNodeHasADashedBorderInTextArt(t *testing.T) {
	t.Run("flow", func(t *testing.T) {
		art := textDiffArt(t, "diff-title-flow-v1.json", "diff-title-flow-v2.json")
		for _, border := range boxRows(t, art, "+ Delta", -1) {
			assert.Contains(t, border, "─", "the added node's box is solid:\n%s", art)
			assert.NotContains(t, border, "╌", art)
		}
		plain, err := RenderWithOptions(context.Background(), example(t, "diff-title-flow-v1.json"), Options{Format: "text"})
		require.NoError(t, err)
		assert.Contains(t, string(plain), "╎", "a dashed edge is drawn with dashed glyphs")
		for _, dy := range []int{-1, 1} {
			for _, border := range boxRows(t, art, "- Gamma", dy) {
				assert.Contains(t, border, "╌", "the removed node's border %d rows off its label:\n%s", dy, art)
				assert.NotContains(t, border, "─", art)
			}
		}
		for _, sides := range boxRows(t, art, "- Gamma", 0) {
			assert.Contains(t, sides, "╎", art)
		}
	})
	t.Run("sequence", func(t *testing.T) {
		art := textDiffArt(t, "diff-removed-actor-v1.json", "diff-removed-actor-v2.json")
		headers := boxRows(t, art, "- Cache", -1)
		require.Len(t, headers, 2, "a header and a footer:\n%s", art)
		for _, border := range headers {
			assert.Contains(t, border, "╌", "the removed actor's header and footer are dashed:\n%s", art)
			assert.NotContains(t, border, "─", art)
		}
		for _, border := range boxRows(t, art, "+ Audit", -1) {
			assert.Contains(t, border, "─", "the added actor's boxes are solid:\n%s", art)
			assert.NotContains(t, border, "╌", art)
		}
		assert.Contains(t, boxRows(t, art, "- Cache", 2)[0], "╎", "the removed actor's lifeline, under its header, is dashed:\n%s", art)
		assert.Contains(t, boxRows(t, art, "+ Audit", 2)[0], "│", "the added actor's lifeline is solid:\n%s", art)
		wire := boxRows(t, art, "- lookup", 0)[0]
		assert.Contains(t, wire, "╌", "the removed message's wire is dashed:\n%s", art)
		assert.NotContains(t, wire, "─", art)
	})
}

// A removed group's frame is dashed in a text diff, while its members,
// kept and hoisted out of it into the parent, keep their solid boxes
// outside it, and the parent's frame stays solid.
func TestRenderDiff_ARemovedGroupsFrameIsDashedAndItsMembersHoist(t *testing.T) {
	art := textDiffArt(t, "diff-removed-group-v1.json", "diff-removed-group-v2.json")
	lines := strings.Split(art, "\n")
	assert.Contains(t, lines[0], "┌─ Platform ─", "the parent's frame is solid:\n%s", art)
	top := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "- Services") })
	require.GreaterOrEqual(t, top, 0, art)
	row := []rune(lines[top])
	left, right := slices.Index(row, '┌'), slices.Index(row, '┐')
	require.True(t, left >= 0 && right > left, "the frame's top corners:\n%s", art)
	assert.Contains(t, string(row[left:right+1]), "┌╌", "the removed frame is dashed:\n%s", art)
	// The frame, down to its bottom side, holds neither member: they hoisted.
	for y := top; y < len(lines); y++ {
		row := []rune(lines[y])
		inside := string(row[min(left, len(row)):min(right+1, len(row))])
		assert.NotContains(t, inside, "Beta", art)
		assert.NotContains(t, inside, "Gamma", art)
		if left < len(row) && row[left] == '└' {
			break
		}
	}
	for _, label := range []string{"~ Beta", "~ Gamma"} {
		for _, border := range boxRows(t, art, label, -1) {
			assert.Contains(t, border, "─", "%s, hoisted, is solid:\n%s", label, art)
			assert.NotContains(t, border, "╌", art)
		}
	}
}
