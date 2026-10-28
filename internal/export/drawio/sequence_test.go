package drawio

import (
	"encoding/xml"
	"fmt"
	"testing"

	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/font"
	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/oxforge/diago/internal/theme"
	"github.com/oxforge/diago/internal/theme/themetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loginSpec has three actors, a solid, a dashed and an async message, a
// self-message (interaction 1) and an alt over two sections, the second
// guard on two lines.
const loginSpec = `{"type":"sequence","actors":[{"id":"client","label":"Client"},{"id":"api","label":"API"},{"id":"db","label":"DB"}],
	"interactions":[{"from":"client","to":"api","label":"login","style":"solid"},{"from":"api","to":"api","label":"check"},
	{"from":"api","to":"db","label":"query","style":"dashed"},{"from":"db","to":"api","label":"rows","style":"async"},
	{"from":"api","to":"client","label":"token","style":"dashed"}],
	"fragments":[{"type":"alt","over":["api","db"],"sections":[{"label":"found","start":2,"end":2},{"label":"a\nb","start":3,"end":3}]}]}`

// laidOut lays a sequence spec out on screen under th, as the pipeline
// does: the theme's actor, label and fragment fonts and its activation
// width.
func laidOut(t *testing.T, spec string, th theme.Theme) *model.PositionedSequence {
	t.Helper()
	d, err := schema.ParseSequence([]byte(spec))
	require.NoError(t, err)
	p := seqlayout.ScreenProfile(seqlayout.LayoutFonts{
		Family: th.Actor.Font.Family, HeaderSize: th.Actor.Font.Size,
		LabelSize: th.Edge.LabelFont.Size, FragLabelSize: th.Fragment.LabelFont.Size,
	})
	p.ActivationWidth = th.Activation.Width
	ps := seqlayout.LayoutWithProfile(*d, p)
	seqlayout.NormalizeSequenceWithProfile(ps, p)
	return ps
}

// box is a vertex's geometry as x, y, width and height.
func box(c mxCell) [4]float64 {
	return [4]float64{c.Geometry.X, c.Geometry.Y, c.Geometry.Width, c.Geometry.Height}
}

// end is the free end of an edge cell named as ("sourcePoint" or
// "targetPoint").
func end(t *testing.T, c mxCell, as string) model.Point {
	t.Helper()
	for _, p := range c.Geometry.Ends {
		if p.As == as {
			return model.Point{X: p.X, Y: p.Y}
		}
	}
	t.Fatalf("%s has no %s", c.ID, as)
	return model.Point{}
}

// at rounds a point as the exporter writes it.
func at(x, y float64) model.Point { return model.Point{X: round(x), Y: round(y)} }

func TestExportSequence_ActorsAndLifelines(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))
	require.Len(t, ps.Actors, 3)
	for _, a := range ps.Actors {
		t.Run(a.ID, func(t *testing.T) {
			header, ok := cells["a:"+a.ID]
			require.True(t, ok, "the header box")
			assert.Equal(t, "1", header.Vertex)
			assert.Equal(t, [4]float64{round(a.BoxX), round(a.BoxY), round(a.BoxW), round(a.BoxH)}, box(header))
			assert.Equal(t, a.Label, header.Value)
			for _, s := range []string{"rounded=1;", "absoluteArcSize=1;arcSize=8;", "html=1;", fmt.Sprintf("fontSize=%g;", th.Actor.Font.Size)} {
				assert.Contains(t, header.Style, s)
			}

			line, ok := cells["ll:"+a.ID]
			require.True(t, ok, "the lifeline")
			assert.Equal(t, "1", line.Edge)
			assert.Empty(t, line.Source+line.Target, "a free line")
			assert.Equal(t, at(a.LineX, a.LineTop), end(t, line, "sourcePoint"))
			assert.Equal(t, at(a.LineX, a.LineBottom), end(t, line, "targetPoint"))
			for _, s := range []string{dashed(model.LifelineDash), "startArrow=none;", "endArrow=none;"} {
				assert.Contains(t, line.Style, s)
			}
		})
	}
}

func TestExportSequence_MessageStyles(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))
	for _, tc := range []struct {
		i            int
		head, dashes string
	}{
		{0, "endArrow=block;endFill=1;", ""},
		{2, "endArrow=block;endFill=1;", dashed(model.DashedMessageDash)},
		{3, "endArrow=open;", ""},
	} {
		it := ps.Interactions[tc.i]
		t.Run(it.Label, func(t *testing.T) {
			m, ok := cells[fmt.Sprintf("m#%d", tc.i)]
			require.True(t, ok)
			assert.Equal(t, "1", m.Edge)
			assert.Empty(t, m.Source+m.Target, "a free arrow")
			assert.Equal(t, at(it.FromX, it.Y), end(t, m, "sourcePoint"))
			assert.Equal(t, at(it.ToX, it.Y), end(t, m, "targetPoint"))
			assert.Nil(t, m.Geometry.Points, "a straight arrow")
			assert.Contains(t, m.Style, tc.head)
			assert.Contains(t, m.Style, "startArrow=none;")
			if tc.dashes == "" {
				assert.NotContains(t, m.Style, "dashed=1;")
			} else {
				assert.Contains(t, m.Style, tc.dashes)
			}
			assert.Equal(t, it.Label, m.Value, "the label on the edge")
			assert.Contains(t, m.Style, "labelBackgroundColor=default;")
			assert.Contains(t, m.Style, fmt.Sprintf("fontSize=%g;", th.Edge.LabelFont.Size))
			assert.NotContains(t, m.Style, "html=1", "a plain-text label")
		})
	}
}

func TestExportSequence_SelfMessage(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	it := ps.Interactions[1]
	require.True(t, it.IsSelf)
	require.Len(t, it.SelfPoints, 4)
	cells := cellMap(t, ExportSequence(ps, th, nil))

	m, ok := cells["m#1"]
	require.True(t, ok)
	sp := it.SelfPoints
	assert.Equal(t, at(sp[0].X, sp[0].Y), end(t, m, "sourcePoint"))
	assert.Equal(t, at(sp[3].X, sp[3].Y), end(t, m, "targetPoint"))
	require.NotNil(t, m.Geometry.Points)
	assert.Equal(t, "points", m.Geometry.Points.As)
	require.Len(t, m.Geometry.Points.Points, 2)
	for k, p := range m.Geometry.Points.Points {
		assert.Equal(t, at(sp[k+1].X, sp[k+1].Y), model.Point{X: p.X, Y: p.Y})
	}
	assert.Empty(t, m.Value, "its label is a cell of its own")
	assert.Contains(t, m.Style, "endArrow=block;endFill=1;")

	label, ok := cells["ml#1"]
	require.True(t, ok, "the free label")
	assert.Equal(t, "1", label.Vertex)
	assert.Equal(t, "check", label.Value)
	lf := th.Edge.LabelFont
	w, h := font.MeasureText("check", lf.Size, lf.Family)
	mid := (sp[0].Y + sp[2].Y) / 2
	assert.Equal(t, [4]float64{round(sp[1].X + model.SelfMessageLabelGap), round(mid - h/2), round(w), round(h)}, box(label),
		"the SVG's gap right of the loop, centered on its middle")
	for _, s := range []string{"text;", "align=left;", "verticalAlign=middle;", "spacing=0;"} {
		assert.Contains(t, label.Style, s)
	}
	_, ok = cells["ml#0"]
	assert.False(t, ok, "a straight message's label is on its edge")
}

func TestExportSequence_ActivationsAndFragments(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))

	require.NotEmpty(t, ps.Activations)
	for i, act := range ps.Activations {
		c, ok := cells[fmt.Sprintf("act#%d", i)]
		require.True(t, ok, "activation %d", i)
		assert.Equal(t, "1", c.Vertex)
		assert.Equal(t, [4]float64{round(act.X), round(act.Y), round(act.Width), round(act.Height)}, box(c))
	}

	require.Len(t, ps.Fragments, 1)
	f := ps.Fragments[0]
	require.Len(t, f.Sections, 2)
	frame, ok := cells["f#0"]
	require.True(t, ok, "the frame")
	assert.Equal(t, "alt", frame.Value, "the operator in its tab")
	assert.Equal(t, [4]float64{round(f.X), round(f.Y), round(f.Width), round(f.Height)}, box(frame))
	for _, s := range []string{"shape=umlFrame;", fmt.Sprintf("width=%g;", round(f.TabWidth)), fmt.Sprintf("height=%g;", round(f.TabHeight))} {
		assert.Contains(t, frame.Style, s)
	}

	_, ok = cells["f#0s#0"]
	assert.False(t, ok, "the first section has no divider: its line is the frame's top")
	div, ok := cells["f#0s#1"]
	require.True(t, ok, "the second section's divider")
	assert.Equal(t, "1", div.Edge)
	assert.Equal(t, at(f.X, f.Sections[1].Y), end(t, div, "sourcePoint"))
	assert.Equal(t, at(f.X+f.Width, f.Sections[1].Y), end(t, div, "targetPoint"))
	for _, s := range []string{dashed(model.SectionDividerDash), "endArrow=none;"} {
		assert.Contains(t, div.Style, s)
	}

	sec := f.Sections[0]
	guard, ok := cells["f#0s#0/guard"]
	require.True(t, ok, "the first guard")
	assert.Equal(t, "[found]", guard.Value)
	ff := th.Fragment.LabelFont
	_, h := font.MeasureText("[found]", ff.Size, ff.Family)
	assert.Equal(t, [4]float64{round(sec.LabelX), round(sec.LabelY - h/2), round(sec.LabelWidth), round(h)}, box(guard),
		"from LabelX, centered on LabelY")
	for _, s := range []string{"text;", "align=left;", "verticalAlign=middle;", fmt.Sprintf("fontSize=%g;", ff.Size)} {
		assert.Contains(t, guard.Style, s)
	}
}

func TestExportSequence_MultiLineGuard(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))
	guard, ok := cells["f#0s#1/guard"]
	require.True(t, ok)
	assert.Equal(t, "[a\nb]", guard.Value, "the guard keeps its lines")
	ff := th.Fragment.LabelFont
	sec := ps.Fragments[0].Sections[1]
	assert.InDelta(t, 2*font.LineHeight(ff.Size), guard.Geometry.Height, 0.1, "two lines tall")
	assert.InDelta(t, sec.LabelY, guard.Geometry.Y+guard.Geometry.Height/2, 0.1, "centered on LabelY")
}

// draw.io multiplies a dashPattern by the stroke width unless fixDash=1,
// where the SVG's stroke-dasharray is in px whatever the width.
func TestDashed_SpacesTheSVGPattern(t *testing.T) {
	assert.Equal(t, "dashed=1;dashPattern=6 4;fixDash=1;", dashed("6,4"))
}

func TestExportSequence_ActorsOnly(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`, th)
	data := ExportSequence(ps, th, nil)
	require.NotEmpty(t, data)
	cells := cellMap(t, data)
	for _, id := range []string{"a:a", "ll:a", "a:b", "ll:b"} {
		assert.Contains(t, cells, id)
	}
	assert.Len(t, cells, 6, "root, layer and the two actors' boxes and lifelines alone")
}

func TestExportSequence_Deterministic(t *testing.T) {
	th := themetest.Default()
	first := ExportSequence(laidOut(t, loginSpec, th), th, nil)
	second := ExportSequence(laidOut(t, loginSpec, th), th, nil)
	assert.Equal(t, string(first), string(second))
	assert.Equal(t, byte('\n'), first[len(first)-1], "it ends in a newline")
}

func TestExportSequence_EveryCellIDIsUnique(t *testing.T) {
	th := themetest.Default()
	for name, spec := range map[string]string{"login": loginSpec, "notes": notesSpec} {
		t.Run(name, func(t *testing.T) {
			ps := laidOut(t, spec, th)
			ps.Title = "Login"
			var file mxFile
			require.NoError(t, xml.Unmarshal(ExportSequence(ps, th, nil), &file))
			ids := map[string]bool{}
			for _, c := range file.Diagram.GraphModel.Root.Cells {
				assert.False(t, ids[c.ID], "duplicate id %q", c.ID)
				ids[c.ID] = true
			}
			for _, c := range file.Diagram.GraphModel.Root.Cells {
				if c.Parent != "" {
					assert.True(t, ids[c.Parent], "%q's parent %q", c.ID, c.Parent)
				}
			}
		})
	}
}

func TestExportSequence_Title(t *testing.T) {
	th := themetest.Default()
	th.Actor.Font.Size = 20 // unlike the node font: the title is sized from the actor font
	ps := laidOut(t, loginSpec, th)
	ps.Title = "Login"
	c, ok := cellMap(t, ExportSequence(ps, th, nil))["title"]
	require.True(t, ok)
	size, height, width := font.TitleBand("Login", th.Actor.Font.Size, th.Actor.Font.Family)
	assert.Equal(t, "Login", c.Value)
	assert.Contains(t, c.Style, fmt.Sprintf("fontSize=%g;", size))
	assert.Equal(t, [4]float64{round((ps.Width - width) / 2), round(-height), round(width), round(height)}, box(c))

	ps.Title = ""
	_, ok = cellMap(t, ExportSequence(ps, th, nil))["title"]
	assert.False(t, ok, "an untitled sequence has none")
}

func TestExportSequence_Colors(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, `{"type":"sequence","actors":[{"id":"a","label":"A","color":"blue"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"m","color":"red"}]}`, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))
	actor := theme.DeriveColors(th.Accent("blue"), th.Background, theme.ElementNode)
	assert.Contains(t, cells["a:a"].Style, fmt.Sprintf("fillColor=%s;strokeColor=%s;fontColor=%s;", actor.Fill, actor.Stroke, actor.Text))
	assert.Contains(t, cells["ll:a"].Style, fmt.Sprintf("strokeColor=%s;", actor.Stroke))
	assert.NotContains(t, cells["a:b"].Style, "fillColor=", "an actor without a color keeps the page's")
	msg := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementEdge)
	assert.Contains(t, cells["m#0"].Style, fmt.Sprintf("strokeColor=%s;fontColor=%s;", msg.Stroke, msg.Text))
}

// actorKindSpec is an actor-kind User beside a participant Server.
const actorKindSpec = `{"type":"sequence","actors":[{"id":"u","label":"User","kind":"actor"},{"id":"s","label":"Server"}],
	"interactions":[{"from":"u","to":"s","label":"request"}]}`

// SQ4.1: an actor-kind header exports as draw.io's own umlActor shape
// where the SVG draws the figure, centered on the lifeline, with its label
// below it, model.FigureGap down, in the actor font; the participant
// beside it keeps its rounded box. A diff paints the figure in its
// actor's status, as it paints a box.
func TestExportSequence_AStickFigureHeader(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, actorKindSpec, th)
	cells := cellMap(t, ExportSequence(ps, th, nil))
	u := ps.Actors[0]
	fig, ok := cells[actorCell("u")]
	require.True(t, ok, "the figure")
	feet := u.LineTop - font.LineHeight(th.Actor.Font.Size) - model.FigureGap
	assert.Equal(t, [4]float64{round(u.LineX - model.FigureWidth/2), round(feet - model.FigureHeight), round(model.FigureWidth), round(model.FigureHeight)}, box(fig))
	assert.Equal(t, "User", fig.Value)
	for _, s := range []string{"shape=umlActor;", "verticalLabelPosition=bottom;", "verticalAlign=top;", "spacing=0;",
		fmt.Sprintf("spacingTop=%g;", model.FigureGap), "html=1;", fmt.Sprintf("fontSize=%g;", th.Actor.Font.Size)} {
		assert.Contains(t, fig.Style, s)
	}
	assert.NotContains(t, fig.Style, "rounded=1;", "no box")
	assert.NotContains(t, fig.Style, "whiteSpace=wrap;", "the label does not wrap to the figure's width")
	assert.Contains(t, cells[actorCell("s")].Style, "rounded=1;", "a participant keeps its box")
	assert.NotContains(t, cells[actorCell("s")].Style, "umlActor")

	d := &export.Diff{Actors: map[string]diff.Status{"u": diff.Removed}}
	assertPaint(t, cellMap(t, ExportSequence(ps, th, d))[actorCell("u")].Style, diff.Removed, th)
}

// notesSpec has a note over one actor, one over two (on two lines), one
// left of the first actor and one right of the last, between two
// messages.
const notesSpec = `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
	"interactions":[{"from":"a","to":"b","label":"hello"},{"note":"checks","actors":["b"]},{"note":"spans\nall","actors":["c","a"]},
	{"note":"left","actors":["a"],"place":"left"},{"note":"right","actors":["c"],"place":"right"},{"from":"b","to":"a","label":"bye"}]}`

// SQ3: a note exports as draw.io's note shape at its laid-out box, its
// fold as deep as the SVG's (model.NoteFold), filled, stroked and
// lettered in the theme's note colors, its text's lines kept, in the
// message label size; it takes its step's index (note#<i>), draws no
// message and lies over the lifelines it covers. A diff paints it in its
// step's status; a same note keeps the note's colors, faded. The control:
// the messages beside the notes keep their arrows.
func TestExportSequence_Notes(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, notesSpec, th)
	data := ExportSequence(ps, th, nil)
	cells := cellMap(t, data)
	order := cellOrder(t, data)
	for i, it := range ps.Interactions {
		if !it.IsNote() {
			assert.Contains(t, cells, messageCell(i), "the control: message %d keeps its arrow", i)
			continue
		}
		t.Run(it.Note, func(t *testing.T) {
			n, ok := cells[noteCell(i)]
			require.True(t, ok, "the note's cell")
			assert.NotContains(t, cells, messageCell(i), "a note draws no message")
			assert.Equal(t, "1", n.Vertex)
			assert.Equal(t, [4]float64{round(it.NoteX), round(it.NoteY), round(it.NoteW), round(it.NoteH)}, box(n))
			assert.Equal(t, htmlValue(it.Note), n.Value)
			for _, s := range []string{"shape=note;", fmt.Sprintf("size=%g;", model.NoteFold), "whiteSpace=wrap;html=1;",
				"fillColor=" + th.Note.Fill + ";", "strokeColor=" + th.Note.Stroke + ";", "fontColor=" + th.Note.Text + ";",
				fmt.Sprintf("fontSize=%g;", th.Edge.LabelFont.Size)} {
				assert.Contains(t, n.Style, s)
			}
			for _, a := range ps.Actors {
				assert.Greater(t, order[noteCell(i)], order[lifelineCell(a.ID)], "over %s's lifeline", a.ID)
			}
		})
	}
	assert.Equal(t, "spans<br>all", cells[noteCell(2)].Value, "a note's lines kept")

	d := &export.Diff{Interactions: []diff.Status{diff.Same, diff.Added, diff.Changed, diff.Removed, diff.Same, diff.Same}}
	painted := cellMap(t, ExportSequence(ps, th, d))
	for i, s := range []diff.Status{1: diff.Added, 2: diff.Changed, 3: diff.Removed} {
		if s != "" {
			assertPaint(t, painted[noteCell(i)].Style, s, th)
		}
	}
	same := painted[noteCell(4)].Style
	stroke, _ := styleOf(same, "strokeColor")
	opacity, _ := styleOf(same, "opacity")
	assert.Equal(t, th.Note.Stroke, stroke, "a same note keeps its stroke")
	assert.Equal(t, "50", opacity, "and fades")
}

// cellOrder is each cell's position in an exported file, back to front.
func cellOrder(t *testing.T, data []byte) map[string]int {
	t.Helper()
	var file mxFile
	require.NoError(t, xml.Unmarshal(data, &file))
	m := map[string]int{}
	for i, c := range file.Diagram.GraphModel.Root.Cells {
		m[c.ID] = i
	}
	return m
}

// nestedSpec activates b twice and deactivates it twice (SQ5.3): an
// outer bar at depth 0 and an inner one at depth 1.
const nestedSpec = `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"}],
	"interactions":[{"from":"a","to":"b","label":"call","activate":true},{"from":"a","to":"b","label":"again","activate":true},
	{"from":"b","to":"a","label":"back","deactivate":true},{"from":"b","to":"a","label":"done","deactivate":true}]}`

// SQ5.3: a nested bar exports where the layout put it, half a bar right
// of the outer one, and after it, so it is drawn over it.
func TestExportSequence_NestedActivations(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, nestedSpec, th)
	require.Len(t, ps.Activations, 2)
	outer, inner := ps.Activations[0], ps.Activations[1]
	require.Equal(t, []int{0, 1}, []int{outer.Depth, inner.Depth})

	data := ExportSequence(ps, th, nil)
	cells, order := cellMap(t, data), cellOrder(t, data)
	for i, act := range ps.Activations {
		c, ok := cells[fmt.Sprintf("act#%d", i)]
		require.True(t, ok, "activation %d", i)
		assert.Equal(t, [4]float64{round(act.X), round(act.Y), round(act.Width), round(act.Height)}, box(c))
	}
	assert.Equal(t, round(outer.X+th.Activation.Width/2), box(cells["act#1"])[0], "half a bar right of the outer one")
	assert.Less(t, order["act#0"], order["act#1"], "the inner bar is drawn over the outer one")
}
