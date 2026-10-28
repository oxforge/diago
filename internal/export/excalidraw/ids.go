package excalidraw

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// Element ids. Every kind of element has its own prefix, so no user id
// meets an exporter-made one or another kind's.

// diagramTitleID is the diagram title's element and legendID a class
// legend's; every other id has a prefix.
const (
	diagramTitleID = "title"
	legendID       = "legend"
)

func shapeID(node string) string         { return "n:" + node }
func nodeTextID(node string) string      { return "nt:" + node }
func groupFrameID(group string) string   { return "gf:" + group }
func groupBackingID(group string) string { return "gb:" + group }
func groupLabelID(group string) string   { return "gt:" + group }

// A record box's parts. Each names its part before the ":", not after
// the id, where "n:" and a class id ending in "/attrs" would meet it.
// Its header is the node text, nt:<id>.
func attributesID(node string) string          { return "n/attrs:" + node }
func methodsID(node string) string             { return "n/methods:" + node }
func attributesSeparatorID(node string) string { return "n/sep/attrs:" + node }
func methodsSeparatorID(node string) string    { return "n/sep/methods:" + node }

// arrowID is the id of the edge at index i: its own id when it has one,
// else its index.
func arrowID(i int, e model.PositionedEdge) string {
	if e.ID != "" {
		return "e:" + e.ID
	}
	return fmt.Sprintf("e#%d", i)
}

// arrowLabelID is the id of the edge's label text.
func arrowLabelID(i int, e model.PositionedEdge) string { return "l" + arrowID(i, e) }

// cardinalityID is the id of the cardinality at side ("from" or "to") of
// the relation whose arrow is arrowID: "c" in place of the arrow's "e",
// then "/" and the side, so c:<id>/from or c#<i>/to.
func cardinalityID(arrowID, side string) string {
	return "c" + strings.TrimPrefix(arrowID, "e") + "/" + side
}
