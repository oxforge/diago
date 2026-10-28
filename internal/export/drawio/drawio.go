// Package drawio exports a laid-out diagram as draw.io (mxGraph) XML: a
// PositionedGraph, a flow or a class diagram, or a PositionedSequence.
package drawio

import (
	"encoding/xml"
	"fmt"
	"html"
	"math"
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// --- XML types for mxGraph ---

type mxFile struct {
	XMLName xml.Name  `xml:"mxfile"`
	Diagram mxDiagram `xml:"diagram"`
}

type mxDiagram struct {
	Name       string       `xml:"name,attr"`
	GraphModel mxGraphModel `xml:"mxGraphModel"`
}

type mxGraphModel struct {
	Root mxRoot `xml:"root"`
}

type mxRoot struct {
	Cells []mxCell `xml:"mxCell"`
}

type mxCell struct {
	XMLName  xml.Name    `xml:"mxCell"`
	ID       string      `xml:"id,attr"`
	Value    string      `xml:"value,attr,omitempty"`
	Style    string      `xml:"style,attr,omitempty"`
	Vertex   string      `xml:"vertex,attr,omitempty"`
	Edge     string      `xml:"edge,attr,omitempty"`
	Source   string      `xml:"source,attr,omitempty"`
	Target   string      `xml:"target,attr,omitempty"`
	Parent   string      `xml:"parent,attr,omitempty"`
	Geometry *mxGeometry `xml:"mxGeometry,omitempty"`
}

type mxGeometry struct {
	XMLName  xml.Name `xml:"mxGeometry"`
	X        float64  `xml:"x,attr,omitempty"`
	Y        float64  `xml:"y,attr,omitempty"`
	Width    float64  `xml:"width,attr,omitempty"`
	Height   float64  `xml:"height,attr,omitempty"`
	Relative string   `xml:"relative,attr,omitempty"`
	As       string   `xml:"as,attr"`
	// Ends are a free edge's ends, its sourcePoint and targetPoint: an
	// edge with no source or target cell starts and ends at them.
	Ends   []mxPoint `xml:"mxPoint"`
	Points *mxArray  `xml:"Array,omitempty"`
}

type mxArray struct {
	XMLName xml.Name  `xml:"Array"`
	As      string    `xml:"as,attr"`
	Points  []mxPoint `xml:"mxPoint"`
}

type mxPoint struct {
	XMLName xml.Name `xml:"mxPoint"`
	X       float64  `xml:"x,attr"`
	Y       float64  `xml:"y,attr"`
	As      string   `xml:"as,attr,omitempty"`
}

// Export converts a PositionedGraph to a draw.io XML file, ending in a
// newline. d is nil for a plain export; a diff export paints each element
// in its status, as the SVG does, its own color setting only its fill, and
// draws the change list below the diagram.
func Export(pg *model.PositionedGraph, th theme.Theme, d *export.Diff) []byte {
	cells := baseCells()

	nodeMembership, groupMembership, groupByID := buildMembershipMaps(pg)

	cells = buildGroupCells(cells, pg, th, d, groupMembership, groupByID)
	cells = buildNodeCells(cells, pg, th, d, nodeMembership, groupByID)
	cells = buildEdgeCells(cells, pg, th, d)
	cells = buildTitleCells(cells, pg, th, d)
	cells = buildCardinalityCells(cells, pg, th, d)
	cells = appendLegend(cells, pg, th)
	cells = appendDiagramTitle(cells, pg.Title, pg.Width, th.Node.Font)
	cells = appendChangeRows(cells, d.Rows(pg.Height, pg.Legend, th), th)
	return marshal(cells)
}

// baseCells are the cells every page starts with: the root and the layer
// every other cell sits in.
func baseCells() []mxCell {
	return []mxCell{
		{ID: rootCell},
		{ID: layerCell, Parent: rootCell},
	}
}

// marshal writes cells as a one-page draw.io file, ending in a newline.
func marshal(cells []mxCell) []byte {
	doc := mxFile{
		Diagram: mxDiagram{
			Name: "Page-1",
			GraphModel: mxGraphModel{
				Root: mxRoot{Cells: cells},
			},
		},
	}

	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil
	}
	out = append([]byte(xml.Header), out...)
	return append(out, '\n')
}

func buildMembershipMaps(pg *model.PositionedGraph) (map[string]string, map[string]string, map[string]*model.PositionedGroup) {
	nodeMembership := make(map[string]string)
	groupMembership := make(map[string]string)
	for _, g := range pg.Groups {
		for _, nid := range g.Contains {
			nodeMembership[nid] = g.ID
		}
		for _, cid := range g.Children {
			groupMembership[cid] = g.ID
		}
	}

	groupByID := make(map[string]*model.PositionedGroup, len(pg.Groups))
	for i := range pg.Groups {
		groupByID[pg.Groups[i].ID] = &pg.Groups[i]
	}
	return nodeMembership, groupMembership, groupByID
}

// buildGroupCells appends a swimlane cell per group, shallowest first so
// that a parent precedes its children, each placed relative to its parent.
func buildGroupCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme, d *export.Diff, groupMembership map[string]string, groupByID map[string]*model.PositionedGroup) []mxCell {
	byDepth := slices.Clone(pg.Groups)
	slices.SortStableFunc(byDepth, func(a, b model.PositionedGroup) int { return a.Depth - b.Depth })
	for _, g := range byDepth {
		parentID := "" // the enclosing group's id, "" on the page
		if pid, ok := groupMembership[g.ID]; ok {
			parentID = pid
		}

		gx, gy := g.X, g.Y
		if outer, ok := groupByID[parentID]; ok {
			gx -= outer.X
			gy -= outer.Y
		}
		parent := layerCell
		if parentID != "" {
			parent = groupCell(parentID)
		}

		// The title is its own cell, in front of the edges
		// (buildTitleCells): the swimlane keeps only its box.
		groupStyle := "swimlane;startSize=23;collapsible=0;rounded=1;" + accentStyle(g.Color, theme.ElementGroup, th, d)
		groupStyle = paintShape(groupStyle, d.Group(g.ID), th)

		cells = append(cells, mxCell{
			ID:     groupCell(g.ID),
			Style:  groupStyle,
			Vertex: "1",
			Parent: parent,
			Geometry: &mxGeometry{
				X:      round(gx),
				Y:      round(gy),
				Width:  round(g.Width),
				Height: round(g.Height),
				As:     "geometry",
			},
		})
	}
	return cells
}

// buildTitleCells appends each titled group's title as a text cell after
// every edge, so that draw.io draws it in front of them (C13): where the
// layout placed it, LabelOffset from the group's left side or 8 px in when
// the layout left it to the renderer, its first line centered 16 px below
// the group's top side and its other lines, kept in the value with its
// "\n", below it, on a background in the swimlane header's fill that gaps
// an edge under it, in the group's status in a diff. The cell sits on the
// page, not in the swimlane, so dragging the group by hand leaves its
// title behind.
func buildTitleCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme, d *export.Diff) []mxCell {
	const titleMid = 16.0
	for _, g := range pg.Groups {
		if g.Label == "" {
			continue
		}
		at := 8.0
		if g.LabelOffset > 0 {
			at = g.LabelOffset
		}
		style := fmt.Sprintf("text;align=left;verticalAlign=middle;spacing=0;fontSize=%g;", th.Group.LabelFont.Size)
		if th.Group.LabelFont.Weight >= 600 {
			style += "fontStyle=1;"
		}
		background := "default" // the swimlane header's own fill
		if accent := th.Accent(g.Color); accent != "" {
			dc := theme.DeriveColors(accent, th.Background, theme.ElementGroup)
			if d == nil { // a diff letters the title in its status
				style += fmt.Sprintf("fontColor=%s;", dc.Text)
			}
			background = dc.Fill
		}
		style += fmt.Sprintf("labelBackgroundColor=%s;", background)
		style = paintText(style, d.Group(g.ID), th)
		cells = append(cells, mxCell{
			ID:     titleCell(g.ID),
			Value:  g.Label,
			Style:  style,
			Vertex: "1",
			Parent: layerCell,
			Geometry: &mxGeometry{
				X:      round(g.X + at),
				Y:      round(g.Y + titleMid - g.LabelHeight/float64(strings.Count(g.Label, "\n")+1)/2),
				Width:  round(g.LabelWidth),
				Height: round(g.LabelHeight),
				As:     "geometry",
			},
		})
	}
	return cells
}

func buildNodeCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme, d *export.Diff, nodeMembership map[string]string, groupByID map[string]*model.PositionedGroup) []mxCell {
	for _, n := range pg.Nodes {
		parentID := "" // the enclosing group's id, "" on the page
		if gid, ok := nodeMembership[n.ID]; ok {
			parentID = gid
		}

		nx, ny := n.X-n.Width/2, n.Y-n.Height/2
		if g, ok := groupByID[parentID]; ok {
			nx -= g.X
			ny -= g.Y
		}
		parent := layerCell
		if parentID != "" {
			parent = groupCell(parentID)
		}
		if n.Members != nil {
			cells = appendClassCells(cells, n, th, d, parent, nx, ny)
			continue
		}

		nStyle := paintShape(nodeStyle(n.Shape)+accentStyle(n.Color, theme.ElementNode, th, d), d.Node(n.ID), th)

		cells = append(cells, mxCell{
			ID:     nodeCell(n.ID),
			Value:  htmlValue(n.Label),
			Style:  nStyle,
			Vertex: "1",
			Parent: parent,
			Geometry: &mxGeometry{
				X:      round(nx),
				Y:      round(ny),
				Width:  round(n.Width),
				Height: round(n.Height),
				As:     "geometry",
			},
		})
	}
	return cells
}

// buildEdgeCells appends an edge cell per edge, bound to its nodes, in its
// accent; a diff paints it in its status instead, as the SVG ignores an
// edge's own color there.
func buildEdgeCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme, d *export.Diff) []mxCell {
	nodeByID := make(map[string]model.PositionedNode, len(pg.Nodes))
	for _, n := range pg.Nodes {
		nodeByID[n.ID] = n
	}

	for i, e := range pg.Edges {
		style := edgeStyle(e.Style, e.Direction)
		if e.Relation != model.RelationNone {
			style = relationStyle(e)
		}

		if accent := th.Accent(e.Color); accent != "" && d == nil {
			dc := theme.DeriveColors(accent, th.Background, theme.ElementEdge)
			style += fmt.Sprintf("strokeColor=%s;fontColor=%s;", dc.Stroke, dc.Text)
		}

		if len(e.Points) >= 2 {
			src, ok1 := nodeByID[e.From]
			tgt, ok2 := nodeByID[e.To]
			if ok1 && ok2 {
				exitX, exitY := portRelative(e.Points[0], src)
				entryX, entryY := portRelative(e.Points[len(e.Points)-1], tgt)
				style += fmt.Sprintf("exitX=%.2f;exitY=%.2f;exitDx=0;exitDy=0;entryX=%.2f;entryY=%.2f;entryDx=0;entryDy=0;", exitX, exitY, entryX, entryY)
			}
		}
		style = paintShape(style, d.Edge(e.ID), th)

		cell := mxCell{
			ID:     edgeCell(i, e),
			Value:  e.Label,
			Style:  style,
			Edge:   "1",
			Source: nodeCell(e.From),
			Target: nodeCell(e.To),
			Parent: layerCell,
			Geometry: &mxGeometry{
				Relative: "1",
				As:       "geometry",
			},
		}

		if len(e.Points) > 2 {
			pts := make([]mxPoint, 0, len(e.Points)-2)
			for _, p := range e.Points[1 : len(e.Points)-1] {
				pts = append(pts, mxPoint{X: round(p.X), Y: round(p.Y)})
			}
			cell.Geometry.Points = &mxArray{
				As:     "points",
				Points: pts,
			}
		}

		cells = append(cells, cell)
	}
	return cells
}

// nodeStyle returns the draw.io style string for a node shape.
func nodeStyle(s model.Shape) string {
	switch s {
	case model.ShapeRect:
		return "rounded=0;whiteSpace=wrap;html=1;"
	case model.ShapeRounded:
		return "rounded=1;whiteSpace=wrap;html=1;"
	case model.ShapeCircle:
		return "ellipse;whiteSpace=wrap;html=1;"
	case model.ShapeDiamond:
		return "rhombus;whiteSpace=wrap;html=1;"
	case model.ShapeCylinder:
		return "shape=cylinder3;whiteSpace=wrap;html=1;"
	case model.ShapeHexagon:
		return "shape=hexagon;perimeter=hexagonPerimeter2;whiteSpace=wrap;html=1;"
	case model.ShapeParallelogram:
		return "shape=parallelogram;perimeter=parallelogramPerimeter;whiteSpace=wrap;html=1;"
	default:
		return "rounded=0;whiteSpace=wrap;html=1;"
	}
}

// edgeStyle returns the draw.io style string for an edge. diago routes
// every edge orthogonally, so every edge is an orthogonal draw.io edge.
func edgeStyle(s model.EdgeStyle, d model.EdgeDirection) string {
	style := "edgeStyle=orthogonalEdgeStyle;"

	switch s {
	case model.EdgeDashed:
		style += "dashed=1;"
	case model.EdgeDotted:
		style += dashed("1,3")
	case model.EdgeThick:
		style += "strokeWidth=3;"
	}

	switch d {
	case model.EdgeForward:
		style += "endArrow=block;endFill=1;startArrow=none;"
	case model.EdgeBackward:
		style += "startArrow=block;startFill=1;endArrow=none;"
	case model.EdgeBoth:
		style += "startArrow=block;startFill=1;endArrow=block;endFill=1;"
	case model.EdgeNone:
		style += "startArrow=none;endArrow=none;"
	}

	return style
}

// dashed is the style of a stroke dashed in pattern, an SVG
// stroke-dasharray ("6,4"): draw.io takes the same lengths apart by
// spaces, and fixDash=1 keeps them in px, as the SVG does, where draw.io
// would multiply them by the stroke width.
func dashed(pattern string) string {
	return "dashed=1;dashPattern=" + strings.ReplaceAll(pattern, ",", " ") + ";fixDash=1;"
}

// portRelative computes the relative (0–1) position of a port point on a node.
// Node coordinates are center-based; the result is relative to the node's top-left.
func portRelative(pt model.Point, n model.PositionedNode) (float64, float64) {
	left := n.X - n.Width/2
	top := n.Y - n.Height/2
	rx := (pt.X - left) / n.Width
	ry := (pt.Y - top) / n.Height
	// Clamp to [0,1].
	rx = math.Max(0, math.Min(1, rx))
	ry = math.Max(0, math.Min(1, ry))
	return math.Round(rx*100) / 100, math.Round(ry*100) / 100
}

// round rounds to 1 decimal place to keep XML clean.
func round(v float64) float64 {
	return math.Round(v*10) / 10
}

// htmlValue makes a label the value of an html=1 cell: each line is
// HTML-escaped and the lines are joined with <br>.
func htmlValue(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = html.EscapeString(l)
	}
	return strings.Join(lines, "<br>")
}

// appendDiagramTitle appends the diagram's title as a text cell above the
// diagram, as the SVG draws it in a band: centered over width, its top
// edge the band's height above the origin, bold, in the base font size
// plus 3. The value keeps its "\n". An empty title adds nothing.
func appendDiagramTitle(cells []mxCell, title string, width float64, base theme.FontStyle) []mxCell {
	size, height, w := font.TitleBand(title, base.Size, base.Family)
	if title == "" {
		return cells
	}
	return append(cells, mxCell{
		ID:     diagramTitleCell,
		Value:  title,
		Style:  fmt.Sprintf("text;align=center;verticalAlign=middle;fontStyle=1;fontSize=%g;", size),
		Vertex: "1",
		Parent: layerCell,
		Geometry: &mxGeometry{
			X:      round((width - w) / 2),
			Y:      round(-height),
			Width:  round(w),
			Height: round(height),
			As:     "geometry",
		},
	})
}
