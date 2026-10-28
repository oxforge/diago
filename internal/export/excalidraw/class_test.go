package excalidraw

import (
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

func elementMap(t *testing.T, pg *model.PositionedGraph) map[string]testElement {
	t.Helper()
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	m := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		m[el.ID] = el
	}
	return m
}

// lineMiddles is the y of the middle of each line of a text element.
func lineMiddles(el testElement, lines int) []float64 {
	out := make([]float64, lines)
	for i := range out {
		out[i] = el.Y + (float64(i)+0.5)*el.LineHeight*float64(el.FontSize)
	}
	return out
}

func TestExportClass_ARecordBox(t *testing.T) {
	th := themetest.Default()
	els := elementMap(t, &model.PositionedGraph{Nodes: []model.PositionedNode{recordBox()}})

	box := els["n:order"]
	assert.Equal(t, "rectangle", box.Type)
	assert.Equal(t, [4]float64{20, 40, 160, 117}, [4]float64{box.X, box.Y, box.Width, box.Height})
	assert.Nil(t, box.Roundness, "a record box is square-cornered")

	// The header is one centered text, its lines where the SVG draws them:
	// y0 + ClassPadY + HLH/2 + i·HLH.
	header := els["nt:order"]
	assert.Equal(t, "«abstract»\nOrder", header.Text)
	assert.Equal(t, "center", header.TextAlign)
	assert.Equal(t, int(th.Node.Font.Size), header.FontSize)
	assert.Nil(t, header.ContainerID, "unbound, so it keeps its spot")
	assert.Equal(t, [2]float64{20, 160}, [2]float64{header.X, header.Width})
	assert.InDeltaSlice(t, []float64{55, 73}, lineMiddles(header, 2), 0.06)
	assert.InDelta(t, 36, header.Height, 0.06)

	// Each compartment is one left-aligned text ClassPadX in, its lines at
	// top + ClassPadY + MLH/2 + j·MLH, with a separator line on its top.
	for _, tc := range []struct {
		comp, sep, text string
		top             float64
		middles         []float64
	}{
		{"n/attrs:order", "n/sep/attrs:order", "- id: string\n+ count: int", 88, []float64{101.5, 116.5}},
		{"n/methods:order", "n/sep/methods:order", "+ total(): Money", 130, []float64{143.5}},
	} {
		t.Run(tc.comp, func(t *testing.T) {
			c := els[tc.comp]
			assert.Equal(t, "text", c.Type)
			assert.Equal(t, tc.text, c.Text)
			assert.Equal(t, "left", c.TextAlign)
			assert.Equal(t, int(th.Class.MemberFont.Size), c.FontSize)
			assert.Equal(t, 30.0, c.X, "ClassPadX in")
			assert.InDeltaSlice(t, tc.middles, lineMiddles(c, len(tc.middles)), 0.06)
			sep := els[tc.sep]
			assert.Equal(t, "line", sep.Type)
			assert.Equal(t, [2]float64{20, tc.top}, [2]float64{sep.X, sep.Y})
			assert.Equal(t, [][]float64{{0, 0}, {160, 0}}, sep.Points)
		})
	}

	// The parts move with the box: they share its groupIds, the class's
	// own first.
	for _, id := range []string{"n:order", "nt:order", "n/attrs:order", "n/sep/attrs:order", "n/methods:order", "n/sep/methods:order"} {
		assert.Equal(t, []string{"order"}, els[id].GroupIDs, id)
	}
	assert.Equal(t, "transparent", box.BackgroundColor, "an uncolored box is not filled")

	// A colored class takes its accent as the SVG does: the box filled and
	// stroked in it, the separators stroked and the header and compartments
	// lettered in it.
	t.Run("a colored class", func(t *testing.T) {
		n := recordBox()
		n.Color = "blue"
		els := elementMap(t, &model.PositionedGraph{Nodes: []model.PositionedNode{n}})
		dc := theme.DeriveColors(th.Accent("blue"), th.Background, theme.ElementNode)
		assert.Equal(t, [2]string{dc.Fill, dc.Stroke}, [2]string{els["n:order"].BackgroundColor, els["n:order"].StrokeColor})
		for _, id := range []string{"n/sep/attrs:order", "n/sep/methods:order"} {
			assert.Equal(t, dc.Stroke, els[id].StrokeColor, id)
		}
		for _, id := range []string{"nt:order", "n/attrs:order", "n/methods:order"} {
			assert.Equal(t, dc.Text, els[id].StrokeColor, id)
		}
	})
}

func TestExportClass_ARecordBoxInAPackage(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes:  []model.PositionedNode{recordBox()},
		Groups: []model.PositionedGroup{{ID: "domain", X: 0, Y: 0, Width: 200, Height: 200, Depth: 1, Contains: []string{"order"}}},
	}
	els := elementMap(t, pg)
	for _, id := range []string{"n:order", "nt:order", "n/attrs:order", "n/sep/methods:order"} {
		assert.Equal(t, []string{"order", "domain"}, els[id].GroupIDs, id)
	}
}

func TestExportClass_RelationEnds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     model.Relation
		directed bool
		start    string // "" for none
		dashed   bool
	}{
		{"inheritance", model.RelationInheritance, false, "triangle_outline", false},
		{"realization", model.RelationRealization, false, "triangle_outline", true},
		{"aggregation", model.RelationAggregation, false, "diamond_outline", false},
		{"composition", model.RelationComposition, false, "diamond", false},
		{"association", model.RelationAssociation, false, "", false},
		{"directed association", model.RelationAssociation, true, "", false},
		{"dependency", model.RelationDependency, true, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Every relation parses as forward: the ends come from the
			// relation, never from the flow direction.
			pg := &model.PositionedGraph{
				Nodes: []model.PositionedNode{plainClass("a", 100, 40), plainClass("b", 100, 200)},
				Edges: []model.PositionedEdge{{ID: "r", From: "a", To: "b", Direction: model.EdgeForward,
					Relation: tc.kind, Directed: tc.directed, Points: []model.Point{{X: 100, Y: 55}, {X: 100, Y: 185}}}},
			}
			a := elementMap(t, pg)["e:r"]
			if tc.start == "" {
				assert.Nil(t, a.StartArrowhead)
			} else if assert.NotNil(t, a.StartArrowhead) {
				assert.Equal(t, tc.start, *a.StartArrowhead)
			}
			if tc.directed {
				if assert.NotNil(t, a.EndArrowhead) {
					assert.Equal(t, "triangle", *a.EndArrowhead)
				}
			} else {
				assert.Nil(t, a.EndArrowhead)
			}
			want := "solid"
			if tc.dashed {
				want = "dashed"
			}
			assert.Equal(t, want, a.StrokeStyle)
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
	els := elementMap(t, cardGraph())
	for _, tc := range []struct {
		id, text string
		at       model.Point
		lines    int
	}{
		{"c:r/from", "1", model.Point{X: 110, Y: 66}, 1},
		{"c:r/to", "0..*\nmany", model.Point{X: 118, Y: 170}, 2},
		{"c#1/from", "2", model.Point{X: 130, Y: 175}, 1},
	} {
		t.Run(tc.id, func(t *testing.T) {
			c, ok := els[tc.id]
			require.True(t, ok)
			assert.Equal(t, "text", c.Type)
			assert.Equal(t, tc.text, c.Text)
			assert.Nil(t, c.ContainerID, "unbound")
			assert.Equal(t, int(th.Edge.LabelFont.Size), c.FontSize)
			assert.InDelta(t, float64(tc.lines)*1.25*th.Edge.LabelFont.Size, c.Height, 0.06)
			assert.InDelta(t, tc.at.X, c.X+c.Width/2, 0.06)
			assert.InDelta(t, tc.at.Y, c.Y+c.Height/2, 0.06)
		})
	}
	_, ok := els["c#1/to"]
	assert.False(t, ok, "a cardinality without a spot has no element")
}

func TestExportClass_AMemberlessClassHasNoCompartments(t *testing.T) {
	methodsOnly := plainClass("b", 200, 60)
	methodsOnly.Members.Methods = []model.PositionedLine{{Text: "+ run()"}}
	els := elementMap(t, &model.PositionedGraph{Nodes: []model.PositionedNode{plainClass("a", 60, 60), methodsOnly}})
	require.Contains(t, els, "n:a")
	assert.Equal(t, "a", els["nt:a"].Text)
	for _, id := range []string{"n/attrs:a", "n/methods:a", "n/sep/attrs:a", "n/sep/methods:a", "n/attrs:b", "n/sep/attrs:b"} {
		assert.NotContains(t, els, id)
	}
	assert.Contains(t, els, "n/methods:b", "a class with methods only has that compartment")
	assert.Contains(t, els, "n/sep/methods:b")
}

func TestExportClass_Legend(t *testing.T) {
	th := themetest.Default()
	pg := &model.PositionedGraph{Width: 300, Height: 200, Nodes: []model.PositionedNode{plainClass("a", 60, 60)},
		Legend: []model.LegendEntry{{Kind: "inheritance", Label: "is-a"}, {Kind: "composition", Label: ""}, {Kind: "dependency", Label: "dependency"}}}
	l, ok := elementMap(t, pg)["legend"]
	require.True(t, ok)
	text := "inheritance: is-a\ndependency"
	assert.Equal(t, "text", l.Type)
	assert.Equal(t, text, l.Text, "a hidden entry is left out")
	assert.Equal(t, "left", l.TextAlign)
	assert.Equal(t, int(th.Edge.LabelFont.Size), l.FontSize)
	assert.Equal(t, 220.0, l.Y, "20 px under the diagram")
	assert.InDelta(t, 2*1.25*th.Edge.LabelFont.Size, l.Height, 0.06)
	w, _ := font.MeasureText(text, th.Edge.LabelFont.Size, th.Edge.LabelFont.Family)
	assert.InDelta(t, w, l.Width, 0.06)

	pg.Legend = nil
	assert.NotContains(t, elementMap(t, pg), "legend", "no legend, no element")
}

// A class's parts and a relation's cardinalities have ids of their own
// kinds, so ids shaped like theirs meet none of them, and every reference
// resolves.
func TestExportClass_EveryElementIDIsUnique(t *testing.T) {
	pg := cardGraph()
	pg.Nodes[0].Members.Attributes = []model.PositionedLine{{Text: "x"}}
	box := recordBox()
	box.ID = "a/attrs"
	pg.Nodes = append(pg.Nodes, recordBox(), box)
	pg.Edges = append(pg.Edges, model.PositionedEdge{ID: "r/from", From: "a", To: "b", Relation: model.RelationAssociation,
		Points:   []model.Point{{X: 90, Y: 55}, {X: 90, Y: 185}},
		FromCard: &model.EndLabel{Text: "1", Pos: &model.Point{X: 80, Y: 66}, Width: 8, Height: 16}})
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	doc := parseDoc(t, data)
	ids := map[string]bool{}
	for _, el := range doc.Elements {
		assert.False(t, ids[el.ID], "duplicate id %q", el.ID)
		ids[el.ID] = true
	}
	for _, el := range doc.Elements {
		if el.ContainerID != nil {
			assert.True(t, ids[*el.ContainerID], "%q's container %q", el.ID, *el.ContainerID)
		}
		for _, b := range el.BoundElements {
			assert.True(t, ids[b.ID], "%q binds %q", el.ID, b.ID)
		}
		for _, b := range []*binding{el.StartBinding, el.EndBinding} {
			if b != nil {
				assert.True(t, ids[b.ElementID], "%q binds to %q", el.ID, b.ElementID)
			}
		}
	}
}
