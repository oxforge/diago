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

// A diff's change list takes the ids export.Diff.Rows gives its rows:
// "caption" for the caption and "ch#<i>" for change i, apart from every
// id here (a cardinality's is c#<i>/<side> or c:<id>/<side>).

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

// A sequence diagram's cells. An actor's are named by its id; the
// interactions, activations and fragments, which have none, by their
// index; a fragment's section k by k after its fragment's: its divider
// f#<i>s#<k> and its guard f#<i>s#<k>/guard. A self-message's label is a
// cell of its own, ml#<i>; a straight message's is its edge's value. A
// note is the step at its index, note#<i>, its text the cell's value.
func actorCell(id string) string    { return "a:" + id }
func lifelineCell(id string) string { return "ll:" + id }
func messageCell(i int) string      { return fmt.Sprintf("m#%d", i) }
func messageLabelCell(i int) string { return fmt.Sprintf("ml#%d", i) }
func noteCell(i int) string         { return fmt.Sprintf("note#%d", i) }
func activationCell(i int) string   { return fmt.Sprintf("act#%d", i) }
func fragmentCell(i int) string     { return fmt.Sprintf("f#%d", i) }
func dividerCell(i, k int) string   { return fmt.Sprintf("f#%ds#%d", i, k) }
func guardCell(i, k int) string     { return dividerCell(i, k) + "/guard" }
