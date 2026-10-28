package drawio

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExport_SingleNode(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "Node A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 120, Height: 60},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	if !strings.Contains(s, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Error("missing XML declaration")
	}
	if !strings.Contains(s, `<mxfile>`) {
		t.Error("missing mxfile element")
	}
	if !strings.Contains(s, `id="n:a"`) {
		t.Error("missing node ID")
	}
	if !strings.Contains(s, `value="Node A"`) {
		t.Error("missing node label")
	}
	if !strings.Contains(s, `vertex="1"`) {
		t.Error("missing vertex attribute")
	}
	// Center-based to top-left: x=100-60=40, y=50-30=20
	if !strings.Contains(s, `x="40"`) || !strings.Contains(s, `y="20"`) {
		t.Errorf("incorrect geometry, expected x=40 y=20, got:\n%s", s)
	}
	if !strings.Contains(s, `width="120"`) || !strings.Contains(s, `height="60"`) {
		t.Error("incorrect dimensions")
	}
}

func TestExport_TwoNodesWithEdge(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 150, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Label: "connects", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{{X: 100, Y: 70}, {X: 100, Y: 130}}},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	if !strings.Contains(s, `source="n:a"`) {
		t.Error("missing edge source")
	}
	if !strings.Contains(s, `target="n:b"`) {
		t.Error("missing edge target")
	}
	if !strings.Contains(s, `edge="1"`) {
		t.Error("missing edge attribute")
	}
	if !strings.Contains(s, `value="connects"`) {
		t.Error("missing edge label")
	}
	// Only 2 points = endpoints, no intermediate waypoints expected.
	if strings.Contains(s, `<Array`) {
		t.Error("should not have Array element for edge with only 2 points")
	}
}

func TestExport_AllShapeTypes(t *testing.T) {
	tests := []struct {
		shape model.Shape
		want  string
	}{
		{model.ShapeRect, "rounded=0;whiteSpace=wrap;html=1;"},
		{model.ShapeRounded, "rounded=1;whiteSpace=wrap;html=1;"},
		{model.ShapeCircle, "ellipse;whiteSpace=wrap;html=1;"},
		{model.ShapeDiamond, "rhombus;whiteSpace=wrap;html=1;"},
		{model.ShapeCylinder, "shape=cylinder3;whiteSpace=wrap;html=1;"},
		{model.ShapeHexagon, "shape=hexagon;perimeter=hexagonPerimeter2;whiteSpace=wrap;html=1;"},
		{model.ShapeParallelogram, "shape=parallelogram;perimeter=parallelogramPerimeter;whiteSpace=wrap;html=1;"},
	}

	for _, tt := range tests {
		t.Run(tt.shape.String(), func(t *testing.T) {
			pg := &model.PositionedGraph{
				Nodes: []model.PositionedNode{
					{ID: "n", Label: "N", Shape: tt.shape, X: 50, Y: 50, Width: 80, Height: 40},
				},
			}
			data := Export(pg, themetest.Default(), nil)
			if !strings.Contains(string(data), tt.want) {
				t.Errorf("shape %s: expected style %q in output", tt.shape, tt.want)
			}
		})
	}
}

func TestExport_EdgeWithWaypoints(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 250, Y: 150, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{
					{X: 90, Y: 50},   // start
					{X: 150, Y: 50},  // intermediate
					{X: 150, Y: 150}, // intermediate
					{X: 210, Y: 150}, // end
				}},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	if !strings.Contains(s, "<Array") {
		t.Error("missing Array element for waypoints")
	}
	if !strings.Contains(s, `x="150"`) {
		t.Error("missing intermediate waypoint x=150")
	}
	// Should have exactly 2 intermediate points.
	count := strings.Count(s, "<mxPoint")
	if count != 2 {
		t.Errorf("expected 2 intermediate mxPoints, got %d", count)
	}
}

func TestExport_GroupsWithChildren(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "api", Label: "API", Shape: model.ShapeRect, X: 120, Y: 80, Width: 80, Height: 40},
			{ID: "db", Label: "DB", Shape: model.ShapeCylinder, X: 120, Y: 160, Width: 80, Height: 40},
		},
		Groups: []model.PositionedGroup{
			{ID: "backend", Label: "Backend", X: 50, Y: 30, Width: 200, Height: 200,
				Contains: []string{"api", "db"}, Depth: 1},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	// Group should be a container.
	if !strings.Contains(s, `id="g:backend"`) {
		t.Error("missing group ID")
	}
	if !strings.Contains(s, "swimlane;") {
		t.Error("missing swimlane style")
	}
	if !strings.Contains(s, "container=0") && !strings.Contains(s, "collapsible=0") {
		t.Error("missing collapsible=0 style")
	}

	// Nodes should have parent=backend.
	// Check that both nodes reference the group as parent.
	if strings.Count(s, `parent="g:backend"`) != 2 {
		t.Errorf("expected 2 cells with parent=backend, got %d", strings.Count(s, `parent="g:backend"`))
	}
}

// TestExport_GroupsShallowestFirst: every group becomes a swimlane, however
// deep, and a parent's cell precedes its children's whatever the order of
// pg.Groups.
func TestExport_GroupsShallowestFirst(t *testing.T) {
	pg := &model.PositionedGraph{Groups: []model.PositionedGroup{
		{ID: "d4", X: 40, Y: 40, Width: 20, Height: 20, Depth: 4},
		{ID: "d3", X: 30, Y: 30, Width: 40, Height: 40, Children: []string{"d4"}, Depth: 3},
		{ID: "d2", X: 20, Y: 20, Width: 60, Height: 60, Children: []string{"d3"}, Depth: 2},
		{ID: "d1", X: 10, Y: 10, Width: 80, Height: 80, Children: []string{"d2"}, Depth: 1},
	}}
	var file mxFile
	require.NoError(t, xml.Unmarshal(Export(pg, themetest.Default(), nil), &file))
	var order []string
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if strings.HasPrefix(c.ID, "g:") {
			order = append(order, c.ID)
		}
	}
	assert.Equal(t, []string{"g:d1", "g:d2", "g:d3", "g:d4"}, order)
}

func TestExport_NestedGroups(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "n1", Label: "N1", Shape: model.ShapeRect, X: 120, Y: 100, Width: 60, Height: 30},
		},
		Groups: []model.PositionedGroup{
			{ID: "outer", Label: "Outer", X: 10, Y: 10, Width: 300, Height: 300,
				Contains: []string{}, Children: []string{"inner"}, Depth: 1},
			{ID: "inner", Label: "Inner", X: 50, Y: 50, Width: 200, Height: 200,
				Contains: []string{"n1"}, Depth: 2},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	// inner group should have parent=outer.
	if !strings.Contains(s, `id="g:inner"`) {
		t.Error("missing inner group")
	}
	// inner's parent should be outer.
	// Parse to verify structure.
	var file mxFile
	if err := xml.Unmarshal(data, &file); err != nil {
		t.Fatalf("failed to parse XML: %v", err)
	}

	cellMap := make(map[string]mxCell)
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		cellMap[c.ID] = c
	}

	inner := cellMap[groupCell("inner")]
	if inner.Parent != groupCell("outer") {
		t.Errorf("inner group parent = %q, want %q", inner.Parent, "outer")
	}

	n1 := cellMap[nodeCell("n1")]
	if n1.Parent != groupCell("inner") {
		t.Errorf("node n1 parent = %q, want %q", n1.Parent, "inner")
	}

	// inner group position should be relative to outer.
	if inner.Geometry == nil {
		t.Fatal("inner group has no geometry")
	}
	// inner absolute X=50, outer absolute X=10 → relative X=40
	if inner.Geometry.X != 40 {
		t.Errorf("inner group relative X = %v, want 40", inner.Geometry.X)
	}
	if inner.Geometry.Y != 40 {
		t.Errorf("inner group relative Y = %v, want 40", inner.Geometry.Y)
	}

	// n1 position should be relative to inner group.
	if n1.Geometry == nil {
		t.Fatal("n1 has no geometry")
	}
	// n1 center (120,100), size (60,30) → top-left (90, 85)
	// inner group at (50, 50) → relative (40, 35)
	if n1.Geometry.X != 40 {
		t.Errorf("n1 relative X = %v, want 40", n1.Geometry.X)
	}
	if n1.Geometry.Y != 35 {
		t.Errorf("n1 relative Y = %v, want 35", n1.Geometry.Y)
	}
}

func TestExport_EdgeStyles(t *testing.T) {
	tests := []struct {
		style model.EdgeStyle
		want  string
	}{
		{model.EdgeSolid, "endArrow=block;"},
		{model.EdgeDashed, "dashed=1;"},
		{model.EdgeDotted, "dashPattern=1 3;fixDash=1;"},
		{model.EdgeThick, "strokeWidth=3;"},
	}

	for _, tt := range tests {
		t.Run(tt.style.String(), func(t *testing.T) {
			pg := &model.PositionedGraph{
				Nodes: []model.PositionedNode{
					{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
					{ID: "b", Label: "B", Shape: model.ShapeRect, X: 200, Y: 50, Width: 80, Height: 40},
				},
				Edges: []model.PositionedEdge{
					{From: "a", To: "b", Style: tt.style, Direction: model.EdgeForward,
						Points: []model.Point{{X: 90, Y: 50}, {X: 160, Y: 50}}},
				},
			}
			data := Export(pg, themetest.Default(), nil)
			if !strings.Contains(string(data), tt.want) {
				t.Errorf("edge style %s: expected %q in output", tt.style, tt.want)
			}
		})
	}
}

func TestExport_EdgeDirections(t *testing.T) {
	tests := []struct {
		dir  model.EdgeDirection
		want string
	}{
		{model.EdgeForward, "endArrow=block;endFill=1;startArrow=none;"},
		{model.EdgeBackward, "startArrow=block;startFill=1;endArrow=none;"},
		{model.EdgeBoth, "startArrow=block;startFill=1;endArrow=block;endFill=1;"},
	}

	for _, tt := range tests {
		t.Run(tt.dir.String(), func(t *testing.T) {
			pg := &model.PositionedGraph{
				Nodes: []model.PositionedNode{
					{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
					{ID: "b", Label: "B", Shape: model.ShapeRect, X: 200, Y: 50, Width: 80, Height: 40},
				},
				Edges: []model.PositionedEdge{
					{From: "a", To: "b", Style: model.EdgeSolid, Direction: tt.dir,
						Points: []model.Point{{X: 90, Y: 50}, {X: 160, Y: 50}}},
				},
			}
			data := Export(pg, themetest.Default(), nil)
			if !strings.Contains(string(data), tt.want) {
				t.Errorf("edge direction %s: expected %q in output", tt.dir, tt.want)
			}
		})
	}
}

func TestExport_MultiLineLabel(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "n", Label: "Line 1\nLine 2", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
		},
	}
	data := Export(pg, themetest.Default(), nil)

	// The cell is html=1, so lines join with <br>.
	var file mxFile
	if err := xml.Unmarshal(data, &file); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if c.ID == nodeCell("n") {
			if c.Value != "Line 1<br>Line 2" {
				t.Errorf("label = %q, want %q", c.Value, "Line 1<br>Line 2")
			}
			return
		}
	}
	t.Error("node 'n' not found")
}

func TestExport_OnePageOfCells(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRounded, X: 200, Y: 50, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Label: "edge", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{{X: 90, Y: 50}, {X: 160, Y: 50}}},
		},
		Groups: []model.PositionedGroup{
			{ID: "g1", Label: "Group", X: 10, Y: 10, Width: 300, Height: 100,
				Contains: []string{"a", "b"}, Depth: 1},
		},
	}
	data := Export(pg, themetest.Default(), nil)

	// Strip XML header for unmarshal.
	var file mxFile
	if err := xml.Unmarshal(data, &file); err != nil {
		t.Fatalf("output is not valid XML: %v\n%s", err, string(data))
	}

	if file.Diagram.Name != "Page-1" {
		t.Errorf("diagram name = %q, want %q", file.Diagram.Name, "Page-1")
	}

	// 2 root cells + 1 group + 2 nodes + 1 edge + 1 group title = 7
	if len(file.Diagram.GraphModel.Root.Cells) != 7 {
		t.Errorf("expected 7 cells, got %d", len(file.Diagram.GraphModel.Root.Cells))
	}
}

// TestExport_EndsInOneNewline: the file ends in a newline, as a text file
// does.
func TestExport_EndsInOneNewline(t *testing.T) {
	data := string(Export(&model.PositionedGraph{}, themetest.Default(), nil))
	assert.True(t, strings.HasSuffix(data, "</mxfile>\n"), "%q", data[max(0, len(data)-16):])
}

func TestExport_EmptyGraph(t *testing.T) {
	pg := &model.PositionedGraph{}
	data := Export(pg, themetest.Default(), nil)

	// Should produce valid XML with just the 2 root cells.
	var file mxFile
	if err := xml.Unmarshal(data, &file); err != nil {
		t.Fatalf("output is not valid XML: %v", err)
	}
	if len(file.Diagram.GraphModel.Root.Cells) != 2 {
		t.Errorf("expected 2 root cells, got %d", len(file.Diagram.GraphModel.Root.Cells))
	}
}

func TestExport_EdgeExitEntryPoints(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			// Node A centered at (100,50), size 80x40 → top-left (60,30), bottom-right (140,70)
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			// Node B centered at (100,200), size 80x40
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 200, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Style: model.EdgeSolid, Direction: model.EdgeForward,
				// Exit from bottom center of A (100,70), enter top center of B (100,180)
				Points: []model.Point{{X: 100, Y: 70}, {X: 100, Y: 180}}},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	// exitX=0.50 (center), exitY=1.00 (bottom)
	if !strings.Contains(s, "exitX=0.50") || !strings.Contains(s, "exitY=1.00") {
		t.Errorf("expected exit from bottom center, got:\n%s", s)
	}
	// entryX=0.50 (center), entryY=0.00 (top)
	if !strings.Contains(s, "entryX=0.50") || !strings.Contains(s, "entryY=0.00") {
		t.Errorf("expected entry at top center, got:\n%s", s)
	}
}

func TestExport_OrthogonalEdges(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 200, Y: 150, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{{X: 50, Y: 70}, {X: 50, Y: 150}, {X: 160, Y: 150}}},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	if !strings.Contains(s, "edgeStyle=orthogonalEdgeStyle;") {
		t.Error("diago is orthogonal-only: every edge should produce orthogonalEdgeStyle in draw.io")
	}
}

func TestExport_GroupsVisibleAsSwimlane(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 80, Width: 80, Height: 40},
		},
		Groups: []model.PositionedGroup{
			{ID: "g", Label: "My Group", X: 50, Y: 30, Width: 200, Height: 150,
				Contains: []string{"a"}, Depth: 1},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	s := string(data)

	if !strings.Contains(s, "swimlane;") {
		t.Error("groups should use swimlane style to be visible in draw.io")
	}
	if !strings.Contains(s, `value="My Group"`) {
		t.Error("group label should be present")
	}
}

// TestExport_GroupTitleAtItsOffset pins a group title where the layout
// placed it: LabelOffset from the group's left side and centered 16 px
// below its top, or 8 px in when the layout left the title to the
// renderer.
func TestExport_GroupTitleAtItsOffset(t *testing.T) {
	export := func(offset float64) string {
		pg := &model.PositionedGraph{
			Groups: []model.PositionedGroup{
				{ID: "g", Label: "My Group", X: 50, Y: 30, Width: 200, Height: 150, Depth: 1,
					LabelWidth: 60, LabelHeight: 15, LabelOffset: offset},
			},
		}
		return string(Export(pg, themetest.Default(), nil))
	}
	assert.Contains(t, export(40), `<mxGeometry x="90" y="38.5" width="60" height="15" as="geometry">`, "the placed title")
	assert.Contains(t, export(0), `<mxGeometry x="58" y="38.5" width="60" height="15" as="geometry">`, "the renderer's default slot")
}

// TestExport_ATwoLineGroupTitle: a group title broken at "\n" reaches its
// text cell's value with the "\n", and its geometry spans both lines from
// half a line above the middle of the first, which stays 16 px below the
// group's top, as a one-line title's does.
func TestExport_ATwoLineGroupTitle(t *testing.T) {
	pg := &model.PositionedGraph{
		Groups: []model.PositionedGroup{
			{ID: "g", Label: "My\nGroup", X: 50, Y: 30, Width: 200, Height: 150, Depth: 1,
				LabelWidth: 60, LabelHeight: 30, LabelOffset: 40},
		},
	}
	data := Export(pg, themetest.Default(), nil)
	var file mxFile
	require.NoError(t, xml.Unmarshal(data, &file))
	var title *mxCell
	for i, c := range file.Diagram.GraphModel.Root.Cells {
		if c.ID == titleCell("g") {
			title = &file.Diagram.GraphModel.Root.Cells[i]
		}
	}
	require.NotNil(t, title, "the title's cell")
	assert.Equal(t, "My\nGroup", title.Value, "the title keeps its \\n")
	assert.Contains(t, string(data), `<mxGeometry x="90" y="38.5" width="60" height="30" as="geometry">`, "from 16 − 7.5 below the top, two lines tall")
}

// TestExport_GroupTitleInFront pins the title layer (C13): a group's title
// is a text cell on the page after every edge, left-aligned, on a
// background in its group's fill that gaps an edge under it, and the
// swimlane keeps its box without a value.
func TestExport_GroupTitleInFront(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 10, Width: 80, Height: 20},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 100, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{{ID: "a->b#0", From: "a", To: "b", Points: []model.Point{{X: 100, Y: 20}, {X: 100, Y: 80}}}},
		Groups: []model.PositionedGroup{
			{ID: "g", Label: "My Group", X: 50, Y: 30, Width: 200, Height: 150, Depth: 1, Contains: []string{"b"},
				LabelWidth: 60, LabelHeight: 15, LabelOffset: 40, LabelBlocked: true},
		},
	}
	s := string(Export(pg, themetest.Default(), nil))
	title := strings.Index(s, `<mxCell id="t:g" value="My Group" style="text;`)
	edge := strings.Index(s, `id="e:a-&gt;b#0"`)
	require.GreaterOrEqual(t, edge, 0, "the edge's cell")
	if assert.GreaterOrEqual(t, title, 0, "the title is its own text cell") {
		assert.Greater(t, title, edge, "after the edge")
		cell := s[title:]
		cell = cell[:strings.Index(cell, "</mxCell>")]
		assert.Contains(t, cell, "align=left;")
		assert.Contains(t, cell, "labelBackgroundColor=default;", "the swimlane header's own fill")
		assert.Contains(t, cell, `parent="layer"`, "on the page")
	}
	assert.Contains(t, s, `<mxCell id="g:g" style="swimlane;`, "the swimlane has no value")

	pg.Groups[0].Color = "blue"
	dc := theme.DeriveColors(themetest.Default().Colors["blue"], themetest.Default().Background, theme.ElementGroup)
	assert.Contains(t, string(Export(pg, themetest.Default(), nil)), "fontColor="+dc.Text+";labelBackgroundColor="+dc.Fill+";", "an accent group's colors")
}

// TestExport_ALabelWithMarkupKeepsTheFileWellFormed: a label holding XML
// metacharacters must not break the document. What draw.io shows for such a
// label is not asserted here.
func TestExport_ALabelWithMarkupKeepsTheFileWellFormed(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "n", Label: `A <b>&</b> "C"`, Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
		},
	}
	var file mxFile
	require.NoError(t, xml.Unmarshal(Export(pg, themetest.Default(), nil), &file))
	ids := map[string]bool{}
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		ids[c.ID] = true
	}
	assert.True(t, ids[nodeCell("n")], "the node's cell is in the file: %v", ids)
}

func TestEdgeStyle_None(t *testing.T) {
	s := edgeStyle(model.EdgeSolid, model.EdgeNone)
	assert.Contains(t, s, "startArrow=none;endArrow=none;")
	assert.NotContains(t, s, "block")
}

func TestEdgeStyle_AlwaysOrthogonal(t *testing.T) {
	for _, s := range []model.EdgeStyle{model.EdgeSolid, model.EdgeDashed, model.EdgeDotted, model.EdgeThick} {
		got := edgeStyle(s, model.EdgeForward)
		if !strings.HasPrefix(got, "edgeStyle=orthogonalEdgeStyle;") {
			t.Errorf("edgeStyle(%v) = %q, want the orthogonal prefix", s, got)
		}
	}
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

func TestExport_EveryCellIDIsUniqueAndEveryReferenceResolves(t *testing.T) {
	var file mxFile
	require.NoError(t, xml.Unmarshal(Export(collidingGraph(), themetest.Default(), nil), &file))
	cells := file.Diagram.GraphModel.Root.Cells
	ids := map[string]bool{}
	for _, c := range cells {
		assert.False(t, ids[c.ID], "duplicate id %q", c.ID)
		ids[c.ID] = true
	}
	for _, c := range cells {
		for _, ref := range []string{c.Parent, c.Source, c.Target} {
			if ref != "" {
				assert.True(t, ids[ref], "cell %q refers to %q, which no cell has", c.ID, ref)
			}
		}
	}
	var idless *mxCell
	for i := range cells {
		if cells[i].ID == "e#1" {
			idless = &cells[i]
		}
	}
	require.NotNil(t, idless, "the edge without an id is the cell e#<its index>")
	assert.Equal(t, "n:1", idless.Source)
	assert.Equal(t, "n:edge_0", idless.Target)
}

func TestExport_ATwoLineEdgeLabelKeepsItsNewline(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "a", Label: "A", Shape: model.ShapeRect, X: 100, Y: 50, Width: 80, Height: 40},
			{ID: "b", Label: "B", Shape: model.ShapeRect, X: 100, Y: 150, Width: 80, Height: 40},
		},
		Edges: []model.PositionedEdge{
			{From: "a", To: "b", Label: "first\nsecond", Style: model.EdgeSolid, Direction: model.EdgeForward,
				Points: []model.Point{{X: 100, Y: 70}, {X: 100, Y: 130}}},
		},
	}
	s := string(Export(pg, themetest.Default(), nil))
	if !strings.Contains(s, `value="first&#xA;second"`) {
		t.Errorf("edge label lost its newline:\n%s", s)
	}
}

func TestExport_ANodeLabelIsEscaped(t *testing.T) {
	pg := &model.PositionedGraph{
		Nodes: []model.PositionedNode{
			{ID: "g", Label: "Map<K,V>", Shape: model.ShapeRect, X: 50, Y: 50, Width: 80, Height: 40},
		},
	}
	var file mxFile
	require.NoError(t, xml.Unmarshal(Export(pg, themetest.Default(), nil), &file))
	for _, c := range file.Diagram.GraphModel.Root.Cells {
		if c.ID == nodeCell("g") {
			assert.Equal(t, "Map&lt;K,V&gt;", c.Value)
			assert.Contains(t, c.Style, "html=1")
			assert.Contains(t, c.Style, "whiteSpace=wrap")
			return
		}
	}
	t.Error("node 'g' not found")
}

func titleOf(t *testing.T, pg *model.PositionedGraph) (mxCell, bool) {
	t.Helper()
	var doc mxFile
	require.NoError(t, xml.Unmarshal(Export(pg, themetest.Default(), nil), &doc))
	for _, c := range doc.Diagram.GraphModel.Root.Cells {
		if c.ID == "title" {
			return c, true
		}
	}
	return mxCell{}, false
}

func TestExport_DrawsTheTitle(t *testing.T) {
	pg := &model.PositionedGraph{Title: "Pipeline", Width: 400, Height: 200}
	c, ok := titleOf(t, pg)
	require.True(t, ok, "a titled graph has a title cell")
	size, height, width := font.TitleBand("Pipeline", themetest.Default().Node.Font.Size, themetest.Default().Node.Font.Family)
	assert.Equal(t, "Pipeline", c.Value)
	assert.Equal(t, "1", c.Vertex)
	assert.Contains(t, c.Style, "text;align=center;verticalAlign=middle;fontStyle=1;")
	assert.Contains(t, c.Style, fmt.Sprintf("fontSize=%g", size))
	assert.InDelta(t, (400-width)/2, c.Geometry.X, 1)
	assert.InDelta(t, -height, c.Geometry.Y, 1)
	assert.InDelta(t, width, c.Geometry.Width, 1)
	assert.InDelta(t, height, c.Geometry.Height, 1)

	_, ok = titleOf(t, &model.PositionedGraph{Width: 400})
	assert.False(t, ok, "an untitled graph has none")
}

func TestExportTitle_MultiLine(t *testing.T) {
	c, ok := titleOf(t, &model.PositionedGraph{Title: "A\nB", Width: 400})
	require.True(t, ok)
	f := themetest.Default().Node.Font
	_, height, _ := font.TitleBand("A\nB", f.Size, f.Family)
	assert.Equal(t, "A\nB", c.Value)
	assert.InDelta(t, height, c.Geometry.Height, 1)
}
