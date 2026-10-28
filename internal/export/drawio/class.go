package drawio

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/diff"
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
//
// In a diff the box and its header take the class's status, as in the
// SVG; the separators and the compartments fade with it, and each member
// line is marked with its own status (markLine): an unchanged member of a
// changed class stays plain.
func appendClassCells(cells []mxCell, n model.PositionedNode, th theme.Theme, d *export.Diff, parent string, nx, ny float64) []mxCell {
	m := n.Members
	headerH := float64(len(m.Header))*m.HeaderLineHeight + 2*model.ClassPadY
	status := d.Node(n.ID)
	fade := export.StatusPaint(status, th).Opacity

	// swimlaneLine=0: the separator cells draw every line, so the
	// swimlane draws none under its header.
	style := fmt.Sprintf("swimlane;startSize=%g;fontStyle=1;html=1;collapsible=0;rounded=0;swimlaneLine=0;fontSize=%g;", round(headerH), th.Node.Font.Size)
	fill, stroke, text := "default", "", ""
	if accent := th.Accent(n.Color); accent != "" {
		dc := theme.DeriveColors(accent, th.Background, theme.ElementNode)
		fill = dc.Fill
		if d == nil { // a diff strokes and letters the box in its status
			stroke, text = dc.Stroke, dc.Text
		}
	}
	style += accentStyle(n.Color, theme.ElementNode, th, d)
	style = paintShape(style+fmt.Sprintf("swimlaneFillColor=%s;", fill), status, th)

	box := nodeCell(n.ID)
	cells = append(cells, mxCell{
		ID:     box,
		Value:  headerValue(m.Header, th.Node.Font),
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
		name       string
		lines      []model.PositionedLine
		cell, line string
	}{
		{"attributes", m.Attributes, attributesCell(n.ID), attributesSeparatorCell(n.ID)},
		{"methods", m.Methods, methodsCell(n.ID), methodsSeparatorCell(n.ID)},
	} {
		if len(comp.lines) == 0 {
			continue
		}
		h := float64(len(comp.lines))*m.MemberLineHeight + 2*model.ClassPadY

		sepStyle := fmt.Sprintf("line;strokeWidth=%g;fillColor=none;", th.Class.SeparatorWidth)
		if stroke != "" {
			sepStyle += fmt.Sprintf("strokeColor=%s;", stroke)
		}
		if fade < 100 {
			sepStyle += fmt.Sprintf("opacity=%d;", fade)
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
		if fade < 100 {
			compStyle += fmt.Sprintf("textOpacity=%d;", fade)
		}
		cells = append(cells, mxCell{
			ID:     comp.cell,
			Value:  membersValue(comp.lines, func(i int) diff.Status { return d.Member(n.ID, comp.name, i) }, th),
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
// each line escaped, the «stereotype» line in a font 2 px smaller than f
// and at its weight (the SVG's), so not bold under the swimlane's bold
// unless f is, and an abstract name in italics, the lines joined with
// <br>.
func headerValue(lines []model.PositionedLine, f theme.FontStyle) string {
	stereotype := fmt.Sprintf("font-size:%gpx", f.Size-2)
	if bold(f) == "" {
		stereotype += ";font-weight:normal"
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		s := htmlValue(l.Text)
		if l.Italic {
			s = "<i>" + s + "</i>"
		}
		if l.Stereotype {
			s = fmt.Sprintf(`<font style="%s">%s</font>`, stereotype, s)
		}
		out[i] = s
	}
	return strings.Join(out, "<br>")
}

// membersValue is a compartment's member lines as the value of an html=1
// cell: each line escaped, a static member underlined and an abstract one
// in italics, marked with its status (markLine), the lines joined with
// <br>.
func membersValue(lines []model.PositionedLine, status func(i int) diff.Status, th theme.Theme) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		s := htmlValue(l.Text)
		if l.Underline {
			s = "<u>" + s + "</u>"
		}
		if l.Italic {
			s = "<i>" + s + "</i>"
		}
		out[i] = markLine(s, status(i), th)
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
// cardinality the layout left without a spot has none. A diff letters
// them in their relation's status.
func buildCardinalityCells(cells []mxCell, pg *model.PositionedGraph, th theme.Theme, d *export.Diff) []mxCell {
	for i, e := range pg.Edges {
		for _, card := range []struct {
			side string
			lbl  *model.EndLabel
		}{{"from", e.FromCard}, {"to", e.ToCard}} {
			if card.lbl == nil || card.lbl.Pos == nil || card.lbl.Text == "" {
				continue
			}
			style := fmt.Sprintf("text;align=center;verticalAlign=middle;spacing=0;fontSize=%g;", th.Edge.LabelFont.Size)
			if accent := th.Accent(e.Color); accent != "" && d == nil {
				dc := theme.DeriveColors(accent, th.Background, theme.ElementEdge)
				style += fmt.Sprintf("fontColor=%s;", dc.Text)
			}
			style = paintText(style, d.Edge(e.ID), th)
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
