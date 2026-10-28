package drawio

import (
	"fmt"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// Cell ids. Every kind of cell has its own prefix, so no user id meets an
// exporter-made one or another kind's.
const (
	rootCell  = "root"
	layerCell = "layer"

	// diagramTitleCell is the diagram title's cell; group title cells
	// are "t:" + id, so it meets none.
	diagramTitleCell = "title"

	// legendCell is a class legend's cell.
	legendCell = "legend"
)

func nodeCell(id string) string  { return "n:" + id }
func groupCell(id string) string { return "g:" + id }
func titleCell(id string) string { return "t:" + id }

// A record box's parts. Each names its part before the ":", not after
// the id, where "n:" and a class id ending in "/attrs" would meet it.
func attributesCell(id string) string          { return "n/attrs:" + id }
func methodsCell(id string) string             { return "n/methods:" + id }
func attributesSeparatorCell(id string) string { return "n/sep/attrs:" + id }
func methodsSeparatorCell(id string) string    { return "n/sep/methods:" + id }

// edgeCell is the cell id of the edge at index i: its own id when it has
// one, else its index.
func edgeCell(i int, e model.PositionedEdge) string {
	if e.ID != "" {
		return "e:" + e.ID
	}
	return fmt.Sprintf("e#%d", i)
}

// cardinalityCell is the cell id of the cardinality at side ("from" or
// "to") of the edge at index i: "c" in place of its edge cell's "e", then
// "/" and the side, so c:<id>/from or c#<i>/to.
func cardinalityCell(i int, e model.PositionedEdge, side string) string {
	return "c" + strings.TrimPrefix(edgeCell(i, e), "e") + "/" + side
}
