package mermaid

import (
	"testing"

	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
)

// A <br> tag is written <br>, <br/> or <br />, in any case; breakTags
// writes each as "\n" and spaceTags a run of them as one space, with the
// spaces and tabs beside them, as Mermaid's HTML labels collapse them.
// Anything else that only looks like one is text.
func TestBreakTags(t *testing.T) {
	for _, c := range []struct{ in, lines, spaced string }{
		{"one<br>two", "one\ntwo", "one two"},
		{"one<br/>two", "one\ntwo", "one two"},
		{"one<br />two", "one\ntwo", "one two"},
		{"one<BR>two<Br/>three<bR  />four", "one\ntwo\nthree\nfour", "one two three four"},
		{"<br><br>", "\n\n", " "},
		{"one <br> two", "one\ntwo", "one two"},
		{"one\t<br/>  two", "one\ntwo", "one two"},
		{"a<br><br>b", "a\n\nb", "a b"},
		{"a<br> <br>b", "a\n\nb", "a b"},
		{"a <br/>\t<BR> <br /> b", "a\n\n\nb", "a b"},
		{"  <br>x", "\nx", " x"},
	} {
		got, ok := breakTags(c.in)
		assert.True(t, ok, c.in)
		assert.Equal(t, c.lines, got, c.in)
		got, ok = spaceTags(c.in)
		assert.True(t, ok, c.in)
		assert.Equal(t, c.spaced, got, c.in)
	}
	// the control: no tag, nothing changes
	for _, in := range []string{"plain", "<b>bold</b>", "<brx>", "<br/ >", "br", "a < br > b", ""} {
		got, ok := breakTags(in)
		assert.False(t, ok, in)
		assert.Equal(t, in, got)
		got, ok = spaceTags(in)
		assert.False(t, ok, in)
		assert.Equal(t, in, got)
	}
}

// The tags are rewritten after a label is unquoted, so a quoted node
// label, an "|edge text|", a quoted one, and text inside a link, quoted
// or not, dotted, thick or long, all break.
func TestBreakTags_QuotedAndPiped(t *testing.T) {
	spec, reports := parseFlow(t, "graph TD\n"+
		"  a[\"one<br>two\"] -->|go<br/>now| b(\"x<BR />y\")\n"+
		"  b -->|\"p<br>q\"| c\n"+
		"  c -- r<br>s --> d\n"+
		"  d -. \"t<br>u\" .-> e\n"+
		"  e == v<br/>w ==> f\n"+
		"  f -. g<br>h .-> g\n"+
		"  g -- i <br> j ----> h\n")
	assert.Equal(t, []schema.NodeSpec{
		node("a", "one\ntwo", ""), node("b", "x\ny", "rounded"),
		node("c", "c", ""), node("d", "d", ""), node("e", "e", ""), node("f", "f", ""),
		node("g", "g", ""), node("h", "h", ""),
	}, spec.Nodes)
	assert.Equal(t, []schema.EdgeSpec{
		{From: "a", To: "b", Label: "go\nnow"},
		{From: "b", To: "c", Label: "p\nq"},
		{From: "c", To: "d", Label: "r\ns"},
		{From: "d", To: "e", Label: "t\nu", Style: "dotted"},
		{From: "e", To: "f", Label: "v\nw", Style: "thick"},
		{From: "f", To: "g", Label: "g\nh", Style: "dotted"},
		{From: "g", To: "h", Label: "i\nj"},
	}, spec.Edges)
	assert.Equal(t, append(reportsOn("<br> tags drawn as line breaks", 2, 3, 4, 5, 6, 7, 8),
		Report{8, "link length not kept"}), reports)
}
