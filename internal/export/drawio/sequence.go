package drawio

import (
	"fmt"

	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// ExportSequence converts a PositionedSequence to a draw.io XML file,
// ending in a newline. It draws what the SVG draws, where the layout put
// it, back to front as the SVG does: the fragments, the lifelines, the
// activation bars, the steps (messages and notes), then the actor headers,
// and the title above. Every cell is a plain one (rectangles, free edges,
// text, and draw.io's umlFrame, umlActor and note), so the geometry stays
// diago's. d is
// nil for a plain export; a diff export paints each element in its
// status, as the SVG does (an actor's lifeline and activation bars in the
// actor's, a same section in its fragment's), and draws the change list
// below the diagram.
func ExportSequence(ps *model.PositionedSequence, th theme.Theme, d *export.Diff) []byte {
	cells := baseCells()
	for i, f := range ps.Fragments {
		cells = appendFragment(cells, i, f, th, d)
	}
	for _, a := range ps.Actors {
		cells = append(cells, lifeline(a, th, d))
	}
	for i, act := range ps.Activations {
		cells = append(cells, activation(i, act, th, d))
	}
	for i, it := range ps.Interactions {
		if it.IsNote() {
			cells = append(cells, note(i, it, th, d))
			continue
		}
		cells = appendMessage(cells, i, it, th, d)
	}
	for _, a := range ps.Actors {
		cells = append(cells, actorBox(a, th, d))
	}
	cells = appendDiagramTitle(cells, ps.Title, ps.Width, th.Actor.Font)
	cells = appendChangeRows(cells, d.Rows(ps.Height, nil, th), th)
	return marshal(cells)
}

// actorBox is an actor's header box, rounded as the SVG's (radius 4: the
// arc size is its diameter), its label centered in it, in the actor font;
// an actor-kind header is draw.io's own umlActor shape where the SVG
// draws the figure (model.FigureAbove), its label under it,
// model.FigureGap down, unwrapped, as the SVG puts it. An accent sets its
// fill, stroke and text as on a node.
func actorBox(a model.PositionedActor, th theme.Theme, d *export.Diff) mxCell {
	af := th.Actor.Font
	style := fmt.Sprintf("rounded=1;absoluteArcSize=1;arcSize=8;whiteSpace=wrap;html=1;fontSize=%g;%s", af.Size, bold(af))
	geo := vertexGeometry(a.BoxX, a.BoxY, a.BoxW, a.BoxH)
	if a.Kind == model.ActorActor {
		_, labelH := font.MeasureText(a.Label, af.Size, af.Family)
		f := model.FigureAbove(a, labelH)
		style = fmt.Sprintf("shape=umlActor;verticalLabelPosition=bottom;verticalAlign=top;spacing=0;spacingTop=%g;html=1;fontSize=%g;%s",
			model.FigureGap, af.Size, bold(af))
		geo = vertexGeometry(f.HeadX-model.FigureWidth/2, f.Feet()-model.FigureHeight, model.FigureWidth, model.FigureHeight)
	}
	style = paintShape(style+accentStyle(a.Color, theme.ElementNode, th, d), d.Actor(a.ID), th)
	return mxCell{
		ID:       actorCell(a.ID),
		Value:    htmlValue(a.Label),
		Style:    style,
		Vertex:   "1",
		Parent:   layerCell,
		Geometry: geo,
	}
}

// lifeline is an actor's dashed lifeline, a free edge from LineTop down to
// LineBottom, in its accent's stroke when it has one, as the SVG's, or in
// a diff its actor's status.
func lifeline(a model.PositionedActor, th theme.Theme, d *export.Diff) mxCell {
	style := "startArrow=none;endArrow=none;" + dashed(model.LifelineDash)
	if accent := th.Accent(a.Color); accent != "" && d == nil {
		style += fmt.Sprintf("strokeColor=%s;", theme.DeriveColors(accent, th.Background, theme.ElementNode).Stroke)
	}
	style = paintShape(style, d.Actor(a.ID), th)
	return freeEdge(lifelineCell(a.ID), "", style, []model.Point{{X: a.LineX, Y: a.LineTop}, {X: a.LineX, Y: a.LineBottom}})
}

// activation is an activation bar: a filled rectangle at its box, over the
// lifeline, in a diff in its actor's status. The layout offsets a nested
// bar and lists the bars by depth (SQ5.3), so in list order a nested one
// lies over the one it nests in.
func activation(i int, act model.PositionedActivation, th theme.Theme, d *export.Diff) mxCell {
	return mxCell{
		ID:       activationCell(i),
		Style:    paintShape("rounded=0;", d.Actor(act.ActorID), th),
		Vertex:   "1",
		Parent:   layerCell,
		Geometry: vertexGeometry(act.X, act.Y, act.Width, act.Height),
	}
}

// appendMessage appends a message: a free edge from (FromX, Y) to (ToX,
// Y), or along a self-message's four SelfPoints, with a filled head
// (solid, or dashed with the SVG's dashes) or an open one (async), in its
// accent when it has one. A straight message's label is the edge's value,
// which draw.io centers on it over the page's color, as the SVG does; a
// self-message's is a text cell of its own, model.SelfMessageLabelGap
// right of the loop and centered on its middle. A self-message without its
// four points draws nothing, as in the SVG. A diff paints the message and
// its label in its status and drops its accent, as the SVG does.
func appendMessage(cells []mxCell, i int, it model.PositionedInteraction, th theme.Theme, d *export.Diff) []mxCell {
	if it.IsSelf && len(it.SelfPoints) < 4 {
		return cells
	}
	style := "startArrow=none;endArrow=block;endFill=1;"
	switch it.Style {
	case model.InteractionDashed:
		style += dashed(model.DashedMessageDash)
	case model.InteractionAsync:
		style = "startArrow=none;endArrow=open;"
	}
	lf := th.Edge.LabelFont
	style += fmt.Sprintf("labelBackgroundColor=default;fontSize=%g;", lf.Size)
	fontColor := ""
	if accent := th.Accent(it.Color); accent != "" && d == nil {
		dc := theme.DeriveColors(accent, th.Background, theme.ElementEdge)
		style += fmt.Sprintf("strokeColor=%s;fontColor=%s;", dc.Stroke, dc.Text)
		fontColor = fmt.Sprintf("fontColor=%s;", dc.Text)
	}
	status := d.Interaction(i)
	style = paintShape(style, status, th)

	if !it.IsSelf {
		pts := []model.Point{{X: it.FromX, Y: it.Y}, {X: it.ToX, Y: it.Y}}
		return append(cells, freeEdge(messageCell(i), it.Label, style, pts))
	}
	cells = append(cells, freeEdge(messageCell(i), "", style, it.SelfPoints))
	if it.Label == "" {
		return cells
	}
	sp := it.SelfPoints
	w, h := font.MeasureText(it.Label, lf.Size, lf.Family)
	return append(cells, mxCell{
		ID:       messageLabelCell(i),
		Value:    it.Label,
		Style:    paintText(fmt.Sprintf("text;align=left;verticalAlign=middle;spacing=0;fontSize=%g;%s", lf.Size, fontColor), status, th),
		Vertex:   "1",
		Parent:   layerCell,
		Geometry: vertexGeometry(sp[1].X+model.SelfMessageLabelGap, (sp[0].Y+sp[2].Y)/2-h/2, w, h),
	})
}

// note is a note (SQ3): draw.io's note shape at its laid-out box, its
// folded corner as deep as the SVG's (model.NoteFold, at most half the
// box's side), filled, stroked and lettered in the theme's note colors,
// its text centered, its lines kept, in the message label font. A diff
// paints it in its step's status, as the SVG does.
func note(i int, it model.PositionedInteraction, th theme.Theme, d *export.Diff) mxCell {
	lf := th.Edge.LabelFont
	fold := min(model.NoteFold, it.NoteW/2, it.NoteH/2)
	style := fmt.Sprintf("shape=note;size=%g;whiteSpace=wrap;html=1;fillColor=%s;strokeColor=%s;fontColor=%s;fontSize=%g;%s",
		round(fold), th.Note.Fill, th.Note.Stroke, th.Note.Text, lf.Size, bold(lf))
	return mxCell{
		ID:       noteCell(i),
		Value:    htmlValue(it.Note),
		Style:    paintShape(style, d.Interaction(i), th),
		Vertex:   "1",
		Parent:   layerCell,
		Geometry: vertexGeometry(it.NoteX, it.NoteY, it.NoteW, it.NoteH),
	}
}

// appendFragment appends a fragment: draw.io's umlFrame at its box, its
// tab TabWidth by TabHeight with the operator in it, dashed as the theme
// dashes the SVG's frame; then, for every section, a dashed divider
// across the frame at its line when it is not the first (whose line is the
// frame's top), and its guard "[label]", its lines kept, from LabelX and
// centered on LabelY, in the fragment label font. A diff paints the frame
// in the fragment's status, and a section's divider and guard in the
// section's (export.Diff.SectionInFrame).
func appendFragment(cells []mxCell, i int, f model.PositionedFragment, th theme.Theme, d *export.Diff) []mxCell {
	ff := th.Fragment.LabelFont
	style := fmt.Sprintf("shape=umlFrame;width=%g;height=%g;fontSize=%g;%s", round(f.TabWidth), round(f.TabHeight), ff.Size, bold(ff))
	if dash := th.Fragment.StrokeDash; dash != "" {
		style += dashed(dash)
	}
	style = paintShape(style, d.Fragment(i), th)
	cells = append(cells, mxCell{
		ID:       fragmentCell(i),
		Value:    f.Type.String(),
		Style:    style,
		Vertex:   "1",
		Parent:   layerCell,
		Geometry: vertexGeometry(f.X, f.Y, f.Width, f.Height),
	})
	for k, sec := range f.Sections {
		if k > 0 {
			pts := []model.Point{{X: f.X, Y: sec.Y}, {X: f.X + f.Width, Y: sec.Y}}
			style := paintShape("startArrow=none;endArrow=none;"+dashed(model.SectionDividerDash), d.SectionInFrame(i, k), th)
			cells = append(cells, freeEdge(dividerCell(i, k), "", style, pts))
		}
		if sec.Label == "" {
			continue
		}
		guard := "[" + sec.Label + "]"
		_, h := font.MeasureText(guard, ff.Size, ff.Family)
		cells = append(cells, mxCell{
			ID:       guardCell(i, k),
			Value:    guard,
			Style:    paintText(fmt.Sprintf("text;align=left;verticalAlign=middle;spacing=0;fontSize=%g;%s", ff.Size, bold(ff)), d.SectionInFrame(i, k), th),
			Vertex:   "1",
			Parent:   layerCell,
			Geometry: vertexGeometry(sec.LabelX, sec.LabelY-h/2, sec.LabelWidth, h),
		})
	}
	return cells
}

// freeEdge is an edge cell on no cell: from pts' first point to its last
// (its sourcePoint and targetPoint), through the others, drawn straight
// between them.
func freeEdge(id, value, style string, pts []model.Point) mxCell {
	first, last := pts[0], pts[len(pts)-1]
	geo := &mxGeometry{
		Relative: "1",
		As:       "geometry",
		Ends: []mxPoint{
			{X: round(first.X), Y: round(first.Y), As: "sourcePoint"},
			{X: round(last.X), Y: round(last.Y), As: "targetPoint"},
		},
	}
	if len(pts) > 2 {
		inner := make([]mxPoint, 0, len(pts)-2)
		for _, p := range pts[1 : len(pts)-1] {
			inner = append(inner, mxPoint{X: round(p.X), Y: round(p.Y)})
		}
		geo.Points = &mxArray{As: "points", Points: inner}
	}
	return mxCell{ID: id, Value: value, Style: style, Edge: "1", Parent: layerCell, Geometry: geo}
}

// vertexGeometry is a vertex's geometry on the page: its top left, width
// and height.
func vertexGeometry(x, y, w, h float64) *mxGeometry {
	return &mxGeometry{X: round(x), Y: round(y), Width: round(w), Height: round(h), As: "geometry"}
}

// bold is the fontStyle of a font drawn at weight 600 or more, "" for a
// lighter one.
func bold(f theme.FontStyle) string {
	if f.Weight >= 600 {
		return "fontStyle=1;"
	}
	return ""
}
