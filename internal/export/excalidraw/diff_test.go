package excalidraw

import (
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statusGraph has one node and one edge of each status: added a, changed
// b, removed c and same s, the red s accented; and edges a->b added, b->c
// changed (thick), the removed b->s whose id after already took
// (x__removed) and the same s->a.
func statusGraph() (*model.PositionedGraph, *export.Diff) {
	node := func(id string, x float64) model.PositionedNode {
		return model.PositionedNode{ID: id, Label: strings.ToUpper(id), Shape: model.ShapeRect, X: x, Y: 50, Width: 60, Height: 40}
	}
	lp := model.Point{X: 0, Y: 100}
	edge := func(id, from, to string, style model.EdgeStyle) model.PositionedEdge {
		return model.PositionedEdge{ID: id, From: from, To: to, Label: id, Style: style, Direction: model.EdgeForward,
			Points: []model.Point{{X: 0, Y: 70}, {X: 0, Y: 130}}, LabelPos: &lp, LabelWidth: 20}
	}
	s := node("s", 400)
	s.Color = "red"
	pg := &model.PositionedGraph{
		Width: 500, Height: 200,
		Nodes: []model.PositionedNode{node("a", 100), node("b", 200), node("c", 300), s},
		Edges: []model.PositionedEdge{
			edge("x", "a", "b", model.EdgeSolid), edge("y", "b", "c", model.EdgeThick),
			edge("x__removed", "b", "s", model.EdgeSolid), edge("z", "s", "a", model.EdgeSolid),
		},
	}
	d := &export.Diff{
		Nodes: map[string]diff.Status{"a": diff.Added, "b": diff.Changed, "c": diff.Removed, "s": diff.Same},
		Edges: map[string]diff.Status{"x": diff.Added, "y": diff.Changed, "x__removed": diff.Removed, "z": diff.Same},
	}
	return pg, d
}

// exported exports pg under th with d and maps its elements by id.
func exported(t *testing.T, pg *model.PositionedGraph, th theme.Theme, d *export.Diff) map[string]testElement {
	t.Helper()
	data, err := Export(pg, th, d)
	require.NoError(t, err)
	m := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		m[el.ID] = el
	}
	return m
}

// assertShape checks that a shape, line or arrow draws status s as the
// SVG's diff styles do: added and changed stroked in their color,
// theme.DiffStrokeWidth wide; removed in its color, dashed and faded; same
// faded, in ink.
func assertShape(t *testing.T, el testElement, s diff.Status, th theme.Theme) {
	t.Helper()
	switch s {
	case diff.Added, diff.Changed:
		assert.Equal(t, export.StatusColor(s, th), el.StrokeColor, el.ID)
		assert.Equal(t, 2.5, el.StrokeWidth, el.ID)
		assert.Equal(t, 100, el.Opacity, el.ID)
	case diff.Removed:
		assert.Equal(t, th.Diff.Removed, el.StrokeColor, el.ID)
		assert.Equal(t, "dashed", el.StrokeStyle, el.ID)
		assert.Equal(t, 60, el.Opacity, el.ID)
	case diff.Same:
		assert.Equal(t, inkColor, el.StrokeColor, el.ID)
		assert.Equal(t, 50, el.Opacity, el.ID)
	}
}

// assertText checks that a text element draws status s: in its color,
// faded as its element; Excalidraw has no strikethrough.
func assertText(t *testing.T, el testElement, s diff.Status, th theme.Theme) {
	t.Helper()
	switch s {
	case diff.Added, diff.Changed, diff.Removed:
		assert.Equal(t, export.StatusColor(s, th), el.StrokeColor, el.ID)
	case diff.Same:
		assert.Equal(t, inkColor, el.StrokeColor, el.ID)
	}
	assert.Equal(t, export.StatusPaint(s, th).Opacity, el.Opacity, el.ID)
}

func TestExportDiff_StatusStyles(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	els := exported(t, pg, th, d)
	for id, s := range d.Nodes {
		t.Run("node "+id, func(t *testing.T) {
			assertShape(t, els[shapeID(id)], s, th)
			assertText(t, els[nodeTextID(id)], s, th)
		})
	}
	for id, s := range d.Edges {
		t.Run("edge "+id, func(t *testing.T) {
			assertShape(t, els["e:"+id], s, th)
			assertText(t, els["le:"+id], s, th)
		})
	}
	t.Run("an accent sets only the fill", func(t *testing.T) {
		dc := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementNode)
		assert.Equal(t, dc.Fill, els["n:s"].BackgroundColor)
	})
	t.Run("control: a plain export draws no status", func(t *testing.T) {
		plain := exported(t, pg, th, nil)
		for _, id := range []string{"n:a", "n:c", "e:x", "e:x__removed", "le:x"} {
			assert.Equal(t, 100, plain[id].Opacity, id)
			assert.NotEqual(t, 2.5, plain[id].StrokeWidth, id)
		}
		assert.Equal(t, "solid", plain["e:x__removed"].StrokeStyle)
		dc := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementNode)
		assert.Equal(t, dc.Stroke, plain["n:s"].StrokeColor, "a plain export keeps the accent's stroke")
	})
}

// A group's frame and title and a relation's cardinalities take the status
// of their group and relation.
func TestExportDiff_GroupsAndCardinalities(t *testing.T) {
	th := themetest.Default()
	pg := cardGraph()
	pg.Groups = []model.PositionedGroup{{ID: "g", Label: "G", X: 0, Y: 0, Width: 300, Height: 200, Contains: []string{"a"}, Depth: 1, LabelWidth: 10, LabelHeight: 15}}
	d := &export.Diff{Groups: map[string]diff.Status{"g": diff.Removed}, Edges: map[string]diff.Status{pg.Edges[0].ID: diff.Added}}
	els := exported(t, pg, th, d)
	assertShape(t, els[groupFrameID("g")], diff.Removed, th)
	assertText(t, els[groupLabelID("g")], diff.Removed, th)
	assertText(t, els["c:r/from"], diff.Added, th)
	assertText(t, els["c:r/to"], diff.Added, th)
}

func TestExportDiff_ClassMembers(t *testing.T) {
	th := themetest.Default()
	n := recordBox()
	d := &export.Diff{
		Nodes: map[string]diff.Status{"order": diff.Changed},
		Members: map[string]diff.Status{
			export.MemberKey("order", "attributes", 1): diff.Changed,
			export.MemberKey("order", "methods", 0):    diff.Removed,
		},
	}
	els := exported(t, &model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, d)
	assertShape(t, els[shapeID("order")], diff.Changed, th)
	assertText(t, els[nodeTextID("order")], diff.Changed, th)
	assert.Equal(t, th.Diff.Changed, els[attributesID("order")].StrokeColor, "the compartment in its changed line's color")
	assert.Equal(t, 100, els[attributesID("order")].Opacity, "a changed class is not faded")
	assert.Equal(t, th.Diff.Removed, els[methodsID("order")].StrokeColor, "the compartment in its removed line's color")

	t.Run("a same class", func(t *testing.T) {
		d := &export.Diff{Members: map[string]diff.Status{export.MemberKey("order", "attributes", 0): diff.Same}}
		els := exported(t, &model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, d)
		assertShape(t, els[shapeID("order")], diff.Same, th)
		for _, id := range []string{attributesID("order"), methodsID("order"), attributesSeparatorID("order")} {
			assert.Equal(t, 50, els[id].Opacity, "%s fades with its class", id)
		}
		assert.Equal(t, inkColor, els[attributesID("order")].StrokeColor)
	})
	t.Run("control: a plain export colors no compartment", func(t *testing.T) {
		els := exported(t, &model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, nil)
		assert.Equal(t, inkColor, els[attributesID("order")].StrokeColor)
		assert.Equal(t, 100, els[methodsID("order")].Opacity)
	})
}

func TestExportDiff_Sequence(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	d := &export.Diff{
		Actors:       map[string]diff.Status{"db": diff.Removed},
		Interactions: []diff.Status{diff.Same, diff.Same, diff.Added},
		Fragments:    []diff.Status{diff.Changed},
		Sections:     [][]diff.Status{{diff.Same, diff.Added}},
	}
	data, err := ExportSequence(ps, th, d)
	require.NoError(t, err)
	els := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		els[el.ID] = el
	}
	assertShape(t, els[messageID(2)], diff.Added, th)
	assertText(t, els[messageLabelID(2)], diff.Added, th)
	assertShape(t, els[messageID(0)], diff.Same, th)
	assertShape(t, els[actorID("db")], diff.Removed, th)
	assertText(t, els[actorTextID("db")], diff.Removed, th)
	assertShape(t, els[lifelineID("db")], diff.Removed, th)
	assertShape(t, els[actorID("client")], diff.Same, th)
	assertShape(t, els[fragmentID(0)], diff.Changed, th)
	assertShape(t, els[fragmentTabID(0)], diff.Changed, th)
	assertText(t, els[fragmentOperatorID(0)], diff.Changed, th)
	assertShape(t, els[dividerID(0, 1)], diff.Added, th)
	assertText(t, els[guardID(0, 1)], diff.Added, th)
	assertText(t, els[guardID(0, 0)], diff.Changed, th)
	for i, act := range ps.Activations {
		if act.ActorID == "db" {
			assertShape(t, els[activationID(i)], diff.Removed, th)
		}
	}
	assertText(t, els[messageLabelID(1)], diff.Same, th)
}

// rowElements is the change list's elements in file order.
func rowElements(t *testing.T, data []byte) []testElement {
	t.Helper()
	var out []testElement
	for _, el := range parseDoc(t, data).Elements {
		if el.ID == "caption" || strings.HasPrefix(el.ID, "ch#") {
			out = append(out, el)
		}
	}
	return out
}

func TestExportDiff_ChangeRows(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	d.Caption = "v1 → v2"
	d.Changes = []diff.Change{
		{Status: diff.Added, Text: "+ node A"},
		{Status: diff.Changed, Text: "~ node B: label B0 → B"},
		{Status: diff.Removed, Wire: true, Text: "- edge B → S"},
	}
	data, err := Export(pg, th, d)
	require.NoError(t, err)
	rows := rowElements(t, data)
	require.Len(t, rows, 4)
	want := d.Rows(pg.Height, pg.Legend, th)
	size := fontSize(th.Edge.LabelFont.Size)
	for i, r := range rows {
		assert.Equal(t, want[i].ID, r.ID)
		assert.Equal(t, "text", r.Type)
		assert.Equal(t, want[i].Text, r.Text, "the change's text as the SVG draws it")
		if i == 0 {
			assert.Equal(t, inkColor, r.StrokeColor, "the caption has no color")
		} else {
			assert.Equal(t, export.StatusColor(d.Changes[i-1].Status, th), r.StrokeColor)
		}
		assert.Equal(t, 100, r.Opacity, "a row is never faded")
		assert.Equal(t, size, r.FontSize, "the edge label font")
		assert.Equal(t, "left", r.TextAlign)
		assert.InDelta(t, want[i].Y, r.Y+r.Height/2, 0.06, "centered on its row")
		assert.Equal(t, model.ListInset, r.X)
	}
}

func TestExportDiff_NoChangesNoRows(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	data, err := Export(pg, th, d)
	require.NoError(t, err)
	assert.Empty(t, rowElements(t, data))
	ps := laidOut(t, loginSpec, th)
	data, err = ExportSequence(ps, th, &export.Diff{})
	require.NoError(t, err)
	assert.Empty(t, rowElements(t, data))
	t.Run("control: a sequence diff's rows sit below it", func(t *testing.T) {
		data, err := ExportSequence(ps, th, &export.Diff{Changes: []diff.Change{{Status: diff.Added, Text: "+ actor X"}}})
		require.NoError(t, err)
		rows := rowElements(t, data)
		require.Len(t, rows, 1)
		assert.Greater(t, rows[0].Y, ps.Height)
	})
}

func TestExportDiff_ARemovedEdgeKeepsAStableId(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	out, err := Export(pg, th, d)
	require.NoError(t, err)
	n := 0
	for _, el := range parseDoc(t, out).Elements {
		if el.ID == "e:x__removed" {
			n++
		}
	}
	assert.Equal(t, 1, n, "the removed edge's arrow")
	assert.NotNil(t, findElement(parseDoc(t, out).Elements, "e:x"), "beside the edge that took its id")
	assert.NotNil(t, findElement(parseDoc(t, out).Elements, "le:x__removed"), "its label")
	again, err := Export(pg, th, d)
	require.NoError(t, err)
	assert.Equal(t, string(out), string(again), "a re-export gives the same bytes")
}
