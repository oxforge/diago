package drawio

import (
	"encoding/xml"
	"fmt"
	"strconv"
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

// styleOf is the value of key in a draw.io style, and whether the style
// sets it.
func styleOf(style, key string) (string, bool) {
	for _, tok := range strings.Split(style, ";") {
		if v, ok := strings.CutPrefix(tok, key+"="); ok {
			return v, true
		}
	}
	return "", false
}

// fontStyleOf is a style's fontStyle bits, 0 when it sets none.
func fontStyleOf(t *testing.T, style string) int {
	t.Helper()
	v, ok := styleOf(style, "fontStyle")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(v)
	require.NoError(t, err)
	return n
}

// statusGraph has one node and one edge of each status: added a, changed
// b, removed c and same s, the red s accented; and edges a->b added, b->c
// changed (thick), the removed b->s whose id after already took
// (x__removed) and the same s->a.
func statusGraph() (*model.PositionedGraph, *export.Diff) {
	node := func(id string, x float64) model.PositionedNode {
		return model.PositionedNode{ID: id, Label: strings.ToUpper(id), Shape: model.ShapeRect, X: x, Y: 50, Width: 60, Height: 40}
	}
	edge := func(id, from, to string, style model.EdgeStyle) model.PositionedEdge {
		return model.PositionedEdge{ID: id, From: from, To: to, Label: id, Style: style, Direction: model.EdgeForward,
			Points: []model.Point{{X: 0, Y: 70}, {X: 0, Y: 130}}}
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

// assertPaint checks that a shape's style draws status s as the SVG's diff
// styles do: added and changed stroked and lettered in their color,
// theme.DiffStrokeWidth wide; removed in its color, dashed, faded and
// struck through; same faded and in its own colors.
func assertPaint(t *testing.T, style string, s diff.Status, th theme.Theme) {
	t.Helper()
	stroke, _ := styleOf(style, "strokeColor")
	font, _ := styleOf(style, "fontColor")
	width, _ := styleOf(style, "strokeWidth")
	opacity, _ := styleOf(style, "opacity")
	textOpacity, _ := styleOf(style, "textOpacity")
	pattern, _ := styleOf(style, "dashPattern")
	switch s {
	case diff.Added, diff.Changed:
		c := export.StatusColor(s, th)
		assert.Equal(t, c, stroke, "stroke: %s", style)
		assert.Equal(t, c, font, "font: %s", style)
		assert.Equal(t, "2.5", width, "%s", style)
		assert.Empty(t, opacity, "%s", style)
		assert.Zero(t, fontStyleOf(t, style)&8, "not struck through: %s", style)
	case diff.Removed:
		assert.Equal(t, th.Diff.Removed, stroke, "%s", style)
		assert.Equal(t, th.Diff.Removed, font, "%s", style)
		assert.Equal(t, "6 4", pattern, "%s", style)
		fixed, _ := styleOf(style, "fixDash")
		assert.Equal(t, "1", fixed, "the dashes in px, whatever the width: %s", style)
		assert.Equal(t, "60", opacity, "%s", style)
		assert.Equal(t, "60", textOpacity, "%s", style)
		assert.NotZero(t, fontStyleOf(t, style)&8, "struck through: %s", style)
	case diff.Same:
		assert.Empty(t, stroke, "its own stroke: %s", style)
		assert.Empty(t, font, "its own text: %s", style)
		assert.Equal(t, "50", opacity, "%s", style)
		assert.Equal(t, "50", textOpacity, "%s", style)
	}
}

func TestExportDiff_StatusStyles(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	cells := cellMap(t, Export(pg, th, d))
	for id, s := range d.Nodes {
		t.Run("node "+id, func(t *testing.T) {
			assertPaint(t, cells[nodeCell(id)].Style, s, th)
		})
	}
	for id, s := range d.Edges {
		t.Run("edge "+id, func(t *testing.T) {
			style := cells["e:"+id].Style
			assertPaint(t, style, s, th)
			assert.LessOrEqual(t, strings.Count(style, "strokeWidth="), 1, "one stroke width: %s", style)
			assert.LessOrEqual(t, strings.Count(style, "dashed="), 1, "dashed once at most: %s", style)
		})
	}
	t.Run("an accent sets only the fill", func(t *testing.T) {
		dc := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementNode)
		fill, _ := styleOf(cells["n:s"].Style, "fillColor")
		assert.Equal(t, dc.Fill, fill)
	})
	t.Run("control: a plain export draws no status", func(t *testing.T) {
		plain := cellMap(t, Export(pg, th, nil))
		for _, id := range []string{"n:a", "n:c", "e:x", "e:x__removed"} {
			assert.NotContains(t, plain[id].Style, "opacity=", id)
			assert.NotContains(t, plain[id].Style, "2.5", id)
		}
		dc := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementNode)
		stroke, _ := styleOf(plain["n:s"].Style, "strokeColor")
		assert.Equal(t, dc.Stroke, stroke, "a plain export keeps the accent's stroke")
	})
}

// A group, its title and a relation's cardinalities take the status of
// their group and relation.
func TestExportDiff_GroupsAndCardinalities(t *testing.T) {
	th := themetest.Default()
	pg := cardGraph()
	pg.Groups = []model.PositionedGroup{{ID: "g", Label: "G", X: 0, Y: 0, Width: 300, Height: 200, Contains: []string{"a"}, Depth: 1, LabelWidth: 10, LabelHeight: 15}}
	d := &export.Diff{Groups: map[string]diff.Status{"g": diff.Removed}, Edges: map[string]diff.Status{pg.Edges[0].ID: diff.Added}}
	cells := cellMap(t, Export(pg, th, d))
	assertPaint(t, cells["g:g"].Style, diff.Removed, th)
	title := cells["t:g"].Style
	font, _ := styleOf(title, "fontColor")
	assert.Equal(t, th.Diff.Removed, font, "the title in the group's color")
	assert.NotContains(t, title, "strokeColor", "a text cell draws no border")
	assert.NotZero(t, fontStyleOf(t, title)&8, "struck through")
	assert.NotZero(t, fontStyleOf(t, title)&1, "still bold")
	for _, side := range []string{"from", "to"} {
		c := cells[cardinalityCell(0, pg.Edges[0], side)].Style
		font, _ := styleOf(c, "fontColor")
		assert.Equal(t, th.Diff.Added, font, side)
		assert.NotContains(t, c, "strokeColor", side)
	}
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
	cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, d))
	assertPaint(t, cells["n:order"].Style, diff.Changed, th)
	assert.Equal(t, `- id: string<br><font color="`+th.Diff.Changed+`"><u>+ count: int</u></font>`, cells[attributesCell("order")].Value,
		"the changed line in its color, the same line plain")
	assert.Equal(t, `<font color="`+th.Diff.Removed+`"><s><i>+ total(): Money</i></s></font>`, cells[methodsCell("order")].Value,
		"the removed line in its color, struck through")
	assert.NotContains(t, cells[attributesCell("order")].Style, "textOpacity", "a changed class is not faded")

	t.Run("a removed class", func(t *testing.T) {
		d := &export.Diff{Nodes: map[string]diff.Status{"order": diff.Removed}, Members: map[string]diff.Status{}}
		for _, comp := range []struct {
			name  string
			lines []model.PositionedLine
		}{{"attributes", n.Members.Attributes}, {"methods", n.Members.Methods}} {
			for i := range comp.lines {
				d.Members[export.MemberKey("order", comp.name, i)] = diff.Removed
			}
		}
		cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, d))
		box := cells["n:order"].Style
		assertPaint(t, box, diff.Removed, th)
		assert.Equal(t, 9, fontStyleOf(t, box), "the header bold and struck through")
		attrs := cells[attributesCell("order")]
		v, _ := styleOf(attrs.Style, "textOpacity")
		assert.Equal(t, "60", v, "the compartment fades with its class")
		assert.Equal(t, 2, strings.Count(attrs.Value, "<s>"), "every line struck through")
		sep, _ := styleOf(cells[attributesSeparatorCell("order")].Style, "opacity")
		assert.Equal(t, "60", sep, "the separator fades with its class")
	})
	t.Run("control: a plain export marks no line", func(t *testing.T) {
		cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, nil))
		assert.NotContains(t, cells[attributesCell("order")].Value, "<font")
		assert.NotContains(t, cells[methodsCell("order")].Value, "<s>")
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
	cells := cellMap(t, ExportSequence(ps, th, d))
	assertPaint(t, cells[messageCell(2)].Style, diff.Added, th)
	assertPaint(t, cells[messageCell(0)].Style, diff.Same, th)
	assertPaint(t, cells[actorCell("db")].Style, diff.Removed, th)
	assertPaint(t, cells[lifelineCell("db")].Style, diff.Removed, th)
	assertPaint(t, cells[actorCell("client")].Style, diff.Same, th)
	assertPaint(t, cells[fragmentCell(0)].Style, diff.Changed, th)
	assertPaint(t, cells[dividerCell(0, 1)].Style, diff.Added, th)
	guard, _ := styleOf(cells[guardCell(0, 0)].Style, "fontColor")
	assert.Equal(t, th.Diff.Changed, guard, "a same section's guard in its fragment's color")
	for i, act := range ps.Activations {
		if act.ActorID == "db" {
			assertPaint(t, cells[activationCell(i)].Style, diff.Removed, th)
		}
	}
	self, _ := styleOf(cells[messageLabelCell(1)].Style, "opacity")
	assert.Empty(t, self, "a text cell fades its text only")
	selfText, _ := styleOf(cells[messageLabelCell(1)].Style, "textOpacity")
	assert.Equal(t, "50", selfText, "the same self-message's label fades")
}

// Every dash pattern a diff export writes keeps the SVG's lengths in px
// (fixDash=1), where draw.io would multiply it by the stroke width: a
// removed thick edge 3 wide, a changed actor's lifeline and an added
// section's divider 2.5 wide, a changed fragment's frame.
func TestExportDiff_DashesKeepTheirLengths(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	pg.Edges = append(pg.Edges, model.PositionedEdge{ID: "w", From: "c", To: "a", Style: model.EdgeThick, Direction: model.EdgeForward,
		Points: []model.Point{{X: 0, Y: 70}, {X: 0, Y: 130}}})
	d.Edges["w"] = diff.Removed
	ps := laidOut(t, loginSpec, th)
	sd := &export.Diff{
		Actors:    map[string]diff.Status{"api": diff.Changed},
		Fragments: []diff.Status{diff.Changed},
		Sections:  [][]diff.Status{{diff.Same, diff.Added}},
	}
	cells := cellMap(t, Export(pg, th, d))
	for id, c := range cellMap(t, ExportSequence(ps, th, sd)) {
		cells["seq/"+id] = c
	}
	for _, tc := range []struct{ cell, width string }{
		{"e:w", "3"}, {"seq/" + lifelineCell("api"), "2.5"}, {"seq/" + dividerCell(0, 1), "2.5"}, {"seq/" + fragmentCell(0), "2.5"},
	} {
		width, _ := styleOf(cells[tc.cell].Style, "strokeWidth")
		assert.Equal(t, tc.width, width, "%s: %s", tc.cell, cells[tc.cell].Style)
	}
	dashedCells := 0
	for id, c := range cells {
		if _, ok := styleOf(c.Style, "dashPattern"); !ok {
			continue
		}
		dashedCells++
		fixed, _ := styleOf(c.Style, "fixDash")
		assert.Equal(t, "1", fixed, "%s: %s", id, c.Style)
	}
	assert.GreaterOrEqual(t, dashedCells, 5, "the removed edges, the lifelines, the divider and a dashed message")
}

// rowCells is the change list's cells in file order.
func rowCells(t *testing.T, data []byte) []mxCell {
	t.Helper()
	var file mxFile
	require.NoError(t, xml.Unmarshal(data, &file))
	var out []mxCell
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if c.ID == "caption" || strings.HasPrefix(c.ID, "ch#") {
			out = append(out, c)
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
	rows := rowCells(t, Export(pg, th, d))
	require.Len(t, rows, 4)
	want := d.Rows(pg.Height, pg.Legend, th)
	lf := th.Edge.LabelFont
	for i, r := range rows {
		assert.Equal(t, want[i].ID, r.ID)
		assert.Equal(t, want[i].Text, r.Value, "the change's text as the SVG draws it")
		assert.NotContains(t, r.Style, "html=1", "plain text")
		font, ok := styleOf(r.Style, "fontColor")
		if i == 0 {
			assert.False(t, ok, "the caption has no color")
		} else {
			assert.Equal(t, export.StatusColor(d.Changes[i-1].Status, th), font)
		}
		size, _ := styleOf(r.Style, "fontSize")
		assert.Equal(t, fmt.Sprintf("%g", lf.Size), size, "the edge label font")
		assert.InDelta(t, want[i].Y, r.Geometry.Y+r.Geometry.Height/2, 0.1, "centered on its row")
		assert.Equal(t, model.ListInset, r.Geometry.X)
	}
	assert.InDelta(t, pg.Height+model.ListPad+model.ListRow/2, rows[0].Geometry.Y+rows[0].Geometry.Height/2, 0.1, "the caption's row first, below the diagram")
}

func TestExportDiff_NoChangesNoRows(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	assert.Empty(t, rowCells(t, Export(pg, th, d)))
	ps := laidOut(t, loginSpec, th)
	assert.Empty(t, rowCells(t, ExportSequence(ps, th, &export.Diff{})))
	t.Run("control: a sequence diff's rows sit below it", func(t *testing.T) {
		rows := rowCells(t, ExportSequence(ps, th, &export.Diff{Changes: []diff.Change{{Status: diff.Added, Text: "+ actor X"}}}))
		require.Len(t, rows, 1)
		assert.Greater(t, rows[0].Geometry.Y, ps.Height)
	})
}

func TestExportDiff_ARemovedEdgeKeepsAStableId(t *testing.T) {
	th := themetest.Default()
	pg, d := statusGraph()
	out := Export(pg, th, d)
	var file mxFile
	require.NoError(t, xml.Unmarshal(out, &file))
	n := 0
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if c.ID == "e:x__removed" {
			n++
		}
	}
	assert.Equal(t, 1, n, "the removed edge's cell")
	assert.Contains(t, cellMap(t, out), "e:x", "beside the edge that took its id")
	assert.Equal(t, string(out), string(Export(pg, th, d)), "a re-export gives the same bytes")
}

func TestRestyle(t *testing.T) {
	for _, tc := range []struct{ style, want string }{
		{"text;fontSize=12;", "text;fontSize=14;fontColor=#f00;"},
		{"", "fontSize=14;fontColor=#f00;"},
		{"fontColor=#000;fontSize=12", "fontColor=#f00;fontSize=14;"},
	} {
		assert.Equal(t, tc.want, restyle(tc.style, "fontSize=14;fontColor=#f00;"), tc.style)
	}
}
