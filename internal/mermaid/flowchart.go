package mermaid

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/oxforge/diago/internal/schema"
)

func init() { dialects[KindFlowchart] = parseFlowchart }

// flowID is a node or subgraph id: Unicode letters, digits and marks, "_"
// and ".", with a "-" continuing it only before a letter, a digit or "_".
// That is Mermaid's rule (a "-" before ">", "-" or "." starts a link), so
// "a-->b" and "A-.->B" split as id, link, id, and "a-b" and "a.-b" stay
// whole.
const flowID = `[` + idChar + `.]+(?:-[\p{L}\p{N}_][` + idChar + `.]*)*`

const quotedLabel = `"[^"]*"`

// slantedText is an unquoted slanted bracket's text: no "/", "\" or "]",
// which end it, but a <br/> tag's "/" is text.
const slantedText = `(?:(?i:<br\s*/>)|[^/\\\]])*`

var (
	flowHeaderRE = regexp.MustCompile(`^(graph|flowchart)\s+(\S+)\s*$`)
	// A keyword ends where an id character cannot continue it, so the id
	// "classé" is a node.
	flowUnsupportedRE    = regexp.MustCompile(`^(classDef|class|style|linkStyle|click|accTitle|accDescr|direction)(?:[^` + idChar + `]|$)`)
	flowSubgraphRE       = regexp.MustCompile(`^subgraph\s+(` + flowID + `)\s*(?:\[(.*?)\])?\s*$`)
	flowQuotedSubgraphRE = regexp.MustCompile(`^subgraph\s+"([^"]*)"\s*$`)
	// flowWordsSubgraphRE is an unquoted title of several words, which
	// Mermaid reads as a title with no id: words of characters that make no
	// quote, bracket, tag or link end, apart by spaces or tabs.
	flowWordsSubgraphRE = regexp.MustCompile(`^subgraph\s+([^\s"\[\](){}<>|]+(?:[ \t]+[^\s"\[\](){}<>|]+)+)\s*$`)
	// flowLinkRE is a link the importer translates, at its normal length
	// or longer: solid, thick or dotted, headless or headed, the dotted
	// one opening on its dash or its dot ("-.->", ".->"), and the solid
	// "<-->"; then an optional "|text|". Submatch 1 is the link, 2 the text.
	flowLinkRE = regexp.MustCompile(`^(<-{2,}>|-{2,}>|-{3,}|={2,}>|={3,}|-?\.+->|-?\.+-)\s*(?:\|([^|]*)\|\s*)?`)
	// flowTextLinkREs hold text inside a link, "-- t -->", "== t ===",
	// "-. t .->": the text ends at the first link of its line style, at any
	// length and with any end Mermaid's lexer closes it on, a cross or
	// circle end included ("-- t --x"); a quoted text holds a closing link
	// as text. Submatch 1 is the text, 2 the closing link.
	flowTextLinkREs = []*regexp.Regexp{
		regexp.MustCompile(`^--\s*(` + quotedLabel + `|.+?)\s*(-{2,}[-xo>])\s*`),
		regexp.MustCompile(`^==\s*(` + quotedLabel + `|.+?)\s*(={2,}[=xo>])\s*`),
		regexp.MustCompile(`^-\.\s*(` + quotedLabel + `|.+?)\s*(-?\.+-[xo>]?)\s*`),
	}
	// flowOtherLinkRE is a link Mermaid reads where flowLinkRE matches
	// nothing, before it tries text inside a link: "~~~", a cross or
	// circle end ("--x", "o--o"), "<" with no head or on a thick or dotted
	// line. diago has no form for any.
	flowOtherLinkRE = regexp.MustCompile(`^(?:~{3,}|[xo<]?-{2,}[-xo>]|[xo<]?={2,}[=xo>]|[xo<]?-?\.+-[xo>]?)`)
	// flowOtherTextLinkRE is text inside a link that opens on a link diago
	// has no form for or closes in another style ("<-- t -->", "-- t ==>"),
	// spaced as Mermaid writes it, so an id split before "-." ("p-.q") is
	// not read as one.
	flowOtherTextLinkRE = regexp.MustCompile(`^[xo<]?(?:--|==|-\.)\s+.+?\s+[xo<]?[-=.~]{2,}[xo>]?`)
	// flowLinkCharsRE is any other run of link characters ("=>", "->").
	flowLinkCharsRE = regexp.MustCompile(`^[xo<]?[-=.~]+[xo>]?`)
	flowPipeTextRE  = regexp.MustCompile(`^\|[^|]*\|\s*`)
	// An edge id, Mermaid 11's "e1@" before an arrow: shaped like a node id,
	// so an "@" inside a label never starts one.
	flowEdgeIDRE = regexp.MustCompile(`^(` + flowID + `)@`)
	// An edge's properties, "e1@{ animate: true }", set after the edge.
	flowEdgePropsRE = regexp.MustCompile(`^([^\s"@|]+)@\{.*\}$`)
	// One node reference: id, optional shape bracket (submatch 2 to 14, in
	// the order of flowShapes), trailing whitespace.
	flowNodeRefRE = regexp.MustCompile(`^(` + flowID + `)\s*(?:` +
		`\(\(\((` + quotedLabel + `|[^)]*)\)\)\)|` + // 2 doublecircle
		`\[\[(` + quotedLabel + `|[^\]]*)\]\]|` + // 3 subroutine
		`\[\((` + quotedLabel + `|[^)]*)\)\]|` + // 4 cylinder
		`\(\[(` + quotedLabel + `|[^\]]*)\]\)|` + // 5 stadium
		`\(\((` + quotedLabel + `|[^)]*)\)\)|` + // 6 circle
		`\{\{(` + quotedLabel + `|[^}]*)\}\}|` + // 7 hexagon
		`\[/(` + quotedLabel + `|` + slantedText + `)/\]|` + // 8 parallelogram
		`\[/(` + quotedLabel + `|` + slantedText + `)\\\]|` + // 9 trapezoid
		`\[\\(` + quotedLabel + `|` + slantedText + `)/\]|` + // 10 inverted trapezoid
		`\[\\(` + quotedLabel + `|` + slantedText + `)\\\]|` + // 11 left-leaning parallelogram
		`\[(` + quotedLabel + `|[^\]]*)\]|` + // 12 rect
		`\((` + quotedLabel + `|[^)]*)\)|` + // 13 rounded
		`\{(` + quotedLabel + `|[^}]*)\}` + // 14 diamond
		`)?\s*`)
	// flowNonIDRunRE is a run of characters a flowchart id cannot hold.
	flowNonIDRunRE = regexp.MustCompile(`[^` + idChar + `.]+`)
)

// flowShapeGroups is the last flowNodeRefRE submatch that is a shape
// bracket's label.
const flowShapeGroups = 14

// flowShapes maps a flowNodeRefRE submatch index to the diago shape and,
// for a lossy bracket, its Mermaid name.
var flowShapes = map[int]struct{ shape, mermaid string }{
	2: {"circle", "doublecircle"}, 3: {"rect", "subroutine"}, 4: {"cylinder", ""},
	5: {"rounded", "stadium"}, 6: {"circle", ""}, 7: {"hexagon", ""}, 8: {"parallelogram", ""},
	9: {"parallelogram", "trapezoid"}, 10: {"parallelogram", "inverted trapezoid"},
	11: {"parallelogram", "left-leaning parallelogram"}, 12: {"rect", ""}, 13: {"rounded", ""}, 14: {"diamond", ""},
}

var flowDirections = map[string]string{"TD": "DOWN", "TB": "DOWN", "LR": "RIGHT", "BT": "UP", "RL": "LEFT"}

// flowLink is one link read from a statement: the edge style and
// direction it emits ("" is the default in both cases), its label, and
// whether it is longer than its normal form.
type flowLink struct {
	label, style, dir string
	long              bool
}

// readLink classifies a link token flowLinkRE or a flowTextLinkREs
// closing link matched. Its line style is dotted for a ".", thick for a
// "=", else solid; it is headed when it ends in ">", both-headed when it
// also starts with "<". Mermaid's length is a dotted link's dots and any
// other's dashes or equals beyond the normal "-->", "---", "==>", "===".
func readLink(tok, label string) flowLink {
	l := flowLink{label: label}
	head := strings.HasSuffix(tok, ">")
	body := strings.Trim(tok, "<>")
	normal := 3
	if head {
		normal = 2
	}
	switch {
	case strings.Contains(body, "."):
		l.style, l.long = "dotted", strings.Count(body, ".") > 1
	case strings.Contains(body, "="):
		l.style, l.long = "thick", len(body) > normal
	default:
		l.long = len(body) > normal
	}
	switch {
	case !head:
		l.dir = "none"
	case strings.HasPrefix(tok, "<"):
		l.dir = "both"
	}
	return l
}

// link reads the link at the head of s, returning it and the text after
// it: a plain link with an optional "|text|", or text inside a link,
// unquoted. A headless link with an x or o written against it fails
// naming the two together, the cross or circle end Mermaid's lexer reads
// there ("A---oB"); any other link it has no translation for that sits
// between two node references fails naming it; anything else fails with
// the generic message near stmt, the rest of the statement.
func link(s, stmt string, n int) (flowLink, string, error) {
	if m := flowLinkRE.FindStringSubmatch(s); m != nil {
		if end := s[len(m[1]):]; !strings.HasSuffix(m[1], ">") && end != "" && strings.ContainsAny(end[:1], "xo") {
			return flowLink{}, "", perr(n, "unsupported link %q", m[1]+end[:1])
		}
		return readLink(m[1], unquote(m[2])), s[len(m[0]):], nil
	}
	// Mermaid reads a link before text inside one: "--x b" is the link
	// "--x", never text opening on "--".
	unknown := []string{flowOtherLinkRE.FindString(s)}
	if unknown[0] == "" {
		for _, re := range flowTextLinkREs {
			m := re.FindStringSubmatchIndex(s)
			if m == nil {
				continue
			}
			closer := s[m[4]:m[5]]
			if !strings.ContainsAny(closer[len(closer)-1:], "xo") {
				return readLink(closer, unquote(s[m[2]:m[3]])), s[m[1]:], nil
			}
			// a cross or circle end: Mermaid closed the text there
			unknown = []string{s[:m[5]]}
			break
		}
		if unknown[0] == "" {
			unknown = []string{flowOtherTextLinkRE.FindString(s), flowLinkCharsRE.FindString(s)}
		}
	}
	for _, tok := range unknown {
		if tok != "" && betweenNodes(s[len(tok):]) {
			return flowLink{}, "", perr(n, "unsupported link %q", tok)
		}
	}
	return flowLink{}, "", perr(n, "expected an arrow near %q", strings.TrimSpace(stmt))
}

// betweenNodes reports whether s, the text after a link, is an optional
// "|text|" and a node reference that ends the statement or leads to "&",
// another link or an edge id: then what came before s was a link.
func betweenNodes(s string) bool {
	s = strings.TrimLeft(s, " \t")
	s = s[len(flowPipeTextRE.FindString(s)):]
	loc := flowNodeRefRE.FindStringIndex(s)
	if loc == nil {
		return false
	}
	s = s[loc[1]:]
	return s == "" || strings.ContainsAny(s[:1], "&-=.~<") || flowEdgeIDRE.MatchString(s)
}

type flowNode struct {
	id, label, shape, parent string
	order                    int // first-mention order, shared with groups
}

// flowGroup is a subgraph. A group declared by its title alone, quoted
// or written as words, is titled: it is keyed in flowParser.groups by a
// placeholder no id can equal, and takes its id in assemble, once every id
// the source names is known. Its label is kept as written, with the line
// that gave it, until assemble breaks it into lines: a later declaration
// of the same id gives another.
type flowGroup struct {
	id, label, parent string
	line, order       int
	titled            bool
}

type flowEdge struct {
	id, from, to, label, style, dir string
	line                            int
}

type flowParser struct {
	nodes   map[string]*flowNode
	groups  map[string]*flowGroup
	order   int
	stack   []string // open subgraph ids; a flattened subgraph pushes its ancestor again
	edges   []flowEdge
	edgeIDs map[string]int // edge id → the line that gave it
	reports []Report
}

func (p *flowParser) top() string {
	if len(p.stack) == 0 {
		return ""
	}
	return p.stack[len(p.stack)-1]
}

// name is how a message names the group keyed by key: by its title when
// it is titled, else by its id.
func (p *flowParser) name(key string) string {
	if g, ok := p.groups[key]; ok && g.titled {
		return g.label
	}
	return key
}

func parseFlowchart(title string, body []line) (any, []Report, error) {
	p := &flowParser{nodes: map[string]*flowNode{}, groups: map[string]*flowGroup{}, edgeIDs: map[string]int{}}
	direction := ""
	lastLine := 1
	for _, ln := range body {
		lastLine = ln.n
		if ln.text == "" {
			continue
		}
		// A trailing ";" is Mermaid's optional statement terminator and
		// carries no meaning; drop one before matching anything.
		text := strings.TrimSpace(strings.TrimSuffix(ln.text, ";"))
		if m := flowHeaderRE.FindStringSubmatch(text); m != nil {
			if direction != "" {
				return nil, nil, perr(ln.n, "duplicate graph header")
			}
			d, ok := flowDirections[m[2]]
			if !ok {
				return nil, nil, perr(ln.n, "direction %q is not supported (supported: TD, TB, LR, BT, RL)", m[2])
			}
			direction = d
			continue
		}
		if direction == "" {
			return nil, nil, perr(ln.n, `expected a "graph <dir>" or "flowchart <dir>" header`)
		}
		if m := flowUnsupportedRE.FindStringSubmatch(text); m != nil {
			return nil, nil, perr(ln.n, "%q is not supported by diago's flowchart subset", m[1])
		}
		if m := flowSubgraphRE.FindStringSubmatch(text); m != nil {
			label := m[1]
			if t := unquote(m[2]); t != "" {
				label = t
			}
			if err := p.openSubgraph(m[1], label, false, ln.n); err != nil {
				return nil, nil, err
			}
			continue
		}
		m := flowQuotedSubgraphRE.FindStringSubmatch(text)
		if m == nil {
			m = flowWordsSubgraphRE.FindStringSubmatch(text)
		}
		if m != nil {
			if err := p.openSubgraph(fmt.Sprintf("\x00%d", ln.n), m[1], true, ln.n); err != nil {
				return nil, nil, err
			}
			continue
		}
		if text == "end" {
			if len(p.stack) == 0 {
				return nil, nil, perr(ln.n, `"end" without a matching "subgraph"`)
			}
			p.stack = p.stack[:len(p.stack)-1]
			continue
		}
		if err := p.statement(line{n: ln.n, text: text}); err != nil {
			return nil, nil, err
		}
	}
	if direction == "" {
		return nil, nil, perr(1, `empty source: expected a "graph <dir>" header`)
	}
	if len(p.stack) > 0 {
		return nil, nil, perr(lastLine, "unclosed subgraph %q", p.name(p.top()))
	}
	return p.assemble(title, direction)
}

// openSubgraph declares a group keyed key under the current one or, past
// schema.MaxGroupDepth, flattens it into its ancestor at that depth with a
// report. A group may not reuse the id of a group that encloses it. A
// titled group's key is a placeholder (see flowGroup).
func (p *flowParser) openSubgraph(key, label string, titled bool, n int) error {
	parent := p.top()
	if len(p.stack) >= schema.MaxGroupDepth {
		name := key
		if titled {
			name = label
		}
		p.reports = append(p.reports, Report{Line: n, Message: fmt.Sprintf("subgraph %q flattened into %q, depth limit %d", name, p.name(parent), schema.MaxGroupDepth)})
		p.stack = append(p.stack, parent)
		return nil
	}
	if slices.Contains(p.stack, key) {
		return perr(n, "subgraph %q reuses the id of an enclosing subgraph", key)
	}
	p.order++
	p.groups[key] = &flowGroup{id: key, label: label, parent: parent, line: n, order: p.order, titled: titled}
	delete(p.nodes, key) // a bare earlier mention becomes the group itself (Mermaid's rule)
	p.stack = append(p.stack, key)
	return nil
}

// ensureNode records a mention. The first bracketed mention sets label and
// shape; a node re-referenced inside a subgraph while ungrouped is adopted
// by it (Mermaid's rule). The label's <br> tags and a lossy bracket are
// reported once, when they take effect.
func (p *flowParser) ensureNode(id, label, shape, lossy string, n int) {
	if _, isGroup := p.groups[id]; isGroup {
		return
	}
	node, ok := p.nodes[id]
	if !ok {
		p.order++
		node = &flowNode{id: id, parent: p.top(), order: p.order}
		p.nodes[id] = node
	} else if node.parent == "" && p.top() != "" {
		node.parent = p.top()
	}
	if label != "" && node.label == "" {
		node.label = breakLines(&p.reports, n, label)
	}
	if shape != "" && node.shape == "" {
		if lossy != "" {
			p.reports = append(p.reports, Report{Line: n, Message: fmt.Sprintf("%s %q rendered as %s", lossy, id, shape)})
		}
		node.shape = shape
	}
}

// endpoint parses one node reference, with "&" fan-out, at the head of
// rest; it returns the ids and the unparsed remainder.
func (p *flowParser) endpoint(rest string, n int) ([]string, string, error) {
	var ids []string
	for {
		loc := flowNodeRefRE.FindStringSubmatchIndex(rest)
		if loc == nil {
			return nil, "", perr(n, "expected a node reference near %q", strings.TrimSpace(rest))
		}
		id := rest[loc[2]:loc[3]]
		label, shape, lossy := "", "", ""
		for g := 2; g <= flowShapeGroups; g++ {
			if loc[2*g] >= 0 {
				label = unquote(rest[loc[2*g]:loc[2*g+1]])
				shape, lossy = flowShapes[g].shape, flowShapes[g].mermaid
				break
			}
		}
		p.ensureNode(id, label, shape, lossy, n)
		ids = append(ids, id)
		rest = rest[loc[1]:]
		if strings.HasPrefix(rest, "&") {
			rest = strings.TrimLeft(rest[1:], " \t")
			continue
		}
		return ids, rest, nil
	}
}

// statement parses "endpoint (arrow endpoint)*", emitting one edge per
// source-target pair and advancing the current set along a chain. An arrow
// may carry an edge id ("e1@-->"); the properties statement of an edge
// that has one ("e1@{ animate: true }") is dropped with a report.
func (p *flowParser) statement(ln line) error {
	if m := flowEdgePropsRE.FindStringSubmatch(ln.text); m != nil {
		if _, ok := p.edgeIDs[m[1]]; ok {
			p.reports = append(p.reports, Report{Line: ln.n, Message: fmt.Sprintf("properties of edge %q ignored, diago draws no edge animation or curve", m[1])})
			return nil
		}
	}
	current, rest, err := p.endpoint(ln.text, ln.n)
	if err != nil {
		return err
	}
	for rest != "" {
		id, arrow := "", rest
		if m := flowEdgeIDRE.FindStringSubmatch(arrow); m != nil {
			id, arrow = m[1], arrow[len(m[0]):]
		}
		l, arrow, err := link(arrow, rest, ln.n)
		if err != nil {
			return err
		}
		l.label = breakLines(&p.reports, ln.n, l.label)
		if l.long {
			p.reports = append(p.reports, Report{Line: ln.n, Message: "link length not kept"})
		}
		targets, remaining, err := p.endpoint(arrow, ln.n)
		if err != nil {
			return err
		}
		rest = remaining
		for _, s := range current {
			for _, t := range targets {
				// Mermaid gives a fan-out's id to the edge from its last
				// source to its first target only.
				e := flowEdge{from: s, to: t, label: l.label, style: l.style, dir: l.dir, line: ln.n}
				if id != "" && s == current[len(current)-1] && t == targets[0] {
					e.id = p.edgeID(id, s, t, ln.n)
				}
				p.edges = append(p.edges, e)
			}
		}
		current = targets
	}
	return nil
}

// edgeID claims id for the edge from s to t, or reports it and returns ""
// when an earlier edge has it: Mermaid keeps an id with its first edge.
func (p *flowParser) edgeID(id, s, t string, n int) string {
	if first, taken := p.edgeIDs[id]; taken {
		p.reports = append(p.reports, Report{Line: n, Message: fmt.Sprintf("edge id %q already used on line %d, %s->%s imported without one", id, first, s, t)})
		return ""
	}
	p.edgeIDs[id] = n
	return id
}

// assemble emits the spec: nodes in first-mention order, edges in source
// order, groups in declaration order with members in first-mention order,
// each group's label broken into lines, so a <br> is reported only in the
// title a group keeps.
func (p *flowParser) assemble(title, direction string) (any, []Report, error) {
	nodes := make([]*flowNode, 0, len(p.nodes))
	for _, n := range p.nodes {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].order < nodes[j].order })
	groups := make([]*flowGroup, 0, len(p.groups))
	for _, g := range p.groups {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].order < groups[j].order })
	for _, g := range groups {
		g.label = breakLines(&p.reports, g.line, g.label)
	}
	ids := p.groupIDs(groups)

	spec := schema.FlowSpec{Type: "flow", Title: title, Direction: direction, Nodes: []schema.NodeSpec{}, Edges: []schema.EdgeSpec{}}
	for _, n := range nodes {
		label, shape := n.label, n.shape
		if label == "" {
			label = n.id
		}
		if shape == "rect" {
			shape = "" // rect is the default: the spec leaves it out
		}
		spec.Nodes = append(spec.Nodes, schema.NodeSpec{ID: n.id, Label: label, Shape: shape})
	}
	for _, e := range p.edges {
		for _, end := range []string{e.from, e.to} {
			if _, isGroup := p.groups[end]; isGroup {
				return nil, nil, perr(e.line, "edges to a subgraph are not supported (%q)", end)
			}
		}
		es := schema.EdgeSpec{From: e.from, To: e.to, Label: e.label, Style: e.style, Direction: e.dir}
		if e.id != "" {
			es.ID = &e.id
		}
		spec.Edges = append(spec.Edges, es)
	}
	type member struct {
		id    string
		order int
	}
	members := map[string][]member{}
	for _, n := range nodes {
		if n.parent != "" {
			members[n.parent] = append(members[n.parent], member{n.id, n.order})
		}
	}
	for _, g := range groups {
		if g.parent != "" {
			members[g.parent] = append(members[g.parent], member{ids[g.id], g.order})
		}
	}
	for _, g := range groups {
		ms := members[g.id]
		sort.Slice(ms, func(i, j int) bool { return ms[i].order < ms[j].order })
		contains := make([]string, 0, len(ms))
		for _, m := range ms {
			contains = append(contains, m.id)
		}
		label := g.label
		if label == "" {
			label = ids[g.id] // an empty title
		}
		spec.Groups = append(spec.Groups, schema.GroupSpec{ID: ids[g.id], Label: label, Contains: contains})
	}
	return spec, p.reports, nil
}

// groupIDs maps each group's key to its id: an ordinary subgraph's key is
// its id; a titled group, in declaration order, takes the id titleID
// derives, made unique against every node and group id with "-2", "-3"….
func (p *flowParser) groupIDs(groups []*flowGroup) map[string]string {
	taken := map[string]bool{}
	for id := range p.nodes {
		taken[id] = true
	}
	for _, g := range groups {
		if !g.titled {
			taken[g.id] = true
		}
	}
	ids := make(map[string]string, len(groups))
	for _, g := range groups {
		if !g.titled {
			ids[g.id] = g.id
			continue
		}
		base := titleID(g.label)
		id := base
		for i := 2; taken[id]; i++ {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		taken[id] = true
		ids[g.id] = id
	}
	return ids
}

// titleID derives a group id from a subgraph's title: lowercased,
// each run of characters a flowchart id cannot hold one "-", none at
// either end, and "group" when nothing is left.
func titleID(title string) string {
	id := strings.Trim(flowNonIDRunRE.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if id == "" {
		return "group"
	}
	return id
}
