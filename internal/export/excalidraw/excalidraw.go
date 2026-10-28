// Package excalidraw exports a laid-out diagram as Excalidraw v2 JSON: a
// PositionedGraph, a flow or a class diagram, or a PositionedSequence.
package excalidraw

import (
	"encoding/json"
	"slices"

	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

// Export converts a PositionedGraph to an Excalidraw v2 JSON file, ending in
// a newline. d is nil for a plain export; a diff export paints each
// element in its status, as the SVG does, its own color setting only its
// fill, and draws the change list below the diagram.
func Export(pg *model.PositionedGraph, th theme.Theme, d *export.Diff) ([]byte, error) {
	b := builder{
		th:           th,
		d:            d,
		elements:     make([]element, 0, len(pg.Nodes)*2+len(pg.Edges)*2),
		nodeGroupIDs: make(map[string][]string),
	}

	// Build membership maps.
	nodeMembership := make(map[string]string)
	groupMembership := make(map[string]string)
	for _, g := range pg.Groups {
		for _, nid := range g.Contains {
			nodeMembership[nid] = g.ID
		}
		for _, cid := range g.Children {
			groupMembership[cid] = g.ID
		}
	}

	// Build groupIds chains for each group (inner first, then outer).
	groupChains := make(map[string][]string)
	for _, g := range pg.Groups {
		chain := []string{g.ID}
		cur := g.ID
		for {
			parent, ok := groupMembership[cur]
			if !ok {
				break
			}
			chain = append(chain, parent)
			cur = parent
		}
		groupChains[g.ID] = chain
	}

	// Assign groupIds to nodes.
	for _, n := range pg.Nodes {
		if gid, ok := nodeMembership[n.ID]; ok {
			b.nodeGroupIDs[n.ID] = groupChains[gid]
		}
	}

	// Collect which shapes each arrow binds to, so we can set boundElements on shapes.
	shapeBoundArrows := make(map[string][]boundRef)

	// Emit the group frames first, outer before inner, behind every node.
	byDepth := slices.Clone(pg.Groups)
	slices.SortStableFunc(byDepth, func(a, c model.PositionedGroup) int { return a.Depth - c.Depth })
	for _, g := range byDepth {
		b.addGroupFrame(g, groupChains[g.ID])
	}

	// Emit nodes (shape + text pairs, or a class's record box).
	for _, n := range pg.Nodes {
		gids := b.nodeGroupIDs[n.ID]
		if n.Members != nil {
			b.addClass(n, gids)
			continue
		}
		b.addNode(n, gids)
	}

	// Emit edges (arrow + optional label text).
	for i, e := range pg.Edges {
		arrow, label := arrowID(i, e), arrowLabelID(i, e)

		// Track bindings on the source/target shapes.
		shapeBoundArrows[shapeID(e.From)] = append(shapeBoundArrows[shapeID(e.From)], boundRef{ID: arrow, Type: "arrow"})
		if e.To != e.From { // a self-loop binds its shape once
			shapeBoundArrows[shapeID(e.To)] = append(shapeBoundArrows[shapeID(e.To)], boundRef{ID: arrow, Type: "arrow"})
		}

		b.addEdge(e, arrow, label)
	}

	// Emit group labels last, in front of the arrows (C13). They follow the
	// edge labels too, which stay right after their arrows as bound text;
	// C14.1 keeps a label off a title box, so at most a backing's pad can
	// touch one.
	for _, g := range pg.Groups {
		if g.Label != "" {
			b.addGroupLabel(g, groupChains[g.ID])
		}
	}

	b.addLegend(pg.Legend, pg.Height)
	b.addDiagramTitle(pg.Title, pg.Width, th.Node.Font)
	b.addChangeRows(d.Rows(pg.Height, pg.Legend, th))

	// Patch shapes with arrow boundElements.
	for idx := range b.elements {
		el := &b.elements[idx]
		if refs, ok := shapeBoundArrows[el.ID]; ok {
			el.BoundElements = append(el.BoundElements, refs...)
		}
	}

	return marshal(b.elements)
}

// marshal writes elements as an Excalidraw v2 file, ending in a newline.
func marshal(elements []element) ([]byte, error) {
	doc := document{
		Type:     "excalidraw",
		Version:  2,
		Elements: elements,
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// --- Types ---

type document struct {
	Type     string    `json:"type"`
	Version  int       `json:"version"`
	Elements []element `json:"elements"`
}

type element struct {
	Type            string     `json:"type"`
	ID              string     `json:"id"`
	X               float64    `json:"x"`
	Y               float64    `json:"y"`
	Width           float64    `json:"width"`
	Height          float64    `json:"height"`
	StrokeColor     string     `json:"strokeColor"`
	BackgroundColor string     `json:"backgroundColor"`
	FillStyle       string     `json:"fillStyle"`
	StrokeWidth     float64    `json:"strokeWidth"`
	Roughness       int        `json:"roughness"`
	Opacity         int        `json:"opacity"`
	Angle           float64    `json:"angle"`
	Seed            int        `json:"seed"`
	Version         int        `json:"version"`
	IsDeleted       bool       `json:"isDeleted"`
	BoundElements   []boundRef `json:"boundElements"`
	GroupIDs        []string   `json:"groupIds"`
	Roundness       *roundness `json:"roundness,omitempty"`
	ContainerID     *string    `json:"containerId"`

	// Text-specific fields.
	Text          string `json:"text,omitempty"`
	FontSize      int    `json:"fontSize,omitempty"`
	FontFamily    int    `json:"fontFamily,omitempty"`
	TextAlign     string `json:"textAlign,omitempty"`
	VerticalAlign string `json:"verticalAlign,omitempty"`
	// LineHeight is the line height as a multiple of FontSize, set only
	// on a record box's text; Excalidraw takes 1.25 without it.
	LineHeight float64 `json:"lineHeight,omitempty"`

	// Arrow-specific fields.
	Points         [][]float64 `json:"points,omitempty"`
	StartBinding   *binding    `json:"startBinding"`
	EndBinding     *binding    `json:"endBinding"`
	StartArrowhead *string     `json:"startArrowhead"`
	EndArrowhead   *string     `json:"endArrowhead"`
	StrokeStyle    string      `json:"strokeStyle,omitempty"`
}

type boundRef struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type binding struct {
	ElementID string  `json:"elementId"`
	Focus     float64 `json:"focus"`
	Gap       float64 `json:"gap"`
}

// roundness rounds a shape's corners. Type 3 is Excalidraw's adaptive
// radius: Value px (32 when unset), or a quarter of the shorter side when
// that is less.
type roundness struct {
	Type  int     `json:"type"`
	Value float64 `json:"value,omitempty"`
}
