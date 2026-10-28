package excalidraw

import (
	"strings"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// addClass emits a class's record box as the SVG draws it: a rectangle at
// the node's box, its header as one centered text, then for each
// non-empty compartment a separator line on its top and one left-aligned
// text of its member lines, ClassPadX in. Each text's line height is the
// layout's, so every line keeps its laid-out y. The parts are unbound and
// share the box's groupIds, the class's own id first (no package has a
// class's id), so they move as one.
//
// In a diff the box and its header take the class's status, as in the
// SVG; the separators and the compartments fade with it, and each
// compartment, whose lines one text cannot mark apart, is lettered in its
// lines' strongest status (export.Strongest).
func (b *builder) addClass(n model.PositionedNode, chain []string) {
	m := n.Members
	gids := append([]string{n.ID}, chain...)
	x0, y0 := n.X-n.Width/2, n.Y-n.Height/2
	status := b.d.Node(n.ID)
	fade := export.StatusPaint(status, b.th).Opacity

	stroke, fill, ink := b.colors(n.Color, theme.ElementNode)
	_, rough := b.textStyle()
	box := element{
		Type:            "rectangle",
		ID:              shapeID(n.ID),
		X:               round(x0),
		Y:               round(y0),
		Width:           round(n.Width),
		Height:          round(n.Height),
		StrokeColor:     stroke,
		BackgroundColor: fill,
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
	}
	b.paintShape(&box, status)
	// The «stereotype» line is drawn at the node size, not 2 px smaller as
	// in the SVG: one text element cannot vary its size per line.
	header := b.recordText(nodeTextID(n.ID), m.Header, x0, y0+model.ClassPadY, n.Width, m.HeaderLineHeight, b.th.Node.Font.Size, "center", ink, gids)
	b.paintText(&header, status)
	b.elements = append(b.elements, box, header)

	top := y0 + float64(len(m.Header))*m.HeaderLineHeight + 2*model.ClassPadY
	for _, comp := range []struct {
		name     string
		lines    []model.PositionedLine
		text, sp string
	}{
		{"attributes", m.Attributes, attributesID(n.ID), attributesSeparatorID(n.ID)},
		{"methods", m.Methods, methodsID(n.ID), methodsSeparatorID(n.ID)},
	} {
		if len(comp.lines) == 0 {
			continue
		}
		b.elements = append(b.elements, element{
			Type:            "line",
			ID:              comp.sp,
			X:               round(x0),
			Y:               round(top),
			Width:           round(n.Width),
			StrokeColor:     stroke,
			BackgroundColor: "transparent",
			FillStyle:       "solid",
			StrokeWidth:     b.th.Class.SeparatorWidth,
			Roughness:       rough,
			Opacity:         fade,
			Seed:            1,
			Version:         1,
			GroupIDs:        gids,
			Points:          [][]float64{{0, 0}, {round(n.Width), 0}},
			StrokeStyle:     "solid",
		})
		statuses := make([]diff.Status, len(comp.lines))
		for i := range comp.lines {
			statuses[i] = b.d.Member(n.ID, comp.name, i)
		}
		color := ink
		if c := export.StatusColor(export.Strongest(statuses...), b.th); c != "" {
			color = c
		}
		text := b.recordText(comp.text, comp.lines, x0+model.ClassPadX, top+model.ClassPadY, n.Width-2*model.ClassPadX,
			m.MemberLineHeight, b.th.Class.MemberFont.Size, "left", color, gids)
		text.Opacity = fade
		b.elements = append(b.elements, text)
		top += float64(len(comp.lines))*m.MemberLineHeight + 2*model.ClassPadY
	}
}

// recordText is a record box's lines as one text element, its top at y
// and its lines lineH apart, as the layout stacks them: Excalidraw's line
// height is a multiple of the font size, so the element takes lineH /
// size. Excalidraw has no italic or underline, so an abstract or static
// member reads as plain text.
func (b *builder) recordText(id string, lines []model.PositionedLine, x, y, w, lineH, themeSize float64, align, color string, gids []string) element {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	size := fontSize(themeSize)
	family, rough := b.textStyle()
	return element{
		Type:            "text",
		ID:              id,
		X:               round(x),
		Y:               round(y),
		Width:           round(w),
		Height:          round(float64(len(lines)) * lineH),
		Text:            strings.Join(texts, "\n"),
		FontSize:        size,
		FontFamily:      family,
		TextAlign:       align,
		VerticalAlign:   "top",
		LineHeight:      lineH / float64(size),
		StrokeColor:     color,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
	}
}

// relationHeads returns a class relation's arrowheads. They come from the
// relation, never from the edge's direction, which is forward for every
// relation: the UML adornment at the start, where the route begins (the
// whole, or the supertype), and a filled head at the end only when the
// relation is directed. The outline triangle and both diamonds need
// Excalidraw v0.18 or later.
func relationHeads(e model.PositionedEdge) (start, end *string) {
	head := func(s string) *string { return &s }
	switch e.Relation {
	case model.RelationInheritance, model.RelationRealization:
		start = head("triangle_outline")
	case model.RelationAggregation:
		start = head("diamond_outline")
	case model.RelationComposition:
		start = head("diamond")
	}
	if e.Directed {
		end = head("triangle")
	}
	return start, end
}

// addCardinalities emits the cardinalities of the relation whose arrow is
// arrowID, the from end's first, as unbound text centered where the layout
// placed them, in the edge label font and the given color, or in a diff in
// the relation's status. A cardinality the layout left without a spot has
// none.
func (b *builder) addCardinalities(e model.PositionedEdge, arrowID, color string) {
	size := fontSize(b.th.Edge.LabelFont.Size)
	family, rough := b.textStyle()
	for _, card := range []struct {
		side string
		lbl  *model.EndLabel
	}{{"from", e.FromCard}, {"to", e.ToCard}} {
		if card.lbl == nil || card.lbl.Pos == nil || card.lbl.Text == "" {
			continue
		}
		h := textHeight(card.lbl.Text, size)
		text := element{
			Type:            "text",
			ID:              cardinalityID(arrowID, card.side),
			X:               round(card.lbl.Pos.X - card.lbl.Width/2),
			Y:               round(card.lbl.Pos.Y - h/2),
			Width:           round(card.lbl.Width),
			Height:          round(h),
			Text:            card.lbl.Text,
			FontSize:        size,
			FontFamily:      family,
			TextAlign:       "center",
			VerticalAlign:   "middle",
			StrokeColor:     color,
			BackgroundColor: "transparent",
			FillStyle:       "solid",
			Roughness:       rough,
			Opacity:         100,
			Seed:            1,
			Version:         1,
		}
		b.paintText(&text, b.d.Edge(e.ID))
		b.elements = append(b.elements, text)
	}
}

// addLegend emits the class legend as one left-aligned text
// export.LegendInset in from the diagram's left side and below its
// bottom, in the edge label font; nothing when no entry shows.
func (b *builder) addLegend(entries []model.LegendEntry, height float64) {
	text := export.LegendText(entries)
	if text == "" {
		return
	}
	lf := b.th.Edge.LabelFont
	size := fontSize(lf.Size)
	family, rough := b.textStyle()
	w, _ := font.MeasureText(text, lf.Size, lf.Family)
	b.elements = append(b.elements, element{
		Type:            "text",
		ID:              legendID,
		X:               export.LegendInset,
		Y:               round(height + export.LegendInset),
		Width:           round(w),
		Height:          round(textHeight(text, size)),
		Text:            text,
		FontSize:        size,
		FontFamily:      family,
		TextAlign:       "left",
		VerticalAlign:   "top",
		StrokeColor:     "#1e1e1e",
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
	})
}
