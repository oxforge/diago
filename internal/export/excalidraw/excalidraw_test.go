package excalidraw

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExport_EndsInOneNewline: the file ends in a newline, as a text file
// does.
func TestExport_EndsInOneNewline(t *testing.T) {
	data, err := Export(&model.PositionedGraph{}, themetest.Default(), nil)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(string(data), "]\n}\n"), "%q", data[max(0, len(data)-16):])
}

func TestSingleNode(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "Node A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 120, Height: 60},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	if doc.Type != "excalidraw" || doc.Version != 2 {
		t.Fatalf("unexpected type/version: %s/%d", doc.Type, doc.Version)
	}

	// Should have exactly 2 elements: shape + text.
	if len(doc.Elements) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(doc.Elements))
	}

	shape := findElement(doc.Elements, shapeID("a"))
	if shape == nil {
		t.Fatal("shape element not found")
	}
	if shape.Type != "rectangle" {
		t.Errorf("expected rectangle, got %s", shape.Type)
	}
	// Center (100,50) with size (120,60) -> top-left (40, 20).
	if shape.X != 40 || shape.Y != 20 {
		t.Errorf("expected x=40 y=20, got x=%v y=%v", shape.X, shape.Y)
	}
	if shape.Width != 120 || shape.Height != 60 {
		t.Errorf("expected 120x60, got %vx%v", shape.Width, shape.Height)
	}

	text := findElement(doc.Elements, nodeTextID("a"))
	if text == nil {
		t.Fatal("text element not found")
	}
	if text.Type != "text" {
		t.Errorf("expected text, got %s", text.Type)
	}
	if text.Text != "Node A" {
		t.Errorf("expected label 'Node A', got %q", text.Text)
	}
	if text.ContainerID == nil || *text.ContainerID != shapeID("a") {
		t.Error("text containerId should reference shape")
	}

	// Shape should have text in boundElements.
	if len(shape.BoundElements) == 0 {
		t.Fatal("shape should have boundElements")
	}
	found := false
	for _, b := range shape.BoundElements {
		if b.ID == nodeTextID("a") && b.Type == "text" {
			found = true
		}
	}
	if !found {
		t.Error("shape boundElements missing nt:a")
	}
}

func TestTwoNodesWithEdge(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{
				From: "a", To: "b", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{{X: 100, Y: 70}, {X: 100, Y: 180}},
			},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)

	// 2 shapes + 2 texts + 1 arrow = 5.
	if len(doc.Elements) != 5 {
		t.Fatalf("expected 5 elements, got %d", len(doc.Elements))
	}

	arrow := findElement(doc.Elements, "e#0")
	if arrow == nil {
		t.Fatal("arrow not found")
	}
	if arrow.Type != "arrow" {
		t.Errorf("expected arrow, got %s", arrow.Type)
	}

	// Arrow x,y should be first point.
	if arrow.X != 100 || arrow.Y != 70 {
		t.Errorf("expected arrow at 100,70 got %v,%v", arrow.X, arrow.Y)
	}

	// Points should be relative.
	if len(arrow.Points) != 2 {
		t.Fatalf("expected 2 points, got %d", len(arrow.Points))
	}
	if arrow.Points[0][0] != 0 || arrow.Points[0][1] != 0 {
		t.Error("first point should be [0,0]")
	}
	if arrow.Points[1][0] != 0 || arrow.Points[1][1] != 110 {
		t.Errorf("second point should be [0,110], got %v", arrow.Points[1])
	}

	// Check bindings.
	if arrow.StartBinding == nil || arrow.StartBinding.ElementID != shapeID("a") {
		t.Error("startBinding should reference 'a'")
	}
	if arrow.EndBinding == nil || arrow.EndBinding.ElementID != shapeID("b") {
		t.Error("endBinding should reference 'b'")
	}

	// Check arrowheads for forward direction.
	if arrow.StartArrowhead != nil {
		t.Error("forward edge should have nil startArrowhead")
	}
	if arrow.EndArrowhead == nil || *arrow.EndArrowhead != "triangle" {
		t.Error("forward edge should have 'arrow' endArrowhead")
	}

	// Shapes should have arrow in boundElements.
	shapeA := findElement(doc.Elements, shapeID("a"))
	if !hasBound(shapeA.BoundElements, "e#0", "arrow") {
		t.Error("shape 'a' should have e#0 in boundElements")
	}
	shapeB := findElement(doc.Elements, shapeID("b"))
	if !hasBound(shapeB.BoundElements, "e#0", "arrow") {
		t.Error("shape 'b' should have e#0 in boundElements")
	}
}

func TestDiamondShape(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "d", Label: "Decision", Shape: model.ShapeDiamond, X: 50, Y: 50, Width: 80, Height: 80},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	shape := findElement(doc.Elements, shapeID("d"))
	if shape.Type != "diamond" {
		t.Errorf("expected diamond, got %s", shape.Type)
	}
}

func TestCircleShape(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "c", Label: "Circle", Shape: model.ShapeCircle, X: 50, Y: 50, Width: 60, Height: 60},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	shape := findElement(doc.Elements, shapeID("c"))
	if shape.Type != "ellipse" {
		t.Errorf("expected ellipse, got %s", shape.Type)
	}
}

func TestLossyShapes(t *testing.T) {
	for _, s := range []model.Shape{model.ShapeCylinder, model.ShapeHexagon, model.ShapeParallelogram} {
		pg := &model.PositionedGraph{
			Nodes: []model.PositionedNode{
				{ID: "n", Label: "N", Shape: s, X: 50, Y: 50, Width: 80, Height: 40},
			},
		}
		data, err := Export(pg, themetest.Default(), nil)
		if err != nil {
			t.Fatal(err)
		}
		doc := parseDoc(t, data)
		shape := findElement(doc.Elements, shapeID("n"))
		if shape.Type != "rectangle" {
			t.Errorf("shape %s: expected rectangle, got %s", s, shape.Type)
		}
	}
}

func TestRoundedShape(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "r", Label: "Rounded", Shape: model.ShapeRounded, X: 50, Y: 50, Width: 80, Height: 40},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	shape := findElement(doc.Elements, shapeID("r"))
	if shape.Type != "rectangle" {
		t.Errorf("expected rectangle, got %s", shape.Type)
	}
	if shape.Roundness == nil || shape.Roundness.Type != 3 {
		t.Error("rounded shape should have roundness type 3")
	}
}

func TestEdgeWithLabel(t *testing.T) {
	lp := model.Point{X: 100, Y: 135}
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{
				From: "a", To: "b", Label: "connects",
				Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points:      []model.Point{{X: 100, Y: 70}, {X: 100, Y: 180}},
				LabelPos:    &lp,
				LabelWidth:  60,
				LabelHeight: 20,
			},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)

	labelText := findElement(doc.Elements, "le#0")
	if labelText == nil {
		t.Fatal("edge label text not found")
	}
	if labelText.Text != "connects" {
		t.Errorf("expected 'connects', got %q", labelText.Text)
	}
	if labelText.ContainerID == nil || *labelText.ContainerID != "e#0" {
		t.Error("label should have containerId = e#0")
	}

	arrow := findElement(doc.Elements, "e#0")
	if !hasBound(arrow.BoundElements, "le#0", "text") {
		t.Error("arrow should have label in boundElements")
	}
}

func TestGroups(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 60, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 150, Y: 50, Width: 60, Height: 40},
		},
		Groups: []model.PositionedGroup{
			{ID: "g1", Label: "Group 1", X: 10, Y: 10, Width: 200, Height: 100,
				Contains: []string{"a", "b"}, Depth: 1},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)

	shapeA := findElement(doc.Elements, shapeID("a"))
	if len(shapeA.GroupIDs) != 1 || shapeA.GroupIDs[0] != "g1" {
		t.Errorf("expected groupIds [g1], got %v", shapeA.GroupIDs)
	}
	textA := findElement(doc.Elements, nodeTextID("a"))
	if len(textA.GroupIDs) != 1 || textA.GroupIDs[0] != "g1" {
		t.Errorf("text should share groupIds, got %v", textA.GroupIDs)
	}

	// Group label should exist.
	grpLabel := findElement(doc.Elements, groupLabelID("g1"))
	if grpLabel == nil {
		t.Fatal("group label element not found")
	}
	if grpLabel.Text != "Group 1" {
		t.Errorf("expected 'Group 1', got %q", grpLabel.Text)
	}
}

// TestGroupTitleAtItsOffset pins a group label where the layout placed
// the title: LabelOffset from the group's left side, centered 16 px below
// its top, and above the group when the layout left it to the renderer.
func TestGroupTitleAtItsOffset(t *testing.T) {
	label := func(offset float64) *testElement {
		pg := &model.PositionedGraph{
			Groups: []model.PositionedGroup{
				{ID: "g1", Label: "Group 1", X: 10, Y: 10, Width: 200, Height: 100, Depth: 1,
					LabelWidth: 50, LabelHeight: 15, LabelOffset: offset},
			},
		}
		data, err := Export(pg, themetest.Default(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return findElement(parseDoc(t, data).Elements, groupLabelID("g1"))
	}
	if l := label(120); l == nil || l.X != 130 || l.Y != 18.5 || l.Width != 50 {
		t.Errorf("placed title: want x=130 y=18.5 width=50, got %+v", l)
	}
	if l := label(0); l == nil || l.X != 10 || l.Y != -5 || l.Width != 200 {
		t.Errorf("default: want x=10 y=-5 width=200, got %+v", l)
	}
}

// TestGroupTitle_ATwoLineTitle: a group title broken at "\n" reaches its
// text element with the "\n", the element and its backing 1.25 times the
// font size (12) tall per line; placed, its first line keeps the one-line title's middle, 16 px
// below the group's top, and left to the renderer the block ends where
// the group starts.
func TestGroupTitle_ATwoLineTitle(t *testing.T) {
	export := func(offset float64) (backing, label *testElement) {
		pg := &model.PositionedGraph{
			Groups: []model.PositionedGroup{
				{ID: "g1", Label: "Group\none", X: 10, Y: 10, Width: 200, Height: 100, Depth: 1,
					LabelWidth: 50, LabelHeight: 30, LabelOffset: offset},
			},
		}
		data, err := Export(pg, themetest.Default(), nil)
		require.NoError(t, err)
		els := parseDoc(t, data).Elements
		return findElement(els, groupBackingID("g1")), findElement(els, groupLabelID("g1"))
	}
	b, l := export(120)
	require.NotNil(t, l)
	require.NotNil(t, b)
	assert.Equal(t, "Group\none", l.Text, "the title keeps its \\n")
	assert.Equal(t, [4]float64{130, 18.5, 50, 30}, [4]float64{l.X, l.Y, l.Width, l.Height}, "the placed title: two 15 px lines (size 12), the first centered 16 px below the top")
	assert.Equal(t, [2]float64{18.5, 30}, [2]float64{b.Y, b.Height}, "its backing")
	b, l = export(0)
	assert.Equal(t, [4]float64{10, -20, 200, 30}, [4]float64{l.X, l.Y, l.Width, l.Height}, "the default slot, above the group")
	assert.Equal(t, [2]float64{-20, 30}, [2]float64{b.Y, b.Height}, "its backing")
}

// TestGroupTitleInFront pins the title layer (C13): a group's label
// follows every arrow, right after a backing rectangle in the canvas
// background, 4 px wider than the title on each side, that gaps an arrow
// under it; a title without its measured extents gets no backing.
func TestGroupTitleInFront(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 10, Width: 60, Height: 20},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 90, Width: 60, Height: 40},
		},
		Edges: []model.PositionedEdge{{ID: "a->b#0", From: "a", To: "b", Label: "go",
			Points: []model.Point{{X: 100, Y: 20}, {X: 100, Y: 70}}}},
		Groups: []model.PositionedGroup{
			{ID: "g1", Label: "Group 1", X: 10, Y: 10, Width: 200, Height: 140, Contains: []string{"b"}, Depth: 1,
				LabelWidth: 50, LabelHeight: 15, LabelOffset: 80, LabelBlocked: true},
		},
	}
	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}
	els := parseDoc(t, data).Elements
	index := func(id string) int {
		for i, el := range els {
			if el.ID == id {
				return i
			}
		}
		return -1
	}
	backing, label := index(groupBackingID("g1")), index(groupLabelID("g1"))
	if backing < 0 || label != backing+1 {
		t.Fatalf("want the backing right before the label, got %d and %d", backing, label)
	}
	for _, id := range []string{"e:a->b#0", "le:a->b#0"} {
		if i := index(id); i < 0 || i > backing {
			t.Errorf("%s at %d, want before the backing at %d", id, i, backing)
		}
	}
	b, l := els[backing], els[label]
	if b.Type != "rectangle" || b.BackgroundColor != "#ffffff" || b.StrokeWidth != 0 || b.Roughness != 0 {
		t.Errorf("backing: want a white rectangle without stroke or roughness, got %+v", b)
	}
	if b.X != l.X-4 || b.Y != l.Y || b.Width != 58 || b.Height != 15 {
		t.Errorf("backing: want x=%g y=%g width=58 height=15, got %+v", l.X-4, l.Y, b)
	}
	if len(b.GroupIDs) != 1 || b.GroupIDs[0] != "g1" {
		t.Errorf("backing: want the label's groupIds [g1], got %v", b.GroupIDs)
	}

	pg.Groups[0].LabelWidth = 0
	data, err = Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if findElement(parseDoc(t, data).Elements, groupBackingID("g1")) != nil {
		t.Error("a title without extents gets no backing")
	}
}

func TestNestedGroups(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 60, Height: 40},
		},
		Groups: []model.PositionedGroup{
			{ID: "outer", Label: "Outer", X: 0, Y: 0, Width: 300, Height: 200,
				Contains: []string{}, Children: []string{"inner"}, Depth: 1},
			{ID: "inner", Label: "Inner", X: 10, Y: 10, Width: 200, Height: 100,
				Contains: []string{"a"}, Depth: 2},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)

	shapeA := findElement(doc.Elements, shapeID("a"))
	// Node 'a' is in 'inner' which is child of 'outer'.
	// groupIds should be [inner, outer].
	if len(shapeA.GroupIDs) != 2 {
		t.Fatalf("expected 2 groupIds, got %d: %v", len(shapeA.GroupIDs), shapeA.GroupIDs)
	}
	if shapeA.GroupIDs[0] != "inner" || shapeA.GroupIDs[1] != "outer" {
		t.Errorf("expected [inner, outer], got %v", shapeA.GroupIDs)
	}
}

func TestEdgeDirectionBackward(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 60, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 150, Y: 50, Width: 60, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Direction: model.EdgeBackward,
				Points: []model.Point{{X: 80, Y: 50}, {X: 120, Y: 50}}},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	arrow := findElement(doc.Elements, "e#0")
	if arrow.StartArrowhead == nil || *arrow.StartArrowhead != "triangle" {
		t.Error("backward should have start arrowhead")
	}
	if arrow.EndArrowhead != nil {
		t.Error("backward should have nil end arrowhead")
	}
}

func TestEdgeDirectionBoth(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 60, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 150, Y: 50, Width: 60, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Direction: model.EdgeBoth,
				Points: []model.Point{{X: 80, Y: 50}, {X: 120, Y: 50}}},
		},
	}

	data, err := Export(pg, themetest.Default(), nil)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseDoc(t, data)
	arrow := findElement(doc.Elements, "e#0")
	if arrow.StartArrowhead == nil || *arrow.StartArrowhead != "triangle" {
		t.Error("both should have start arrowhead")
	}
	if arrow.EndArrowhead == nil || *arrow.EndArrowhead != "triangle" {
		t.Error("both should have end arrowhead")
	}
}

func TestEdgeStyles(t *testing.T) {
	tests := []struct {
		style      model.EdgeStyle
		wantStroke string
		wantWidth  float64
	}{
		{model.EdgeSolid, "solid", 2},
		{model.EdgeDashed, "dashed", 2},
		{model.EdgeDotted, "dotted", 2},
		{model.EdgeThick, "solid", 4},
	}
	for _, tt := range tests {
		pg := &model.PositionedGraph{
			Nodes: []model.PositionedNode{
				{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 60, Height: 40},
				{ID: "b", Label: "B", Shape: model.ShapeRect, X: 150, Y: 50, Width: 60, Height: 40},
			},
			Edges: []model.PositionedEdge{
				{From: "a", To: "b", Style: tt.style, Direction: model.EdgeForward,
					Points: []model.Point{{X: 80, Y: 50}, {X: 120, Y: 50}}},
			},
		}
		data, err := Export(pg, themetest.Default(), nil)
		if err != nil {
			t.Fatal(err)
		}
		doc := parseDoc(t, data)
		arrow := findElement(doc.Elements, "e#0")
		if arrow.StrokeStyle != tt.wantStroke {
			t.Errorf("style %s: expected strokeStyle %q, got %q", tt.style, tt.wantStroke, arrow.StrokeStyle)
		}
		if arrow.StrokeWidth != tt.wantWidth {
			t.Errorf("style %s: expected strokeWidth %v, got %v", tt.style, tt.wantWidth, arrow.StrokeWidth)
		}
	}
}

// --- Helpers ---

type testDoc struct {
	Type     string        `json:"type"`
	Version  int           `json:"version"`
	Elements []testElement `json:"elements"`
}

type testElement struct {
	Type            string      `json:"type"`
	ID              string      `json:"id"`
	X               float64     `json:"x"`
	Y               float64     `json:"y"`
	Width           float64     `json:"width"`
	Height          float64     `json:"height"`
	Text            string      `json:"text"`
	FontSize        int         `json:"fontSize"`
	LineHeight      float64     `json:"lineHeight"`
	TextAlign       string      `json:"textAlign"`
	VerticalAlign   string      `json:"verticalAlign"`
	ContainerID     *string     `json:"containerId"`
	BoundElements   []boundRef  `json:"boundElements"`
	GroupIDs        []string    `json:"groupIds"`
	Roundness       *roundness  `json:"roundness"`
	Points          [][]float64 `json:"points"`
	StartBinding    *binding    `json:"startBinding"`
	EndBinding      *binding    `json:"endBinding"`
	StartArrowhead  *string     `json:"startArrowhead"`
	EndArrowhead    *string     `json:"endArrowhead"`
	StrokeStyle     string      `json:"strokeStyle"`
	StrokeWidth     float64     `json:"strokeWidth"`
	Roughness       int         `json:"roughness"`
	BackgroundColor string      `json:"backgroundColor"`
	StrokeColor     string      `json:"strokeColor"`
	Opacity         int         `json:"opacity"`
}

func parseDoc(t *testing.T, data []byte) testDoc {
	t.Helper()
	var doc testDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("failed to parse excalidraw JSON: %v", err)
	}
	return doc
}

func findElement(elements []testElement, id string) *testElement {
	for i := range elements {
		if elements[i].ID == id {
			return &elements[i]
		}
	}
	return nil
}

func hasBound(refs []boundRef, id, typ string) bool {
	for _, r := range refs {
		if r.ID == id && r.Type == typ {
			return true
		}
	}
	return false
}

// collidingGraph has user ids shaped like exporter-made ones: "0", "1",
// "edge_0", a group "title_0", plus an edge without an id.
func collidingGraph() *model.PositionedGraph {
	return &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "0", Label: "Start", X: 60, Y: 40, Width: 80, Height: 40},
			{ID: "1", Label: "Load", X: 60, Y: 140, Width: 80, Height: 40},
			{ID: "edge_0", Label: "E", X: 200, Y: 140, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{ID: "0->1#0", From: "0", To: "1", Points: []model.Point{{X: 60, Y: 60}, {X: 60, Y: 120}}},
			{From: "1", To: "edge_0", Points: []model.Point{{X: 100, Y: 140}, {X: 160, Y: 140}}},
		},
		Groups: []model.PositionedGroup{{ID: "title_0", Label: "T", X: 150, Y: 100, Width: 100, Height: 80, Depth: 1,
			Contains: []string{"edge_0"}, LabelWidth: 20, LabelHeight: 14}},
	}
}

func TestExport_EveryElementIDIsUniqueAndEveryReferenceResolves(t *testing.T) {
	pg := collidingGraph()
	pg.Edges = append(pg.Edges, model.PositionedEdge{ID: "loop", From: "0", To: "0",
		Points: []model.Point{{X: 100, Y: 30}, {X: 120, Y: 30}, {X: 120, Y: 50}, {X: 100, Y: 50}}})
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
		seen := map[string]bool{}
		for _, b := range el.BoundElements {
			assert.True(t, ids[b.ID], "%q binds %q", el.ID, b.ID)
			assert.False(t, seen[b.ID], "%q binds %q twice", el.ID, b.ID)
			seen[b.ID] = true
		}
		for _, b := range []*binding{el.StartBinding, el.EndBinding} {
			if b != nil {
				assert.True(t, ids[b.ElementID], "%q binds to %q", el.ID, b.ElementID)
			}
		}
	}

	// Each shape lists exactly the arrows that end on it, a self-loop once,
	// and the edge without an id is the arrow e#<its index>.
	arrows := map[string][]string{}
	for _, el := range doc.Elements {
		for _, b := range el.BoundElements {
			if b.Type == "arrow" {
				arrows[el.ID] = append(arrows[el.ID], b.ID)
			}
		}
	}
	assert.ElementsMatch(t, []string{"e:0->1#0", "e:loop"}, arrows[shapeID("0")])
	assert.ElementsMatch(t, []string{"e:0->1#0", "e#1"}, arrows[shapeID("1")])
	assert.ElementsMatch(t, []string{"e#1"}, arrows[shapeID("edge_0")])
}

func TestEdgeLabel_ATwoLineLabelKeepsItsNewline(t *testing.T) {
	lp := model.Point{X: 100, Y: 135}
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{{
			From: "a", To: "b", Label: "first\nsecond",
			Style: model.EdgeSolid, Direction: model.EdgeForward,
			Points:   []model.Point{{X: 100, Y: 70}, {X: 100, Y: 180}},
			LabelPos: &lp, LabelWidth: 60, LabelHeight: 34,
		}},
	}
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	l := findElement(parseDoc(t, data).Elements, "le#0")
	require.NotNil(t, l)
	assert.Equal(t, "first\nsecond", l.Text)
	assert.Equal(t, [4]float64{70, 120, 60, 30}, [4]float64{l.X, l.Y, l.Width, l.Height}, "two 15 px lines, centered on the label position")
}

func TestExport_DrawsTheTitle(t *testing.T) {
	f := themetest.Default().Node.Font
	for _, tc := range []struct{ title string }{{"Pipeline"}, {"A\nB"}} {
		t.Run(tc.title, func(t *testing.T) {
			data, err := Export(&model.PositionedGraph{Title: tc.title, Width: 400, Height: 200}, themetest.Default(), nil)
			require.NoError(t, err)
			el := findElement(parseDoc(t, data).Elements, "title")
			require.NotNil(t, el, "a titled graph has a title element")
			size, height, width := font.TitleBand(tc.title, f.Size, f.Family)
			assert.Equal(t, "text", el.Type)
			assert.Equal(t, tc.title, el.Text, "the linefeed is kept")
			assert.InDelta(t, (400-width)/2, el.X, 1)
			textH := float64(strings.Count(tc.title, "\n")+1) * 1.25 * math.Round(size)
			assert.InDelta(t, textH, el.Height, 1, "as tall as its text")
			assert.InDelta(t, -height+(height-textH)/2, el.Y, 1, "centered in the band")
			assert.InDelta(t, width, el.Width, 1)
			assert.Contains(t, string(data), fmt.Sprintf(`"fontSize": %d`, int(size)))
			assert.Contains(t, string(data), `"textAlign": "center"`)
		})
	}
	data, err := Export(&model.PositionedGraph{Width: 400}, themetest.Default(), nil)
	require.NoError(t, err)
	assert.Nil(t, findElement(parseDoc(t, data).Elements, "title"), "an untitled graph has none")
}

// textElement is the fields of a text element the style tests read.
type textElement struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	FontSize   int     `json:"fontSize"`
	FontFamily int     `json:"fontFamily"`
	Roughness  int     `json:"roughness"`
	Height     float64 `json:"height"`
}

func textElements(t *testing.T, data []byte) map[string]textElement {
	t.Helper()
	var doc struct {
		Elements []textElement `json:"elements"`
	}
	require.NoError(t, json.Unmarshal(data, &doc))
	m := map[string]textElement{}
	for _, el := range doc.Elements {
		m[el.ID] = el
	}
	return m
}

func styledGraph() *model.PositionedGraph {
	lp := model.Point{X: 100, Y: 135}
	return &model.PositionedGraph{
		Title: "T", Width: 300,
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{{ID: "x", From: "a", To: "b", Label: "go", Direction: model.EdgeForward,
			Points: []model.Point{{X: 100, Y: 70}, {X: 100, Y: 180}}, LabelPos: &lp, LabelWidth: 30}},
		Groups: []model.PositionedGroup{{ID: "g", Label: "G", X: 10, Y: 10, Width: 200, Height: 100,
			Contains: []string{"a"}, Depth: 1}},
	}
}

func TestExport_TextFollowsTheThemeStyle(t *testing.T) {
	sketch, err := theme.Load("sketch")
	require.NoError(t, err)
	for _, tc := range []struct {
		name      string
		th        theme.Theme
		family    int
		roughness int
		sizes     map[string]int
	}{
		{"default", themetest.Default(), 2, 0, map[string]int{"nt:a": 14, "le:x": 12, "gt:g": 12}},
		{"sketch", sketch, 1, 1, map[string]int{"nt:a": 14, "le:x": 12, "gt:g": 12}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := Export(styledGraph(), tc.th, nil)
			require.NoError(t, err)
			els := textElements(t, data)
			for id, size := range tc.sizes {
				assert.Equal(t, size, els[id].FontSize, id)
			}
			for _, id := range []string{"nt:a", "le:x", "gt:g", "title"} {
				assert.Equal(t, tc.family, els[id].FontFamily, id)
				assert.Equal(t, tc.roughness, els[id].Roughness, id)
			}
			assert.Equal(t, tc.roughness, els["n:a"].Roughness, "the shape")
			assert.Equal(t, tc.roughness, els["e:x"].Roughness, "the arrow")
		})
	}
}

func TestExport_TextHeightIsLinesTimesLineHeight(t *testing.T) {
	pg := &model.PositionedGraph{Nodes: []model.PositionedNode{
		{ID: "a", Label: "one\ntwo", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 60}}}
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	assert.InDelta(t, 35, textElements(t, data)["nt:a"].Height, 0.01, "two lines at size 14, 1.25 each")
}

func TestExport_AFilledHeadIsATriangle(t *testing.T) {
	pg := styledGraph()
	pg.Edges[0].Direction = model.EdgeBoth
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	a := findElement(parseDoc(t, data).Elements, "e:x")
	require.NotNil(t, a)
	require.NotNil(t, a.StartArrowhead)
	require.NotNil(t, a.EndArrowhead)
	assert.Equal(t, "triangle", *a.StartArrowhead)
	assert.Equal(t, "triangle", *a.EndArrowhead)
}

func TestExport_AGroupHasAFrame(t *testing.T) {
	pg := styledGraph()
	pg.Groups[0].Color = "blue"
	pg.Groups = append(pg.Groups, model.PositionedGroup{ID: "h", X: 300, Y: 10, Width: 50, Height: 50, Depth: 1})
	data, err := Export(pg, themetest.Default(), nil)
	require.NoError(t, err)
	els := parseDoc(t, data).Elements
	idx := func(id string) int {
		for i, el := range els {
			if el.ID == id {
				return i
			}
		}
		return -1
	}
	f := idx("gf:g")
	require.GreaterOrEqual(t, f, 0)
	assert.Less(t, f, idx(shapeID("a")), "before the first node")
	assert.Less(t, idx("gf:h"), idx(shapeID("a")), "an unlabelled group has a frame too")
	fr := els[f]
	assert.Equal(t, "rectangle", fr.Type)
	assert.Equal(t, [4]float64{10, 10, 200, 100}, [4]float64{fr.X, fr.Y, fr.Width, fr.Height})
	assert.Equal(t, "transparent", fr.BackgroundColor)
	assert.Equal(t, []string{"g"}, fr.GroupIDs)
	assert.NotNil(t, fr.Roundness)
	assert.NotEqual(t, "#1e1e1e", fr.StrokeColor, "a colored group's accent")
	assert.Equal(t, "#1e1e1e", els[idx("gf:h")].StrokeColor, "no accent")
}
