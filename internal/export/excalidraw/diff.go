package excalidraw

import (
	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/theme"
)

// paintShape paints status s on a shape, a line or an arrow as the SVG's
// diff styles paint one (export.StatusPaint): its stroke in the status
// color, its stroke width, its dashes and its opacity. An element of no
// status keeps its own.
func (b *builder) paintShape(el *element, s diff.Status) {
	p := export.StatusPaint(s, b.th)
	if p.Color != "" {
		el.StrokeColor = p.Color
	}
	if p.Width > 0 {
		el.StrokeWidth = p.Width
	}
	if p.Dash != "" {
		el.StrokeStyle = "dashed"
	}
	el.Opacity = p.Opacity
}

// paintText paints status s on a text element: its color and its opacity.
// Excalidraw has no strikethrough, so a removed text is only colored and
// faded.
func (b *builder) paintText(el *element, s diff.Status) {
	p := export.StatusPaint(s, b.th)
	if p.Color != "" {
		el.StrokeColor = p.Color
	}
	el.Opacity = p.Opacity
}

// colors is an element's stroke, fill and text color from its own color
// for an element of kind: the accent's, or in a diff, whose status paints
// the strokes and the text, its fill alone, as in the SVG; ink on no fill
// without an accent.
func (b *builder) colors(color string, kind theme.ElementKind) (stroke, fill, text string) {
	stroke, fill, text = inkColor, "transparent", inkColor
	if accent := b.th.Accent(color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, kind)
		fill = dc.Fill
		if b.d == nil {
			stroke, text = dc.Stroke, dc.Text
		}
	}
	return stroke, fill, text
}

// addChangeRows emits a diff's change list, a text per row where
// export.Diff.Rows puts it, left-aligned and centered on its line, in the
// edge label font and its status color, the caption in ink.
func (b *builder) addChangeRows(rows []export.Row) {
	lf := b.th.Edge.LabelFont
	for _, r := range rows {
		color := inkColor
		if r.Color != "" {
			color = r.Color
		}
		w, _ := font.MeasureText(r.Text, lf.Size, lf.Family)
		b.elements = append(b.elements, b.centeredText(r.ID, r.Text, r.X, r.Y, w, lf.Size, "left", color, nil))
	}
}
