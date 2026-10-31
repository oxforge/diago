package layered

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/frame"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// invertOutputPoint maps a point in the OUTPUT frame back to the engine's,
// the exact inverse of frame.Apply's map (S11): DOWN keeps it, UP negates
// y, RIGHT swaps the axes, LEFT swaps them and negates the one that lands
// on x.
func invertOutputPoint(dir model.Direction, x, y float64) (float64, float64) {
	switch dir {
	case model.Up:
		return x, -y
	case model.Right:
		return y, x
	case model.Left:
		return y, -x
	}
	return x, y
}

// invertOutputBox maps an output-frame box (top-left x, y, and its width
// and height) back to an engine-frame box: it inverts two opposite
// corners and takes the low corner and the span on each axis, since a
// direction can flip an axis or swap width and height (frame.Apply, S11).
func invertOutputBox(dir model.Direction, x, y, w, h float64) (ex, ey, ew, eh float64) {
	x0, y0 := invertOutputPoint(dir, x, y)
	x1, y1 := invertOutputPoint(dir, x+w, y+h)
	return math.Min(x0, x1), math.Min(y0, y1), math.Abs(x1 - x0), math.Abs(y1 - y0)
}

// TestPlaceTitles_EveryDirectionMapsTheBand pins placeTitles' band mapping
// (S10) in every direction and both profiles. Nothing else in the suite
// crosses a title band under RIGHT or LEFT, so without it swapping RIGHT's
// and LEFT's u, flipping their v, or dropping "width = gr.Height" for a
// sideways direction would still pass every other test.
//
// The scene is described in the OUTPUT frame: one titled group at the
// origin and one vertical wire crossing the group's top side inside the
// left slot, so the left slot is blocked and the title must take the
// right slot, Width - TitleInset - LabelWidth from the group's left side.
// It is inverted into the engine's frame with invertOutputBox and
// invertOutputPoint, run through placeTitles and frame.Apply (and the
// text adapter, in text), and the result is read back in the output
// frame, where it started.
func TestPlaceTitles_EveryDirectionMapsTheBand(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, profile := range []string{"screen", "text"} {
			t.Run(dir.String()+"/"+profile, func(t *testing.T) {
				cfg := screen()
				w, h, lw, lh := 200.0, 120.0, 40.0, 14.0
				wireTop, wireBottom := -20.0, 40.0
				if profile == "text" {
					cfg = TextConfig(dir)
					w, h, lw, lh = 25, 8, 5, 1
					wireTop, wireBottom = -2, 3
				}
				wireU := cfg.TitleInset + 2 // a few units into the left slot

				gx, gy, gw, gh := invertOutputBox(dir, 0, 0, w, h)
				p0x, p0y := invertOutputPoint(dir, wireU, wireTop)
				p1x, p1y := invertOutputPoint(dir, wireU, wireBottom)
				pg := &model.PositionedGraph{
					Groups: []model.PositionedGroup{{ID: "g", Label: "G", X: gx, Y: gy, Width: gw, Height: gh, LabelWidth: lw, LabelHeight: lh}},
					Edges:  []model.PositionedEdge{{ID: "w1", From: "a", To: "b", Points: []model.Point{{X: p0x, Y: p0y}, {X: p1x, Y: p1y}}}},
				}

				placeTitles(context.Background(), dir, cfg, pg)
				frame.Apply(context.Background(), pg, dir, cfg.MarginX, cfg.MarginY, cfg.Text)
				if cfg.Text {
					scale(pg, dir, cellW, cellH)
				}

				want := w - cfg.TitleInset - lw
				if cfg.Text {
					want *= cellW
				}
				assert.InDelta(t, want, pg.Groups[0].LabelOffset, 1e-6, "the right slot, from the group's left side")

				lim := contract.ScreenLimits()
				if cfg.Text {
					lim = contract.TextLimits(dir)
				}
				var c13 []contract.Violation
				for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, Text: cfg.Text}) {
					if v.Rule == "C13" {
						c13 = append(c13, v)
					}
				}
				assert.Empty(t, c13, "the wire keeps clear of the placed title")
			})
		}
	}
}

// TestTitleBox_AMultiLineTitleStartsAtItsFirstLine pins titleBox (S10,
// C13) in every direction and both profiles: in the output frame the
// box's top lies TitleMid − h/(2n) below the group's top side, h the
// title's height and n its line count, so its first line is centered
// TitleMid below it as a one-line title is, and the box spans the band
// from LabelOffset − TitlePad, TitlePad wider than the title at each end.
func TestTitleBox_AMultiLineTitleStartsAtItsFirstLine(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, profile := range []string{"screen", "text"} {
			for _, title := range []string{"G", "G\nH"} {
				n := float64(strings.Count(title, "\n") + 1)
				t.Run(dir.String()+"/"+profile+"/"+strconv.Itoa(int(n)), func(t *testing.T) {
					cfg := screen()
					w, h, lw, line, off := 200.0, 120.0, 40.0, 14.0, 30.0
					if profile == "text" {
						cfg = TextConfig(dir)
						w, h, lw, line, off = 25, 8, 5, 1, 4
					}
					lh := n * line
					gx, gy, gw, gh := invertOutputBox(dir, 0, 0, w, h)
					gr := model.PositionedGroup{ID: "g", Label: title, X: gx, Y: gy, Width: gw, Height: gh,
						LabelWidth: lw, LabelHeight: lh, LabelOffset: off}
					got, ok := titleBox(gr, dir, cfg)
					require.True(t, ok)
					ex, ey, ew, eh := invertOutputBox(dir, off-cfg.TitlePad, cfg.TitleMid-lh/(2*n), lw+2*cfg.TitlePad, lh)
					assert.InDeltaSlice(t, []float64{ex, ey, ew, eh}, []float64{got.X, got.Y, got.W, got.H}, 1e-9)
				})
			}
		}
	}
}

// TestPlaceTitles_AMultiLineTitleBandsEveryLine pins the strip S10 blocks
// for a title of two lines: the box's whole height, from half its first
// line above TitleMid to the end of its last. A wire that crosses only the
// second line's part of the strip, in the left slot, sends the title to
// the right slot; under a one-line title, the control, it passes below
// the strip and the title keeps the left slot.
func TestPlaceTitles_AMultiLineTitleBandsEveryLine(t *testing.T) {
	for _, profile := range []string{"screen", "text"} {
		t.Run(profile, func(t *testing.T) {
			cfg := screen()
			w, h, lw, line := 200.0, 120.0, 40.0, 14.0
			// the wire starts below 16 + 14, where the strip of two lines
			// centered on TitleMid would end, and above 16 − 7 + 28, where
			// the box ends; in text, below 0.5 + 1 and above 0.5 − 0.5 + 2
			wireTop, wireBottom := 31.0, 60.0
			if profile == "text" {
				cfg = TextConfig(model.Down)
				w, h, lw, line = 25, 8, 5, 1
				wireTop, wireBottom = 1.5, 3
			}
			wireU := cfg.TitleInset + 2
			offset := func(title string) float64 {
				n := float64(strings.Count(title, "\n") + 1)
				pg := &model.PositionedGraph{
					Groups: []model.PositionedGroup{{ID: "g", Label: title, Width: w, Height: h, LabelWidth: lw, LabelHeight: n * line}},
					Edges:  []model.PositionedEdge{{ID: "w1", From: "a", To: "b", Points: []model.Point{{X: wireU, Y: wireTop}, {X: wireU, Y: wireBottom}}}},
				}
				placeTitles(context.Background(), model.Down, cfg, pg)
				return pg.Groups[0].LabelOffset
			}
			assert.InDelta(t, w-cfg.TitleInset-lw, offset("G\nH"), 1e-9, "two lines: the right slot")
			assert.InDelta(t, cfg.TitleInset, offset("G"), 1e-9, "one line: the left slot")
		})
	}
}

// titledGroupCases are the examples of a group whose title band the wires
// that cross its side cover wherever the title fits (S9, Title room):
// one wire straight through a narrow group, down the middle of both its
// sides; two wires into a node that fills its group; one wire in and two
// out; one wire into the left one of two nodes, where the box grows less
// on its right; the two wires into a titled group nested in another,
// whose own title they leave a free spot; and the two wires into a
// group of a two-line title. On screen under DOWN and UP the wires cross
// the band's side, and the box grows along the band to keep the title a
// free span; under RIGHT and LEFT, and the UP of into, aside, nested and
// two lines, no wire crosses the band's side, and nothing grows.
var titledGroupCases = []struct {
	name, path string
	title      string            // replaces the innermost group's title when set
	grows      []model.Direction // where the band's side holds crossings that leave the title no free spot
}{
	{"through", "testdata/a-wire-through-a-titled-group.json", "", []model.Direction{model.Down, model.Up}},
	{"into", "testdata/two-wires-into-a-titled-group.json", "", []model.Direction{model.Down}},
	{"fan", "testdata/a-wire-in-and-two-out-of-a-titled-group.json", "", []model.Direction{model.Down, model.Up}},
	{"aside", "testdata/a-wire-into-one-side-of-a-titled-group.json", "", []model.Direction{model.Down}},
	{"nested", "testdata/two-wires-into-a-nested-titled-group.json", "", []model.Direction{model.Down}},
	{"two_lines", "testdata/two-wires-into-a-titled-group.json", "namespace:\ndata services", []model.Direction{model.Down}},
}

// titledGraph is titled group case c under dir, its innermost group's
// title replaced where the case sets one.
func titledGraph(t *testing.T, path, title string, dir model.Direction) model.Graph {
	t.Helper()
	g := hemmedGraph(t, path, schema.ParseFlow, "", "", dir)
	if title != "" {
		g.Groups[len(g.Groups)-1].Label = title
	}
	return g
}

// titleClearance is how far along group gr's band, in the output frame,
// its title lies from the nearest wire crossing its top side, the band's
// side on screen under DOWN and UP (S9, Title room): the least gap
// between the title's span and a crossing, +Inf with none.
func titleClearance(pg *model.PositionedGraph, gr model.PositionedGroup) float64 {
	lo, hi := gr.X+gr.LabelOffset, gr.X+gr.LabelOffset+gr.LabelWidth
	out := math.Inf(1)
	for _, e := range pg.Edges {
		for k := 0; k+1 < len(e.Points); k++ {
			p, q := e.Points[k], e.Points[k+1]
			if p.X != q.X || min(p.Y, q.Y) >= gr.Y || max(p.Y, q.Y) <= gr.Y || p.X <= gr.X || p.X >= gr.X+gr.Width {
				continue
			}
			out = min(out, max(lo-p.X, p.X-hi))
		}
	}
	return out
}

// TestLayout_AGroupTitleKeepsAFreeSpan pins S9 (Title room): on screen,
// where the wires that cross a group's side through its title band leave
// its title no free spot (S10), the box grows along the band on the side
// that needs less, the content and its crossings moving aside, so S10
// places the title clear of every wire: no title is blocked and the
// layout meets the contract, C13 with no wire exempt. A wire through the
// group keeps its run straight. The controls: on screen the directions
// where no wire crosses the band's side, and every direction in the text
// profile, where no box grows.
func TestLayout_AGroupTitleKeepsAFreeSpan(t *testing.T) {
	for _, c := range titledGroupCases {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				name := c.name + "_" + dir.String() + "_screen"
				cfg, lim := screen(), contract.ScreenLimits()
				if text {
					name = c.name + "_" + dir.String() + "_text"
					cfg, lim = TextConfig(dir), contract.TextLimits(dir)
				}
				grows := !text && slices.Contains(c.grows, dir)
				t.Run(name, func(t *testing.T) {
					g := titledGraph(t, c.path, c.title, dir)
					ctx, log := layoutdbgtest.Capture()
					pg, err := Layout(ctx, g, cfg, nil)
					require.NoError(t, err)
					for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(g), Text: text}) {
						t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
					}
					if c.name == "through" {
						for _, e := range pg.Edges {
							assert.Len(t, e.Points, 2, "%s: straight", e.ID)
						}
					}
					var rooms []map[string]any
					for _, r := range layoutdbgtest.Records(t, log) {
						if r["decision"] == "title_room" {
							rooms = append(rooms, r)
						}
					}
					if !grows {
						assert.Empty(t, rooms, "no box grows")
						return
					}
					for _, gr := range pg.Groups {
						assert.False(t, gr.LabelBlocked, "%s: title blocked", gr.ID)
					}
					require.Len(t, rooms, 1, "one box grows")
					r := rooms[0]
					assert.Positive(t, r["grow"], "it grows")
					assert.Equal(t, true, r["free"], "the title's span is free")
					left, right := r["grow_left"].(float64), r["grow_right"].(float64)
					want := "left"
					if right < left-1e-6 {
						want = "right"
					}
					assert.Equal(t, want, r["side"], "the side that grows the box less, the left on a tie")
					assert.InDelta(t, min(left, right), r["grow"], 1e-6)
					grown := group(t, pg, r["group"].(string))
					assert.InDelta(t, cfg.LabelGap, titleClearance(pg, grown), 1e-6, "%s: the least room, its title a label gap from the nearest crossing", grown.ID)
				})
			}
		}
	}
}

// TestLayout_AnEmptyTitledGroupTakesNoTitleRoom pins S9's title room on
// an empty group, whose level has no row: under DOWN and UP it lays out
// with its title in the left slot, and no box grows.
func TestLayout_AnEmptyTitledGroupTakesNoTitleRoom(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up} {
		g := grouped(graph(t, nil, "a->b"), model.Group{ID: "g", Label: "An empty group"})
		g.Direction = dir
		ctx, log := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err, dir)
		assert.Equal(t, screen().TitleInset, group(t, pg, "g").LabelOffset, dir)
		assert.NotContains(t, log.String(), `"decision":"title_room"`, dir)
	}
}
