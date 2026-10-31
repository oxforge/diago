package layered

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
)

// TestArrange_Deterministic is C1 for the stages built so far: 50
// in-process runs of each adversarial graph give byte-identical
// arrangements. Each case aims at a tie-break: equal crossings (S6), the
// chain of an interleaved pair that moves to the other side (S6, of equal
// spans the later), a cascade's "no" branches moved to one side, two
// cascades each kept on its own and a cascade whose moves run out of
// their sweeps (S6, Cascades on one side), a symmetric
// fan (S7 tie batches), cycles entered by
// declaration order (S2), forced side exits (S7), arriving ends giving
// way to a pinned node's exits (S8), a side rail with a self-loop on it,
// nested self-loops, facing side columns of two pinned nodes (S7, S8),
// ports sliding onto the far end of a wire within Span, in-port first
// (S8), isolated nodes placed in declaration order, of equal rooms on the
// earliest row, and riding with their rows (S3, S7), long edges, parallel
// edges, self-loops, record boxes, both profiles and every direction. The
// replayed side exits add no tie-break of their own: that case guards the
// forced reruns of S7's recheck and its second-pass prediction; nor do
// the rooms of side-by-side cascades (S7), a room's fallback to a denial
// given back, or a level whose parts interleave, which S7's packing
// leaves alone, each a case of its own; so is a pinned node's loop beside side
// exits in a neighbor's row, which S7's row test predicts (the first pass).
func TestArrange_Deterministic(t *testing.T) {
	cases := []struct {
		name  string
		specs []string
		dir   model.Direction
		text  bool
	}{
		{"equal crossings", []string{"b", "a", "d", "c", "b->d", "b->c", "a->d", "a->c"}, model.Down, false},
		{"interleaved back edges", []string{"a->b", "b->c", "c->d", "d->e", "d->a", "e->b"}, model.Right, false},
		{"interleaved back edges in text", []string{"a->b", "b->c", "c->d", "d->e", "d->a", "e->b"}, model.Down, true},
		{"symmetric fan", []string{"r->a", "r->b", "r->c", "r->d", "a->e", "d->e"}, model.Down, false},
		{"cycles", []string{"a->b", "b->c", "c->a", "c->d", "d->b", "d->d"}, model.Up, false},
		{"decisions", []string{"m:diamond->a", "m->b", "a->n:circle", "b->n", "n->x", "n->y", "n->z", "z->m"}, model.Down, false},
		{"arrivals giving way", []string{"n0:diamond->n1:diamond", "n1->n0", "n2:diamond->n0", "n0->n2"}, model.Down, false},
		{"a side rail with a self-loop", []string{"m:diamond->a", "m->b", "m->c", "m->m"}, model.Down, false},
		{"nested self-loops", []string{"a->a", "a->a", "a->b", "b->a"}, model.Up, false},
		{"nested self-loops in text", []string{"a->a", "a->a", "a->b", "b->a"}, model.Right, true},
		{"facing side columns", []string{"top:diamond->l:diamond", "top->r:diamond", "l->top", "r->top"}, model.Right, false},
		{"long and parallel edges", []string{"a->b", "b->c", "c->d", "a->d", "a->d", "a->c", "b->d"}, model.Right, false},
		{"sliding ports", []string{"workstation->api", "workstation->api", "api->db:cylinder", "workstation->db"}, model.Down, false},
		{"sliding ports in text", []string{"client->api", "client->api"}, model.Down, true},
		{"isolated nodes", []string{"a->b", "b->c", "d->e", "iso1", "iso2", "iso3"}, model.Down, false},
		{"isolated nodes in text", []string{"a->b", "b->c", "d->e", "iso1", "iso2", "iso3"}, model.Right, true},
		{"text", []string{"start->check:diamond", "check->ok", "check->retry", "retry->start", "ok->ok"}, model.Left, true},
		{"replayed side exits", []string{"n0:diamond", "n1:diamond", "n2:circle", "n4:rounded", "n5",
			"n1->n5", "n0->n2", "n1->n0", "n1->n0", "n1->n2", "n4->n2"}, model.Right, false},
		{"a primary exit beside a back edge", []string{"s->x", "x->m:diamond", "m->main", "m->end", "main->next", "end->x"}, model.Down, false},
		{"a cascade's rooms", []string{"s->a:diamond", "a->b:diamond", "a->ea", "b->c:diamond", "b->eb", "c->ok", "c->ec", "ok->done"}, model.Right, false},
		{"a room giving way to a forcing", []string{"n0->n4", "n1:diamond", "n2:diamond", "n1->n4", "n1->n3", "n2->n4", "n2->n6", "n3->n7", "n6->n8"}, model.Down, false},
		{"a primary given back", []string{"s->m:diamond", "m->mainmainmainmain", "m->endendee", "z->endendee", "mainmainmainmain->next"}, model.Down, false},
		{"rooms side by side", []string{"s->a:diamond", "a->b:diamond", "a->ea", "b->ok", "b->eb", "ok->done",
			"s->c:diamond", "c->d:diamond", "c->ec", "d->ok2", "d->ed", "ok2->done2"}, model.Down, false},
		{"interleaved parts", interleavedParts, model.Down, false},
		{"a cascade on one side", cascadeOfDecisions, model.Down, false},
		{"two cascades on their own sides", twoCascades, model.Right, false},
		{"a cascade beyond its sweep budget", crossedCascade(12), model.Down, false},
		{"a pinned neighbor's loop and side exits", []string{"m:diamond->a", "m->b", "a->a2", "o:diamond->p", "o->q", "o->o"}, model.Down, false},
		{"a pinned node's third self-loop", []string{"m:diamond->m", "m->m", "m->m", "m->a", "a->b", "b->m"}, model.Down, false},
		{"four self-loops on a pinned node in the last layer", []string{"a->m:diamond", "m->m", "m->m", "m->m", "m->m"}, model.Down, false},
		{"self-loops nested beside side exits", []string{"m:diamond->m", "m->m", "m->m", "m->a", "m->b", "a->c", "b->c"}, model.Right, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := graph(t, nil, tc.specs...)
			g.Direction = tc.dir
			cfg := screen()
			if tc.text {
				cfg = TextConfig(tc.dir)
			}
			first := run(t, g, cfg)
			for range 49 {
				require.Equal(t, first, run(t, g, cfg))
			}
		})
	}
}

// crossedCascade is a cascade of n decisions, d0 to d(n-1), whose "no"
// branches end at leaves of their own, x0 to x(n-1), one in three
// declared after the next decision and the others before it, and a side
// chain of boxes, s0, s2 and so on, each feeding a leaf further on, whose
// wires cross the cascade's: with n 12, the cascade moves run out of
// their sweeps with decisions still off their side (S6, Cascades on one
// side).
func crossedCascade(n int) []string {
	var nodes, edges []string
	late := ""
	for i := range n {
		nodes = append(nodes, fmt.Sprintf("d%d:diamond", i))
		if late != "" {
			nodes, late = append(nodes, late), ""
		}
		if x := fmt.Sprintf("x%d", i); i%3 == 1 {
			late = x
		} else {
			nodes = append(nodes, x)
		}
		yes := fmt.Sprintf("d%d->d%d", i, i+1)
		if i == n-1 {
			yes = fmt.Sprintf("d%d->end", i)
		}
		edges = append(edges, yes, fmt.Sprintf("d%d->x%d", i, i))
		if i%2 == 0 {
			edges = append(edges, fmt.Sprintf("s%d->x%d", i, (3*i+5)%n))
			if i > 0 {
				edges = append(edges, fmt.Sprintf("s%d->s%d", i-2, i))
			}
		}
	}
	if late != "" {
		nodes = append(nodes, late)
	}
	return slices.Concat(nodes, []string{"end"}, edges)
}

// TestArrange_DeterministicForcedSideExit is the forced-side-exit case
// TestArrange_Deterministic's comment claims: two exits of a pinned node,
// which place can only satisfy by forcing (the fixture of
// TestArrange_TwoExitsRouteAsLs). It confirms the forcing actually happens
// (a side_exit_forced decision) before checking that the arrangement still
// repeats byte-identically.
func TestArrange_DeterministicForcedSideExit(t *testing.T) {
	g := graph(t, nil, "m:diamond->yes", "m->no")
	cfg := screen()

	ctx, buf := layoutdbgtest.Capture()
	a, err := Arrange(ctx, g, cfg)
	require.NoError(t, err)

	forced := 0
	for _, entry := range layoutdbgtest.Records(t, buf) {
		if entry["decision"] == "side_exit_forced" {
			forced++
		}
	}
	require.Greater(t, forced, 0, "the fixture must actually force a side exit")

	first, err := json.Marshal(a)
	require.NoError(t, err)
	for range 49 {
		require.Equal(t, string(first), run(t, g, cfg))
	}
}

// TestArrange_DeterministicRecordBoxes is the record-box case
// TestArrange_Deterministic's comment claims: an inheritance pair whose
// record boxes are never equalized (TestArrange_Classes), repeated
// byte-identically.
func TestArrange_DeterministicRecordBoxes(t *testing.T) {
	g := model.Graph{Direction: model.Down,
		Nodes: []model.Node{
			{ID: "animal", Label: "Animal", Members: &model.Members{Methods: []model.Member{{Visibility: "+", Text: "speak(): string"}}}},
			{ID: "dog", Label: "Dog", Members: &model.Members{}},
			{ID: "cat", Label: "Cat", Members: &model.Members{Attributes: []model.Member{{Text: "lives: int"}}}},
		},
		Edges: []model.Edge{
			{ID: "dog->animal#0", From: "animal", To: "dog", Relation: model.RelationInheritance},
			{ID: "cat->animal#0", From: "animal", To: "cat", Relation: model.RelationInheritance},
		},
	}
	cfg := screen()
	first := run(t, g, cfg)
	for range 49 {
		require.Equal(t, first, run(t, g, cfg))
	}
}

// TestArrange_DeterministicCorridorSeats is C1 for S5's Corridor seats:
// columns keyed at a parent's position (r -> t's two, at b's, t having
// three parents), tied with each other (both at b's), and a column keyed
// between two parents (r -> s's). It confirms the three seats happen (a
// corridor_seated decision each) before checking that the arrangement
// repeats byte-identically, 50 times, under DOWN and RIGHT.
func TestArrange_DeterministicCorridorSeats(t *testing.T) {
	g := graph(t, nil, "r->x", "r->a", "r->b", "r->c", "a->t", "b->t", "c->t", "r->t", "r->t", "a->s", "b->s", "r->s")
	ctx, buf := layoutdbgtest.Capture()
	_, err := Arrange(ctx, g, screen())
	require.NoError(t, err)
	var seated []string
	for _, entry := range layoutdbgtest.Records(t, buf) {
		if entry["decision"] == "corridor_seated" {
			id, _ := entry["dummy"].(string)
			seated = append(seated, id)
		}
	}
	require.Equal(t, []string{"r->t#0@1", "r->t#1@1", "r->s#0@1"}, seated, "the fixture must seat its three columns")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		g.Direction = dir
		first := run(t, g, screen())
		for range 49 {
			require.Equal(t, first, run(t, g, screen()))
		}
	}
}

// TestArrange_DeterministicPackedParts is C1 for S7's Packing: a level of
// four parts, numbered by their first vertex in layer order, that close up
// toward its weighted center: o's part, which act 1 drifts, c->d, e->f and
// an isolated node. It confirms the packing moves parts (a parts_packed
// decision) before checking that the arrangement repeats byte-identically,
// 50 times, under DOWN and RIGHT, in both profiles.
func TestArrange_DeterministicPackedParts(t *testing.T) {
	g := graph(t, nil, "o->p", "p->q", "o->q", "c->d", "e->f", "iso")
	ctx, buf := layoutdbgtest.Capture()
	_, err := Arrange(ctx, g, screen())
	require.NoError(t, err)
	moved := 0.0
	for _, entry := range layoutdbgtest.Records(t, buf) {
		if entry["decision"] == "parts_packed" {
			n, _ := entry["moved"].(float64)
			moved += n
		}
	}
	require.Positive(t, moved, "the fixture must pack its parts")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			first := run(t, g, cfg)
			for range 49 {
				require.Equal(t, first, run(t, g, cfg))
			}
		}
	}
}

// TestLayout_DeterministicFaceLinks is C1 for S7's Face links, which move
// back edges' dummies onto their ports in edge order: log->parse's dummy,
// which its face link moves, and edit->draft beside two more back edges,
// edit->start out of the same node and done->draft into the same one, whose
// face links find one another's dummies in the way. It confirms both a
// moved face link and one a neighbor holds (face_linked decisions, the
// held one naming its blocking vertex) before checking that
// the layout repeats byte-identically, 50 times, under DOWN and RIGHT, in
// both profiles.
func TestLayout_DeterministicFaceLinks(t *testing.T) {
	var graphs []model.Graph
	for _, file := range []string{"testdata/back-edge-from-a-branch-beside-a-loop.json", "testdata/back-edge-from-a-branch.json"} {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		graphs = append(graphs, *g)
	}
	graphs[1].Edges = append(graphs[1].Edges,
		model.Edge{ID: "edit->start#0", From: "edit", To: "start"}, model.Edge{ID: "done->draft#0", From: "done", To: "draft"})
	moved, held := 0, 0
	for _, g := range graphs {
		ctx, buf := layoutdbgtest.Capture()
		_, err := Layout(ctx, g, screen(), nil)
		require.NoError(t, err)
		for _, entry := range layoutdbgtest.Records(t, buf) {
			if entry["decision"] != "face_linked" {
				continue
			}
			if entry["moved"] == true {
				moved++
			}
			if entry["blocking"] != "" {
				held++
			}
		}
	}
	require.Positive(t, moved, "the fixtures must move a back edge's dummies")
	require.Positive(t, held, "and hold one, a neighbor in the way")
	for _, g := range graphs {
		for _, dir := range []model.Direction{model.Down, model.Right} {
			for _, text := range []bool{false, true} {
				g.Direction = dir
				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				first := runLayout(t, g, cfg)
				for range 49 {
					require.Equal(t, first, runLayout(t, g, cfg))
				}
			}
		}
	}
}

// dependencyGraph is the dependency-graph example in direction dir:
// under RIGHT, at dependencyConfig's node font, S8's give-way moves pkg-0a's
// exit to pkg-1b past its exit to pkg-1f, and the face's ports then take
// their positions in their order.
func dependencyGraph(t *testing.T, dir model.Direction) model.Graph {
	g := graph(t, map[string]string{
		"l0n0": "pkg-0a", "l0n1": "pkg-0b", "l0n2": "pkg-0c", "l0n3": "pkg-0d", "l1n0": "pkg-1a", "l1n1": "pkg-1b",
		"l1n2": "pkg-1c", "l1n3": "pkg-1d", "l1n4": "pkg-1e", "l1n5": "pkg-1f", "l2n0": "pkg-2a", "l2n1": "pkg-2b",
		"l2n2": "pkg-2c", "l2n3": "pkg-2d", "l2n4": "pkg-2e", "l2n5": "pkg-2f", "l3n0": "pkg-3a", "l3n1": "pkg-3b",
		"l3n2": "pkg-3c", "l3n3": "pkg-3d",
	},
		"l0n0", "l0n1", "l0n2", "l0n3", "l1n0", "l1n1", "l1n2", "l1n3", "l1n4", "l1n5",
		"l2n0", "l2n1", "l2n2", "l2n3", "l2n4", "l2n5", "l3n0", "l3n1", "l3n2", "l3n3",
		"l0n0->l1n0", "l0n0->l1n1", "l0n3->l1n2", "l0n2->l1n3", "l0n2->l1n4", "l0n1->l1n5", "l0n0->l1n5",
		"l0n1->l1n1", "l0n2->l1n2", "l0n3->l1n1", "l1n3->l2n0", "l1n5->l2n1", "l1n4->l2n2", "l1n0->l2n3",
		"l1n1->l2n4", "l1n2->l2n5", "l1n0->l2n1", "l1n0->l2n2", "l1n1->l2n5", "l1n1->l3n3", "l1n2->l2n1",
		"l1n2->l2n4", "l1n3->l2n4", "l2n5->l3n0", "l2n3->l3n1", "l2n4->l3n2", "l2n2->l3n3", "l2n1->l3n1",
		"l2n1->l3n2", "l2n2->l3n2", "l2n5->l3n1")
	g.Direction = dir
	return g
}

// dependencyConfig is the screen profile with an 18 px node font, at which
// dependencyGraph's one-line boxes stand 47.4 px tall across the flow
// under RIGHT and pkg-0a's exit to pkg-1b gives way past its exit to
// pkg-1f; at 14 px, 42.2 px boxes, no port gives way past another.
func dependencyConfig() Config {
	cfg := screen()
	cfg.Size.NodeFont.Size = 18
	return cfg
}

// TestArrange_DeterministicPortOrder is C1 for S8's port give-way: a spot
// that passes no other end of the node wins over an earlier one that
// does, in the order the spots are tried, and when every clear spot
// passes one, the face's ports share out their positions in the order
// they held, ties by edge order (dependency-graph). It confirms that
// a face is reordered (a port_gave_way decision) before checking that
// the arrangement repeats byte-identically, 50 times, under RIGHT and
// DOWN, in both profiles.
func TestArrange_DeterministicPortOrder(t *testing.T) {
	ctx, buf := layoutdbgtest.Capture()
	_, err := Arrange(ctx, dependencyGraph(t, model.Right), dependencyConfig())
	require.NoError(t, err)
	reordered := 0.0
	for _, entry := range layoutdbgtest.Records(t, buf) {
		if entry["decision"] == "port_gave_way" {
			n, _ := entry["reordered"].(float64)
			reordered += n
		}
	}
	require.Positive(t, reordered, "the fixture must reorder a face")
	for _, dir := range []model.Direction{model.Right, model.Down} {
		for _, text := range []bool{false, true} {
			g := dependencyGraph(t, dir)
			cfg := dependencyConfig()
			if text {
				cfg = TextConfig(dir)
			}
			first := run(t, g, cfg)
			for range 49 {
				require.Equal(t, first, run(t, g, cfg))
			}
		}
	}
}

// TestArrange_DeterministicLoops is C1 for S6's Loops kept together: the
// loop transposition's swaps, in layer and pair order, and its side-aware
// count, sides held in edge order (flow-loop, where End leaves the loop,
// and ml-training, whose two-cycle beside a longer loop has the
// side-aware count keep a swap out). It confirms the transposition swaps
// (a loops_kept decision) before checking that the arrangement repeats
// byte-identically, 50 times, under DOWN and RIGHT, in both profiles.
func TestArrange_DeterministicLoops(t *testing.T) {
	cases := []model.Graph{
		flowLoop(model.Down),
		graph(t, nil, "raw->split", "split->feat", "feat->train", "train->tune", "tune->train", "train->eval",
			"eval->good:diamond", "good->reg", "good->feat", "reg->deploy", "deploy->monitor", "monitor->retrain",
			"retrain->train", "eval->report"),
	}
	ctx, buf := layoutdbgtest.Capture()
	_, err := Arrange(ctx, cases[0], screen())
	require.NoError(t, err)
	kept := 0
	for _, entry := range layoutdbgtest.Records(t, buf) {
		if entry["decision"] == "loops_kept" {
			kept++
		}
	}
	require.Positive(t, kept, "the fixture must swap in the loop transposition")
	for _, g := range cases {
		for _, dir := range []model.Direction{model.Down, model.Right} {
			for _, text := range []bool{false, true} {
				g.Direction = dir
				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				first := run(t, g, cfg)
				for range 49 {
					require.Equal(t, first, run(t, g, cfg))
				}
			}
		}
	}
}

// TestLayout_Deterministic is C1 for the whole engine: 50 in-process runs
// of each adversarial graph give byte-identical positioned graphs. On top
// of TestArrange_Deterministic's tie-breaks, each case aims at one of S8,
// S10 and S11's: side attachments and the replayed second pass, lane
// packing with a released cycle, rails into one in-vertex, wires that
// join the trunk of a pinned in-vertex, in edge order (a side exit's
// stops moving onto it, a port and a side column staying on it, side
// rails moving out onto it, one with an end that goes elsewhere), a near
// jog that keeps off its trunk's rail for a lane of its own, two text
// wires that swap columns, one of whose stops moves off the column they
// share, two parallel wires that nearly swap columns, one of whose stops
// moves off the column it faces where no lane cycle follows, ports that
// no step clears taking a spot exactly beside other ports or passing one
// that would leave a jog under Q2's floor (TestLayout_DeterministicRefusals
// reaches the moves and spots a lane cycle refuses), self-loops on a rect
// and on a diamond, labels competing for one spot, cardinalities and
// adornments, crossings, the text adapter with nodes
// grown for their ports, text labels snapped to whole cells and tested
// against the cells drawn on an axis the frame turns over, labels
// sliding along their routes, labelled self-loops nested on a face and on
// a diamond whose exits hold both side vertices, whose ladders take S10's
// paths for nested loops (the box around a loop nested inside, each
// loop's mouth, the slide past shared stretches), and every direction.
func TestLayout_Deterministic(t *testing.T) {
	cases := []struct {
		name  string
		specs []string
		dir   model.Direction
		text  bool
	}{
		{"back edges on both kinds of node", []string{"s->d:diamond", "d->a", "d->b", "a->s", "b->d", "top->bot", "bot->top"}, model.Down, false},
		{"lanes with a released cycle", []string{"a->d", "a->e", "a->f", "b->d", "b->e", "b->f", "c->d", "c->e", "c->f"}, model.Up, false},
		{"rails and self-loops", []string{"a->m:diamond", "b->m", "c->m", "m->m", "m->x", "x->x"}, model.Right, false},
		{"a side exit joining a trunk", []string{"n0", "n2:diamond", "n3", "n4:diamond", "n6:diamond", "n7", "n8", "n9",
			"n0->n4", "n2->n3", "n2->n6", "n3->n9", "n4->n6", "n6->n7", "n6->n8", "n7->n9", "n8->n9"}, model.Down, false},
		{"a port over a trunk", []string{"n0:diamond", "n1", "n2:diamond", "n3:diamond", "n0->n3", "n1->n3", "n2->n3"}, model.Right, false},
		{"a side column over a trunk", []string{"n0:diamond", "n1:diamond", "n2:diamond", "n3", "n4",
			"n0->n1", "n0->n2", "n1->n2", "n1->n3", "n2->n4", "n2->n3", "n3->n4"}, model.Up, false},
		{"labels in one spot", []string{"a->b", "a->b", "a->b", "b->c", "a->c"}, model.Left, false},
		{"text", []string{"start->check:diamond", "check->ok", "check->retry", "retry->start", "ok->ok", "check->check"}, model.Down, true},
		{"text sideways", []string{"a->b", "a->c", "b->d", "c->d", "d->a", "a->d"}, model.Left, true},
		{"side rails joining their trunks", []string{"n0:circle", "n1:diamond", "n2:circle", "n3:diamond",
			"n3->n2", "n3->n1", "n3->n1", "n3->n2"}, model.Right, false},
		{"a side rail with an end elsewhere joining a trunk", []string{"n0", "n1:parallelogram", "n2:circle", "n3:circle", "n4:diamond", "n5:diamond", "n6:circle",
			"n1->n3", "n5->n0", "n5->n2", "n5->n0", "n3->n2", "n4->n2", "n5->n6", "n0->n1", "n5->n2", "n5->n3", "n0->n1", "n2->n1"}, model.Left, false},
		{"a near jog off its trunk's rail", []string{"n0:circle", "n1:diamond", "n2:circle", "n3:diamond",
			"n0->n3", "n3->n0", "n1->n0", "n1->n0", "n2->n3", "n2->n1"}, model.Up, false},
		{"text wires that swap columns", []string{"n5->n3", "n4->n3", "n4->n2", "n2->n3", "n4->n5", "n3->n4", "n1->n2", "n1->n4"}, model.Down, true},
		{"parallel wires that nearly swap columns", []string{"n0:cylinder", "n2:diamond", "n3:circle", "n3->n2", "n2->n3", "n2->n0", "n3->n2", "n2->n3"}, model.Right, false},
		{"ports that take a spot beside others or refuse one", []string{"n0", "n1", "n2:diamond", "n3:diamond", "n4:diamond", "n5:diamond",
			"n0->n3", "n1->n3", "n0->n2", "n1->n2", "n1->n2", "n1->n4", "n1->n4", "n0->n4", "n0->n5", "n1->n5"}, model.Right, false},
		{"text faces grown for their ports", []string{"h->a", "h->b", "h->c", "h->d", "h->e", "h->f", "a->z", "b->z", "c->z", "d->z"}, model.Right, true},
		{"text labels on turned cells", []string{"a->b", "a->c", "a->d", "b->e", "c->e", "d->e", "a->e"}, model.Up, true},
		{"labels sliding past their turns", []string{"gw->users", "gw->orders", "gw->billing", "gw->search"}, model.Right, false},
		{"text labels sliding past their turns", []string{"gw->users", "gw->orders", "gw->billing", "gw->search"}, model.Left, true},
		{"labelled self-loops nested on a face", []string{"a->a", "a->a", "a->a", "a->b"}, model.Right, false},
		{"labelled self-loops nested on a face in text", []string{"a->a", "a->a", "a->a", "a->b"}, model.Down, true},
		{"labelled self-loops nested on a diamond", []string{"m:diamond->m", "m->m", "m->m", "m->a", "m->b", "a->c", "b->c"}, model.Down, false},
		{"labelled self-loops nested on a diamond in text", []string{"m:diamond->m", "m->m", "m->m", "m->a", "m->b", "a->c", "b->c"}, model.Left, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := graph(t, nil, tc.specs...)
			g.Direction = tc.dir
			for i := range g.Edges {
				g.Edges[i].Label = "label"
			}
			cfg := screen()
			if tc.text {
				cfg = TextConfig(tc.dir)
			}
			first := runLayout(t, g, cfg)
			for range 49 {
				require.Equal(t, first, runLayout(t, g, cfg))
			}
		})
	}
}

// TestLayout_DeterministicCycleRelease is C1 for S8's lanes where a
// cycle's release that accepts verticals side by side tries the other
// units of its tier: the text layout of terminalsAColumnOff under DOWN,
// whose cycle releases a unit instead of the first pick (instead_of), the
// candidates compared by their counts, then taken in order, laid out 50
// times.
func TestLayout_DeterministicCycleRelease(t *testing.T) {
	g := terminalsAColumnOff(t, model.Down)
	ctx, buf := layoutdbgtest.Capture()
	_, err := Layout(ctx, g, TextConfig(model.Down), nil)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(layoutdbgtest.Records(t, buf), func(r map[string]any) bool {
		return r["decision"] == "lane_cycle_released" && r["instead_of"] != nil
	}), "the fixture must release another unit than the first pick")
	first := runLayout(t, g, TextConfig(model.Down))
	for range 49 {
		require.Equal(t, first, runLayout(t, g, TextConfig(model.Down)))
	}
}

// TestLayout_DeterministicOwnFallback is C1 for S10's fallback by
// ownership, where no spot of a ladder is clear: on screen under DOWN,
// testdata/labels-crowded-around-a-gateway.json, one of whose labels takes
// the first of the least overlap among the spots it reads as its own over
// wires alone and another, with none, the first of the least overlap of
// all; in text under DOWN, three nodes with a labelled self-loop (the
// labelled probe's seed 141 with its groups dropped), whose loop's label takes a
// spot of its own wire; and in text under DOWN three groups nested in
// each other (the labelled probe's seed 363), where one label finds no
// clear spot inside its home group and the ladder runs again without it
// (homeless) to a spot of its own wire. Each is laid out 50 times.
func TestLayout_DeterministicOwnFallback(t *testing.T) {
	loop := graph(t, nil, "n0:rounded", "n1:parallelogram", "n2:cylinder", "n2->n2", "n1->n0", "n2->n1", "n2->n0", "n1->n2")
	nested := grouped(graph(t, nil, "n0:diamond", "n1:parallelogram", "n2:hexagon", "n3", "n2->n1", "n1->n3", "n1->n2", "n3->n0", "n2->n3"),
		model.Group{ID: "g0", Label: "G0", Contains: []string{"n0"}, Children: []string{"g1"}},
		model.Group{ID: "g1", Label: "G1", Contains: []string{"n1"}, Children: []string{"g2"}},
		model.Group{ID: "g2", Label: "G2", Contains: []string{"n2"}})
	labelled := func(g model.Graph, labels ...string) model.Graph {
		for i, l := range labels {
			g.Edges[i].Label = l
		}
		return g
	}
	for _, tc := range []struct {
		name     string
		g        model.Graph
		text     bool
		owns     []bool // the own values the fixture's label_unresolved records must hold
		homeless bool   // and whether one of them must run the ladder again without its home group
	}{
		{"labels crowded around a gateway", hemmedGraph(t, "testdata/labels-crowded-around-a-gateway.json", schema.ParseFlow, "", "", model.Down), false, []bool{true, false}, false},
		{"a self-loop in text", labelled(loop, "retry later", "write", "ack", "publish", "result sync state"), true, []bool{true}, false},
		{"nested groups in text", labelled(nested, "write", "ack", "read HTTPS write", "HTTPS sync state", "subscribe"), true, []bool{true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.g
			g.Direction = model.Down
			cfg := screen()
			if tc.text {
				cfg = TextConfig(model.Down)
			}
			ctx, buf := layoutdbgtest.Capture()
			_, err := Layout(ctx, g, cfg, nil)
			require.NoError(t, err)
			records := layoutdbgtest.Records(t, buf)
			for _, own := range tc.owns {
				require.True(t, slices.ContainsFunc(records, func(r map[string]any) bool {
					return r["decision"] == "label_unresolved" && r["own"] == own && (r["homeless"] == true) == tc.homeless
				}), "the fixture must fall back with own %v, homeless %v", own, tc.homeless)
			}
			first := runLayout(t, g, cfg)
			for range 49 {
				require.Equal(t, first, runLayout(t, g, cfg))
			}
		})
	}
}

// TestLayout_DeterministicRefusals is C1 for S8's ports and lanes where a
// move is refused for the lane cycle it would release and the next is
// tried: the probe's congruent seed 52 under RIGHT, remade small, a group
// and its copy fed by src, where a near swap refuses its first move and a
// port refuses a spot beside other ends, laid out 50 times.
func TestLayout_DeterministicRefusals(t *testing.T) {
	g := graph(t, map[string]string{"n0_c0": "n0", "n5_c0": "n5", "n0_c1": "n0", "n5_c1": "n5"},
		"n0:circle", "n2:rounded", "n3:cylinder", "n4:rounded", "n5:circle", "n6:rounded", "n7:cylinder", "n8:circle", "src",
		"n0_c0:circle", "n5_c0:circle", "n0_c1:circle", "n5_c1:circle",
		"n4->n2", "n0->n7", "n6->n7", "n3->n2", "n0->n4", "n3->n6", "n4->n5",
		"n0_c0->n8", "n0_c0->n7", "n0_c0->n4", "n4->n5_c0", "n0_c1->n8", "n0_c1->n7", "n0_c1->n4", "n4->n5_c1", "src->n0_c1")
	for i, id := range []string{"n4->n2#0", "n0->n7#0", "n6->n7#0", "n3->n2#0", "n0->n4#0", "n3->n6#0", "n4->n5#0",
		"n0->n8#0_c0", "n0->n7#0_c0", "n0->n4#0_c0", "n4->n5#0_c0", "n0->n8#0_c1", "n0->n7#0_c1", "n0->n4#0_c1", "n4->n5#0_c1", "src->n0_c1"} {
		g.Edges[i].ID = id
	}
	g = grouped(g, model.Group{ID: "g0", Label: "G0", Contains: []string{"n2", "n3", "n8"}, Children: []string{"g1", "g1_c1"}},
		model.Group{ID: "g1", Label: "g1", Contains: []string{"n0", "n5"}},
		model.Group{ID: "g2", Label: "G2", Contains: []string{"n4", "n7"}},
		model.Group{ID: "g1_c1", Label: "g1_c1", Contains: []string{"n0_c1", "n5_c1"}})
	g.Direction = model.Right
	ctx, buf := layoutdbgtest.Capture()
	_, err := Layout(ctx, g, screen(), nil)
	require.NoError(t, err)
	recs := layoutdbgtest.Records(t, buf)
	require.True(t, slices.ContainsFunc(recs, func(r map[string]any) bool {
		return r["decision"] == "columns_swapped" && r["near"] == true && r["refused"].(float64) > 0
	}), "the fixture must refuse a near swap's move")
	require.True(t, slices.ContainsFunc(recs, func(r map[string]any) bool {
		return r["decision"] == "port_gave_way" && r["refused"].(float64) > 0
	}), "the fixture must refuse a spot beside")
	first := runLayout(t, g, screen())
	for range 49 {
		require.Equal(t, first, runLayout(t, g, screen()))
	}
}

// TestLayout_DeterministicGapPreference is C1 for S8's lanes where both
// orders of a pair run two verticals side by side and the sort takes the
// farther one ahead of the first in edge order: hemmedSwap without n4,
// anchored on the whole graph's layout, under DOWN, laid out 50 times. A
// cycle of preferences, where the sort falls back on the first unit, is
// packed 50 times by TestPack_APreferenceCycleTakesTheFirstUnit (route):
// no probe layout reaches one.
func TestLayout_DeterministicGapPreference(t *testing.T) {
	whole, err := Layout(context.Background(), hemmedSwap(t, model.Down), screen(), nil)
	require.NoError(t, err)
	g := without(hemmedSwap(t, model.Down), "n4")
	ctx, buf := layoutdbgtest.Capture()
	_, err = Layout(ctx, g, screen(), whole.LayoutHints)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(layoutdbgtest.Records(t, buf), func(r map[string]any) bool {
		return r["decision"] == "lane_gap_preferred" && r["kept"] == true && slices.Equal(strs(r["below"]), []string{"n5->n7#0"})
	}), "the fixture must take the farther order ahead of the first in edge order")
	run := func() string {
		pg, err := Layout(context.Background(), g, screen(), whole.LayoutHints)
		require.NoError(t, err)
		out, err := json.Marshal(pg)
		require.NoError(t, err)
		return string(out)
	}
	first := run()
	for range 49 {
		require.Equal(t, first, run())
	}
}

// TestLayout_DeterministicCompactLabels is C1 for S1's Compact labels:
// labels whose balanced splits tie on their widest line ("go go go" on two
// lines), whose line counts tie on their box ("a b" on a circle's and a
// hexagon's MinW) and that compact onto two lines, laid out 50 times.
func TestLayout_DeterministicCompactLabels(t *testing.T) {
	g := graph(t, map[string]string{"d": "Metrics healthy?", "h": "Redis Cache", "c": "go go go", "t": "a b", "u": "a b"},
		"d:diamond->h:hexagon", "d->c:circle", "h->t:circle", "c->u:hexagon", "t->d")
	pg, err := Layout(context.Background(), g, screen(), nil)
	require.NoError(t, err)
	lines := map[string][]string{}
	for _, n := range pg.Nodes {
		lines[n.ID] = n.Lines
	}
	require.Equal(t, map[string][]string{"d": {"Metrics", "healthy?"}, "h": {"Redis", "Cache"}, "c": {"go go", "go"}, "t": nil, "u": nil},
		lines, "the fixture must compact and tie")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		g.Direction = dir
		first := runLayout(t, g, screen())
		for range 49 {
			require.Equal(t, first, runLayout(t, g, screen()))
		}
	}
}

// TestLayout_DeterministicParallelLabels is C1 for S1's Parallel labels:
// a cascade of "Accept 0?" to "Accept 2?", which wraps alike on two
// lines, and a fan of two circles labelled "a b", whose counts tie on
// MinW and so on their sum, keeping one line, laid out 50 times.
func TestLayout_DeterministicParallelLabels(t *testing.T) {
	g := graph(t, map[string]string{"d0": "Accept 0?", "d1": "Accept 1?", "d2": "Accept 2?", "c1": "a b", "c2": "a b"},
		"s->d0:diamond", "d0->d1:diamond", "d1->d2:diamond", "d0->p", "p->c1:circle", "p->c2:circle", "d2->ok")
	ctx, buf := layoutdbgtest.Capture()
	pg, err := Layout(ctx, g, screen(), nil)
	require.NoError(t, err)
	lines := map[string][]string{}
	for _, n := range pg.Nodes {
		if n.Lines != nil || n.Shape != model.ShapeRect {
			lines[n.ID] = n.Lines
		}
	}
	require.Equal(t, map[string][]string{"d0": {"Accept", "0?"}, "d1": {"Accept", "1?"}, "d2": {"Accept", "2?"}, "c1": nil, "c2": nil},
		lines, "the fixture must wrap alike and tie")
	groups := 0
	for _, rec := range layoutdbgtest.Records(t, buf) {
		if rec["decision"] == "siblings_wrapped" {
			groups++
		}
	}
	require.Equal(t, 2, groups, "the cascade and the fan")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		g.Direction = dir
		first := runLayout(t, g, screen())
		for range 49 {
			require.Equal(t, first, runLayout(t, g, screen()))
		}
	}
}

// TestLayout_DeterministicClassDiagram is C1 for record boxes,
// adornments and cardinalities, among them a cardinality that follows its
// route around a turn (S10) under RIGHT.
func TestLayout_DeterministicClassDiagram(t *testing.T) {
	g := model.Graph{Direction: model.Down, Legend: &model.Legend{},
		Nodes: []model.Node{
			{ID: "animal", Label: "Animal", Members: &model.Members{Methods: []model.Member{{Visibility: "+", Text: "speak(): string"}}}},
			{ID: "dog", Label: "Dog", Members: &model.Members{}},
			{ID: "owner", Label: "Owner", Members: &model.Members{}},
		},
		Edges: []model.Edge{
			{ID: "dog->animal#0", From: "animal", To: "dog", Relation: model.RelationInheritance},
			{ID: "owner->dog#0", From: "owner", To: "dog", Relation: model.RelationComposition, Label: "owns", FromCard: "1", ToCard: "*"},
			{ID: "dog->owner#0", From: "dog", To: "owner", Relation: model.RelationAssociation, FromCard: "0..*", ToCard: "1"},
		},
	}
	for _, cfg := range []Config{screen(), TextConfig(model.Down)} {
		first := runLayout(t, g, cfg)
		for range 49 {
			require.Equal(t, first, runLayout(t, g, cfg))
		}
	}
	crowd := model.Graph{Direction: model.Right,
		Nodes: []model.Node{
			{ID: "truck", Label: "Truck", Members: &model.Members{Attributes: []model.Member{{Visibility: "-", Text: "payload: t"}}}},
			{ID: "chargeable", Label: "Chargeable", Members: &model.Members{}},
			{ID: "fleet", Label: "Fleet", Members: &model.Members{Attributes: []model.Member{{Visibility: "-", Text: "name: string"}}}},
			{ID: "depot", Label: "Depot", Members: &model.Members{}},
		},
		Edges: []model.Edge{
			{ID: "truck->chargeable#0", From: "chargeable", To: "truck", Relation: model.RelationRealization},
			{ID: "fleet->truck#0", From: "fleet", To: "truck", Relation: model.RelationComposition, FromCard: "1", ToCard: "1..*"},
			{ID: "depot->truck#0", From: "depot", To: "truck", Relation: model.RelationAggregation, ToCard: "0..*"},
		},
	}
	for _, cfg := range []Config{screen(), TextConfig(model.Right)} {
		first := runLayout(t, crowd, cfg)
		for range 49 {
			require.Equal(t, first, runLayout(t, crowd, cfg))
		}
	}
}

func runLayout(t *testing.T, g model.Graph, cfg Config) string {
	t.Helper()
	pg, err := Layout(context.Background(), g, cfg, nil)
	require.NoError(t, err)
	out, err := json.Marshal(pg)
	require.NoError(t, err)
	return string(out)
}

func run(t *testing.T, g model.Graph, cfg Config) string {
	t.Helper()
	a, err := Arrange(context.Background(), g, cfg)
	require.NoError(t, err)
	out, err := json.Marshal(a)
	require.NoError(t, err)
	return string(out)
}

// TestLayout_DeterministicGroups is C1 for S9: 50 in-process runs of each
// nested graph give byte-identical positioned graphs. Each case aims at a
// nest tie-break: sibling groups whose seed keys tie (bands, S6), wires
// through two borders, back edges out of a group, parallel edges into one
// group (a bundle on its anchors, S8), wires into a group whose node's
// ports slide onto their terminals (S8), a group stretched in its row
// (S4), a title off its left slot (S10), an edgeless node riding with its
// row (S3, S7), labels kept off a frame or across it at their ring's end
// (S10), and both profiles.
func TestLayout_DeterministicGroups(t *testing.T) {
	cases := []struct {
		name   string
		specs  []string
		groups []model.Group
		dir    model.Direction
		text   bool
	}{
		{"sibling groups", []string{"gw->cat", "gw->cart", "gw->ord", "ord->pay", "pay->stripe", "cat->pg", "ord->pg", "cart->redis"},
			[]model.Group{{ID: "svc", Label: "Services", Contains: []string{"cat", "cart", "ord", "pay"}}, {ID: "data", Label: "Data", Contains: []string{"pg", "redis"}}}, model.Down, false},
		{"two borders and a back edge", []string{"x->a", "a->b", "b->y", "y->a", "x->y"},
			[]model.Group{{ID: "outer", Label: "Outer", Contains: []string{"y"}, Children: []string{"inner"}}, {ID: "inner", Contains: []string{"a", "b"}}}, model.Right, false},
		{"ports sliding onto terminals", []string{"p->db:cylinder", "q->db"},
			[]model.Group{{ID: "data", Label: "Data", Contains: []string{"db"}}}, model.Right, false},
		{"a bundle and a stretched group", []string{"p->a", "p->b", "p->c", "c->d"},
			[]model.Group{{ID: "g", Contains: []string{"a", "b"}}, {ID: "h", Contains: []string{"c", "d"}}}, model.Up, false},
		{"text", []string{"x->a", "a->b", "b->y", "y->a", "x->y", "b->b"},
			[]model.Group{{ID: "outer", Label: "Outer", Contains: []string{"y"}, Children: []string{"inner"}}, {ID: "inner", Label: "In", Contains: []string{"a", "b"}}}, model.Left, true},
		{"a title in its right slot", []string{"x->a", "b"},
			[]model.Group{{ID: "g", Label: "Services", Contains: []string{"a", "b"}}}, model.Down, true},
		{"an edgeless node beside its row", []string{"lb->ing:hexagon", "ing->w", "w->db", "cp"},
			[]model.Group{{ID: "cluster", Label: "PCI cluster", Contains: []string{"cp", "ing", "w"}}}, model.Down, false},
		{"a lane cycle released at a crossing", []string{"n0:cylinder", "n1:hexagon", "n2:hexagon", "n3:parallelogram", "n4:circle", "n5:cylinder", "n6:rounded", "n7:hexagon",
			"n7->n2", "n3->n3", "n5->n3", "n6->n0", "n1->n5", "n7->n0", "n7->n6", "n7->n0", "n0->n5"},
			[]model.Group{{ID: "g0", Label: "G0", Contains: []string{"n2", "n5", "n6"}}, {ID: "g1", Label: "G1", Contains: []string{"n0", "n1", "n4"}}}, model.Down, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := grouped(graph(t, nil, tc.specs...), tc.groups...)
			g.Direction = tc.dir
			cfg := screen()
			if tc.text {
				cfg = TextConfig(tc.dir)
			}
			first := runLayout(t, g, cfg)
			for range 49 {
				require.Equal(t, first, runLayout(t, g, cfg))
			}
		})
	}
	// flow-client-server in text: labels over a frame side, in their
	// home group, and sliding along their runs; terminals one cell apart;
	// two jogs sharing a lane at exactly the in-lane gap (S7, S8, S10)
	for _, dir := range []model.Direction{model.Right, model.Down} {
		t.Run("client-server text "+dir.String(), func(t *testing.T) {
			g := clientServer(dir)
			first := runLayout(t, g, TextConfig(dir))
			for range 49 {
				require.Equal(t, first, runLayout(t, g, TextConfig(dir)))
			}
		})
	}
	// labels beside a frame on screen: under DOWN a clear spot of the ring
	// wins over the first, across the frame; under RIGHT the first spot
	// across the frame wins its ring's end (S10)
	raw, err := os.ReadFile("testdata/labels-beside-a-group-frame.json")
	require.NoError(t, err)
	framed, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	for _, dir := range []model.Direction{model.Down, model.Right} {
		t.Run("labels beside a frame "+dir.String(), func(t *testing.T) {
			g := *framed
			g.Direction = dir
			first := runLayout(t, g, screen())
			for range 49 {
				require.Equal(t, first, runLayout(t, g, screen()))
			}
		})
	}
}

// TestLayout_DeterministicLabelRoom is C1 for S8's room for a label S10
// found none for (Label room): 50 in-process runs of each hemmed example
// under RIGHT and LEFT give byte-identical positioned graphs. The cases
// aim at its choices: the second run kept over the first, the edges kept
// room for in edge order, the one gap a face spreads, right of the first
// of its held ends in slot order, and their labels placed before the
// others (S10); and, anchored on a carrier that holds labels (S13, Label
// room), the held labels read and written back in the carrier.
func TestLayout_DeterministicLabelRoom(t *testing.T) {
	for _, c := range hemmedCases {
		for _, dir := range []model.Direction{model.Right, model.Left} {
			t.Run(c.name+"_"+dir.String(), func(t *testing.T) {
				g := hemmedGraph(t, c.path, c.parse, c.edge, c.label, dir)
				first := runLayout(t, g, screen())
				for range 49 {
					require.Equal(t, first, runLayout(t, g, screen()))
				}
			})
		}
	}
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run("anchored on held labels_"+dir.String(), func(t *testing.T) {
			g := hemmedGraph(t, keptForLabelRoom, schema.ParseFlow, "", "", dir)
			fresh, err := Layout(context.Background(), g, screen(), nil)
			require.NoError(t, err)
			require.NotEmpty(t, fresh.LayoutHints.Held)
			anchored := func() string {
				pg, err := Layout(context.Background(), g, screen(), fresh.LayoutHints)
				require.NoError(t, err)
				return layoutJSON(t, pg)
			}
			first := anchored()
			for range 49 {
				require.Equal(t, first, anchored())
			}
		})
	}
}

// TestLayout_DeterministicTitleRoom is C1 for S9's title room: 50
// in-process runs of each titled group example under DOWN and UP on
// screen give byte-identical positioned graphs. The cases aim at its
// choice of side: a lone crossing down the middle, where both sides grow
// the box alike and the left wins the tie, and two crossings.
func TestLayout_DeterministicTitleRoom(t *testing.T) {
	for _, c := range titledGroupCases {
		for _, dir := range c.grows {
			t.Run(c.name+"_"+dir.String(), func(t *testing.T) {
				g := titledGraph(t, c.path, c.title, dir)
				first := runLayout(t, g, screen())
				for range 49 {
					require.Equal(t, first, runLayout(t, g, screen()))
				}
			})
		}
	}
}

// TestLayout_DeterministicCongruences is C1 for S12: 50 in-process runs of
// each congruent graph give byte-identical positioned graphs. The cases
// aim at its maps and choices: nested sets whose copies reach one group
// twice, a fan whose ranks share lanes, labels placed with their copies,
// labels and copies that cannot clear each other (S10), a nested set
// degraded because its members copy apart, a fan pair released because
// it cannot agree (S8), a chain of copies that takes the reversals it
// copies (Rule A), and the fans a grouped source's stand-in keeps on its
// ports, a congruence's and a degraded set's beside one (S7, Rule C).
func TestLayout_DeterministicCongruences(t *testing.T) {
	cases := []struct {
		name string
		g    func(t *testing.T) model.Graph
		dir  model.Direction
		text bool
	}{
		{"nested sets", datacenters, model.Down, false},
		{"nested sets in text", datacenters, model.Right, true},
		{"a fan beside another wire", threeDCs, model.Up, false},
		{"labels that cannot clear their copies", wideAndNarrow, model.Down, false},
		{"a nested set copied apart", copiedApart, model.Down, false},
		{"a fan pair that cannot agree", func(t *testing.T) model.Graph {
			// in text DOWN the pair of n3's fan cannot share a lane (S8)
			return grouped(graph(t, nil, "n3:hexagon->n2", "src->n2", "n3->m2", "src->m2"),
				model.Group{ID: "a", Contains: []string{"n2"}},
				model.Group{ID: "b", Contains: []string{"m2"}})
		}, model.Down, true},
		{"a chain of copies", func(t *testing.T) model.Graph { return threeLevels(t, false) }, model.Down, false},
		{"a fan from a grouped source", func(t *testing.T) model.Graph { return groupedSource(t, nil) }, model.Right, false},
		{"a grouped source's fans, a congruence's and a degraded set's", func(t *testing.T) model.Graph {
			// a second balancer in Edge, lb2, feeds E and F, which do not
			// correspond (node_count): that set degrades, and Edge keeps
			// both fans' terminals on their sources' ports
			return groupedSource(t, func(spec map[string]any) {
				spec["nodes"] = append(spec["nodes"].([]any), map[string]any{"id": "lb2", "label": "Load Balancer"})
				groups := spec["groups"].([]any)
				edge := groups[0].(map[string]any)
				edge["contains"] = append(edge["contains"].([]any), "lb2")
				for _, dc := range []string{"e", "f"} {
					nodes := []string{dc + "_in", dc + "_app"}
					if dc == "f" {
						nodes = append(nodes, "f_db")
					}
					for _, id := range nodes {
						spec["nodes"] = append(spec["nodes"].([]any), map[string]any{"id": id, "label": id})
					}
					spec["edges"] = append(spec["edges"].([]any), map[string]any{"from": "lb2", "to": dc + "_in"}, map[string]any{"from": dc + "_in", "to": dc + "_app"})
					groups = append(groups, map[string]any{"id": dc, "label": dc, "contains": nodes})
				}
				spec["edges"] = append(spec["edges"].([]any), map[string]any{"from": "f_app", "to": "f_db"})
				spec["groups"] = groups
			})
		}, model.Right, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.g(t)
			g.Direction = tc.dir
			cfg := screen()
			if tc.text {
				cfg = TextConfig(tc.dir)
			}
			first := runLayout(t, g, cfg)
			require.Contains(t, first, "rep_edges")
			for range 49 {
				require.Equal(t, first, runLayout(t, g, cfg))
			}
		})
	}
}

// TestLayout_DeterministicAnchored is C1 for S13: 50 in-process runs of
// each changed graph anchored on its predecessor's carrier give
// byte-identical positioned graphs, carrier included, and the same
// carrier of the layout with the flat edges that fell back kept flat
// (KeptFlat), which C18's exemption binds. The cases aim at
// its maps and tie-breaks: adopted and rejected layers, a pushed new node,
// order seeds among unseeded vertices, stale entries, a moved node, a
// group that loses its first terminal row, a copying level, a flat edge's
// fallback the carrier keeps and one a leaf newly causes (S9, S13), and
// both profiles.
func TestLayout_DeterministicAnchored(t *testing.T) {
	grown := func(g model.Graph) model.Graph {
		g.Nodes = append(slices.Clone(g.Nodes), model.Node{ID: "m", Label: "Metrics"})
		g.Edges = append(slices.Clone(g.Edges), model.Edge{ID: "c->m#0", From: "c", To: "m"}, model.Edge{ID: "m->in#0", From: "m", To: "in"})
		return g
	}
	cases := []struct {
		name          string
		before, after func(t *testing.T) model.Graph
		dir           model.Direction
		text          bool
	}{
		{"a leaf and a new cycle", base215, func(t *testing.T) model.Graph { return grown(base215(t)) }, model.Down, false},
		{"a deletion", base215, func(t *testing.T) model.Graph { return without(base215(t), "q") }, model.Right, true},
		{"a moved node", datacenters, func(t *testing.T) model.Graph {
			g := datacenters(t)
			g.Groups[0].Contains = slices.DeleteFunc(slices.Clone(g.Groups[0].Contains), func(s string) bool { return s == "d1p_wrk" })
			g.Groups[1].Contains = append(slices.Clone(g.Groups[1].Contains), "d1p_wrk")
			return g
		}, model.Down, false},
		{"a copying level", twoDCs, func(t *testing.T) model.Graph { return without(twoDCs(t), "b_db") }, model.Up, true},
		{"a fallback kept", blocked, func(t *testing.T) model.Graph {
			g := blocked(t)
			g.Nodes = append(slices.Clone(g.Nodes), model.Node{ID: "z", Label: "z"})
			g.Edges = append(slices.Clone(g.Edges), model.Edge{ID: "b->z#0", From: "b", To: "z"})
			return g
		}, model.Down, false},
		{"a flat edge newly ranked", func(t *testing.T) model.Graph { return flatten(twoChains(t), "a1->b1#0") }, func(t *testing.T) model.Graph {
			g := flatten(twoChains(t), "a1->b1#0")
			g.Nodes = append(slices.Clone(g.Nodes), model.Node{ID: "leaf", Label: "leaf"})
			g.Edges = append(slices.Clone(g.Edges), model.Edge{ID: "leaf->a2#0", From: "leaf", To: "a2"})
			return g
		}, model.Right, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before, after := tc.before(t), tc.after(t)
			before.Direction, after.Direction = tc.dir, tc.dir
			cfg := screen()
			if tc.text {
				cfg = TextConfig(tc.dir)
			}
			prev, err := Layout(context.Background(), before, cfg, nil)
			require.NoError(t, err)
			prev.LayoutHints.Scope("").Layers["ghost"] = 3
			run := func() string {
				pg, err := Layout(context.Background(), after, cfg, prev.LayoutHints)
				require.NoError(t, err)
				out, err := json.Marshal([]any{pg, pg.KeptFlat})
				require.NoError(t, err)
				return string(out)
			}
			first := run()
			for range 49 {
				require.Equal(t, first, run())
			}
		})
	}
}

// TestLayout_DeterministicFlatEdges is C1 for S9's Flat edges: the
// router's candidates and positions, tried in order, a flat edge routed
// beside another flat route drawn before it, and the fallback, which
// ranks the first flat edge in edge order that no candidate routes and
// redoes the layout. It confirms the fixture falls back (a
// flat_edge_ranked record) and routes flat edges too (flat_edge_routed)
// before checking that the layout repeats byte-identically, 50 times,
// under DOWN and RIGHT, in both profiles.
func TestLayout_DeterministicFlatEdges(t *testing.T) {
	g := flatten(graph(t, nil, "x->x2", "y->y2", "z->z2", "x->y", "y->z", "a->m", "m->b", "a->b"), "x->y#0", "y->z#0", "a->b#0")
	for i := range g.Edges {
		g.Edges[i].Label = "label"
	}
	ctx, buf := layoutdbgtest.Capture()
	_, err := Layout(ctx, g, screen(), nil)
	require.NoError(t, err)
	require.Contains(t, buf.String(), `"decision":"flat_edge_ranked"`, "the fixture must fall back")
	require.Contains(t, buf.String(), `"decision":"flat_edge_routed"`, "the fixture must route a flat edge")
	for _, dir := range []model.Direction{model.Down, model.Right} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			first := runLayout(t, g, cfg)
			for range 49 {
				require.Equal(t, first, runLayout(t, g, cfg))
			}
		}
	}
}

// TestLayout_DeterministicFewestCrossings is C1 for S9's choice (Flat
// edges, Choice): of the first candidate with a clean position, the one
// whose route crosses the fewest wires, the earliest on a tie. In
// testdata/a-flat-wire-beside-its-nodes-loop.json the router passes the
// straight run's middle, which crosses Worker A's loop, for a position
// beside the loop that crosses nothing (on screen, under DOWN); in
// testdata/a-flat-wire-across-a-long-edge.json every straight position
// crosses the long edge Planner -> Sink once, a tie that the first
// position, the middle, wins. It confirms both under DOWN on screen
// (flat_edge_routed: positions passed and no crossing; none passed and
// one crossing), then that each layout repeats byte-identically, 50
// times, in every direction, in both profiles.
func TestLayout_DeterministicFewestCrossings(t *testing.T) {
	for _, tt := range []struct {
		file             string
		passed, crossing bool
	}{
		{"testdata/a-flat-wire-beside-its-nodes-loop.json", true, false},
		{"testdata/a-flat-wire-across-a-long-edge.json", false, true},
	} {
		raw, err := os.ReadFile(tt.file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		ctx, buf := layoutdbgtest.Capture()
		_, err = Layout(ctx, *g, screen(), nil)
		require.NoError(t, err)
		var rec map[string]any
		for _, r := range layoutdbgtest.Records(t, buf) {
			if r["decision"] == "flat_edge_routed" && r["edge"] == "a->b#0" {
				rec = r
			}
		}
		require.NotNil(t, rec, "%s: the flat edge must be routed", tt.file)
		require.Equal(t, "straight", rec["kind"], tt.file)
		require.Equal(t, tt.passed, rec["refused"].(float64) > 0, "%s: positions passed", tt.file)
		require.Equal(t, tt.crossing, rec["crossings"].(float64) > 0, "%s: a crossing kept", tt.file)
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				g.Direction = dir
				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				first := runLayout(t, *g, cfg)
				for range 49 {
					require.Equal(t, first, runLayout(t, *g, cfg), "%s %s text=%v", tt.file, dir, text)
				}
			}
		}
	}
}

// TestLayout_DeterministicFlatPartners is C1 for S3's and S6's flat
// partners: the partner a flat-only node follows, the first in edge order
// of those an edge of its level touches, and the side of it the node
// takes, here the one it lies on in the seed, nothing else standing in
// its way (TestLayout_DeterministicFollowerSides has the rest). The graph is testdata/a-flat-only-node-beside-its-partner.json
// with Standby's twin Replica declared before Primary, each flat-only
// with flat edges from API and from Primary, Replica's to Primary first.
// It confirms under DOWN on screen that Standby follows API and Replica
// Primary, Replica on Primary's left and Standby on API's right
// (follower_ordered), then that the layout repeats byte-identically, 50
// times, in every direction, in both profiles.
func TestLayout_DeterministicFlatPartners(t *testing.T) {
	raw, err := os.ReadFile("testdata/a-flat-only-node-beside-its-partner.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	g.Nodes = slices.Insert(g.Nodes, 2, model.Node{ID: "replica", Label: "Replica", Shape: model.ShapeCylinder})
	g.Edges = append(g.Edges[:2:2],
		model.Edge{ID: "api->standby#0", From: "api", To: "standby", Flat: true},
		model.Edge{ID: "primary->replica#0", From: "primary", To: "replica", Flat: true},
		model.Edge{ID: "api->replica#0", From: "api", To: "replica", Flat: true},
		model.Edge{ID: "primary->standby#0", From: "primary", To: "standby", Flat: true})
	ctx, buf := layoutdbgtest.Capture()
	_, err = Layout(ctx, *g, screen(), nil)
	require.NoError(t, err)
	got := map[string]string{}
	for _, r := range layoutdbgtest.Records(t, buf) {
		if r["decision"] == "follower_ordered" {
			got[r["node"].(string)] = fmt.Sprint(r["partner"], " ", r["side"])
		}
	}
	require.Equal(t, map[string]string{"standby": "api right", "replica": "primary left"}, got)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			g.Direction = dir
			cfg := screen()
			if text {
				cfg = TextConfig(dir)
			}
			first := runLayout(t, *g, cfg)
			for range 49 {
				require.Equal(t, first, runLayout(t, *g, cfg), "%s text=%v", dir, text)
			}
		}
	}
}

// TestLayout_DeterministicFollowerSides is C1 for S6's flat partners'
// sides: each follower of a partner, in edge order, takes the side that
// counts fewer of the followers put there before it, the partner's other
// flat partners lying there and, on the right, its self-loops, a tie
// going to its seed side. On the two standbys of one primary
// (testdata/two-flat-only-nodes-beside-one-partner.json), the two sites
// (testdata/flat-only-nodes-on-two-sites.json) and the standby beside a
// self-loop (testdata/a-flat-only-node-beside-a-self-loop.json), it
// confirms under DOWN on screen the sides the last follower_ordered
// records give, then that each layout repeats byte-identically, 50 times,
// in every direction, in both profiles.
func TestLayout_DeterministicFollowerSides(t *testing.T) {
	for file, want := range map[string]map[string]string{
		"two-flat-only-nodes-beside-one-partner.json": {"s1": "primary right", "s2": "primary left"},
		"flat-only-nodes-on-two-sites.json":           {"s1": "p1 left", "s2": "p2 right"},
		"a-flat-only-node-beside-a-self-loop.json":    {"standby": "primary left"},
	} {
		raw, err := os.ReadFile("testdata/" + file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		ctx, buf := layoutdbgtest.Capture()
		_, err = Layout(ctx, *g, screen(), nil)
		require.NoError(t, err)
		got := map[string]string{}
		for _, r := range layoutdbgtest.Records(t, buf) {
			if r["decision"] == "follower_ordered" {
				got[r["node"].(string)] = fmt.Sprint(r["partner"], " ", r["side"])
			}
		}
		require.Equal(t, want, got, file)
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			for _, text := range []bool{false, true} {
				g.Direction = dir
				cfg := screen()
				if text {
					cfg = TextConfig(dir)
				}
				first := runLayout(t, *g, cfg)
				for range 49 {
					require.Equal(t, first, runLayout(t, *g, cfg), "%s %s text=%v", file, dir, text)
				}
			}
		}
	}
}

// TestLayout_DeterministicTextFaces is C1 for S8's room for a text face's
// ports: the corners a node grows at, in place or before placement, in
// node order and low corner first, before placement once at each corner;
// for S8's ports, a bundle's tie going by the side its far end attaches
// at, then by edge order; and for S8's slides of the text
// profile, a port onto its wire's run (its head tried before its tail), a
// port anchored on a group's face, the wire inside the group following
// it, and a one-hop wire's port onto an anchored port (its in-port's x
// tried before its out-port's, a cell inside the corners before a corner
// cell); and for a labelled fan's gaps (S8, Shape ports), kept again once
// the router attaches the back edges at the sides. It confirms that the
// examples grow a node in place and one
// before placement (corner_roomed, face_roomed), widen a labelled fan's
// gaps on the second pass (fan_gaps_widened, replay), run a wire straight on
// its run (wire_straightened on run), slide an anchored port
// (wire_straightened with a slid end on a Sleep's wire into its Counter)
// and slide a port onto an anchored one (wire_straightened with a slid
// tail on Cache 1's wire into Primary DB, and with a slid head on Primary
// DB's wire into Cache 1), then that each layout repeats byte-identically,
// 50 times, in every direction, in the text profile.
func TestLayout_DeterministicTextFaces(t *testing.T) {
	var graphs []model.Graph
	for _, file := range []string{
		"testdata/six-sources-into-one-node.json", "testdata/a-small-node-many-edges-reach.json",
		"testdata/a-back-edge-into-an-even-face.json", "testdata/a-node-whose-out-face-fills.json",
		"testdata/a-back-edge-into-a-node-with-a-loop.json",
		"testdata/a-back-edge-off-its-run.json", "testdata/hops-between-groups.json",
		"testdata/a-wire-out-of-a-nested-group.json", "testdata/a-wire-into-a-nested-group.json",
		"testdata/a-wire-from-a-nested-group-onto-a-corner.json",
		"testdata/a-node-grown-at-both-corners.json", "testdata/a-two-cycle-beside-a-long-back-edge.json",
		"testdata/a-labelled-fan-out.json",
	} {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		graphs = append(graphs, *g)
	}
	seen := map[string]int{}
	for _, g := range graphs {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			g.Direction = dir
			ctx, buf := layoutdbgtest.Capture()
			_, err := Layout(ctx, g, TextConfig(dir), nil)
			require.NoError(t, err)
			for _, entry := range layoutdbgtest.Records(t, buf) {
				switch d := entry["decision"]; {
				case d == "corner_roomed" && entry["grew"] == true:
					seen["grew"]++
				case d == "face_roomed":
					seen["face_roomed"]++
				case d == "fan_gaps_widened" && entry["replay"] == true:
					seen["fan_gaps_widened"]++
				case d == "wire_straightened" && entry["on"] == "run":
					seen["run"]++
				case d == "wire_straightened" && (entry["edge"] == "fast->c1#0" || entry["edge"] == "slow->c2#0") &&
					(entry["head"] == "slid" || entry["tail"] == "slid"):
					seen["anchored"]++
				case d == "wire_straightened" && entry["edge"] == "cache->db#0" && entry["tail"] == "slid":
					seen["onto anchored"]++
				case d == "wire_straightened" && entry["edge"] == "db->cache#0" && entry["head"] == "slid":
					seen["onto anchored in-port"]++
				}
			}
			first := runLayout(t, g, TextConfig(dir))
			for range 49 {
				require.Equal(t, first, runLayout(t, g, TextConfig(dir)), "%s", dir)
			}
		}
	}
	for _, k := range []string{"grew", "face_roomed", "fan_gaps_widened", "run", "anchored", "onto anchored", "onto anchored in-port"} {
		require.Positive(t, seen[k], "the examples must log %s", k)
	}
}

// TestLayout_DeterministicTieBySide is C1 for S8's ports on screen, where
// a bundle's tie goes by the side its far end attaches at too, then by
// edge order (TestLayout_DeterministicTextFaces covers the text profile).
// In testdata/a-two-cycle-with-one-source.json the loop b->a attaches at
// B's side (side_attached) and keeps its port on A's face beside a->b's,
// the two a bundle: under RIGHT and LEFT the loop's port ranks by that
// side and the layout crosses nothing, where by edge order alone the loop
// crossed a->b. It confirms both, then that each layout repeats
// byte-identically, 50 times, in every direction, on screen.
func TestLayout_DeterministicTieBySide(t *testing.T) {
	raw, err := os.ReadFile("testdata/a-two-cycle-with-one-source.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		g.Direction = dir
		if dir == model.Right || dir == model.Left {
			ctx, buf := layoutdbgtest.Capture()
			pg, err := Layout(ctx, *g, screen(), nil)
			require.NoError(t, err)
			require.True(t, slices.ContainsFunc(layoutdbgtest.Records(t, buf), func(r map[string]any) bool {
				return r["decision"] == "side_attached" && r["edge"] == "b->a#0"
			}), "%s: the loop must attach at a side", dir)
			for _, e := range pg.Edges {
				require.Empty(t, e.Crossings, "%s: %s must cross nothing, the tie going by side", dir, e.ID)
			}
		}
		first := runLayout(t, *g, screen())
		for range 49 {
			require.Equal(t, first, runLayout(t, *g, screen()), "%s", dir)
		}
	}
}
