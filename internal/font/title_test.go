package font

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTitleBand_MatchesTheSVG(t *testing.T) {
	const base = 14.0
	for _, tc := range []struct {
		title string
		lines float64
	}{{"Showcase", 1}, {"A\nB", 2}} {
		t.Run(tc.title, func(t *testing.T) {
			size, height, width := TitleBand(tc.title, base, "Inter")
			w, _ := MeasureText(tc.title, 17, "Inter")
			assert.Equal(t, 17.0, size)
			assert.InDelta(t, 17+16+(tc.lines-1)*LineHeight(17), height, 1e-9)
			assert.InDelta(t, w+20, width, 1e-9)
		})
	}
	size, height, width := TitleBand("", base, "Inter")
	assert.Zero(t, size+height+width, "an empty title has no band")
}
