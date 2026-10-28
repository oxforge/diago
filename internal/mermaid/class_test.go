package mermaid

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/oxforge/diago/internal/pipeline"
	"github.com/oxforge/diago/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const zooSrc = `---
title: Zoo
---
classDiagram
  direction LR
  class Animal~T~ {
    <<abstract>>
    -name: string
    +speak() string*
    +count() int$
  }
  Animal <|-- Dog
  Dog --|> Pet
  Owner "1" *-- "many" Dog : keeps
  Dog o-- Toy
  Dog ..> Food
  Vet -- Clinic
  Dog --> Leash
  Bowl <-- Dog
  Cat <|.. Feline
  Kennel --* Dog
  Pack --o Dog
  Groomer <.. Dog
`

func parseCls(t *testing.T, src string) (schema.ClassSpec, []Report) {
	t.Helper()
	res, err := Parse([]byte(src))
	require.NoError(t, err)
	require.Equal(t, KindClass, res.Kind)
	requireValid(t, res.Kind, res.JSON)
	var spec schema.ClassSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	return spec, res.Reports
}

func rel(from, to, kind string) schema.RelationSpec {
	return schema.RelationSpec{From: from, To: to, Kind: kind}
}

func TestClass_Zoo(t *testing.T) {
	spec, reports := parseCls(t, zooSrc)
	assert.Empty(t, reports)
	// title, direction, class block with members
	assert.Equal(t, "class", spec.Type)
	assert.Equal(t, "Zoo", spec.Title)
	assert.Equal(t, "RIGHT", spec.Direction)
	require.Equal(t, "Animal", spec.Classes[0].ID)
	animal := spec.Classes[0]
	assert.Equal(t, []string{"T"}, animal.TypeParams)
	assert.Equal(t, "abstract", animal.Stereotype)
	assert.Equal(t, "", animal.Label, "label defaults to the id and is not written")
	assert.Equal(t, []schema.MemberSpec{{Visibility: "-", Text: "name: string"}}, animal.Attributes)
	assert.Equal(t, []schema.MemberSpec{
		{Visibility: "+", Text: "speak() string", Abstract: true},
		{Visibility: "+", Text: "count() int", Static: true},
	}, animal.Methods)

	// operators normalize to canonical orientation: from is the subtype,
	// the implementer, the owner or the dependent
	yes := true
	assert.Equal(t, []schema.RelationSpec{
		rel("Dog", "Animal", "inheritance"),
		rel("Dog", "Pet", "inheritance"),
		{From: "Owner", To: "Dog", Kind: "composition", FromCard: "1", ToCard: "many", Label: "keeps"},
		rel("Dog", "Toy", "aggregation"),
		rel("Dog", "Food", "dependency"),
		rel("Vet", "Clinic", "association"),
		{From: "Dog", To: "Leash", Kind: "association", Directed: &yes},
		{From: "Dog", To: "Bowl", Kind: "association", Directed: &yes},
		rel("Feline", "Cat", "realization"),
		rel("Dog", "Kennel", "composition"),
		rel("Dog", "Pack", "aggregation"),
		rel("Dog", "Groomer", "dependency"),
	}, spec.Relations)

	// relation endpoints exist as classes even when undeclared, in first-mention order
	ids := make([]string, 0, len(spec.Classes))
	for _, c := range spec.Classes {
		ids = append(ids, c.ID)
	}
	assert.Equal(t, []string{"Animal", "Dog", "Pet", "Owner", "Toy", "Food", "Vet", "Clinic", "Leash", "Bowl", "Cat", "Feline", "Kennel", "Pack", "Groomer"}, ids)
}

// Mermaid's dashed link ".." is a plain dashed line, with no head: a
// dependency with directed false draws exactly that, so it imports with no
// report, its cardinalities and label kept. The control: the headed "..>"
// and "<.." stay dependencies of the default direction, and "..|>" a
// realization.
func TestClass_DashedLinkIsAnUndirectedDependency(t *testing.T) {
	no := false
	res, err := Parse([]byte(example(t, "dashed-link.mmd")))
	require.NoError(t, err)
	assert.Empty(t, res.Reports)
	assert.Contains(t, string(res.JSON), `"directed": false`)
	spec, reports := parseCls(t, example(t, "dashed-link.mmd"))
	assert.Empty(t, reports)
	assert.Equal(t, []schema.RelationSpec{{From: "A", To: "B", Kind: "dependency", Directed: &no}}, spec.Relations)
	g, err := schema.ParseClass(res.JSON)
	require.NoError(t, err)
	require.Len(t, g.Edges, 1)
	assert.False(t, g.Edges[0].Directed, "no arrowhead")
	assert.Equal(t, "dashed", g.Edges[0].Style.String(), "a dashed line")

	spec, reports = parseCls(t, "classDiagram\n  Order \"1\" .. \"*\" Item : uses\n  Item..Stock\n  A ..> B\n  C <.. D\n  E ..|> F\n")
	assert.Empty(t, reports)
	assert.Equal(t, []schema.RelationSpec{
		{From: "Order", To: "Item", Kind: "dependency", FromCard: "1", ToCard: "*", Label: "uses", Directed: &no},
		{From: "Item", To: "Stock", Kind: "dependency", Directed: &no},
		rel("A", "B", "dependency"),
		rel("D", "C", "dependency"),
		rel("E", "F", "realization"),
	}, spec.Relations)
}

// Mermaid also draws an aggregation or a composition on a dashed line:
// "..o", "o..", "..*" and "*..". diago draws both solid only, so each
// fails on its line, naming the form, and "..o" is never read as the
// dashed link ".." to a class whose name starts with "o". The controls:
// "--o" stays an aggregation, unspaced too, and ".." the undirected
// dependency; a space after ".." or "--" starts a class name, as in
// "-- oD".
func TestClass_DashedAdornedLinksFailByName(t *testing.T) {
	const aggregation = `dashed aggregation "%s" is not supported by diago's class subset`
	const composition = `dashed composition "%s" is not supported by diago's class subset`
	for _, c := range []struct{ src, format, op string }{
		{"A ..oB", aggregation, "..o"},
		{"A..oB : has", aggregation, "..o"},
		{"A ..o B", aggregation, "..o"},
		{`A "1" ..o "*" B`, aggregation, "..o"},
		{"A o.. B", aggregation, "o.."},
		{"A ..* B", composition, "..*"},
		{"A *.. B", composition, "*.."},
	} {
		pe := errOf(t, "classDiagram\n  class A\n  "+c.src+"\n")
		assert.Equal(t, 3, pe.Line, c.src)
		assert.Equal(t, fmt.Sprintf(c.format, c.op), pe.Message, c.src)
	}

	no := false
	spec, reports := parseCls(t, "classDiagram\n  A --oB\n  C -- oD\n  E .. F\n  G .. oH\n")
	assert.Empty(t, reports)
	assert.Equal(t, []schema.RelationSpec{
		rel("B", "A", "aggregation"),
		rel("C", "oD", "association"),
		{From: "E", To: "F", Kind: "dependency", Directed: &no},
		{From: "G", To: "oH", Kind: "dependency", Directed: &no},
	}, spec.Relations)
}

func TestClass_BareAndStandalone(t *testing.T) {
	// bare "class Name" declaration with no block; standalone "<<word>> Name"
	spec, _ := parseCls(t, "classDiagram\n  class Marker\n  <<interface>> Marker\n")
	require.Len(t, spec.Classes, 1)
	assert.Equal(t, "Marker", spec.Classes[0].ID)
	assert.Equal(t, "interface", spec.Classes[0].Stereotype)
	assert.Nil(t, spec.Classes[0].Attributes)
	assert.Nil(t, spec.Classes[0].Methods)

	// inline members, generics inside a member, every visibility
	spec, _ = parseCls(t, "classDiagram\n  Box : +items List~T~\n  Box : #count() int\n  Box : ~hidden\n  Box : plain()\n")
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "items List<T>"}, {Visibility: "~", Text: "hidden"}}, spec.Classes[0].Attributes)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "#", Text: "count() int"}, {Text: "plain()"}}, spec.Classes[0].Methods)

	// the four directions
	for src, want := range map[string]string{"TB": "DOWN", "LR": "RIGHT", "BT": "UP", "RL": "LEFT"} {
		spec, _ = parseCls(t, "classDiagram\n  direction "+src+"\n  class A\n")
		assert.Equal(t, want, spec.Direction, src)
	}
	spec, _ = parseCls(t, "classDiagram\n  class A\n")
	assert.Equal(t, "", spec.Direction)
}

func TestClass_Errors(t *testing.T) {
	// unsupported constructs error with line number and name
	pe := errOf(t, "classDiagram\n  note \"hi\"\n")
	assert.Equal(t, 2, pe.Line)
	assert.Equal(t, `"note" is not supported by diago's class subset`, pe.Message)
	assert.Equal(t, `"namespace" is not supported by diago's class subset`, errOf(t, "classDiagram\nnamespace N {\n").Message)
	assert.Equal(t, `bidirectional arrows ("<-->") are not supported by diago's class subset`, errOf(t, "classDiagram\nA <--> B").Message)
	assert.Equal(t, `lollipop interfaces ("()--") are not supported by diago's class subset`, errOf(t, "classDiagram\nA ()-- B").Message)
	assert.Equal(t, `expected a class, relation, or member near "what"`, errOf(t, "classDiagram\nwhat").Message)
	pe = errOf(t, "classDiagram\nclass A {\n  +x\n")
	assert.Equal(t, `unclosed class block "A"`, pe.Message)
	assert.Equal(t, 4, pe.Line)
	pe = errOf(t, "classDiagram\nclass A {\n  +x\nclass B {\n  +y\n}\n")
	assert.Equal(t, `unclosed class block "A"`, pe.Message)
	assert.Equal(t, 4, pe.Line)
}

// The double-swap trap: the importer swaps once into the JSON's canonical
// orientation (from: subtype), and schema.ParseClass swaps once more for
// layout, so the supertype lands above the subtype in DOWN.
func TestClass_InheritanceRendersSupertypeAbove(t *testing.T) {
	res, err := Parse([]byte("classDiagram\n  Animal <|-- Dog\n"))
	require.NoError(t, err)
	var spec schema.ClassSpec
	require.NoError(t, json.Unmarshal(res.JSON, &spec))
	assert.Equal(t, []schema.RelationSpec{rel("Dog", "Animal", "inheritance")}, spec.Relations)
	pg, err := pipeline.LayoutGraphForFormat(context.Background(), res.JSON, schema.ParseClass, "svg", nil)
	require.NoError(t, err)
	var animalY, dogY float64
	for _, n := range pg.Nodes {
		switch n.ID {
		case "Animal":
			animalY = n.Y
		case "Dog":
			dogY = n.Y
		}
	}
	assert.Less(t, animalY, dogY, "supertype above subtype")
}

// Mermaid's ~T~ generics nest: List~List~int~~ is List<List<int>>. A
// member's visibility ~ is untouched, and an unbalanced ~ is left as
// written, with a report.
func TestClass_NestedGenerics(t *testing.T) {
	spec, reports := parseCls(t, "classDiagram\n  class Repo {\n    +List~List~int~~ rows\n    +Map~string, List~int~~ index\n    +List~int~ ids\n    ~internal int\n    +List~int broken\n  }\n")
	require.Len(t, spec.Classes, 1)
	var texts []string
	for _, m := range spec.Classes[0].Attributes {
		texts = append(texts, m.Text)
	}
	assert.Equal(t, []string{"List<List<int>> rows", "Map<string, List<int>> index", "List<int> ids", "internal int", "List~int broken"}, texts)
	assert.Equal(t, "~", spec.Classes[0].Attributes[3].Visibility)
	require.Len(t, reports, 1)
	assert.Equal(t, 7, reports[0].Line)
	assert.Contains(t, reports[0].Message, "~")
}

// A generic whose argument does not start with a letter ([]T, *T, 1)
// translates as a plain one does, with no report.
func TestClass_GenericsWithANonIdentifierArgument(t *testing.T) {
	spec, reports := parseCls(t, "classDiagram\n  class Repo {\n    +Result~[]User~ users\n    +Option~*Node~ head\n    +Array~1~ one\n  }\n")
	require.Len(t, spec.Classes, 1)
	var texts []string
	for _, m := range spec.Classes[0].Attributes {
		texts = append(texts, m.Text)
	}
	assert.Equal(t, []string{"Result<[]User> users", "Option<*Node> head", "Array<1> one"}, texts)
	assert.Empty(t, reports)
}

// A generic with an extra closer is left as written and reported on its
// line.
func TestClass_AnExtraGenericCloserIsLeftAsWritten(t *testing.T) {
	spec, reports := parseCls(t, "classDiagram\n  class Repo {\n    +List~int~ ids\n    +List~int~~ extra\n  }\n")
	require.Len(t, spec.Classes, 1)
	var texts []string
	for _, m := range spec.Classes[0].Attributes {
		texts = append(texts, m.Text)
	}
	assert.Equal(t, []string{"List<int> ids", "List~int~~ extra"}, texts)
	require.Len(t, reports, 1)
	assert.Equal(t, 4, reports[0].Line)
	assert.Contains(t, reports[0].Message, "List~int~~ extra")
}

// A <br> tag breaks a relation's label and cardinalities and the title
// into lines; type params and members stay on one line, where each tag
// is a space, reported once per line and field. The tags are read before
// generics, so "~br~" stays the generic <br>.
func TestClass_BreakTags(t *testing.T) {
	spec, reports := parseCls(t, "---\ntitle: Shop<br>model\n---\nclassDiagram\n"+
		"  class Order~K<br>V, T<br/>U~ {\n    +id<br/>key: string\n    +total(net<BR>gross) Money$\n  }\n"+
		"  Order \"1<br>only\" *-- \"many<br />more\" Item : holds<br>items\n"+
		"  Item : +List~br~ tags\n  Item : +price<br>net\n")
	assert.Equal(t, "Shop\nmodel", spec.Title)
	require.Len(t, spec.Classes, 2)
	order, item := spec.Classes[0], spec.Classes[1]
	assert.Equal(t, []string{"K V", "T U"}, order.TypeParams)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "id key: string"}}, order.Attributes)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "total(net gross) Money", Static: true}}, order.Methods)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "List<br> tags"}, {Visibility: "+", Text: "price net"}}, item.Attributes)
	assert.Equal(t, []schema.RelationSpec{
		{From: "Order", To: "Item", Kind: "composition", FromCard: "1\nonly", ToCard: "many\nmore", Label: "holds\nitems"},
	}, spec.Relations)
	assert.Equal(t, []Report{
		{2, "<br> tags drawn as line breaks"},
		{5, "<br> in a class type param drawn as a space"},
		{6, "<br> in a class member drawn as a space"},
		{7, "<br> in a class member drawn as a space"},
		{9, "<br> tags drawn as line breaks"},
		{11, "<br> in a class member drawn as a space"},
	}, reports)

	// the control: the same texts with no tag report nothing
	_, reports = parseCls(t, "classDiagram\n  class Order~K~ {\n    +id: string\n  }\n  Order \"1\" *-- \"many\" Item : holds items\n")
	assert.Empty(t, reports)

	// adjacent tags give one space
	spec, _ = parseCls(t, "classDiagram\n  class Order~K<br><br>V~ {\n    +int a<br><br>b\n    +int c<br> <br/>d\n  }\n")
	assert.Equal(t, []string{"K V"}, spec.Classes[0].TypeParams)
	assert.Equal(t, []schema.MemberSpec{{Visibility: "+", Text: "int a b"}, {Visibility: "+", Text: "int c d"}}, spec.Classes[0].Attributes)
}

// A generic opens after any identifier character diago ids hold, Unicode
// letters, digits and marks included, so a member naming a non-ASCII type
// converts as an ASCII one does, with no report.
func TestClass_GenericsAfterAUnicodeName(t *testing.T) {
	spec, reports := parseCls(t, "classDiagram\n  class Repo {\n    +Список~int~ items\n    +Карта~ключ, Список~int~~ index\n    +सूची~T~ rows\n    +List~int~ ids\n  }\n")
	require.Len(t, spec.Classes, 1)
	var texts []string
	for _, m := range spec.Classes[0].Attributes {
		texts = append(texts, m.Text)
	}
	assert.Equal(t, []string{"Список<int> items", "Карта<ключ, Список<int>> index", "सूची<T> rows", "List<int> ids"}, texts)
	assert.Empty(t, reports)
}
