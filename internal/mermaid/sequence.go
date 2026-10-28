package mermaid

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/oxforge/diago/internal/schema"
)

func init() { dialects[KindSequence] = parseSequence }

// seqID is a participant id: Unicode letters, digits and marks, "_", "."
// and "-".
const seqID = `[` + idChar + `.-]+`

// The "from" endpoint is lazy: the id class includes "-", so a greedy match
// would swallow the leading dashes of the arrow ("W-->>X" would split as
// from "W-", arrow "->>"). Lazy matching grows only until an arrow fits.
// It never ends in "-", as a Mermaid actor name cannot, so "A--->B" is no
// message from an actor "A-".
const seqIDLazy = `[` + idChar + `.-]*?[` + idChar + `.]`

var (
	// seqMsgRE reads a message's arrow: headed "->>" and "-->>", async
	// "-)" and "--)", and the open "->" and "-->".
	seqMsgRE         = regexp.MustCompile(`^(` + seqIDLazy + `)\s*(-->>|->>|--\)|-\)|-->|->)\s*([+-])?\s*(` + seqID + `)\s*:\s*(.*)$`)
	seqParticipantRE = regexp.MustCompile(`^(participant|actor)\s+(` + seqID + `)(?:\s+as\s+(.+))?$`)
	seqNoteRE        = regexp.MustCompile(`^[Nn]ote\s+(over|left of|right of)\s+(` + seqID + `)(?:\s*,\s*(` + seqID + `))?\s*:\s*(.*)$`)
	seqBlockRE       = regexp.MustCompile(`^(loop|opt|alt|par|break)(?:\s+(.*))?$`)
	seqElseRE        = regexp.MustCompile(`^else(?:\s+(.*))?$`)
	seqAndRE         = regexp.MustCompile(`^and(?:\s+(.*))?$`)
	seqActivateRE    = regexp.MustCompile(`^(activate|deactivate)\s+(` + seqID + `)$`)
	seqLostRE        = regexp.MustCompile(`^` + seqID + `\s*--?x`)
	// seqOtherArrowRE is a message whose arrow seqMsgRE does not know: a
	// run of dashes with a head, between a sender and a receiver with a
	// label ("A--->B: x", "A<<->>B: x").
	seqOtherArrowRE = regexp.MustCompile(`^` + seqIDLazy + `\s*(<*-+[>)]+)\s*[+-]?\s*` + seqID + `\s*:`)
	// seqUnsupportedRE ends a keyword where an id character cannot
	// continue it, so "boxé" is a participant.
	seqUnsupportedRE = regexp.MustCompile(`^(critical|autonumber|create|destroy|rect|box|links?|properties|details)(?:[^` + idChar + `]|$)`)
)

// seqStyles maps an arrow to its message style. The open arrows "->" and
// "-->" draw no head in Mermaid; their nearest message has one.
var seqStyles = map[string]string{"->>": "", "-->>": "dashed", "-)": "async", "--)": "async", "->": "", "-->": "dashed"}

// seqArrowReports names what an arrow loses as a diago message: the open
// arrows gain a head, and the dotted async arrow is drawn solid, as diago
// has no dashed async style.
var seqArrowReports = map[string]string{
	"->":  "open arrow drawn with a head",
	"-->": "open arrow drawn with a head",
	"--)": `dotted line of "--)" drawn solid`,
}

// seqSection is one branch of an open block: its interaction range, with
// start -1 until the first step, a message or a note, lands in it, and
// its guard as written, broken into lines when the block closes, only if
// the branch is kept.
type seqSection struct {
	keyword, label string
	line           int // the branch keyword's line, where an empty branch is reported
	start, end     int
}

type seqFrame struct {
	kind     string
	line     int
	sections []*seqSection
}

type seqFragment struct {
	line int // the block's opening line, for outer-first ordering
	spec schema.FragmentSpec
}

type seqParser struct {
	actors   []schema.ActorSpec
	actorIdx map[string]int
	explicit map[string]bool
	steps    []schema.InteractionSpec // the messages and notes, in timeline order
	// active holds, per actor id, the activations open on it as Mermaid
	// reads them, innermost last: the step whose activate flag carries
	// each one, or droppedActivation for one dropped with a report.
	active  map[string][]int
	stack   []*seqFrame
	frags   []seqFragment
	reports []Report
}

// droppedActivation stands in active for an activation dropped with a
// report: its deactivation is dropped with it. It is never a step's
// index; the -1 lastMessage gives when there is no step comes with false,
// and deactivateLine checks that before comparing the two.
const droppedActivation = -1

func (p *seqParser) report(n int, format string, args ...any) {
	p.reports = append(p.reports, Report{Line: n, Message: fmt.Sprintf(format, args...)})
}

// breaks trims a text of ln, an alias, a label, a note or a guard, and
// writes its <br> tags as line breaks.
func (p *seqParser) breaks(ln line, s string) string {
	return breakLines(&p.reports, ln.n, strings.TrimSpace(s))
}

func (p *seqParser) ensure(id string) {
	if _, ok := p.actorIdx[id]; ok {
		return
	}
	p.actorIdx[id] = len(p.actors)
	p.actors = append(p.actors, schema.ActorSpec{ID: id, Label: id})
}

// addStep appends a message or a note to the timeline, widening the open
// section of every enclosing block to hold it.
func (p *seqParser) addStep(m schema.InteractionSpec) {
	idx := len(p.steps)
	p.steps = append(p.steps, m)
	for _, f := range p.stack {
		s := f.sections[len(f.sections)-1]
		if s.start < 0 {
			s.start = idx
		}
		s.end = idx
	}
}

func parseSequence(title string, body []line) (any, []Report, error) {
	p := &seqParser{actorIdx: map[string]int{}, explicit: map[string]bool{}, active: map[string][]int{}}
	headerSeen := false
	lastLine := 1
	for _, ln := range body {
		lastLine = ln.n
		if ln.text == "" {
			continue
		}
		if !headerSeen {
			if !sequenceHeaderRE.MatchString(ln.text) {
				return nil, nil, perr(ln.n, `expected a "sequenceDiagram" header`)
			}
			headerSeen = true
			continue
		}
		if err := p.statement(ln); err != nil {
			return nil, nil, err
		}
	}
	if !headerSeen {
		return nil, nil, perr(lastLine, `expected a "sequenceDiagram" header`)
	}
	if len(p.stack) > 0 {
		f := p.stack[len(p.stack)-1]
		return nil, nil, perr(f.line, "unclosed %q block", f.kind)
	}
	sort.SliceStable(p.frags, func(i, j int) bool { return p.frags[i].line < p.frags[j].line })
	spec := schema.SequenceSpec{Type: "sequence", Title: title, Actors: p.actors, Interactions: p.steps}
	if spec.Actors == nil {
		spec.Actors = []schema.ActorSpec{}
	}
	if spec.Interactions == nil {
		spec.Interactions = []schema.InteractionSpec{}
	}
	for _, f := range p.frags {
		spec.Fragments = append(spec.Fragments, f.spec)
	}
	return spec, p.reports, nil
}

func (p *seqParser) statement(ln line) error {
	text := ln.text
	if m := seqUnsupportedRE.FindStringSubmatch(text); m != nil {
		return perr(ln.n, "%q is not supported by diago's sequence subset", m[1])
	}
	if m := seqParticipantRE.FindStringSubmatch(text); m != nil {
		kind, id, label := m[1], m[2], p.breaks(ln, m[3])
		if p.explicit[id] {
			return perr(ln.n, "duplicate participant %q", id)
		}
		p.explicit[id] = true
		p.ensure(id)
		if label != "" {
			p.actors[p.actorIdx[id]].Label = label
		}
		if kind == "actor" {
			p.actors[p.actorIdx[id]].Kind = "actor"
		}
		return nil
	}
	if m := seqBlockRE.FindStringSubmatch(text); m != nil {
		kind := m[1]
		p.stack = append(p.stack, &seqFrame{kind: kind, line: ln.n,
			sections: []*seqSection{{keyword: kind, label: m[2], line: ln.n, start: -1, end: -1}}})
		return nil
	}
	if m := seqElseRE.FindStringSubmatch(text); m != nil {
		return p.branch(ln, "else", "alt", m[1])
	}
	if m := seqAndRE.FindStringSubmatch(text); m != nil {
		return p.branch(ln, "and", "par", m[1])
	}
	if text == "end" {
		return p.closeBlock(ln)
	}
	if m := seqNoteRE.FindStringSubmatch(text); m != nil {
		return p.note(ln, m[1], m[2], m[3], p.breaks(ln, m[4]))
	}
	if m := seqActivateRE.FindStringSubmatch(text); m != nil {
		if m[1] == "activate" {
			p.activateLine(ln, m[2])
			return nil
		}
		return p.deactivateLine(ln, m[2])
	}
	if m := seqMsgRE.FindStringSubmatch(text); m != nil {
		from, arrow, sign, to, label := m[1], m[2], m[3], m[4], p.breaks(ln, m[5])
		p.ensure(from)
		p.ensure(to)
		step := schema.InteractionSpec{From: from, To: to, Label: label, Style: seqStyles[arrow]}
		if r, ok := seqArrowReports[arrow]; ok {
			p.report(ln.n, "%s", r)
		}
		switch sign {
		case "+":
			step.Activate = true
			p.active[to] = append(p.active[to], len(p.steps))
		case "-":
			closed, err := p.deactivate(ln, from)
			if err != nil {
				return err
			}
			if closed == droppedActivation {
				p.report(ln.n, "deactivation of %q dropped with the activation it closes", from)
			} else {
				step.Deactivate = true
			}
		}
		p.addStep(step)
		return nil
	}
	if seqLostRE.MatchString(text) {
		return perr(ln.n, "lost-message arrows (-x) are not supported")
	}
	if m := seqOtherArrowRE.FindStringSubmatch(text); m != nil {
		return perr(ln.n, "unsupported arrow %q", m[1])
	}
	return perr(ln.n, "expected a message, note, participant, block, or end near %q", text)
}

// deactivate closes the innermost activation open on id and returns it:
// the step that carries it, or droppedActivation. With none open, it is
// the error Mermaid gives, on the line (SQ5.6).
func (p *seqParser) deactivate(ln line, id string) (int, error) {
	open := p.active[id]
	if len(open) == 0 {
		return 0, perr(ln.n, "deactivate %s: %s is not active", id, id)
	}
	p.active[id] = open[:len(open)-1]
	return open[len(open)-1], nil
}

// lastMessage is the step just before the current line when it is a
// message, its index and true; false when there is none or it is a note.
func (p *seqParser) lastMessage() (int, bool) {
	i := len(p.steps) - 1
	return i, i >= 0 && p.steps[i].Note == ""
}

// activateLine maps `activate X` onto the step just before it when that
// step is a message to X that activates nothing yet, and otherwise drops
// it with a report naming X: a flag rides on a message, and one message
// activates its receiver once.
func (p *seqParser) activateLine(ln line, id string) {
	i, ok := p.lastMessage()
	switch {
	case !ok || p.steps[i].To != id:
		p.report(ln.n, "%q dropped: the step before it is not a message to %q", "activate "+id, id)
		i = droppedActivation
	case p.steps[i].Activate:
		p.report(ln.n, "%q dropped: the message before it already activates %q", "activate "+id, id)
		i = droppedActivation
	default:
		p.steps[i].Activate = true
	}
	p.active[id] = append(p.active[id], i)
}

// deactivateLine maps `deactivate X` onto the step just before it when
// that step is a message from X that deactivates nothing yet. Right after
// an activation of X that rides on that same step, which Mermaid would
// draw as a bar of no height, it cancels it: the flag is cleared, with no
// report. A deactivation of a dropped activation is dropped with it, and
// any other placement is dropped with a report naming X, which leaves
// the bar it would close open to the end. On an X with no activation open
// it is an error, as in Mermaid.
func (p *seqParser) deactivateLine(ln line, id string) error {
	closed, err := p.deactivate(ln, id)
	if err != nil {
		return err
	}
	i, ok := p.lastMessage()
	switch {
	case closed == droppedActivation:
		p.report(ln.n, "%q dropped with the activation it closes", "deactivate "+id)
	case ok && closed == i:
		p.steps[i].Activate = false
	case !ok || p.steps[i].From != id:
		p.report(ln.n, "%q dropped: the step before it is not a message from %q", "deactivate "+id, id)
	case p.steps[i].Deactivate:
		p.report(ln.n, "%q dropped: the message before it already deactivates %q", "deactivate "+id, id)
	default:
		p.steps[i].Deactivate = true
	}
	return nil
}

// seqNotePlaces maps a Mermaid note placement to a note's place, over
// being the default.
var seqNotePlaces = map[string]string{"over": "", "left of": "left", "right of": "right"}

// note translates `Note <placement> A[,B]: text` into a note step (SQ3):
// over one actor or two, as written, a second naming the first again
// dropped; left of or right of one, a second being an error, as Mermaid
// has it. Each actor named is declared. An empty note, which diago cannot
// draw, is dropped with a report.
func (p *seqParser) note(ln line, placement, first, second, text string) error {
	actors := []string{first}
	switch {
	case second == "":
	case placement != "over":
		return perr(ln.n, "a note %s an actor takes one actor, got %q", placement, first+","+second)
	case second != first:
		actors = append(actors, second)
	}
	for _, id := range actors {
		p.ensure(id)
	}
	if text == "" {
		p.report(ln.n, "empty note dropped")
		return nil
	}
	p.addStep(schema.InteractionSpec{Note: text, Actors: actors, Place: seqNotePlaces[placement]})
	return nil
}

// branch opens the next section of the innermost block, which must be of
// the matching kind.
func (p *seqParser) branch(ln line, keyword, kind, label string) error {
	if len(p.stack) == 0 || p.stack[len(p.stack)-1].kind != kind {
		article := "an"
		if kind == "par" {
			article = "a"
		}
		return perr(ln.n, "%q outside %s %q block", keyword, article, kind)
	}
	f := p.stack[len(p.stack)-1]
	f.sections = append(f.sections, &seqSection{keyword: keyword, label: label, line: ln.n, start: -1, end: -1})
	return nil
}

// closeBlock pops the innermost block into a fragment: empty branches are
// dropped with a report on the branch keyword's line, an entirely empty
// block is dropped with a report on its opening line, a kept branch's
// guard is broken into lines, and "over" is every
// actor a step in the block's range touches, a message's two ends or a
// note's actors, in declaration order. A note is a step: a block holding
// only notes is not empty.
// Parse sorts reports by line afterwards, so these late reports land in
// source order.
func (p *seqParser) closeBlock(ln line) error {
	if len(p.stack) == 0 {
		return perr(ln.n, `"end" without an open block`)
	}
	f := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	var sections []schema.FragmentSectionSpec
	first, last := -1, -1
	for _, s := range f.sections {
		if s.start < 0 {
			p.report(s.line, "empty %q branch dropped", s.keyword)
			continue
		}
		sections = append(sections, schema.FragmentSectionSpec{Label: p.breaks(line{n: s.line}, s.label), Start: s.start, End: s.end})
		if first < 0 {
			first = s.start
		}
		last = s.end
	}
	if len(sections) == 0 {
		// Drop the branch reports: the whole block goes.
		p.reports = p.reports[:len(p.reports)-len(f.sections)]
		p.report(f.line, "empty %q block dropped", f.kind)
		return nil
	}
	touched := map[string]bool{}
	for _, m := range p.steps[first : last+1] {
		if m.Note != "" {
			for _, id := range m.Actors {
				touched[id] = true
			}
			continue
		}
		touched[m.From], touched[m.To] = true, true
	}
	var over []string
	for _, a := range p.actors {
		if touched[a.ID] {
			over = append(over, a.ID)
		}
	}
	p.frags = append(p.frags, seqFragment{line: f.line, spec: schema.FragmentSpec{Type: f.kind, Over: over, Sections: sections}})
	return nil
}
