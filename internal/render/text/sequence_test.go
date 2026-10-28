package text

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/cells"
	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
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

// sequenceArt is the text art of the sequence spec testdata/name, laid out
// under the text profile as the pipeline lays it out, one string per line.
func sequenceArt(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	d, err := schema.ParseSequence(raw)
	require.NoError(t, err)
	p := seqlayout.TextProfile()
	ps := seqlayout.LayoutWithProfile(*d, p)
	seqlayout.NormalizeSequenceWithProfile(ps, p)
	return strings.Split(RenderSequence(ps, d.Activations).Art, "\n")
}

// crossings are the glyphs a lifeline, an activation bar or a frame's side
// shows on a row a wire or a frame line crosses, and on any other row.
const crossings = "│┃┼╂╪╫╬║┿"

// SQ2.2: a message's label keeps the glyphs it crosses, on its wire and,
// for a label of several lines, above it: every lifeline the message
// crosses shows its glyph on the label's rows, and the label lies in its
// label gap, between its to actor's lifeline and the one before it.
//
// On the wire: in testdata/crossing-label-login.json "record login" runs
// from Web App to Audit Log across the Auth Service and Database
// lifelines, inside the alt frame, which spans Audit Log too and whose
// right side survives past the arrowhead.
//
// Above the wire: in testdata/crossing-label-lines.json "record a failed
// login\nattempt" runs from Web App to Audit Log across the Auth Service
// lifeline; its first line goes on the row above the wire, and the
// Database lifeline, past the message, stays on that row.
func TestRenderText_AMessageLabelKeepsTheGlyphsItCrosses(t *testing.T) {
	// lifelines are the columns of the lifeline glyphs on the row just
	// under the headers, one row each.
	lifelines := func(t *testing.T, art []string, n int) []int {
		var cols []int
		for i, r := range []rune(art[3]) {
			if r == '│' {
				cols = append(cols, i)
			}
		}
		require.Len(t, cols, n, "%d actors: %q", n, art[3])
		return cols
	}
	// rowOf is the last row of art holding s, and the column s starts in.
	rowOf := func(t *testing.T, art []string, s string) ([]rune, int) {
		var row []rune
		at := -1
		for _, line := range art {
			if i := strings.Index(line, s); i >= 0 {
				row, at = []rune(line), len([]rune(line[:i]))
			}
		}
		require.NotNil(t, row, "no row holds %q", s)
		return row, at
	}
	t.Run("on the wire", func(t *testing.T) {
		art := sequenceArt(t, "crossing-label-login.json")
		cols := lifelines(t, art, 5)
		const label = "record login"
		row, at := rowOf(t, art, label)
		auth, db, audit := cols[2], cols[3], cols[4]
		for _, c := range []int{auth, db} {
			assert.Contains(t, crossings, string(row[c]), "the lifeline on column %d is crossed intact: %q", c, string(row))
		}
		assert.Greater(t, at, db, "the label starts right of the Database lifeline: %q", string(row))
		assert.Less(t, at+len(label), audit, "the label ends left of the Audit Log lifeline: %q", string(row))
		altRight := strings.LastIndex(string(row), "║")
		require.GreaterOrEqual(t, altRight, 0, "the alt frame's right side is on the record login row: %q", string(row))
		assert.Greater(t, len([]rune(string(row)[:altRight])), audit, "the alt frame's right side lies past the arrowhead")
	})
	t.Run("above the wire", func(t *testing.T) {
		art := sequenceArt(t, "crossing-label-lines.json")
		cols := lifelines(t, art, 4)
		const first = "record a failed login"
		row, at := rowOf(t, art, first)
		auth, audit, db := cols[1], cols[2], cols[3]
		require.Greater(t, len(row), db, "the first line's row reaches the Database lifeline: %q", string(row))
		for _, c := range []int{auth, audit, db} {
			assert.Contains(t, crossings, string(row[c]), "the lifeline on column %d is intact on the first line's row: %q", c, string(row))
		}
		assert.Greater(t, at, auth, "the first line starts right of the Auth Service lifeline: %q", string(row))
		assert.Less(t, at+len(first), audit, "the first line ends left of the Audit Log lifeline: %q", string(row))
	})
}

// threeActorSeq: A on column 3, B on column 15, C on column 27, headers
// on rows 1-3, lifelines from row 4 to row 11; no message.
func threeActorSeq() *model.PositionedSequence {
	actor := func(id string, x float64) model.PositionedActor {
		return model.PositionedActor{ID: id, Label: strings.ToUpper(id), BoxX: x - 28, BoxY: 16, BoxW: 56, BoxH: 48, LineX: x, LineTop: 64, LineBottom: 192}
	}
	return &model.PositionedSequence{
		Actors: []model.PositionedActor{actor("a", 28), actor("b", 124), actor("c", 220)},
		Width:  336, Height: 272,
	}
}

// SQ2.2: a message that crosses a lifeline centers each line of its label
// in its label gap, the gap next to its to actor: between B and C (columns
// 15 and 27, middle 21) for A to C, between A and B (columns 3 and 15,
// middle 9) for C to A. The line on the wire row is padded by a blank on
// either side.
func TestRenderText_ACrossingLabelIsCenteredInItsLabelGap(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		mid            int
	}{
		{"rightward", "a", "c", 21},
		{"leftward", "c", "a", 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps := threeActorSeq()
			ps.Interactions = []model.PositionedInteraction{{From: tc.from, To: tc.to, Label: "save\nretry", Style: model.InteractionSolid, Y: 128}}
			r := RenderSequence(ps, true)
			lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
			// the wire is grid row 8, art line 7
			assert.Equal(t, tc.mid-2, lineAt(lines, 6, "save"), "save above the wire\n%s", r.Art)
			assert.Equal(t, tc.mid-3+1, lineAt(lines, 7, "retry"), "retry on the wire\n%s", r.Art)
			assert.Equal(t, '┼', []rune(lines[7])[15], "B's lifeline crosses the wire\n%s", r.Art)
		})
	}
}

// SQ5.3: a message's wire that crosses an activation bar between its two
// actors draws ╂ on the bar, whatever its style or direction, a removed
// message's dashed wire included, as it draws ┼ on a lifeline with no bar,
// the control. B's bar covers rows 5 to 7; the crossing wire is on row 6,
// the control's on row 8, below the bar.
func TestRenderText_AWireCrossingABarDrawsTheCrossing(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		style          model.InteractionStyle
		removed        bool
	}{
		{"solid", "a", "c", model.InteractionSolid, false},
		{"dashed", "a", "c", model.InteractionDashed, false},
		{"async leftward", "c", "a", model.InteractionAsync, false},
		{"removed", "a", "c", model.InteractionSolid, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps := threeActorSeq()
			ps.Activations = []model.PositionedActivation{{ActorID: "b", X: 120, Y: 80, Width: 8, Height: 48}}
			ps.Interactions = []model.PositionedInteraction{
				{From: tc.from, To: tc.to, Style: tc.style, Y: 96},
				{From: tc.from, To: tc.to, Style: tc.style, Y: 128},
			}
			r := RenderSequenceWithOptions(ps, true, &Options{RemovedMessages: map[int]bool{0: tc.removed, 1: tc.removed}})
			lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
			// grid rows 6 and 8 are art lines 5 and 7
			assert.Equal(t, "┃", cellsAt(lines[4], 15, 1), "the bar above the wire\n%s", r.Art)
			assert.Equal(t, "╂", cellsAt(lines[5], 15, 1), "the wire crosses B's bar\n%s", r.Art)
			assert.Equal(t, "┼", cellsAt(lines[7], 15, 1), "the wire crosses B's lifeline\n%s", r.Art)
		})
	}
}

// SQ2.2's fallback: on a layout that leaves a line no room in its label
// gap, the line is written around every glyph it meets, a lifeline, an
// activation bar, a frame's side or the head, skipping the glyph's cell,
// so every letter is drawn, in order, and every glyph stays. B's lifeline
// carries a bar over the message's rows, an opt frame's right side lies on
// column 20, and the message runs from A to C on row 8 with a line above
// it on row 7, both centered on column 21.
func TestRenderText_AWriteAroundLineLosesNoLetter(t *testing.T) {
	ps := threeActorSeq()
	ps.Activations = []model.PositionedActivation{{ActorID: "b", X: 120, Y: 80, Width: 8, Height: 80}}
	ps.Fragments = []model.PositionedFragment{{
		Type: model.FragmentOpt, X: 0, Y: 80, Width: 168, Height: 64,
		Sections: []model.PositionedFragmentSection{{Label: "", Y: 80}},
	}}
	const above, wire = "a label wider than one gap", "more than one gap too"
	ps.Interactions = []model.PositionedInteraction{{From: "a", To: "c", Label: above + "\n" + wire, Style: model.InteractionSolid, Y: 128}}
	r := RenderSequence(ps, true)
	lines := strings.Split(strings.TrimRight(r.Art, "\n"), "\n")
	// without reads row without the cells of columns cols
	without := func(row []rune, cols ...int) string {
		var b strings.Builder
		for i, r := range row {
			if !slices.Contains(cols, i) {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	for _, tc := range []struct {
		name   string
		line   int // art line
		text   string
		glyphs map[int]rune
	}{
		{"above the wire", 6, above, map[int]rune{15: '┃', 20: '║', 27: '│'}},
		// the blank after the wire's line ends the row, which is trimmed;
		// the wire crosses B's bar (SQ5.3)
		{"on the wire", 7, " " + wire, map[int]rune{3: '├', 15: '╂', 20: '║', 27: '►'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := []rune(lines[tc.line])
			var cols []int
			for c, g := range tc.glyphs {
				require.Greater(t, len(row), c, "the row reaches column %d: %q", c, lines[tc.line])
				assert.Equal(t, string(g), string(row[c]), "the glyph on column %d stays\n%s", c, r.Art)
				cols = append(cols, c)
			}
			assert.Contains(t, without(row, cols...), tc.text, "every letter is drawn, in order, around the glyphs\n%s", r.Art)
		})
	}
}

// figureArt lays out the sequence spec under the text profile, as the
// pipeline does, and renders it with opts: the layout and the art's lines
// by grid row (Result.TopRow), the rows above the art blank.
func figureArt(t *testing.T, spec string, opts *Options) (*model.PositionedSequence, []string) {
	t.Helper()
	d, err := schema.ParseSequence([]byte(spec))
	require.NoError(t, err)
	p := seqlayout.TextProfile()
	ps := seqlayout.LayoutWithProfile(*d, p)
	seqlayout.NormalizeSequenceWithProfile(ps, p)
	r := RenderSequenceWithOptions(ps, d.Activations, opts)
	return ps, append(make([]string, r.TopRow), strings.Split(strings.TrimRight(r.Art, "\n"), "\n")...)
}

// cellsAt is the w cells of line from column col, blanks past its end.
func cellsAt(line string, col, w int) string {
	rs := []rune(line + strings.Repeat(" ", col+w))
	return string(rs[col : col+w])
}

// figureRow is a row a figure header or footer draws: a figure row on
// the lifeline's column, a label line centered in the header's width, or
// a spare row, blank across the header's width.
type figureRow struct {
	row          int
	figure, line string
}

// SQ4.2 and SQ4.3: an actor-kind header is a figure of three rows, " o ",
// "/|\" and "/ \", their middle column the lifeline's, the label's rows
// right under them, each line centered on the figure's axis (its middle
// cell, the right-hand one of the two for an even width, on the lifeline's
// column, odd widths included), and no box: at the bottom of a shared
// header taller than its own, so the lifeline starts on the row under the
// label. The footer mirrors it: from the lifeline's end, the label's rows,
// on the axis too, then the figure upright, then the spare rows. A removed
// figure has no border to dash: it draws as in a plain render, its
// lifeline dashed. The participant beside it, the control, keeps its box.
func TestRenderText_AStickFigureHeaderAndFooter(t *testing.T) {
	figure := []string{" o ", `/|\`, `/ \`}
	for _, tc := range []struct {
		name, label, server string
		lines               []string
		spare               bool // the shared header is taller than the figure's own
	}{
		{"own height", "User", "Server", []string{"User"}, false},
		{"odd width", "A", "Server", []string{"A"}, false},
		{"odd widths", "Bob\nA", "Server", []string{"Bob", "A"}, false},
		{"taller header", "Web\nUser", "API\nGateway\nService\nv2", []string{"Web", "User"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := fmt.Sprintf(`{"type":"sequence","actors":[{"id":"u","label":%q,"kind":"actor"},{"id":"s","label":%q}],
"interactions":[{"from":"u","to":"s","label":"request"},{"from":"s","to":"u","label":"reply","style":"dashed"}],"activations":false}`, tc.label, tc.server)
			ps, lines := figureArt(t, spec, nil)
			art := strings.Join(lines, "\n")
			u, s := ps.Actors[0], ps.Actors[1]
			col := px2col(u.LineX)
			top, h := px2row(u.BoxY), px2row(u.BoxY+u.BoxH)-px2row(u.BoxY)
			w := px2col(u.BoxX+u.BoxW) - px2col(u.BoxX)
			left := col - w/2
			own := len(figure) + len(tc.lines)
			require.Equal(t, tc.spare, h > own, "header %d rows, the figure's own %d", h, own)
			lifeTop, footer := px2row(u.LineTop), px2row(u.LineBottom)
			require.Equal(t, top+h, lifeTop, "the lifeline starts under the header")

			var head, foot []figureRow
			for r := top; r < top+h-own; r++ {
				head = append(head, figureRow{row: r})
			}
			for i, f := range figure {
				head = append(head, figureRow{row: top + h - own + i, figure: f})
			}
			for i, l := range tc.lines {
				head = append(head, figureRow{row: top + h - len(tc.lines) + i, line: l})
				foot = append(foot, figureRow{row: footer + i, line: l})
			}
			for i, f := range figure {
				foot = append(foot, figureRow{row: footer + len(tc.lines) + i, figure: f})
			}
			for r := footer + own; r < footer+h; r++ {
				foot = append(foot, figureRow{row: r})
			}
			for _, part := range []struct {
				name string
				rows []figureRow
			}{{"header", head}, {"footer", foot}} {
				for _, fr := range part.rows {
					switch {
					case fr.figure != "":
						assert.Equal(t, fr.figure, cellsAt(lines[fr.row], col-1, 3), "%s row %d: the figure on the lifeline's column\n%s", part.name, fr.row, art)
					case fr.line != "":
						assert.Equal(t, col-cells.Width(fr.line)/2, lineAt(lines, fr.row, fr.line), "%s row %d: %q centered on the figure's axis\n%s", part.name, fr.row, fr.line, art)
						middle := string([]rune(fr.line)[cells.Width(fr.line)/2])
						assert.Equal(t, middle, cellsAt(lines[fr.row], col, 1), "%s row %d: %q's middle cell on the lifeline's column\n%s", part.name, fr.row, fr.line, art)
					default:
						assert.Equal(t, strings.Repeat(" ", w), cellsAt(lines[fr.row], left, w), "%s row %d is spare\n%s", part.name, fr.row, art)
					}
					assert.False(t, strings.ContainsAny(cellsAt(lines[fr.row], left, w), "┌┐└┘─│╌╎"), "%s row %d draws no box\n%s", part.name, fr.row, art)
				}
			}
			assert.Equal(t, "│", cellsAt(lines[lifeTop], col, 1), "the lifeline's first row\n%s", art)
			assert.Equal(t, "│", cellsAt(lines[footer-1], col, 1), "the lifeline's last row\n%s", art)

			sc, sw := px2col(s.BoxX), px2col(s.BoxX+s.BoxW)-px2col(s.BoxX)
			border := "┌" + strings.Repeat("─", sw-2) + "┐"
			assert.Equal(t, border, cellsAt(lines[top], sc, sw), "the participant's header box\n%s", art)
			assert.Equal(t, border, cellsAt(lines[footer], sc, sw), "the participant's footer box\n%s", art)

			_, removed := figureArt(t, spec, &Options{RemovedActors: map[string]bool{"u": true}})
			for _, fr := range append(head, foot...) {
				assert.Equal(t, cellsAt(lines[fr.row], left, w), cellsAt(removed[fr.row], left, w), "a removed figure draws as a plain one, row %d", fr.row)
			}
			assert.Equal(t, "╎", cellsAt(removed[lifeTop], col, 1), "a removed figure's lifeline is dashed\n%s", strings.Join(removed, "\n"))
		})
	}
}

// noteArtSpec has a note over one actor, over two (of two lines), left of
// the first actor and right of the last, among messages that keep bars
// open on b.
const noteArtSpec = `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"},{"id":"c","label":"Carol"}],
"interactions":[{"from":"a","to":"b","label":"hello"},{"note":"thinking","actors":["b"]},
{"note":"both\nsides of it","actors":["c","a"]},{"note":"left","actors":["a"],"place":"left"},
{"from":"b","to":"c","label":"pass on"},{"note":"right","actors":["c"],"place":"right"}]}`

// SQ3.6: text art draws a note as a box with rounded corners, ╭╮╰╯ joined
// by ─ and │, at its layout box, one row per line of its text between its
// border rows, each line centered by display width as in an actor's box,
// over the lifelines and activation bars it covers: nothing but its text
// shows inside it. A removed note draws its sides dashed. The control: the
// messages beside the notes keep their wires.
func TestRenderText_ANote(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run(fmt.Sprintf("removed %v", removed), func(t *testing.T) {
			var opts *Options
			horiz, vert := "─", "│"
			if removed {
				opts = &Options{RemovedMessages: map[int]bool{1: true, 2: true, 3: true, 5: true}}
				horiz, vert = "╌", "╎"
			}
			ps, lines := figureArt(t, noteArtSpec, opts)
			art := strings.Join(lines, "\n")
			notes := 0
			for i, n := range ps.Interactions {
				if !n.IsNote() {
					continue
				}
				notes++
				left, top := px2col(n.NoteX), px2row(n.NoteY)
				w, h := px2col(n.NoteX+n.NoteW)-left, px2row(n.NoteY+n.NoteH)-top
				text := strings.Split(n.Note, "\n")
				require.Equal(t, len(text)+2, h, "step %d: its border rows and a row per line", i)
				assert.Equal(t, "╭"+strings.Repeat(horiz, w-2)+"╮", cellsAt(lines[top], left, w), "step %d: the top border\n%s", i, art)
				assert.Equal(t, "╰"+strings.Repeat(horiz, w-2)+"╯", cellsAt(lines[top+h-1], left, w), "step %d: the bottom border\n%s", i, art)
				for k, line := range text {
					row := cellsAt(lines[top+1+k], left, w)
					at := max(1, (w-cells.Width(line))/2)
					want := vert + strings.Repeat(" ", at-1) + line + strings.Repeat(" ", w-at-cells.Width(line)-1) + vert
					assert.Equal(t, want, row, "step %d row %d: the line centered, nothing else inside\n%s", i, k, art)
				}
			}
			assert.Equal(t, 4, notes)

			for _, i := range []int{0, 4} {
				m := ps.Interactions[i]
				row := lines[px2row(m.Y)]
				assert.Contains(t, row, m.Label, "message %d keeps its label\n%s", i, art)
				assert.Contains(t, row, "►", "message %d keeps its head\n%s", i, art)
			}
		})
	}
}

// SQ5.4: a bar opened by the last message shows in text art: the row
// under the message's arrowhead is the bar's ┃, as under the engine's
// stub, the control.
func TestRenderText_ABarOpenedByTheLastMessageShows(t *testing.T) {
	for name, step := range map[string]string{
		"explicit": `{"from":"a","to":"b","label":"go","activate":true}`,
		"engine":   `{"from":"a","to":"b","label":"go"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, art := figureArt(t, `{"type":"sequence","actors":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"interactions":[`+step+`]}`, nil)
			row, col := -1, -1
			for r, line := range art {
				if c := columnOf(line, '►'); c >= 0 {
					row, col = r, c
				}
			}
			require.GreaterOrEqual(t, row, 0, "the arrowhead:\n%s", strings.Join(art, "\n"))
			require.Less(t, row+1, len(art))
			assert.Equal(t, "┃", cellsAt(art[row+1], col, 1), "under the arrowhead:\n%s", strings.Join(art, "\n"))
		})
	}
}
