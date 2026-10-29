package layered

import (
	"context"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layout/layered/frame"
	"github.com/oxforge/diago/internal/layout/metrics"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lay runs Layout and checks its result against the output contract
// (C2-C17) under the screen values, for the direction it resolves to.
func lay(t *testing.T, g model.Graph, cfg Config, dir model.Direction) *model.PositionedGraph {
	t.Helper()
	pg, err := Layout(context.Background(), g, cfg, nil)
	require.NoError(t, err)
	for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
		t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
	}
	return pg
}

// ids lists g's edge ids, in edge order.
func ids(g model.Graph) []string {
	out := make([]string, len(g.Edges))
	for i, e := range g.Edges {
		out[i] = e.ID
	}
	return out
}

func edge(t *testing.T, pg *model.PositionedGraph, id string) model.PositionedEdge {
	t.Helper()
	for _, e := range pg.Edges {
		if e.ID == id {
			return e
		}
	}
	require.Failf(t, "no edge", "%s", id)
	return model.PositionedEdge{}
}

func TestLayout_MeetsTheContract(t *testing.T) {
	fixtures := []struct {
		name  string
		specs []string
	}{
		{"fan and merge", []string{"r->a", "r->b", "r->c", "a->m", "b->m", "c->m"}},
		{"decision loop", []string{"s->d:diamond", "d->a", "d->b", "a->s", "b->e"}},
		{"self-loops", []string{"p->p", "p->q:diamond", "q->q", "q->r", "r->q", "r->r:circle"}},
		{"long edges", []string{"a->b", "b->c", "c->d", "a->d", "a->d", "b->d"}},
		{"shaped ports", []string{"x->c:cylinder", "y->c", "c->h:hexagon", "c->k:parallelogram", "x->k", "h->k"}},
		{"three exits", []string{"m:diamond->a", "m->b", "m->c", "a->z", "b->z", "c->z"}},
		{"crossing lanes", []string{"a->d", "a->e", "b->d", "b->f", "c->e", "c->f"}},
	}
	for _, f := range fixtures {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(f.name+"/"+dir.String(), func(t *testing.T) {
				g := graph(t, nil, f.specs...)
				g.Direction = dir
				g.Edges[0].Label = "first"
				lay(t, g, screen(), dir)
			})
		}
	}
}

// TestLayout_NestedSelfLoopsMeetTheContract pins S8's self-loops on the
// finished layout: several loops on one node of every shape with faces
// nest, so no two share a run (C9), and their ports stay on the drawn
// outline (C2.2) with outward stubs (C7), in both profiles and every
// direction.
func TestLayout_NestedSelfLoopsMeetTheContract(t *testing.T) {
	g := graph(t, nil, "p->p", "p->p", "p->p", "p->c:cylinder", "c->c", "c->c", "c->h:hexagon", "h->h", "h->h",
		"h->k:parallelogram", "k->k", "k->k")
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g.Direction = dir
			lay(t, g, screen(), dir)
			pg, err := Layout(context.Background(), g, TextConfig(dir), nil)
			require.NoError(t, err)
			for _, v := range contract.Check(pg, contract.Options{Limits: contract.TextLimits(dir), Direction: dir, EdgeIDs: ids(g), Text: true}) {
				t.Errorf("text: %s %s: %s", v.Rule, v.Subject, v.Detail)
			}
		})
	}
}

// TestLayout_NestedSelfLoopsLegsAreAtLeast12px pins S8's least flow
// extent for nested self-loops on the finished layout: a node with faces
// and n loops is long enough that every loop's leg, its one interior
// segment, is at least Q2's floor (12 px), so none is a micro-jog, and
// each loop runs on a lane of its own, at least InLaneGap inside the one
// before it in edge order, its ports between that one's. a is S1's least
// box: under DOWN and UP its height is shorter than two loops need, and
// under RIGHT and LEFT its width than three. So it is as a cylinder and
// as a hexagon, whose loops' ports lie on a face's usable span (S8, Shape
// ports: a cylinder's side line between its caps under DOWN and UP, a
// hexagon's flat face under RIGHT and LEFT), on the drawn outline (C2.2,
// which lay checks). In the text profile a
// leg is a row, or two columns, which the art draws 16 px long. One loop,
// whose leg is half the node's length, is the control.
func TestLayout_NestedSelfLoopsLegsAreAtLeast12px(t *testing.T) {
	for _, tc := range []struct {
		name  string
		loops int
		shape string // a's, after a colon, or empty for a rect
	}{
		{"one loop, the control", 1, ""}, {"two loops", 2, ""}, {"three loops", 3, ""}, {"four loops", 4, ""},
		{"two loops on a cylinder", 2, ":cylinder"}, {"three loops on a cylinder", 3, ":cylinder"},
		{"two loops on a hexagon", 2, ":hexagon"}, {"three loops on a hexagon", 3, ":hexagon"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			specs := []string{"a" + tc.shape + "->b"}
			for range tc.loops {
				specs = append(specs, "a->a")
			}
			for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
				g := graph(t, nil, specs...)
				g.Direction = dir
				for _, text := range []bool{false, true} {
					where := fmt.Sprintf("%s text=%v", dir, text)
					var pg *model.PositionedGraph
					if text {
						var err error
						pg, err = Layout(context.Background(), g, TextConfig(dir), nil)
						require.NoError(t, err)
					} else {
						pg = lay(t, g, screen(), dir)
					}
					a := pg.Nodes[slices.IndexFunc(pg.Nodes, func(n model.PositionedNode) bool { return n.ID == "a" })]
					_, center := flowAxis(model.Point{X: a.X, Y: a.Y}, dir)
					var out, from, to float64 // the loop before's leg, across the flow from a's center, and its ports along it
					for j := range tc.loops {
						loop := edge(t, pg, fmt.Sprintf("a->a#%d", j)).Points
						require.Len(t, loop, 4, "%s: loop %d: out, along its leg, back: %v", where, j, loop)
						leg := math.Hypot(loop[2].X-loop[1].X, loop[2].Y-loop[1].Y)
						assert.GreaterOrEqual(t, leg, 12-1e-6, "%s: loop %d's leg: %v", where, j, loop)
						_, across := flowAxis(loop[1], dir)
						p, _ := flowAxis(loop[0], dir)
						q, _ := flowAxis(loop[3], dir)
						lo, hi := min(p, q), max(p, q)
						if j > 0 {
							assert.GreaterOrEqual(t, out-math.Abs(across-center), 8-1e-6, "%s: loop %d's leg runs a lane inside loop %d's: %v", where, j, j-1, loop)
							assert.Greater(t, lo, from, "%s: loop %d's ports lie between loop %d's: %v", where, j, j-1, loop)
							assert.Less(t, hi, to, "%s: loop %d's ports lie between loop %d's: %v", where, j, j-1, loop)
						}
						out, from, to = math.Abs(across-center), lo, hi
					}
				}
			}
		})
	}
}

// TestLayout_APinnedNodesThirdLoopRisesOnAColumnOfItsOwn pins S8's
// self-loops on a diamond or a circle, m, with three loops, on screen in
// every direction (testdata/three-self-loops-on-a-diamond.json and
// three-self-loops-on-a-circle.json): every loop ends on m's vertices, its
// in-end on the in-vertex, and no two loops share a segment (a collinear
// overlap) but their runs into the in-vertex, a shared-vertex bundle
// (C9.1). The first two loops leave the side vertices and the third the
// out-vertex, beside m's exit, rising on a column of its own. So do they
// where m lies in the last layer, the third loop's lower run stacking
// below its row, also inside a group, every point of every loop inside
// the group's box, and where a back edge holds a side vertex of m, the
// third rising beside the other. Where m's exits hold both side vertices
// (three-self-loops-beside-side-exits.json) the loops nest on one side
// vertex instead, each a lane outside the one before it: no crossing, and
// none of them shares a column, only the stub at their vertex. With
// labels (three-labelled-self-loops.json) every loop label is resolved,
// and none lies beside a stretch of its loop another edge's wire runs
// along (S10), measured by the label's box: the stretch it reaches along
// each segment nearest it (sharedBeside). The controls: m with two loops
// and one exit, on its side vertices; a back edge that holds a side
// vertex of m keeps it beside three loops, as beside one, the second loop
// joining its rail; and in the text profile, where every shape is a box,
// the three loops nest on m's right face, each on a column of its own.
func TestLayout_APinnedNodesThirdLoopRisesOnAColumnOfItsOwn(t *testing.T) {
	dirs := []model.Direction{model.Down, model.Up, model.Right, model.Left}
	load := func(t *testing.T, file string, dir model.Direction) model.Graph {
		t.Helper()
		raw, err := os.ReadFile("testdata/" + file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		g.Direction = dir
		return *g
	}
	specs := func(dir model.Direction, specs ...string) model.Graph {
		g := graph(t, nil, specs...)
		g.Direction = dir
		return g
	}
	// vertices are m's four vertices (C8): its in-vertex, its out-vertex
	// and its two side vertices.
	vertices := func(n model.PositionedNode, dir model.Direction) [4]model.Point {
		rx, ry := n.Width/2, n.Height/2
		if n.Shape == model.ShapeCircle {
			rx = min(n.Width, n.Height) / 2
			ry = rx
		}
		top, bottom := model.Point{X: n.X, Y: n.Y - ry}, model.Point{X: n.X, Y: n.Y + ry}
		left, right := model.Point{X: n.X - rx, Y: n.Y}, model.Point{X: n.X + rx, Y: n.Y}
		switch dir {
		case model.Up:
			return [4]model.Point{bottom, top, left, right}
		case model.Right:
			return [4]model.Point{left, right, top, bottom}
		case model.Left:
			return [4]model.Point{right, left, top, bottom}
		}
		return [4]model.Point{top, bottom, left, right}
	}
	const in, out = 0, 1
	near := func(p, q model.Point) bool { return math.Hypot(p.X-q.X, p.Y-q.Y) < 1e-6 }
	vertexOf := func(vs [4]model.Point, p model.Point) int {
		return slices.IndexFunc(vs[:], func(v model.Point) bool { return near(v, p) })
	}
	// shared is the stretch, lo to hi along their track, that segments ab
	// and cd run along together, empty where they share none.
	shared := func(a, b, c, d model.Point) (lo, hi float64) {
		switch {
		case math.Abs(a.Y-b.Y) < 1e-9 && math.Abs(c.Y-d.Y) < 1e-9 && math.Abs(a.Y-c.Y) < 1e-6:
			return max(min(a.X, b.X), min(c.X, d.X)), min(max(a.X, b.X), max(c.X, d.X))
		case math.Abs(a.X-b.X) < 1e-9 && math.Abs(c.X-d.X) < 1e-9 && math.Abs(a.X-c.X) < 1e-6:
			return max(min(a.Y, b.Y), min(c.Y, d.Y)), min(max(a.Y, b.Y), max(c.Y, d.Y))
		}
		return 0, 0
	}
	// at is the route end segment s of r ends on, if it is a terminal one.
	at := func(r []model.Point, s int) []model.Point {
		var ends []model.Point
		if s == 0 {
			ends = append(ends, r[0])
		}
		if s == len(r)-2 {
			ends = append(ends, r[len(r)-1])
		}
		return ends
	}
	node := func(pg *model.PositionedGraph, id string) model.PositionedNode {
		return pg.Nodes[slices.IndexFunc(pg.Nodes, func(p model.PositionedNode) bool { return p.ID == id })]
	}
	// loops checks m's n loops, ends on its vertices and in-ends on its
	// in-vertex, and returns the vertex each leaves. Two loops may share
	// segments only where both end on one vertex (a shared-vertex bundle),
	// and where stubs is false only their runs into the in-vertex.
	loops := func(t *testing.T, pg *model.PositionedGraph, dir model.Direction, n int, stubs bool) []int {
		t.Helper()
		vs := vertices(node(pg, "m"), dir)
		routes := make([][]model.Point, n)
		from := make([]int, n)
		for j := range n {
			routes[j] = edge(t, pg, fmt.Sprintf("m->m#%d", j)).Points
			r := routes[j]
			from[j] = vertexOf(vs, r[0])
			assert.True(t, from[j] >= 0 && from[j] != in, "loop %d leaves a vertex but the in-vertex: %v, vertices %v", j, r, vs)
			assert.Equal(t, in, vertexOf(vs, r[len(r)-1]), "loop %d enters the in-vertex: %v, vertices %v", j, r, vs)
		}
		for i := range n {
			for j := i + 1; j < n; j++ {
				a, b := routes[i], routes[j]
				for s := 0; s+1 < len(a); s++ {
					for u := 0; u+1 < len(b); u++ {
						lo, hi := shared(a[s], a[s+1], b[u], b[u+1])
						if hi-lo <= 1e-6 {
							continue
						}
						bundle := slices.ContainsFunc(at(a, s), func(p model.Point) bool {
							return slices.ContainsFunc(at(b, u), func(q model.Point) bool { return near(p, q) && (stubs || vertexOf(vs, p) == in) })
						})
						assert.True(t, bundle, "loops %d and %d share segments %d and %d: %v and %v", i, j, s, u, a, b)
					}
				}
			}
		}
		return from
	}
	for _, tc := range []struct {
		name  string
		graph func(t *testing.T, dir model.Direction) model.Graph
	}{
		{"a diamond", func(t *testing.T, dir model.Direction) model.Graph {
			return load(t, "three-self-loops-on-a-diamond.json", dir)
		}},
		{"a circle", func(t *testing.T, dir model.Direction) model.Graph {
			return load(t, "three-self-loops-on-a-circle.json", dir)
		}},
		{"a diamond in the last layer", func(t *testing.T, dir model.Direction) model.Graph {
			return specs(dir, "a->m:diamond", "m->m", "m->m", "m->m")
		}},
		{"a diamond in the last layer of a group", func(t *testing.T, dir model.Direction) model.Graph {
			g := specs(dir, "a->m:diamond", "m->m", "m->m", "m->m")
			g.Groups = []model.Group{{ID: "g", Label: "Decide", Contains: []string{"a", "m"}, Depth: 1}}
			return g
		}},
		{"a diamond beside a back edge", func(t *testing.T, dir model.Direction) model.Graph {
			return specs(dir, "m:diamond->m", "m->m", "m->m", "m->a", "a->b", "b->m")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dir := range dirs {
				t.Run(dir.String(), func(t *testing.T) {
					g := tc.graph(t, dir)
					pg := lay(t, g, screen(), dir)
					from := loops(t, pg, dir, 3, false)
					assert.ElementsMatch(t, []int{2, 3, out}, from, "the side vertices, then the out-vertex")
					assert.Equal(t, out, from[2], "the third loop leaves the out-vertex")
					require.Len(t, pg.Groups, len(g.Groups), "the groups are laid out")
					for _, gr := range pg.Groups {
						for j := range 3 {
							for _, p := range edge(t, pg, fmt.Sprintf("m->m#%d", j)).Points {
								assert.True(t, p.X > gr.X && p.X < gr.X+gr.Width && p.Y > gr.Y && p.Y < gr.Y+gr.Height,
									"loop %d's point %v lies inside %s's box %v", j, p, gr.ID, gr)
							}
						}
					}
				})
			}
		})
	}
	t.Run("exits on both side vertices", func(t *testing.T) {
		for _, dir := range dirs {
			g := load(t, "three-self-loops-beside-side-exits.json", dir)
			pg := lay(t, g, screen(), dir)
			assert.Zero(t, metrics.Measure(pg, metrics.ScreenOptions(dir, ids(g))).Crossings, "%s: no crossing", dir)
			from := loops(t, pg, dir, 3, true)
			assert.Equal(t, []int{from[0], from[0], from[0]}, from, "%s: the loops nest on one side vertex", dir)
			assert.NotEqual(t, out, from[0], "%s: a side vertex", dir)
			var columns []float64
			for j := range 3 {
				_, across := flowAxis(edge(t, pg, fmt.Sprintf("m->m#%d", j)).Points[1], dir)
				columns = append(columns, across)
			}
			assert.Len(t, slices.Compact(slices.Sorted(slices.Values(columns))), 3, "%s: each loop on a column of its own: %v", dir, columns)
		}
	})
	t.Run("labelled loops", func(t *testing.T) {
		for _, dir := range dirs {
			g := load(t, "three-labelled-self-loops.json", dir)
			pg := lay(t, g, screen(), dir)
			loops(t, pg, dir, 3, false)
			for j := range 3 {
				e := edge(t, pg, fmt.Sprintf("m->m#%d", j))
				require.NotNil(t, e.LabelPos, "%s: %s's label", dir, e.ID)
				assert.False(t, e.LabelUnresolved, "%s: %s's label is resolved", dir, e.ID)
				assert.Empty(t, sharedBeside(pg, e), "%s: %s's label %q lies beside a stretch these run along too: %v", dir, e.ID, e.Label, e.Points)
			}
		}
	})
	t.Run("two loops, the control", func(t *testing.T) {
		for _, dir := range dirs {
			g := specs(dir, "m:diamond->m", "m->m", "m->a")
			assert.ElementsMatch(t, []int{2, 3}, loops(t, lay(t, g, screen(), dir), dir, 2, false), "%s: the side vertices", dir)
		}
	})
	t.Run("a back edge keeps its vertex, the control", func(t *testing.T) {
		for _, dir := range dirs {
			// b->m is a back edge: it holds a side vertex of m
			end := func(loops ...string) (int, *model.PositionedGraph) {
				g := specs(dir, append(loops, "m->a", "a->b", "b->m")...)
				pg := lay(t, g, screen(), dir)
				bm := edge(t, pg, "b->m#0").Points
				return vertexOf(vertices(node(pg, "m"), dir), bm[len(bm)-1]), pg
			}
			one, _ := end("m:diamond->m")
			three, pg := end("m:diamond->m", "m->m", "m->m")
			assert.Contains(t, []int{2, 3}, one, "%s: b->m ends on a side vertex beside one loop", dir)
			assert.Equal(t, one, three, "%s: and keeps it beside three", dir)
			mm := edge(t, pg, "m->m#1").Points
			bm := edge(t, pg, "b->m#0").Points
			assert.Equal(t, bm[len(bm)-1], mm[0], "%s: the second loop joins b->m's rail: %v %v", dir, mm, bm)
		}
	})
	t.Run("text, the control", func(t *testing.T) {
		for _, dir := range dirs {
			g := load(t, "three-self-loops-on-a-diamond.json", dir)
			pg, err := Layout(context.Background(), g, TextConfig(dir), nil)
			require.NoError(t, err)
			var legs []float64
			for j := range 3 {
				r := edge(t, pg, fmt.Sprintf("m->m#%d", j)).Points
				require.Len(t, r, 4, "%s: loop %d nests on a face: %v", dir, j, r)
				_, leg := flowAxis(r[1], dir)
				legs = append(legs, leg)
			}
			assert.Len(t, slices.Compact(slices.Sorted(slices.Values(legs))), 3, "%s: each loop on a column of its own: %v", dir, legs)
			if dir == model.Down {
				assert.Equal(t, []model.Point{{X: 96, Y: 56}, {X: 156, Y: 56}, {X: 156, Y: 136}, {X: 96, Y: 136}}, edge(t, pg, "m->m#0").Points)
				assert.Equal(t, []model.Point{{X: 96, Y: 72}, {X: 140, Y: 72}, {X: 140, Y: 120}, {X: 96, Y: 120}}, edge(t, pg, "m->m#1").Points)
				assert.Equal(t, []model.Point{{X: 96, Y: 88}, {X: 124, Y: 88}, {X: 124, Y: 104}, {X: 96, Y: 104}}, edge(t, pg, "m->m#2").Points)
			}
		}
	})
}

// TestLayout_EveryNestedLoopsLabelIsResolved pins S8's room for a nested
// self-loop's label and S10's ladder on the finished layout, in every
// direction, on screen and in the text profile. Downloading's two labelled
// loops nest on its right face (testdata/two-labelled-self-loops.json):
// chunk outermost, retry inside it. Every label is resolved, with no
// label_unresolved record, and the layout meets the contract; retry's lies
// across the flow outside its leg and inside chunk's, in the room S8 keeps
// for it there, and chunk's outside chunk's leg or beyond its stubs, never
// inside the loop it holds. So it does with Downloading and its loops in a
// group (two-labelled-self-loops-in-a-group.json): the extent and the room
// stay inside the group's box, the contract checking C6 and C12; and with
// a third labelled loop, pause, inside retry
// (three-labelled-self-loops-on-a-face.json), each inner label in the room
// outside its own leg. On a pinned node whose exits hold both side
// vertices (three-labelled-self-loops-beside-side-exits.json) m's three
// loops nest on one side vertex on screen, the first innermost: wait, the
// middle one, lies outside its column and inside again's; in text, where m
// is a box, they nest on its face, the first outermost, each inner label in
// its room. In text under DOWN and UP a label of one to four lines needs a
// node of 9, 12, 13 and 16 rows (S8, the least from which every length
// fits), and stays resolved where S4 stretches the node a row or two
// longer to its row's tallest box. The control: with retry unlabelled
// beside a labelled chunk, the legs run InLaneGap apart and Downloading is
// as long as with no label at all.
func TestLayout_EveryNestedLoopsLabelIsResolved(t *testing.T) {
	dirs := []model.Direction{model.Down, model.Up, model.Right, model.Left}
	load := func(t *testing.T, file string, dir model.Direction) model.Graph {
		t.Helper()
		raw, err := os.ReadFile("testdata/" + file)
		require.NoError(t, err)
		g, err := schema.ParseFlow(raw)
		require.NoError(t, err)
		g.Direction = dir
		return *g
	}
	// laid lays g out in a profile, checks the contract and that no label
	// was left unresolved, and returns the layout.
	laid := func(t *testing.T, g model.Graph, dir model.Direction, text bool) *model.PositionedGraph {
		t.Helper()
		cfg, limits := screen(), contract.ScreenLimits()
		if text {
			cfg, limits = TextConfig(dir), contract.TextLimits(dir)
		}
		ctx, buf := layoutdbgtest.Capture()
		pg, err := Layout(ctx, g, cfg, nil)
		require.NoError(t, err)
		for _, v := range contract.Check(pg, contract.Options{Limits: limits, Direction: dir, EdgeIDs: ids(g), Text: text}) {
			t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
		}
		for _, rec := range layoutdbgtest.Records(t, buf) {
			assert.NotEqual(t, "label_unresolved", rec["decision"], "%v", rec)
		}
		for _, e := range pg.Edges {
			assert.False(t, e.Label != "" && e.LabelUnresolved, "%s's label %q is resolved", e.ID, e.Label)
		}
		return pg
	}
	node := func(pg *model.PositionedGraph, id string) model.PositionedNode {
		return pg.Nodes[slices.IndexFunc(pg.Nodes, func(p model.PositionedNode) bool { return p.ID == id })]
	}
	// out is how far across the flow from n's center a loop's leg or
	// column runs, its second point; span how far the near and the far
	// side of e's label box lie.
	out := func(n model.PositionedNode, e model.PositionedEdge, dir model.Direction) float64 {
		_, c := flowAxis(model.Point{X: n.X, Y: n.Y}, dir)
		_, a := flowAxis(e.Points[1], dir)
		return math.Abs(a - c)
	}
	span := func(t *testing.T, n model.PositionedNode, e model.PositionedEdge, dir model.Direction) (near, far float64) {
		t.Helper()
		require.NotNil(t, e.LabelPos, "%s's label", e.ID)
		_, c := flowAxis(model.Point{X: n.X, Y: n.Y}, dir)
		_, a := flowAxis(*e.LabelPos, dir)
		half := e.LabelWidth / 2
		if dir == model.Right || dir == model.Left {
			half = e.LabelHeight / 2
		}
		return math.Abs(a-c) - half, math.Abs(a-c) + half
	}
	// along is e's label box along the flow, and ports the stretch e's
	// ports span.
	along := func(e model.PositionedEdge, dir model.Direction) (lo, hi float64) {
		a, _ := flowAxis(*e.LabelPos, dir)
		half := e.LabelHeight / 2
		if dir == model.Right || dir == model.Left {
			half = e.LabelWidth / 2
		}
		return a - half, a + half
	}
	ports := func(e model.PositionedEdge, dir model.Direction) (lo, hi float64) {
		p, _ := flowAxis(e.Points[0], dir)
		q, _ := flowAxis(e.Points[len(e.Points)-1], dir)
		return min(p, q), max(p, q)
	}
	// between checks that inner's label lies across the flow outside
	// inner's leg or column and inside outer's, in its room.
	between := func(t *testing.T, n model.PositionedNode, inner, outer model.PositionedEdge, dir model.Direction) {
		t.Helper()
		near, far := span(t, n, inner, dir)
		assert.Greater(t, near, out(n, inner, dir), "%s's label lies outside its leg: %v, route %v", inner.ID, *inner.LabelPos, inner.Points)
		assert.Less(t, far, out(n, outer, dir), "and inside %s's: %v, route %v", outer.ID, *inner.LabelPos, outer.Points)
	}
	// nested checks a node's loops nested on its face, ids outermost
	// first: every inner label in its room, the outermost one outside its
	// leg or beyond its stubs, never inside the loops it holds.
	nested := func(t *testing.T, pg *model.PositionedGraph, id string, dir model.Direction, loops ...string) {
		t.Helper()
		n := node(pg, id)
		for k := 1; k < len(loops); k++ {
			between(t, n, edge(t, pg, loops[k]), edge(t, pg, loops[k-1]), dir)
		}
		o := edge(t, pg, loops[0])
		near, _ := span(t, n, o, dir)
		lo, hi := along(o, dir)
		plo, phi := ports(o, dir)
		assert.True(t, near > out(n, o, dir) || hi <= plo+1e-6 || lo >= phi-1e-6,
			"%s's label lies outside its leg or beyond its stubs, not inside the loops it holds: %v", o.ID, *o.LabelPos)
	}
	const chunk, retry, pause = "downloading->downloading#0", "downloading->downloading#1", "downloading->downloading#2"
	for _, tc := range []struct {
		name, file string
		loops      []string
	}{
		{"two loops", "two-labelled-self-loops.json", []string{chunk, retry}},
		{"two loops in a group", "two-labelled-self-loops-in-a-group.json", []string{chunk, retry}},
		{"three loops on a face", "three-labelled-self-loops-on-a-face.json", []string{chunk, retry, pause}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dir := range dirs {
				for _, text := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s text=%v", dir, text), func(t *testing.T) {
						pg := laid(t, load(t, tc.file, dir), dir, text)
						nested(t, pg, "downloading", dir, tc.loops...)
						if tc.name == "two loops in a group" {
							gr := pg.Groups[0]
							for _, p := range append(slices.Clone(edge(t, pg, chunk).Points), edge(t, pg, retry).Points...) {
								assert.True(t, p.X > gr.X && p.X < gr.X+gr.Width && p.Y > gr.Y && p.Y < gr.Y+gr.Height,
									"a loop's point %v lies inside %s's box", p, gr.ID)
							}
						}
					})
				}
			}
		})
	}
	t.Run("a pinned node's loops beside its side exits", func(t *testing.T) {
		for _, dir := range dirs {
			g := load(t, "three-labelled-self-loops-beside-side-exits.json", dir)
			pg := laid(t, g, dir, false)
			between(t, node(pg, "m"), edge(t, pg, "m->m#1"), edge(t, pg, "m->m#2"), dir)
			nested(t, laid(t, g, dir, true), "m", dir, "m->m#0", "m->m#1", "m->m#2")
		}
	})
	t.Run("one to four lines in text", func(t *testing.T) {
		for _, dir := range []model.Direction{model.Down, model.Up} {
			for lines, rows := range map[int]float64{1: 9, 2: 12, 3: 13, 4: 16} {
				for _, longer := range []float64{0, 1, 2} {
					t.Run(fmt.Sprintf("%s %d lines, %v rows longer", dir, lines, longer), func(t *testing.T) {
						g := load(t, "two-labelled-self-loops.json", dir)
						g.Edges[4].Label = strings.Repeat("retry\n", lines-1) + "retry"
						if longer > 0 {
							// Failed, in Downloading's row, two rows taller than its lines
							g.Nodes[5].Label = strings.Repeat("Failed\n", int(rows+longer)-3) + "Failed"
						}
						pg := laid(t, g, dir, true)
						assert.Equal(t, (rows+longer)*model.TextCellH, node(pg, "downloading").Height, "Downloading's rows")
						nested(t, pg, "downloading", dir, chunk, retry)
					})
				}
			}
		}
	})
	t.Run("an unlabelled inner loop, the control", func(t *testing.T) {
		for _, dir := range dirs {
			for _, text := range []bool{false, true} {
				g := load(t, "two-labelled-self-loops.json", dir)
				g.Edges[4].Label = ""
				pg := laid(t, g, dir, text)
				d := node(pg, "downloading")
				gap := out(d, edge(t, pg, chunk), dir) - out(d, edge(t, pg, retry), dir)
				want := 8.0 // InLaneGap; in the text profile two columns or a row, 16 px
				if text {
					want = 16
				}
				assert.InDelta(t, want, gap, 1e-6, "%s text=%v: the legs run InLaneGap apart", dir, text)
				bare := load(t, "two-labelled-self-loops.json", dir)
				bare.Edges[3].Label, bare.Edges[4].Label = "", ""
				b := node(laid(t, bare, dir, text), "downloading")
				assert.Equal(t, [2]float64{b.Width, b.Height}, [2]float64{d.Width, d.Height}, "%s text=%v: Downloading as long as without labels", dir, text)
			}
		}
	})
}

// sharedBeside returns the edges whose wires run along a stretch of e's
// route that e's label lies beside (S10): of the segments of the route
// nearest the label's box, within float noise, the stretch of each that
// the box reaches along it, where that is more than a point. So a label
// that overhangs a shared run's end, past a turn, lies beside it too.
func sharedBeside(pg *model.PositionedGraph, e model.PositionedEdge) []string {
	b := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
	// gap is the distance between the box and segment pq.
	gap := func(p, q model.Point) float64 {
		dx := math.Max(0, math.Max(math.Min(p.X, q.X)-b[2], b[0]-math.Max(p.X, q.X)))
		dy := math.Max(0, math.Max(math.Min(p.Y, q.Y)-b[3], b[1]-math.Max(p.Y, q.Y)))
		return math.Hypot(dx, dy)
	}
	// track is segment pq's line, x for a vertical one and y for a
	// horizontal one, and its span along it, lo to hi; ok is false for a
	// segment that is neither.
	track := func(p, q model.Point) (vertical bool, at, lo, hi float64, ok bool) {
		switch {
		case math.Abs(p.X-q.X) < 1e-9:
			return true, p.X, math.Min(p.Y, q.Y), math.Max(p.Y, q.Y), true
		case math.Abs(p.Y-q.Y) < 1e-9:
			return false, p.Y, math.Min(p.X, q.X), math.Max(p.X, q.X), true
		}
		return false, 0, 0, 0, false
	}
	least := math.Inf(1)
	for i := 0; i+1 < len(e.Points); i++ {
		least = math.Min(least, gap(e.Points[i], e.Points[i+1]))
	}
	var out []string
	for i := 0; i+1 < len(e.Points); i++ {
		if gap(e.Points[i], e.Points[i+1]) > least+1e-6 {
			continue
		}
		vertical, at, lo, hi, ok := track(e.Points[i], e.Points[i+1])
		if !ok {
			continue
		}
		if vertical {
			lo, hi = math.Max(lo, b[1]), math.Min(hi, b[3])
		} else {
			lo, hi = math.Max(lo, b[0]), math.Min(hi, b[2])
		}
		if hi-lo <= 1e-6 {
			continue
		}
		for _, o := range pg.Edges {
			for j := 0; o.ID != e.ID && j+1 < len(o.Points); j++ {
				ov, oat, olo, ohi, ok := track(o.Points[j], o.Points[j+1])
				if ok && ov == vertical && math.Abs(oat-at) < 1e-6 && math.Min(hi, ohi)-math.Max(lo, olo) > 1e-6 && !slices.Contains(out, o.ID) {
					out = append(out, o.ID)
				}
			}
		}
	}
	return out
}

func TestLayout_Auto(t *testing.T) {
	g := graph(t, nil, "a->b", "c", "d") // four nodes, one edge: RIGHT (S11)
	g.Direction = model.Auto
	pg := lay(t, g, screen(), model.Right)
	a, b := pg.Nodes[0], pg.Nodes[1]
	assert.Greater(t, b.X, a.X, "b lays out downstream: to the right")
}

// TestLayout_RecordsTheResolvedDirection pins S11's record: a layout
// carries the direction it lays out in, in both profiles, each fixed
// direction as itself and AUTO as S11 resolves it, which is the direction
// the pipeline's -debug contract check resolves (frame.ResolveQuiet).
func TestLayout_RecordsTheResolvedDirection(t *testing.T) {
	ctx := context.Background()
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, nil, "a->b", "b->c")
			g.Direction = dir
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			assert.Equal(t, dir, pg.Direction, "screen")
			pg, err = Layout(ctx, g, TextConfig(dir), nil)
			require.NoError(t, err)
			assert.Equal(t, dir, pg.Direction, "text")
		})
	}
	for _, tc := range []struct {
		name  string
		specs []string
		want  model.Direction
	}{
		{"AUTO, more nodes than edges plus one", []string{"a->b", "c", "d"}, model.Right},
		{"AUTO, a chain", []string{"a->b", "b->c"}, model.Down},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := graph(t, nil, tc.specs...)
			g.Direction = model.Auto
			require.Equal(t, tc.want, frame.ResolveQuiet(g), "the pipeline's check resolves AUTO")
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			assert.Equal(t, tc.want, pg.Direction, "screen")
			tg, cfg := ForText(ctx, g)
			pg, err = Layout(ctx, tg, cfg, nil)
			require.NoError(t, err)
			assert.Equal(t, tc.want, pg.Direction, "text")
		})
	}
}

// routes lays g out under the screen values with the decision log armed
// and counts its routed decisions (S8): the first pass's, and the replays.
func routes(t *testing.T, g model.Graph) (pg *model.PositionedGraph, fresh, replays int) {
	t.Helper()
	ctx, buf := layoutdbgtest.Capture()
	pg, err := Layout(ctx, g, screen(), nil)
	require.NoError(t, err)
	for _, rec := range layoutdbgtest.Records(t, buf) {
		if rec["decision"] != "routed" {
			continue
		}
		if rec["replay"] == true {
			replays++
		} else {
			fresh++
		}
	}
	return pg, fresh, replays
}

func TestLayout_RecordsCrossings(t *testing.T) {
	// K(3,3): no ordering avoids every crossing
	g := graph(t, nil, "a->d", "a->e", "a->f", "b->d", "b->e", "b->f", "c->d", "c->e", "c->f")
	pg := lay(t, g, screen(), model.Down)
	n := 0
	for _, e := range pg.Edges {
		n += len(e.Crossings)
	}
	assert.Positive(t, n)
}

// near asserts that got lies within a millionth of a unit of want.
func near(t *testing.T, want, got model.Point, msg string) {
	t.Helper()
	assert.InDelta(t, want.X, got.X, 1e-6, "%s: x of %v", msg, got)
	assert.InDelta(t, want.Y, got.Y, 1e-6, "%s: y of %v", msg, got)
}

// sideVertex reports whether p is a cross-axis vertex of pinned node n
// under dir (C8): left or right under DOWN and UP, top or bottom under
// RIGHT and LEFT.
func sideVertex(n model.PositionedNode, p model.Point, dir model.Direction) bool {
	if dir == model.Right || dir == model.Left {
		return math.Abs(p.X-n.X) < 1e-6 && math.Abs(math.Abs(p.Y-n.Y)-n.Height/2) < 1e-6
	}
	return math.Abs(p.Y-n.Y) < 1e-6 && math.Abs(math.Abs(p.X-n.X)-n.Width/2) < 1e-6
}

// outVertex is the vertex of pinned node n that faces downstream under dir
// (C8), in the output frame.
func outVertex(n model.PositionedNode, dir model.Direction) model.Point {
	switch dir {
	case model.Up:
		return model.Point{X: n.X, Y: n.Y - n.Height/2}
	case model.Right:
		return model.Point{X: n.X + n.Width/2, Y: n.Y}
	case model.Left:
		return model.Point{X: n.X - n.Width/2, Y: n.Y}
	}
	return model.Point{X: n.X, Y: n.Y + n.Height/2}
}

// flowAxis splits p, in the output frame, into its coordinate along the
// flow under dir and its coordinate across it.
func flowAxis(p model.Point, dir model.Direction) (along, across float64) {
	if dir == model.Right || dir == model.Left {
		return p.X, p.Y
	}
	return p.Y, p.X
}

func TestLayout_ClassDiagram(t *testing.T) {
	g := model.Graph{Direction: model.Down, Title: "Zoo", Legend: &model.Legend{},
		Nodes: []model.Node{
			{ID: "animal", Label: "Animal", Members: &model.Members{Methods: []model.Member{{Visibility: "+", Text: "speak(): string"}}}},
			{ID: "dog", Label: "Dog", Members: &model.Members{}},
			{ID: "owner", Label: "Owner", Members: &model.Members{}},
		},
		Edges: []model.Edge{
			{ID: "dog->animal#0", From: "animal", To: "dog", Relation: model.RelationInheritance},
			{ID: "owner->dog#0", From: "owner", To: "dog", Relation: model.RelationAggregation, Label: "walks", FromCard: "1", ToCard: "0..*"},
		},
	}
	pg := lay(t, g, screen(), model.Down)
	assert.Equal(t, "Zoo", pg.Title)
	assert.Equal(t, []model.LegendEntry{{Kind: "aggregation", Label: "aggregation"}, {Kind: "inheritance", Label: "inheritance"}}, pg.Legend)
	assert.NotNil(t, pg.Nodes[0].Members)
	walks := edge(t, pg, "owner->dog#0")
	require.NotNil(t, walks.LabelPos)
	require.NotNil(t, walks.FromCard.Pos)
	require.NotNil(t, walks.ToCard.Pos)
	assert.Positive(t, walks.FromCard.Width)
	assert.Equal(t, model.RelationAggregation, walks.Relation)
}

// TestLayout_LegendLabelsRenameAndHideRows pins the legend rows a class
// diagram's legend labels make: one row per relation kind among the
// edges, sorted by kind and labelled by the kind; a label renames its
// kind's row, an empty one hides it, and one for a kind no edge has adds
// no row.
func TestLayout_LegendLabelsRenameAndHideRows(t *testing.T) {
	g := model.Graph{Direction: model.Down,
		Nodes: []model.Node{
			{ID: "a", Label: "A", Members: &model.Members{}},
			{ID: "b", Label: "B", Members: &model.Members{}},
			{ID: "c", Label: "C", Members: &model.Members{}},
		},
		Edges: []model.Edge{
			{ID: "a->b#0", From: "a", To: "b", Relation: model.RelationInheritance},
			{ID: "a->c#0", From: "a", To: "c", Relation: model.RelationComposition},
			{ID: "b->c#0", From: "b", To: "c", Relation: model.RelationAggregation},
			{ID: "c->a#0", From: "c", To: "a"},
		},
	}
	for _, tc := range []struct {
		name   string
		labels map[string]string
		want   []model.LegendEntry
	}{
		{"no labels", nil, []model.LegendEntry{
			{Kind: "aggregation", Label: "aggregation"}, {Kind: "composition", Label: "composition"}, {Kind: "inheritance", Label: "inheritance"}}},
		{"a label renames its row", map[string]string{"inheritance": "is a"}, []model.LegendEntry{
			{Kind: "aggregation", Label: "aggregation"}, {Kind: "composition", Label: "composition"}, {Kind: "inheritance", Label: "is a"}}},
		{"an empty label hides its row", map[string]string{"composition": ""}, []model.LegendEntry{
			{Kind: "aggregation", Label: "aggregation"}, {Kind: "inheritance", Label: "inheritance"}}},
		{"a label for an absent kind adds no row", map[string]string{"dependency": "uses", "aggregation": "has"}, []model.LegendEntry{
			{Kind: "aggregation", Label: "has"}, {Kind: "composition", Label: "composition"}, {Kind: "inheritance", Label: "inheritance"}}},
		{"every row hidden", map[string]string{"aggregation": "", "composition": "", "inheritance": ""}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.Legend = &model.Legend{Labels: tc.labels}
			assert.Equal(t, tc.want, lay(t, g, screen(), model.Down).Legend)
		})
	}
}

func TestLayout_CarriesTheEdgeStyle(t *testing.T) {
	g := graph(t, nil, "a->b")
	g.Nodes[0].Color = "red"
	g.Edges[0].Style, g.Edges[0].Direction, g.Edges[0].Color = model.EdgeDashed, model.EdgeBoth, "blue"
	pg := lay(t, g, screen(), model.Down)
	assert.Equal(t, "red", pg.Nodes[0].Color)
	e := pg.Edges[0]
	assert.Equal(t, [3]any{model.EdgeDashed, model.EdgeBoth, "blue"}, [3]any{e.Style, e.Direction, e.Color})
}

func TestLayout_Errors(t *testing.T) {
	g := graph(t, nil, "a->b")
	g.Groups = []model.Group{{ID: "one", Contains: []string{"a"}}, {ID: "two", Contains: []string{"a"}}}
	_, err := Layout(context.Background(), g, screen(), nil)
	assert.ErrorContains(t, err, "node a is in two groups")
}

func TestForText_ResolvesAuto(t *testing.T) {
	g := graph(t, nil, "a->b", "c", "d")
	g.Direction = model.Auto
	tg, cfg := ForText(context.Background(), g)
	assert.Equal(t, model.Right, tg.Direction)
	assert.Equal(t, TextConfig(model.Right), cfg)
	_, err := Layout(context.Background(), tg, cfg, nil)
	assert.NoError(t, err)
}

func last(ps []model.Point) model.Point { return ps[len(ps)-1] }

func TestLayout_StopsWhenTheContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g := model.Graph{Direction: model.Down,
		Nodes: []model.Node{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
		Edges: []model.Edge{{ID: "a->b#0", From: "a", To: "b"}}}
	_, err := Layout(ctx, g, screen(), nil)
	assert.ErrorIs(t, err, context.Canceled)
}

// TestDebugRecords_ReportWhatTheirStageDid pins the values of the records
// the nesting and the anchoring write, one subtest per record beside a
// control: level_arranged logs the root level's content box, as each
// group's level logs its box (S9); previous_applied's missing lists the
// scope's entries the level lacks, never the slots of an edge whose
// dummies the level still holds on a row that no kept node maps to a
// previous layer (S13).
func TestDebugRecords_ReportWhatTheirStageDid(t *testing.T) {
	t.Run("level_arranged logs the root level's content box", func(t *testing.T) {
		// Without edge labels or a title, the layout is the root level's
		// content box in its margins (S11). The control: g's level logs
		// its box.
		cfg := screen()
		for _, tc := range []struct {
			name string
			g    model.Graph
		}{
			{"flat", graph(t, nil, "x->a", "a->b", "b->y", "x->y")},
			{"grouped", grouped(graph(t, nil, "x->a", "a->b", "b->y", "x->y"), model.Group{ID: "g", Label: "G", Contains: []string{"a", "b"}})},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, buf := layoutdbgtest.Capture()
				pg, err := Layout(ctx, tc.g, cfg, nil)
				require.NoError(t, err)
				arranged := map[string]map[string]any{}
				for _, r := range layoutdbgtest.Records(t, buf) {
					if r["decision"] == "level_arranged" {
						arranged[r["container"].(string)] = r
					}
				}
				require.Len(t, arranged, 1+len(tc.g.Groups), "a record per level")
				for _, gr := range tc.g.Groups {
					box := group(t, pg, gr.ID)
					assert.InDelta(t, box.Width, arranged[gr.ID]["width"], 1e-9, "the control: %s's level logs its box's width", gr.ID)
					assert.InDelta(t, box.Height, arranged[gr.ID]["height"], 1e-9, "the control: %s's level logs its box's height", gr.ID)
				}
				assert.InDelta(t, pg.Width-2*cfg.MarginX, arranged[""]["width"], 1e-9, "the root level's content width")
				assert.InDelta(t, pg.Height-2*cfg.MarginY, arranged[""]["height"], 1e-9, "the root level's content height")
			})
		}
	})

	t.Run("previous_applied's missing leaves out the slots of dummies the level holds", func(t *testing.T) {
		// The previous layout's b and c are gone; m and n, new, take their
		// layers, where a and d keep theirs, so a->d still passes layers 1
		// and 2, on rows that no kept node maps to a previous layer. The
		// control: b and c are missing, and so, when c's row is gone and
		// a->d's one dummy finds its slot on layer 1, is its slot on 2.
		prev := lay(t, graph(t, nil, "a->b", "b->c", "c->d", "a->d"), screen(), model.Down).LayoutHints
		require.ElementsMatch(t, []string{"a", "b", "c", "d", "a->d#0@1", "a->d#0@2"}, slices.Collect(maps.Keys(prev.Scopes[""].Order)))

		_, recs := anchored(t, graph(t, nil, "a->m", "m->n", "n->d", "a->d"), screen(), prev)
		applied := record(recs, "previous_applied", "")
		require.NotNil(t, applied)
		require.Equal(t, []string{"a", "d"}, strs(applied["known"]), "a and d keep their layers")
		require.Equal(t, []string{"m", "n"}, strs(applied["new"]))
		assert.Equal(t, []string{"b", "c"}, strs(applied["missing"]), "a->d's dummies are not missing")

		pg, recs := anchored(t, graph(t, nil, "a->b", "b->d", "a->d"), screen(), prev)
		require.Contains(t, pg.LayoutHints.Scopes[""].Order, "a->d#0@1", "a->d's one dummy")
		assert.Equal(t, []string{"a->d#0@2", "c"}, strs(record(recs, "previous_applied", "")["missing"]), "the control")
	})
}
