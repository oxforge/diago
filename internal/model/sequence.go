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

// Actor is a participant in a sequence diagram. Kind sets how its header
// is drawn: a box (ActorParticipant, the default) or a stick figure
// (ActorActor).
type Actor struct {
	ID    string
	Label string
	Kind  ActorKind
	Color string
}

// Interaction is a step of the timeline: a message between two actors, or
// a note (SQ3), a box of text over one actor's lifeline or across two, or
// beside one. A note has Note, Actors and Place and no message field; a
// message has From and To and no note field. Every index into
// Interactions counts both.
type Interaction struct {
	From  string
	To    string
	Label string
	Style InteractionStyle
	Color string
	// Activate activates the message's To actor at the message, and
	// Deactivate deactivates its From actor there, the deactivation
	// first (SQ5.2). A diagram whose kept messages set neither has the
	// engine's bars; one that sets either has only the bars the flags
	// give. A note sets neither.
	Activate, Deactivate bool
	// Note is a note's text, broken at "\n"; never empty for a note.
	Note string
	// Actors is the actors a note lies on: one for NoteLeft and
	// NoteRight, one or two for NoteOver, in the spec's order.
	Actors []string
	Place  NotePlace
}

// IsNote reports whether the step is a note rather than a message.
func (it Interaction) IsNote() bool { return it.Note != "" }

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

	// NoteFold is the size, in px, of the folded top-right corner of a
	// note's box on screen (SQ3.6).
	NoteFold = 8.0
)

// The stick figure an actor-kind header draws on screen (SQ4.1), in the
// proportions of draw.io's umlActor shape: FigureWidth wide and
// FigureHeight tall from the top of its head to its feet, and FigureGap
// above its label block.
const (
	FigureHeight = 36.0
	FigureWidth  = FigureHeight / 2
	FigureGap    = 4.0
)

// StickFigure is the figure of an actor-kind header on screen: its head,
// a circle of radius HeadR centered on (HeadX, HeadY), and its four lines.
type StickFigure struct {
	HeadX, HeadY, HeadR float64
	Body, Arms          [2]Point // the body down from the head; the arms across it
	LeftLeg, RightLeg   [2]Point // from the hips down to the feet
}

// StickFigureAt is the figure centered on x whose head's top is top: the
// head a quarter of its height across, the body from the head down to two
// thirds of its height, the arms across its full width a third of the way
// down, and the legs from the hips out to its bottom corners.
func StickFigureAt(x, top float64) StickFigure {
	h, w := FigureHeight, FigureWidth
	hips := top + 2*h/3
	return StickFigure{
		HeadX: x, HeadY: top + h/8, HeadR: h / 8,
		Body:     [2]Point{{X: x, Y: top + h/4}, {X: x, Y: hips}},
		Arms:     [2]Point{{X: x - w/2, Y: top + h/3}, {X: x + w/2, Y: top + h/3}},
		LeftLeg:  [2]Point{{X: x, Y: hips}, {X: x - w/2, Y: top + h}},
		RightLeg: [2]Point{{X: x, Y: hips}, {X: x + w/2, Y: top + h}},
	}
}

// FigureAbove is the figure of actor-kind actor a over a label block
// labelH tall (SQ4.1): the block ends where a's lifeline starts, at the
// bottom of its header, and the figure stands on the lifeline, its feet
// FigureGap above the block.
func FigureAbove(a PositionedActor, labelH float64) StickFigure {
	return StickFigureAt(a.LineX, a.LineTop-labelH-FigureGap-FigureHeight)
}

// Feet is the figure's bottom, where its legs end.
func (f StickFigure) Feet() float64 { return f.LeftLeg[1].Y }

// Limbs is the figure's four lines: its body, its arms, its left leg and
// its right leg.
func (f StickFigure) Limbs() [4][2]Point { return [4][2]Point{f.Body, f.Arms, f.LeftLeg, f.RightLeg} }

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
	// Kind is how the header is drawn: a box at BoxX, BoxY, BoxW by BoxH,
	// or, for ActorActor, a stick figure and its label at the bottom of
	// that box (FigureAbove), with no box.
	Kind  ActorKind `json:"kind,omitempty"`
	Color string    `json:"color,omitempty"`
}

// PositionedInteraction is a step with computed coordinates: a message's
// arrow, or a note's box. A note (IsNote) has Note, Actors, Place and its
// box, NoteX, NoteY, NoteW by NoteH, whose top is its Y; its From, To,
// FromX and ToX are empty.
type PositionedInteraction struct {
	From       string           `json:"from"`
	To         string           `json:"to"`
	Label      string           `json:"label,omitempty"`
	Style      InteractionStyle `json:"style"`
	Y          float64          `json:"y"`     // vertical position of the arrow, or a note's top
	FromX      float64          `json:"fromX"` // start X
	ToX        float64          `json:"toX"`   // end X
	IsSelf     bool             `json:"isSelf,omitempty"`
	SelfPoints []Point          `json:"selfPoints,omitempty"` // only for self-messages: the U-shaped loop waypoints
	Color      string           `json:"color,omitempty"`
	Note       string           `json:"note,omitempty"`
	Actors     []string         `json:"actors,omitempty"`
	Place      NotePlace        `json:"place,omitempty"`
	NoteX      float64          `json:"noteX,omitempty"` // top-left of a note's box
	NoteY      float64          `json:"noteY,omitempty"`
	NoteW      float64          `json:"noteW,omitempty"`
	NoteH      float64          `json:"noteH,omitempty"`
}

// IsNote reports whether the step is a note rather than a message.
func (it PositionedInteraction) IsNote() bool { return it.Note != "" }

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
// Depth is how deep it nests in the bars open on its actor, 0 for the
// outermost (SQ5.3): on screen its X lies Depth·Width/2 right of a
// depth-0 bar's, and a layout lists the bars by Depth, so a deeper one
// is drawn over the shallower ones; text art draws every depth in the
// lifeline's column.
type PositionedActivation struct {
	ActorID string  `json:"actorId"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"` // top
	Width   float64 `json:"width"`
	Height  float64 `json:"height"` // bottom - top
	Depth   int     `json:"depth,omitempty"`
}
