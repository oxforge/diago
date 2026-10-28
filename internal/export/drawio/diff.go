package drawio

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/theme"
)

// strikeThrough is draw.io's fontStyle bit for struck-through text, beside
// 1 for bold.
const strikeThrough = 8

// restyle is style with the key=value pairs of add, a style fragment, set
// in it: a key style already sets takes its new value in place, any other
// is appended.
func restyle(style, add string) string {
	var tokens []string
	for _, tok := range strings.Split(style, ";") {
		if tok != "" {
			tokens = append(tokens, tok)
		}
	}
	for _, kv := range strings.Split(add, ";") {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if i := slices.IndexFunc(tokens, func(tok string) bool { return strings.HasPrefix(tok, key+"=") }); i >= 0 {
			tokens[i] = kv
		} else {
			tokens = append(tokens, kv)
		}
	}
	if len(tokens) == 0 {
		return ""
	}
	return strings.Join(tokens, ";") + ";"
}

// fontStyleBits is the fontStyle a style sets, 0 when it sets none.
func fontStyleBits(style string) int {
	for _, tok := range strings.Split(style, ";") {
		if v, ok := strings.CutPrefix(tok, "fontStyle="); ok {
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	return 0
}

// paintShape is the style of a shape or an edge, and of the text it
// carries, with status s painted on it as the SVG's diff styles paint one
// (export.StatusPaint): the stroke and text in the status color, the
// stroke width, the dashes, the shape's and the text's opacity, and the
// text struck through. An element of no status keeps its style.
func paintShape(style string, s diff.Status, th theme.Theme) string {
	p := export.StatusPaint(s, th)
	add := ""
	if p.Color != "" {
		add += "strokeColor=" + p.Color + ";"
	}
	if p.Width > 0 {
		add += fmt.Sprintf("strokeWidth=%g;", p.Width)
	}
	if p.Dash != "" {
		add += dashed(p.Dash)
	}
	if p.Opacity < 100 {
		add += fmt.Sprintf("opacity=%d;", p.Opacity)
	}
	if add != "" {
		style = restyle(style, add)
	}
	return paintText(style, s, th)
}

// paintText is a text cell's style with status s painted on its text: its
// color, its opacity and its strikethrough. A text cell takes no stroke,
// which would draw a border around it.
func paintText(style string, s diff.Status, th theme.Theme) string {
	p := export.StatusPaint(s, th)
	add := ""
	if p.Color != "" {
		add += "fontColor=" + p.Color + ";"
	}
	if p.Opacity < 100 {
		add += fmt.Sprintf("textOpacity=%d;", p.Opacity)
	}
	if p.Strike {
		add += fmt.Sprintf("fontStyle=%d;", fontStyleBits(style)|strikeThrough)
	}
	if add == "" {
		return style
	}
	return restyle(style, add)
}

// markLine is a member line's HTML marked with its status: in the status
// color, and struck through when removed. A line of no status, or an
// unchanged one, stays as it is.
func markLine(line string, s diff.Status, th theme.Theme) string {
	p := export.StatusPaint(s, th)
	if p.Strike {
		line = "<s>" + line + "</s>"
	}
	if p.Color != "" {
		line = `<font color="` + html.EscapeString(p.Color) + `">` + line + "</font>"
	}
	return line
}

// accentStyle is the style an accent gives an element of kind: its fill,
// stroke and text color, or in a diff, whose status paints the strokes and
// the text, its fill alone, as in the SVG. "" without an accent.
func accentStyle(color string, kind theme.ElementKind, th theme.Theme, d *export.Diff) string {
	accent := th.Accent(color)
	if accent == "" {
		return ""
	}
	dc := theme.DeriveColors(accent, th.Background, kind)
	if d != nil {
		return fmt.Sprintf("fillColor=%s;", dc.Fill)
	}
	return fmt.Sprintf("fillColor=%s;strokeColor=%s;fontColor=%s;", dc.Fill, dc.Stroke, dc.Text)
}

// appendChangeRows appends a diff's change list, a plain text cell per row
// where export.Diff.Rows puts it, left-aligned and centered on its line,
// in the edge label font and its status color (the caption in none).
func appendChangeRows(cells []mxCell, rows []export.Row, th theme.Theme) []mxCell {
	lf := th.Edge.LabelFont
	for _, r := range rows {
		w, h := font.MeasureText(r.Text, lf.Size, lf.Family)
		style := fmt.Sprintf("text;align=left;verticalAlign=middle;spacing=0;fontSize=%g;", lf.Size)
		if r.Color != "" {
			style += "fontColor=" + r.Color + ";"
		}
		cells = append(cells, mxCell{
			ID:       r.ID,
			Value:    r.Text,
			Style:    style,
			Vertex:   "1",
			Parent:   layerCell,
			Geometry: vertexGeometry(r.X, r.Y-h/2, w, h),
		})
	}
	return cells
}
