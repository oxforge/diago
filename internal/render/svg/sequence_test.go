package svg

import (
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func basicSequence() *model.PositionedSequence {
	return &model.PositionedSequence{
		Width:  600,
		Height: 400,
		Actors: []model.PositionedActor{
			{
				ID: "client", Label: "Client",
				BoxX: 40, BoxY: 20, BoxW: 100, BoxH: 40,
				LineX: 90, LineTop: 60, LineBottom: 380,
			},
			{
				ID: "server", Label: "Server",
				BoxX: 260, BoxY: 20, BoxW: 100, BoxH: 40,
				LineX: 310, LineTop: 60, LineBottom: 380,
			},
		},
		Interactions: []model.PositionedInteraction{
			{
				From: "client", To: "server",
				Label: "request",
				Style: model.InteractionSolid,
				Y:     120,
				FromX: 90, ToX: 310,
			},
			{
				From: "server", To: "client",
				Label: "response",
				Style: model.InteractionDashed,
				Y:     180,
				FromX: 310, ToX: 90,
			},
		},
	}
}

func TestRenderSequenceBasicSVGValid(t *testing.T) {
	th := themetest.Default()
	out := RenderSequence(basicSequence(), th)

	// Output must start with XML declaration.
	assert.True(t, strings.HasPrefix(out, "<?xml"), "output should be XML")

	// Must be parseable XML.
	err := xml.Unmarshal([]byte(out), new(interface{}))
	require.NoError(t, err, "output should be valid XML/SVG")

	// Must contain SVG namespace.
	assert.Contains(t, out, `xmlns="http://www.w3.org/2000/svg"`)

	// Must contain actor labels.
	assert.Contains(t, out, "Client")
	assert.Contains(t, out, "Server")

	// Must contain interaction labels.
	assert.Contains(t, out, "request")
	assert.Contains(t, out, "response")

	// Must include font face.
	assert.Contains(t, out, "@font-face")
}

func TestRenderSequenceHasLifelines(t *testing.T) {
	th := themetest.Default()
	out := RenderSequence(basicSequence(), th)

	// Lifelines are rendered as dashed lines.
	assert.Contains(t, out, "stroke-dasharray", "lifelines should be dashed")
	// Should have line elements.
	assert.Contains(t, out, "<line")
}

func TestRenderSequenceHasArrows(t *testing.T) {
	th := themetest.Default()
	out := RenderSequence(basicSequence(), th)

	// Interactions are polylines with marker-end.
	assert.Contains(t, out, "<polyline")
	assert.Contains(t, out, "marker-end")
}

func TestRenderSequenceDeterministic(t *testing.T) {
	th := themetest.Default()
	seq := basicSequence()
	out1 := RenderSequence(seq, th)
	out2 := RenderSequence(seq, th)
	assert.Equal(t, out1, out2, "same input should produce identical SVG bytes")
}

func TestRenderSequenceWithSelfMessage(t *testing.T) {
	th := themetest.Default()
	seq := &model.PositionedSequence{
		Width:  400,
		Height: 300,
		Actors: []model.PositionedActor{
			{
				ID: "server", Label: "Server",
				BoxX: 40, BoxY: 20, BoxW: 100, BoxH: 40,
				LineX: 90, LineTop: 60, LineBottom: 280,
			},
		},
		Interactions: []model.PositionedInteraction{
			{
				From: "server", To: "server",
				Label:  "process()",
				Style:  model.InteractionSolid,
				Y:      120,
				IsSelf: true,
				FromX:  90,
				ToX:    90,
				SelfPoints: []model.Point{
					{X: 90, Y: 120},
					{X: 130, Y: 120},
					{X: 130, Y: 150},
					{X: 90, Y: 150},
				},
			},
		},
	}
	out := RenderSequence(seq, th)
	assert.True(t, strings.HasPrefix(out, "<?xml"))
	assert.Contains(t, out, "process()")
	// Self-message should be a polyline with 4 points.
	assert.Contains(t, out, "<polyline")
}

func TestRenderSequenceWithFragment(t *testing.T) {
	th := themetest.Default()
	seq := basicSequence()
	seq.Fragments = []model.PositionedFragment{
		{
			Type: model.FragmentOpt,
			X:    30, Y: 100,
			Width:  380,
			Height: 110,
			Sections: []model.PositionedFragmentSection{
				{Label: "if ready", Y: 100},
			},
		},
	}
	out := RenderSequence(seq, th)
	assert.Contains(t, out, "[if ready]", "fragment section label should appear")
}

func TestRenderSequenceWithActivationBoxes(t *testing.T) {
	th := themetest.Default()
	seq := basicSequence()
	seq.Activations = []model.PositionedActivation{
		{ActorID: "server", X: 305, Y: 120, Width: 10, Height: 60},
	}
	out := RenderSequence(seq, th)
	// Activation boxes are rect elements; make sure we have at least the expected rects.
	assert.Contains(t, out, "<rect")
}

func TestOpenArrowMarkerRender(t *testing.T) {
	marker := plainOpenArrowMarker("test-open", 8, "#ff0000")

	var sb strings.Builder
	marker.Render(&sb)
	got := sb.String()

	assert.Contains(t, got, `id="test-open"`)
	// Open arrowhead uses a path with stroke but no fill.
	assert.Contains(t, got, `fill="none"`)
	assert.Contains(t, got, `stroke="#ff0000"`)
}

func TestRenderSequenceAsyncInteraction(t *testing.T) {
	th := themetest.Default()
	seq := &model.PositionedSequence{
		Width:  400,
		Height: 300,
		Actors: []model.PositionedActor{
			{
				ID: "a", Label: "A",
				BoxX: 40, BoxY: 20, BoxW: 80, BoxH: 40,
				LineX: 80, LineTop: 60, LineBottom: 280,
			},
			{
				ID: "b", Label: "B",
				BoxX: 240, BoxY: 20, BoxW: 80, BoxH: 40,
				LineX: 280, LineTop: 60, LineBottom: 280,
			},
		},
		Interactions: []model.PositionedInteraction{
			{
				From: "a", To: "b",
				Label: "fire",
				Style: model.InteractionAsync,
				Y:     120,
				FromX: 80, ToX: 280,
			},
		},
	}
	out := RenderSequence(seq, th)
	// Async should reference the open arrow marker.
	assert.Contains(t, out, openArrowMarkerID)
}

func TestRenderSequence_ActorWithColor(t *testing.T) {
	seq := &model.PositionedSequence{
		Actors: []model.PositionedActor{
			{ID: "a", Label: "A", BoxX: 10, BoxY: 10, BoxW: 80, BoxH: 40, LineX: 50, LineTop: 50, LineBottom: 100, Color: "green"},
		},
		Width: 200, Height: 150,
	}
	th := themetest.Default()
	svg := RenderSequence(seq, th)
	// Colored actor should not use the default theme fill.
	assert.NotContains(t, svg, fmt.Sprintf(`fill="%s"`, th.Actor.Fill), "colored actor should not use default theme fill")
}

func TestRenderSequence_InteractionWithColor(t *testing.T) {
	seq := &model.PositionedSequence{
		Width:  400,
		Height: 300,
		Actors: []model.PositionedActor{
			{ID: "a", Label: "A", BoxX: 40, BoxY: 20, BoxW: 80, BoxH: 40, LineX: 80, LineTop: 60, LineBottom: 280},
			{ID: "b", Label: "B", BoxX: 240, BoxY: 20, BoxW: 80, BoxH: 40, LineX: 280, LineTop: 60, LineBottom: 280},
		},
		Interactions: []model.PositionedInteraction{
			{
				From: "a", To: "b", Label: "call", Style: model.InteractionSolid,
				Y: 120, FromX: 80, ToX: 280, Color: "#e74c3c",
			},
		},
	}
	th := themetest.Default()
	svg := RenderSequence(seq, th)
	// Should contain a custom arrow marker for the color.
	assert.Contains(t, svg, "diago-arrow-e74c3c", "colored interaction should have a custom arrow marker")
}

// svgNode is a generic XML element, enough to walk a rendered SVG.
type svgNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Content  string     `xml:",chardata"`
	Children []svgNode  `xml:",any"`
}

func (n svgNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// findByID returns the element whose id attribute is id.
func (n svgNode) findByID(id string) (svgNode, bool) {
	if n.attr("id") == id {
		return n, true
	}
	for _, c := range n.Children {
		if got, ok := c.findByID(id); ok {
			return got, true
		}
	}
	return svgNode{}, false
}

func parseSVG(t *testing.T, out string) svgNode {
	t.Helper()
	var root svgNode
	require.NoError(t, xml.Unmarshal([]byte(out), &root))
	return root
}

// The fragment group itself, never a section group, holds a solid
// pentagon tab at the frame's top-left with the operator inside it, and
// the guards sit where the layout put them.
func TestRenderSequence_FragmentTabHoldsItsOperator(t *testing.T) {
	th := themetest.Default()
	for _, typ := range []model.FragmentType{model.FragmentAlt, model.FragmentOpt, model.FragmentLoop, model.FragmentPar, model.FragmentBreak} {
		for _, diff := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/diff=%v", typ, diff), func(t *testing.T) {
				seq := basicSequence()
				seq.Fragments = []model.PositionedFragment{{
					Type: typ, X: 30, Y: 90, Width: 380, Height: 120, TabWidth: 40, TabHeight: 24, TabCut: 6,
					Sections: []model.PositionedFragmentSection{
						{Label: "ready", Y: 90, LabelX: 78, LabelY: 102, LabelWidth: 44},
						{Label: "late", Y: 150, LabelX: 38, LabelY: 162, LabelWidth: 36},
					},
				}}
				var out string
				if diff {
					out = RenderSequenceWithOptions(seq, th, seqStatusOpts(th, map[string]string{"fragment:0": "changed", "section:0/1": "added"}))
				} else {
					out = RenderSequence(seq, th)
				}
				frag, ok := parseSVG(t, out).findByID("fragment-0")
				require.True(t, ok, "a fragment-0 group")

				var tab, op *svgNode
				for i, c := range frag.Children {
					switch {
					case c.XMLName.Local == "path" && tab == nil:
						tab = &frag.Children[i]
					case c.XMLName.Local == "text" && c.Content == typ.String():
						op = &frag.Children[i]
					}
				}
				require.NotNil(t, tab, "a tab path directly in the fragment group")
				assert.True(t, strings.HasPrefix(tab.attr("d"), "M 30 90 L 70 90 L 70 "), "the tab starts at the frame's top-left and spans its width: %q", tab.attr("d"))
				assert.Contains(t, tab.attr("d"), " L 30 114 Z", "the tab closes along the frame's left side at its height")
				assert.Empty(t, tab.attr("stroke-dasharray"), "the tab is drawn solid")
				assert.Equal(t, th.Fragment.Stroke, tab.attr("stroke"))
				require.NotNil(t, op, "the operator %q as text directly in the fragment group", typ)
				assert.Equal(t, "102", op.attr("y"), "the operator sits on the tab's middle row")
				assert.Equal(t, fmt.Sprint(th.Fragment.LabelFont.Weight), op.attr("font-weight"))

				for k, want := range [][2]string{{"78", "102"}, {"38", "162"}} {
					guard := "[" + seq.Fragments[0].Sections[k].Label + "]"
					assert.Contains(t, out, fmt.Sprintf(`<text x="%s" y="%s"`, want[0], want[1]), "guard %s at the layout's position", guard)
				}
			})
		}
	}
}

// SQ2: an actor's label and a message's label broken at "\n" draw a tspan
// per line, one line height apart, the block centered where a one-line
// label sits: an actor's on its box's center, a message's on its arrow's
// middle over a backing as tall as the block, a self-message's on its
// loop's middle, right of the loop.
func TestRenderSequence_AMultiLineLabelDrawsATspanPerLine(t *testing.T) {
	th := themetest.Default()
	seq := basicSequence()
	seq.Actors[0].Label = "API\nGateway"
	seq.Interactions[0].Label = "save\nretry"
	seq.Interactions = append(seq.Interactions, model.PositionedInteraction{
		From: "server", To: "server", Label: "check\ncart", Style: model.InteractionSolid, Y: 240, IsSelf: true, FromX: 310, ToX: 310,
		SelfPoints: []model.Point{{X: 310, Y: 240}, {X: 350, Y: 240}, {X: 350, Y: 270}, {X: 310, Y: 270}},
	})
	out := RenderSequence(seq, th)
	q := func(v float64) string { return regexp.QuoteMeta(ff(v)) }
	actorLH, labelLH := font.LineHeight(th.Actor.Font.Size), font.LineHeight(th.Edge.LabelFont.Size)
	for _, tc := range []struct {
		first, second string
		x, y, lh      float64
	}{
		{"API", "Gateway", 90, 40, actorLH},
		{"save", "retry", 200, 120, labelLH},
		{"check", "cart", 356, 255, labelLH},
	} {
		want := fmt.Sprintf(`<text x="%s" y="%s"[^>]*><tspan x="%s" y="%s">%s</tspan><tspan x="%s" y="%s">%s</tspan></text>`,
			q(tc.x), q(tc.y-tc.lh/2), q(tc.x), q(tc.y-tc.lh/2), tc.first, q(tc.x), q(tc.y+tc.lh/2), tc.second)
		assert.Regexp(t, want, out, "%q over %q", tc.first, tc.second)
	}
	lw, lh := font.MeasureText("save\nretry", th.Edge.LabelFont.Size, th.Edge.LabelFont.Family)
	assert.Contains(t, out, fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s"`, ff(200-lw/2-4), ff(120-lh/2-2), ff(lw+8), ff(lh+4)),
		"the backing spans the block")
	assert.Regexp(t, `<text x="200" y="180"[^>]*>response</text>`, out, "a one-line message, the control")
}

// SQ2.3: a guard broken at "\n" draws "[", its lines and "]", a tspan per
// line from its left, one line height apart, the block centered on the
// layout's LabelY, so its first line sits half the further lines' height
// above it.
func TestRenderSequence_AMultiLineGuardDrawsATspanPerLine(t *testing.T) {
	th := themetest.Default()
	seq := basicSequence()
	seq.Fragments = []model.PositionedFragment{{
		Type: model.FragmentAlt, X: 30, Y: 90, Width: 380, Height: 120, TabWidth: 40, TabHeight: 24, TabCut: 6,
		Sections: []model.PositionedFragmentSection{
			{Label: "valid\ntoken", Y: 90, LabelX: 78, LabelY: 110, LabelWidth: 44},
			{Label: "late", Y: 150, LabelX: 38, LabelY: 162, LabelWidth: 36},
		},
	}}
	out := RenderSequence(seq, th)
	q := func(v float64) string { return regexp.QuoteMeta(ff(v)) }
	lh := font.LineHeight(th.Fragment.LabelFont.Size)
	want := fmt.Sprintf(`<text x="78" y="%s"[^>]* text-anchor="start"[^>]*><tspan x="78" y="%s">\[valid</tspan><tspan x="78" y="%s">token\]</tspan></text>`,
		q(110-lh/2), q(110-lh/2), q(110+lh/2))
	assert.Regexp(t, want, out, "[valid over token], from the guard's left")
	assert.Regexp(t, `<text x="38" y="162"[^>]* text-anchor="start"[^>]*>\[late\]</text>`, out, "a one-line guard, the control")
}

// SQ4.1: an actor-kind header draws no box but a stick figure, a head and
// four lines (the body, the arms across it and the two legs), centered on
// the lifeline, its feet model.FigureGap above its label block, which is
// centered on the lifeline and ends where the lifeline starts: at the
// bottom of a header taller than its own. The sketch style draws the same
// figure. The participant beside it, the control, keeps its box.
func TestRenderSVG_AStickFigureHeader(t *testing.T) {
	for _, style := range []string{"clean", "sketch"} {
		t.Run(style, func(t *testing.T) {
			th := themetest.Default()
			th.Style = style
			seq := basicSequence()
			for i := range seq.Actors {
				seq.Actors[i].BoxH, seq.Actors[i].LineTop = 90, 110
			}
			seq.Actors[0].Kind = model.ActorActor
			lh := font.LineHeight(th.Actor.Font.Size)
			feet := 110 - lh - model.FigureGap
			top := feet - model.FigureHeight
			const x = 90.0
			require.Greater(t, top, 20.0, "the figure sits low in a header taller than its own")

			root := parseSVG(t, RenderSequence(seq, th))
			fig, ok := root.findByID("actor-client")
			require.True(t, ok)
			kinds := map[string]int{}
			var lines []svgNode
			for _, c := range fig.Children {
				kinds[c.XMLName.Local]++
				if c.XMLName.Local == "line" {
					lines = append(lines, c)
				}
			}
			assert.Zero(t, kinds["rect"], "no box")
			assert.Equal(t, 4, kinds["line"], "the body, the arms and the two legs")
			num := func(n svgNode, attr string) float64 {
				var v float64
				_, err := fmt.Sscan(n.attr(attr), &v)
				require.NoError(t, err, "%s=%q", attr, n.attr(attr))
				return v
			}
			var neck float64
			require.Equal(t, 1, kinds["circle"], "the head")
			assert.Zero(t, kinds["path"])
			for _, c := range fig.Children {
				if c.XMLName.Local == "circle" {
					r := num(c, "r")
					assert.InDelta(t, x, num(c, "cx"), 1e-9, "the head on the lifeline")
					assert.InDelta(t, top+r, num(c, "cy"), 1e-9, "the head at the figure's top")
					assert.Equal(t, th.Actor.Fill, c.attr("fill"), "the head filled as a box is")
					neck = top + 2*r
				}
			}
			lo, hi := math.Inf(1), math.Inf(-1)
			var body, arms, legs int
			for _, l := range lines {
				x1, y1, x2, y2 := num(l, "x1"), num(l, "y1"), num(l, "x2"), num(l, "y2")
				for _, px := range []float64{x1, x2} {
					assert.LessOrEqual(t, math.Abs(px-x), model.FigureWidth/2+1e-9, "within the figure's width")
				}
				lo, hi = min(lo, y1, y2), max(hi, y1, y2)
				switch {
				case x1 == x && x2 == x:
					body++
					assert.InDelta(t, neck, min(y1, y2), 1e-9, "the body hangs from the head")
				case y1 == y2:
					arms++
					assert.InDelta(t, x, (x1+x2)/2, 1e-9, "the arms centered on the body")
				default:
					legs++
					assert.InDelta(t, feet, max(y1, y2), 1e-9, "a leg ends at the feet")
				}
			}
			assert.Equal(t, [3]int{1, 1, 2}, [3]int{body, arms, legs}, "a body, the arms and two legs")
			assert.InDelta(t, feet, hi, 1e-9, "the feet are the figure's bottom")
			assert.GreaterOrEqual(t, lo, neck-1e-9, "the lines start below the head")
			assert.Regexp(t, fmt.Sprintf(`<g id="actor-client"[^>]*>.*<text x="90" y="%s"[^>]*>Client</text>`, regexp.QuoteMeta(ff(110-lh/2))), RenderSequence(seq, th),
				"the label centered on the lifeline, just above where it starts")

			server, ok := root.findByID("actor-server")
			require.True(t, ok)
			var shapes []string
			for _, c := range server.Children {
				shapes = append(shapes, c.XMLName.Local)
			}
			if style == "clean" {
				assert.Equal(t, []string{"rect", "text"}, shapes, "a participant keeps its box")
			} else {
				assert.Equal(t, []string{"path", "text"}, shapes, "a participant keeps its sketched box")
			}
		})
	}
}

// noteSequence is basicSequence with a note of two lines between its two
// messages, over both actors.
func noteSequence() *model.PositionedSequence {
	seq := basicSequence()
	note := model.PositionedInteraction{
		Note: "checks\nthe cache", Actors: []string{"client", "server"},
		Y: 140, NoteX: 80, NoteY: 140, NoteW: 240, NoteH: 40,
	}
	seq.Interactions = append(seq.Interactions[:1], note, seq.Interactions[1])
	seq.Interactions[2].Y = 220
	return seq
}

// SQ3.6: a note is a box with its top-right corner folded, in the theme's
// note fill and stroke, its text block centered in it in the note's text
// color, each line its own tspan; it draws over the lifelines, after them,
// and takes no arrowhead marker. The sketch style draws the same parts.
// The messages beside it, the control, keep their arrows.
func TestRenderSVG_ANote(t *testing.T) {
	for _, style := range []string{"clean", "sketch"} {
		t.Run(style, func(t *testing.T) {
			th := themetest.Default()
			th.Style = style
			th.Note = theme.NoteStyle{Fill: "#fff9db", Stroke: "#e8950a", Text: "#5c3c00"}
			out := RenderSequence(noteSequence(), th)
			root := parseSVG(t, out)
			n, ok := root.findByID("interaction-1")
			require.True(t, ok)
			var kinds []string
			for _, c := range n.Children {
				kinds = append(kinds, c.XMLName.Local)
			}
			require.Equal(t, []string{"path", "path", "text"}, kinds, "the box, its fold, the text")
			body, fold, text := n.Children[0], n.Children[1], n.Children[2]
			assert.Equal(t, "#fff9db", body.attr("fill"))
			assert.Equal(t, "#e8950a", body.attr("stroke"))
			assert.Equal(t, "#e8950a", fold.attr("stroke"))
			assert.Empty(t, body.attr("marker-end"), "a note has no arrowhead")
			if style == "clean" {
				f := model.NoteFold
				assert.Equal(t, fmt.Sprintf("M 80 140 L %s 140 L 320 %s L 320 180 L 80 180 Z", ff(320-f), ff(140+f)), body.attr("d"),
					"the box with its top-right corner cut")
				assert.Equal(t, fmt.Sprintf("M %s 140 L %s %s L 320 %s", ff(320-f), ff(320-f), ff(140+f), ff(140+f)), fold.attr("d"),
					"the fold")
			}
			assert.Equal(t, "200", text.attr("x"), "centered across the box")
			assert.Equal(t, ff(160-font.LineHeight(th.Edge.LabelFont.Size)/2), text.attr("y"), "the block centered down the box")
			assert.Equal(t, "middle", text.attr("text-anchor"))
			assert.Equal(t, "#5c3c00", text.attr("fill"))
			var lines []string
			for _, c := range text.Children {
				lines = append(lines, c.Content)
			}
			assert.Equal(t, []string{"checks", "the cache"}, lines)
			assert.Less(t, strings.Index(out, `stroke-dasharray="`+model.LifelineDash+`"`), strings.Index(out, `id="interaction-1"`),
				"the note drawn after the lifelines, over them")

			for _, id := range []string{"interaction-0", "interaction-2"} {
				m, ok := root.findByID(id)
				require.True(t, ok)
				assert.Contains(t, m.Children[0].attr("marker-end"), "url(#", "%s keeps its arrowhead", id)
			}
			assert.Equal(t, strings.Count(RenderSequence(basicSequence(), th), "<marker"), strings.Count(out, "<marker"),
				"the note adds no marker")
		})
	}
}
