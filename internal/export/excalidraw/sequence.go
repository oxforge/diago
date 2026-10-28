package excalidraw

import (
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// selfLabelGap is how far right of a self-message's loop its label
// starts, as the SVG draws it.
const selfLabelGap = 6.0

// inkColor is the stroke and text color of an element without an accent.
const inkColor = "#1e1e1e"

// ExportSequence converts a PositionedSequence to an Excalidraw v2 JSON
// file, ending in a newline. It draws what the SVG draws, where the layout
// put it, back to front as the SVG does: the fragments, the lifelines, the
// activation bars, the messages, then the actor header boxes, and the title
// above. The arrows are free: a sequence has no shape for them to bind to.
// d is nil for a plain export.
func ExportSequence(ps *model.PositionedSequence, th theme.Theme, d *export.Diff) ([]byte, error) {
	b := builder{th: th}
	for i, f := range ps.Fragments {
		b.addFragment(i, f)
	}
	for _, a := range ps.Actors {
		b.addLifeline(a)
	}
	for i, act := range ps.Activations {
		b.addActivation(i, act)
	}
	for i, it := range ps.Interactions {
		b.addMessage(i, it)
	}
	for _, a := range ps.Actors {
		b.addActor(a)
	}
	b.addDiagramTitle(ps.Title, ps.Width, th.Actor.Font)
	return marshal(b.elements)
}

// actorColors is an actor's stroke, fill and text color: its accent's, as
// on a node, else ink on the page.
func (b *builder) actorColors(a model.PositionedActor) (stroke, fill, text string) {
	if accent := b.th.Accent(a.Color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, theme.ElementNode)
		return dc.Stroke, dc.Fill, dc.Text
	}
	return inkColor, "transparent", inkColor
}

// addActor emits an actor's header box, its corners of radius 4 as the
// SVG's, and its label bound to it, centered, in the actor font. The box,
// its label and its lifeline share the group a:<id>, so they move as one.
func (b *builder) addActor(a model.PositionedActor) {
	stroke, fill, text := b.actorColors(a)
	box, label := actorID(a.ID), actorTextID(a.ID)
	gids := []string{box}
	_, rough := b.textStyle()
	b.elements = append(b.elements, element{
		Type:            "rectangle",
		ID:              box,
		X:               round(a.BoxX),
		Y:               round(a.BoxY),
		Width:           round(a.BoxW),
		Height:          round(a.BoxH),
		StrokeColor:     stroke,
		BackgroundColor: fill,
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
		BoundElements:   []boundRef{{ID: label, Type: "text"}},
		Roundness:       &roundness{Type: 3, Value: 4},
	})
	t := b.centeredText(label, a.Label, a.BoxX, a.BoxY+a.BoxH/2, a.BoxW, b.th.Actor.Font.Size, "center", text, gids)
	t.ContainerID = &box
	b.elements = append(b.elements, t)
}

// addLifeline emits an actor's dashed lifeline from LineTop down to
// LineBottom, in its accent's stroke when it has one, as the SVG's.
func (b *builder) addLifeline(a model.PositionedActor) {
	stroke, _, _ := b.actorColors(a)
	pts := []model.Point{{X: a.LineX, Y: a.LineTop}, {X: a.LineX, Y: a.LineBottom}}
	b.elements = append(b.elements, b.linear("line", lifelineID(a.ID), pts, stroke, "dashed", []string{actorID(a.ID)}))
}

// addActivation emits an activation bar: a rectangle at its box, filled in
// the canvas color so the lifeline does not show through it.
func (b *builder) addActivation(i int, act model.PositionedActivation) {
	_, rough := b.textStyle()
	b.elements = append(b.elements, element{
		Type:            "rectangle",
		ID:              activationID(i),
		X:               round(act.X),
		Y:               round(act.Y),
		Width:           round(act.Width),
		Height:          round(act.Height),
		StrokeColor:     inkColor,
		BackgroundColor: canvasBackground,
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
	})
}

// addMessage emits a message: an arrow from (FromX, Y) to (ToX, Y), or
// along a self-message's four SelfPoints, with a filled head (solid, or
// dashed) or an open one (async), in its accent when it has one. A
// straight message's label is bound to its arrow, centered on its middle;
// a self-message's is free, selfLabelGap right of the loop and centered on
// its middle, as the SVG draws it. A self-message without its four points
// draws nothing, as in the SVG.
func (b *builder) addMessage(i int, it model.PositionedInteraction) {
	if it.IsSelf && len(it.SelfPoints) < 4 {
		return
	}
	stroke, text := inkColor, inkColor
	if accent := b.th.Accent(it.Color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, theme.ElementEdge)
		stroke, text = dc.Stroke, dc.Text
	}
	style, head := "solid", "triangle"
	switch it.Style {
	case model.InteractionDashed:
		style = "dashed"
	case model.InteractionAsync:
		head = "arrow"
	}
	pts := []model.Point{{X: it.FromX, Y: it.Y}, {X: it.ToX, Y: it.Y}}
	if it.IsSelf {
		pts = it.SelfPoints
	}
	arrowKey, labelKey := messageID(i), messageLabelID(i)
	arrow := b.linear("arrow", arrowKey, pts, stroke, style, nil)
	arrow.EndArrowhead = &head

	if it.Label == "" {
		b.elements = append(b.elements, arrow)
		return
	}
	lf := b.th.Edge.LabelFont
	w, _ := font.MeasureText(it.Label, lf.Size, lf.Family)
	if it.IsSelf {
		sp := it.SelfPoints
		b.elements = append(b.elements, arrow,
			b.centeredText(labelKey, it.Label, sp[1].X+selfLabelGap, (sp[0].Y+sp[2].Y)/2, w, lf.Size, "left", text, nil))
		return
	}
	arrow.BoundElements = []boundRef{{ID: labelKey, Type: "text"}}
	label := b.centeredText(labelKey, it.Label, (it.FromX+it.ToX)/2-w/2, it.Y, w, lf.Size, "center", text, nil)
	label.ContainerID = &arrowKey
	b.elements = append(b.elements, arrow, label)
}

// addFragment emits a fragment: its frame, a rectangle at its box dashed
// as the theme dashes the SVG's; the operator tab at its top left, a
// rectangle TabWidth by TabHeight, with the operator centered left of the
// tab's cut; then, for every section, a dashed divider across the frame at
// its line when it is not the first (whose line is the frame's top), and
// its guard "[label]", its lines kept, from LabelX and centered on LabelY,
// in the fragment label font. The parts share the group f#<i>, so they
// move as one.
func (b *builder) addFragment(i int, f model.PositionedFragment) {
	frame := fragmentID(i)
	gids := []string{frame}
	_, rough := b.textStyle()
	rectangle := func(id string, x, y, w, h float64, strokeStyle string, rnd *roundness) element {
		return element{
			Type:            "rectangle",
			ID:              id,
			X:               round(x),
			Y:               round(y),
			Width:           round(w),
			Height:          round(h),
			StrokeColor:     inkColor,
			BackgroundColor: "transparent",
			FillStyle:       "solid",
			StrokeWidth:     2,
			Roughness:       rough,
			Opacity:         100,
			Seed:            1,
			Version:         1,
			GroupIDs:        gids,
			Roundness:       rnd,
			StrokeStyle:     strokeStyle,
		}
	}
	frameStyle := "solid"
	if b.th.Fragment.StrokeDash != "" {
		frameStyle = "dashed"
	}
	b.elements = append(b.elements, rectangle(frame, f.X, f.Y, f.Width, f.Height, frameStyle, &roundness{Type: 3, Value: 2}))

	ff := b.th.Fragment.LabelFont
	if f.TabWidth > 0 && f.TabHeight > 0 {
		cut := min(f.TabCut, f.TabWidth/2, f.TabHeight/2)
		b.elements = append(b.elements,
			rectangle(fragmentTabID(i), f.X, f.Y, f.TabWidth, f.TabHeight, "solid", nil),
			b.centeredText(fragmentOperatorID(i), f.Type.String(), f.X, f.Y+f.TabHeight/2, f.TabWidth-cut, ff.Size, "center", inkColor, gids))
	}

	for k, sec := range f.Sections {
		if k > 0 {
			pts := []model.Point{{X: f.X, Y: sec.Y}, {X: f.X + f.Width, Y: sec.Y}}
			b.elements = append(b.elements, b.linear("line", dividerID(i, k), pts, inkColor, "dashed", gids))
		}
		if sec.Label != "" {
			b.elements = append(b.elements,
				b.centeredText(guardID(i, k), "["+sec.Label+"]", sec.LabelX, sec.LabelY, sec.LabelWidth, ff.Size, "left", inkColor, gids))
		}
	}
}

// centeredText is a text element in the theme's face at the whole size
// of themeSize, from x and w wide, its lines kept, as tall as they are and
// centered on midY.
func (b *builder) centeredText(id, text string, x, midY, w, themeSize float64, align, color string, gids []string) element {
	size := fontSize(themeSize)
	h := textHeight(text, size)
	family, rough := b.textStyle()
	return element{
		Type:            "text",
		ID:              id,
		X:               round(x),
		Y:               round(midY - h/2),
		Width:           round(w),
		Height:          round(h),
		Text:            text,
		FontSize:        size,
		FontFamily:      family,
		TextAlign:       align,
		VerticalAlign:   "middle",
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

// linear is a line or an arrow (typ) through pts, unbound and without
// heads: its origin pts' first point, its points relative to the origin
// as written, so each lands where the layout put it, and its width and
// height those of their extent.
func (b *builder) linear(typ, id string, pts []model.Point, stroke, strokeStyle string, gids []string) element {
	ox, oy := round(pts[0].X), round(pts[0].Y)
	points := make([][]float64, len(pts))
	var minX, maxX, minY, maxY float64
	for j, p := range pts {
		dx, dy := round(round(p.X)-ox), round(round(p.Y)-oy)
		points[j] = []float64{dx, dy}
		minX, maxX = min(minX, dx), max(maxX, dx)
		minY, maxY = min(minY, dy), max(maxY, dy)
	}
	_, rough := b.textStyle()
	return element{
		Type:            typ,
		ID:              id,
		X:               ox,
		Y:               oy,
		Width:           round(maxX - minX),
		Height:          round(maxY - minY),
		StrokeColor:     stroke,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
		Points:          points,
		StrokeStyle:     strokeStyle,
	}
}
