package xsd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

const nameResolutionSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" xmlns:a="urn:a" elementFormDefault="qualified">
  <xs:element name="root"><xs:complexType>
    <xs:sequence><xs:element name="item" type="xs:string" maxOccurs="unbounded"/></xs:sequence>
    <xs:attribute name="item" type="xs:int"/>
    <xs:attribute ref="a:code"/>
  </xs:complexType></xs:element>
  <xs:attribute name="code" type="xs:int"/>
</xs:schema>`

func TestValidationResolvesNamesInTheNamespaceInScope(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("names.xsd", []byte(nameResolutionSchema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	tests := []struct {
		name     string
		document string
		invalid  bool
	}{
		{name: "prefixed", document: `<a:root xmlns:a="urn:a"><a:item>x</a:item></a:root>`},
		{name: "default namespace", document: `<root xmlns="urn:a"><item>x</item></root>`},
		{name: "second prefix for the namespace", document: `<a:root xmlns:a="urn:a"><b:item xmlns:b="urn:a">x</b:item></a:root>`},
		{name: "prefix rebound to another namespace", document: `<a:root xmlns:a="urn:a"><a:item xmlns:a="urn:b">x</a:item></a:root>`, invalid: true},
		{name: "prefix rebound to the same namespace", document: `<a:root xmlns:a="urn:a"><a:item xmlns:a="urn:a">x</a:item><a:item>y</a:item></a:root>`},
		{name: "binding restored after a rebinding child", document: `<a:root xmlns:a="urn:a"><a:item>x</a:item><a:item xmlns:b="urn:b">y</a:item><a:item>z</a:item></a:root>`},
		{name: "default namespace removed", document: `<root xmlns="urn:a"><item xmlns="">x</item></root>`, invalid: true},
		{name: "default namespace replaced", document: `<root xmlns="urn:a"><item xmlns="urn:b">x</item></root>`, invalid: true},
		{name: "element in no namespace", document: `<a:root xmlns:a="urn:a"><item>x</item></a:root>`, invalid: true},
		{name: "attribute named like an element", document: `<a:root xmlns:a="urn:a" item="1"><a:item>x</a:item></a:root>`},
		{name: "attribute named like an element takes the attribute type", document: `<a:root xmlns:a="urn:a" item="x"><a:item>x</a:item></a:root>`, invalid: true},
		{name: "qualified attribute", document: `<a:root xmlns:a="urn:a" a:code="1"><a:item>x</a:item></a:root>`},
		{name: "qualified attribute takes its type", document: `<a:root xmlns:a="urn:a" a:code="x"><a:item>x</a:item></a:root>`, invalid: true},
		{name: "qualified attribute spelled without its namespace", document: `<a:root xmlns:a="urn:a" code="1"><a:item>x</a:item></a:root>`, invalid: true},
		{name: "unqualified attribute spelled with a namespace", document: `<a:root xmlns:a="urn:a" a:item="1"><a:item>x</a:item></a:root>`, invalid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := engine.Validate(strings.NewReader(test.document))
			if (err != nil) != test.invalid {
				t.Fatalf("Validate() error = %v, want invalid = %v", err, test.invalid)
			}
		})
	}
}

func TestSessionResolvesNamesAfreshInEachDocument(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("names.xsd", []byte(nameResolutionSchema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	documents := []struct {
		document string
		invalid  bool
	}{
		{document: `<a:root xmlns:a="urn:a" item="1"><a:item>x</a:item></a:root>`},
		{document: `<a:root xmlns:a="urn:b" item="1"><a:item>x</a:item></a:root>`, invalid: true},
		{document: `<root xmlns="urn:a" a:code="1" xmlns:a="urn:a"><item>x</item></root>`},
		{document: `<root xmlns="urn:a" a:code="1" xmlns:a="urn:b"><item>x</item></root>`, invalid: true},
		{document: `<a:root xmlns:a="urn:a"><a:item>x</a:item></a:root>`},
	}
	for i, test := range documents {
		err := session.Validate(strings.NewReader(test.document))
		if (err != nil) != test.invalid {
			t.Fatalf("document %d: Validate() error = %v, want invalid = %v", i, err, test.invalid)
		}
	}
}

func TestValidationResolvesAttributeNamesLongerThanTheReaderCaches(t *testing.T) {
	long := strings.Repeat("n", 300)
	engine, err := xsd.Compile(xsd.Bytes("long.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="e"><xs:complexType>
    <xs:attribute name="e" type="xs:string"/>
    <xs:attribute name="short" type="xs:string"/>
    <xs:attribute name="`+long+`" type="xs:int"/>
  </xs:complexType></xs:element>
</xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	tests := []struct {
		name     string
		document string
		invalid  bool
	}{
		{name: "long attribute first", document: `<e ` + long + `="1"/>`},
		{name: "long attribute first takes its type", document: `<e ` + long + `="x"/>`, invalid: true},
		{name: "long attribute after a short one", document: `<e short="x" ` + long + `="1"/>`},
		{name: "long attribute after a short one takes its type", document: `<e short="x" ` + long + `="y"/>`, invalid: true},
		{name: "long attribute before a short one", document: `<e ` + long + `="1" short="x" e="y"/>`},
		{name: "long attribute twice", document: `<e ` + long + `="1" ` + long + `="2"/>`, invalid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := engine.Validate(strings.NewReader(test.document))
			if (err != nil) != test.invalid {
				t.Fatalf("Validate() error = %v, want invalid = %v", err, test.invalid)
			}
		})
	}
}

func TestValidationMatchesAttributeWildcardsByNamespaceInScope(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("wildcards.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" elementFormDefault="qualified">
  <xs:element name="local"><xs:complexType><xs:anyAttribute namespace="##local" processContents="lax"/></xs:complexType></xs:element>
  <xs:element name="other"><xs:complexType><xs:anyAttribute namespace="##other" processContents="lax"/></xs:complexType></xs:element>
  <xs:element name="strict"><xs:complexType><xs:anyAttribute namespace="##targetNamespace" processContents="strict"/></xs:complexType></xs:element>
  <xs:attribute name="code" type="xs:int"/>
</xs:schema>`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	const bindings = ` xmlns:a="urn:a" xmlns:b="urn:b"`
	tests := []struct {
		name      string
		element   string
		attribute string
		invalid   bool
	}{
		{name: "##local takes a name the schema does not have", element: "local", attribute: `unknown="1"`},
		{name: "##local takes a name declared only in the target namespace", element: "local", attribute: `code="x"`},
		{name: "##local refuses the target namespace", element: "local", attribute: `a:code="1"`, invalid: true},
		{name: "##local refuses another namespace", element: "local", attribute: `b:unknown="1"`, invalid: true},
		{name: "##other takes another namespace", element: "other", attribute: `b:unknown="1"`},
		{name: "##other takes a declared name in another namespace", element: "other", attribute: `b:code="x"`},
		{name: "##other refuses no namespace", element: "other", attribute: `unknown="1"`, invalid: true},
		{name: "##other refuses a declared name in no namespace", element: "other", attribute: `code="1"`, invalid: true},
		{name: "##other refuses the target namespace", element: "other", attribute: `a:code="1"`, invalid: true},
		{name: "strict takes a declared attribute", element: "strict", attribute: `a:code="1"`},
		{name: "strict gives a declared attribute its type", element: "strict", attribute: `a:code="x"`, invalid: true},
		{name: "strict refuses an undeclared attribute", element: "strict", attribute: `a:unknown="1"`, invalid: true},
		{name: "strict refuses the declared name in no namespace", element: "strict", attribute: `code="1"`, invalid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := `<a:` + test.element + bindings + ` ` + test.attribute + `/>`
			err := engine.Validate(strings.NewReader(document))
			if (err != nil) != test.invalid {
				t.Fatalf("Validate(%s) error = %v, want invalid = %v", document, err, test.invalid)
			}
		})
	}
}

func TestValidationResolvesMoreNamesThanTheReaderCaches(t *testing.T) {
	const names = 700
	long := strings.Repeat("n", 300)
	var schema strings.Builder
	schema.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:choice maxOccurs="unbounded">`)
	for i := range names {
		fmt.Fprintf(&schema, `<xs:element name="e%d"><xs:complexType><xs:attribute name="a%d" type="xs:int"/></xs:complexType></xs:element>`, i, i)
	}
	fmt.Fprintf(&schema, `<xs:element name="%s" type="xs:int"/>`, long)
	schema.WriteString(`</xs:choice></xs:complexType></xs:element></xs:schema>`)
	engine, err := xsd.Compile(xsd.Bytes("wide.xsd", []byte(schema.String())))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	document := func(tail string) string {
		var doc strings.Builder
		doc.WriteString("<r>")
		for round := range 3 {
			for i := range names {
				fmt.Fprintf(&doc, `<e%d a%d="%d"/>`, i, i, round)
			}
		}
		fmt.Fprintf(&doc, `<%s>1</%s>`, long, long)
		doc.WriteString(tail)
		doc.WriteString("</r>")
		return doc.String()
	}
	tests := []struct {
		name    string
		tail    string
		invalid bool
	}{
		{name: "every name declared"},
		{name: "first name again", tail: `<e0 a0="1"/>`},
		{name: "last name again", tail: `<e699 a699="1"/>`},
		{name: "undeclared element", tail: `<e700/>`, invalid: true},
		{name: "attribute of another element", tail: `<e0 a1="1"/>`, invalid: true},
		{name: "late attribute takes its type", tail: `<e699 a699="x"/>`, invalid: true},
		{name: "long name takes its type", tail: `<` + long + `>x</` + long + `>`, invalid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := engine.Validate(strings.NewReader(document(test.tail)))
			if (err != nil) != test.invalid {
				t.Fatalf("Validate() error = %v, want invalid = %v", err, test.invalid)
			}
		})
	}
}
