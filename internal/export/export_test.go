package export

import (
	"testing"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegendText(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []model.LegendEntry
		want    string
	}{
		{"none", nil, ""},
		{"one line per entry", []model.LegendEntry{{Kind: "inheritance", Label: "is-a"}, {Kind: "association", Label: "uses"}},
			"inheritance: is-a\nassociation: uses"},
		{"a default label is the kind alone", []model.LegendEntry{{Kind: "aggregation", Label: "aggregation"}, {Kind: "dependency", Label: "depends"}},
			"aggregation\ndependency: depends"},
		{"a label equal to the kind but for case is the kind alone", []model.LegendEntry{{Kind: "composition", Label: "Composition"}},
			"composition"},
		{"a hidden entry is left out", []model.LegendEntry{{Kind: "composition", Label: ""}, {Kind: "aggregation", Label: "has"}},
			"aggregation: has"},
		{"every entry hidden", []model.LegendEntry{{Kind: "composition", Label: ""}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, LegendText(tc.entries))
		})
	}
}

// A nil Diff, a plain export's, gives every element no status; a Diff
// gives an element it does not list Same, and a member line or a section it
// does not list no status of its own.
func TestDiff_Lookups(t *testing.T) {
	var none *Diff
	for _, s := range []diff.Status{
		none.Node("a"), none.Edge("a"), none.Group("a"), none.Actor("a"), none.Interaction(0),
		none.Fragment(0), none.Section(0, 0), none.SectionInFrame(0, 0), none.Member("a", "attributes", 0),
	} {
		assert.Equal(t, diff.Status(""), s)
	}
	assert.Nil(t, none.Rows(100, nil, themetest.Default()))

	d := &Diff{
		Nodes:        map[string]diff.Status{"a": diff.Added},
		Edges:        map[string]diff.Status{"x__removed": diff.Removed},
		Groups:       map[string]diff.Status{"g": diff.Changed},
		Actors:       map[string]diff.Status{"u": diff.Removed},
		Members:      map[string]diff.Status{MemberKey("a", "methods", 1): diff.Changed},
		Interactions: []diff.Status{diff.Same, diff.Added},
		Fragments:    []diff.Status{diff.Changed},
		Sections:     [][]diff.Status{{diff.Same, diff.Added}},
	}
	assert.Equal(t, diff.Added, d.Node("a"))
	assert.Equal(t, diff.Same, d.Node("b"), "a node the diff does not list")
	assert.Equal(t, diff.Removed, d.Edge("x__removed"))
	assert.Equal(t, diff.Same, d.Edge("x"))
	assert.Equal(t, diff.Changed, d.Group("g"))
	assert.Equal(t, diff.Removed, d.Actor("u"))
	assert.Equal(t, diff.Same, d.Actor("w"))
	assert.Equal(t, diff.Added, d.Interaction(1))
	assert.Equal(t, diff.Same, d.Interaction(2), "out of range")
	assert.Equal(t, diff.Changed, d.Fragment(0))
	assert.Equal(t, diff.Same, d.Fragment(-1), "out of range")
	assert.Equal(t, diff.Changed, d.Member("a", "methods", 1))
	assert.Equal(t, diff.Status(""), d.Member("a", "methods", 0), "an unlisted line follows no status of its own")
	assert.Equal(t, "a/methods/1", MemberKey("a", "methods", 1))

	assert.Equal(t, diff.Same, d.Section(0, 0))
	assert.Equal(t, diff.Status(""), d.Section(0, 5), "out of range")
	assert.Equal(t, diff.Changed, d.SectionInFrame(0, 0), "a same section takes its fragment's status")
	assert.Equal(t, diff.Added, d.SectionInFrame(0, 1), "an added section keeps its own")
	assert.Equal(t, diff.Changed, d.SectionInFrame(0, 5), "an unlisted section takes its fragment's")
}

// StatusPaint draws a status as the SVG's diff styles do, with the values
// they share through theme; a plain element keeps everything.
func TestStatusPaint(t *testing.T) {
	th := themetest.Default()
	for _, tc := range []struct {
		status diff.Status
		want   Paint
	}{
		{"", Paint{Opacity: 100}},
		{diff.Added, Paint{Color: th.Diff.Added, Width: theme.DiffStrokeWidth, Opacity: 100}},
		{diff.Changed, Paint{Color: th.Diff.Changed, Width: theme.DiffStrokeWidth, Opacity: 100}},
		{diff.Removed, Paint{Color: th.Diff.Removed, Dash: theme.DiffRemovedDash, Opacity: 60, Strike: true}},
		{diff.Same, Paint{Opacity: 50}},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			assert.Equal(t, tc.want, StatusPaint(tc.status, th))
		})
	}
	assert.Equal(t, 2.5, theme.DiffStrokeWidth)
	assert.Equal(t, "6,4", theme.DiffRemovedDash)
}

func TestStrongest(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []diff.Status
		want diff.Status
	}{
		{"none", nil, ""},
		{"plain lines", []diff.Status{"", ""}, ""},
		{"same lines", []diff.Status{diff.Same, diff.Same}, diff.Same},
		{"one kind beats same", []diff.Status{diff.Same, diff.Removed, ""}, diff.Removed},
		{"one kind", []diff.Status{diff.Added, diff.Added}, diff.Added},
		{"two kinds are a change", []diff.Status{diff.Added, diff.Removed}, diff.Changed},
		{"changed", []diff.Status{diff.Same, diff.Changed}, diff.Changed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Strongest(tc.in...))
		})
	}
}

// The change list's rows sit as the SVG's do: below the diagram and its
// legend, the caption first, model.ListRow apart, each change in its
// status color and the caption in none.
func TestDiff_Rows(t *testing.T) {
	th := themetest.Default()
	d := &Diff{Caption: "v1 → v2", Changes: []diff.Change{
		{Status: diff.Added, Text: "+ node Delta"},
		{Status: diff.Removed, Wire: true, Text: "- edge Beta → Gamma"},
	}}
	top := 300.0
	assert.Equal(t, []Row{
		{ID: "caption", Text: "v1 → v2", X: model.ListInset, Y: top + model.ListPad + model.ListRow/2},
		{ID: "ch#0", Text: "+ node Delta", Color: th.Diff.Added, X: model.ListInset, Y: top + model.ListPad + 1.5*model.ListRow},
		{ID: "ch#1", Text: "- edge Beta → Gamma", Color: th.Diff.Removed, X: model.ListInset, Y: top + model.ListPad + 2.5*model.ListRow},
	}, d.Rows(top, nil, th))

	legend := []model.LegendEntry{{Kind: "inheritance", Label: "is-a"}, {Kind: "composition", Label: "has"}}
	below := d.Rows(top, legend, th)
	require.Len(t, below, 3)
	assert.Equal(t, top+model.ListHeight(2)+model.ListPad+model.ListRow/2, below[0].Y, "below the legend's rows")

	noCaption := &Diff{Changes: d.Changes}
	rows := noCaption.Rows(top, nil, th)
	require.Len(t, rows, 2)
	assert.Equal(t, "ch#0", rows[0].ID, "a change's id does not depend on the caption")
	assert.Equal(t, top+model.ListPad+model.ListRow/2, rows[0].Y)

	assert.Empty(t, (&Diff{}).Rows(top, nil, th), "nothing to list")
}
