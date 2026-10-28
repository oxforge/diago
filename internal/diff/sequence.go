package diff

import (
	"slices"

	"github.com/oxforge/diago/internal/model"
)

// AlignedStep is one row of the union timeline: which before and after
// interaction it comes from (-1 for an absent side) and its status.
type AlignedStep struct {
	Status    Status
	BeforeIdx int
	AfterIdx  int
}

// ActorStatus is one column of the union: an actor id and its status.
type ActorStatus struct {
	ID     string
	Status Status
}

// SeqAlignment is the result of alignSequences: Steps in union order,
// Actors in column order.
type SeqAlignment struct {
	Steps  []AlignedStep
	Actors []ActorStatus
}

// stepKey is what alignSequences pairs two steps on: a message's from and
// to and, in its strong key, its label and style; a note's place and
// actors and, in its strong key, its text (SQ3). note keeps the two kinds
// apart, so a message and a note never pair.
type stepKey struct {
	note bool
	f    [4]string
}

// strongKey is a message's from|to|label|style, or a note's
// note|place|actors|text.
func strongKey(it model.Interaction) stepKey {
	k := weakKey(it)
	if it.IsNote() {
		k.f[3] = it.Note
		return k
	}
	k.f[2], k.f[3] = it.Label, it.Style.String()
	return k
}

// weakKey is a message's from|to, or a note's note|place|actors. A note's
// actors are taken in order of their ids, so a note over two actors keys
// the same whichever the spec names first: its box spans both either way.
func weakKey(it model.Interaction) stepKey {
	if it.IsNote() {
		actors := slices.Sorted(slices.Values(it.Actors))
		k := stepKey{note: true, f: [4]string{0: it.Place.String()}}
		copy(k.f[1:3], actors)
		return k
	}
	return stepKey{f: [4]string{it.From, it.To}}
}

// alignActors takes after's order and splices each removed before actor
// after its nearest surviving left neighbour (consecutive removed actors
// keep before order; none puts it at the front). A surviving actor whose
// label, kind or color differs is changed.
func alignActors(before, after *model.SequenceDiagram) []ActorStatus {
	afterByID := make(map[string]model.Actor, len(after.Actors))
	for _, a := range after.Actors {
		afterByID[a.ID] = a
	}
	beforeByID := make(map[string]model.Actor, len(before.Actors))
	for _, a := range before.Actors {
		beforeByID[a.ID] = a
	}
	// removedAfter[""] holds the removed actors with no surviving left
	// neighbour; removedAfter[id] those spliced after survivor id.
	removedAfter := map[string][]string{}
	lastSurvivor := ""
	for _, a := range before.Actors {
		if _, ok := afterByID[a.ID]; ok {
			lastSurvivor = a.ID
			continue
		}
		removedAfter[lastSurvivor] = append(removedAfter[lastSurvivor], a.ID)
	}
	var out []ActorStatus
	for _, id := range removedAfter[""] {
		out = append(out, ActorStatus{id, Removed})
	}
	for _, a := range after.Actors {
		s := Added
		if o, ok := beforeByID[a.ID]; ok {
			s = Same
			if o.Label != a.Label || o.Kind != a.Kind || o.Color != a.Color {
				s = Changed
			}
		}
		out = append(out, ActorStatus{a.ID, s})
		for _, id := range removedAfter[a.ID] {
			out = append(out, ActorStatus{id, Removed})
		}
	}
	return out
}

// alignSequences aligns two interaction lists by an LCS over the strong key
// (strongKey), then pairs leftovers inside each gap on the weak key
// (weakKey), in order, as changed. Ties prefer the earliest before index.
// A strong pair whose color or activation flags differ is changed too.
func alignSequences(before, after *model.SequenceDiagram) SeqAlignment {
	b, a := before.Interactions, after.Interactions
	n, m := len(b), len(a)
	// dp[i][j] = LCS length of b[i:] and a[j:].
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if strongKey(b[i]) == strongKey(a[j]) {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	// Walk from the front: a strong match is taken greedily. Otherwise the
	// side that keeps the LCS advances; on a tie between advancing sides the
	// before side is consumed first, so the duplicate-key case matches the
	// earliest before index.
	type match struct{ bi, ai int }
	var matches []match
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case strongKey(b[i]) == strongKey(a[j]):
			matches = append(matches, match{i, j})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	matches = append(matches, match{n, m}) // sentinel closes the last gap

	var steps []AlignedStep
	bi, ai := 0, 0
	for _, mt := range matches {
		// Gap: b[bi:mt.bi] and a[ai:mt.ai]. Pair it on the weak key without
		// crossing pairs, then emit both sides in order: before's leftovers,
		// after's, then the pair, for each pair in turn.
		x, y := bi, ai
		for _, p := range gapPairs(b[bi:mt.bi], a[ai:mt.ai]) {
			for ; x < bi+p[0]; x++ {
				steps = append(steps, AlignedStep{Removed, x, -1})
			}
			for ; y < ai+p[1]; y++ {
				steps = append(steps, AlignedStep{Added, -1, y})
			}
			steps = append(steps, AlignedStep{Changed, x, y})
			x, y = x+1, y+1
		}
		for ; x < mt.bi; x++ {
			steps = append(steps, AlignedStep{Removed, x, -1})
		}
		for ; y < mt.ai; y++ {
			steps = append(steps, AlignedStep{Added, -1, y})
		}
		if mt.bi < n {
			s := Same
			if bs, as := b[mt.bi], a[mt.ai]; bs.Color != as.Color || bs.Activate != as.Activate || bs.Deactivate != as.Deactivate {
				s = Changed
			}
			steps = append(steps, AlignedStep{s, mt.bi, mt.ai})
		}
		bi, ai = mt.bi+1, mt.ai+1
	}
	return SeqAlignment{Steps: steps, Actors: alignActors(before, after)}
}

// gapPairs pairs b's and a's items on the weak key by a longest common
// subsequence, so no two pairs cross, preferring the earliest before index
// on a tie. Each pair is an index into b and one into a.
func gapPairs(b, a []model.Interaction) [][2]int {
	n, m := len(b), len(a)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if weakKey(b[i]) == weakKey(a[j]) {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case weakKey(b[i]) == weakKey(a[j]):
			out = append(out, [2]int{i, j})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}
