package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/oxforge/diago/internal/cells"
	"github.com/oxforge/diago/internal/diff"
	"github.com/oxforge/diago/internal/export"
	"github.com/oxforge/diago/internal/export/drawio"
	"github.com/oxforge/diago/internal/export/excalidraw"
	"github.com/oxforge/diago/internal/layout/layered"
	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/model"
	pngrender "github.com/oxforge/diago/internal/render/png"
	svgrender "github.com/oxforge/diago/internal/render/svg"
	textrender "github.com/oxforge/diago/internal/render/text"
	"github.com/oxforge/diago/internal/schema"
	"github.com/oxforge/diago/internal/theme"
)

// DiffOptions parameterizes RenderDiff.
type DiffOptions struct {
	Format     string // "svg" (default) | "png" | "text" ("txt" alias) | "drawio" | "excalidraw"
	Theme      string // theme name override (empty = use the after spec's theme field)
	PNG        pngrender.Options
	Caption    string             // names the two sides, the change list's first line ("" for none); see DiffCaption
	Advisories *[]schema.Advisory // optional sink: both specs checked as anchored, fields prefixed before./after., plus text-label-dropped and flat-edge-ranked
}

// DiffCaption is the first line of a diff's change list: the names of its
// two sides, old → new.
func DiffCaption(oldName, newName string) string { return oldName + " → " + newName }

// withFooter appends a text diff's change list to its art after one blank
// line: the caption, when there is one, then the change lines. With neither
// the art is returned as it is.
func withFooter(art, caption string, legend []string) string {
	lines := legend
	if caption != "" {
		lines = append([]string{caption}, legend...)
	}
	if len(lines) == 0 {
		return art
	}
	return strings.TrimRight(art, "\n") + "\n\n" + strings.Join(lines, "\n") + "\n"
}

// prefixFields puts side ("before", "after") in front of every field of a
// ValidationErrors; the whole document's field "" becomes side itself.
func prefixFields(err error, side string) error {
	var ve schema.ValidationErrors
	if !errors.As(err, &ve) {
		return err
	}
	out := make(schema.ValidationErrors, len(ve))
	for i, e := range ve {
		f := side
		if e.Field != "" {
			f += "." + e.Field
		}
		out[i] = schema.ValidationError{Field: f, Message: e.Message}
	}
	return out
}

func validationError(field, msg string) error {
	return schema.ValidationErrors{{Field: field, Message: msg}}
}

// diffInputs is the parsed pair; exactly one of the flow/sequence pairs is
// set. A class pair rides on the flow fields (a class spec parses to a
// model.Graph).
type diffInputs struct {
	kind                  string
	flowBefore, flowAfter *model.Graph
	seqBefore, seqAfter   *model.SequenceDiagram
}

// parseDiffInputs probes both types, parses both specs, and rejects mixed
// types on after.type. A spec error's field names its side (prefixFields):
// "before." or "after." in front of the spec's own field, or the bare
// "before" or "after" for an error on the whole document.
func parseDiffInputs(before, after []byte) (diffInputs, error) {
	bk, err := schema.DiagramType(before)
	if err != nil {
		return diffInputs{}, prefixFields(err, "before")
	}
	ak, err := schema.DiagramType(after)
	if err != nil {
		return diffInputs{}, prefixFields(err, "after")
	}
	if bk != ak {
		return diffInputs{}, validationError("after.type", fmt.Sprintf("must match before (%q), got %q", bk, ak))
	}
	switch bk {
	case "flow":
		bg, err := schema.ParseFlow(before)
		if err != nil {
			return diffInputs{}, prefixFields(err, "before")
		}
		ag, err := schema.ParseFlow(after)
		if err != nil {
			return diffInputs{}, prefixFields(err, "after")
		}
		return diffInputs{kind: "flow", flowBefore: bg, flowAfter: ag}, nil
	case "class":
		bg, err := schema.ParseClass(before)
		if err != nil {
			return diffInputs{}, prefixFields(err, "before")
		}
		ag, err := schema.ParseClass(after)
		if err != nil {
			return diffInputs{}, prefixFields(err, "after")
		}
		return diffInputs{kind: "class", flowBefore: bg, flowAfter: ag}, nil
	case "sequence":
		bd, err := schema.ParseSequence(before)
		if err != nil {
			return diffInputs{}, prefixFields(err, "before")
		}
		ad, err := schema.ParseSequence(after)
		if err != nil {
			return diffInputs{}, prefixFields(err, "after")
		}
		return diffInputs{kind: "sequence", seqBefore: bd, seqAfter: ad}, nil
	default:
		return diffInputs{}, fmt.Errorf("diff: unknown diagram type %q", bk)
	}
}

// layoutFlowDiff lays before and after out fresh and lays the union out
// anchored on before's carrier, its order completed from after's
// (diff.UnionGraph.Anchor; text: under the text profile, on the stamped
// copy so boxes fit their prefixes). Removed elements are real participants.
// On screen every node wraps as its own version's layout wraps it
// (versionCounts). It also returns the before layout's own carrier (basePG.LayoutHints),
// whose Ranked the union's anchor shares: flatRankedDiffFields checks a
// union flat edge's id against it to tell a kept fallback (S13, keepRanked)
// from a fresh one.
func layoutFlowDiff(ctx context.Context, u diff.UnionGraph, before, after *model.Graph, th theme.Theme, text bool) (*model.PositionedGraph, *model.LayoutHints, error) {
	union := u.Graph
	if text {
		union = diff.StampLabels(unmarkedGraph(u))
	}
	union.Title = u.Title
	basePG, err := layoutWith(ctx, *before, th, text, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("diff: layout before: %w", err)
	}
	afterPG, err := layoutWith(ctx, *after, th, text, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("diff: layout after: %w", err)
	}
	anchor := u.Anchor(basePG.LayoutHints, afterPG.LayoutHints)
	var pg *model.PositionedGraph
	if text {
		pg, err = layoutWith(ctx, union, th, true, anchor)
	} else {
		cfg := screenConfig(th)
		cfg.Size.Counts = versionCounts(basePG, afterPG)
		pg, err = layered.Layout(ctx, union, cfg, anchor)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("diff: layout union: %w", err)
	}
	reportContract(ctx, pg, union, text)
	return pg, basePG.LayoutHints, nil
}

// versionCounts is, per node of a diff, the line count its own version's
// layout gives its label (S13, Diff; S1, Parallel labels in a diff):
// after's for a node the after spec holds, before's for a removed one.
func versionCounts(before, after *model.PositionedGraph) map[string]int {
	counts := make(map[string]int, len(before.Nodes)+len(after.Nodes))
	for _, pg := range []*model.PositionedGraph{before, after} {
		for _, n := range pg.Nodes {
			counts[n.ID] = max(1, len(n.Lines))
		}
	}
	return counts
}

// graphStatuses is a flow or class union's statuses for a diff render, the
// SVG's (statusClass) and the exports', with its change list and caption.
// A member line of a class node without a member union follows its box;
// with one it carries its own per-member status, and none when that member
// is unchanged.
func graphStatuses(u diff.UnionGraph, caption string) *export.Diff {
	d := &export.Diff{Nodes: u.Nodes, Edges: u.Edges, Groups: u.Groups, Members: map[string]diff.Status{},
		Changes: diff.FlowChanges(u), Caption: caption}
	for _, n := range u.Graph.Nodes {
		if n.Members == nil {
			continue
		}
		mu, union := u.Members[n.ID]
		for _, comp := range []struct {
			name     string
			count    int
			statuses []diff.Status
		}{
			{"attributes", len(n.Members.Attributes), mu.AttrStatus},
			{"methods", len(n.Members.Methods), mu.MethodStatus},
		} {
			for i := range comp.count {
				s := d.Node(n.ID) // no member union: follow the box
				if union {
					s = ""
					if i < len(comp.statuses) && comp.statuses[i] != diff.Same {
						s = comp.statuses[i]
					}
				}
				if s != "" {
					d.Members[export.MemberKey(n.ID, comp.name, i)] = s
				}
			}
		}
	}
	return d
}

// statusClass maps a flow or class diff's statuses to CSS classes for the
// SVG renderer: an unchanged element is dimmed, and a member line with no
// status of its own takes no class.
func statusClass(d *export.Diff) func(kind, id string) string {
	return func(kind, id string) string {
		var s diff.Status
		switch kind {
		case "node":
			s = d.Node(id)
		case "edge":
			s = d.Edge(id)
		case "group":
			s = d.Group(id)
		case "member":
			if s = d.Members[id]; s == "" {
				return ""
			}
		}
		return statusClassName(s)
	}
}

// statusClassName is a status's CSS class: dimmed for an unchanged element.
func statusClassName(s diff.Status) string {
	if s == "" || s == diff.Same {
		return svgrender.ClassDimmed
	}
	return string(s)
}

// removedIDs is the set of ids that statuses marks removed.
func removedIDs(statuses map[string]diff.Status) map[string]bool {
	out := map[string]bool{}
	for id, s := range statuses {
		if s == diff.Removed {
			out[id] = true
		}
	}
	return out
}

// graphRemoved is a flow or class union's removed nodes, groups and edges
// (by union id), which the text diff draws dashed besides the "- " prefix
// diff.StampLabels gives their labels.
func graphRemoved(u diff.UnionGraph) *textrender.Options {
	return &textrender.Options{RemovedNodes: removedIDs(u.Nodes), RemovedGroups: removedIDs(u.Groups), RemovedEdges: removedIDs(u.Edges)}
}

// sequenceRemoved is a sequence union's removed actors and steps, messages
// and notes (by their index in the union), which the text diff draws
// dashed besides the "- " prefix diff.StampSequenceLabels gives their
// labels and texts.
func sequenceRemoved(u diff.UnionSequence) *textrender.Options {
	messages := map[int]bool{}
	for i, s := range u.Interactions {
		if s == diff.Removed {
			messages[i] = true
		}
	}
	return &textrender.Options{RemovedActors: removedIDs(u.Actors), RemovedMessages: messages}
}

// unmarkedGraph is u with the zero-width runes that open a node or group
// label dropped (cells.TrimMarks): the text diff writes each label after
// its status prefix (diff.StampLabels), whose blank they would mark.
func unmarkedGraph(u diff.UnionGraph) diff.UnionGraph {
	u.Graph.Nodes = slices.Clone(u.Graph.Nodes)
	for i := range u.Graph.Nodes {
		u.Graph.Nodes[i].Label = cells.TrimMarks(u.Graph.Nodes[i].Label)
	}
	u.Graph.Groups = slices.Clone(u.Graph.Groups)
	for i := range u.Graph.Groups {
		u.Graph.Groups[i].Label = cells.TrimMarks(u.Graph.Groups[i].Label)
	}
	return u
}

// unmarkedSequence is unmarkedGraph for a sequence union: actor and
// message labels, note texts and section guards
// (diff.StampSequenceLabels).
func unmarkedSequence(u diff.UnionSequence) diff.UnionSequence {
	d := &u.Diagram
	d.Actors = slices.Clone(d.Actors)
	for i := range d.Actors {
		d.Actors[i].Label = cells.TrimMarks(d.Actors[i].Label)
	}
	d.Interactions = slices.Clone(d.Interactions)
	for i := range d.Interactions {
		d.Interactions[i].Label = cells.TrimMarks(d.Interactions[i].Label)
		if note := cells.TrimMarks(d.Interactions[i].Note); note != "" {
			d.Interactions[i].Note = note // a note of marks alone stays a note
		}
	}
	d.Fragments = slices.Clone(d.Fragments)
	for i := range d.Fragments {
		f := &d.Fragments[i]
		f.Sections = slices.Clone(f.Sections)
		for k := range f.Sections {
			f.Sections[k].Label = cells.TrimMarks(f.Sections[k].Label)
		}
	}
	return u
}

// layoutSequenceDiff lays the union out with the activation mask: under the
// text profile on the stamped copy (so boxes and rows fit the prefixes), or
// under the theme's screen profile.
func layoutSequenceDiff(u diff.UnionSequence, th theme.Theme, text bool) *model.PositionedSequence {
	opts := seqlayout.LayoutOptions{InactiveInteractions: u.Removed}
	u.Diagram.Title = u.Title // after's title, in both profiles
	if text {
		p := seqlayout.TextProfile()
		ps := seqlayout.LayoutWithOptions(diff.StampSequenceLabels(unmarkedSequence(u)), p, opts)
		seqlayout.NormalizeSequenceWithProfile(ps, p)
		return ps
	}
	p := sequenceScreenProfile(th)
	ps := seqlayout.LayoutWithOptions(u.Diagram, p, opts)
	seqlayout.NormalizeSequenceWithProfile(ps, p)
	return ps
}

// sequenceStatuses is a sequence union's statuses for a diff render, the
// SVG's (sequenceStatusClass) and the exports', with its change list and
// caption.
func sequenceStatuses(u diff.UnionSequence, caption string) *export.Diff {
	d := &export.Diff{Actors: u.Actors, Interactions: u.Interactions,
		Fragments: make([]diff.Status, len(u.Fragments)), Sections: make([][]diff.Status, len(u.Fragments)),
		Changes: diff.SequenceChanges(u), Caption: caption}
	for i, f := range u.Fragments {
		d.Fragments[i], d.Sections[i] = f.Status, f.Sections
	}
	return d
}

// sequenceStatusClass maps a sequence diff's statuses to CSS classes: same
// elements are dimmed, except a same section, which defers to its frame.
func sequenceStatusClass(d *export.Diff) func(kind, id string) string {
	return func(kind, id string) string {
		switch kind {
		case "actor", "lifeline":
			return statusClassName(d.Actor(id))
		case "interaction":
			return statusClassName(d.Interaction(index(id)))
		case "fragment":
			return statusClassName(d.Fragment(index(id)))
		case "section":
			f, k, _ := strings.Cut(id, "/")
			if s := d.Section(index(f), index(k)); s != diff.Same {
				return string(s)
			}
			return ""
		}
		return svgrender.ClassDimmed
	}
}

// index is an element id that numbers its element, -1 for one that does
// not.
func index(id string) int {
	i, err := strconv.Atoi(id)
	if err != nil {
		return -1
	}
	return i
}

// RenderDiff renders the union of two specs with per-element status. When
// opts.Advisories is set, both specs are checked as anchored and their
// findings are merged with fields prefixed before./after., with the union
// render's dropped labels and ranked flat edges (diffAdvisories).
func RenderDiff(ctx context.Context, before, after []byte, opts DiffOptions) ([]byte, error) {
	data, dropped, flatRanked, err := renderDiff(ctx, before, after, opts)
	if err != nil {
		return nil, err
	}
	if opts.Advisories != nil {
		advs, err := diffAdvisories(before, after, dropped, flatRanked)
		if err != nil {
			return nil, err
		}
		*opts.Advisories = advs
	}
	return data, nil
}

// renderDiff renders the union of before and after with per-element
// status. Validation errors carry before/after prefixes. flatRanked names
// the union edges the layout ranked (flatRankedDiffFields); nil for a
// sequence diff, which has no flat edges.
func renderDiff(ctx context.Context, before, after []byte, opts DiffOptions) ([]byte, []textrender.DroppedLabel, []flatRankedField, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("diff: %w", err)
	}
	format := normalizeFormat(opts.Format)
	switch format {
	case "svg", "png", "text", "drawio", "excalidraw":
	default:
		return nil, nil, nil, fmt.Errorf("diff: unsupported format %q: want svg, png, text, drawio, or excalidraw", opts.Format)
	}
	in, err := parseDiffInputs(before, after)
	if err != nil {
		return nil, nil, nil, err
	}
	// Text art ignores the theme, but one that does not load is still an error.
	th, err := specTheme(after, opts.Theme)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("diff: %w", prefixFields(err, "after"))
	}

	if in.kind == "sequence" {
		u := diff.BuildUnionSequence(in.seqBefore, in.seqAfter)
		if format == "text" {
			ps := layoutSequenceDiff(u, th, true)
			res := textrender.RenderSequenceWithOptions(ps, u.Diagram.Activations, sequenceRemoved(u))
			return []byte(withFooter(res.Art, opts.Caption, diff.SequenceLegend(u))), res.DroppedLabels, nil, nil
		}
		ps := layoutSequenceDiff(u, th, false)
		d := sequenceStatuses(u, opts.Caption)
		switch format {
		case "drawio":
			return drawio.ExportSequence(ps, th, d), nil, nil, nil
		case "excalidraw":
			data, err := excalidraw.ExportSequence(ps, th, d)
			return data, nil, nil, err
		}
		svg := svgrender.RenderSequenceWithOptions(ps, th, &svgrender.RenderOptions{
			Class:       sequenceStatusClass(d),
			Styles:      svgrender.SequenceDiffStyles(th),
			MarkerFills: statusFills(th),
			StatusPaint: true,
			Changes:     changeLines(d.Changes, th),
			Caption:     d.Caption,
		})

		if format == "png" {
			png, err := pngrender.Render(ctx, []byte(svg), opts.PNG)
			return png, nil, nil, err
		}
		return []byte(svg), nil, nil, nil
	}

	bg, ag := in.flowBefore, in.flowAfter
	u := diff.BuildUnion(bg, ag)

	if format == "text" {
		pg, basePrev, err := layoutFlowDiff(ctx, u, bg, ag, th, true)
		if err != nil {
			return nil, nil, nil, err
		}
		flatRanked := flatRankedDiffFields(pg, bg, ag, u.RemovedEdgeIDs, basePrev)
		res, err := textrender.RenderWithOptions(pg, graphRemoved(u))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("diff: render text: %w", err)
		}
		return []byte(withFooter(res.Art, opts.Caption, diff.FlowLegend(u))), res.DroppedLabels, flatRanked, nil
	}

	pg, basePrev, err := layoutFlowDiff(ctx, u, bg, ag, th, false)
	if err != nil {
		return nil, nil, nil, err
	}
	flatRanked := flatRankedDiffFields(pg, bg, ag, u.RemovedEdgeIDs, basePrev)
	pg.LayoutHints = nil // a diff picture is not a render to anchor on
	d := graphStatuses(u, opts.Caption)
	switch format {
	case "drawio":
		return drawio.Export(pg, th, d), nil, flatRanked, nil
	case "excalidraw":
		data, err := excalidraw.Export(pg, th, d)
		return data, nil, flatRanked, err
	}
	styles := svgrender.DiffStyles(th)
	if in.kind == "class" {
		styles = svgrender.ClassDiffStyles(th)
	}
	svg := svgrender.RenderWithOptions(pg, th, &svgrender.RenderOptions{
		Class:       statusClass(d),
		Styles:      styles,
		MarkerFills: statusFills(th),
		StatusPaint: true,
		Changes:     changeLines(d.Changes, th),
		Caption:     d.Caption,
	})

	if format == "png" {
		png, err := pngrender.Render(ctx, []byte(svg), opts.PNG)
		return png, nil, flatRanked, err
	}
	return []byte(svg), nil, flatRanked, nil
}

// statusFills maps each status class to its color in the theme's diff
// palette: the markers a status edge or message takes.
func statusFills(th theme.Theme) map[string]string {
	return map[string]string{
		string(diff.Added): th.Diff.Added, string(diff.Changed): th.Diff.Changed, string(diff.Removed): th.Diff.Removed,
	}
}

// changeLines maps the diff's change list to the SVG renderer's rows,
// colored by the theme's diff palette; a removed line's sample is dashed.
func changeLines(changes []diff.Change, th theme.Theme) []svgrender.ChangeLine {
	fills := statusFills(th)
	out := make([]svgrender.ChangeLine, len(changes))
	for i, c := range changes {
		out[i] = svgrender.ChangeLine{Color: fills[string(c.Status)], Dashed: c.Status == diff.Removed, Wire: c.Wire, Text: c.Text}
	}
	return out
}
