package sequence_test

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	seqlayout "github.com/oxforge/diago/internal/layout/sequence"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateUnchanged = flag.Bool("update", false, "rewrite testdata/unchanged-layouts.jsonl from the current layout")

// unchangedPath holds the layouts TestLayout_OldSpecsUnchanged compares
// against, one JSON object per line: a spec's name, its profile and its
// normalized layout.
var unchangedPath = filepath.Join("testdata", "unchanged-layouts.jsonl")

// unchangedRecord is one line of unchangedPath.
type unchangedRecord struct {
	Name    string          `json:"name"`
	Profile string          `json:"profile"`
	Layout  json.RawMessage `json:"layout"`
}

// corpusLikeSpec has every message style, a self-message, colors, a title,
// actors of both kinds, every fragment type and a section starting on a
// self-message.
const corpusLikeSpec = `{"type":"sequence","title":"Checkout\nflow","actors":[{"id":"u","label":"Shopper","kind":"actor"},{"id":"w","label":"Web App","color":"blue"},
{"id":"p","label":"Payments\nService"},{"id":"q","label":"Queue"},{"id":"d","label":"Database","color":"#2f9e44"}],
"interactions":[{"from":"u","to":"w","label":"checkout"},{"from":"w","to":"p","label":"authorize card","color":"red"},
{"from":"p","to":"d","label":"INSERT charge"},{"from":"d","to":"p","label":"ok","style":"dashed"},{"from":"p","to":"q","label":"charge.created","style":"async"},
{"from":"p","to":"w","label":"authorized","style":"dashed"},{"from":"w","to":"w","label":"render\nreceipt"},{"from":"w","to":"u","label":"receipt"},
{"from":"q","to":"d","label":"archive"},{"from":"u","to":"d","label":"audit lookup across every service"}],
"fragments":[{"type":"break","over":["p"],"sections":[{"label":"card declined","start":2,"end":3}]},
{"type":"par","over":["p","q"],"sections":[{"label":"notify","start":4,"end":4},{"label":"reply","start":5,"end":5}]},
{"type":"opt","over":["w"],"sections":[{"start":6,"end":6}]},
{"type":"loop","over":["q","d"],"sections":[{"label":"each\nevent","start":8,"end":8}]}]}`

// unchangedSpecs are the specs without notes TestLayout_OldSpecsUnchanged
// lays out: the corpus-like spec and the specs of this package's tests,
// some with activations off.
func unchangedSpecs(t *testing.T) map[string]string {
	t.Helper()
	specs := map[string]string{
		"corpus-like":        corpusLikeSpec,
		"corpus-like no bar": strings.Replace(corpusLikeSpec, `"type":"sequence",`, `"type":"sequence","activations":false,`, 1),
		"showcase":           showcaseSpec,
		"self":               selfSpec,
		"header":             headerSpec,
		"multi-line header":  multiHeaderSpec,
		"repro":              reproSpec,
		"deep":               deepSpec(),
		"multi-line nested":  multiNestedSpec,
		"guard 12":           guardSpec(12),
		"multi-line guard 7": multiGuardSpec(7),
		"block":              blockSpec(`one\ntwo\nthree`, false, true),
		"self block":         blockSpec(`one\ntwo`, true, false),
		"guarded":            guardedSpec(`a\nb`, "c"),
		"actor kind":         actorKindSpec("actor", "API\nGateway\nService"),
	}
	for i, c := range nestedCases {
		specs[fmt.Sprintf("nested %d", i)] = c.spec
	}
	for _, f := range []string{"crossing-label.json", "self-label-spacing.json"} {
		raw, err := os.ReadFile(filepath.Join("testdata", f))
		require.NoError(t, err)
		specs[f] = string(raw)
	}
	return specs
}

// unchangedLayouts lays every unchangedSpecs spec out in both profiles,
// normalized, sorted by name and profile.
func unchangedLayouts(t *testing.T) []unchangedRecord {
	t.Helper()
	specs := unchangedSpecs(t)
	var out []unchangedRecord
	for name, spec := range specs {
		d, err := schema.ParseSequence([]byte(spec))
		require.NoError(t, err, name)
		for _, np := range screenAndText() {
			ps := seqlayout.LayoutWithProfile(*d, np.p)
			seqlayout.NormalizeSequenceWithProfile(ps, np.p)
			raw, err := json.Marshal(ps)
			require.NoError(t, err)
			out = append(out, unchangedRecord{Name: name, Profile: np.name, Layout: raw})
		}
	}
	slices.SortFunc(out, func(a, b unchangedRecord) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Profile, b.Profile))
	})
	return out
}

// A spec with no note lays out byte-identically to the layout the
// timeline engine gave it before notes existed, compared by its JSON, in
// both profiles: notes move nothing in a diagram without one. Rewrite the
// file with -update only for a change meant to move these layouts.
func TestLayout_OldSpecsUnchanged(t *testing.T) {
	got := unchangedLayouts(t)
	if *updateUnchanged {
		var b bytes.Buffer
		for _, r := range got {
			line, err := json.Marshal(r)
			require.NoError(t, err)
			b.Write(line)
			b.WriteByte('\n')
		}
		require.NoError(t, os.WriteFile(unchangedPath, b.Bytes(), 0o644))
		return
	}

	f, err := os.Open(unchangedPath)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	want := map[string]unchangedRecord{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var r unchangedRecord
		require.NoError(t, json.Unmarshal(sc.Bytes(), &r))
		want[r.Name+"/"+r.Profile] = r
	}
	require.NoError(t, sc.Err())
	require.Len(t, want, len(got), "every spec has its layout in %s", unchangedPath)
	for _, r := range got {
		w, ok := want[r.Name+"/"+r.Profile]
		if !assert.True(t, ok, "%s/%s has no layout in %s", r.Name, r.Profile, unchangedPath) {
			continue
		}
		if !bytes.Equal(w.Layout, r.Layout) {
			assert.JSONEq(t, string(w.Layout), string(r.Layout), "%s/%s moved", r.Name, r.Profile)
			assert.Fail(t, "not byte-identical", "%s/%s", r.Name, r.Profile)
		}
	}
}
