package size

import (
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/model"
)

// classLines composes a record box's lines (S1): the header («stereotype»,
// then the name with its type parameters), then the attribute and method
// lines (diff mark, visibility, text, and in cells the " *" or " $"
// suffix of an abstract or static member). In cells each part drops the
// zero-width runes that open it (cells.TrimMarks), which would otherwise
// mark the «, <, comma or visibility composed before it.
func classLines(n model.Node, inCells bool) (header, attrs, methods []model.PositionedLine) {
	part := func(s string) string {
		if inCells {
			return cells.TrimMarks(s)
		}
		return s
	}
	m := n.Members
	if stereotype := part(m.Stereotype); stereotype != "" {
		header = append(header, model.PositionedLine{Text: "«" + stereotype + "»", Stereotype: true})
	}
	name := part(n.Label)
	if len(m.TypeParams) > 0 {
		params := make([]string, len(m.TypeParams))
		for i, p := range m.TypeParams {
			params[i] = part(p)
		}
		name += "<" + strings.Join(params, ",") + ">"
	}
	header = append(header, model.PositionedLine{Text: name, Italic: m.Stereotype == "abstract"})
	compose := func(mem model.Member) model.PositionedLine {
		mem.Text = part(mem.Text)
		text := mem.Line()
		if inCells {
			switch {
			case mem.Abstract:
				text += " *"
			case mem.Static:
				text += " $"
			}
		}
		return model.PositionedLine{Text: mem.Mark + text, Italic: mem.Abstract, Underline: mem.Static}
	}
	for _, a := range m.Attributes {
		attrs = append(attrs, compose(a))
	}
	for _, me := range m.Methods {
		methods = append(methods, compose(me))
	}
	return header, attrs, methods
}

// record sizes a class node's record box (S1). It never wraps, and the
// node minimums and shape rules do not apply.
func record(n model.Node, o Options) Size {
	header, attrs, methods := classLines(n, o.Cells)
	members := &model.PositionedMembers{Header: header, Attributes: attrs, Methods: methods}
	all := slices.Concat(header, attrs, methods)
	if o.Cells {
		widest := 0.0
		for _, l := range all {
			widest = max(widest, cellWidth(l.Text))
		}
		rows := 2 + len(header)
		for _, compartment := range [][]model.PositionedLine{attrs, methods} {
			if len(compartment) > 0 {
				rows += 1 + len(compartment)
			}
		}
		members.HeaderLineHeight, members.MemberLineHeight = 1, 1
		return Size{W: even(max(o.MinW, widest+2*o.PadX)), H: float64(rows), Members: members}
	}
	_, headerH := o.Measure("X", o.NodeFont.Size, o.NodeFont.Family)
	_, memberH := o.Measure("X", o.MemberFont.Size, o.MemberFont.Family)
	widest := 0.0
	for i, l := range all {
		f := o.MemberFont
		if i < len(header) {
			f = o.NodeFont
		}
		w, _ := o.Measure(l.Text, f.Size, f.Family)
		widest = max(widest, w)
	}
	compartment := func(lines int, lineH float64) float64 {
		if lines == 0 {
			return 0
		}
		return float64(lines)*lineH + 2*o.ClassPadY
	}
	members.HeaderLineHeight, members.MemberLineHeight = headerH, memberH
	return Size{
		W:       max(o.ClassMinW, widest) + 2*o.ClassPadX,
		H:       compartment(len(header), headerH) + compartment(len(attrs), memberH) + compartment(len(methods), memberH),
		Members: members,
	}
}
