package excalidraw

import (
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// inkColor is the stroke and text color of an element without an accent.
const inkColor = "#1e1e1e"

// ExportSequence converts a PositionedSequence to an Excalidraw v2 JSON
// file, ending in a newline. It draws what the SVG draws, where the layout
// put it, back to front as the SVG does: the fragments, the lifelines, the
// activation bars, the steps (messages and notes), then the actor headers,
// and the title above. The arrows are free: a sequence has no shape for them to bind to.
// d is nil for a plain export; a diff export paints each element in its
// status, as the SVG does (an actor's lifeline and activation bars in the
// actor's, a same section in its fragment's), and draws the change list
// below the diagram.
func ExportSequence(ps *model.PositionedSequence, th theme.Theme, d *export.Diff) ([]byte, error) {
	b := builder{th: th, d: d}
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
		if it.IsNote() {
			b.addNote(i, it)
			continue
		}
		b.addMessage(i, it)
	}
	for _, a := range ps.Actors {
		b.addActor(a)
	}
	b.addDiagramTitle(ps.Title, ps.Width, th.Actor.Font)
	b.addChangeRows(d.Rows(ps.Height, nil, th))
	return marshal(b.elements)
}

// addActor emits an actor's header box, its corners of radius 4 as the
// SVG's, and its label bound to it, centered, in the actor font, or an
// actor-kind header's figure (addFigure). The box, its label and its
// lifeline share the group a:<id>, so they move as one.
func (b *builder) addActor(a model.PositionedActor) {
	if a.Kind == model.ActorActor {
		b.addFigure(a)
		return
	}
	stroke, fill, text := b.colors(a.Color, theme.ElementNode)
	status := b.d.Actor(a.ID)
	box, label := actorID(a.ID), actorTextID(a.ID)
	gids := []string{box}
	_, rough := b.textStyle()
	rect := element{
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
	}
	b.paintShape(&rect, status)
	t := b.centeredText(label, a.Label, a.BoxX, a.BoxY+a.BoxH/2, a.BoxW, b.th.Actor.Font.Size, "center", text, gids)
	t.ContainerID = &box
	b.paintText(&t, status)
	b.elements = append(b.elements, rect, t)
}

// addFigure emits an actor-kind header as the SVG draws it
// (model.FigureAbove): an ellipse for the head, filled as a box is, and
// four lines for the body, the arms and the legs, then the label, free,
// centered on the lifeline under the figure and ending where the lifeline
// starts. Every part shares the group a:<id> with the lifeline, the head
// taking the actor's own id.
func (b *builder) addFigure(a model.PositionedActor) {
	stroke, fill, text := b.colors(a.Color, theme.ElementNode)
	status := b.d.Actor(a.ID)
	gids := []string{actorID(a.ID)}
	af := b.th.Actor.Font
	_, labelH := font.MeasureText(a.Label, af.Size, af.Family)
	f := model.FigureAbove(a, labelH)
	_, rough := b.textStyle()
	head := element{
		Type:            "ellipse",
		ID:              actorID(a.ID),
		X:               round(f.HeadX - f.HeadR),
		Y:               round(f.HeadY - f.HeadR),
		Width:           round(2 * f.HeadR),
		Height:          round(2 * f.HeadR),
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
	b.paintShape(&head, status)
	b.elements = append(b.elements, head)
	ids := [4]string{figureBodyID(a.ID), figureArmsID(a.ID), figureLeftLegID(a.ID), figureRightLegID(a.ID)}
	for i, l := range f.Limbs() {
		limb := b.linear("line", ids[i], l[:], stroke, "solid", gids)
		b.paintShape(&limb, status)
		b.elements = append(b.elements, limb)
	}
	t := b.centeredText(actorTextID(a.ID), a.Label, a.BoxX, a.LineTop-labelH/2, a.BoxW, af.Size, "center", text, gids)
	b.paintText(&t, status)
	b.elements = append(b.elements, t)
}

// addLifeline emits an actor's dashed lifeline from LineTop down to
// LineBottom, in its accent's stroke when it has one, as the SVG's, or in
// a diff its actor's status.
func (b *builder) addLifeline(a model.PositionedActor) {
	stroke, _, _ := b.colors(a.Color, theme.ElementNode)
	pts := []model.Point{{X: a.LineX, Y: a.LineTop}, {X: a.LineX, Y: a.LineBottom}}
	line := b.linear("line", lifelineID(a.ID), pts, stroke, "dashed", []string{actorID(a.ID)})
	b.paintShape(&line, b.d.Actor(a.ID))
	b.elements = append(b.elements, line)
}

// addActivation emits an activation bar: a rectangle at its box, filled in
// the canvas color so the lifeline does not show through it, in a diff in
// its actor's status. The layout offsets a nested bar and lists the bars by
// depth (SQ5.3), so in list order a nested one lies over the one it nests
// in.
func (b *builder) addActivation(i int, act model.PositionedActivation) {
	_, rough := b.textStyle()
	bar := element{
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
	}
	b.paintShape(&bar, b.d.Actor(act.ActorID))
	b.elements = append(b.elements, bar)
}

// addMessage emits a message: an arrow from (FromX, Y) to (ToX, Y), or
// along a self-message's four SelfPoints, with a filled head (solid, or
// dashed) or an open one (async), in its accent when it has one. A
// straight message's label is bound to its arrow, centered on its middle;
// a self-message's is free, model.SelfMessageLabelGap right of the loop
// and centered on its middle, as the SVG draws it. A self-message without
// its four points draws nothing, as in the SVG. A diff paints the message
// and its label in its status and drops its accent, as the SVG does.
func (b *builder) addMessage(i int, it model.PositionedInteraction) {
	if it.IsSelf && len(it.SelfPoints) < 4 {
		return
	}
	stroke, _, text := b.colors(it.Color, theme.ElementEdge)
	status := b.d.Interaction(i)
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
	b.paintShape(&arrow, status)

	if it.Label == "" {
		b.elements = append(b.elements, arrow)
		return
	}
	lf := b.th.Edge.LabelFont
	w, _ := font.MeasureText(it.Label, lf.Size, lf.Family)
	if it.IsSelf {
		sp := it.SelfPoints
		label := b.centeredText(labelKey, it.Label, sp[1].X+model.SelfMessageLabelGap, (sp[0].Y+sp[2].Y)/2, w, lf.Size, "left", text, nil)
		b.paintText(&label, status)
		b.elements = append(b.elements, arrow, label)
		return
	}
	arrow.BoundElements = []boundRef{{ID: labelKey, Type: "text"}}
	label := b.centeredText(labelKey, it.Label, (it.FromX+it.ToX)/2-w/2, it.Y, w, lf.Size, "center", text, nil)
	label.ContainerID = &arrowKey
	b.paintText(&label, status)
	b.elements = append(b.elements, arrow, label)
}

// addNote emits a note (SQ3): a square-cornered rectangle at its laid-out
// box, filled and stroked in the theme's note colors, and its text bound
// to it, centered, its lines kept, in the message label size and the
// note's text color; Excalidraw has no folded corner. The two share the
// group note#<i>, so they move as one. A diff paints both in the step's
// status, as the SVG does.
func (b *builder) addNote(i int, it model.PositionedInteraction) {
	status := b.d.Interaction(i)
	box, label := noteID(i), noteTextID(i)
	gids := []string{box}
	_, rough := b.textStyle()
	rect := element{
		Type:            "rectangle",
		ID:              box,
		X:               round(it.NoteX),
		Y:               round(it.NoteY),
		Width:           round(it.NoteW),
		Height:          round(it.NoteH),
		StrokeColor:     b.th.Note.Stroke,
		BackgroundColor: b.th.Note.Fill,
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
		BoundElements:   []boundRef{{ID: label, Type: "text"}},
	}
	b.paintShape(&rect, status)
	t := b.centeredText(label, it.Note, it.NoteX, it.NoteY+it.NoteH/2, it.NoteW, b.th.Edge.LabelFont.Size, "center", b.th.Note.Text, gids)
	t.ContainerID = &box
	b.paintText(&t, status)
	b.elements = append(b.elements, rect, t)
}

// addFragment emits a fragment: its frame, a rectangle at its box dashed
// as the theme dashes the SVG's; the operator tab at its top left, a
// rectangle TabWidth by TabHeight, with the operator centered left of the
// tab's cut; then, for every section, a dashed divider across the frame at
// its line when it is not the first (whose line is the frame's top), and
// its guard "[label]", its lines kept, from LabelX and centered on LabelY,
// in the fragment label font. The parts share the group f#<i>, so they
// move as one. A diff paints the frame, its tab and its operator in the
// fragment's status, and a section's divider and guard in the section's
// (export.Diff.SectionInFrame).
func (b *builder) addFragment(i int, f model.PositionedFragment) {
	frame := fragmentID(i)
	gids := []string{frame}
	status := b.d.Fragment(i)
	_, rough := b.textStyle()
	rectangle := func(id string, x, y, w, h float64, strokeStyle string, rnd *roundness) element {
		el := element{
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
		b.paintShape(&el, status)
		return el
	}
	frameStyle := "solid"
	if b.th.Fragment.StrokeDash != "" {
		frameStyle = "dashed"
	}
	b.elements = append(b.elements, rectangle(frame, f.X, f.Y, f.Width, f.Height, frameStyle, &roundness{Type: 3, Value: 2}))

	ff := b.th.Fragment.LabelFont
	if f.TabWidth > 0 && f.TabHeight > 0 {
		cut := min(f.TabCut, f.TabWidth/2, f.TabHeight/2)
		op := b.centeredText(fragmentOperatorID(i), f.Type.String(), f.X, f.Y+f.TabHeight/2, f.TabWidth-cut, ff.Size, "center", inkColor, gids)
		b.paintText(&op, status)
		b.elements = append(b.elements, rectangle(fragmentTabID(i), f.X, f.Y, f.TabWidth, f.TabHeight, "solid", nil), op)
	}

	for k, sec := range f.Sections {
		section := b.d.SectionInFrame(i, k)
		if k > 0 {
			pts := []model.Point{{X: f.X, Y: sec.Y}, {X: f.X + f.Width, Y: sec.Y}}
			divider := b.linear("line", dividerID(i, k), pts, inkColor, "dashed", gids)
			b.paintShape(&divider, section)
			b.elements = append(b.elements, divider)
		}
		if sec.Label != "" {
			guard := b.centeredText(guardID(i, k), "["+sec.Label+"]", sec.LabelX, sec.LabelY, sec.LabelWidth, ff.Size, "left", inkColor, gids)
			b.paintText(&guard, section)
			b.elements = append(b.elements, guard)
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
