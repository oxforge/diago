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

// A diff's change list takes the ids export.Diff.Rows gives its rows:
// "caption" for the caption and "ch#<i>" for change i, apart from every
// id here (a cardinality's is c#<i>/<side> or c:<id>/<side>).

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

// A sequence diagram's elements. An actor's are named by its id; the
// interactions, activations and fragments, which have none, by their
// index; a fragment's section k by k after its fragment's: its divider
// f#<i>s#<k> and its guard f#<i>s#<k>/guard. A message's label is ml#<i>,
// bound to its arrow or, a self-message's, free; never "l" and the arrow's
// id, where it would meet an edge label's prefix. A note is the step at
// its index: its box note#<i> and its text note#<i>/text, bound to it.
func actorID(actor string) string     { return "a:" + actor }
func actorTextID(actor string) string { return "at:" + actor }
func lifelineID(actor string) string  { return "ll:" + actor }
func messageID(i int) string          { return fmt.Sprintf("m#%d", i) }
func messageLabelID(i int) string     { return fmt.Sprintf("ml#%d", i) }
func noteID(i int) string             { return fmt.Sprintf("note#%d", i) }
func noteTextID(i int) string         { return noteID(i) + "/text" }
func activationID(i int) string       { return fmt.Sprintf("act#%d", i) }
func fragmentID(i int) string         { return fmt.Sprintf("f#%d", i) }
func fragmentTabID(i int) string      { return fragmentID(i) + "/tab" }
func fragmentOperatorID(i int) string { return fragmentID(i) + "/op" }
func dividerID(i, k int) string       { return fmt.Sprintf("f#%ds#%d", i, k) }
func guardID(i, k int) string         { return dividerID(i, k) + "/guard" }

// An actor-kind header's figure: its head is the actor's element, a:<id>,
// and each of its four lines names its part before the ":", as a record
// box's parts do.
func figureBodyID(actor string) string     { return "a/body:" + actor }
func figureArmsID(actor string) string     { return "a/arms:" + actor }
func figureLeftLegID(actor string) string  { return "a/left-leg:" + actor }
func figureRightLegID(actor string) string { return "a/right-leg:" + actor }
