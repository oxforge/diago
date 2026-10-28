package theme

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/oxforge/diago/themes"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultThemeSetsWhatValidateDoesNot: Load validates a theme, so the
// default's colors, strokes and fonts are already checked; these are the
// fields validate leaves open.
func TestDefaultThemeSetsWhatValidateDoesNot(t *testing.T) {
	th := DefaultTheme()
	assert.Equal(t, "default", th.Name)
	assert.Greater(t, th.Node.Padding.X, 0.0, "Node.Padding.X should be positive")
	assert.Greater(t, th.Node.Padding.Y, 0.0, "Node.Padding.Y should be positive")
	assert.NotEmpty(t, th.Group.StrokeDash, "Group.StrokeDash should be set")
}

func TestTheme_DiffColors(t *testing.T) {
	for name, want := range map[string]DiffStyle{
		"default":  {Added: "#2f9e44", Changed: "#1971c2", Removed: "#e03131"},
		"dark":     {Added: "#51cf66", Changed: "#4dabf7", Removed: "#ff6b6b"},
		"midnight": {Added: "#51cf66", Changed: "#74c0fc", Removed: "#ff6b6b"},
		"sketch":   {Added: "#2b8a3e", Changed: "#1864ab", Removed: "#c92a2a"},
	} {
		th, err := Load(name)
		require.NoError(t, err, name)
		assert.Equal(t, want, th.Diff, name)
	}
}

func TestTheme_DiffFallbackToPalette(t *testing.T) {
	colors := map[string]string{"green": "#00ff00", "blue": "#0000ff", "red": "#ff0000", "orange": "#ff8800"}
	assert.Equal(t, DiffStyle{Added: "#00ff00", Changed: "#0000ff", Removed: "#ff0000"}, DiffStyle{}.orPalette(colors),
		"no diff block: green, blue and red")
	assert.Equal(t, DiffStyle{Added: "#00ff00", Changed: "#222222", Removed: "#ff0000"}, DiffStyle{Changed: "#222222"}.orPalette(colors),
		"a partial block falls back per key")
	full := DiffStyle{Added: "#111111", Changed: "#222222", Removed: "#333333"}
	assert.Equal(t, full, full.orPalette(colors))
}

func TestDefaultThemeHasClassStyle(t *testing.T) {
	th := DefaultTheme()
	assert.Equal(t, "Inter", th.Class.MemberFont.Family)
	assert.Equal(t, 12.0, th.Class.MemberFont.Size)
	assert.Equal(t, th.Node.Font.Color, th.Class.MemberFont.Color)
	assert.Equal(t, 1.0, th.Class.SeparatorWidth)
}

func TestTheme_Accent(t *testing.T) {
	th := Theme{Colors: map[string]string{"red": "#e03131"}}
	for _, tc := range []struct{ color, want string }{
		{"", ""},
		{"red", "#e03131"},
		{"#123456", "#123456"},
		{"teal", ""},
	} {
		assert.Equal(t, tc.want, th.Accent(tc.color), "%q", tc.color)
	}
}

// SQ3.6: every built-in theme sets its note block, and a theme without
// one, or with part of one, loads with the colors it leaves out derived
// from colors.yellow as an accented node's are.
func TestTheme_NoteFallsBackToYellow(t *testing.T) {
	for _, name := range []string{"default", "dark", "midnight", "sketch"} {
		raw, err := themes.FS.ReadFile(name + ".json")
		require.NoError(t, err)
		var file map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &file))
		_, ok := file["note"]
		assert.True(t, ok, "%s sets its note block", name)
		th, err := Load(name)
		require.NoError(t, err)
		assert.NotEqual(t, NoteStyle{}, th.Note, name)
	}

	def, err := themes.FS.ReadFile("default.json")
	require.NoError(t, err)
	var file map[string]any
	require.NoError(t, json.Unmarshal(def, &file))
	dir := t.TempDir()
	write := func(name string, note any) {
		f := maps.Clone(file)
		f["name"] = name
		if note == nil {
			delete(f, "note")
		} else {
			f["note"] = note
		}
		data, err := json.Marshal(f)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), data, 0o644))
	}
	write("nonote", nil)
	write("halfnote", map[string]string{"fill": "#123456"})
	write("badnote", map[string]string{"fill": "yellowish"})
	t.Setenv("DIAGO_THEME_DIR", dir)

	th, err := Load("nonote")
	require.NoError(t, err, "a theme without a note block loads")
	dc := DeriveColors(th.Colors["yellow"], th.Background, ElementNode)
	assert.Equal(t, NoteStyle(dc), th.Note, "colors derived from colors.yellow")

	th, err = Load("halfnote")
	require.NoError(t, err)
	assert.Equal(t, NoteStyle{Fill: "#123456", Stroke: dc.Stroke, Text: dc.Text}, th.Note, "a partial block falls back per key")

	_, err = Load("badnote")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "note.fill")
}
