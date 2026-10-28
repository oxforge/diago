package font

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/oxforge/diago/internal/cells"
)

func TestMeasureTextNonZero(t *testing.T) {
	w, h := MeasureText("Hello, World!", 14, "Inter")
	assert.Greater(t, w, 0.0, "width should be positive for non-empty text")
	assert.Greater(t, h, 0.0, "height should be positive")
}

func TestMeasureTextEmpty(t *testing.T) {
	w, h := MeasureText("", 14, "Inter")
	assert.Equal(t, 0.0, w, "empty string should have zero width")
	assert.Greater(t, h, 0.0, "empty string should still have non-zero height")
}

func TestMeasureTextProportional(t *testing.T) {
	wWide, _ := MeasureText("WW", 14, "Inter")
	wNarrow, _ := MeasureText("ii", 14, "Inter")
	assert.Greater(t, wWide, wNarrow, "wide glyphs (W) should be wider than narrow glyphs (i)")
}

func TestMeasureTextDeterministic(t *testing.T) {
	w1, h1 := MeasureText("Hello", 14, "Inter")
	w2, h2 := MeasureText("Hello", 14, "Inter")
	assert.Equal(t, w1, w2, "same input should return same width")
	assert.Equal(t, h1, h2, "same input should return same height")
}

func TestMeasureTextScalesWithSize(t *testing.T) {
	w14, _ := MeasureText("Hello", 14, "Inter")
	w28, _ := MeasureText("Hello", 28, "Inter")
	assert.Greater(t, w28, w14, "larger font size should produce wider text")
}

func TestMeasureTextWithFamily(t *testing.T) {
	wInter, hInter := MeasureText("Hello", 14, "Inter")
	assert.Greater(t, wInter, 0.0)
	assert.Greater(t, hInter, 0.0)

	wPango, hPango := MeasureText("Hello", 14, "Pangolin")
	assert.Greater(t, wPango, 0.0)
	assert.Greater(t, hPango, 0.0)

	assert.NotEqual(t, wInter, wPango, "Inter and Pangolin should produce different widths")
}

func TestMeasureTextUnknownFamilyFallsBackToInter(t *testing.T) {
	wInter, _ := MeasureText("Hello", 14, "Inter")
	wUnknown, _ := MeasureText("Hello", 14, "Unknown")
	assert.Equal(t, wInter, wUnknown, "unknown family should fall back to Inter")
}

func TestFontFacesCSSMultipleFamilies(t *testing.T) {
	css := FontFacesCSS([]string{"Inter", "Pangolin"})
	assert.Contains(t, css, "font-family: 'Inter'")
	assert.Contains(t, css, "font-family: 'Pangolin'")
	assert.Contains(t, css, "base64,")
}

func TestFontFacesCSSOnlyRequested(t *testing.T) {
	css := FontFacesCSS([]string{"Inter"})
	assert.Contains(t, css, "font-family: 'Inter'")
	assert.NotContains(t, css, "font-family: 'Pangolin'")
}

func TestHasGlyph(t *testing.T) {
	assert.True(t, HasGlyph("Inter", '→'))
	assert.True(t, HasGlyph("Pangolin", 'a'))
	assert.False(t, HasGlyph("Pangolin", '→'), "Pangolin has no arrow")
}

// advance is the width of s in Inter at ppem px, the sum of its glyphs'
// advances, as a renderer drawing font-size="ppem" lays them out.
func advance(t *testing.T, s string, ppem float64) float64 {
	t.Helper()
	f := fonts["Inter"].font
	var buf sfnt.Buffer
	var sum fixed.Int26_6
	for _, r := range s {
		gid, err := f.GlyphIndex(&buf, r)
		require.NoError(t, err)
		adv, err := f.GlyphAdvance(&buf, gid, fixed.Int26_6(math.Round(ppem*64)), xfont.HintingNone)
		require.NoError(t, err)
		sum += adv
	}
	return float64(sum) / 64
}

// TestMeasureText_MeasuresAtTheSizeItIsDrawn: a size is in px, the unit
// every renderer draws it in, so a label measures its drawn advance.
func TestMeasureText_MeasuresAtTheSizeItIsDrawn(t *testing.T) {
	const label, size = "Authentication Gateway", 14.0
	got, _ := MeasureText(label, size, "Inter")
	assert.InDelta(t, advance(t, label, size), got, 0.5)
}

// TestMeasureText_AnUncoveredRuneMeasuresOneEm: a rune the face lacks
// measures one em, the fallback glyph a browser draws for it, unless it
// takes no display width (a combining mark), when it measures 0. A rune
// the face has measures its own advance.
func TestMeasureText_AnUncoveredRuneMeasuresOneEm(t *testing.T) {
	const size = 14.0
	require.False(t, HasGlyph("Inter", '数'), "the case needs a rune Inter lacks")
	got, _ := MeasureText("数", size, "Inter")
	assert.InDelta(t, size, got, 0.01, "one em")

	m, _ := MeasureText("M", size, "Inter")
	assert.InDelta(t, advance(t, "M", size), m, 0.01, "a covered rune, its own advance")

	const acute = "\u0301"
	got, _ = MeasureText(acute, size, "Inter")
	if HasGlyph("Inter", 0x0301) {
		assert.InDelta(t, advance(t, acute, size), got, 0.01, "Inter covers U+0301: its own advance")
	} else {
		assert.Zero(t, got, "an uncovered mark of no display width")
	}
}

// TestMeasureText_AnUncoveredZeroWidthRuneMeasuresNothing: a rune neither
// face covers and that takes no display width, a joiner (U+200D) or a
// Thai vowel sign (U+0E31), measures 0, not the em an uncovered rune of
// some width does, so it adds nothing to the text it is in.
func TestMeasureText_AnUncoveredZeroWidthRuneMeasuresNothing(t *testing.T) {
	const size = 14.0
	for _, family := range []string{"Inter", "Pangolin"} {
		for _, r := range []rune{0x200D, 0x0E31} {
			require.False(t, HasGlyph(family, r), "the case needs a rune %s lacks: %U", family, r)
			require.Zero(t, cells.RuneWidth(r), "%U takes no display width", r)
			got, _ := MeasureText(string(r), size, family)
			assert.Zero(t, got, "%s %U alone", family, r)
			a, _ := MeasureText("a", size, family)
			got, _ = MeasureText("a"+string(r), size, family)
			assert.InDelta(t, a, got, 1e-9, "%s %U after a", family, r)
		}
	}
}

// TestMeasureText_MeasuresABlockOfLines: text is a block of the lines its
// "\n" separate, as wide as the widest and one line height per line.
func TestMeasureText_MeasuresABlockOfLines(t *testing.T) {
	w, h := MeasureText("ab\nabcd", 14, "Inter")
	wide, _ := MeasureText("abcd", 14, "Inter")
	assert.Equal(t, wide, w, "the widest line")
	assert.Equal(t, 2*LineHeight(14), h, "two lines")

	_, one := MeasureText("abcd", 14, "Inter")
	assert.Equal(t, LineHeight(14), one, "one line")
}

// TestLineHeight_ClearsEveryFace: the line height is at least each
// embedded face's ascent plus descent, so consecutive lines never overlap.
func TestLineHeight_ClearsEveryFace(t *testing.T) {
	const ppem = 100.0
	for _, family := range []string{"Inter", "Pangolin"} {
		var buf sfnt.Buffer
		m, err := fonts[family].font.Metrics(&buf, fixed.Int26_6(ppem*64), xfont.HintingNone)
		require.NoError(t, err)
		extent := float64(m.Ascent+m.Descent) / 64
		assert.LessOrEqual(t, extent, LineHeight(ppem), "%s: ascent+descent %.1f px at %g px", family, extent, ppem)
	}
}
