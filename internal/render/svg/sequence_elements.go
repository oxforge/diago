package svg

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// renderActorBox renders an actor header box with its label's block
// centered in it (SQ2.1), or an actor-kind header's stick figure
// (renderActorFigure).
func renderActorBox(a model.PositionedActor, style theme.ActorStyle, sketch bool) SVGGroup {
	if a.Kind == model.ActorActor {
		return renderActorFigure(a, style)
	}
	var shapeEl Element
	if sketch {
		shapeEl = Path{
			D:           sketchRect(a.BoxX, a.BoxY, a.BoxW, a.BoxH, 4, "actor-"+a.ID),
			Fill:        style.Fill,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
		}
	} else {
		shapeEl = Rect{
			X:           a.BoxX,
			Y:           a.BoxY,
			Width:       a.BoxW,
			Height:      a.BoxH,
			Fill:        style.Fill,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			Rx:          4,
		}
	}
	children := []Element{
		shapeEl,
		blockText(a.BoxX+a.BoxW/2, a.BoxY+a.BoxH/2, a.Label, style.Font),
	}
	return SVGGroup{
		ID:       "actor-" + a.ID,
		Children: children,
	}
}

// renderActorFigure renders an actor-kind header (SQ4.1): no box, but a
// stick figure on the lifeline, its head a circle filled as a box is, and
// its label's block centered on the lifeline under it, ending where the
// lifeline starts (model.FigureAbove). The sketch style draws the same
// figure: a sketched line too short to bend is straight, and the wobble
// of a sketched circle would blot a head this small.
func renderActorFigure(a model.PositionedActor, style theme.ActorStyle) SVGGroup {
	_, labelH := font.MeasureText(a.Label, style.Font.Size, style.Font.Family)
	f := model.FigureAbove(a, labelH)
	children := []Element{Circle{
		CX: f.HeadX, CY: f.HeadY, R: f.HeadR,
		Fill: style.Fill, Stroke: style.Stroke, StrokeWidth: style.StrokeWidth,
	}}
	for _, l := range f.Limbs() {
		children = append(children, Line{
			X1: l[0].X, Y1: l[0].Y, X2: l[1].X, Y2: l[1].Y,
			Stroke: style.Stroke, StrokeWidth: style.StrokeWidth,
		})
	}
	children = append(children, blockText(a.LineX, a.LineTop-labelH/2, a.Label, style.Font))
	return SVGGroup{
		ID:       "actor-" + a.ID,
		Children: children,
	}
}

// renderFragment renders a fragment's frame, its operator tab, its section
// dividers and its guards, at the positions the layout gave them.
// sectionClass returns the CSS class for section k; nil draws no
// per-section wrapper groups, the plain render.
func renderFragment(idx int, f model.PositionedFragment, style theme.FragmentStyle, sectionClass func(k int) string) SVGGroup {
	children := []Element{
		// Background fill rect.
		Rect{
			X:           f.X,
			Y:           f.Y,
			Width:       f.Width,
			Height:      f.Height,
			Fill:        style.Fill,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			StrokeDash:  style.StrokeDash,
			Rx:          2,
		},
	}
	if f.TabWidth > 0 && f.TabHeight > 0 {
		children = append(children, fragmentTab(f, style)...)
	}

	// A guard is "[", its lines and "]", a tspan per line from its left,
	// the block centered on LabelY as the layout measured it (SQ2.3).
	guard := func(sec model.PositionedFragmentSection) Element {
		t := blockText(sec.LabelX, sec.LabelY, "["+sec.Label+"]", style.LabelFont)
		t.Anchor = "start"
		return t
	}

	// Every section: a dashed divider for each after the first, and the
	// guard.
	for i, sec := range f.Sections {
		var sectionChildren []Element
		if i > 0 {
			sectionChildren = append(sectionChildren, Line{
				X1:          f.X,
				Y1:          sec.Y,
				X2:          f.X + f.Width,
				Y2:          sec.Y,
				Stroke:      style.Stroke,
				StrokeWidth: style.StrokeWidth,
				StrokeDash:  model.SectionDividerDash,
			})
		}
		if sec.Label != "" {
			sectionChildren = append(sectionChildren, guard(sec))
		}
		if sectionClass != nil {
			children = append(children, SVGGroup{
				ID:       fmt.Sprintf("fragment-%d-section-%d", idx, i),
				Class:    sectionClass(i),
				Children: sectionChildren,
			})
		} else {
			children = append(children, sectionChildren...)
		}
	}

	return SVGGroup{
		ID:       fmt.Sprintf("fragment-%d", idx),
		Children: children,
	}
}

// fragmentTab renders the operator tab at a frame's top-left: a pentagon,
// solid in the frame's stroke and fill, its bottom-right corner cut, with
// the operator (alt, opt, loop, par, break) centered left of the cut.
func fragmentTab(f model.PositionedFragment, style theme.FragmentStyle) []Element {
	x, y, w, h := f.X, f.Y, f.TabWidth, f.TabHeight
	cut := min(f.TabCut, w/2, h/2)
	return []Element{
		Path{
			D: fmt.Sprintf("M %s %s L %s %s L %s %s L %s %s L %s %s Z",
				ff(x), ff(y), ff(x+w), ff(y), ff(x+w), ff(y+h-cut), ff(x+w-cut), ff(y+h), ff(x), ff(y+h)),
			Fill:        style.Fill,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
		},
		Text{
			X:                x + (w-cut)/2,
			Y:                y + h/2,
			Content:          f.Type.String(),
			FontFamily:       style.LabelFont.Family,
			FontSize:         fmt.Sprintf("%g", style.LabelFont.Size),
			FontWeight:       fmt.Sprintf("%d", style.LabelFont.Weight),
			Fill:             style.LabelFont.Color,
			Anchor:           "middle",
			DominantBaseline: "central",
		},
	}
}

// renderNote renders a note (SQ3.6): its box with the top-right corner
// folded, model.NoteFold deep (half the box's smaller side at most), in
// the theme's note fill and stroke and the actor stroke width, the fold
// drawn over it, and its text block centered in the box, each line
// centered, in the edge label font and the note's text color. The sketch
// style draws the same outline and fold, hand-drawn.
func renderNote(idx int, it model.PositionedInteraction, th theme.Theme, sketch bool) SVGGroup {
	x, y, w, h := it.NoteX, it.NoteY, it.NoteW, it.NoteH
	f := min(model.NoteFold, w/2, h/2)
	outline := []model.Point{{X: x, Y: y}, {X: x + w - f, Y: y}, {X: x + w, Y: y + f}, {X: x + w, Y: y + h}, {X: x, Y: y + h}}
	fold := []model.Point{{X: x + w - f, Y: y}, {X: x + w - f, Y: y + f}, {X: x + w, Y: y + f}}
	id := fmt.Sprintf("note-%d", idx)
	var body, flap string
	if sketch {
		body, flap = sketchPolygon(outline, id), sketchPolyline(fold, id+"-fold", nil)
	} else {
		body, flap = pathThrough(outline)+" Z", pathThrough(fold)
	}
	style := th.Note
	lf := th.Edge.LabelFont
	lf.Color = style.Text
	return SVGGroup{
		ID: fmt.Sprintf("interaction-%d", idx),
		Children: []Element{
			Path{D: body, Fill: style.Fill, Stroke: style.Stroke, StrokeWidth: th.Actor.StrokeWidth},
			Path{D: flap, Fill: style.Fill, Stroke: style.Stroke, StrokeWidth: th.Actor.StrokeWidth},
			blockText(x+w/2, y+h/2, it.Note, lf),
		},
	}
}

// pathThrough is an SVG path's d through pts: a move to the first, then a
// line to each of the others.
func pathThrough(pts []model.Point) string {
	var b strings.Builder
	for i, pt := range pts {
		if i > 0 {
			b.WriteString(" L ")
		} else {
			b.WriteString("M ")
		}
		b.WriteString(ff(pt.X) + " " + ff(pt.Y))
	}
	return b.String()
}

// renderInteraction renders a single interaction arrow with its label.
//
// backingClass classes the label's backing rect: "backing" in a
// status-aware render, so the status stroke skips it; "" in a plain render.
func renderInteraction(idx int, it model.PositionedInteraction, style theme.EdgeAppearance, background string, sketch bool, filledMarkerOverride, openMarkerOverride, backingClass string) SVGGroup {
	strokeDash := ""
	markerID := arrowMarkerID
	switch it.Style {
	case model.InteractionDashed:
		strokeDash = model.DashedMessageDash
	case model.InteractionAsync:
		markerID = openArrowMarkerID
	}
	// Apply marker overrides for colored interactions.
	if filledMarkerOverride != "" && it.Style != model.InteractionAsync {
		markerID = filledMarkerOverride
	} else if openMarkerOverride != "" && it.Style == model.InteractionAsync {
		markerID = openMarkerOverride
	}

	markerRef := fmt.Sprintf("url(#%s)", markerID)
	var children []Element

	if it.IsSelf {
		children = renderSelfInteraction(it, style, strokeDash, markerRef, sketch)
	} else {
		children = renderNormalInteraction(it, style, background, strokeDash, markerRef, sketch, backingClass)
	}

	return SVGGroup{
		ID:       fmt.Sprintf("interaction-%d", idx),
		Children: children,
	}
}

// renderNormalInteraction renders a straight arrow between two different
// actors, its label's block centered on the arrow's middle over a backing
// (SQ2.2).
func renderNormalInteraction(
	it model.PositionedInteraction,
	style theme.EdgeAppearance,
	background string,
	strokeDash string,
	markerRef string,
	sketch bool,
	backingClass string,
) []Element {
	pts := []model.Point{
		{X: it.FromX, Y: it.Y},
		{X: it.ToX, Y: it.Y},
	}
	var arrowEl Element
	if sketch {
		edgeID := fmt.Sprintf("%s-%s", it.From, it.To)
		arrowEl = Path{
			D:           sketchPolyline(pts, edgeID, nil),
			Fill:        "none",
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			StrokeDash:  strokeDash,
			MarkerEnd:   markerRef,
		}
	} else {
		arrowEl = Polyline{
			Points:      pts,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			StrokeDash:  strokeDash,
			MarkerEnd:   markerRef,
		}
	}
	children := []Element{arrowEl}

	if it.Label != "" {
		midX := (it.FromX + it.ToX) / 2
		labelY := it.Y
		lw, lh := font.MeasureText(it.Label, style.LabelFont.Size, style.LabelFont.Family)
		padX, padY := 4.0, 2.0
		children = append(children,
			Rect{
				Class:       backingClass,
				X:           midX - lw/2 - padX,
				Y:           labelY - lh/2 - padY,
				Width:       lw + padX*2,
				Height:      lh + padY*2,
				Fill:        background,
				FillOpacity: 0.75,
			},
			blockText(midX, labelY, it.Label, style.LabelFont),
		)
	}
	return children
}

// renderSelfInteraction renders a U-shaped self-message loop.
func renderSelfInteraction(
	it model.PositionedInteraction,
	style theme.EdgeAppearance,
	strokeDash string,
	markerRef string,
	sketch bool,
) []Element {
	if len(it.SelfPoints) < 4 {
		return []Element{}
	}
	var arrowEl Element
	if sketch {
		edgeID := fmt.Sprintf("%s-self-%s", it.From, it.To)
		arrowEl = Path{
			D:           sketchPolyline(it.SelfPoints, edgeID, nil),
			Fill:        "none",
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			StrokeDash:  strokeDash,
			MarkerEnd:   markerRef,
		}
	} else {
		arrowEl = Polyline{
			Points:      it.SelfPoints,
			Stroke:      style.Stroke,
			StrokeWidth: style.StrokeWidth,
			StrokeDash:  strokeDash,
			MarkerEnd:   markerRef,
		}
	}
	children := []Element{arrowEl}

	if it.Label != "" {
		// The label's block right of the loop, centered on its middle
		// (SQ2.2).
		label := blockText(it.SelfPoints[1].X+model.SelfMessageLabelGap, (it.SelfPoints[0].Y+it.SelfPoints[2].Y)/2, it.Label, style.LabelFont)
		label.Anchor = "start"
		children = append(children, label)
	}
	return children
}
