package layered

import (
	"context"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/layout/contract"
	"github.com/oxforge/diago/internal/layoutdbg/layoutdbgtest"
	"github.com/oxforge/diago/internal/model"
	textrender "github.com/oxforge/diago/internal/render/text"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayout_TextLabelsAreDrawnOnTheirBoxes(t *testing.T) {
	// web and cli, in a titled group, feed api above them under UP
	// (the flow-client-server example, pared down). Beside the middle of
	// its wire's first run, web's label would straddle the group's top
	// border row and the row above it, and the text renderer, finding the
	// frame on the border row, would draw it a row up. In the text profile
	// a label's box is whole cells, clear of every cell drawn there (S10),
	// so the renderer draws the label on it (C14.5): it takes the row next
	// to its wire's lane, left of the wire's last run
	g := model.Graph{Direction: model.Up,
		Nodes: []model.Node{
			{ID: "web", Label: "Web", Shape: model.ShapeRect}, {ID: "cli", Label: "CLI", Shape: model.ShapeRect},
			{ID: "api", Label: "API", Shape: model.ShapeRect},
		},
		Edges:  []model.Edge{{ID: "web->api#0", From: "web", To: "api", Label: "HTTPS"}, {ID: "cli->api#0", From: "cli", To: "api"}},
		Groups: []model.Group{{ID: "clients", Label: "Clients", Contains: []string{"web", "cli"}}},
	}
	pg := layText(t, g) // the text contract holds: the box is whole cells, clear of every frame side and wire (C14)
	web := edge(t, pg, "web->api#0")
	require.NotNil(t, web.LabelPos)
	assert.False(t, web.LabelUnresolved)
	left, top := web.LabelPos.X-web.LabelWidth/2, web.LabelPos.Y-web.LabelHeight/2
	assert.Equal(t, [2]float64{8 * cellW, 5 * cellH}, [2]float64{left, top}, "columns 8..12 of row 5, the row above the lane, a blank column left of the last run")
}

func TestLayout_ClientServerTextLabelsSitByTheirWires(t *testing.T) {
	// under RIGHT and LEFT the gap between the two frames is narrower than
	// "HTTPS" and its blanks. A text label takes the row next to a wire
	// along its row, covers a frame side that crosses its row when its
	// ring holds no clear spot, and stays in its edge's group (S10): web's
	// and cli's labels stay by their wires, not four rows away outside the
	// frames, and "/assets/*" stays in Services
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg := layText(t, clientServer(dir))
			var services model.PositionedGroup
			for _, gr := range pg.Groups {
				if gr.ID == "services" {
					services = gr
				}
			}
			for _, id := range []string{"web->proxy#0", "cli->proxy#0", "proxy->assets#0"} {
				e := edge(t, pg, id)
				require.NotNil(t, e.LabelPos, id)
				assert.False(t, e.LabelUnresolved, id)
				b := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
				assert.InDelta(t, cellH/2, gapTo(b, e.Points), 1e-6, "%s: on the row next to its wire", id)
			}
			e := edge(t, pg, "proxy->assets#0")
			assert.True(t, e.LabelPos.X-e.LabelWidth/2 > services.X && e.LabelPos.X+e.LabelWidth/2 < services.X+services.Width &&
				e.LabelPos.Y-e.LabelHeight/2 > services.Y && e.LabelPos.Y+e.LabelHeight/2 < services.Y+services.Height,
				"/assets/* inside Services")
		})
	}
}

func TestHomes_PicksTheInnermostGroupHoldingBothEnds(t *testing.T) {
	// depth as the groups carry it: 1 top-level, 2 nested. outer holds
	// inner (a, b) and the node c directly; other holds d (S10)
	outer := model.PositionedGroup{ID: "outer", Contains: []string{"c"}, Children: []string{"inner"}, Depth: 1}
	inner := model.PositionedGroup{ID: "inner", Contains: []string{"a", "b"}, Depth: 2}
	other := model.PositionedGroup{ID: "other", Contains: []string{"d"}, Depth: 1}
	for _, tc := range []struct {
		name   string
		groups []model.PositionedGroup
		a, b   string
		want   string // the group's id, "" for none
	}{
		{"both in inner, outer listed first", []model.PositionedGroup{outer, inner, other}, "a", "b", "inner"},
		{"both in inner, outer listed second", []model.PositionedGroup{inner, outer, other}, "a", "b", "inner"},
		{"one in inner, one in outer, outer first", []model.PositionedGroup{outer, inner, other}, "a", "c", "outer"},
		{"one in inner, one in outer, outer second", []model.PositionedGroup{inner, outer, other}, "a", "c", "outer"},
		{"ends in no common group", []model.PositionedGroup{outer, inner, other}, "a", "d", ""},
		{"an end in no group", []model.PositionedGroup{outer, inner, other}, "a", "z", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, ok := homes(tc.groups)(tc.a, tc.b)
			if tc.want == "" {
				assert.False(t, ok)
				return
			}
			require.True(t, ok)
			assert.Equal(t, tc.want, tc.groups[k].ID)
		})
	}
}

func TestLayout_TextANestedGroupsLabelStaysInsideTheInnerFrame(t *testing.T) {
	// a and b lie in inner, nested in outer beside the node c; the edge
	// a->b has both ends in inner, so in text its label stays inside
	// inner's frame, one cell clear of each side, resolved (S10)
	for _, dir := range []model.Direction{model.Down, model.Right} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, nil, "a->b", "c->a", "c->b")
			g.Direction = dir
			g.Edges[0].Label = "long label"
			g.Groups = []model.Group{
				{ID: "outer", Label: "Outer", Contains: []string{"c"}, Children: []string{"inner"}, Depth: 1},
				{ID: "inner", Label: "Inner", Contains: []string{"a", "b"}, Depth: 2},
			}
			pg := layText(t, g)
			e := edge(t, pg, g.Edges[0].ID)
			require.NotNil(t, e.LabelPos)
			assert.False(t, e.LabelUnresolved)
			in := group(t, pg, "inner")
			assert.GreaterOrEqual(t, e.LabelPos.X-e.LabelWidth/2, in.X+cellW, "left")
			assert.LessOrEqual(t, e.LabelPos.X+e.LabelWidth/2, in.X+in.Width-cellW, "right")
			assert.GreaterOrEqual(t, e.LabelPos.Y-e.LabelHeight/2, in.Y+cellH, "top")
			assert.LessOrEqual(t, e.LabelPos.Y+e.LabelHeight/2, in.Y+in.Height-cellH, "bottom")
		})
	}
}

// gapTo is the distance from box b, left/top/right/bottom, to the nearest
// segment of route.
func gapTo(b [4]float64, route []model.Point) float64 {
	d := math.Inf(1)
	for i := 0; i+1 < len(route); i++ {
		p, q := route[i], route[i+1]
		dx := max(b[0]-max(p.X, q.X), min(p.X, q.X)-b[2], 0)
		dy := max(b[1]-max(p.Y, q.Y), min(p.Y, q.Y)-b[3], 0)
		d = min(d, math.Hypot(dx, dy))
	}
	return d
}

// nearerOther is how much nearer than its own wire the nearest wire of
// another edge lies to box b, a label of edge i in pg: positive when a
// reader would take the label for the other edge's (S10).
func nearerOther(pg *model.PositionedGraph, i int, b [4]float64) float64 {
	other := math.Inf(1)
	for j, e := range pg.Edges {
		if j != i {
			other = min(other, gapTo(b, e.Points))
		}
	}
	return gapTo(b, pg.Edges[i].Points) - other
}

func TestLayout_ASidewaysFanOutsLabelsSitBesideTheirWires(t *testing.T) {
	// gw fans out to four services under RIGHT and LEFT, each wire
	// labelled. A label's length lies along the flow there, longer than
	// any run between the two layers, so no run holds a label. Each
	// slides beside its own wire, past a turn or beside a jog, clear,
	// within the eight rings of the slide, where no other wire lies
	// nearer: "/billing" sits under billing's last run, not 12 from its
	// own wire and 4 from search's (S10)
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := graph(t, nil, "gw->users", "gw->orders", "gw->billing", "gw->search")
			g.Direction = dir
			for i := range g.Edges {
				g.Edges[i].Label = "/" + g.Edges[i].To
			}
			cfg := screen()
			pg := lay(t, g, cfg, dir)
			for i, e := range pg.Edges {
				require.NotNil(t, e.LabelPos, e.ID)
				assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
				b := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
				assert.LessOrEqual(t, gapTo(b, e.Points), 8*cfg.LabelGap, "%s: beside its own wire", e.ID)
				assert.LessOrEqual(t, nearerOther(pg, i, b), cfg.OwnSlack, "%s: another wire lies nearer", e.ID)
			}
		})
	}
}

// clientServer is the flow-client-server example under dir: three clients in a group feed a reverse proxy in another,
// which fans out to three services, two of them backed by one database.
func clientServer(dir model.Direction) model.Graph {
	return model.Graph{
		Direction: dir,
		Nodes: []model.Node{
			{ID: "web", Label: "Web Client", Shape: model.ShapeRounded}, {ID: "mobile", Label: "Mobile Client", Shape: model.ShapeRounded},
			{ID: "cli", Label: "CLI Client", Shape: model.ShapeRounded}, {ID: "proxy", Label: "Reverse Proxy", Shape: model.ShapeHexagon},
			{ID: "server", Label: "App Server", Shape: model.ShapeRect}, {ID: "auth", Label: "Auth Service", Shape: model.ShapeRect},
			{ID: "assets", Label: "Assets Service", Shape: model.ShapeRect}, {ID: "db", Label: "Database", Shape: model.ShapeCylinder},
		},
		Edges: []model.Edge{
			{ID: "web->proxy#0", From: "web", To: "proxy", Label: "HTTPS"},
			{ID: "mobile->proxy#0", From: "mobile", To: "proxy", Label: "HTTPS"},
			{ID: "cli->proxy#0", From: "cli", To: "proxy", Label: "HTTPS"},
			{ID: "proxy->server#0", From: "proxy", To: "server", Label: "/api/*", Direction: model.EdgeBoth},
			{ID: "proxy->auth#0", From: "proxy", To: "auth", Label: "/auth/*", Direction: model.EdgeBoth},
			{ID: "proxy->assets#0", From: "proxy", To: "assets", Label: "/assets/*", Direction: model.EdgeBoth},
			{ID: "server->db#0", From: "server", To: "db", Label: "query/result", Direction: model.EdgeBoth},
			{ID: "auth->db#0", From: "auth", To: "db", Label: "query/result", Direction: model.EdgeBoth},
		},
		Groups: []model.Group{
			{ID: "clients", Label: "Clients", Contains: []string{"web", "mobile", "cli"}},
			{ID: "services", Label: "Services", Contains: []string{"proxy", "server", "auth", "assets", "db"}},
		},
	}
}

func TestLayout_ClientServerSidewaysLabelsNameTheirOwnWires(t *testing.T) {
	// flow-client-server under RIGHT and LEFT, proxy->auth labelled
	// "/oauth/*", a little longer than the example's "/auth/*", so that on
	// the first layout no spot beside its own wire is clear: 24 from its
	// own wire and 18.6 from proxy->assets', it would read as that edge's,
	// and it falls back (S10). Its wire is straight between proxy and
	// auth, shorter than it, so S8 keeps room for it and lays the graph
	// out again (Label room), where it resolves. Every label sits where no
	// other wire lies nearer than its own, beyond the slack
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := clientServer(dir)
			for i := range g.Edges {
				if g.Edges[i].ID == "proxy->auth#0" {
					g.Edges[i].Label = "/oauth/*"
				}
			}
			cfg := screen()
			pg, kept := layKept(t, g, cfg, dir)
			assert.Equal(t, []bool{true}, kept, "the run laid out again for proxy->auth's room wins")
			for i, e := range pg.Edges {
				require.NotNil(t, e.LabelPos, e.ID)
				assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
				b := [4]float64{e.LabelPos.X - e.LabelWidth/2, e.LabelPos.Y - e.LabelHeight/2, e.LabelPos.X + e.LabelWidth/2, e.LabelPos.Y + e.LabelHeight/2}
				assert.LessOrEqual(t, nearerOther(pg, i, b), cfg.OwnSlack+1e-6, "%s: another wire lies nearer", e.ID)
			}
		})
	}
}

// layText lays g out under the text profile and checks the result against
// the contract's text limits.
func layText(t *testing.T, g model.Graph) *model.PositionedGraph {
	t.Helper()
	pg, err := Layout(context.Background(), g, TextConfig(g.Direction), nil)
	require.NoError(t, err)
	for _, v := range contract.Check(pg, contract.Options{Limits: contract.TextLimits(g.Direction), Direction: g.Direction, EdgeIDs: ids(g), Text: true}) {
		t.Errorf("text: %s %s: %s", v.Rule, v.Subject, v.Detail)
	}
	return pg
}

func TestLayout_ClientServerTextQueryResultWiresMirror(t *testing.T) {
	// server and auth sit either side of db, every wire unlabelled, so
	// that each face spreads for its ends alone (a labelled fan keeps room
	// for its labels and its wires then run straight, S8 Shape ports), and
	// under RIGHT and LEFT
	// their wires into db jog exactly the in-lane gap apart in text. They
	// share one lane, so both turn at one flow coordinate and mirror each
	// other about db's center across the flow (S8 Lanes), rather than
	// auth's turning two columns past server's. Under DOWN and UP db is
	// an even number of columns wide: its two ports fall on the lines
	// between cells and take the cells farther from its middle, so they
	// still mirror about its center (S8 Shape ports), while server's and
	// auth's lone ports each take the cell right of their middle line
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg := layText(t, unlabelled(clientServer(dir)))
			s, a := edge(t, pg, "server->db#0").Points, edge(t, pg, "auth->db#0").Points
			require.Len(t, s, 4)
			require.Len(t, a, 4)
			var db model.PositionedNode
			for _, n := range pg.Nodes {
				if n.ID == "db" {
					db = n
				}
			}
			flow := func(p model.Point) float64 { along, _ := flowAxis(p, dir); return along }
			across := func(p model.Point) float64 { _, c := flowAxis(p, dir); return c }
			center := across(model.Point{X: db.X, Y: db.Y})
			assert.InDelta(t, flow(s[1]), flow(a[1]), 1e-6, "one lane")
			assert.InDelta(t, center, (across(s[3])+across(a[3]))/2, 1e-6, "ports mirrored about db")
			if dir == model.Down || dir == model.Up {
				return
			}
			assert.InDelta(t, center, (across(s[0])+across(a[0]))/2, 1e-6, "sources mirrored about db")
		})
	}
}

// unlabelled is g with every edge label cleared.
func unlabelled(g model.Graph) model.Graph {
	g.Edges = slices.Clone(g.Edges)
	for i := range g.Edges {
		g.Edges[i].Label = ""
	}
	return g
}

func TestLayout_ASidewaysCardinalityInACrowdFollowsItsRoute(t *testing.T) {
	// fleet, depot and chargeable relate to truck under RIGHT
	// (the class-relations example, pared down).
	// depot's wire turns into truck on a last run 24 px long, 16 px below
	// fleet's wire: every spot one to three steps from its end meets
	// truck, a wire or fleet's cardinality, placed first, so depot's
	// "0..*" follows its route around the turn, clear, within four rings
	// of it (S10), rather than falling back to its least overlap. Every
	// cardinality lies nearer its own wire than another's, beyond the
	// slack. On the first layout fleet's "1..*", between chargeable's wire
	// and depot's 16 px either side of its own, finds no such spot and
	// falls back; its wire is straight, so S8 spreads truck's in-face for
	// it and lays the graph out again (Label room), where it resolves
	record := func(id, label string, attrs ...string) model.Node {
		m := &model.Members{}
		for _, a := range attrs {
			m.Attributes = append(m.Attributes, model.Member{Visibility: "-", Text: a})
		}
		return model.Node{ID: id, Label: label, Members: m}
	}
	g := model.Graph{Direction: model.Right,
		Nodes: []model.Node{record("truck", "Truck", "payload: t"), record("chargeable", "Chargeable"), record("fleet", "Fleet", "name: string"), record("depot", "Depot")},
		Edges: []model.Edge{
			{ID: "truck->chargeable#0", From: "chargeable", To: "truck", Relation: model.RelationRealization},
			{ID: "fleet->truck#0", From: "fleet", To: "truck", Relation: model.RelationComposition, FromCard: "1", ToCard: "1..*"},
			{ID: "depot->truck#0", From: "depot", To: "truck", Relation: model.RelationAggregation, ToCard: "0..*"},
		},
	}
	cfg := screen()
	pg, kept := layKept(t, g, cfg, model.Right)
	assert.Equal(t, []bool{true}, kept, "the run laid out again for fleet's 1..*'s room wins")
	for i, e := range pg.Edges {
		for _, c := range []*model.EndLabel{e.FromCard, e.ToCard} {
			if c == nil {
				continue
			}
			require.NotNil(t, c.Pos, "%s %s", e.ID, c.Text)
			assert.False(t, c.Unresolved, "%s %s: unresolved", e.ID, c.Text)
			b := [4]float64{c.Pos.X - c.Width/2, c.Pos.Y - c.Height/2, c.Pos.X + c.Width/2, c.Pos.Y + c.Height/2}
			assert.LessOrEqual(t, gapTo(b, e.Points), 4*cfg.CardStep, "%s %s: beside its own wire", e.ID, c.Text)
			assert.LessOrEqual(t, nearerOther(pg, i, b), cfg.OwnSlack+1e-6, "%s %s: another wire lies nearer", e.ID, c.Text)
		}
	}
}

func TestLayout_ClientServerTextCrossesTheBorderStraight(t *testing.T) {
	// under RIGHT and LEFT the proxy's three in-ports sit one row apart in
	// text. The Services level's terminals keep the terminal gap, one
	// row, so each terminal sits on its port, and the wires jog only
	// between the frames, as on screen (S7, S9, S14); the lane gap, two
	// rows, would make web's and cli's wires jog again inside Services,
	// four bends each
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			pg := layText(t, clientServer(dir))
			for _, id := range []string{"web->proxy#0", "cli->proxy#0"} {
				assert.Len(t, edge(t, pg, id).Points, 4, "%s: two bends", id)
			}
			assert.Len(t, edge(t, pg, "mobile->proxy#0").Points, 2, "mobile: straight")
		})
	}
}

func TestLayout_TextALabelLeavesAGroupTooNarrowForIt(t *testing.T) {
	// api and db stacked in Backend, a group as narrow as its nodes, and
	// a class package as narrow around order and item: no spot inside the
	// frame fits the label. The ladder runs again without the group (S10
	// Text cells), so the label is drawn rather than left unresolved for
	// the text renderer to drop
	flow := model.Graph{
		Nodes: []model.Node{{ID: "c", Label: "Client", Shape: model.ShapeRect}, {ID: "a", Label: "API", Shape: model.ShapeRect},
			{ID: "b", Label: "DB", Shape: model.ShapeCylinder}},
		Edges:  []model.Edge{{ID: "c->a#0", From: "c", To: "a"}, {ID: "a->b#0", From: "a", To: "b", Label: "HTTPS"}},
		Groups: []model.Group{{ID: "g", Label: "Backend", Contains: []string{"a", "b"}}},
	}
	class := model.Graph{
		Nodes:  []model.Node{{ID: "order", Label: "Order", Members: &model.Members{}}, {ID: "item", Label: "Item", Members: &model.Members{}}},
		Edges:  []model.Edge{{ID: "order->item#0", From: "order", To: "item", Label: "contains", Relation: model.RelationComposition}},
		Groups: []model.Group{{ID: "sales", Label: "Sales", Contains: []string{"order", "item"}}},
	}
	for _, tc := range []struct {
		name string
		g    model.Graph
		edge string
	}{{"flow", flow, "a->b#0"}, {"class", class, "order->item#0"}} {
		for _, dir := range []model.Direction{model.Down, model.Up} {
			t.Run(tc.name+"/"+dir.String(), func(t *testing.T) {
				g := tc.g
				g.Direction = dir
				pg := layText(t, g)
				e := edge(t, pg, tc.edge)
				require.NotNil(t, e.LabelPos)
				assert.False(t, e.LabelUnresolved, "resolved")
			})
		}
	}
}

// TestLayout_ATextLabelIsDrawnNearestItsOwnWire pins S10 (Text cells) in
// the text profile, in every direction: every label and cardinality
// resolves, the text contract holds, the renderer draws every one, and
// none is drawn nearer another edge's wire than its own, measured on the
// cells the art draws (probeMisreadBoxes): each line's own cells and the
// cells a wire is drawn in, a wire on a cell boundary in the cell right
// of it or below it, a row counting twice a column. The cases are labels
// S10 resolved where the art drew another wire nearer while S10 measured
// in the engine's cells: beside two nested self-loops, "complete" under
// RIGHT and "connected" under LEFT, one blank column from a loop's leg
// and a blank row from their own wire; a class's relation label among
// cardinalities, "keeps" under LEFT, one blank column from Dog->Animal's
// wire and a blank row from its own; and labels of two lines beside the
// loops, "write\norder row" on connecting's wire and the inner loop's
// "\norder row", whose blank first line has no cells: S10, measuring the
// whole box, left its drawn line beside the outer loop's bottom under
// RIGHT and LEFT, nearer that loop than its own. The controls: the same
// specs under DOWN and UP, where every label was drawn nearest its own
// wire already.
func TestLayout_ATextLabelIsDrawnNearestItsOwnWire(t *testing.T) {
	for _, c := range []struct {
		name  string
		path  string
		parse func([]byte) (*model.Graph, error)
	}{
		{"beside nested self-loops", "testdata/labels-beside-two-nested-self-loops.json", schema.ParseFlow},
		{"a relation label", "testdata/a-relation-label-beside-another-relations-wire.json", schema.ParseClass},
		{"labels of two lines", "testdata/labels-of-two-lines-beside-two-nested-self-loops.json", schema.ParseFlow},
	} {
		for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
			t.Run(c.name+"_"+dir.String(), func(t *testing.T) {
				g := hemmedGraph(t, c.path, c.parse, "", "", dir)
				pg := layText(t, g)
				boxes := probeBoxes(pg)
				require.NotEmpty(t, boxes)
				for _, b := range boxes {
					assert.False(t, b.unresolved, "%s %q: unresolved", pg.Edges[b.edge].ID, b.text)
				}
				for _, m := range probeMisreadBoxes(pg, true) {
					t.Errorf("%s %q: drawn %.3g from %s's wire, nearer than its own, %.3g", pg.Edges[m.edge].ID, m.text, m.other, pg.Edges[m.by].ID, m.own)
				}
				res, err := textrender.Render(pg)
				require.NoError(t, err)
				assert.Empty(t, res.DroppedLabels, "no label dropped")
			})
		}
	}
}

// multiLineLabels is the pipeline's example of a multi-line edge label,
// laid out under dir: api, labelled "API\nGateway", writes to db along the
// edge write, labelled "write\norder".
func multiLineLabels(t *testing.T, dir model.Direction) model.Graph {
	t.Helper()
	raw, err := os.ReadFile("../../pipeline/testdata/multi-line-labels.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	g.Direction = dir
	return *g
}

// TestLayout_AMultiLineLabelGetsItsBox: an edge label or a cardinality
// broken at "\n" is placed as its block of lines (S10): the widest line
// by one line height per line on screen, by one row per line in text.
func TestLayout_AMultiLineLabelGetsItsBox(t *testing.T) {
	cfg := screen()
	lf := cfg.Size.LabelFont
	widest := func(lines ...string) float64 {
		w := 0.0
		for _, l := range lines {
			lw, _ := font.MeasureText(l, lf.Size, lf.Family)
			w = max(w, lw)
		}
		return w
	}
	t.Run("edge label", func(t *testing.T) {
		g := multiLineLabels(t, model.Down)
		e := edge(t, lay(t, g, cfg, model.Down), "write")
		require.NotNil(t, e.LabelPos)
		assert.InDelta(t, widest("write", "order"), e.LabelWidth, 1e-9, "the wider line")
		assert.InDelta(t, 2*font.LineHeight(lf.Size), e.LabelHeight, 1e-9, "two line heights")

		e = edge(t, layText(t, g), "write")
		require.NotNil(t, e.LabelPos)
		assert.Equal(t, [2]float64{5 * cellW, 2 * cellH}, [2]float64{e.LabelWidth, e.LabelHeight}, "five cells by two rows")
	})
	t.Run("cardinality", func(t *testing.T) {
		g := model.Graph{Direction: model.Down,
			Nodes: []model.Node{{ID: "order", Label: "Order", Members: &model.Members{}}, {ID: "item", Label: "Item", Members: &model.Members{}}},
			Edges: []model.Edge{{ID: "order->item#0", From: "order", To: "item", Relation: model.RelationAssociation, FromCard: "1", ToCard: "0..*\nitems"}},
		}
		e := edge(t, lay(t, g, cfg, model.Down), "order->item#0")
		require.NotNil(t, e.ToCard)
		assert.InDelta(t, widest("0..*", "items"), e.ToCard.Width, 1e-9, "the wider line")
		assert.InDelta(t, 2*font.LineHeight(lf.Size), e.ToCard.Height, 1e-9, "two line heights")
		assert.InDelta(t, font.LineHeight(lf.Size), e.FromCard.Height, 1e-9, "a one-line cardinality, the control")

		e = edge(t, layText(t, g), "order->item#0")
		require.NotNil(t, e.ToCard)
		assert.Equal(t, [2]float64{5 * cellW, 2 * cellH}, [2]float64{e.ToCard.Width, e.ToCard.Height}, "five cells by two rows")
		assert.Equal(t, [2]float64{cellW, cellH}, [2]float64{e.FromCard.Width, e.FromCard.Height}, "one cell by one row, the control")
	})
}

// TestLayout_AMultiLineLabelSidewaysReadsHorizontally: under RIGHT and
// LEFT a label's extents swap in the engine's frame and swap back as the
// frame turns (S10, S11), so in the output frame a block of lines still
// reads horizontally: the widest line across, one line height (one row)
// per line down.
func TestLayout_AMultiLineLabelSidewaysReadsHorizontally(t *testing.T) {
	cfg := screen()
	lf := cfg.Size.LabelFont
	ow, _ := font.MeasureText("order", lf.Size, lf.Family)
	ww, _ := font.MeasureText("write", lf.Size, lf.Family)
	for _, dir := range []model.Direction{model.Right, model.Left} {
		t.Run(dir.String(), func(t *testing.T) {
			g := multiLineLabels(t, dir)
			e := edge(t, lay(t, g, cfg, dir), "write")
			require.NotNil(t, e.LabelPos)
			assert.InDelta(t, max(ow, ww), e.LabelWidth, 1e-9, "the wider line across")
			assert.InDelta(t, 2*font.LineHeight(lf.Size), e.LabelHeight, 1e-9, "two line heights down")

			e = edge(t, layText(t, g), "write")
			require.NotNil(t, e.LabelPos)
			assert.Equal(t, [2]float64{5 * cellW, 2 * cellH}, [2]float64{e.LabelWidth, e.LabelHeight}, "five columns across, two rows down")
		})
	}
}

// acrossFrames lists the groups whose frame e's label box crosses: the
// box overlaps the group's box without lying inside it.
func acrossFrames(e model.PositionedEdge, groups []model.PositionedGroup) []string {
	if e.LabelPos == nil {
		return nil
	}
	x0, y0 := e.LabelPos.X-e.LabelWidth/2, e.LabelPos.Y-e.LabelHeight/2
	x1, y1 := x0+e.LabelWidth, y0+e.LabelHeight
	var out []string
	for _, g := range groups {
		overlaps := min(x1, g.X+g.Width)-max(x0, g.X) > noise && min(y1, g.Y+g.Height)-max(y0, g.Y) > noise
		inside := x0 >= g.X-noise && x1 <= g.X+g.Width+noise && y0 >= g.Y-noise && y1 <= g.Y+g.Height+noise
		if overlaps && !inside {
			out = append(out, g.ID)
		}
	}
	return out
}

// borderLabels is the set of edges whose label took a spot clear but for
// the group frames it covers (label_on_border, S10) in the run whose
// layout Layout returned: the second run's records (run: label_room)
// where label_room_kept says it won, else the first run's.
func borderLabels(t *testing.T, records []map[string]any) map[string]bool {
	t.Helper()
	run := ""
	for _, r := range records {
		if r["decision"] == "label_room_kept" && r["kept"] == true {
			run = "label_room"
		}
	}
	out := map[string]bool{}
	for _, r := range records {
		got, _ := r["run"].(string)
		if r["decision"] == "label_on_border" && r["what"] == "label" && got == run {
			out[r["edge"].(string)] = true
		}
	}
	return out
}

// TestLayout_AScreenLabelKeepsOffFramesWhenItCan: on screen a spot clear
// but for a group's frame wins only when no spot of its ring is clear, as
// in the text profile, and every frame counts, those the label's own wire
// crosses too (S10). In the example HTTPS's wire enters the Order services
// frame and the wires labelled "write\norder row" and
// "publish\nOrderPlaced", two lines each, leave it; beside the middles of
// their runs all three would cross the frame. Under DOWN and UP their
// rings hold clear spots, and no label crosses it. Under RIGHT and LEFT a
// label's length lies along a run between two layers: where every spot
// of its ring crosses the frame, the first of them wins, recorded as
// label_on_border in the run whose layout is returned, rather than a spot
// farther out or the least overlap. So in every direction no label is
// unresolved, and a label crosses a frame only where label_on_border
// records it. The controls: the text profile in every direction, which
// follows the same rule, under DOWN and UP with no label across the
// frame.
func TestLayout_AScreenLabelKeepsOffFramesWhenItCan(t *testing.T) {
	raw, err := os.ReadFile("testdata/labels-beside-a-group-frame.json")
	require.NoError(t, err)
	g, err := schema.ParseFlow(raw)
	require.NoError(t, err)
	for _, dir := range []model.Direction{model.Down, model.Up, model.Right, model.Left} {
		for _, text := range []bool{false, true} {
			name, cfg, lim := dir.String()+"_screen", screen(), contract.ScreenLimits()
			if text {
				name, cfg, lim = dir.String()+"_text", TextConfig(dir), contract.TextLimits(dir)
			}
			t.Run(name, func(t *testing.T) {
				g.Direction = dir
				ctx, log := layoutdbgtest.Capture()
				pg, err := Layout(ctx, *g, cfg, nil)
				require.NoError(t, err)
				for _, v := range contract.Check(pg, contract.Options{Limits: lim, Direction: dir, EdgeIDs: ids(*g), Text: text}) {
					t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
				}
				onBorder := borderLabels(t, layoutdbgtest.Records(t, log))
				upright := dir == model.Down || dir == model.Up
				for _, e := range pg.Edges {
					require.NotNil(t, e.LabelPos, e.ID)
					assert.False(t, e.LabelUnresolved, "%s: unresolved", e.ID)
					across := acrossFrames(e, pg.Groups)
					if upright {
						assert.Empty(t, across, "%s crosses a frame", e.ID)
					}
					if len(across) > 0 {
						assert.True(t, onBorder[e.ID], "%s crosses %v though its ring holds a clear spot", e.ID, across)
					}
				}
			})
		}
	}
}

// layKept is lay, also returning what each label_room_kept record says:
// whether the run laid out again for a label's room won (S8, Label room).
func layKept(t *testing.T, g model.Graph, cfg Config, dir model.Direction) (*model.PositionedGraph, []bool) {
	t.Helper()
	ctx, log := layoutdbgtest.Capture()
	pg, err := Layout(ctx, g, cfg, nil)
	require.NoError(t, err)
	for _, v := range contract.Check(pg, contract.Options{Limits: contract.ScreenLimits(), Direction: dir, EdgeIDs: ids(g)}) {
		t.Errorf("%s %s: %s", v.Rule, v.Subject, v.Detail)
	}
	var kept []bool
	for _, r := range layoutdbgtest.Records(t, log) {
		if r["decision"] == "label_room_kept" {
			kept = append(kept, r["kept"] == true)
		}
	}
	return pg, kept
}

// TestLayout_AFallbackLabelKeepsOffTheNodes pins S10's fallback on screen:
// a label left unresolved takes a spot of its own wire only where it
// covers nothing drawn but wires, so a reader never takes it for part of
// a node. In testdata/labels-crowded-around-a-gateway.json, under DOWN and
// UP, every spot of "charge card" (a->c) that reads as its own lies over
// Orders or another label: it takes the least overlap of all, on
// reconcile's wire, clear of every node. The control, "cancel\norder"
// (a->b's second edge), takes a spot of its own over its own wire alone,
// under the wire's turn and beside Orders, where the least overlap of all
// lies nearer another edge's wire than its own.
func TestLayout_AFallbackLabelKeepsOffTheNodes(t *testing.T) {
	for _, dir := range []model.Direction{model.Down, model.Up} {
		t.Run(dir.String(), func(t *testing.T) {
			g := hemmedGraph(t, "testdata/labels-crowded-around-a-gateway.json", schema.ParseFlow, "", "", dir)
			ctx, log := layoutdbgtest.Capture()
			pg, err := Layout(ctx, g, screen(), nil)
			require.NoError(t, err)
			own := map[string]any{}
			for _, r := range layoutdbgtest.Records(t, log) {
				if r["decision"] == "label_unresolved" {
					own[r["edge"].(string)] = r["own"]
					assert.Positive(t, r["overlap"], "%s: unresolved, so it overlaps", r["edge"])
				}
			}
			assert.Equal(t, map[string]any{"a->c#0": false, "a->b#1": true}, own, "charge card falls back to the least overlap, cancel order to a spot of its own")
			boxes := probeBoxes(pg)
			for _, b := range boxes {
				if !b.unresolved {
					continue
				}
				for _, n := range pg.Nodes {
					w := min(b.box[2], n.X+n.Width/2) - max(b.box[0], n.X-n.Width/2)
					h := min(b.box[3], n.Y+n.Height/2) - max(b.box[1], n.Y-n.Height/2)
					assert.False(t, w > 1e-6 && h > 1e-6, "%s %q lies over %s", pg.Edges[b.edge].ID, b.text, n.ID)
				}
				if pg.Edges[b.edge].ID == "a->b#1" {
					assert.LessOrEqual(t, nearerOther(pg, b.edge, b.box), screen().OwnSlack+1e-6, "cancel order reads as its own edge's")
				}
			}
		})
	}
}
