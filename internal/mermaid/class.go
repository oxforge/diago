package mermaid

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/oxforge/diago/internal/schema"
)

func init() { dialects[KindClass] = parseClass }

// classID is a class name: Unicode letters, digits and marks and "_".
// classDeclRE also keeps a declared name from starting with a digit or a
// mark.
const classID = `[` + idChar + `]+`

var (
	classDeclRE        = regexp.MustCompile(`^class\s+([\p{L}_][` + idChar + `]*)(?:~([^~]+)~)?\s*(\{)?$`)
	classDirectionRE   = regexp.MustCompile(`^direction\s+(TB|LR|BT|RL)$`)
	classStereoLineRE  = regexp.MustCompile(`^<<(\w+)>>$`)
	classStereoAloneRE = regexp.MustCompile(`^<<(\w+)>>\s+(` + classID + `)$`)
	classInlineRE      = regexp.MustCompile(`^(` + classID + `)\s*:\s*(.+)$`)
	classMemberRE      = regexp.MustCompile(`^([+\-#~])?\s*(.+?)\s*([*$])?$`)
	// classRelationRE tries the plain lines "--" and ".." last, after the
	// operators that start with them, so "A --oB" keeps its "--o" and
	// "A ..oB" is the dashed aggregation "..o", which classOps lacks.
	classRelationRE    = regexp.MustCompile(`^(` + classID + `)\s*(?:"([^"]*)"\s*)?(<\|--|<\|\.\.|--\|>|\.\.\|>|\*--|--\*|o--|--o|-->|<--|\.\.>|<\.\.|--|\.\.o|\.\.\*|o\.\.|\*\.\.|\.\.)\s*(?:"([^"]*)"\s*)?(` + classID + `)\s*(?::\s*(.+))?$`)
	classUnsupportedRE = regexp.MustCompile(`^(note|namespace|cssClass|click)\b`)
	classKeywordRE     = regexp.MustCompile(`^class\s`)
)

var classDirections = map[string]string{"TB": "DOWN", "LR": "RIGHT", "BT": "UP", "RL": "LEFT"}

// classOp maps an operator to its kind, whether the written operands swap
// to reach the JSON's canonical orientation (from: subtype, implementer,
// owner or dependent), and the directed value it writes, nil for the
// kind's default: true for a headed association, false for the dashed
// link "..", a dependency with no head.
type classOp struct {
	kind     string
	swap     bool
	directed *bool
}

// boolp returns a pointer to b.
func boolp(b bool) *bool { return &b }

var classOps = map[string]classOp{
	"<|--": {"inheritance", true, nil}, "--|>": {"inheritance", false, nil},
	"<|..": {"realization", true, nil}, "..|>": {"realization", false, nil},
	"*--": {"composition", false, nil}, "--*": {"composition", true, nil},
	"o--": {"aggregation", false, nil}, "--o": {"aggregation", true, nil},
	"-->": {"association", false, boolp(true)}, "<--": {"association", true, boolp(true)},
	"..>": {"dependency", false, nil}, "<..": {"dependency", true, nil},
	"--": {"association", false, nil},
	"..": {"dependency", false, boolp(false)},
}

// classDashedAdorned names the operators classRelationRE reads that
// classOps lacks: an aggregation or a composition on a dashed line, which
// diago draws solid only.
var classDashedAdorned = map[string]string{"..o": "aggregation", "o..": "aggregation", "..*": "composition", "*..": "composition"}

type classParser struct {
	classes map[string]*schema.ClassNodeSpec
	order   []string
	rels    []schema.RelationSpec
	reports []Report
}

func (p *classParser) ensure(id string) *schema.ClassNodeSpec {
	c, ok := p.classes[id]
	if !ok {
		c = &schema.ClassNodeSpec{ID: id}
		p.classes[id] = c
		p.order = append(p.order, id)
	}
	return c
}

// addMember parses "[+-#~] text [*|$]"; a "(" in the text makes it a
// method; "~T~" inside the text becomes "<T>", nested generics included. A
// member stays on one line: its <br> tags, read before its generics so
// "~br~" stays one, are spaces.
func (p *classParser) addMember(c *schema.ClassNodeSpec, text string, line int) {
	m := classMemberRE.FindStringSubmatch(breakSpaces(&p.reports, line, "member", text))
	member := schema.MemberSpec{Visibility: m[1], Text: m[2]}
	if s, ok := genericsToAngle(m[2]); ok {
		member.Text = s
	} else {
		p.reports = append(p.reports, Report{Line: line, Message: fmt.Sprintf("unbalanced \"~\" generic in %q left as written", m[2])})
	}
	switch m[3] {
	case "*":
		member.Abstract = true
	case "$":
		member.Static = true
	}
	if strings.Contains(member.Text, "(") {
		c.Methods = append(c.Methods, member)
	} else {
		c.Attributes = append(c.Attributes, member)
	}
}

func parseClass(title string, body []line) (any, []Report, error) {
	p := &classParser{classes: map[string]*schema.ClassNodeSpec{}}
	headerSeen := false
	direction := ""
	current := "" // the class whose "{" block is open
	lastLine := 1
	for _, ln := range body {
		lastLine = ln.n
		text := ln.text
		if text == "" {
			continue
		}
		if !headerSeen {
			if !classHeaderLineRE.MatchString(text) {
				return nil, nil, perr(ln.n, `expected a "classDiagram" header`)
			}
			headerSeen = true
			continue
		}
		if current != "" {
			if text == "}" {
				current = ""
				continue
			}
			if m := classStereoLineRE.FindStringSubmatch(text); m != nil {
				p.ensure(current).Stereotype = m[1]
				continue
			}
			if classKeywordRE.MatchString(text) {
				return nil, nil, perr(ln.n, "unclosed class block %q", current)
			}
			p.addMember(p.ensure(current), text, ln.n)
			continue
		}
		if m := classDirectionRE.FindStringSubmatch(text); m != nil {
			direction = classDirections[m[1]]
			continue
		}
		if m := classRelationRE.FindStringSubmatch(text); m != nil {
			op, ok := classOps[m[3]]
			if !ok {
				return nil, nil, perr(ln.n, "dashed %s %q is not supported by diago's class subset", classDashedAdorned[m[3]], m[3])
			}
			// Classes are declared in written order, before the swap, so
			// first-mention order follows the source.
			p.ensure(m[1])
			p.ensure(m[5])
			from, to := m[1], m[5]
			fromCard, toCard := breakLines(&p.reports, ln.n, m[2]), breakLines(&p.reports, ln.n, m[4])
			if op.swap {
				from, to = to, from
				fromCard, toCard = toCard, fromCard
			}
			label := breakLines(&p.reports, ln.n, strings.TrimSpace(m[6]))
			r := schema.RelationSpec{From: from, To: to, Kind: op.kind, FromCard: fromCard, ToCard: toCard, Label: label}
			if op.directed != nil {
				r.Directed = boolp(*op.directed)
			}
			p.rels = append(p.rels, r)
			continue
		}
		if m := classDeclRE.FindStringSubmatch(text); m != nil {
			c := p.ensure(m[1])
			if m[2] != "" {
				for _, tp := range strings.Split(m[2], ",") {
					if tp = strings.TrimSpace(breakSpaces(&p.reports, ln.n, "type param", tp)); tp != "" {
						c.TypeParams = append(c.TypeParams, tp)
					}
				}
			}
			if m[3] == "{" {
				current = m[1]
			}
			continue
		}
		if m := classStereoAloneRE.FindStringSubmatch(text); m != nil {
			p.ensure(m[2]).Stereotype = m[1]
			continue
		}
		if m := classInlineRE.FindStringSubmatch(text); m != nil {
			p.addMember(p.ensure(m[1]), strings.TrimSpace(m[2]), ln.n)
			continue
		}
		if strings.Contains(text, "<-->") {
			return nil, nil, perr(ln.n, `bidirectional arrows ("<-->") are not supported by diago's class subset`)
		}
		if strings.Contains(text, "()--") {
			return nil, nil, perr(ln.n, `lollipop interfaces ("()--") are not supported by diago's class subset`)
		}
		if m := classUnsupportedRE.FindStringSubmatch(text); m != nil {
			return nil, nil, perr(ln.n, "%q is not supported by diago's class subset", m[1])
		}
		return nil, nil, perr(ln.n, "expected a class, relation, or member near %q", text)
	}
	if !headerSeen {
		return nil, nil, perr(lastLine, `expected a "classDiagram" header`)
	}
	if current != "" {
		return nil, nil, perr(lastLine, "unclosed class block %q", current)
	}
	spec := schema.ClassSpec{Type: "class", Title: title, Direction: direction, Classes: make([]schema.ClassNodeSpec, 0, len(p.order))}
	for _, id := range p.order {
		spec.Classes = append(spec.Classes, *p.classes[id])
	}
	spec.Relations = p.rels
	return spec, p.reports, nil
}

// genericsToAngle writes Mermaid's ~T~ generics as <T>, nested ones
// included (List~List~int~~ is List<List<int>>): a ~ after an identifier
// opens one, before any argument (Result~[]User~) outside a generic and
// before an identifier's start inside one; any other ~ closes the
// innermost open one. It reports whether every ~ was paired.
func genericsToAngle(s string) (string, bool) {
	rs := []rune(s)
	var b strings.Builder
	depth := 0
	for i, r := range rs {
		if r != '~' {
			b.WriteRune(r)
			continue
		}
		switch {
		case i > 0 && identRune(rs[i-1]) && i+1 < len(rs) && (depth == 0 || identStart(rs[i+1])):
			b.WriteByte('<')
			depth++
		case depth > 0:
			b.WriteByte('>')
			depth--
		default:
			return s, false
		}
	}
	return b.String(), depth == 0
}

// identRune reports whether r may be part of an identifier: a character
// of idChar, a Unicode letter, digit or mark, or "_".
func identRune(r rune) bool { return identStart(r) || unicode.In(r, unicode.M, unicode.N) }

// identStart reports whether r may start an identifier: a Unicode letter
// or "_".
func identStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
