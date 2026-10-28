// Package font provides embedded font files and text measurement utilities.
// Font metrics are computed from the embedded TTF using golang.org/x/image/font/sfnt,
// so measurement is identical on all platforms with no system font dependency.
package font

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/oxforge/diago/internal/cells"
)

//go:embed fonts/Inter-Regular.ttf
var interRegularTTF []byte

//go:embed fonts/Pangolin-Regular.ttf
var pangolinRegularTTF []byte

type fontEntry struct {
	font *sfnt.Font
	ttf  []byte
}

var fonts map[string]fontEntry

func init() {
	fonts = make(map[string]fontEntry, 2)
	for name, ttf := range map[string][]byte{
		"Inter":    interRegularTTF,
		"Pangolin": pangolinRegularTTF,
	} {
		f, err := sfnt.Parse(ttf)
		if err != nil {
			// Panic is intentional: embedded font assets are baked in at compile time.
			// A parse failure here means the binary itself is corrupt.
			panic(fmt.Sprintf("font: failed to parse embedded %s: %v", name, err))
		}
		fonts[name] = fontEntry{font: f, ttf: ttf}
	}
}

func resolveFont(family string) *sfnt.Font {
	if entry, ok := fonts[family]; ok {
		return entry.font
	}
	return fonts["Inter"].font
}

// HasGlyph reports whether the family's face (Inter when unknown) has a glyph
// for r.
func HasGlyph(family string, r rune) bool {
	var buf sfnt.Buffer
	gid, err := resolveFont(family).GlyphIndex(&buf, r)
	return err == nil && gid != 0
}

// lineHeightEm is the line height in ems.
const lineHeightEm = 1.3

// LineHeight is the distance between consecutive lines of text drawn at
// sizePx px: 1.3 em, the one spacing the layout measures a block of lines by
// and every renderer draws its lines at. Every embedded face's ascent plus
// descent fits in it, so lines never overlap.
func LineHeight(sizePx float64) float64 {
	return lineHeightEm * sizePx
}

// MeasureText returns the extents of text drawn at sizePx px in family (Inter
// when unknown), in px, as a block of the lines its "\n" separate: w is the
// widest line's advance and h the line count times LineHeight(sizePx). An
// empty string is one empty line: zero width, one line height. A rune the
// face lacks measures one em, the fallback glyph a browser draws for it,
// unless it takes no display width (a combining mark, a joiner), when it
// measures 0.
func MeasureText(text string, sizePx float64, family string) (w, h float64) {
	f := resolveFont(family)
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		w = max(w, lineWidth(f, line, sizePx))
	}
	return w, float64(len(lines)) * LineHeight(sizePx)
}

// lineWidth is the advance of one line of text in f at sizePx px.
func lineWidth(f *sfnt.Font, line string, sizePx float64) float64 {
	ppem := fixed.Int26_6(math.Round(sizePx * 64))
	var buf sfnt.Buffer
	var covered fixed.Int26_6
	uncovered := 0.0
	for _, r := range line {
		if adv, ok := glyphAdvance(f, &buf, r, ppem); ok {
			covered += adv
		} else if cells.RuneWidth(r) > 0 {
			uncovered += sizePx
		}
	}
	return float64(covered)/64 + uncovered
}

// glyphAdvance is r's advance in f at ppem, and false when f has no glyph
// for r.
func glyphAdvance(f *sfnt.Font, buf *sfnt.Buffer, r rune, ppem fixed.Int26_6) (fixed.Int26_6, bool) {
	gid, err := f.GlyphIndex(buf, r)
	if err != nil || gid == 0 {
		return 0, false
	}
	adv, err := f.GlyphAdvance(buf, gid, ppem, xfont.HintingNone)
	if err != nil {
		return 0, false
	}
	return adv, true
}

// FontFacesCSS returns @font-face CSS blocks for the requested font families.
// The returned string is ready to embed inside an SVG <style> element.
func FontFacesCSS(families []string) string {
	var blocks []string
	for _, name := range families {
		entry, ok := fonts[name]
		if !ok {
			continue
		}
		b64 := base64.StdEncoding.EncodeToString(entry.ttf)
		block := fmt.Sprintf(`@font-face {
  font-family: '%s';
  font-style: normal;
  font-weight: 400;
  src: url('data:font/truetype;base64,%s') format('truetype');
}`, name, b64)
		blocks = append(blocks, block)
	}
	return strings.Join(blocks, "\n")
}

// EmbeddedTTFs returns a map of font family name to raw TTF bytes for all
// embedded fonts. Used by the PNG renderer to supply font files to resvg.
func EmbeddedTTFs() map[string][]byte {
	result := make(map[string][]byte, len(fonts))
	for name, entry := range fonts {
		result[name] = entry.ttf
	}
	return result
}
