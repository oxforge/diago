package drawio

import (
	"encoding/xml"
	"fmt"
	"testing"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordBox is a class at (100, 98.5), 160 by 117: a header of two lines
// 18 px apart (48 with its pads), two attributes and a method 15 px apart
// (42 and 27 with theirs). Its box's top left is (20, 40).
func recordBox() model.PositionedNode {
	return model.PositionedNode{ID: "order", Label: "Order", Shape: model.ShapeRect, X: 100, Y: 98.5, Width: 160, Height: 117,
		Members: &model.PositionedMembers{
			Header:           []model.PositionedLine{{Text: "«abstract»", Stereotype: true}, {Text: "Order", Italic: true}},
			Attributes:       []model.PositionedLine{{Text: "- id: string"}, {Text: "+ count: int", Underline: true}},
			Methods:          []model.PositionedLine{{Text: "+ total(): Money", Italic: true}},
			HeaderLineHeight: 18, MemberLineHeight: 15,
		}}
}

// plainClass is a memberless class: its header alone.
func plainClass(id string, x, y float64) model.PositionedNode {
	return model.PositionedNode{ID: id, Label: id, Shape: model.ShapeRect, X: x, Y: y, Width: 80, Height: 30,
		Members: &model.PositionedMembers{Header: []model.PositionedLine{{Text: id}}, HeaderLineHeight: 18, MemberLineHeight: 15}}
}

func cellMap(t *testing.T, data []byte) map[string]mxCell {
	t.Helper()
	var file mxFile
	require.NoError(t, xml.Unmarshal(data, &file))
	m := map[string]mxCell{}
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		m[c.ID] = c
	}
	return m
}

func TestExportClass_ARecordBox(t *testing.T) {
	th := themetest.Default()
	cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{recordBox()}}, th, nil))

	box, ok := cells["n:order"]
	require.True(t, ok, "the record box")
	assert.Equal(t, [4]float64{20, 40, 160, 117}, [4]float64{box.Geometry.X, box.Geometry.Y, box.Geometry.Width, box.Geometry.Height})
	for _, s := range []string{"swimlane;", "startSize=48;", "fontStyle=1;", "html=1;", "collapsible=0;"} {
		assert.Contains(t, box.Style, s)
	}
	assert.NotContains(t, box.Style, "childLayout")
	assert.Equal(t, `<font style="font-size:12px;font-weight:normal">«abstract»</font><br><i>Order</i>`, box.Value,
		"the stereotype 2 px smaller and at the node font's weight, under the bold swimlane; the abstract name in italics")

	// Each compartment is a child at its top, below the header, as tall as
	// its lines and pads; a separator's line (the middle of its 8 px cell)
	// lies on the compartment's top.
	for _, tc := range []struct {
		comp, sep, value string
		top, height      float64
	}{
		{"n/attrs:order", "n/sep/attrs:order", "- id: string<br><u>+ count: int</u>", 48, 42},
		{"n/methods:order", "n/sep/methods:order", "<i>+ total(): Money</i>", 90, 27},
	} {
		t.Run(tc.comp, func(t *testing.T) {
			c, ok := cells[tc.comp]
			require.True(t, ok)
			assert.Equal(t, "n:order", c.Parent)
			assert.Equal(t, tc.value, c.Value)
			assert.Equal(t, [4]float64{0, tc.top, 160, tc.height}, [4]float64{c.Geometry.X, c.Geometry.Y, c.Geometry.Width, c.Geometry.Height})
			for _, s := range []string{"text;", "html=1;", "align=left;", "spacingLeft=10;", fmt.Sprintf("fontSize=%g;", th.Class.MemberFont.Size)} {
				assert.Contains(t, c.Style, s)
			}
			sep, ok := cells[tc.sep]
			require.True(t, ok)
			assert.Equal(t, "n:order", sep.Parent)
			assert.Contains(t, sep.Style, "line;")
			assert.InDelta(t, tc.top, sep.Geometry.Y+sep.Geometry.Height/2, 1e-9)
			assert.Equal(t, 160.0, sep.Geometry.Width)
			_, stroked := styleOf(sep.Style, "strokeColor")
			assert.False(t, stroked, "an uncolored separator takes the default stroke")
			_, lettered := styleOf(c.Style, "fontColor")
			assert.False(t, lettered, "an uncolored compartment takes the default text color")
		})
	}
	lane, _ := styleOf(box.Style, "swimlaneFillColor")
	assert.Equal(t, "default", lane, "an uncolored box fills its body with the default fill")

	// A colored class takes its accent as the SVG does: the box filled,
	// stroked and lettered in it, its body filled too, the separators
	// stroked and the compartments lettered in it.
	t.Run("a colored class", func(t *testing.T) {
		n := recordBox()
		n.Color = "blue"
		cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{n}}, th, nil))
		dc := theme.DeriveColors(th.Accent("blue"), th.Background, theme.ElementNode)
		for key, want := range map[string]string{"fillColor": dc.Fill, "strokeColor": dc.Stroke, "fontColor": dc.Text, "swimlaneFillColor": dc.Fill} {
			got, _ := styleOf(cells["n:order"].Style, key)
			assert.Equal(t, want, got, key)
		}
		for _, id := range []string{"n/sep/attrs:order", "n/sep/methods:order"} {
			stroke, _ := styleOf(cells[id].Style, "strokeColor")
			assert.Equal(t, dc.Stroke, stroke, id)
		}
		for _, id := range []string{"n/attrs:order", "n/methods:order"} {
			text, _ := styleOf(cells[id].Style, "fontColor")
			assert.Equal(t, dc.Text, text, id)
		}
	})
}

func TestExportClass_RelationEnds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     model.Relation
		directed bool
		start    string
		dashed   bool
	}{
		{"inheritance", model.RelationInheritance, false, "startArrow=block;startFill=0;startSize=12;", false},
		{"realization", model.RelationRealization, false, "startArrow=block;startFill=0;startSize=12;", true},
		{"aggregation", model.RelationAggregation, false, "startArrow=diamondThin;startFill=0;startSize=14;", false},
		{"composition", model.RelationComposition, false, "startArrow=diamondThin;startFill=1;startSize=14;", false},
		{"association", model.RelationAssociation, false, "startArrow=none;", false},
		{"directed association", model.RelationAssociation, true, "startArrow=none;", false},
		{"dependency", model.RelationDependency, true, "startArrow=none;", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Every relation parses as forward: the ends come from the
			// relation, never from the flow direction.
			pg := &model.PositionedGraph{
				Nodes: []model.PositionedNode{plainClass("a", 100, 40), plainClass("b", 100, 200)},
				Edges: []model.PositionedEdge{{ID: "r", From: "a", To: "b", Direction: model.EdgeForward,
					Relation: tc.kind, Directed: tc.directed, Points: []model.Point{{X: 100, Y: 55}, {X: 100, Y: 185}}}},
			}
			style := cellMap(t, Export(pg, themetest.Default(), nil))["e:r"].Style
			assert.Contains(t, style, tc.start)
			if tc.dashed {
				assert.Contains(t, style, "dashed=1;")
			} else {
				assert.NotContains(t, style, "dashed=1;")
			}
			if tc.directed {
				assert.Contains(t, style, "endArrow=block;endFill=1;")
			} else {
				assert.Contains(t, style, "endArrow=none;")
			}
		})
	}
}

func cardGraph() *model.PositionedGraph {
	return &model.PositionedGraph{
		Nodes: []model.PositionedNode{plainClass("a", 100, 40), plainClass("b", 100, 200)},
		Edges: []model.PositionedEdge{
			{ID: "r", From: "a", To: "b", Direction: model.EdgeForward, Relation: model.RelationAssociation,
				Points:   []model.Point{{X: 100, Y: 55}, {X: 100, Y: 185}},
				FromCard: &model.EndLabel{Text: "1", Pos: &model.Point{X: 110, Y: 66}, Width: 8, Height: 16},
				ToCard:   &model.EndLabel{Text: "0..*\nmany", Pos: &model.Point{X: 118, Y: 170}, Width: 30, Height: 31}},
			// An edge without an id, a cardinality the layout did not place.
			{From: "b", To: "a", Direction: model.EdgeForward, Relation: model.RelationAssociation,
				Points:   []model.Point{{X: 120, Y: 185}, {X: 120, Y: 55}},
				FromCard: &model.EndLabel{Text: "2", Pos: &model.Point{X: 130, Y: 175}, Width: 8, Height: 16},
				ToCard:   &model.EndLabel{Text: "3", Width: 8, Height: 16}},
		},
	}
}

func TestExportClass_Cardinalities(t *testing.T) {
	th := themetest.Default()
	cells := cellMap(t, Export(cardGraph(), th, nil))
	for _, tc := range []struct {
		id, text string
		at       model.Point
	}{
		{"c:r/from", "1", model.Point{X: 110, Y: 66}},
		{"c:r/to", "0..*\nmany", model.Point{X: 118, Y: 170}},
		{"c#1/from", "2", model.Point{X: 130, Y: 175}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			c, ok := cells[tc.id]
			require.True(t, ok)
			assert.Equal(t, tc.text, c.Value, "plain text, its linefeed kept")
			assert.Equal(t, layerCell, c.Parent, "unbound, on the page")
			assert.NotContains(t, c.Style, "html=1")
			assert.Contains(t, c.Style, fmt.Sprintf("fontSize=%g;", th.Edge.LabelFont.Size))
			g := c.Geometry
			assert.InDelta(t, tc.at.X, g.X+g.Width/2, 0.06)
			assert.InDelta(t, tc.at.Y, g.Y+g.Height/2, 0.06)
		})
	}
	_, ok := cells["c#1/to"]
	assert.False(t, ok, "a cardinality without a spot has no cell")
}

// The SVG draws a stereotype at the node font's weight: under a theme
// whose node font is bold, the stereotype keeps the swimlane's bold.
func TestExportClass_AStereotypeUnderABoldNodeFont(t *testing.T) {
	th := themetest.Default()
	th.Node.Font.Weight = 700
	cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{recordBox()}}, th, nil))
	assert.Equal(t, `<font style="font-size:12px">«abstract»</font><br><i>Order</i>`, cells["n:order"].Value)
}

func TestExportClass_HeaderAndMembersAreEscaped(t *testing.T) {
	n := plainClass("repo", 100, 60)
	n.Height = 57
	n.Members.Header = []model.PositionedLine{{Text: "«a&b»", Stereotype: true}, {Text: "Repo<T>"}}
	n.Members.Attributes = []model.PositionedLine{{Text: "+ a & b: <i>"}}
	cells := cellMap(t, Export(&model.PositionedGraph{Nodes: []model.PositionedNode{n}}, themetest.Default(), nil))
	assert.Equal(t, `<font style="font-size:12px;font-weight:normal">«a&amp;b»</font><br>Repo&lt;T&gt;`, cells["n:repo"].Value)
	assert.Equal(t, "+ a &amp; b: &lt;i&gt;", cells["n/attrs:repo"].Value)
}

func TestExportClass_AMemberlessClassHasNoCompartments(t *testing.T) {
	methodsOnly := plainClass("b", 200, 60)
	methodsOnly.Members.Methods = []model.PositionedLine{{Text: "+ run()"}}
	pg := &model.PositionedGraph{Nodes: []model.PositionedNode{plainClass("a", 60, 60), methodsOnly}}
	cells := cellMap(t, Export(pg, themetest.Default(), nil))
	require.Contains(t, cells, "n:a")
	assert.Equal(t, "a", cells["n:a"].Value)
	assert.Contains(t, cells["n:a"].Style, "startSize=30;", "the header is the whole box")
	for _, id := range []string{"n/attrs:a", "n/methods:a", "n/sep/attrs:a", "n/sep/methods:a", "n/attrs:b", "n/sep/attrs:b"} {
		assert.NotContains(t, cells, id)
	}
	assert.Contains(t, cells, "n/methods:b", "a class with methods only has that compartment")
	assert.Contains(t, cells, "n/sep/methods:b")
}

func TestExportClass_Legend(t *testing.T) {
	th := themetest.Default()
	pg := &model.PositionedGraph{Width: 300, Height: 200, Nodes: []model.PositionedNode{plainClass("a", 60, 60)},
		Legend: []model.LegendEntry{{Kind: "inheritance", Label: "is-a"}, {Kind: "composition", Label: ""}, {Kind: "dependency", Label: "dependency"}}}
	c, ok := cellMap(t, Export(pg, th, nil))["legend"]
	require.True(t, ok)
	text := "inheritance: is-a\ndependency"
	assert.Equal(t, text, c.Value, "a hidden entry is left out")
	assert.NotContains(t, c.Style, "html=1")
	assert.Contains(t, c.Style, "align=left;")
	assert.Contains(t, c.Style, fmt.Sprintf("fontSize=%g;", th.Edge.LabelFont.Size))
	assert.Equal(t, 220.0, c.Geometry.Y, "20 px under the diagram")
	w, h := font.MeasureText(text, th.Edge.LabelFont.Size, th.Edge.LabelFont.Family)
	assert.InDelta(t, w, c.Geometry.Width, 0.06)
	assert.InDelta(t, h, c.Geometry.Height, 0.06)

	pg.Legend = nil
	assert.NotContains(t, cellMap(t, Export(pg, th, nil)), "legend", "no legend, no cell")
}

// A class's parts and a relation's cardinalities have ids of their own
// kinds, so ids shaped like theirs meet none of them.
func TestExportClass_EveryCellIDIsUnique(t *testing.T) {
	pg := cardGraph()
	pg.Nodes[0].Members.Attributes = []model.PositionedLine{{Text: "x"}}
	box := recordBox()
	box.ID = "a/attrs"
	pg.Nodes = append(pg.Nodes, recordBox(), box)
	pg.Edges = append(pg.Edges, model.PositionedEdge{ID: "r/from", From: "a", To: "b", Relation: model.RelationAssociation,
		Points:   []model.Point{{X: 90, Y: 55}, {X: 90, Y: 185}},
		FromCard: &model.EndLabel{Text: "1", Pos: &model.Point{X: 80, Y: 66}, Width: 8, Height: 16}})
	var file mxFile
	require.NoError(t, xml.Unmarshal(Export(pg, themetest.Default(), nil), &file))
	ids := map[string]bool{}
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		assert.False(t, ids[c.ID], "duplicate id %q", c.ID)
		ids[c.ID] = true
	}
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if c.Parent != "" {
			assert.True(t, ids[c.Parent], "%q's parent %q", c.ID, c.Parent)
		}
	}
}
