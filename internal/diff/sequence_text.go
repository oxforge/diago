package diff

import (
	"strconv"
	"strings"

	"github.com/oxforge/diago/internal/model"
)

// StampSequenceLabels returns a copy of the union diagram whose actor
// labels, message labels, note texts and section guards carry their status
// prefix. It runs before layout so boxes and rows are sized for the
// stamped text. An unlabeled non-same message gets the bare marker as its
// label; a note's text is never empty.
func StampSequenceLabels(u UnionSequence) model.SequenceDiagram {
	d := u.Diagram
	d.Actors = append([]model.Actor(nil), u.Diagram.Actors...)
	for i := range d.Actors {
		d.Actors[i].Label = textPrefix(u.Actors[d.Actors[i].ID]) + d.Actors[i].Label
	}
	d.Interactions = append([]model.Interaction(nil), u.Diagram.Interactions...)
	for i := range d.Interactions {
		p := textPrefix(u.Interactions[i])
		switch {
		case p == "":
		case d.Interactions[i].IsNote():
			d.Interactions[i].Note = p + d.Interactions[i].Note
		case d.Interactions[i].Label == "":
			d.Interactions[i].Label = strings.TrimSpace(p)
		default:
			d.Interactions[i].Label = p + d.Interactions[i].Label
		}
	}
	d.Fragments = make([]model.Fragment, len(u.Diagram.Fragments))
	for i, f := range u.Diagram.Fragments {
		f.Over = append([]string(nil), f.Over...)
		f.Sections = append([]model.FragmentSection(nil), f.Sections...)
		fs := u.Fragments[i]
		for k := range f.Sections {
			if p := textPrefix(fs.Sections[k]); p != "" {
				f.Sections[k].Label = p + f.Sections[k].Label
			}
		}
		// The frame's status stamps the first guard only when that guard is
		// not already marked on its own account.
		if len(f.Sections) > 0 && fs.Sections[0] == Same {
			if p := textPrefix(fs.Status); p != "" {
				f.Sections[0].Label = p + f.Sections[0].Label
			}
		}
		d.Fragments[i] = f
	}
	return d
}

// SequenceChanges lists every change, one line each, in the fixed order
// added / removed / changed × actor / step / fragment / section, a step
// being a message or a note in timeline order. Removed actors and the
// actors of removed steps are named by their before labels; a message is
// named by its endpoints and, unless the label is one of its changed
// fields, its label; a note by its place, its actors and, unless the text
// changed, its text: `note over A, B "text"`, `note left of A "text"`. A
// changed line names the fields that differ; changed fragments have no
// line of their own. A message's line is a wire's, a note's a box's.
func SequenceChanges(u UnionSequence) []Change {
	unionLabel := func(id string) string {
		for _, a := range u.Diagram.Actors {
			if a.ID == id {
				return oneLine(a.Label)
			}
		}
		return id
	}
	beforeLabel := func(id string) string {
		if l, ok := u.BeforeLabels[id]; ok {
			return oneLine(l)
		}
		return unionLabel(id)
	}
	quoted := func(label string) string {
		if label == "" {
			return ""
		}
		return " " + strconv.Quote(label)
	}
	// step names a message by its endpoints, or a note by its place and
	// actors, then its label or text unless bare.
	step := func(it model.Interaction, removed, bare bool) string {
		name := unionLabel
		if removed {
			name = beforeLabel
		}
		if it.IsNote() {
			actors := make([]string, len(it.Actors))
			for k, id := range it.Actors {
				actors[k] = name(id)
			}
			s := "note " + notePlace(it.Place) + " " + strings.Join(actors, ", ")
			if !bare {
				s += quoted(it.Note)
			}
			return s
		}
		s := "message " + name(it.From) + " -> " + name(it.To)
		if !bare {
			s += quoted(it.Label)
		}
		return s
	}
	var out []Change
	add := func(s Status, wire bool, rest string) {
		out = append(out, Change{Status: s, Wire: wire, Text: string(s) + ": " + rest})
	}

	for _, id := range u.Diff.AddedActors {
		add(Added, false, "actor "+unionLabel(id))
	}
	for _, i := range u.Diff.AddedMessages {
		it := u.Diagram.Interactions[i]
		add(Added, !it.IsNote(), step(it, false, false))
	}
	for _, i := range u.Diff.AddedFragments {
		add(Added, false, "fragment "+u.Diagram.Fragments[i].Type.String())
	}
	for _, s := range u.Diff.AddedSections {
		add(Added, false, "section ["+oneLine(s.Label)+"] of "+s.Type.String())
	}
	for _, id := range u.Diff.RemovedActors {
		add(Removed, false, "actor "+beforeLabel(id))
	}
	for _, i := range u.Diff.RemovedMessages {
		it := u.Diagram.Interactions[i]
		add(Removed, !it.IsNote(), step(it, true, false))
	}
	for _, i := range u.Diff.RemovedFragments {
		add(Removed, false, "fragment "+u.Diagram.Fragments[i].Type.String())
	}
	for _, s := range u.Diff.RemovedSections {
		add(Removed, false, "section ["+oneLine(s.Label)+"] of "+s.Type.String())
	}
	for _, id := range u.Diff.ChangedActors {
		add(Changed, false, "actor "+unionLabel(id)+changedSuffix(u.Diff.ActorFields[id]))
	}
	for _, c := range u.Diff.ChangedMessages {
		now := u.Diagram.Interactions[c.Index]
		bare := c.Before.Label != now.Label || c.Before.Note != now.Note
		add(Changed, !now.IsNote(), step(now, false, bare)+changedSuffix(stepFields(c.Before, now)))
	}
	return out
}

// notePlace words a note's place as the change list names it: "over",
// "left of" or "right of".
func notePlace(p model.NotePlace) string {
	if p == model.NoteOver {
		return "over"
	}
	return p.String() + " of"
}

// SequenceLegend is the text diff's footer: SequenceChanges' lines.
func SequenceLegend(u UnionSequence) []string { return Texts(SequenceChanges(u)) }
