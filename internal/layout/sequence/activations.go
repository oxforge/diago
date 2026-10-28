package sequence

import (
	"cmp"
	"slices"
	"sort"

	"github.com/oxforge/diago/internal/model"
)

// computeActivations builds the activation bars (SQ5): from the messages'
// flags when the diagram is explicit (explicitActivations), else the
// engine's (engineActivations). Notes touch no bar in either mode: a bar
// open on a note's actor runs on through its row (SQ3.7). inactive is
// index-parallel to interactions: a masked interaction (inactive[i] true)
// keeps its row but neither opens nor closes a bar, nor makes the diagram
// explicit (SQ5.6); a nil or shorter slice means every interaction is
// active.
func computeActivations(
	interactions []model.Interaction,
	interactionY []float64,
	notes []noteSize,
	actorIndex map[string]int,
	posActors []model.PositionedActor,
	p Profile,
	inactive []bool,
) []model.PositionedActivation {
	if explicitActivations(interactions, inactive) {
		return flagActivations(interactions, interactionY, notes, actorIndex, posActors, p, inactive)
	}
	return engineActivations(interactions, interactionY, actorIndex, posActors, p, inactive)
}

// masked reports whether interaction i is masked by inactive.
func masked(inactive []bool, i int) bool { return i < len(inactive) && inactive[i] }

// explicitActivations reports whether a message the layout keeps, one
// inactive does not mask, sets either activation flag (SQ5.2).
func explicitActivations(interactions []model.Interaction, inactive []bool) bool {
	for i, it := range interactions {
		if !masked(inactive, i) && !it.IsNote() && (it.Activate || it.Deactivate) {
			return true
		}
	}
	return false
}

// activationBar is the bar on actor id at depth, height tall from top,
// ActivationWidth wide: centered on the actor's lifeline at depth 0 and,
// on screen, depth·ActivationWidth/2 right of that; text art has no half
// cells, so a text bar at any depth lies in the lifeline's column (SQ5.3).
func activationBar(id string, depth int, top, height float64, actorIndex map[string]int, posActors []model.PositionedActor, p Profile) model.PositionedActivation {
	x := posActors[actorIndex[id]].LineX - p.ActivationWidth/2
	if !p.TextMode() {
		x += float64(depth) * p.ActivationWidth / 2
	}
	return model.PositionedActivation{ActorID: id, X: x, Y: top, Width: p.ActivationWidth, Height: height, Depth: depth}
}

// flagActivations builds the bars of an explicit diagram from the flags of
// its kept messages (SQ5.2-SQ5.4): a message deactivates its from actor
// first, closing the innermost bar open on it at the message's Y (none
// when no bar is open, as after a masked activation), then activates its
// to actor, opening a bar there one depth deeper than the bars already
// open on it. A bar still open after the last step ends
// InteractionSpacingY/2 below that step's bottom (stepBottom); in text,
// where that half is the step's own row, no sooner than
// InteractionSpacingY below its top, as the engine's stub, so it shows
// below the message that opens it (SQ5.4). The bars
// are listed by depth, so a deeper one is drawn over the shallower ones,
// in the order they close, then the open ones by actor and depth.
func flagActivations(
	interactions []model.Interaction,
	interactionY []float64,
	notes []noteSize,
	actorIndex map[string]int,
	posActors []model.PositionedActor,
	p Profile,
	inactive []bool,
) []model.PositionedActivation {
	var result []model.PositionedActivation
	// open maps an actor id to the tops of its open bars, outermost first.
	open := make(map[string][]float64)
	for i, it := range interactions {
		if masked(inactive, i) || it.IsNote() {
			continue
		}
		y := interactionY[i]
		if tops := open[it.From]; it.Deactivate && len(tops) > 0 {
			d := len(tops) - 1
			result = append(result, activationBar(it.From, d, tops[d], y-tops[d], actorIndex, posActors, p))
			open[it.From] = tops[:d]
		}
		if it.Activate {
			open[it.To] = append(open[it.To], y)
		}
	}
	if n := len(interactions); n > 0 {
		end := stepBottom(interactions[n-1], interactionY[n-1], notes[n-1], p) + p.InteractionSpacingY/2
		for _, a := range posActors {
			for d, top := range open[a.ID] {
				bottom := end
				if p.TextMode() {
					bottom = max(bottom, top+p.InteractionSpacingY)
				}
				result = append(result, activationBar(a.ID, d, top, bottom-top, actorIndex, posActors, p))
			}
		}
	}
	slices.SortStableFunc(result, func(a, b model.PositionedActivation) int { return cmp.Compare(a.Depth, b.Depth) })
	return result
}

// engineActivations builds the engine's bars (SQ5.1), for a diagram that
// is not explicit. An actor becomes active (receives a box) when it
// appears as "to" of any interaction. The box closes (its bottom is set)
// when that actor next appears as "from" of any interaction.
// Self-messages do not create activation boxes, and notes touch none.
func engineActivations(
	interactions []model.Interaction,
	interactionY []float64,
	actorIndex map[string]int,
	posActors []model.PositionedActor,
	p Profile,
	inactive []bool,
) []model.PositionedActivation {
	// p.ActivationWidth is the logical width of an activation box in pixels
	// used for layout positioning. The theme's activation stroke width is
	// separate and controls only the visual rendering; the two are
	// intentionally decoupled so that theme changes don't affect layout
	// geometry.
	var result []model.PositionedActivation
	// activeBoxes maps actorID → the current open activation box top Y.
	activeBoxes := make(map[string]float64)

	for i, it := range interactions {
		y := interactionY[i]

		if masked(inactive, i) {
			continue // masked: keeps its row, touches no bar
		}

		if it.IsNote() {
			continue // a note touches no bar (SQ3.7)
		}

		if it.From == it.To {
			// Self-messages don't affect activations.
			continue
		}

		// Async (fire-and-forget) messages don't close the sender's activation.
		// Only synchronous messages (solid/dashed) close the "from" actor's box.
		if it.Style != model.InteractionAsync {
			// Close the "from" actor's activation box if it has one.
			if topY, ok := activeBoxes[it.From]; ok {
				result = append(result, activationBar(it.From, 0, topY, y-topY, actorIndex, posActors, p))
				delete(activeBoxes, it.From)
			}
		}

		// Open an activation box on the "to" actor.
		// Async messages are fire-and-forget — they don't activate the target.
		// Only open if not already active (avoid nesting for simplicity).
		if it.Style != model.InteractionAsync {
			if _, already := activeBoxes[it.To]; !already {
				activeBoxes[it.To] = y
			}
		}
	}

	// Close any remaining open activation boxes with a default height.
	// Sort actor IDs for deterministic output.
	type unclosed struct {
		id   string
		topY float64
	}
	var remaining []unclosed
	for id, topY := range activeBoxes {
		remaining = append(remaining, unclosed{id, topY})
	}
	sort.Slice(remaining, func(i, j int) bool {
		return actorIndex[remaining[i].id] < actorIndex[remaining[j].id]
	})
	for _, r := range remaining {
		result = append(result, activationBar(r.id, 0, r.topY, p.InteractionSpacingY, actorIndex, posActors, p))
	}

	return result
}
