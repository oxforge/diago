package excalidraw

import (
	"fmt"
	"math"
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

// sequenceElements exports ps under th and maps its elements by id.
func sequenceElements(t *testing.T, ps *model.PositionedSequence, th theme.Theme) map[string]testElement {
	t.Helper()
	data, err := ExportSequence(ps, th, nil)
	require.NoError(t, err)
	m := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		m[el.ID] = el
	}
	return m
}

// rect is an element's x, y, width and height.
func rect(el testElement) [4]float64 { return [4]float64{el.X, el.Y, el.Width, el.Height} }

// at rounds a box as the exporter writes it.
func at(x, y, w, h float64) [4]float64 { return [4]float64{round(x), round(y), round(w), round(h)} }

// absPoints is a linear element's points on the page.
func absPoints(el testElement) []model.Point {
	out := make([]model.Point, len(el.Points))
	for i, p := range el.Points {
		out[i] = model.Point{X: round(el.X + p[0]), Y: round(el.Y + p[1])}
	}
	return out
}

func pt(x, y float64) model.Point { return model.Point{X: round(x), Y: round(y)} }

func TestExportSequence_ActorsAndLifelines(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	els := sequenceElements(t, ps, th)
	require.Len(t, ps.Actors, 3)
	for _, a := range ps.Actors {
		t.Run(a.ID, func(t *testing.T) {
			header, ok := els["a:"+a.ID]
			require.True(t, ok, "the header box")
			assert.Equal(t, "rectangle", header.Type)
			assert.Equal(t, at(a.BoxX, a.BoxY, a.BoxW, a.BoxH), rect(header))
			require.NotNil(t, header.Roundness)
			assert.Equal(t, roundness{Type: 3, Value: 4}, *header.Roundness, "corners of radius 4, as the SVG's")
			assert.True(t, hasBound(header.BoundElements, "at:"+a.ID, "text"))

			label, ok := els["at:"+a.ID]
			require.True(t, ok, "the header's label")
			require.NotNil(t, label.ContainerID)
			assert.Equal(t, "a:"+a.ID, *label.ContainerID)
			assert.Equal(t, a.Label, label.Text)
			assert.Equal(t, fontSize(th.Actor.Font.Size), label.FontSize)
			assert.Equal(t, "center", label.TextAlign)
			assert.InDelta(t, a.BoxY+a.BoxH/2, label.Y+label.Height/2, 0.1, "centered in the box")

			line, ok := els["ll:"+a.ID]
			require.True(t, ok, "the lifeline")
			assert.Equal(t, "line", line.Type)
			assert.Equal(t, "dashed", line.StrokeStyle)
			assert.Equal(t, []model.Point{pt(a.LineX, a.LineTop), pt(a.LineX, a.LineBottom)}, absPoints(line))
			assert.InDelta(t, a.LineBottom-a.LineTop, line.Height, 0.1)
			assert.Equal(t, []string{"a:" + a.ID}, header.GroupIDs, "the box, its label and its lifeline move as one")
			assert.Equal(t, header.GroupIDs, label.GroupIDs)
			assert.Equal(t, header.GroupIDs, line.GroupIDs)
		})
	}
}

func TestExportSequence_MessageStyles(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	els := sequenceElements(t, ps, th)
	for _, tc := range []struct {
		i           int
		head, style string
	}{
		{0, "triangle", "solid"},
		{2, "triangle", "dashed"},
		{3, "arrow", "solid"},
	} {
		it := ps.Interactions[tc.i]
		t.Run(it.Label, func(t *testing.T) {
			id := fmt.Sprintf("m#%d", tc.i)
			m, ok := els[id]
			require.True(t, ok)
			assert.Equal(t, "arrow", m.Type)
			assert.Equal(t, []model.Point{pt(it.FromX, it.Y), pt(it.ToX, it.Y)}, absPoints(m))
			assert.Nil(t, m.StartBinding, "a free arrow")
			assert.Nil(t, m.EndBinding)
			assert.Nil(t, m.StartArrowhead)
			require.NotNil(t, m.EndArrowhead)
			assert.Equal(t, tc.head, *m.EndArrowhead)
			assert.Equal(t, tc.style, m.StrokeStyle)

			label, ok := els["ml"+id[1:]]
			require.True(t, ok, "the label")
			require.NotNil(t, label.ContainerID)
			assert.Equal(t, id, *label.ContainerID, "bound to its arrow")
			assert.True(t, hasBound(m.BoundElements, label.ID, "text"))
			assert.Equal(t, it.Label, label.Text)
			assert.Equal(t, fontSize(th.Edge.LabelFont.Size), label.FontSize)
			assert.InDelta(t, (it.FromX+it.ToX)/2, label.X+label.Width/2, 0.1, "centered on the arrow's middle")
			assert.InDelta(t, it.Y, label.Y+label.Height/2, 0.1)
		})
	}
}

func TestExportSequence_SelfMessage(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	it := ps.Interactions[1]
	require.True(t, it.IsSelf)
	require.Len(t, it.SelfPoints, 4)
	els := sequenceElements(t, ps, th)

	m, ok := els["m#1"]
	require.True(t, ok)
	sp := it.SelfPoints
	assert.Equal(t, []model.Point{pt(sp[0].X, sp[0].Y), pt(sp[1].X, sp[1].Y), pt(sp[2].X, sp[2].Y), pt(sp[3].X, sp[3].Y)}, absPoints(m))
	require.NotNil(t, m.EndArrowhead)
	assert.Equal(t, "triangle", *m.EndArrowhead)
	assert.Empty(t, m.BoundElements, "its label is unbound")

	label, ok := els["ml#1"]
	require.True(t, ok, "the free label")
	assert.Nil(t, label.ContainerID)
	assert.Equal(t, "check", label.Text)
	assert.Equal(t, "left", label.TextAlign)
	assert.InDelta(t, round(sp[1].X+model.SelfMessageLabelGap), label.X, 0.01, "the SVG's gap right of the loop")
	size := fontSize(th.Edge.LabelFont.Size)
	assert.InDelta(t, 1.25*float64(size), label.Height, 0.1)
	assert.InDelta(t, (sp[0].Y+sp[2].Y)/2, label.Y+label.Height/2, 0.1, "centered on the loop's middle")
}

func TestExportSequence_ActivationsAndFragments(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	els := sequenceElements(t, ps, th)

	require.NotEmpty(t, ps.Activations)
	for i, act := range ps.Activations {
		el, ok := els[fmt.Sprintf("act#%d", i)]
		require.True(t, ok, "activation %d", i)
		assert.Equal(t, "rectangle", el.Type)
		assert.Equal(t, at(act.X, act.Y, act.Width, act.Height), rect(el))
		assert.Equal(t, canvasBackground, el.BackgroundColor, "filled, so the lifeline does not show through")
	}

	require.Len(t, ps.Fragments, 1)
	f := ps.Fragments[0]
	require.Len(t, f.Sections, 2)
	frame, ok := els["f#0"]
	require.True(t, ok, "the frame")
	assert.Equal(t, "rectangle", frame.Type)
	assert.Equal(t, at(f.X, f.Y, f.Width, f.Height), rect(frame))
	assert.Equal(t, "dashed", frame.StrokeStyle, "dashed, as the SVG's")
	tab, ok := els["f#0/tab"]
	require.True(t, ok, "the tab")
	assert.Equal(t, at(f.X, f.Y, f.TabWidth, f.TabHeight), rect(tab))
	assert.Equal(t, "solid", tab.StrokeStyle)
	op, ok := els["f#0/op"]
	require.True(t, ok, "the operator")
	assert.Equal(t, "alt", op.Text)
	assert.Equal(t, "center", op.TextAlign)
	assert.InDelta(t, f.X+(f.TabWidth-f.TabCut)/2, op.X+op.Width/2, 0.1, "centered left of the cut")
	assert.InDelta(t, f.Y+f.TabHeight/2, op.Y+op.Height/2, 0.1)
	assert.Equal(t, fontSize(th.Fragment.LabelFont.Size), op.FontSize)

	_, ok = els["f#0s#0"]
	assert.False(t, ok, "the first section has no divider: its line is the frame's top")
	div, ok := els["f#0s#1"]
	require.True(t, ok, "the second section's divider")
	assert.Equal(t, "line", div.Type)
	assert.Equal(t, "dashed", div.StrokeStyle)
	assert.Equal(t, []model.Point{pt(f.X, f.Sections[1].Y), pt(f.X+f.Width, f.Sections[1].Y)}, absPoints(div))

	sec := f.Sections[0]
	guard, ok := els["f#0s#0/guard"]
	require.True(t, ok, "the first guard")
	assert.Equal(t, "[found]", guard.Text)
	assert.Equal(t, "left", guard.TextAlign)
	assert.Equal(t, "middle", guard.VerticalAlign)
	assert.InDelta(t, round(sec.LabelX), guard.X, 0.01)
	assert.InDelta(t, sec.LabelY, guard.Y+guard.Height/2, 0.1, "centered on LabelY")
	assert.Equal(t, fontSize(th.Fragment.LabelFont.Size), guard.FontSize)

	// The frame's parts move as one.
	for _, id := range []string{"f#0/tab", "f#0/op", "f#0s#1", "f#0s#0/guard", "f#0s#1/guard"} {
		assert.Equal(t, []string{"f#0"}, els[id].GroupIDs, id)
	}
	assert.Equal(t, []string{"f#0"}, frame.GroupIDs)
}

func TestExportSequence_MultiLineGuard(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, loginSpec, th)
	guard, ok := sequenceElements(t, ps, th)["f#0s#1/guard"]
	require.True(t, ok)
	assert.Equal(t, "[a\nb]", guard.Text, "the guard keeps its lines")
	size := fontSize(th.Fragment.LabelFont.Size)
	assert.InDelta(t, 2*1.25*float64(size), guard.Height, 0.1, "lines × 1.25 × size")
	assert.InDelta(t, ps.Fragments[0].Sections[1].LabelY, guard.Y+guard.Height/2, 0.1, "centered on LabelY")
}

func TestExportSequence_ActorsOnly(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`, th)
	els := sequenceElements(t, ps, th)
	for _, id := range []string{"a:a", "at:a", "ll:a", "a:b", "at:b", "ll:b"} {
		assert.Contains(t, els, id)
	}
	assert.Len(t, els, 6, "the two actors' boxes, labels and lifelines alone")
}

func TestExportSequence_Deterministic(t *testing.T) {
	th := themetest.Default()
	first, err := ExportSequence(laidOut(t, loginSpec, th), th, nil)
	require.NoError(t, err)
	second, err := ExportSequence(laidOut(t, loginSpec, th), th, nil)
	require.NoError(t, err)
	assert.Equal(t, string(first), string(second))
	assert.Equal(t, byte('\n'), first[len(first)-1], "it ends in a newline")
}

func TestExportSequence_EveryElementIDIsUniqueAndEveryReferenceResolves(t *testing.T) {
	th := themetest.Default()
	for name, spec := range map[string]string{"login": loginSpec, "notes": notesSpec} {
		t.Run(name, func(t *testing.T) {
			ps := laidOut(t, spec, th)
			ps.Title = "Login"
			data, err := ExportSequence(ps, th, nil)
			require.NoError(t, err)
			doc := parseDoc(t, data)
			ids := map[string]bool{}
			for _, el := range doc.Elements {
				assert.False(t, ids[el.ID], "duplicate id %q", el.ID)
				ids[el.ID] = true
				assert.NotRegexp(t, "^le", el.ID, "le is the edge labels' prefix")
			}
			for _, el := range doc.Elements {
				if el.ContainerID != nil {
					assert.True(t, ids[*el.ContainerID], "%q's container %q", el.ID, *el.ContainerID)
				}
				for _, b := range el.BoundElements {
					assert.True(t, ids[b.ID], "%q binds %q", el.ID, b.ID)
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
	el, ok := sequenceElements(t, ps, th)["title"]
	require.True(t, ok)
	size, height, width := font.TitleBand("Login", th.Actor.Font.Size, th.Actor.Font.Family)
	assert.Equal(t, "Login", el.Text)
	assert.Equal(t, int(math.Round(size)), el.FontSize)
	assert.InDelta(t, (ps.Width-width)/2, el.X, 0.1)
	assert.InDelta(t, width, el.Width, 0.1)
	assert.InDelta(t, -height/2, el.Y+el.Height/2, 0.1, "centered in the band")

	ps.Title = ""
	_, ok = sequenceElements(t, ps, th)["title"]
	assert.False(t, ok, "an untitled sequence has none")
}

func TestExportSequence_Colors(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, `{"type":"sequence","actors":[{"id":"a","label":"A","color":"blue"},{"id":"b","label":"B"}],
		"interactions":[{"from":"a","to":"b","label":"m","color":"red"}]}`, th)
	els := sequenceElements(t, ps, th)
	actor := theme.DeriveColors(th.Accent("blue"), th.Background, theme.ElementNode)
	assert.Equal(t, [3]string{actor.Stroke, actor.Fill, actor.Text},
		[3]string{els["a:a"].StrokeColor, els["a:a"].BackgroundColor, els["at:a"].StrokeColor})
	assert.Equal(t, actor.Stroke, els["ll:a"].StrokeColor)
	assert.Equal(t, "transparent", els["a:b"].BackgroundColor, "an actor without a color keeps the page's")
	msg := theme.DeriveColors(th.Accent("red"), th.Background, theme.ElementEdge)
	assert.Equal(t, [2]string{msg.Stroke, msg.Text}, [2]string{els["m#0"].StrokeColor, els["ml#0"].StrokeColor})
}

func TestExportSequence_FollowsTheThemeStyle(t *testing.T) {
	th := themetest.Default()
	th.Style = "sketch"
	ps := laidOut(t, loginSpec, th)
	data, err := ExportSequence(ps, th, nil)
	require.NoError(t, err)
	for id, el := range textElements(t, data) {
		assert.Equal(t, 1, el.Roughness, id)
		if el.Type == "text" {
			assert.Equal(t, 1, el.FontFamily, id)
		}
	}
}

// actorKindSpec is an actor-kind User beside a participant Server.
const actorKindSpec = `{"type":"sequence","actors":[{"id":"u","label":"User","kind":"actor"},{"id":"s","label":"Server"}],
	"interactions":[{"from":"u","to":"s","label":"request"}]}`

// SQ4.1: an actor-kind header exports as the SVG's figure, an ellipse for
// its head and four lines for its body, its arms and its legs, centered on
// the lifeline, with its label free under it, centered on the lifeline
// and ending where it starts; every part shares the group a:<id> with the
// lifeline, so they move as one. The participant beside it keeps its box.
// A diff paints every part in its actor's status, as it paints a box.
func TestExportSequence_AStickFigureHeader(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, actorKindSpec, th)
	els := sequenceElements(t, ps, th)
	u := ps.Actors[0]
	lh := font.LineHeight(th.Actor.Font.Size)
	f := model.FigureAbove(u, lh)
	assert.InDelta(t, u.LineTop-lh-model.FigureGap, f.Feet(), 1e-9, "the feet a gap above the label")

	head, ok := els[actorID("u")]
	require.True(t, ok, "the head")
	assert.Equal(t, "ellipse", head.Type)
	assert.Equal(t, at(f.HeadX-f.HeadR, f.HeadY-f.HeadR, 2*f.HeadR, 2*f.HeadR), rect(head))
	assert.InDelta(t, u.LineX, f.HeadX, 1e-9, "the head on the lifeline")
	parts := []testElement{head}
	for i, id := range []string{figureBodyID("u"), figureArmsID("u"), figureLeftLegID("u"), figureRightLegID("u")} {
		limb, ok := els[id]
		require.True(t, ok, id)
		assert.Equal(t, "line", limb.Type, id)
		assert.Equal(t, []model.Point{pt(f.Limbs()[i][0].X, f.Limbs()[i][0].Y), pt(f.Limbs()[i][1].X, f.Limbs()[i][1].Y)}, absPoints(limb), id)
		parts = append(parts, limb)
	}
	label, ok := els[actorTextID("u")]
	require.True(t, ok, "the label")
	assert.Nil(t, label.ContainerID, "a free label: the figure holds none")
	assert.Equal(t, "User", label.Text)
	assert.Equal(t, "center", label.TextAlign)
	assert.InDelta(t, u.LineTop-lh/2, label.Y+label.Height/2, 0.5, "the label ends where the lifeline starts")
	assert.InDelta(t, u.LineX, label.X+label.Width/2, 0.5, "the label centered on the lifeline")
	parts = append(parts, label, els[lifelineID("u")])
	for _, p := range parts {
		assert.Equal(t, []string{actorID("u")}, p.GroupIDs, "%s moves with the figure", p.ID)
	}
	assert.Equal(t, "rectangle", els[actorID("s")].Type, "a participant keeps its box")
	_, ok = els[figureBodyID("s")]
	assert.False(t, ok, "and draws no figure")

	data, err := ExportSequence(ps, th, &export.Diff{Actors: map[string]diff.Status{"u": diff.Removed}})
	require.NoError(t, err)
	removed := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		removed[el.ID] = el
	}
	for _, id := range []string{actorID("u"), figureBodyID("u"), figureArmsID("u"), figureLeftLegID("u"), figureRightLegID("u")} {
		assertShape(t, removed[id], diff.Removed, th)
	}
	assertText(t, removed[actorTextID("u")], diff.Removed, th)
}

// notesSpec has a note over one actor, one over two (on two lines), one
// left of the first actor and one right of the last, between two
// messages.
const notesSpec = `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"}],
	"interactions":[{"from":"a","to":"b","label":"hello"},{"note":"checks","actors":["b"]},{"note":"spans\nall","actors":["c","a"]},
	{"note":"left","actors":["a"],"place":"left"},{"note":"right","actors":["c"],"place":"right"},{"from":"b","to":"a","label":"bye"}]}`

// SQ3: a note exports as a rectangle at its laid-out box, square-cornered,
// filled and stroked in the theme's note colors, with its text bound to
// it, centered, its lines kept, in the message label size and the note's
// text color; the two share the group note#<i>, its step's index, draw no
// message and lie over the lifelines they cover. A diff paints both in
// the step's status; a same note keeps the note's stroke, faded. The
// control: the messages beside the notes keep their arrows.
func TestExportSequence_Notes(t *testing.T) {
	th := themetest.Default()
	ps := laidOut(t, notesSpec, th)
	data, err := ExportSequence(ps, th, nil)
	require.NoError(t, err)
	els := map[string]testElement{}
	order := map[string]int{}
	for k, el := range parseDoc(t, data).Elements {
		els[el.ID], order[el.ID] = el, k
	}
	lf := th.Edge.LabelFont
	for i, it := range ps.Interactions {
		if !it.IsNote() {
			assert.Contains(t, els, messageID(i), "the control: message %d keeps its arrow", i)
			continue
		}
		t.Run(it.Note, func(t *testing.T) {
			box, ok := els[noteID(i)]
			require.True(t, ok, "the note's rectangle")
			assert.NotContains(t, els, messageID(i), "a note draws no message")
			assert.Equal(t, "rectangle", box.Type)
			assert.Equal(t, at(it.NoteX, it.NoteY, it.NoteW, it.NoteH), rect(box))
			assert.Nil(t, box.Roundness, "square corners")
			assert.Equal(t, th.Note.Fill, box.BackgroundColor)
			assert.Equal(t, th.Note.Stroke, box.StrokeColor)
			assert.Equal(t, []boundRef{{ID: noteTextID(i), Type: "text"}}, box.BoundElements)

			text, ok := els[noteTextID(i)]
			require.True(t, ok, "the note's text")
			require.NotNil(t, text.ContainerID)
			assert.Equal(t, noteID(i), *text.ContainerID, "bound to its box")
			assert.Equal(t, it.Note, text.Text, "its lines kept")
			assert.Equal(t, "center", text.TextAlign)
			assert.Equal(t, fontSize(lf.Size), text.FontSize)
			assert.Equal(t, th.Note.Text, text.StrokeColor)
			assert.InDelta(t, it.NoteY+it.NoteH/2, text.Y+text.Height/2, 0.5, "centered on the box")
			assert.InDelta(t, it.NoteX+it.NoteW/2, text.X+text.Width/2, 0.5, "centered on the box")
			for _, el := range []testElement{box, text} {
				assert.Equal(t, []string{noteID(i)}, el.GroupIDs, "%s moves with its note", el.ID)
			}
			for _, a := range ps.Actors {
				assert.Greater(t, order[noteID(i)], order[lifelineID(a.ID)], "over %s's lifeline", a.ID)
			}
		})
	}

	d := &export.Diff{Interactions: []diff.Status{diff.Same, diff.Added, diff.Changed, diff.Removed, diff.Same, diff.Same}}
	data, err = ExportSequence(ps, th, d)
	require.NoError(t, err)
	painted := map[string]testElement{}
	for _, el := range parseDoc(t, data).Elements {
		painted[el.ID] = el
	}
	for i, s := range []diff.Status{1: diff.Added, 2: diff.Changed, 3: diff.Removed} {
		if s != "" {
			assertShape(t, painted[noteID(i)], s, th)
			assertText(t, painted[noteTextID(i)], s, th)
		}
	}
	same := painted[noteID(4)]
	assert.Equal(t, th.Note.Stroke, same.StrokeColor, "a same note keeps its stroke")
	assert.Equal(t, 50, same.Opacity, "and fades")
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

	data, err := ExportSequence(ps, th, nil)
	require.NoError(t, err)
	order := map[string]int{}
	els := map[string]testElement{}
	for i, el := range parseDoc(t, data).Elements {
		order[el.ID], els[el.ID] = i, el
	}
	for i, act := range ps.Activations {
		el, ok := els[fmt.Sprintf("act#%d", i)]
		require.True(t, ok, "activation %d", i)
		assert.Equal(t, at(act.X, act.Y, act.Width, act.Height), rect(el))
	}
	assert.Equal(t, round(outer.X+th.Activation.Width/2), els["act#1"].X, "half a bar right of the outer one")
	assert.Less(t, order["act#0"], order["act#1"], "the inner bar is drawn over the outer one")
}
