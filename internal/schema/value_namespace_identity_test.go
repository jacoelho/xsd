package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/source"
)

func deferredValueNodes(n *schemaNode, nodes []*schemaNode) []*schemaNode {
	if n.valueNamespaces != 0 {
		nodes = append(nodes, n)
	}
	for _, child := range n.children {
		nodes = deferredValueNodes(child, nodes)
	}
	return nodes
}

func TestCompilerIdentifiesTheNamespaceOfEveryNameInASchemaLiteral(t *testing.T) {
	t.Parallel()
	const (
		items         = 2_000
		namespaceSize = 4 << 10
	)
	namespace := func(last string) string { return "urn:" + strings.Repeat("n", namespaceSize-5) + last }
	list := func(prefixes ...string) string {
		var b strings.Builder
		for i := range items {
			fmt.Fprintf(&b, "%s:n%d ", prefixes[i%len(prefixes)], i)
		}
		return b.String()
	}
	enumerations := func(prefixes ...string) (text string, literals []string) {
		var b strings.Builder
		for i := range items {
			literal := fmt.Sprintf("%s:n%d", prefixes[i%len(prefixes)], i)
			literals = append(literals, literal)
			b.WriteString(`<xs:enumeration value="` + literal + `"/>`)
		}
		return b.String(), literals
	}
	alternating, alternatingLiterals := enumerations("a", "b")
	single, singleLiterals := enumerations("a")
	for _, shape := range []struct {
		name       string
		body       string
		literals   []string
		namespaces int
	}{
		{
			name:       "an enumeration of QNames alternating two namespaces",
			body:       `<xs:simpleType name="t"><xs:restriction base="xs:QName">` + alternating + `</xs:restriction></xs:simpleType>`,
			literals:   alternatingLiterals,
			namespaces: 2,
		},
		{
			name:       "an enumeration of QNames in one namespace",
			body:       `<xs:simpleType name="t"><xs:restriction base="xs:QName">` + single + `</xs:restriction></xs:simpleType>`,
			literals:   singleLiterals,
			namespaces: 1,
		},
		{
			name:       "a default value that lists QNames in two namespaces",
			body:       `<xs:attribute name="d" type="names" default="` + list("a", "b") + `"/>`,
			literals:   []string{list("a", "b")},
			namespaces: 2,
		},
		{
			name:       "an enumeration literal that lists QNames in three namespaces",
			body:       `<xs:simpleType name="t"><xs:restriction base="names"><xs:enumeration value="` + list("a", "b", "c") + `"/></xs:restriction></xs:simpleType>`,
			literals:   []string{list("a", "b", "c")},
			namespaces: 3,
		},
	} {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:a="` + namespace("a") + `" xmlns:b="` + namespace("b") + `" xmlns:c="` + namespace("c") + `">
  <xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>
  ` + shape.body + `
</xs:schema>`
			limits, err := NormalizeOptions(Options{})
			if err != nil {
				t.Fatal(err)
			}
			c, err := newCompiler(limits)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.loadOwned([]source.Source{source.Bytes("schema.xsd", []byte(text))}); err != nil {
				t.Fatal(err)
			}
			if err = c.index(); err != nil {
				t.Fatal(err)
			}
			if err = c.compileGlobals(); err != nil {
				t.Fatal(err)
			}
			nodes := deferredValueNodes(c.plan.documents[0].doc.root, nil)
			if len(nodes) != len(shape.literals) {
				t.Fatalf("the schema has %d nodes with a deferred value, want %d", len(nodes), len(shape.literals))
			}
			names, unidentified, comparedBytes := 0, 0, 0
			for i, node := range nodes {
				resolve := c.literalNames.of(node).QName
				for item := range lex.XMLFieldsSeq(shape.literals[i]) {
					name, resolved := resolve(item)
					if !resolved || name.Namespace == "" {
						t.Fatalf("resolving %q = %+v, %t; want a name in a namespace", item, name.Local, resolved)
					}
					names++
					id, interned := c.rt.Names.LookupNamespace(name.Namespace)
					switch {
					case name.NamespaceID == 0:
						unidentified++
						comparedBytes += len(name.Namespace)
					case !interned || name.NamespaceID != namespaceSymbol(id):
						t.Fatalf("resolving %q gave its namespace ID %d, want its name-table symbol (interned %t, ID %d)", item, name.NamespaceID, interned, id)
					}
				}
			}
			if unidentified != 0 {
				t.Fatalf("the compiler leaves value to find %d of %d names by namespace name, %d bytes to read; want every namespace identified",
					unidentified, names, comparedBytes)
			}
			if got := c.plan.documents[0].doc.valueDeclarations; got != shape.namespaces {
				t.Fatalf("the document numbers %d namespace declarations for %d names, want the %d its values name", got, names, shape.namespaces)
			}
		})
	}
}
