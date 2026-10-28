package text

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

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

// lineAt is the terminal column s starts at in art line row, or -1.
func lineAt(lines []string, row int, s string) int {
	i := strings.Index(lines[row], s)
	if i < 0 {
		return -1
	}
	return cells.Width(lines[row][:i])
}

// SQ2.2: a message's label block is centered on its wire row, the extra
// line above that row for an even count, each line centered between the
// lifelines (columns 3 and 15) by its display width and strictly between
// them.
func TestRenderText_AMessageBlockIsCenteredOnItsWire(t *testing.T) {
	for _, tc := range []struct {
		label string
		rows  []string // the label's lines from the row above the wire (art line 4)
	}{
		{"save\nretry", []string{"save", "retry"}},
		{"one\ntwo\nthree", []string{"one", "two", "three"}},
	} {
		ps := twoActorSeq()
		ps.Interactions[0].Label = tc.label
		r := RenderSequence(ps, true)
		lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
		for i, want := range tc.rows {
			at := lineAt(lines, 4+i, want)
			if at != 9-cells.Width(want)/2 || at <= 3 || at+cells.Width(want) > 15 {
				t.Fatalf("%q: %q on art line %d from column %d, want column %d\n%s", tc.label, want, 4+i, at, 9-cells.Width(want)/2, r.Art)
			}
		}
		row := []rune(lines[5])
		if row[15] != '►' || row[3] != '├' {
			t.Fatalf("%q: the wire keeps its ends\n%s", tc.label, r.Art)
		}
	}
}

// SQ2.2: a self-message's label block is centered on its loop's middle
// row, the extra line above it for an even count, right of the loop after
// a blank: the loop spans art lines 5 to 7, its right side on column 7.
func TestRenderText_ASelfMessageBlock(t *testing.T) {
	ps := twoActorSeq()
	ps.Interactions = []model.PositionedInteraction{{From: "a", To: "a", Label: "check\ncart", Style: model.InteractionSolid, IsSelf: true, Y: 96,
		FromX: 28, ToX: 28, SelfPoints: []model.Point{{X: 28, Y: 96}, {X: 60, Y: 96}, {X: 60, Y: 128}, {X: 28, Y: 128}}}}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	if at := lineAt(lines, 5, "check"); at != 9 {
		t.Fatalf("check on the loop's top row from column %d, want 9\n%s", at, r.Art)
	}
	if at := lineAt(lines, 6, "cart"); at != 9 {
		t.Fatalf("cart on the loop's middle row from column %d, want 9\n%s", at, r.Art)
	}
	if strings.ContainsAny(lines[7], "chkrt") {
		t.Fatalf("nothing of the label on the loop's bottom row\n%s", r.Art)
	}
}

// SQ2.1: a two-line actor label draws its two lines in the header box
// and in the footer, each centered by its display width.
func TestRenderText_AMultiLineActorHeader(t *testing.T) {
	ps := twoActorSeq()
	ps.Actors[1].Label = "API\nGW"
	for i := range ps.Actors {
		ps.Actors[i].BoxH, ps.Actors[i].LineTop = 64, 80
	}
	ps.Height = 256
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	// the header spans art lines 0 to 3, the footer from the lifelines' end
	// (row 10, art line 9)
	for _, top := range []int{0, 9} {
		if lineAt(lines, top+1, "API") != 14 || lineAt(lines, top+2, "GW") != 14 {
			t.Fatalf("API over GW in the box from art line %d\n%s", top, r.Art)
		}
	}
}

// guardSeq is two actors, A's lifeline on column 11 and B's on column 23,
// an alt from column 0 to column 29 whose top row is grid row 5 (art line
// 4), and a message on row 8 inside it.
func guardSeq(guard string) *model.PositionedSequence {
	return &model.PositionedSequence{
		Actors: []model.PositionedActor{
			{ID: "a", Label: "A", BoxX: 64, BoxY: 16, BoxW: 56, BoxH: 48, LineX: 92, LineTop: 64, LineBottom: 176},
			{ID: "b", Label: "B", BoxX: 160, BoxY: 16, BoxW: 56, BoxH: 48, LineX: 188, LineTop: 64, LineBottom: 176},
		},
		Interactions: []model.PositionedInteraction{
			{From: "a", To: "b", Label: "hi", Style: model.InteractionSolid, Y: 128, FromX: 92, ToX: 188},
		},
		Fragments: []model.PositionedFragment{{
			Type: model.FragmentAlt, X: 0, Y: 80, Width: 240, Height: 64,
			Sections: []model.PositionedFragmentSection{{Label: guard, Y: 80}},
		}},
		Width: 272, Height: 320,
	}
}

// SQ2.3: a guard of two lines keeps its first line on the frame's top row,
// and puts its second on the row below, from the column of the first
// line's text, right of the "[", closing the bracket there; the second
// line writes over the lifeline it crosses (A's, on column 11) and leaves
// the frame's right side standing.
func TestRenderText_AMultiLineGuard(t *testing.T) {
	r := RenderSequence(guardSeq("valid\ntoken"), true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	if !strings.HasPrefix(lines[4], "╔══ alt [valid ══") {
		t.Fatalf("the first line on the frame's top row: %q\n%s", lines[4], r.Art)
	}
	at := lineAt(lines, 4, "valid")
	if got := lineAt(lines, 5, "token]"); got != at || at != 9 {
		t.Fatalf("token] on the next row from column %d, want valid's column %d (9)\n%s", got, at, r.Art)
	}
	row := []rune(lines[5])
	if row[11] != 'k' {
		t.Fatalf("token] writes over A's lifeline on column 11, got %q\n%s", row[11], r.Art)
	}
	if row[0] != '║' || row[29] != '║' || row[23] != '│' {
		t.Fatalf("the frame's sides and B's lifeline stand on the guard's second row\n%s", r.Art)
	}
	if rs := []rune(lines[6]); rs[11] != '│' {
		t.Fatalf("A's lifeline goes on below the guard, got %q\n%s", rs[11], r.Art)
	}

	// the control: a one-line guard leaves the row below the frame's top
	// to the lifelines
	r = RenderSequence(guardSeq("valid"), true)
	lines = strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	if !strings.HasPrefix(lines[4], "╔══ alt [valid] ══") {
		t.Fatalf("a one-line guard: %q\n%s", lines[4], r.Art)
	}
	if rs := []rune(lines[5]); rs[11] != '│' || strings.ContainsRune(lines[5], ']') {
		t.Fatalf("a one-line guard leaves the row below alone: %q\n%s", lines[5], r.Art)
	}
}

// SQ2.3: a later section's guard of several lines keeps its first line on
// the divider and puts each further one on a row of its own below it, from
// the column of the first line's text, the last closing the bracket; a
// blank line keeps its row, and nothing shows on it.
func TestRenderText_AMultiLineGuardOnADivider(t *testing.T) {
	ps := guardSeq("valid")
	ps.Fragments[0].Height = 128
	ps.Fragments[0].Sections = append(ps.Fragments[0].Sections, model.PositionedFragmentSection{Label: "expired\n\ntoken", Y: 144})
	ps.Interactions = append(ps.Interactions, model.PositionedInteraction{From: "b", To: "a", Label: "no", Style: model.InteractionSolid, Y: 192, FromX: 188, ToX: 92})
	for i := range ps.Actors {
		ps.Actors[i].LineBottom = 240
	}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	// the divider is grid row 9, art line 8
	if !strings.HasPrefix(lines[8], "╟╌╌ [expired ╌╌") {
		t.Fatalf("the first line on the divider: %q\n%s", lines[8], r.Art)
	}
	if rs := []rune(lines[9]); rs[0] != '║' || rs[11] != '│' || strings.TrimSpace(string(rs[1:11])) != "" {
		t.Fatalf("nothing shows on the blank line's row: %q\n%s", lines[9], r.Art)
	}
	if at := lineAt(lines, 10, "token]"); at != 5 {
		t.Fatalf("token] two rows below the divider from column %d, want 5\n%s", at, r.Art)
	}
}

// SQ2.3: a further guard row writes its line's text and nothing past it,
// so a lifeline crossing its row where the text does not reach stays: in
// the cell right after the "]", and in the column of the first line's
// text on a blank line's row.
func TestRenderText_AFurtherGuardRowEndsAtItsText(t *testing.T) {
	t.Run("a lifeline right after the bracket", func(t *testing.T) {
		// "abcdefghijklm]" runs from column 9 to 22, B's lifeline is on 23
		r := RenderSequence(guardSeq("valid\nabcdefghijklm"), true)
		lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
		if lineAt(lines, 5, "abcdefghijklm]") != 9 {
			t.Fatalf("the second line from column 9\n%s", r.Art)
		}
		if rs := []rune(lines[5]); rs[23] != '│' {
			t.Fatalf("B's lifeline stands right after the bracket, got %q\n%s", rs[23], r.Art)
		}
	})
	t.Run("a blank line over a lifeline", func(t *testing.T) {
		// the frame from column 2, so the first line's text, and every
		// further row, starts on A's lifeline, column 11
		ps := guardSeq("valid\n\ntoken")
		ps.Fragments[0].X, ps.Fragments[0].Width = 16, 224
		r := RenderSequence(ps, true)
		lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
		if lineAt(lines, 4, "valid") != 11 || lineAt(lines, 6, "token]") != 11 {
			t.Fatalf("valid and token] from A's column 11\n%s", r.Art)
		}
		if rs := []rune(lines[5]); rs[11] != '│' {
			t.Fatalf("A's lifeline stands on the blank line's row, got %q\n%s", rs[11], r.Art)
		}
	})
}

// A removed actor's header, footer and lifeline are dashed, and so is a
// removed message's wire, whatever its style; the corners, the heads and
// the junctions are a plain render's, and the actors and messages the
// diff kept or added stay solid.
func TestRenderText_ARemovedActorIsDashed(t *testing.T) {
	ps := twoActorSeq()
	ps.Width = 248
	ps.Actors = append(ps.Actors, model.PositionedActor{ID: "c", Label: "C", BoxX: 192, BoxY: 16, BoxW: 56, BoxH: 48, LineX: 220, LineTop: 64, LineBottom: 160})
	ps.Interactions = append(ps.Interactions, model.PositionedInteraction{From: "b", To: "c", Label: "x", Style: model.InteractionSolid, Y: 128, FromX: 124, ToX: 220})
	r := RenderSequenceWithOptions(ps, true, &Options{RemovedActors: map[string]bool{"c": true}, RemovedMessages: map[int]bool{1: true}})
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	header := []string{
		"┌─────┐     ┌─────┐     ┌╌╌╌╌╌┐",
		"│  A  │     │  B  │     ╎  C  ╎",
		"└─────┘     └─────┘     └╌╌╌╌╌┘",
	}
	assert.Equal(t, header, lines[0:3], "the header row\n%s", r.Art)
	assert.Equal(t, header, lines[9:12], "the footer row\n%s", r.Art)
	assert.Equal(t, "   │           │           ╎", lines[3], "the lifelines\n%s", r.Art)
	assert.Equal(t, "   ├─── hi ────►           ╎", lines[5], "a kept message is solid\n%s", r.Art)
	assert.Equal(t, "   │           ├╌╌╌╌ x ╌╌╌╌►", lines[7], "a removed message is dashed\n%s", r.Art)
	assert.Equal(t, RenderSequence(ps, true).Art, strings.NewReplacer("╌", "─", "╎", "│").Replace(r.Art))

	plain := RenderSequence(ps, true)
	assert.NotContains(t, plain.Art, "╌")
	assert.Equal(t, plain, RenderSequenceWithOptions(ps, true, nil))
	assert.Equal(t, plain, RenderSequenceWithOptions(ps, true, &Options{}))
}
