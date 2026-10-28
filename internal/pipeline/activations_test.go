package pipeline

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oxforge/diago/internal/schema"
)

// nestedActivations activates b twice and deactivates it twice (SQ5.3):
// an outer bar at depth 0 and an inner one at depth 1.
const nestedActivations = `{"type":"sequence","actors":[{"id":"a","label":"Alice"},{"id":"b","label":"Bob"}],
"interactions":[{"from":"a","to":"b","label":"call","activate":true},{"from":"a","to":"b","label":"again","activate":true},
{"from":"b","to":"a","label":"back","style":"dashed","deactivate":true},{"from":"b","to":"a","label":"done","style":"dashed","deactivate":true}]}`

// SQ5.3: on screen a nested bar lies half a bar right of the outer one,
// as wide, and is drawn after it, over it; text art draws both in the
// lifeline's column, every bar glyph and the departures from it in one
// column, Bob's.
func TestRender_NestedActivations(t *testing.T) {
	ctx := context.Background()
	d, err := schema.ParseSequence([]byte(nestedActivations))
	require.NoError(t, err)
	th, err := resolveTheme("default")
	require.NoError(t, err)
	ps := layoutSequenceScreen(*d, th)
	require.Len(t, ps.Activations, 2)
	require.Equal(t, []int{0, 1}, []int{ps.Activations[0].Depth, ps.Activations[1].Depth}, "Bob's outer and inner bars")

	out, err := renderSVG(ctx, []byte(nestedActivations), "")
	require.NoError(t, err)
	var bars [][2]float64 // x, width, in document order
	dec := xml.NewDecoder(strings.NewReader(out))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "rect" {
			continue
		}
		attrs := map[string]string{}
		for _, a := range se.Attr {
			attrs[a.Name.Local] = a.Value
		}
		if attrs["fill"] != th.Activation.Fill || attrs["stroke"] != th.Activation.Stroke {
			continue
		}
		x, err := strconv.ParseFloat(attrs["x"], 64)
		require.NoError(t, err, "a bar's x")
		w, err := strconv.ParseFloat(attrs["width"], 64)
		require.NoError(t, err, "a bar's width")
		bars = append(bars, [2]float64{x, w})
	}
	require.Len(t, bars, 2, "the two bars")
	assert.Equal(t, bars[0][1], bars[1][1], "as wide")
	assert.Equal(t, th.Activation.Width, bars[0][1])
	assert.InDelta(t, bars[0][0]+th.Activation.Width/2, bars[1][0], 1e-9, "the inner bar half a bar right, drawn after the outer one")

	text, err := RenderWithOptions(ctx, []byte(nestedActivations), Options{Format: "text"})
	require.NoError(t, err)
	cols, heads := map[int]int{}, map[int]int{}
	for _, line := range strings.Split(string(text), "\n") {
		for c, r := range []rune(line) {
			switch {
			case strings.ContainsRune("┃┠┨", r):
				cols[c]++
			case r == '►':
				heads[c]++
			}
		}
	}
	require.Len(t, cols, 1, "every bar in one column: %v\n%s", cols, text)
	assert.Equal(t, map[int]int{}, func() map[int]int {
		for c := range cols {
			delete(heads, c)
		}
		return heads
	}(), "the column of the heads of the messages to Bob, his lifeline's:\n%s", text)
}
