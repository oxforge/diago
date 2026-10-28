package text

import (
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/model"
)

// twoActorSeq: A at col 3 (box cols 0-6), B at col 15 (box cols 12-18);
// headers rows 1-3, lifelines from row 4; one message A->B on row 6.
func twoActorSeq() *model.PositionedSequence {
	return &model.PositionedSequence{
		Actors: []model.PositionedActor{
			{ID: "a", Label: "A", BoxX: 0, BoxY: 16, BoxW: 56, BoxH: 48, LineX: 28, LineTop: 64, LineBottom: 160},
			{ID: "b", Label: "B", BoxX: 96, BoxY: 16, BoxW: 56, BoxH: 48, LineX: 124, LineTop: 64, LineBottom: 160},
		},
		Interactions: []model.PositionedInteraction{
			{From: "a", To: "b", Label: "hi", Style: model.InteractionSolid, Y: 96, FromX: 28, ToX: 124},
		},
		Width: 176, Height: 240,
	}
}

func TestRenderSequence_SharedColumnsAndHead(t *testing.T) {
	r := RenderSequence(twoActorSeq(), true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	// message row is row 6 in grid terms but String() drops the blank row 0: index 5
	row := lines[5]
	rs := []rune(row)
	if rs[15] != '►' {
		t.Fatalf("head at destination column 15, got %q\n%s", rs[15], r.Art)
	}
	if !strings.Contains(row, " hi ") {
		t.Fatalf("label on the arrow row:\n%s", r.Art)
	}
	if rs[3] != '├' {
		t.Fatalf("source junction should be ├ (lifeline N|S + arrow E), got %q\n%s", rs[3], r.Art)
	}
}

func TestRenderSequence_AsyncOpenHeadAndDashedReturn(t *testing.T) {
	ps := twoActorSeq()
	ps.Interactions[0].Style = model.InteractionAsync
	r := RenderSequence(ps, true)
	if !strings.Contains(r.Art, "▷") || strings.Contains(r.Art, "►") {
		t.Fatalf("async wants an open head:\n%s", r.Art)
	}
	ps.Interactions[0].Style = model.InteractionDashed
	r = RenderSequence(ps, true)
	if !strings.Contains(r.Art, "╌") {
		t.Fatalf("dashed wants ╌ runs:\n%s", r.Art)
	}
}

func TestRenderSequence_FramePiercesLifelines(t *testing.T) {
	ps := twoActorSeq()
	ps.Fragments = []model.PositionedFragment{{
		Type: model.FragmentAlt, X: 0, Y: 80, Width: 176, Height: 64,
		Sections: []model.PositionedFragmentSection{{Label: "ok", Y: 80}, {Label: "else", Y: 112}},
	}}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	top := []rune(lines[4]) // frame top row (grid row 5)
	if top[0] != '╔' || !strings.Contains(lines[4], " alt ") {
		t.Fatalf("frame top with tab:\n%s", r.Art)
	}
	if top[15] != '╪' {
		t.Fatalf("lifeline crossing the frame top must be ╪, got %q\n%s", top[15], r.Art)
	}
	div := lines[6] // divider row (grid row 7)
	if !strings.HasPrefix(div, "╟") || !strings.Contains(div, "[else]") || !strings.HasSuffix(strings.TrimRight(div, " "), "╢") {
		t.Fatalf("divider row:\n%s", r.Art)
	}
}

func TestRenderSequence_ActivationsToggle(t *testing.T) {
	ps := twoActorSeq()
	ps.Activations = []model.PositionedActivation{{ActorID: "b", X: 120, Y: 96, Width: 8, Height: 32}}
	r := RenderSequence(ps, true)
	if !strings.Contains(r.Art, "┃") {
		t.Fatalf("activation bar expected:\n%s", r.Art)
	}
	r = RenderSequence(ps, false)
	if strings.Contains(r.Art, "┃") {
		t.Fatalf("activations hidden:\n%s", r.Art)
	}
}

func TestRenderSequence_SelfMessageLoop(t *testing.T) {
	ps := twoActorSeq()
	ps.Interactions = []model.PositionedInteraction{{From: "a", To: "a", Label: "tick", Style: model.InteractionSolid, IsSelf: true, Y: 96,
		FromX: 28, ToX: 28, SelfPoints: []model.Point{{X: 28, Y: 96}, {X: 60, Y: 96}, {X: 60, Y: 128}, {X: 28, Y: 128}}}}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	if !strings.Contains(lines[5], "┐") || !strings.Contains(lines[7], "◄") || !strings.Contains(lines[7], "┘") {
		t.Fatalf("self loop shape:\n%s", r.Art)
	}
	if !strings.Contains(r.Art, "tick") {
		t.Fatalf("self label:\n%s", r.Art)
	}
}

func TestRenderSequence_HeadersTopAndBottomMatch(t *testing.T) {
	r := RenderSequence(twoActorSeq(), true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	if lines[0] != lines[len(lines)-3] || lines[1] != lines[len(lines)-2] {
		t.Fatalf("footer must repeat the header:\n%s", r.Art)
	}
}

// A label wider than its wire never covers the wire's ends: the head and
// the source junction stay.
func TestRenderSequence_ALongLabelKeepsTheWiresEnds(t *testing.T) {
	ps := twoActorSeq()
	ps.Interactions[0].Label = "a label much wider than its wire"
	r := RenderSequence(ps, true)
	row := []rune(strings.Split(strings.TrimRight(r.Art, "\n"), "\n")[5])
	if row[15] != '►' {
		t.Fatalf("head at column 15, got %q\n%s", row[15], r.Art)
	}
	if row[3] != '├' {
		t.Fatalf("source junction at column 3, got %q\n%s", row[3], r.Art)
	}
}

// columnOf is the terminal column of the last r in line, counting a wide
// rune as two.
func columnOf(line string, r rune) int {
	i := strings.LastIndex(line, string(r))
	if i < 0 {
		return -1
	}
	return cells.Width(line[:i])
}

// A wide message label is centered by its display width and leaves the
// head on the destination's column; a wide guard stops the fragment's
// header short of its right corner, which stays on its column.
func TestRenderSequence_WideTextKeepsItsColumns(t *testing.T) {
	ps := twoActorSeq()
	ps.Interactions[0].Label = "数据"
	ps.Fragments = []model.PositionedFragment{{
		Type: model.FragmentOpt, X: 0, Y: 80, Width: 176, Height: 64,
		Sections: []model.PositionedFragmentSection{{Label: "数据库服务", Y: 80}},
	}}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	row := lines[5]
	if c := columnOf(row, '►'); c != 15 {
		t.Fatalf("head at column %d, want 15\n%s", c, r.Art)
	}
	if !strings.Contains(row, " 数据 ") || columnOf(row, '数') != 7 {
		t.Fatalf("label centered between columns 3 and 15, from column 6:\n%s", r.Art)
	}
	if c := columnOf(lines[4], '╗'); c != 21 {
		t.Fatalf("frame's right corner at column %d, want 21\n%s", c, r.Art)
	}

	ps = twoActorSeq()
	ps.Fragments = []model.PositionedFragment{{
		Type: model.FragmentOpt, X: 0, Y: 80, Width: 120, Height: 64,
		Sections: []model.PositionedFragmentSection{{Label: "数据库服务", Y: 80}},
	}}
	r = RenderSequence(ps, true)
	top := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")[4]
	// the header room is columns 1 to 13: "══ opt [数据" is 12 cells, so 库
	// does not fit and the cell left over is a space
	if !strings.HasPrefix(top, "╔══ opt [数据 ╗") {
		t.Fatalf("frame top = %q\n%s", top, r.Art)
	}
}
