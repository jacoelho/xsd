package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

func compileGlobalsOf(t *testing.T, text string) *compiler {
	t.Helper()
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
	return c
}

func internedDeclarationBytes(c *compiler, doc *schemaDocument) int {
	total := 0
	for _, symbol := range c.literalNames.symbols[doc] {
		if symbol != 0 {
			total += len(c.rt.Names.Namespace(namespaceOfSymbol(symbol)))
		}
	}
	return total
}

func TestCompilerInternsAShadowedNamespaceDeclarationOnce(t *testing.T) {
	t.Parallel()
	const (
		pairs = 200
		outer = "urn:" + "outer"
	)
	long := outer + strings.Repeat("n", 64<<10)
	enumerations := func(first, second string) string {
		var b strings.Builder
		for i := range pairs {
			fmt.Fprintf(&b, first, i)
			fmt.Fprintf(&b, second, i)
		}
		return b.String()
	}
	restriction := func(literals string) string {
		return `<xs:simpleType name="t"><xs:restriction base="xs:QName">` + literals + `</xs:restriction></xs:simpleType>`
	}
	for _, shape := range []struct {
		name         string
		declarations string
		body         string
		probe        string
		namespaces   [2]string
		interned     int
	}{
		{
			name:         "a prefix that every second literal binds again",
			declarations: `xmlns:p="` + long + `"`,
			body:         restriction(enumerations(`<xs:enumeration value="p:a%d"/>`, `<xs:enumeration xmlns:p="x" value="p:b%d"/>`)),
			probe:        "p:n",
			namespaces:   [2]string{long, "x"},
			interned:     len(long) + pairs*len("x"),
		},
		{
			name:         "a prefix that an ancestor of every second value binds again",
			declarations: `xmlns:p="` + long + `"`,
			body: enumerations(`<xs:element name="a%d" type="xs:QName" default="p:a"/>`,
				`<xs:complexType name="b%d" xmlns:p="x"><xs:sequence/><xs:attribute name="b" type="xs:QName" default="p:b"/></xs:complexType>`),
			probe:      "p:n",
			namespaces: [2]string{long, "x"},
			interned:   len(long) + pairs*len("x"),
		},
		{
			name:         "a default namespace that every second literal undeclares",
			declarations: `xmlns="` + long + `"`,
			body:         restriction(enumerations(`<xs:enumeration value="a%d"/>`, `<xs:enumeration xmlns="" value="b%d"/>`)),
			probe:        "n",
			namespaces:   [2]string{long, ""},
			interned:     len(long),
		},
		{
			name:         "a default namespace that every second literal declares again",
			declarations: `xmlns="` + long + `"`,
			body:         restriction(enumerations(`<xs:enumeration value="a%d"/>`, `<xs:enumeration xmlns="y" value="b%d"/>`)),
			probe:        "n",
			namespaces:   [2]string{long, "y"},
			interned:     len(long) + pairs*len("y"),
		},
	} {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			c := compileGlobalsOf(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" `+shape.declarations+`>`+shape.body+`</xs:schema>`)
			doc := c.plan.documents[0].doc
			nodes := deferredValueNodes(doc.root, nil)
			if len(nodes) != 2*pairs {
				t.Fatalf("the schema has %d nodes with a deferred value, want %d", len(nodes), 2*pairs)
			}
			for i, node := range nodes {
				name, resolved := c.literalNames.of(node).QName(shape.probe)
				if want := shape.namespaces[i%2]; !resolved || name.Namespace != want {
					t.Fatalf("%q in the scope of value %d resolves to a namespace of %d bytes (resolved %t), want the one of %d bytes its tag has in scope",
						shape.probe, i, len(name.Namespace), resolved, len(want))
				}
			}
			if got := internedDeclarationBytes(c, doc); got != shape.interned {
				t.Fatalf("the compiler interned %d bytes of namespace names for the declarations %d values name, want the %d bytes those declarations hold",
					got, 2*pairs, shape.interned)
			}
		})
	}
}
