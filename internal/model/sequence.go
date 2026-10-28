package model

import "strings"

// --- Sequence diagram input model ---

// SequenceDiagram is the input representation of a sequence diagram.
type SequenceDiagram struct {
	Title        string
	Actors       []Actor
	Interactions []Interaction
	Fragments    []Fragment
	Activations  bool // true by default
}

// Actor is a participant in a sequence diagram.
type Actor struct {
	ID    string
	Label string
	Color string
}

// Interaction is a message between two actors.
type Interaction struct {
	From  string
	To    string
	Label string
	Style InteractionStyle
	Color string
}

// FragmentSection is one section of a sequence diagram fragment (e.g., one branch of alt).
type FragmentSection struct {
	Label string
	Start int // interaction index (0-based, inclusive)
	End   int // interaction index (0-based, inclusive)
}

// Fragment is a labeled region spanning a range of interactions and a set of actors.
type Fragment struct {
	Type     FragmentType
	Over     []string          // actor IDs
	Sections []FragmentSection // at least one; alt may have multiple
}

// FragmentHeaderMargin is how many border runes text art draws on each side
// of a frame's header text: ╔══ loop [label] ══╗, ╟╌╌ [label] ╌╌╢.
const FragmentHeaderMargin = 2

// FragmentHeader is the text text art writes for a frame's header, row by
// row: on its top row the operator, then the first section's guard when it
// has one. A guard breaks at its "\n" (SQ2.3): its first line stays on the
// top row, each further one takes a row of its own below it, and the last
// closes the bracket. Every row ends in a blank, so a frame that fits its
// rows keeps its right side as far from a further row's text as from the
// top row's; text art writes a further row without it, over nothing past
// its text. lead is the text before the guard on the top row: each further
// row starts lead's width right of where the top row's text starts, in the
// column of the first line's text.
func FragmentHeader(t FragmentType, guard string) (rows []string, lead string) {
	if guard == "" {
		return []string{" " + t.String() + " "}, ""
	}
	return guardRows(" "+t.String()+" [", guard)
}

// FragmentGuard is FragmentHeader for a later section's divider: the guard
// alone.
func FragmentGuard(label string) (rows []string, lead string) { return guardRows(" [", label) }

// guardRows is lead, the guard, its closing bracket and a blank, broken at
// the guard's "\n", each row but the last given the blank the last ends in.
func guardRows(lead, guard string) ([]string, string) {
	rows := strings.Split(lead+guard+"] ", "\n")
	for i := range len(rows) - 1 {
		rows[i] += " "
	}
	return rows, lead
}

// Sequence drawing values the SVG renderer and the exporters share.
const (
	// SelfMessageLabelGap is how far right of a self-message's loop, in
	// px, its label starts on screen.
	SelfMessageLabelGap = 6.0

	// LifelineDash, DashedMessageDash and SectionDividerDash are the dash
	// patterns of a lifeline, a dashed message and a later section's
	// divider: dash and gap in px, as an SVG stroke-dasharray.
	LifelineDash       = "6,4"
	DashedMessageDash  = "8,4"
	SectionDividerDash = "4,3"
)

// --- Sequence diagram positioned model ---

// PositionedSequence is the output of the sequence diagram layout engine.
type PositionedSequence struct {
	Title        string                  `json:"title,omitempty"`
	Actors       []PositionedActor       `json:"actors"`
	Interactions []PositionedInteraction `json:"interactions"`
	Fragments    []PositionedFragment    `json:"fragments"`
	Activations  []PositionedActivation  `json:"activations"`
	Width        float64                 `json:"width"`
	Height       float64                 `json:"height"`
}

// PositionedActor is an actor with computed header box and lifeline coordinates.
type PositionedActor struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	BoxX       float64 `json:"boxX"` // top-left of header box
	BoxY       float64 `json:"boxY"` // top-left of header box
	BoxW       float64 `json:"boxW"`
	BoxH       float64 `json:"boxH"`
	LineX      float64 `json:"lineX"`      // lifeline X (center of box)
	LineTop    float64 `json:"lineTop"`    // where lifeline starts (bottom of box)
	LineBottom float64 `json:"lineBottom"` // where lifeline ends
	Color      string  `json:"color,omitempty"`
}

// PositionedInteraction is an interaction with computed arrow coordinates.
type PositionedInteraction struct {
	From       string           `json:"from"`
	To         string           `json:"to"`
	Label      string           `json:"label,omitempty"`
	Style      InteractionStyle `json:"style"`
	Y          float64          `json:"y"`     // vertical position of the arrow
	FromX      float64          `json:"fromX"` // start X
	ToX        float64          `json:"toX"`   // end X
	IsSelf     bool             `json:"isSelf,omitempty"`
	SelfPoints []Point          `json:"selfPoints,omitempty"` // only for self-messages: the U-shaped loop waypoints
	Color      string           `json:"color,omitempty"`
}

// PositionedFragment is a fragment with computed bounding box.
type PositionedFragment struct {
	Type     FragmentType                `json:"type"`
	X        float64                     `json:"x"`
	Y        float64                     `json:"y"`
	Width    float64                     `json:"width"`
	Height   float64                     `json:"height"`
	Sections []PositionedFragmentSection `json:"sections"`
	// TabWidth and TabHeight size the operator tab, whose top-left corner
	// is the frame's (X, Y). A screen layout sets them; text art draws its
	// own inline tab on the frame's top row and leaves them zero.
	TabWidth  float64 `json:"tabWidth,omitempty"`
	TabHeight float64 `json:"tabHeight,omitempty"`
	// TabCut is the depth of the cut across the tab's bottom-right corner,
	// the room the layout reserved at the right end of the tab.
	TabCut float64 `json:"tabCut,omitempty"`
}

// PositionedFragmentSection is a section within a fragment with its divider position.
type PositionedFragmentSection struct {
	Label string  `json:"label"`
	Y     float64 `json:"y"` // Y of the divider line (or top of first section = fragment Y)
	// LabelX is the left of the guard text ("[label]"), LabelY the
	// vertical center of its block of lines and LabelWidth its widest
	// line's measured width. A screen layout sets them for a section with
	// a label; text art places its guards itself and leaves them zero.
	LabelX     float64 `json:"labelX,omitempty"`
	LabelY     float64 `json:"labelY,omitempty"`
	LabelWidth float64 `json:"labelWidth,omitempty"`
}

// PositionedActivation is an activation box on an actor's lifeline.
type PositionedActivation struct {
	ActorID string  `json:"actorId"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"` // top
	Width   float64 `json:"width"`
	Height  float64 `json:"height"` // bottom - top
}
