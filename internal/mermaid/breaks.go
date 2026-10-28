package mermaid

import (
	"fmt"
	"regexp"
	"slices"
)

var (
	// breakTagRE is an HTML line break as Mermaid labels write one: <br>,
	// <br/> or <br />, in any case, with the spaces and tabs beside it,
	// which Mermaid's HTML labels collapse.
	breakTagRE = regexp.MustCompile(`(?i)[ \t]*<br\s*/?>[ \t]*`)
	// breakTagRunRE is a run of breakTagRE's tags, the spaces between them
	// included.
	breakTagRunRE = regexp.MustCompile(`(?i)[ \t]*(?:<br\s*/?>[ \t]*)+`)
)

// breakTags rewrites every <br> tag of s as "\n", where diago breaks a
// text into lines, and reports whether s had one.
func breakTags(s string) (string, bool) { return replaceTags(breakTagRE, s, "\n") }

// spaceTags rewrites every run of <br> tags of s as one space, for a text
// diago keeps on one line, and reports whether s had one.
func spaceTags(s string) (string, bool) { return replaceTags(breakTagRunRE, s, " ") }

func replaceTags(re *regexp.Regexp, s, with string) (string, bool) {
	if !re.MatchString(s) {
		return s, false
	}
	return re.ReplaceAllLiteralString(s, with), true
}

// breakLines is breakTags on a text of line n that diago breaks into
// lines; a rewrite adds the line's report to reports, once per line.
func breakLines(reports *[]Report, n int, s string) string {
	t, ok := breakTags(s)
	if ok {
		addOnce(reports, Report{Line: n, Message: "<br> tags drawn as line breaks"})
	}
	return t
}

// breakSpaces is spaceTags on a class's field of line n, which stays on
// one line: field names it in the report ("type param", "member"), added
// once per line and field.
func breakSpaces(reports *[]Report, n int, field, s string) string {
	t, ok := spaceTags(s)
	if ok {
		addOnce(reports, Report{Line: n, Message: fmt.Sprintf("<br> in a class %s drawn as a space", field)})
	}
	return t
}

// addOnce appends r to reports unless they already hold it.
func addOnce(reports *[]Report, r Report) {
	if !slices.Contains(*reports, r) {
		*reports = append(*reports, r)
	}
}
