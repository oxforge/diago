package drawio

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// separatorHeight is a separator cell's height: draw.io draws a line
// shape across the middle of its cell, so the cell straddles the line.
const separatorHeight = 8.0

// appendClassCells appends a class's record box as the SVG draws it: a
// swimlane at the node's box, its header the swimlane's own value, then
// for each non-empty compartment a separator line on its top and a text
// cell of its member lines, both children of the swimlane. nx and ny are
// the box's top left in its parent's frame.
func appendClassCells(cells []mxCell, n model.PositionedNode, th theme.Theme, parent string, nx, ny float64) []mxCell {
	m := n.Members
	headerH := float64(len(m.Header))*m.HeaderLineHeight + 2*model.ClassPadY

	// swimlaneLine=0: the separator cells draw every line, so the
	// swimlane draws none under its header.
	style := fmt.Sprintf("swimlane;startSize=%g;fontStyle=1;html=1;collapsible=0;rounded=0;swimlaneLine=0;fontSize=%g;", round(headerH), th.Node.Font.Size)
	fill, stroke, text := "default", "", ""
	if accent := th.Accent(n.Color); accent != "" {
		dc := theme.DeriveColors(accent, th.Background, theme.ElementNode)
		fill, stroke, text = dc.Fill, dc.Stroke, dc.Text
		style += fmt.Sprintf("fillColor=%s;strokeColor=%s;fontColor=%s;", dc.Fill, dc.Stroke, dc.Text)
	}
	style += fmt.Sprintf("swimlaneFillColor=%s;", fill)

	box := nodeCell(n.ID)
	cells = append(cells, mxCell{
		ID:     box,
		Value:  headerValue(m.Header, th.Node.Font.Size),
		Style:  style,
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

	top := headerH // in the swimlane's frame
	for _, comp := range []struct {
		lines      []model.PositionedLine
		cell, line string
	}{
		{m.Attributes, attributesCell(n.ID), attributesSeparatorCell(n.ID)},
		{m.Methods, methodsCell(n.ID), methodsSeparatorCell(n.ID)},
	} {
		if len(comp.lines) == 0 {
			continue
		}
		h := float64(len(comp.lines))*m.MemberLineHeight + 2*model.ClassPadY

		sepStyle := fmt.Sprintf("line;strokeWidth=%g;fillColor=none;", th.Class.SeparatorWidth)
		if stroke != "" {
			sepStyle += fmt.Sprintf("strokeColor=%s;", stroke)
		}
		cells = append(cells, mxCell{
			ID:     comp.line,
			Style:  sepStyle,
			Vertex: "1",
			Parent: box,
			Geometry: &mxGeometry{
				Y:      round(top - separatorHeight/2),
				Width:  round(n.Width),
				Height: separatorHeight,
				As:     "geometry",
			},
		})

		// spacing=0 and spacingLeft=ClassPadX put the lines ClassPadX in;
		// centered vertically, they lie ClassPadY below the top.
		compStyle := fmt.Sprintf("text;html=1;align=left;verticalAlign=middle;spacing=0;spacingLeft=%g;fontSize=%g;", model.ClassPadX, th.Class.MemberFont.Size)
		if text != "" {
			compStyle += fmt.Sprintf("fontColor=%s;", text)
		}
		cells = append(cells, mxCell{
			ID:     comp.cell,
			Value:  membersValue(comp.lines),
			Style:  compStyle,
			Vertex: "1",
			Parent: box,
			Geometry: &mxGeometry{
				Y:      round(top),
				Width:  round(n.Width),
				Height: round(h),
				As:     "geometry",
			},
		})
		top += h
	}
	return cells
}

// headerValue is a record box's header as the value of an html=1 cell:
// each line escaped, the «stereotype» line in a font 2 px smaller than
// size and an abstract name in italics, the lines joined with <br>.
func headerValue(lines []model.PositionedLine, size float64) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		s := htmlValue(l.Text)
		if l.Italic {
			s = "<i>" + s + "</i>"
		}
		if l.Stereotype {
			s = fmt.Sprintf(`<font style="font-size:%gpx">%s</font>`, size-2, s)
		}
		out[i] = s
	}
	return strings.Join(out, "<br>")
}

// membersValue is a compartment's member lines as the value of an html=1
// cell: each line escaped, a static member underlined and an abstract one
// in italics, the lines joined with <br>.
func membersValue(lines []model.PositionedLine) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		s := htmlValue(l.Text)
		if l.Underline {
			s = "<u>" + s + "</u>"
		}
		if l.Italic {
			s = "<i>" + s + "</i>"
		}
		out[i] = s
	}
	return strings.Join(out, "<br>")
}

// relationStyle is the draw.io style of a class relation's wire. Its ends
// come from the relation, never from the edge's direction, which is
// forward for every relation: the UML adornment at the start, where the
// route begins (the whole, or the supertype), and an arrowhead at the end
// only when the relation is directed. Realization and dependency are
// dashed.
func relationStyle(e model.PositionedEdge) string {
	style := "edgeStyle=orthogonalEdgeStyle;"
	if e.Relation.Dashed() {
		style += "dashed=1;"
	}
	switch e.Relation {
	case model.RelationInheritance, model.RelationRealization:
		style += "startArrow=block;startFill=0;startSize=12;"
	case model.RelationAggregation:
		style += "startArrow=diamondThin;startFill=0;startSize=14;"
	case model.RelationComposition:
		style += "startArrow=diamondThin;startFill=1;startSize=14;"
	default:
		style += "startArrow=none;"
	}
	if e.Directed {
		style += "endArrow=block;endFill=1;"
	} else {
		style += "endArrow=none;"
	}
	return style
}

// buildCardinalityCells appends each relation's cardinalities, the from
// end's first, as plain text cells on the page centered where the layout
// placed them, in the edge label font and the edge's accent. A
// cardinality the layout left without a spot has none.
func buildCardinalityCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme) []mxCell {
	for i, e := range pg.Edges {
		for _, card := range []struct {
			side string
			lbl  *model.EndLabel
		}{{"from", e.FromCard}, {"to", e.ToCard}} {
			if card.lbl == nil || card.lbl.Pos == nil || card.lbl.Text == "" {
				continue
			}
			style := fmt.Sprintf("text;align=center;verticalAlign=middle;spacing=0;fontSize=%g;", th.Edge.LabelFont.Size)
			if accent := th.Accent(e.Color); accent != "" {
				dc := theme.DeriveColors(accent, th.Background, theme.ElementEdge)
				style += fmt.Sprintf("fontColor=%s;", dc.Text)
			}
			cells = append(cells, mxCell{
				ID:     cardinalityCell(i, e, card.side),
				Value:  card.lbl.Text,
				Style:  style,
				Vertex: "1",
				Parent: layerCell,
				Geometry: &mxGeometry{
					X:      round(card.lbl.Pos.X - card.lbl.Width/2),
					Y:      round(card.lbl.Pos.Y - card.lbl.Height/2),
					Width:  round(card.lbl.Width),
					Height: round(card.lbl.Height),
					As:     "geometry",
				},
			})
		}
	}
	return cells
}

// appendLegend appends the class legend as a plain text cell
// export.LegendInset in from the diagram's left side and below its bottom,
// in the edge label font, as large as its lines.
func appendLegend(cells []mxCell, pg *model.PositionedGraph, th theme.Theme) []mxCell {
	text := export.LegendText(pg.Legend)
	if text == "" {
		return cells
	}
	lf := th.Edge.LabelFont
	w, h := font.MeasureText(text, lf.Size, lf.Family)
	return append(cells, mxCell{
		ID:     legendCell,
		Value:  text,
		Style:  fmt.Sprintf("text;align=left;verticalAlign=top;spacing=0;fontSize=%g;", lf.Size),
		Vertex: "1",
		Parent: layerCell,
		Geometry: &mxGeometry{
			X:      export.LegendInset,
			Y:      round(pg.Height + export.LegendInset),
			Width:  round(w),
			Height: round(h),
			As:     "geometry",
		},
	})
}
