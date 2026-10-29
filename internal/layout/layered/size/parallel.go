package size

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/oxforge/diago/internal/layout/layered/cycle"
	"github.com/oxforge/diago/internal/layout/layered/lgraph"
	"github.com/oxforge/diago/internal/layoutdbg"
	"github.com/oxforge/diago/internal/model"
)

// parallelGain is S1's Parallel labels ratio, unit-free (S0): a member of
// a parallel group keeps its own line count only when its box there is at
// least this much narrower than at the group's count.
const parallelGain = 0.05

// parallelGroups returns g's parallel groups (S1, Parallel labels), given
// each node's screen label. A candidate is a node whose label compacts,
// with exactly one edge ending at it (flat edges and self-loops counted),
// that edge a forward edge from another node: not flat, and not reversed
// by S2's search over the whole graph's non-flat edges, groups ignored and
// with no previous layout. Two candidates are siblings in one container,
// with one shape and labels of one word count, when their in-edges leave
// the same node or one's leaves the other. A group is the candidates
// siblinghood links, two or more, in declaration order; the groups come
// in their first members' order.
func parallelGroups(g model.Graph, labels []screenLabel) [][]int {
	// no candidate without a compact label: a graph of none, a class
	// diagram's or one of one-word labels, runs no search
	if !slices.ContainsFunc(labels, func(l screenLabel) bool { return l.tried != nil }) {
		return nil
	}
	index := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		index[n.ID] = i
	}
	container := make([]string, len(g.Nodes)) // a node's group, "" for the root
	for _, gr := range g.Groups {
		for _, id := range gr.Contains {
			if i, ok := index[id]; ok {
				container[i] = gr.ID
			}
		}
	}
	ins := make([]int, len(g.Nodes)) // per node: the edges ending at it
	in := make([]int, len(g.Nodes))  // per node: the last of them, an index into g.Edges
	lv := &lgraph.Level{Nodes: make([]lgraph.Node, len(g.Nodes))}
	for i, n := range g.Nodes {
		lv.Nodes[i] = lgraph.Node{ID: n.ID, Shape: n.Shape}
	}
	at := make([]int, len(g.Edges)) // per edge: its index in lv; -1 when flat or not between two nodes
	for e, ed := range g.Edges {
		at[e] = -1
		from, okFrom := index[ed.From]
		to, okTo := index[ed.To]
		if okTo {
			ins[to]++
			in[to] = e
		}
		if ed.Flat || !okFrom || !okTo {
			continue
		}
		at[e] = len(lv.Edges)
		lv.Edges = append(lv.Edges, lgraph.Edge{ID: ed.ID, From: from, To: to})
	}
	back := cycle.Back(lv)
	parent := make([]int, len(g.Nodes)) // per candidate: the node its in-edge leaves; -1 for every other node
	words := make([]int, len(g.Nodes))
	for i, n := range g.Nodes {
		parent[i] = -1
		if labels[i].tried == nil || ins[i] != 1 {
			continue
		}
		e := in[i]
		if at[e] < 0 || back[at[e]] {
			continue
		}
		if p := index[g.Edges[e].From]; p != i {
			parent[i] = p
			words[i] = len(strings.Fields(n.Label))
		}
	}

	root := make([]int, len(g.Nodes))
	for i := range root {
		root[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		if root[x] != x {
			root[x] = find(root[x])
		}
		return root[x]
	}
	join := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra > rb {
			ra, rb = rb, ra
		}
		root[rb] = ra
	}
	type kind struct {
		container string
		shape     model.Shape
		words     int
	}
	kindOf := func(i int) kind { return kind{container[i], g.Nodes[i].Shape, words[i]} }
	type fan struct {
		parent int
		kind   kind
	}
	fans := map[fan]int{} // per fan: its first candidate
	for i := range g.Nodes {
		p := parent[i]
		if p < 0 {
			continue
		}
		k := fan{p, kindOf(i)}
		if f, ok := fans[k]; ok {
			join(f, i)
		} else {
			fans[k] = i
		}
		if parent[p] >= 0 && kindOf(p) == kindOf(i) {
			join(p, i)
		}
	}
	var out [][]int
	slot := make([]int, len(g.Nodes)) // per group root: its index in out, plus one
	for i := range g.Nodes {
		if parent[i] < 0 {
			continue
		}
		r := find(i)
		if slot[r] == 0 {
			out = append(out, nil)
			slot[r] = len(out)
		}
		out[slot[r]-1] = append(out[slot[r]-1], i)
	}
	groups := out[:0]
	for _, members := range out {
		if len(members) > 1 {
			groups = append(groups, members)
		}
	}
	return groups
}

// wrapAlike gives one parallel group one line count (S1, Parallel labels):
// of the counts every member tried, the one whose members' boxes sum to
// the smallest width, a sum within noise per member of a fewer-line
// count's tying and keeping fewer lines. Every member takes that count's
// balanced wrap, unless its own count, the one it keeps alone, gains at
// least parallelGain; members that tried no count in common each keep
// their own. The siblings_wrapped record logs the counts tried in common
// from first_lines on, their sums, the count taken (0 for none) and the
// members that keep their own count where it differs.
func wrapAlike(ctx context.Context, nodes []model.Node, members []int, labels []screenLabel) {
	lo, hi := 0, math.MaxInt
	ids := make([]string, len(members))
	for k, m := range members {
		t := labels[m].tried
		lo = max(lo, t.first)
		hi = min(hi, t.first+len(t.widths)-1)
		ids[k] = nodes[m].ID
	}
	count, best := 0, math.Inf(1)
	sums := []float64{}
	for c := lo; c <= hi; c++ {
		sum := 0.0
		for _, m := range members {
			t := labels[m].tried
			sum += t.widths[c-t.first]
		}
		sums = append(sums, sum)
		if sum < best-noise*float64(len(members)) {
			count, best = c, sum
		}
	}
	kept := []string{}
	for _, m := range members {
		t := labels[m].tried
		if t.first+t.own == count {
			continue
		}
		if count == 0 {
			kept = append(kept, nodes[m].ID)
			continue
		}
		own, there := t.widths[t.own], t.widths[count-t.first]
		if there-own >= parallelGain*there-noise {
			kept = append(kept, nodes[m].ID)
			continue
		}
		labels[m].lines = t.lines[count-t.first]
	}
	layoutdbg.Decision(ctx, "siblings_wrapped",
		"phase", "size", "module", "diago", "spec_ref", "S1",
		"nodes", ids, "first_lines", lo, "sums", sums, "lines", count, "kept", kept)
}

// versioned gives a diff union's compact label the line count its own
// version's layout gives it (S1, Parallel labels in a diff; S13, Diff),
// counts[id], and that count's balanced wrap. A count the label did not
// try, or a node counts does not list, keeps the label's own count. The
// version_wrapped record logs a count that differs from the label's own.
func versioned(ctx context.Context, id string, l *screenLabel, counts map[string]int) {
	t := l.tried
	if t == nil {
		return
	}
	count, ok := counts[id]
	if !ok || count < t.first || count >= t.first+len(t.lines) || count == t.first+t.own {
		return
	}
	l.lines = t.lines[count-t.first]
	layoutdbg.Decision(ctx, "version_wrapped",
		"phase", "size", "module", "diago", "spec_ref", "S1",
		"node", id, "lines", count, "own_lines", t.first+t.own)
}
