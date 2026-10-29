package pipeline

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/diff"
	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

func TestRenderDiff_SequenceRemovedMessageHasNoActivation(t *testing.T) {
	before := []byte(`{"type":"sequence","actors":[{"id":"u","label":"U"},{"id":"w","label":"W"}],
 "interactions":[{"from":"u","to":"w","label":"a"},{"from":"w","to":"u","label":"b","style":"dashed"},{"from":"u","to":"w","label":"c"}]}`)
	after := []byte(`{"type":"sequence","actors":[{"id":"u","label":"U"},{"id":"w","label":"W"}],
 "interactions":[{"from":"u","to":"w","label":"a"},{"from":"u","to":"w","label":"c"}]}`)
	in, err := parseDiffInputs(before, after)
	require.NoError(t, err)
	require.Equal(t, "sequence", in.kind)
	u := diff.BuildUnionSequence(in.seqBefore, in.seqAfter)
	th, _ := resolveTheme("default")
	ps := layoutSequenceDiff(u, th, false)
	require.Len(t, ps.Interactions, 3, "the removed message keeps its row")
	for _, a := range ps.Activations {
		assert.NotEqual(t, "u", a.ActorID, "the masked message must not activate u")
	}
}

func TestLayoutFlowDiff_OrdersAsBeforeAndAfterDo(t *testing.T) {
	// Before's row under api: auth, mail, then api->db's dummy. After's:
	// auth, cache, api->db's dummy, queue, with db and worker below. The
	// union keeps mail beside auth and the added nodes where after has
	// them, so db sits right of cache, as in after.
	in, err := parseDiffInputs(example(t, "flow-gateway-v1.json"), example(t, "flow-gateway-v2.json"))
	require.NoError(t, err)
	u := diff.BuildUnion(in.flowBefore, in.flowAfter)
	th, err := resolveTheme("default")
	require.NoError(t, err)
	for _, text := range []bool{false, true} {
		pg, _, err := layoutFlowDiff(context.Background(), u, in.flowBefore, in.flowAfter, th, text)
		require.NoError(t, err)
		x := map[string]float64{}
		for _, n := range pg.Nodes {
			x[n.ID] = n.X
		}
		row := []string{"auth", "mail", "cache", "queue"}
		slices.SortFunc(row, func(a, b string) int { return cmp.Compare(x[a], x[b]) })
		assert.Equal(t, []string{"auth", "mail", "cache", "queue"}, row, "text %v", text)
		assert.Less(t, x["cache"], x["db"], "text %v: db right of cache", text)
		assert.Less(t, x["db"], x["worker"], "text %v: db left of worker", text)
	}
}

func TestRenderDiff_StatusPaintKeepsOnlyFills(t *testing.T) {
	before := []byte(`{"type":"sequence","actors":[{"id":"u","label":"U"},{"id":"db","label":"DB","color":"red"}],
 "interactions":[{"from":"u","to":"db","label":"read"}]}`)
	after := []byte(`{"type":"sequence","actors":[{"id":"u","label":"U"},{"id":"db","label":"DB","color":"red"}],
 "interactions":[{"from":"u","to":"db","label":"read"},{"from":"db","to":"u","label":"rows","style":"dashed"}]}`)
	out, err := RenderDiff(context.Background(), before, after, DiffOptions{})
	require.NoError(t, err)
	s := string(out)
	th, err := resolveTheme("default")
	require.NoError(t, err)
	red := theme.DeriveColors(th.Colors["red"], th.Background, theme.ElementNode)
	assert.Contains(t, s, `<g id="actor-db" class="dimmed">`)
	assert.Contains(t, s, `fill="`+red.Fill+`"`, "the unchanged DB keeps its own fill")
	assert.NotContains(t, s, `stroke="`+red.Stroke+`"`, "and nothing takes its own outline color")
	assert.Contains(t, s, `url(#diago-arrow-added)`)
}

func TestRenderDiff_SVGChangeList(t *testing.T) {
	before := []byte(`{"type":"flow","nodes":[{"id":"a","label":"Gateway"},{"id":"b","label":"Store"},{"id":"c","label":"Mail"}],
 "edges":[{"id":"q","from":"a","to":"b"},{"id":"m","from":"a","to":"c"}]}`)
	after := []byte(`{"type":"flow","nodes":[{"id":"a","label":"Gateway"},{"id":"b","label":"Store","color":"red"},{"id":"d","label":"Metrics"}],
 "edges":[{"id":"q","from":"a","to":"b","style":"dashed"},{"id":"n","from":"a","to":"d"}]}`)
	out, err := RenderDiff(context.Background(), before, after, DiffOptions{})
	require.NoError(t, err)
	s := string(out)
	th, err := resolveTheme("default")
	require.NoError(t, err)
	i := strings.Index(s, `<g id="changes">`)
	require.GreaterOrEqual(t, i, 0)
	list := s[i:]
	for _, want := range []string{
		"added: node Metrics", "added: edge Gateway -&gt; Metrics",
		"removed: node Mail", "removed: edge Gateway -&gt; Mail",
		"changed: node Store: color none → red", "changed: edge Gateway -&gt; Store: style solid → dashed",
	} {
		assert.Contains(t, list, want)
	}
	assert.Contains(t, list, `fill="`+th.Diff.Removed+`"`)

	same, err := RenderDiff(context.Background(), before, before, DiffOptions{})
	require.NoError(t, err)
	assert.NotContains(t, string(same), `id="changes"`, "identical inputs list nothing")
}

// The text diff drops the zero-width runes that open a note's text before
// stamping it, as it does a label's (unmarkedSequence), but a note whose
// text is such runes alone keeps them: its text is what makes it a note.
// The control: a note with letters after its mark loses the mark.
func TestUnmarkedSequence_ANoteOfMarksAloneStaysANote(t *testing.T) {
	const mark = "́"
	spec := []byte(`{"type":"sequence","actors":[{"id":"a","label":"A"}],"interactions":[` +
		`{"note":"` + mark + `","actors":["a"]},{"note":"` + mark + `waits","actors":["a"]}]}`)
	in, err := parseDiffInputs(spec, spec)
	require.NoError(t, err)
	d := unmarkedSequence(diff.BuildUnionSequence(in.seqBefore, in.seqAfter)).Diagram
	assert.Equal(t, mark, d.Interactions[0].Note)
	assert.True(t, d.Interactions[0].IsNote())
	assert.Equal(t, "waits", d.Interactions[1].Note, "the control")
	out, err := RenderDiff(context.Background(), spec, spec, DiffOptions{Format: "text"})
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(out), "╭"), "both notes draw their boxes")
}

// SQ5.2, SQ5.6: in a diff the activation flags are message fields: a
// message whose flag changes is changed, its change line names the field,
// and the union has after's bars. A removed message keeps its row, and its
// flags neither make the union explicit nor open or close a bar: when
// after drops the flagged messages, what stays has the engine's bars; when
// after activates by another message, the removed activation adds no bar.
func TestDiff_ActivationFlags(t *testing.T) {
	const actors = `"actors":[{"id":"u","label":"User"},{"id":"w","label":"Web"}]`
	union := func(t *testing.T, before, after string) diff.UnionSequence {
		t.Helper()
		in, err := parseDiffInputs([]byte(`{"type":"sequence",`+actors+`,"interactions":[`+before+`]}`),
			[]byte(`{"type":"sequence",`+actors+`,"interactions":[`+after+`]}`))
		require.NoError(t, err)
		return diff.BuildUnionSequence(in.seqBefore, in.seqAfter)
	}
	type bar struct {
		actor       string
		depth       int
		top, bottom float64
	}
	th, err := resolveTheme("default")
	require.NoError(t, err)
	// barsOf lays u out in both profiles and calls check with each one's
	// bars, its step Ys and its interaction spacing.
	barsOf := func(t *testing.T, u diff.UnionSequence, check func(bars []bar, y []float64, spacing float64)) {
		t.Helper()
		for _, text := range []bool{false, true} {
			ps := layoutSequenceDiff(u, th, text)
			var bars []bar
			for _, a := range ps.Activations {
				bars = append(bars, bar{a.ActorID, a.Depth, a.Y, a.Y + a.Height})
			}
			var y []float64
			for _, it := range ps.Interactions {
				y = append(y, it.Y)
			}
			spacing := sequenceScreenProfile(th).InteractionSpacingY
			if text {
				spacing = seqlayout.TextProfile().InteractionSpacingY
			}
			check(bars, y, spacing)
		}
	}

	t.Run("a flag change is a change", func(t *testing.T) {
		u := union(t, `{"from":"u","to":"w","label":"login"},{"from":"w","to":"u","label":"ok","style":"dashed"},{"from":"u","to":"w","label":"bye"}`,
			`{"from":"u","to":"w","label":"login","activate":true},{"from":"w","to":"u","label":"ok","style":"dashed","deactivate":true},{"from":"u","to":"w","label":"bye"}`)
		assert.Equal(t, []diff.Status{diff.Changed, diff.Changed, diff.Same}, u.Interactions)
		assert.Equal(t, []string{
			`changed: message User -> Web "login": activate false → true`,
			`changed: message Web -> User "ok": deactivate false → true`,
		}, diff.SequenceLegend(u))
		barsOf(t, u, func(bars []bar, y []float64, _ float64) {
			assert.Equal(t, []bar{{"w", 0, y[0], y[1]}}, bars, "after's explicit bar, and none from the engine")
		})
	})

	t.Run("removed flags make nothing explicit", func(t *testing.T) {
		u := union(t, `{"from":"u","to":"w","label":"login","activate":true},{"from":"w","to":"u","label":"ok","style":"dashed","deactivate":true},{"from":"u","to":"w","label":"logout"}`,
			`{"from":"u","to":"w","label":"logout"}`)
		require.Equal(t, []bool{true, true, false}, u.Removed)
		barsOf(t, u, func(bars []bar, y []float64, spacing float64) {
			assert.Equal(t, []bar{{"w", 0, y[2], y[2] + spacing}}, bars, "the engine's bar, the removed rows kept")
		})
	})

	t.Run("a removed activation opens no bar", func(t *testing.T) {
		u := union(t, `{"from":"u","to":"w","label":"login","activate":true},{"from":"w","to":"u","label":"ok","style":"dashed","deactivate":true}`,
			`{"from":"w","to":"w","label":"boot","activate":true},{"from":"w","to":"u","label":"ok","style":"dashed","deactivate":true}`)
		require.Equal(t, []diff.Status{diff.Removed, diff.Added, diff.Same}, u.Interactions)
		barsOf(t, u, func(bars []bar, y []float64, _ float64) {
			assert.Equal(t, []bar{{"w", 0, y[1], y[2]}}, bars, "only after's bar, not nested in the removed one")
		})
	})
}

// TestLayoutFlowDiff_WrapsEveryNodeAsItsVersionDoes pins S13's Diff and
// S1's Parallel labels in a diff: every union node takes the lines its
// own version's layout gives it, a node the after spec holds the after
// layout's and a removed node the before layout's, though the union's
// merged edges would group it otherwise. In the cascade of "Accept 0?" to
// "Accept 2?", moving d0->d1 to s->d1 gives d1 two in-edges in the union
// alone (both versions wrap it on two lines with its siblings); dropping
// d0->d1 leaves it no sibling in the after spec (one line), where the
// union still chains it (two). In the fan, the removed d1 wraps with d0
// before, while the union, where d0 has a second in-edge, leaves it alone
// on one line.
func TestLayoutFlowDiff_WrapsEveryNodeAsItsVersionDoes(t *testing.T) {
	th, err := resolveTheme("default")
	require.NoError(t, err)
	for _, c := range []struct {
		name, before, after string
		node                string // the node the union alone would wrap otherwise
	}{
		{"an in-edge moved", "diff-parallel-cascade-v1.json", "diff-parallel-cascade-v2.json", "d1"},
		{"an in-edge removed", "diff-parallel-cascade-v1.json", "diff-parallel-cascade-v3.json", "d1"},
		{"a removed node", "diff-parallel-fan-v1.json", "diff-parallel-fan-v2.json", "d1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in, err := parseDiffInputs(example(t, c.before), example(t, c.after))
			require.NoError(t, err)
			ctx := context.Background()
			lines := func(pg *model.PositionedGraph) map[string][]string {
				out := map[string][]string{}
				for _, n := range pg.Nodes {
					out[n.ID] = n.Lines
				}
				return out
			}
			beforePG, err := layoutWith(ctx, *in.flowBefore, th, false, nil)
			require.NoError(t, err)
			afterPG, err := layoutWith(ctx, *in.flowAfter, th, false, nil)
			require.NoError(t, err)
			u := diff.BuildUnion(in.flowBefore, in.flowAfter)
			alone, err := layoutWith(ctx, u.Graph, th, false, nil)
			require.NoError(t, err)
			want := lines(beforePG)
			for id, l := range lines(afterPG) {
				want[id] = l
			}
			require.NotEqual(t, want[c.node], lines(alone)[c.node], "the union alone wraps %s otherwise", c.node)
			pg, _, err := layoutFlowDiff(ctx, u, in.flowBefore, in.flowAfter, th, false)
			require.NoError(t, err)
			assert.Equal(t, want, lines(pg), "every node as its version wraps it")
		})
	}
}
