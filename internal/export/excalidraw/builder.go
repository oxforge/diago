package excalidraw

import (
	"math"
	"strings"

	"github.com/oxforge/diago/internal/font"
	"github.com/oxforge/diago/internal/model"
	"github.com/oxforge/diago/internal/theme"
)

type builder struct {
	th           theme.Theme
	elements     []element
	nodeGroupIDs map[string][]string
}

// canvasBackground is Excalidraw's default canvas color; the export sets
// no other.
const canvasBackground = "#ffffff"

// lineHeight is Excalidraw's line height: 1.25 times the font size.
const lineHeight = 1.25

// fontSize is the whole font size Excalidraw takes for a theme size.
func fontSize(size float64) int { return int(math.Round(size)) }

// textHeight is the height of text at a font size: its lines (it keeps its
// "\n") times the line height.
func textHeight(text string, size int) float64 {
	return float64(strings.Count(text, "\n")+1) * lineHeight * float64(size)
}

// textStyle is the font family and roughness every element takes from the
// theme: Excalidraw's hand-drawn face and roughness under a sketch theme,
// its plain face (2) and none otherwise.
func (b *builder) textStyle() (family, roughness int) {
	if b.th.Style == "sketch" {
		return 1, 1
	}
	return 2, 0
}

// addGroupFrame emits a group's frame: a rounded rectangle at its box with
// no fill, stroked in the group's accent as the draw.io swimlane is.
func (b *builder) addGroupFrame(g model.PositionedGroup, gids []string) {
	stroke := "#1e1e1e"
	if accent := b.th.Accent(g.Color); accent != "" {
		stroke = theme.DeriveColors(accent, b.th.Background, theme.ElementGroup).Stroke
	}
	_, rough := b.textStyle()
	b.elements = append(b.elements, element{
		Type:            "rectangle",
		ID:              groupFrameID(g.ID),
		X:               round(g.X),
		Y:               round(g.Y),
		Width:           round(g.Width),
		Height:          round(g.Height),
		StrokeColor:     stroke,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
		GroupIDs:        gids,
		Roundness:       &roundness{Type: 3},
	})
}

// addGroupLabel emits a text element for a group label, as tall as its
// lines, which it keeps: where the layout placed the title in
// its band, LabelOffset from the group's left side, its first line
// centered 16 px below its top, or above the group area when the layout
// left the title to the renderer. A backing rectangle in the canvas color
// comes first, as tall, 4 px wider than the title on each side, and gaps
// an arrow under it (C13): Excalidraw draws no group frame. LabelWidth
// only approximates the title as Excalidraw draws it, in its own font at
// 14. A title without its measured extents gets no backing.
func (b *builder) addGroupLabel(g model.PositionedGroup, gids []string) {
	strokeColor := "#1e1e1e"
	if accent := b.th.Accent(g.Color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, theme.ElementGroup)
		strokeColor = dc.Text
	}
	size := fontSize(b.th.Group.LabelFont.Size)
	family, rough := b.textStyle()
	h := textHeight(g.Label, size)
	x, y, w := g.X, g.Y-h, g.Width
	if g.LabelOffset > 0 {
		// 16 is TitleMid, the first line's middle below the group's top
		// side (the screen value, as in the SVG renderer); half a line
		// is lineHeight*size/2. LabelWidth is measured in the theme's
		// group font, the font the label is drawn in.
		x, y, w = g.X+g.LabelOffset, g.Y+16-lineHeight*float64(size)/2, g.LabelWidth
	}

	if g.LabelWidth > 0 {
		const pad = 4.0
		b.elements = append(b.elements, element{
			Type:            "rectangle",
			ID:              groupBackingID(g.ID),
			X:               round(x - pad),
			Y:               round(y),
			Width:           round(g.LabelWidth + 2*pad),
			Height:          h,
			StrokeColor:     "transparent",
			BackgroundColor: canvasBackground,
			FillStyle:       "solid",
			StrokeWidth:     0,
			Roughness:       0,
			Opacity:         100,
			Seed:            1,
			Version:         1,
			GroupIDs:        gids,
		})
	}
	b.elements = append(b.elements, element{
		Type:            "text",
		ID:              groupLabelID(g.ID),
		X:               round(x),
		Y:               round(y),
		Width:           round(w),
		Height:          h,
		Text:            g.Label,
		FontSize:        size,
		FontFamily:      family,
		TextAlign:       "left",
		VerticalAlign:   "middle",
		StrokeColor:     strokeColor,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     0,
		Roughness:       rough,
		Opacity:         100,
		Angle:           0,
		Seed:            1,
		Version:         1,
		IsDeleted:       false,
		GroupIDs:        gids,
		BoundElements:   nil,
	})
}

// addNode emits a shape element and a bound text element for a node.
func (b *builder) addNode(n model.PositionedNode, gids []string) {
	shapeKey := shapeID(n.ID)
	textKey := nodeTextID(n.ID)

	// Center-based to top-left conversion.
	ex := round(n.X - n.Width/2)
	ey := round(n.Y - n.Height/2)

	shapeType, rnd := mapShape(n.Shape)

	shapeStroke := "#1e1e1e"
	shapeBg := "transparent"
	textColor := "#1e1e1e"
	if accent := b.th.Accent(n.Color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, theme.ElementNode)
		shapeStroke = dc.Stroke
		shapeBg = dc.Fill
		textColor = dc.Text
	}

	_, rough := b.textStyle()
	shape := element{
		Type:            shapeType,
		ID:              shapeKey,
		X:               ex,
		Y:               ey,
		Width:           round(n.Width),
		Height:          round(n.Height),
		StrokeColor:     shapeStroke,
		BackgroundColor: shapeBg,
		FillStyle:       "solid",
		StrokeWidth:     2,
		Roughness:       rough,
		Opacity:         100,
		Angle:           0,
		Seed:            1,
		Version:         1,
		IsDeleted:       false,
		GroupIDs:        gids,
		BoundElements: []boundRef{
			{ID: textKey, Type: "text"},
		},
		Roundness: rnd,
	}
	b.elements = append(b.elements, shape)

	// The text is as tall as its lines, centered in the shape.
	size := fontSize(b.th.Node.Font.Size)
	family, _ := b.textStyle()
	th := textHeight(n.Label, size)
	text := element{
		Type:            "text",
		ID:              textKey,
		X:               ex,
		Y:               round(n.Y - th/2),
		Width:           round(n.Width),
		Height:          round(th),
		Text:            n.Label,
		FontSize:        size,
		FontFamily:      family,
		TextAlign:       "center",
		VerticalAlign:   "middle",
		StrokeColor:     textColor,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     0,
		Roughness:       rough,
		Opacity:         100,
		Angle:           0,
		Seed:            1,
		Version:         1,
		IsDeleted:       false,
		ContainerID:     &shapeKey,
		GroupIDs:        gids,
	}
	b.elements = append(b.elements, text)
}

// addEdge emits an arrow element and an optional bound label text element
// for an edge, then a relation's cardinalities.
func (b *builder) addEdge(e model.PositionedEdge, arrowID, labelID string) {
	startBinding, endBinding := arrowBindings(e)

	var arrowX, arrowY float64
	var points [][]float64
	if len(e.Points) > 0 {
		arrowX = round(e.Points[0].X)
		arrowY = round(e.Points[0].Y)
		points = make([][]float64, len(e.Points))
		for j, p := range e.Points {
			points[j] = []float64{round(p.X - e.Points[0].X), round(p.Y - e.Points[0].Y)}
		}
	}

	strokeStyle, strokeWidth := mapEdgeStyle(e.Style)

	edgeStroke := "#1e1e1e"
	edgeTextColor := "#1e1e1e"
	if accent := b.th.Accent(e.Color); accent != "" {
		dc := theme.DeriveColors(accent, b.th.Background, theme.ElementEdge)
		edgeStroke = dc.Stroke
		edgeTextColor = dc.Text
	}

	_, rough := b.textStyle()
	arrow := element{
		Type:            "arrow",
		ID:              arrowID,
		X:               arrowX,
		Y:               arrowY,
		Width:           0,
		Height:          0,
		StrokeColor:     edgeStroke,
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     strokeWidth,
		Roughness:       rough,
		Opacity:         100,
		Angle:           0,
		Seed:            1,
		Version:         1,
		IsDeleted:       false,
		Points:          points,
		StartBinding:    startBinding,
		EndBinding:      endBinding,
		StartArrowhead:  arrowheadStart(e.Direction),
		EndArrowhead:    arrowheadEnd(e.Direction),
		StrokeStyle:     strokeStyle,
		GroupIDs:        nil,
	}
	if e.Relation != model.RelationNone {
		arrow.StartArrowhead, arrow.EndArrowhead = relationHeads(e)
		arrow.StrokeStyle = "solid"
		if e.Relation.Dashed() {
			arrow.StrokeStyle = "dashed"
		}
	}

	// If edge has a label, create a bound text element.
	if e.Label != "" {
		arrow.BoundElements = []boundRef{{ID: labelID, Type: "text"}}

		size := fontSize(b.th.Edge.LabelFont.Size)
		family, _ := b.textStyle()
		lh := textHeight(e.Label, size)
		lx, ly := edgeLabelPos(e, lh)

		labelText := element{
			Type:            "text",
			ID:              labelID,
			X:               round(lx),
			Y:               round(ly),
			Width:           round(e.LabelWidth),
			Height:          round(lh),
			Text:            e.Label,
			FontSize:        size,
			FontFamily:      family,
			TextAlign:       "center",
			VerticalAlign:   "middle",
			StrokeColor:     edgeTextColor,
			BackgroundColor: "transparent",
			FillStyle:       "solid",
			StrokeWidth:     0,
			Roughness:       rough,
			Opacity:         100,
			Angle:           0,
			Seed:            1,
			Version:         1,
			IsDeleted:       false,
			ContainerID:     &arrowID,
		}
		b.elements = append(b.elements, labelText)
	}

	b.elements = append(b.elements, arrow)
	b.addCardinalities(e, arrowID, edgeTextColor)
}

// addDiagramTitle emits the diagram's title as a centered text element above
// the diagram, as the SVG draws it in a band: centered over width, its top
// edge the band's height above the origin, in the base font's size plus 3
// (Excalidraw takes whole sizes), the node font of a graph and the actor
// font of a sequence. The text keeps its "\n". An empty title emits
// nothing.
func (b *builder) addDiagramTitle(title string, width float64, base theme.FontStyle) {
	if title == "" {
		return
	}
	size, height, w := font.TitleBand(title, base.Size, base.Family)
	// The element is as tall as its text, lineHeight times the font size
	// each, centered vertically in the band.
	fontSize := math.Round(size)
	family, rough := b.textStyle()
	h := textHeight(title, int(fontSize))
	b.elements = append(b.elements, element{
		Type:            "text",
		ID:              diagramTitleID,
		X:               round((width - w) / 2),
		Y:               round(-height + (height-h)/2),
		Width:           round(w),
		Height:          round(h),
		Text:            title,
		FontSize:        int(fontSize),
		FontFamily:      family,
		TextAlign:       "center",
		VerticalAlign:   "middle",
		StrokeColor:     "#1e1e1e",
		BackgroundColor: "transparent",
		FillStyle:       "solid",
		StrokeWidth:     0,
		Roughness:       rough,
		Opacity:         100,
		Seed:            1,
		Version:         1,
	})
}
