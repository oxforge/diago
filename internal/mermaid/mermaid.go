// Package mermaid translates a Mermaid flowchart, sequenceDiagram or
// classDiagram source into a diago JSON spec. It is a migration door for
// the CLI only: every construct with a nearest diago form is translated
// and reported, every statement with no meaning in diago is a
// line-numbered ParseError. The package depends on schema only; it emits
// schema.FlowSpec, SequenceSpec and ClassSpec, so the CLI validates the
// translation like any JSON. An unclosed block reports the line after the
// last statement in the flowchart and class dialects and the block's
// opening line in the sequence dialect.
package mermaid

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Kind is a Mermaid dialect.
type Kind string

const (
	KindFlowchart Kind = "flowchart"
	KindSequence  Kind = "sequence"
	KindClass     Kind = "class"
)

// Report is one lossy translation, tied to its source line.
type Report struct {
	Line    int
	Message string
}

// ParseError is a rejected source line.
type ParseError struct {
	Line    int
	Message string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Message) }

// perr builds a ParseError for line n.
func perr(n int, format string, args ...any) *ParseError {
	return &ParseError{Line: n, Message: fmt.Sprintf(format, args...)}
}

// Result is a translated source.
type Result struct {
	Kind    Kind
	JSON    []byte   // the diago spec, indented with two spaces, newline-terminated
	Reports []Report // in source-line order
}

// idChar is the body of the character class every dialect's id pattern
// is built from: Unicode letters, digits and marks and "_", as diago ids
// allow them. The marks are the vowel signs and viramas of Indic and Thai
// words and the accents of decomposed Latin, without which such a word
// would be cut. A dialect adds its own extras inside the brackets, "."
// for a flowchart id: `[` + idChar + `.]`.
const idChar = `\p{L}\p{M}\p{N}_`

// line is one source line, 1-based, with its %% comment and surrounding
// whitespace removed. Blank lines are kept so numbering stays exact.
type line struct {
	n    int
	text string
}

// dialectParser translates the body lines (frontmatter removed) of one
// dialect into a spec struct. Each dialect file registers its parser in
// init(), so the core is testable on its own.
type dialectParser func(title string, body []line) (spec any, reports []Report, err error)

var dialects = map[Kind]dialectParser{}

// stripComment cuts r at its first %% outside a double-quoted run: a %%
// inside a quoted label is text.
func stripComment(r string) string {
	quoted := false
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '"':
			quoted = !quoted
		case !quoted && strings.HasPrefix(r[i:], "%%"):
			return r[:i]
		}
	}
	return r
}

// rawLines strips a leading UTF-8 BOM and splits src on "\n"; a line
// keeps its "\r", comment and whitespace.
func rawLines(src []byte) []string {
	return strings.Split(strings.TrimPrefix(string(src), "\ufeff"), "\n")
}

// splitLines splits src with rawLines, trims a trailing "\r", strips
// comments and trims whitespace. A directive written over several lines
// is blanked whole, as stripComment blanks a one-line one.
func splitLines(src []byte) []line {
	raw := rawLines(src)
	out := make([]line, len(raw))
	for i, r := range raw {
		r = strings.TrimSuffix(r, "\r")
		out[i] = line{n: i + 1, text: strings.TrimSpace(stripComment(r))}
	}
	for _, d := range findDirectives(raw) {
		for i := d.first; i <= d.last; i++ {
			out[i].text = ""
		}
	}
	return out
}

// directive is a %%{ … }%% directive of a source: the indexes in its
// rawLines of its first line and its last, the first holding "}%%"; last
// is -1 when no line closes it.
type directive struct{ first, last int }

// findDirectives returns the directives of raw, a source's lines: a line
// opening "%%{" after whitespace starts one, which ends on the first line
// holding "}%%", its own included. Text after "}%%" is dropped with it, as
// stripComment drops it on one line. A directive never closed is the last.
func findDirectives(raw []string) []directive {
	var out []directive
	for i := 0; i < len(raw); i++ {
		if !strings.HasPrefix(strings.TrimSpace(raw[i]), "%%{") {
			continue
		}
		d := directive{first: i, last: -1}
		for j := i; j < len(raw); j++ {
			if strings.Contains(raw[j], "}%%") {
				d.last = j
				break
			}
		}
		out = append(out, d)
		if d.last < 0 {
			break
		}
		i = d.last
	}
	return out
}

// unquote strips one pair of surrounding double quotes from a label or a
// title, after trimming whitespace.
func unquote(s string) string {
	t := strings.TrimSpace(s)
	if len(t) >= 2 && strings.HasPrefix(t, `"`) && strings.HasSuffix(t, `"`) {
		return t[1 : len(t)-1]
	}
	return t
}

var frontmatterTitleRE = regexp.MustCompile(`^title:\s*(.*)$`)

// initDirectiveRE is a line holding Mermaid's %%{init: …}%% (or
// %%{initialize: …}%%) directive, in any case.
var initDirectiveRE = regexp.MustCompile(`(?i)^%%\{\s*init(?:ialize)?\s*:`)

// directiveReports reports every %%{init}%% directive of src on its first
// line, on one line or several, and fails on the first line of a
// directive never closed. The directive configures Mermaid itself
// (theme, fonts, layout), which has no diago meaning; splitLines drops
// it as the comment it starts with.
func directiveReports(src []byte) ([]Report, error) {
	raw := rawLines(src)
	var out []Report
	for _, d := range findDirectives(raw) {
		if d.last < 0 {
			return nil, perr(d.first+1, "unclosed %q directive (missing closing %q)", "%%{", "}%%")
		}
		if initDirectiveRE.MatchString(strings.TrimSpace(strings.Join(raw[d.first:d.last+1], "\n"))) {
			out = append(out, Report{Line: d.first + 1, Message: "init directive ignored"})
		}
	}
	return out, nil
}

// headerOnly returns the header's line when no statement follows it in
// body, whose first non-blank line is the header Sniff found.
func headerOnly(body []line) (int, bool) {
	header := 0
	for _, l := range body {
		switch {
		case l.text == "":
		case header == 0:
			header = l.n
		default:
			return 0, false
		}
	}
	return header, true
}

// parseFrontmatter recognizes a block only when the first line is exactly
// "---". It supports a single "title:" key; any other key is a ParseError
// on its line and an unclosed block is a ParseError on line 1. It returns
// the title, unquoted, with its line, and the remaining lines with their
// original numbers.
func parseFrontmatter(lines []line) (title line, body []line, err error) {
	if len(lines) == 0 || lines[0].text != "---" {
		return line{}, lines, nil
	}
	closeAt := -1
	for i := 1; i < len(lines); i++ {
		if lines[i].text == "---" {
			closeAt = i
			break
		}
	}
	if closeAt == -1 {
		return line{}, nil, perr(1, `unclosed frontmatter block (missing closing "---")`)
	}
	for _, l := range lines[1:closeAt] {
		if l.text == "" {
			continue
		}
		m := frontmatterTitleRE.FindStringSubmatch(l.text)
		if m == nil {
			return line{}, nil, perr(l.n, `frontmatter supports only "title:", got %q`, l.text)
		}
		title = line{n: l.n, text: unquote(m[1])}
	}
	return title, lines[closeAt+1:], nil
}

var (
	sequenceHeaderRE  = regexp.MustCompile(`^sequenceDiagram\s*$`)
	classHeaderLineRE = regexp.MustCompile(`^classDiagram\s*$`)
	flowchartHeaderRE = regexp.MustCompile(`^(graph|flowchart)\s`)
)

// sniffLines returns the dialect named by the first non-blank line, or "".
func sniffLines(body []line) Kind {
	for _, l := range body {
		if l.text == "" {
			continue
		}
		switch {
		case sequenceHeaderRE.MatchString(l.text):
			return KindSequence
		case classHeaderLineRE.MatchString(l.text):
			return KindClass
		case flowchartHeaderRE.MatchString(l.text):
			return KindFlowchart
		}
		return ""
	}
	return ""
}

// Sniff reports the dialect of the first meaningful line after an optional
// frontmatter block and any %% comments, or "" when src is not Mermaid. An
// unclosed frontmatter block is not Mermaid either.
func Sniff(src []byte) Kind {
	_, body, err := parseFrontmatter(splitLines(src))
	if err != nil {
		return ""
	}
	return sniffLines(body)
}

// Parse translates src. err is nil or a *ParseError; a source Sniff does
// not recognize is a ParseError on line 1, one with a directive never
// closed a ParseError on the directive's first line, and one with nothing
// after its header a ParseError on the header's line. A dialect's own error comes
// first, so a header it rejects is named as such. A <br> tag in the title
// becomes a line break, as in every text a dialect breaks into lines.
func Parse(src []byte) (*Result, error) {
	title, body, err := parseFrontmatter(splitLines(src))
	if err != nil {
		return nil, err
	}
	reports, err := directiveReports(src)
	if err != nil {
		return nil, err
	}
	kind := sniffLines(body)
	if kind == "" {
		return nil, perr(1, "not a Mermaid source")
	}
	parse, ok := dialects[kind]
	if !ok {
		return nil, perr(1, "the %s dialect is not supported", kind)
	}
	spec, dialectReports, err := parse(breakLines(&reports, title.n, title.text), body)
	if err != nil {
		return nil, err
	}
	if n, ok := headerOnly(body); ok {
		return nil, perr(n, "no statements after the header")
	}
	reports = append(reports, dialectReports...)
	sort.SliceStable(reports, func(i, j int) bool { return reports[i].Line < reports[j].Line })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(spec); err != nil {
		return nil, fmt.Errorf("mermaid: encode spec: %w", err)
	}
	return &Result{Kind: kind, JSON: buf.Bytes(), Reports: reports}, nil
}
