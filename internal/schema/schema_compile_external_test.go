package schema_test

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileInheritedEnumerationRestrictionChain(t *testing.T) {
	t.Parallel()

	const (
		depth            = 100
		enumerationCount = 100
	)
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	xsdText.WriteString(`<xs:simpleType name="t0"><xs:restriction base="xs:decimal">`)
	for i := range enumerationCount {
		fmt.Fprintf(&xsdText, `<xs:enumeration value="%d"/>`, i)
	}
	xsdText.WriteString(`</xs:restriction></xs:simpleType>`)
	for i := 1; i <= depth; i++ {
		fmt.Fprintf(&xsdText, `<xs:simpleType name="t%d"><xs:restriction base="t%d"><xs:minInclusive value="0"/></xs:restriction></xs:simpleType>`, i, i-1)
	}
	fmt.Fprintf(&xsdText, `<xs:element name="root" type="t%d"/></xs:schema>`, depth)

	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("schema.xsd", []byte(xsdText.String())),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<root>0</root>`)
}

func TestSchemaCompileErrorsIncludeLocation(t *testing.T) {
	tests := []struct {
		name            string
		schema          string
		needle          string
		messageContains string
		code            xsderrors.Code
		category        xsderrors.Category
		line, column    int
		dependencies    []source.Source
	}{
		{
			name: "pattern",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Bad">
    <xs:restriction base="xs:string">
      <xs:pattern value="[z-a]"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`,
			needle: `<xs:pattern`,
			code:   xsderrors.CodeSchemaFacet,
		},
		{
			name: "identity",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="child"/></xs:sequence></xs:complexType>
    <xs:key name="k">
      <xs:selector xpath="."/>
      <xs:field xpath="/bad"/>
    </xs:key>
  </xs:element>
</xs:schema>`,
			needle: `<xs:field`,
			code:   xsderrors.CodeSchemaIdentity,
		},
		{
			name: "content",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Bad">
    <xs:element name="child"/>
  </xs:complexType>
</xs:schema>`,
			needle: `<xs:element name="child"`,
			code:   xsderrors.CodeSchemaContentModel,
		},
		{
			name: "duplicate schema id",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:complexType>
      <xs:simpleContent id="dup">
        <xs:extension id="dup" base="xs:string"/>
      </xs:simpleContent>
    </xs:complexType>
  </xs:element>
</xs:schema>`,
			needle: `<xs:extension id="dup"`,
			code:   xsderrors.CodeSchemaInvalidAttribute,
		},
		{
			name: "invalid schema component name",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attributeGroup name="0"/>
</xs:schema>`,
			needle: `<xs:attributeGroup name="0"`,
			code:   xsderrors.CodeSchemaInvalidAttribute,
		},
		{
			name: "nested annotation",
			schema: `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation>
    <xs:annotation/>
  </xs:annotation>
</xs:schema>`,
			needle: `<xs:annotation/>`,
			code:   xsderrors.CodeSchemaContentModel,
		},

		{name: "available QName restriction evaluates first literal", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Restricted">
    <xs:restriction base="xs:QName">
      <xs:enumeration value="p:item"/>
      <xs:totalDigits value="1"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 4, column: 7},
		{name: "available QName simple content evaluates first literal", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="xs:QName"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Restricted">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:enumeration value="p:item"/>
        <xs:totalDigits value="1"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 6, column: 9},
		{name: "unavailable union restriction defers first literal", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Base"><xs:union memberTypes="absent xs:QName"/></xs:simpleType>
  <xs:simpleType name="Restricted">
    <xs:restriction base="Base">
      <xs:enumeration value="p:item"/>
      <xs:totalDigits value="1"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 6, column: 7},
		{name: "unavailable union simple content defers first literal", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Union"><xs:union memberTypes="absent xs:QName"/></xs:simpleType>
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="Union"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Restricted">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:enumeration value="p:item"/>
        <xs:totalDigits value="1"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 9},
		{name: "unavailable list duplicate precedes malformed value", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="List"><xs:list itemType="absent"/></xs:simpleType>
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="List"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Restricted">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:length value="1"/>
        <xs:length value="bad"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 9, messageContains: "duplicate length"},
		{name: "duplicate facet of an unavailable list is rejected before its malformed attributes", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="List"><xs:list itemType="absent"/></xs:simpleType>
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="List"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Restricted">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:length value="1"/>
        <xs:length value="bad" fixed="bad"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 9, messageContains: "duplicate length facet"},
		{name: "unavailable list retains whitespace restriction", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="List"><xs:list itemType="absent"/></xs:simpleType>
  <xs:simpleType name="Restricted">
    <xs:restriction base="List">
      <xs:whiteSpace value="preserve"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 3, column: 3, messageContains: "whiteSpace"},
		{name: "mixed extension of an element-only base is located at its content", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:sequence><xs:element name="b"/></xs:sequence></xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent mixed="true">
      <xs:extension base="Base">
        <xs:sequence><xs:element name="e"/></xs:sequence>
      </xs:extension>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 6, column: 9, messageContains: "requires mixed base"},
		{name: "element-only extension of a mixed base is located at its content", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base" mixed="true"><xs:sequence><xs:element name="b"/></xs:sequence></xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent>
      <xs:extension base="Base">
        <xs:sequence><xs:element name="e"/></xs:sequence>
      </xs:extension>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 6, column: 9, messageContains: "cannot drop mixed base content"},
		{name: "mixed restriction of an element-only base is located at the restriction", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:sequence><xs:element name="b"/></xs:sequence></xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent mixed="true">
      <xs:restriction base="Base">
        <xs:sequence><xs:element name="b"/></xs:sequence>
      </xs:restriction>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 5, column: 7, messageContains: "requires mixed base"},
		{name: "simple restriction bound pair is located at the facet that completes it", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Limited">
    <xs:restriction base="xs:decimal">
      <xs:pattern value="[0-9]+"/>
      <xs:maxInclusive value="10"/>
      <xs:maxExclusive value="9"/>
      <xs:minInclusive value="0"/>
      <xs:minExclusive value="1"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 6, column: 7, messageContains: "maxInclusive and maxExclusive"},
		{name: "simple content bound pair is located at the facet that completes it", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="xs:decimal"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Limited">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:pattern value="[0-9]+"/>
        <xs:maxInclusive value="10"/>
        <xs:maxExclusive value="9"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 9, messageContains: "maxInclusive and maxExclusive"},
		{name: "simple restriction late facet keeps child location", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Limited">
    <xs:restriction base="xs:decimal">
      <xs:pattern value="[0-9]+"/>
      <xs:enumeration value="2"/>
      <xs:enumeration/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 6, column: 7},
		{name: "bound literal outside the base value space is located at its facet", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Limited">
    <xs:restriction base="xs:decimal">
      <xs:maxExclusive value="abc"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 4, column: 7, messageContains: `invalid facet value "abc"`},
		{name: "bound literal outside an inherited bound is located at its facet", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Base"><xs:restriction base="xs:decimal"><xs:maxExclusive value="10"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="Limited">
    <xs:restriction base="Base">
      <xs:minInclusive value="11"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 5, column: 7, messageContains: `does not satisfy maxExclusive "10.0"`},
		{name: "enumeration literal outside the base value space is located at its facet", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Limited">
    <xs:restriction base="xs:decimal">
      <xs:enumeration value="abc"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 4, column: 7, messageContains: `invalid facet value "abc"`},
		{name: "simple content late facet keeps child location", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="xs:decimal"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Limited">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:pattern value="[0-9]+"/>
        <xs:enumeration value="2"/>
        <xs:enumeration/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 9},
		{name: "final restriction anchors first facet", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Locked" final="restriction"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:complexType name="Amount"><xs:simpleContent><xs:extension base="Locked"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Derived"><xs:simpleContent>
      <xs:restriction base="Amount">
        <xs:pattern value=".*"/>
        <xs:length value="1"/>
      </xs:restriction>
  </xs:simpleContent></xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 6, column: 9},
		{name: "anonymous failure precedes outer facet", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Amount"><xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Derived">
    <xs:simpleContent>
      <xs:restriction base="Amount">
        <xs:simpleType>
          <xs:restriction base="xs:string">
          <xs:length value="1"/>
          <xs:length value="2"/>
          </xs:restriction>
        </xs:simpleType>
        <xs:maxLength value="-1"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 9, column: 11},
		{name: "numeric true prevents narrowing", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Base">
    <xs:restriction base="xs:string">
      <xs:minLength value="2" fixed="1"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Derived">
    <xs:restriction base="Base">
      <xs:minLength value="3"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="r" type="Derived"/>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 7, column: 3},
		{name: "unavailable simple content admits fixed written before size", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="List"><xs:list itemType="absent"/></xs:simpleType>
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="List"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="Restricted">
    <xs:simpleContent>
      <xs:restriction base="Base">
        <xs:length fixed="bad" value="bad"/>
      </xs:restriction>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 7, column: 9},
		{name: "selector grammar before an empty field", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:key name="key">
      <xs:selector xpath="["/>
      <xs:field xpath=""/>
    </xs:key>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaIdentity, line: 4, column: 7},
		{name: "reference", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:keyref name="reference" refer="unknown">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id"/>
    </xs:keyref>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 3, column: 5},
		{name: "field", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:key name="key">
      <xs:selector xpath="item"/>
      <xs:field xpath="@"/>
    </xs:key>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaIdentity, line: 5, column: 7},
		{name: "conflict", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r" type="xs:string" default="" fixed="">
    <xs:key name="value"><xs:selector xpath="["/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 2, column: 3},
		{name: "xpath", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r" type="xs:string" fixed="">
    <xs:key name="value"><xs:selector xpath="["/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaIdentity, line: 3, column: 26},
		{name: "element reference", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="container"><xs:sequence>
  <xs:element minOccurs="0" ref="r:R"/>
</xs:sequence></xs:complexType></xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3, messageContains: "prefix \"r\""},
		{name: "element substitution", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element substitutionGroup="s:H" type="t:T" name="e"/>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3, messageContains: "prefix \"s\""},
		{name: "attribute reference", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="container">
  <xs:attribute use="optional" ref="r:R"/>
</xs:complexType></xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3, messageContains: "prefix \"r\""},
		{name: "element reference forbidden attribute before unbound ref prefix", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="container"><xs:sequence>
  <xs:element type="t:T" substitutionGroup="s:H" ref="r:R"/>
</xs:sequence></xs:complexType></xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 2, column: 3, messageContains: `element ref cannot have attribute "type"`},
		{name: "attribute reference forbidden attribute before unbound ref prefix", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="container">
  <xs:attribute type="t:T" ref="r:R"/>
</xs:complexType></xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 2, column: 3, messageContains: `attribute ref cannot have attribute "type"`},
		{name: "empty type", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="value" type=""/></xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3},
		{name: "unknown-model", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:complexType name="C">
    <xs:sequence>
      <xs:future/>
      <xs:attribute name="a"/>
    </xs:sequence>
  </xs:complexType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 4, column: 7},
		{name: "foreign-restriction", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:simpleType name="T">
    <f:restriction base="a:b:c"/>
  </xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 3, column: 5},
		{name: "foreign-notation", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:notation name="N" public="n">
    <f:annotation/>
  </xs:notation>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 3, column: 5},
		{name: "misplaced-documentation", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:element name="r">
    <xs:documentation>
      <f:element/>
    </xs:documentation>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 3, column: 5},
		{name: "simple-content-self", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:complexType name="C">
    <xs:simpleContent><xs:extension base="C"/></xs:simpleContent>
  </xs:complexType>
  <xs:element name="r" type="C"/>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3, messageContains: `cyclic complex type "C"`},
		{name: "simple-content-mutual", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <xs:complexType name="C">
    <xs:simpleContent><xs:extension base="B"/></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="B">
    <xs:simpleContent><xs:extension base="C"/></xs:simpleContent>
  </xs:complexType>
  <xs:element name="r" type="C"/>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 5, column: 3, messageContains: `cyclic complex type "B"`},
		{name: "imported attribute-group wildcard intersection", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:a="urn:a" xmlns:b="urn:b">
  <xs:import namespace="urn:a"/>
  <xs:import namespace="urn:b"/>
  <xs:element name="r">
    <xs:complexType>
      <xs:attributeGroup ref="a:G"/>
      <xs:attributeGroup ref="b:G"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 7, column: 7, dependencies: []source.Source{source.Bytes("a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a">
  <xs:attributeGroup name="G"><xs:anyAttribute namespace="##other" processContents="lax"/></xs:attributeGroup>
</xs:schema>`)), source.Bytes("b.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b">
  <xs:attributeGroup name="G"><xs:anyAttribute namespace="##other" processContents="lax"/></xs:attributeGroup>
</xs:schema>`))}},
		{name: "unused attribute-group default", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="a" type="xs:int" default="1"/>
  <xs:attributeGroup name="G">
    <xs:attribute ref="a" default="bad"/>
  </xs:attributeGroup>
  <xs:element name="r" type="xs:string"/>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 4, column: 5},
		{name: "local wildcard intersection", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:a="urn:a" targetNamespace="urn:b">
  <xs:import namespace="urn:a"/>
  <xs:element name="r">
    <xs:complexType>
      <xs:attributeGroup ref="a:G"/>
      <xs:anyAttribute namespace="##other" processContents="lax"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 6, column: 7, dependencies: []source.Source{source.Bytes("a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a">
  <xs:attributeGroup name="G"><xs:anyAttribute namespace="##other" processContents="lax"/></xs:attributeGroup>
</xs:schema>`))}},
		{name: "deferred completion default", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="R" mixed="true">
    <xs:sequence>
      <xs:element name="child" minOccurs="0">
        <xs:complexType mixed="true">
          <xs:complexContent mixed="true">
            <xs:extension base="R">
              <xs:attribute name="a" type="xs:int" default="not-an-int"/>
            </xs:extension>
          </xs:complexContent>
        </xs:complexType>
      </xs:element>
    </xs:sequence>
  </xs:complexType>
  <xs:element name="root" type="R"/>
</xs:schema>`, code: xsderrors.CodeSchemaFacet, line: 8, column: 15},
		{name: "direct builtin list", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="values"><xs:list itemType="xs:NMTOKENS"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 2, column: 32},
		{name: "nested named union", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="leaf"><xs:list itemType="xs:string"/></xs:simpleType>
  <xs:simpleType name="inner"><xs:union memberTypes="xs:int leaf"/></xs:simpleType>
  <xs:simpleType name="outer"><xs:union memberTypes="inner xs:boolean"/></xs:simpleType>
  <xs:simpleType name="values"><xs:list itemType="outer"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 5, column: 32},
		{name: "anonymous nested union", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="values"><xs:list>
    <xs:simpleType><xs:union memberTypes="xs:int">
      <xs:simpleType><xs:union memberTypes="xs:boolean xs:NMTOKENS"/></xs:simpleType>
    </xs:union></xs:simpleType>
  </xs:list></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 2, column: 32},
		{name: "restricted union", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="inner"><xs:union memberTypes="xs:int xs:NMTOKENS"/></xs:simpleType>
  <xs:simpleType name="restricted"><xs:restriction base="inner"/></xs:simpleType>
  <xs:simpleType name="values"><xs:list itemType="restricted"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 4, column: 32},
		{name: "final list precedes list membership", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="leaf" final="list"><xs:list itemType="xs:string"/></xs:simpleType>
  <xs:simpleType name="values"><xs:list itemType="leaf"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 3, column: 32},
		{name: "later unknown member precedes outer list membership", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="item"><xs:union memberTypes="xs:NMTOKENS xs:absent"/></xs:simpleType>
  <xs:simpleType name="values"><xs:list itemType="item"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 30},
		{name: "unavailable source list inside union", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:m="urn:missing">
  <xs:import namespace="urn:missing"/>
  <xs:simpleType name="leaf"><xs:list itemType="m:absent"/></xs:simpleType>
  <xs:simpleType name="item"><xs:union memberTypes="leaf xs:int"/></xs:simpleType>
  <xs:simpleType name="values"><xs:list itemType="item"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaContentModel, line: 5, column: 32},
		{name: "self union cycle", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:union memberTypes="T"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3},
		{name: "mutual union cycle", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T0"><xs:union memberTypes="T1"/></xs:simpleType>
  <xs:simpleType name="T1"><xs:union memberTypes="T0"/></xs:simpleType>
</xs:schema>`, code: xsderrors.CodeSchemaReference, line: 2, column: 3},
		{name: "first repeated value wins", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="a"/>
  <xs:annotation id="b"/>
  <xs:annotation id="b"/>
  <xs:annotation id="a"/>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 4, column: 3, category: xsderrors.CategorySchema},
		{name: "normalized IDs collide", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="  a&#x9; "/>
  <xs:annotation id="a"/>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 3, column: 3, category: xsderrors.CategorySchema},
		{name: "repeated ID wins over later malformed XML", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="a"/>
  <xs:annotation id="a"/>
  <xs:annotation></xs:element>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 3, column: 3, category: xsderrors.CategorySchema, messageContains: "duplicate schema id"},
		{name: "repeated ID wins over later unsupported feature", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="a"/>
  <xs:annotation id="a"/>
  <xs:override schemaLocation="absent.xsd"/>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 3, column: 3, category: xsderrors.CategorySchema, messageContains: "duplicate schema id"},
		{name: "repeated ID wins over later empty ID", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="a"/>
  <xs:annotation id="a"/>
  <xs:annotation id=""/>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 3, column: 3, category: xsderrors.CategorySchema, messageContains: "duplicate schema id"},
		{name: "earlier empty ID wins over repeated ID", schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="a"/>
  <xs:annotation id=""/>
  <xs:annotation id="a"/>
</xs:schema>`, code: xsderrors.CodeSchemaInvalidAttribute, line: 3, column: 3, category: xsderrors.CategorySchema, messageContains: "must be NCName"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sources := append([]source.Source{source.Bytes("schema.xsd", []byte(test.schema))}, test.dependencies...)
			compiled, err := schema.Compile(schema.Options{}, sources)
			if compiled != nil {
				t.Fatal("invalid schema was published")
			}
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			category := test.category
			if category == "" {
				category = xsderrors.CategorySchema
			}
			if !ok || diagnostic.Category() != category || diagnostic.Code() != test.code {
				t.Fatalf("Compile() error = %v, want %s/%s", err, category, test.code)
			}
			if test.messageContains != "" && !strings.Contains(diagnostic.Message(), test.messageContains) {
				t.Fatalf("Compile() diagnostic = %q, want %q", diagnostic.Message(), test.messageContains)
			}
			line := test.line
			if line == 0 {
				line = lineOf(test.schema, test.needle)
			}
			if diagnostic.Path() != "schema.xsd" || diagnostic.Line() != line || (test.column != 0 && diagnostic.Column() != test.column) {
				t.Fatalf("diagnostic location = %s:%d:%d, want schema.xsd:%d:%d", diagnostic.Path(), diagnostic.Line(), diagnostic.Column(), line, test.column)
			}
		})
	}
}

func TestMissingIncludedSchemaLocationDoesNotInvalidateSchema(t *testing.T) {
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "missing.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Source{}, xsderrors.ErrSchemaNotFound
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="missing.xsd"/>
</xs:schema>`)).WithResolver(resolver)})

	if err != nil {
		t.Fatalf("Compile() error = %v, want nil", err)
	}
}

func TestOpaqueSourceMissingRelativeIncludeDoesNotInvalidateSchema(t *testing.T) {
	t.Parallel()
	root := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/><xs:element name="root"/></xs:schema>`)
	sources := []source.Source{
		source.Bytes("urn:root", root),
		source.Bytes("urn:root", root).WithResolver(func(_, _ string) (source.Source, error) {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}),
	}
	for _, src := range sources {
		engine, err := schema.Compile(schema.Options{}, []source.Source{src})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		mustValidate(t, engine, `<root/>`)
	}
}

func TestLocalAndOpaqueSchemaIdentitiesRemainDistinct(t *testing.T) {
	t.Parallel()
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("./urn:types", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:local"/>`)),
		source.Bytes("urn:types", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:opaque"/>`)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

func TestJoinedMissingResolverErrorIsNotSuppressed(t *testing.T) {
	t.Parallel()
	fatal := errors.New("resolver failed after lookup")
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		return source.Source{}, errors.Join(xsderrors.ErrSchemaNotFound, fatal)
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="missing.xsd"/>
</xs:schema>`)).WithResolver(resolver)})

	if !errors.Is(err, fatal) {
		t.Fatalf("Compile() error = %v, want fatal resolver error", err)
	}
}

func TestMissingResolvedIncludeDoesNotInvalidateSchema(t *testing.T) {
	readErrors := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "not exist", err: os.ErrNotExist},
		{name: "wrapped not exist", err: fmt.Errorf("open: %w", os.ErrNotExist)},
		{name: "schema not found after resolution", err: xsderrors.ErrSchemaNotFound, wantErr: true},
		{name: "wrapped schema not found after resolution", err: fmt.Errorf("open: %w", xsderrors.ErrSchemaNotFound), wantErr: true},
		{name: "not exist joined with other error", err: errors.Join(os.ErrNotExist, errors.New("permission check failed")), wantErr: true},
	}
	for _, tt := range readErrors {
		t.Run(tt.name, func(t *testing.T) {
			resolver := source.Resolver(func(_, location string) (source.Source, error) {
				if location != "optional.xsd" {
					return source.Source{}, errors.New("unexpected location " + location)
				}
				return source.Opener("optional.xsd", func() (io.ReadCloser, error) {
					return nil, tt.err
				}), nil
			})
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="optional.xsd"/>
</xs:schema>`)).WithResolver(resolver)})

			if (err != nil) != tt.wantErr {
				t.Fatalf("Compile() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestSchemaSetReferenceRules(t *testing.T) {
	validSchema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	readFailure := errors.New("read failed")
	resolved := func(name, xsdText string) source.Resolver {
		return func(_, location string) (source.Source, error) {
			if location != name {
				return source.Source{}, errors.New("unexpected location " + location)
			}
			return source.Bytes(name, []byte(xsdText)), nil
		}
	}
	tests := []struct {
		name     string
		sources  func() []source.Source
		category xsderrors.Category
		code     xsderrors.Code
		message  string
		line     int
	}{
		{
			name:     "source name required",
			sources:  func() []source.Source { return []source.Source{source.Bytes("", validSchema)} },
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaRead,
			message:  "schema source name is required",
		},
		{
			name: "read error",
			sources: func() []source.Source {
				return []source.Source{source.Opener("broken.xsd", func() (io.ReadCloser, error) { return nil, readFailure })}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaRead,
			message:  `read schema "broken.xsd"`,
		},
		{
			name: "include missing location",
			sources: func() []source.Source {
				return []source.Source{source.Bytes("schema.xsd", []byte("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n  <xs:include/>\n</xs:schema>"))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  "include missing schemaLocation",
			line:     2,
		},
		{
			name: "import without namespace from no-target schema",
			sources: func() []source.Source {
				return []source.Source{source.Bytes("schema.xsd", []byte("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n  <xs:import/>\n</xs:schema>"))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  "import without namespace requires enclosing schema targetNamespace",
			line:     2,
		},
		{
			name: "empty import namespace",
			sources: func() []source.Source {
				return []source.Source{source.Bytes("schema.xsd", []byte("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" targetNamespace=\"urn:a\">\n  <xs:import namespace=\"\"/>\n</xs:schema>"))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaInvalidAttribute,
			message:  "import namespace cannot be empty",
			line:     2,
		},
		{
			name: "import matches enclosing target",
			sources: func() []source.Source {
				return []source.Source{source.Bytes("schema.xsd", []byte("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" targetNamespace=\"urn:a\">\n  <xs:import namespace=\"urn:a\"/>\n</xs:schema>"))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  "import namespace cannot match enclosing schema targetNamespace",
			line:     2,
		},
		{
			name: "import target mismatch",
			sources: func() []source.Source {
				schema := "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" targetNamespace=\"urn:a\">\n  <xs:import namespace=\"urn:b\" schemaLocation=\"other.xsd\"/>\n</xs:schema>"
				return []source.Source{source.Bytes("schema.xsd", []byte(schema)).WithResolver(resolved("other.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:c"/>`))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  "import namespace does not match imported schema targetNamespace",
			line:     2,
		},
		{
			name: "include target mismatch",
			sources: func() []source.Source {
				schema := "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" targetNamespace=\"urn:a\">\n  <xs:include schemaLocation=\"other.xsd\"/>\n</xs:schema>"
				return []source.Source{source.Bytes("schema.xsd", []byte(schema)).WithResolver(resolved("other.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"/>`))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  "included schema targetNamespace does not match including schema",
			line:     2,
		},
		{
			name: "unimported QName",
			sources: func() []source.Source {
				schema := "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\" xmlns:b=\"urn:b\" targetNamespace=\"urn:a\">\n  <xs:element name=\"root\" type=\"b:Missing\"/>\n</xs:schema>"
				return []source.Source{source.Bytes("schema.xsd", []byte(schema))}
			},
			category: xsderrors.CategorySchema,
			code:     xsderrors.CodeSchemaReference,
			message:  `namespace is not imported: "urn:b"`,
			line:     2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := schema.Compile(schema.Options{}, tt.sources())
			expectCategoryCode(t, err, tt.category, tt.code)
			if !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("Compile() error = %v, want message containing %q", err, tt.message)
			}
			if tt.line != 0 {
				expectSchemaCompileLine(t, err, tt.line)
			}
		})
	}
}

func TestSchemaSetValidReferenceRules(t *testing.T) {
	tests := []struct {
		name      string
		root      string
		child     string
		childName string
	}{
		{
			name:      "import no namespace from targeted schema",
			root:      `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:import schemaLocation="child.xsd"/></xs:schema>`,
			child:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`,
			childName: "child.xsd",
		},
		{
			name:      "foreign import matches imported target",
			root:      `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:import namespace="urn:b" schemaLocation="child.xsd"/></xs:schema>`,
			child:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"/>`,
			childName: "child.xsd",
		},
		{
			name:      "include matching target",
			root:      `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			child:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"/>`,
			childName: "child.xsd",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolver := source.Resolver(func(_, location string) (source.Source, error) {
				if location != tt.childName {
					return source.Source{}, errors.New("unexpected location " + location)
				}
				return source.Bytes(tt.childName, []byte(tt.child)), nil
			})
			if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(tt.root)).WithResolver(resolver)}); err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
		})
	}
}

func TestSchemaDirectivesMustPrecedeGlobalDeclarations(t *testing.T) {
	for _, directive := range []string{
		`<xs:include schemaLocation="child.xsd"/>`,
		`<xs:import namespace="urn:child" schemaLocation="child.xsd"/>`,
	} {
		calls := 0
		resolver := source.Resolver(func(_, _ string) (source.Source, error) {
			calls++
			return source.Bytes("child.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)), nil
		})
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root">
  <xs:element name="root"/>
  <xs:annotation><xs:documentation>late directive</xs:documentation></xs:annotation>
  ` + directive + `
</xs:schema>`
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText)).WithResolver(resolver)})
		expectCode(t, err, xsderrors.CodeSchemaContentModel)
		expectSchemaCompileLine(t, err, 4)
		if calls != 0 {
			t.Fatalf("resolver calls = %d, want 0", calls)
		}
	}
}

func TestSchemaTopLevelOrderAcceptsLeadingDirectivesAndAnnotations(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root">
  <xs:annotation/>
  <xs:include schemaLocation="child.xsd"/>
  <xs:annotation/>
  <xs:element name="root"/>
  <xs:annotation/>
</xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "child.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("child.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)), nil
	})
	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(resolver)}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

func TestLocalImportRulesApplyWhenTargetIsUnavailable(t *testing.T) {
	for _, test := range []struct {
		root string
		code xsderrors.Code
	}{
		{`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root"><xs:import namespace="urn:root" schemaLocation="child.xsd"/></xs:schema>`, xsderrors.CodeSchemaReference},
		{`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root"><xs:import namespace="" schemaLocation="child.xsd"/></xs:schema>`, xsderrors.CodeSchemaInvalidAttribute},
		{`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:import schemaLocation="child.xsd"/></xs:schema>`, xsderrors.CodeSchemaReference},
	} {
		resolver := source.Resolver(func(_, _ string) (source.Source, error) {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		})
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(test.root)).WithResolver(resolver)})
		expectCode(t, err, test.code)
	}
}

func TestInvalidSchemaDefaultsPrecedeResolverCalls(t *testing.T) {
	t.Parallel()
	for _, xsdText := range []string{
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace=""><xs:include schemaLocation="child.xsd"/></xs:schema>`,
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" elementFormDefault="invalid"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" blockDefault="invalid"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
	} {
		t.Run(xsdText, func(t *testing.T) {
			t.Parallel()
			calls := 0
			resolver := source.Resolver(func(_, _ string) (source.Source, error) {
				calls++
				return source.Source{}, errors.New("resolver must not be called")
			})
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(xsdText)).WithResolver(resolver)})
			expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)
			if calls != 0 {
				t.Fatalf("resolver calls = %d, want 0", calls)
			}
		})
	}
}

func TestInvalidChildSchemaDefaultsPrecedeDescendantResolverCalls(t *testing.T) {
	t.Parallel()
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	const child = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" finalDefault="invalid"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	var calls []string
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		calls = append(calls, location)
		if location == "child.xsd" {
			return source.Bytes("child.xsd", []byte(child)), nil
		}
		return source.Source{}, errors.New("descendant resolver must not be called")
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(resolver)})
	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)
	if want := []string{"child.xsd"}; !slices.Equal(calls, want) {
		t.Fatalf("resolver calls = %v, want %v", calls, want)
	}
}

func TestReferenceRejectionLoadsDescendantsBeforePlanTimeCheck(t *testing.T) {
	const xs = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	const leafInclude = `<xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	tests := []struct {
		name      string
		root      string
		child     string
		wantCalls []string
		valid     bool
	}{
		{
			name:      "include target mismatch",
			root:      xs + ` targetNamespace="urn:root"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			child:     xs + ` targetNamespace="urn:other">` + leafInclude,
			wantCalls: []string{"child.xsd", "leaf.xsd"},
		},
		{
			name:      "targetless root includes namespaced document",
			root:      xs + `><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			child:     xs + ` targetNamespace="urn:other">` + leafInclude,
			wantCalls: []string{"child.xsd", "leaf.xsd"},
		},
		{
			name:      "descendant imports its own namespace",
			root:      xs + `><xs:import namespace="urn:c" schemaLocation="child.xsd"/></xs:schema>`,
			child:     xs + ` targetNamespace="urn:c"><xs:import namespace="urn:c"/>` + leafInclude,
			wantCalls: []string{"child.xsd", "leaf.xsd"},
		},
		{
			name:      "targetless root includes targetless document",
			root:      xs + `><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			child:     xs + `>` + leafInclude,
			wantCalls: []string{"child.xsd", "leaf.xsd"},
			valid:     true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls []string
			var resolver source.Resolver
			resolver = func(_, location string) (source.Source, error) {
				calls = append(calls, location)
				switch location {
				case "child.xsd":
					return source.Bytes("child.xsd", []byte(test.child)).WithResolver(resolver), nil
				case "leaf.xsd":
					return source.Bytes("leaf.xsd", []byte(xs+"/>")), nil
				default:
					return source.Source{}, errors.New("unexpected location " + location)
				}
			}
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(test.root)).WithResolver(resolver)})
			if test.valid {
				if err != nil {
					t.Fatalf("Compile() error = %v", err)
				}
			} else {
				expectCode(t, err, xsderrors.CodeSchemaReference)
			}
			if !slices.Equal(calls, test.wantCalls) {
				t.Fatalf("resolver calls = %v, want %v", calls, test.wantCalls)
			}
		})
	}
}

func TestCachedReferenceTargetMismatchDoesNotActivateResolverContext(t *testing.T) {
	const compatible = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const incompatible = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:other"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const shared = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	var incompatibleCalls []string
	compatibleResolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "shared.xsd":
			return source.Bytes("shared.xsd", []byte(shared)), nil
		case "leaf.xsd":
			return source.Bytes("leaf.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"/>`)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	incompatibleResolver := source.Resolver(func(_, location string) (source.Source, error) {
		incompatibleCalls = append(incompatibleCalls, location)
		if location == "shared.xsd" {
			return source.Bytes("shared.xsd", []byte(shared)), nil
		}
		if location == "leaf.xsd" {
			return source.Bytes("leaf.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"/>`)), nil
		}
		return source.Source{}, errors.New("unexpected location " + location)
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a-compatible.xsd", []byte(compatible)).WithResolver(compatibleResolver),
		source.Bytes("b-incompatible.xsd", []byte(incompatible)).WithResolver(incompatibleResolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !slices.Equal(incompatibleCalls, []string{"shared.xsd", "leaf.xsd"}) {
		t.Fatalf("incompatible resolver calls = %v, want the cached target and its descendant", incompatibleCalls)
	}
}

func TestIdentityOnlyReferenceChecksNonExplicitLoadedTarget(t *testing.T) {
	const compatible = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const incompatible = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:other"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const shared = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:shared"/>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "shared.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("shared.xsd", []byte(shared)), nil
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a-compatible.xsd", []byte(compatible)).WithResolver(resolver),
		source.Bytes("b-incompatible.xsd", []byte(incompatible)),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "included schema targetNamespace does not match including schema") {
		t.Fatalf("Compile() error = %v, want include target mismatch", err)
	}
}

func TestUnresolvedFragmentSchemaLocationIsOptional(t *testing.T) {
	for _, location := range []string{"missing.xsd#fragment", "missing.xsd#"} {
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="` + location + `"/><xs:element name="root"/></xs:schema>`
		for _, src := range []source.Source{
			source.Bytes("root.xsd", []byte(root)),
			source.Bytes("root.xsd", []byte(root)).WithResolver(func(_, _ string) (source.Source, error) {
				return source.Source{}, xsderrors.ErrSchemaNotFound
			}),
		} {
			engine, err := schema.Compile(schema.Options{}, []source.Source{src})
			if err != nil {
				t.Fatalf("Compile(%q) error = %v", location, err)
			}
			mustValidate(t, engine, `<root/>`)
		}
	}
}

func TestUnsupportedLocalSchemaLocationsAreOptional(t *testing.T) {
	for _, location := range []string{"missing.xsd?version=1", "//example.test/missing.xsd", "sub%2Fmissing.xsd"} {
		for _, reference := range []string{
			`<xs:include schemaLocation="` + location + `"/>`,
			`<xs:import namespace="urn:missing" schemaLocation="` + location + `"/>`,
		} {
			root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` + reference + `<xs:element name="root"/></xs:schema>`
			sources := []source.Source{source.Bytes("root.xsd", []byte(root))}
			dir := t.TempDir()
			rootPath := filepath.Join(dir, "root.xsd")
			if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
				t.Fatal(err)
			}
			sources = append(sources, source.File(rootPath))
			for _, src := range sources {
				engine, err := schema.Compile(schema.Options{}, []source.Source{src})
				if err != nil {
					t.Fatalf("Compile(%q, %q) error = %v", location, src.Name(), err)
				}
				mustValidate(t, engine, `<root/>`)
			}
		}
	}
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="sub?version=1"><xs:include schemaLocation="missing.xsd"/><xs:element name="root"/></xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root))})
	if err != nil {
		t.Fatalf("Compile(xml:base) error = %v", err)
	}
	mustValidate(t, engine, `<root/>`)
}

func TestArbitrarySourceIdentityIsNotParsedAsURIBase(t *testing.T) {
	for _, xsdText := range []string{
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="sub/"><xs:element name="root"/></xs:schema>`,
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/><xs:element name="root"/></xs:schema>`,
	} {
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("x:%zz", []byte(xsdText))})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		mustValidate(t, engine, `<root/>`)
	}
}

func TestUnixFileFallbackPreservesEffectiveBase(t *testing.T) {
	t.Run("query replaced by relative path", func(t *testing.T) {
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		writeCompileTestFile(t, rootPath, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="?version=1"><xs:include schemaLocation="child.xsd"/></xs:schema>`)
		writeCompileTestFile(t, filepath.Join(dir, "child.xsd"), `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="included"/></xs:schema>`)
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
		if err != nil {
			t.Fatal(err)
		}
		mustValidate(t, engine, `<included/>`)
	})

	t.Run("backslash filename", func(t *testing.T) {
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		writeCompileTestFile(t, rootPath, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child\name.xsd"/></xs:schema>`)
		writeCompileTestFile(t, filepath.Join(dir, "child\\name.xsd"), `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="included"/></xs:schema>`)
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
		if err != nil {
			t.Fatal(err)
		}
		mustValidate(t, engine, `<included/>`)
	})

	t.Run("network authority does not become local path", func(t *testing.T) {
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		childPath := filepath.Join(dir, "child.xsd")
		writeCompileTestFile(t, childPath, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="included"/></xs:schema>`)
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="//cdn.example/schemas/"><xs:include schemaLocation="` + childPath + `"/></xs:schema>`
		writeCompileTestFile(t, rootPath, root)
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
		if err != nil {
			t.Fatal(err)
		}
		mustNotValidate(t, engine, `<included/>`, xsderrors.CodeValidationRoot)
	})
}

func TestCustomResolverReceivesNonLocalXMLBase(t *testing.T) {
	child := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`)
	for _, test := range []struct {
		name       string
		sourceName string
		root       string
		wantBase   string
	}{
		{
			name:     "root authority",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="//cdn.example/schemas/"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "//cdn.example/schemas/",
		},
		{
			name:     "root query",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="sub?version=1"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "sub?version=1",
		},
		{
			name:     "directive authority",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include xml:base="//cdn.example/schemas/" schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "//cdn.example/schemas/",
		},
		{
			name:     "directive query",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include xml:base="sub?version=1" schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "sub?version=1",
		},
		{
			name:     "opaque source query",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="?version=1"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "urn:root?version=1",
		},
		{
			name:     "opaque source authority",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="//cdn.example/schemas/"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "urn://cdn.example/schemas/",
		},
		{
			name:     "absolute opaque base",
			root:     `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="urn:catalog:schemas"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase: "urn:catalog:schemas",
		},
		{
			name:       "opaque source empty base preserves query",
			sourceName: "urn:root?version=1",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base=""><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "urn:root?version=1",
		},
		{
			name:       "fragment only is removed",
			sourceName: "https://example.test/schemas/root.xsd",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="#fragment"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "https://example.test/schemas/root.xsd",
		},
		{
			name:       "fragment only preserves parent spelling",
			sourceName: "HTTPS://EXAMPLE.test/%74.xsd#old",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="#new"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "HTTPS://EXAMPLE.test/%74.xsd",
		},
		{
			name:       "empty base preserves parent spelling",
			sourceName: "URN:root%7e?x=%7e#old",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base=""><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "URN:root%7e?x=%7e",
		},
		{
			name:       "opaque query replaces parent fragment",
			sourceName: "URN:root%7e?old=%7e#old",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="?new=%7e#new"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "URN:root%7e?new=%7e",
		},
		{
			name:       "fragment only preserves local hash",
			sourceName: "schemas/root#old.xsd",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="#new"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "schemas/root#old.xsd",
		},
		{
			name:       "directive fragment is removed",
			sourceName: "https://example.test/schemas/root.xsd",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include xml:base="#fragment" schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "https://example.test/schemas/root.xsd",
		},
		{
			name:       "absolute fragment is removed",
			sourceName: "https://example.test/schemas/root.xsd",
			root:       `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="https://cdn.example.test/root.xsd#fragment"><xs:include schemaLocation="child.xsd"/></xs:schema>`,
			wantBase:   "https://cdn.example.test/root.xsd",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			resolver := source.Resolver(func(base, location string) (source.Source, error) {
				if base != test.wantBase || location != "child.xsd" {
					return source.Source{}, fmt.Errorf("resolver input = %q, %q, want %q, child.xsd", base, location, test.wantBase)
				}
				return source.Bytes("child.xsd", child), nil
			})
			name := test.sourceName
			if name == "" && strings.HasPrefix(test.name, "opaque source") {
				name = "urn:root"
			}
			if name == "" {
				name = "root.xsd"
			}
			engine, err := schema.Compile(schema.Options{}, []source.Source{
				source.Bytes(name, []byte(test.root)).WithResolver(resolver),
			})

			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			mustValidate(t, engine, `<child/>`)
		})
	}
}

func TestFragmentBearingXMLBaseCompiles(t *testing.T) {
	t.Run("without references", func(t *testing.T) {
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="#fragment"><xs:element name="root"/></xs:schema>`
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root))})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		mustValidate(t, engine, `<root/>`)
	})

	t.Run("file include", func(t *testing.T) {
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		childPath := filepath.Join(dir, "child.xsd")
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="#fragment"><xs:include schemaLocation="child.xsd"/></xs:schema>`
		child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`
		if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(childPath, []byte(child), 0o600); err != nil {
			t.Fatal(err)
		}
		engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		mustValidate(t, engine, `<root/>`)
	})
}

func TestAbsoluteFileReferenceOverridesNonLocalXMLBase(t *testing.T) {
	dir := t.TempDir()
	childPath := filepath.Join(dir, "child.xsd")
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`
	if err := os.WriteFile(childPath, []byte(child), 0o600); err != nil {
		t.Fatal(err)
	}
	childURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(childPath)}).String()
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="?version=1"><xs:include schemaLocation="` + childURI + `"/></xs:schema>`
	if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<child/>`)
}

func TestFileFragmentSchemaLocationDoesNotOpenFragmentlessFile(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd#"/><xs:element name="root"/></xs:schema>`
	if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(`<not-a-schema/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<root/>`)
}

func TestMalformedFragmentSchemaLocationRemainsFatal(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="missing.xsd#%zz"/></xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root))})
	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestResolvedIdentityUsesResolverReturnedSourceName(t *testing.T) {
	main := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:main"><xs:include schemaLocation="common.xsd"/></xs:schema>`
	alias := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="fromAlias"/></xs:schema>`
	competing := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:other"><xs:element name="fromCandidate"/></xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "common.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("alias/common.xsd", []byte(alias)), nil
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("dir/main.xsd", []byte(main)).WithResolver(resolver),
		source.Bytes("dir/common.xsd", []byte(competing)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<m:fromAlias xmlns:m="urn:main"/>`)
}

func TestResolverHandlesSchemaLocationBeforeGenericURIResolution(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:main"><xs:include schemaLocation="relative?query#fragment"/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="child"/></xs:schema>`
	called := false
	resolver := source.Resolver(func(base, location string) (source.Source, error) {
		called = true
		if base != "urn:opaque:root" || location != "relative?query#fragment" {
			return source.Source{}, fmt.Errorf("resolver input = %q, %q", base, location)
		}
		return source.Bytes("urn:cache:child#v1", []byte(child)), nil
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("urn:opaque:root", []byte(root)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if !called {
		t.Fatal("Compile() did not call resolver")
	}
	mustValidate(t, engine, `<m:child xmlns:m="urn:main"/>`)
}

func TestMalformedSchemaLocationPrecedesSuccessfulResolver(t *testing.T) {
	t.Parallel()
	called := false
	resolver := source.Resolver(func(_, _ string) (source.Source, error) {
		called = true
		return source.Bytes("child.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)), nil
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd#%zz"/></xs:schema>`)).WithResolver(resolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if called {
		t.Fatal("Compile() called resolver for malformed schemaLocation")
	}
}

func TestResolverReturnedSourceRequiresIdentity(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	resolver := source.Resolver(func(_, _ string) (source.Source, error) { return source.Source{}, nil })
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(root)).WithResolver(resolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaRead)
	if !strings.Contains(err.Error(), "without a name") {
		t.Fatalf("Compile() error = %v, want unnamed source diagnostic", err)
	}
}

func TestSameResolvedIdentityRejectsDifferentDocumentContent(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	resolverFor := func(element string) source.Resolver {
		return func(_, _ string) (source.Source, error) {
			doc := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="` + element + `"/></xs:schema>`
			return source.Bytes("shared.xsd", []byte(doc)), nil
		}
	}
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(root)).WithResolver(resolverFor("a")),
		source.Bytes("b.xsd", []byte(root)).WithResolver(resolverFor("b")),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "different document content") {
		t.Fatalf("Compile() error = %v, want identity-content conflict", err)
	}
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Path() != "b.xsd" || xerr.Column() <= 1 {
		t.Fatalf("Compile() location = path %q column %d, want second referring root include", xerr.Path(), xerr.Column())
	}
}

func TestSameResolverGraphRejectsDifferentContentForOneIdentity(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		doc := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="` + strings.TrimSuffix(location, ".xsd") + `"/></xs:schema>`
		return source.Bytes("shared.xsd", []byte(doc)), nil
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(root)).WithResolver(resolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "different document content") {
		t.Fatalf("Compile() error = %v, want identity-content conflict", err)
	}
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Path() != "root.xsd" || xerr.Column() <= 1 {
		t.Fatalf("Compile() location = path %q column %d, want referring root include", xerr.Path(), xerr.Column())
	}
}

func TestCachedSourceIdentityKeepsDistinctFallbackContexts(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	childPath := filepath.Join(dir, "child.xsd")
	rootData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`)
	childData := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="included"/></xs:schema>`
	writeCompileTestFile(t, rootPath, string(rootData))
	writeCompileTestFile(t, childPath, childData)

	for _, sources := range [][]source.Source{
		{source.Bytes(rootPath, rootData), source.File(rootPath).WithResolver(nil)},
		{source.File(rootPath).WithResolver(nil), source.Bytes(rootPath, rootData)},
	} {
		engine, err := schema.Compile(schema.Options{}, sources)
		if err != nil {
			t.Fatal(err)
		}
		mustValidate(t, engine, `<included/>`)
	}

	sharedPath := filepath.Join(dir, "shared.xsd")
	leafPath := filepath.Join(dir, "leaf.xsd")
	sharedData := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`)
	writeCompileTestFile(t, sharedPath, string(sharedData))
	writeCompileTestFile(t, leafPath, childData)
	root := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="memory"/><xs:include schemaLocation="file"/></xs:schema>`)
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "memory":
			return source.Bytes(sharedPath, sharedData), nil
		case "file":
			return source.File(sharedPath), nil
		default:
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", root).WithResolver(resolver)})
	if err != nil {
		t.Fatal(err)
	}
	mustValidate(t, engine, `<included/>`)
}

func TestCanonicalAliasesPreserveReturnedNamesAsDescendantBases(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="one"/><xs:include schemaLocation="two"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	leaf := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	var leafBases []string
	resolver := source.Resolver(func(base, location string) (source.Source, error) {
		switch location {
		case "one":
			return source.Bytes("dir/../shared.xsd", []byte(shared)), nil
		case "two":
			return source.Bytes("shared.xsd", []byte(shared)), nil
		case "leaf.xsd":
			leafBases = append(leafBases, base)
			return source.Bytes("leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(root)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	slices.Sort(leafBases)
	if want := []string{"dir/../shared.xsd", "shared.xsd"}; !slices.Equal(leafBases, want) {
		t.Fatalf("resolver descendant bases = %v, want %v", leafBases, want)
	}
}

func TestSameResolvedIdentityRejectsDifferentDescendantIdentities(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	leaf := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	resolverFor := func(suffix string) source.Resolver {
		return func(_, location string) (source.Source, error) {
			switch location {
			case "shared.xsd":
				return source.Bytes("shared.xsd", []byte(shared)), nil
			case "leaf.xsd":
				return source.Bytes("leaf-"+suffix+".xsd", []byte(leaf)), nil
			default:
				return source.Source{}, xsderrors.ErrSchemaNotFound
			}
		}
	}
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(root)).WithResolver(resolverFor("a")),
		source.Bytes("b.xsd", []byte(root)).WithResolver(resolverFor("b")),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "different document identities across resolver contexts") {
		t.Fatalf("Compile() error = %v, want descendant identity conflict", err)
	}
}

func TestResolverMissDoesNotBindTentativeDescendantIdentity(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	leaf := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="leaf"/></xs:schema>`
	resolverFor := func(missingLeaf bool) source.Resolver {
		return func(_, location string) (source.Source, error) {
			switch location {
			case "shared.xsd":
				return source.Bytes("shared.xsd", []byte(shared)), nil
			case "leaf.xsd":
				if missingLeaf {
					return source.Source{}, xsderrors.ErrSchemaNotFound
				}
				return source.Bytes("catalog/leaf.xsd", []byte(leaf)), nil
			default:
				return source.Source{}, errors.New("unexpected location " + location)
			}
		}
	}
	for _, test := range []struct {
		name         string
		firstMissing bool
	}{
		{name: "miss then success", firstMissing: true},
		{name: "success then miss", firstMissing: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			engine, err := schema.Compile(schema.Options{}, []source.Source{
				source.Bytes("a.xsd", []byte(root)).WithResolver(resolverFor(test.firstMissing)),
				source.Bytes("b.xsd", []byte(root)).WithResolver(resolverFor(!test.firstMissing)),
			})

			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			mustValidate(t, engine, `<leaf/>`)
		})
	}
}

func TestLateLoadedGenericReferenceContributesTargetContext(t *testing.T) {
	rootA := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	rootB := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"><xs:include schemaLocation="alias.xsd"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="item"/></xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "alias.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("shared.xsd", []byte(shared)), nil
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(rootA)),
		source.Bytes("b.xsd", []byte(rootB)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<item xmlns="urn:a"/>`)
	mustValidate(t, engine, `<item xmlns="urn:b"/>`)
}

func TestLateLoadedGenericReferenceValidatesTargetNamespace(t *testing.T) {
	rootA := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	rootB := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"><xs:include schemaLocation="alias.xsd"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"/>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "alias.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("shared.xsd", []byte(shared)), nil
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(rootA)),
		source.Bytes("b.xsd", []byte(rootB)).WithResolver(resolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "included schema targetNamespace does not match including schema") {
		t.Fatalf("Compile() error = %v, want late include target mismatch", err)
	}
}

func TestLateLoadedGenericCandidateConflictsWithSuccessfulBinding(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	shared := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	leaf := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	resolverA := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "shared.xsd":
			return source.Bytes("shared.xsd", []byte(shared)), nil
		case "leaf.xsd":
			return source.Bytes("catalog/leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	resolverB := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "shared.xsd":
			return source.Bytes("shared.xsd", []byte(shared)), nil
		case "leaf.xsd":
			return source.Source{}, xsderrors.ErrSchemaNotFound
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	triggerRoot := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="trigger.xsd"/></xs:schema>`
	trigger := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="alias.xsd"/></xs:schema>`
	resolverC := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "trigger.xsd":
			return source.Bytes("trigger.xsd", []byte(trigger)), nil
		case "alias.xsd":
			return source.Bytes("leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(root)).WithResolver(resolverA),
		source.Bytes("b.xsd", []byte(root)).WithResolver(resolverB),
		source.Bytes("c.xsd", []byte(triggerRoot)).WithResolver(resolverC),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "different document identities across resolver contexts") {
		t.Fatalf("Compile() error = %v, want late identity conflict", err)
	}
}

func TestSchemaLoaderCanonicalizesURIIdentityComponents(t *testing.T) {
	xsdText := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)
	for _, names := range [][2]string{
		{"https://example.test/schema.xsd?q=~", "https://example.test/schema.xsd?q=%7e"},
		{"urn:item~", "urn:item%7E"},
		{"urn:a b", "urn:a%20b"},
		{"https://example.test/schema.xsd#~", "https://example.test/schema.xsd#%7e"},
	} {
		if _, err := schema.Compile(schema.Options{}, []source.Source{
			source.Bytes(names[0], xsdText),
			source.Bytes(names[1], xsdText),
		}); err != nil {
			t.Errorf("Compile(%q, %q) error = %v", names[0], names[1], err)
		}
	}
}

func TestSchemaLoaderRejectsConflictingURIIdentityAliases(t *testing.T) {
	first := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="first"/></xs:schema>`)
	second := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="second"/></xs:schema>`)
	for _, names := range [][2]string{
		{"https://example.test/schema.xsd?q=~", "https://example.test/schema.xsd?q=%7e"},
		{"urn:a b", "urn:a%20b"},
	} {
		_, err := schema.Compile(schema.Options{}, []source.Source{
			source.Bytes(names[0], first),
			source.Bytes(names[1], second),
		})

		expectCode(t, err, xsderrors.CodeSchemaReference)
		if !strings.Contains(err.Error(), "schema source identity resolves to different document content") {
			t.Errorf("Compile(%q, %q) error = %v, want identity-content conflict", names[0], names[1], err)
		}
	}
}

func TestSchemaLoaderKeepsEmptyAuthorityIdentityDistinct(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("foo:", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:no-authority"/>`)),
		source.Bytes("foo://", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:empty-authority"/>`)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

func TestSchemaLoaderRejectsConflictingCanonicalSource(t *testing.T) {
	first := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="first"/></xs:schema>`
	second := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="second"/></xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("dir/../schema.xsd", []byte(first)),
		source.Bytes("schema.xsd", []byte(second)),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "schema source identity resolves to different document content") {
		t.Fatalf("Compile() error = %v, want identity content conflict", err)
	}
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Path() != "schema.xsd" {
		t.Fatalf("Compile() error path = %#v, want second source schema.xsd", err)
	}
}

func TestCachedSchemaIdentityRetainsResolverContext(t *testing.T) {
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const shared = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	const leaf = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="leaf"/></xs:schema>`

	resolverA := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "shared.xsd":
			return source.Bytes("shared.xsd", []byte(shared)), nil
		case "leaf.xsd":
			return source.Bytes("leaf-a.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	var resolverBCalls []string
	resolverB := source.Resolver(func(_, location string) (source.Source, error) {
		resolverBCalls = append(resolverBCalls, location)
		switch location {
		case "shared.xsd":
			return source.Opener("shared.xsd", func() (io.ReadCloser, error) { return nil, os.ErrNotExist }), nil
		case "leaf.xsd":
			return source.Bytes("leaf-b.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(root)).WithResolver(resolverA),
		source.Bytes("b.xsd", []byte(root)).WithResolver(resolverB),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !slices.Contains(resolverBCalls, "leaf.xsd") {
		t.Fatalf("resolver B calls = %v, want cached document descendant", resolverBCalls)
	}
	if !strings.Contains(err.Error(), "different document identities across resolver contexts") {
		t.Fatalf("Compile() error = %v, want descendant identity conflict", err)
	}
}

func TestCachedSchemaIdentityResolverContextCountsReferences(t *testing.T) {
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="shared.xsd"/></xs:schema>`
	const shared = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf.xsd"/></xs:schema>`
	const leaf = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`
	resolver := func(missingShared bool) source.Resolver {
		return func(_, location string) (source.Source, error) {
			switch location {
			case "shared.xsd":
				if missingShared {
					return source.Opener("shared.xsd", func() (io.ReadCloser, error) { return nil, os.ErrNotExist }), nil
				}
				return source.Bytes("shared.xsd", []byte(shared)), nil
			case "leaf.xsd":
				return source.Bytes("leaf.xsd", []byte(leaf)), nil
			default:
				return source.Source{}, errors.New("unexpected location " + location)
			}
		}
	}
	sources := func() []source.Source {
		return []source.Source{
			source.Bytes("a.xsd", []byte(root)).WithResolver(resolver(false)),
			source.Bytes("b.xsd", []byte(root)).WithResolver(resolver(true)),
		}
	}
	if _, err := schema.Compile(schema.Options{MaxSchemaReferences: 4}, sources()); err != nil {
		t.Fatalf("Compile(exact references) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSchemaReferences: 3}, sources())
	expectCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSchemaLoaderMatchesCanonicalURLIdentity(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="%74ypes.xsd"/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="canonical"/></xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("https://EXAMPLE.test/main.xsd", []byte(root)),
		source.Bytes("https://example.test/types.xsd", []byte(child)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<canonical/>`)
}

func TestFileSourceResolvesFromPathContainingURIDelimiters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "schemas#revision?one")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="local"/></xs:schema>`
	if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(child), 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<local/>`)
}

func TestIncludeOpensTheLocalFileItsNormalFormNames(t *testing.T) {
	dir := t.TempDir()
	dirURI := "file://" + filepath.ToSlash(dir)
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="included"><xs:restriction base="xs:int"/></xs:simpleType></xs:schema>`
	if err := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(child), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, xmlBase, location string }{
		{name: "file URI", location: dirURI + "/x%2Fy/../child.xsd"},
		{name: "relative reference", location: "a%2Fb/../child.xsd"},
		{name: "relative reference with an escaped NUL", location: "%00/../child.xsd"},
		{name: "relative reference under a file URI base", xmlBase: dirURI + "/", location: "a%2Fb/../child.xsd"},
		{name: "relative reference under a file URI base in another spelling", xmlBase: dirURI + "/x%2Fy/../", location: "a%2Fb/../child.xsd"},
		{name: "relative reference under a relative base", xmlBase: "x%2Fy/../", location: "a%2Fb/../child.xsd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rootPath := filepath.Join(dir, strings.ReplaceAll(tt.name, " ", "-")+".xsd")
			base := ""
			if tt.xmlBase != "" {
				base = ` xml:base="` + tt.xmlBase + `"`
			}
			root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"` + base + `><xs:include schemaLocation="` + tt.location + `"/><xs:element name="root" type="included"/></xs:schema>`
			if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
				t.Fatal(err)
			}
			engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			mustValidate(t, engine, `<root>1</root>`)
		})
	}
}

func TestIncludeUnderAnXMLBaseThatIsNoLocalFileOpensTheFileItNamesBesideTheFileURI(t *testing.T) {
	dir := t.TempDir()
	for path, maxInclusive := range map[string]string{
		"child.xsd": "1", "s/child.xsd": "2", "s/a/child.xsd": "3", "s/%2e%2e/child.xsd": "4", "s/x%2Fy/child.xsd": "5",
	} {
		path = filepath.Join(dir, filepath.FromSlash(path))
		child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="t"><xs:restriction base="xs:int"><xs:maxInclusive value="` + maxInclusive + `"/></xs:restriction></xs:simpleType></xs:schema>`
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(child), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name, xmlBase, location string
		maxInclusive            int
	}{
		{name: "query after an empty segment a parent segment removes", xmlBase: "a//../?q", location: "child.xsd", maxInclusive: 3},
		{name: "query after an escaped parent segment", xmlBase: "%2e%2e/?q", location: "child.xsd", maxInclusive: 1},
		{name: "query after a directory the location leaves", xmlBase: "a/?q", location: "../child.xsd", maxInclusive: 2},
		{name: "escaped separator the location leaves", xmlBase: "x%2Fy/", location: "../child.xsd", maxInclusive: 2},
		{name: "escaped separator the location stays under", xmlBase: "x%2Fy/", location: "child.xsd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rootPath := filepath.Join(dir, "s", strings.ReplaceAll(tt.name, " ", "-")+".xsd")
			root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include xml:base="` + tt.xmlBase + `" schemaLocation="` + tt.location + `"/><xs:element name="root" type="t"/></xs:schema>`
			if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
				t.Fatal(err)
			}
			engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if tt.maxInclusive == 0 {
				mustNotValidate(t, engine, "<root>1</root>", xsderrors.CodeValidationElement)
				return
			}
			mustValidate(t, engine, fmt.Sprintf("<root>%d</root>", tt.maxInclusive))
			mustNotValidate(t, engine, fmt.Sprintf("<root>%d</root>", tt.maxInclusive+1), xsderrors.CodeValidationFacet)
		})
	}
}

func TestFileSourceResolvesFromRelativePathContainingColon(t *testing.T) {
	//nolint:usetesting // The path must be relative to the package working directory.
	dir, err := os.MkdirTemp(".", "schema:relative-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			t.Errorf("RemoveAll(%q) error = %v", dir, removeErr)
		}
	})
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="relative"/></xs:schema>`
	if writeErr := os.WriteFile(rootPath, []byte(root), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(child), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<relative/>`)
}

func TestEmptyIncludeLocationResolvesCurrentDocument(t *testing.T) {
	xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="   "/><xs:element name="root"/></xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<root/>`)
}

func TestEmptyIncludeLocationResolvesXMLBaseWithFileSource(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include xml:base="child.xsd" schemaLocation=""/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="from-child"/></xs:schema>`
	if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(child), 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.File(rootPath)})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<from-child/>`)
}

func TestQueryOnlyXMLBaseKeepsTheBasePathInTheGenericIdentity(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test" xml:base="?y"><xs:include schemaLocation=""/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="from-child"/></xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("http://a/b/c/d;p?q", []byte(root)),
		source.Bytes("http://a/b/c/d;p?y", []byte(child)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<t:from-child xmlns:t="urn:test"/>`)
}

func TestFileSourceResolverMissFallsBackToLocalInclude(t *testing.T) {
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="child.xsd"/></xs:schema>`
	child := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="from-child"/></xs:schema>`
	if err := os.WriteFile(rootPath, []byte(root), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.xsd"), []byte(child), 0o600); err != nil {
		t.Fatal(err)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.File(rootPath).WithResolver(func(_, _ string) (source.Source, error) {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<from-child/>`)
}

func TestSchemaLoaderResolvesBreadthFirst(t *testing.T) {
	var calls []string
	documents := map[string]string{
		"a.xsd":      `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf-a.xsd"/></xs:schema>`,
		"b.xsd":      `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="leaf-b.xsd"/></xs:schema>`,
		"leaf-a.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`,
		"leaf-b.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`,
	}
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		calls = append(calls, location)
		schema, ok := documents[location]
		if !ok {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes(location, []byte(schema)), nil
	})
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="a.xsd"/><xs:include schemaLocation="b.xsd"/></xs:schema>`
	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(resolver)}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	want := []string{"a.xsd", "b.xsd", "leaf-a.xsd", "leaf-b.xsd"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("resolver calls = %v, want %v", calls, want)
	}
}

func TestResolvedSourceNameAndResolverErrorsRemainStructured(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="child.xsd"/>
</xs:schema>`
	tests := []struct {
		name     string
		resolver source.Resolver
		category xsderrors.Category
		message  string
	}{
		{
			name: "resolver error",
			resolver: func(_, _ string) (source.Source, error) {
				return source.Source{}, errors.New("resolver failed")
			},
			category: xsderrors.CategorySchema,
			message:  `resolve schema "child.xsd"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(tt.resolver)})
			expectCategoryCode(t, err, tt.category, xsderrors.CodeSchemaRead)
			xerr, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || xerr.Path() != "root.xsd" || xerr.Line() != 2 || xerr.Column() == 0 {
				t.Fatalf("Compile() error = %#v, want root.xsd:2 with a column", err)
			}
			if !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("Compile() error = %v, want message containing %q", err, tt.message)
			}
		})
	}
}

func TestResolverFailureCarryingAnInternalDiagnosticIsAReadFailure(t *testing.T) {
	root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="child.xsd"/>
</xs:schema>`
	diagnostic := xsderrors.InternalInvariant("inner operation broke", nil)
	tests := []struct {
		name   string
		failed error
	}{
		{name: "wrapped", failed: fmt.Errorf("catalog: %w", diagnostic)},
		{name: "returned as it is", failed: diagnostic},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolver := source.Resolver(func(_, _ string) (source.Source, error) {
				return source.Source{}, tt.failed
			})
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("root.xsd", []byte(root)).WithResolver(resolver)})
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaRead)
			xerr, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || xerr.Path() != "root.xsd" || xerr.Line() != 2 {
				t.Fatalf("Compile() error = %#v, want root.xsd:2", err)
			}
			if !errors.Is(xerr.Cause(), tt.failed) {
				t.Fatalf("Compile() error cause = %#v, want the resolver's error %#v", xerr.Cause(), tt.failed)
			}
		})
	}
}

func TestSchemaReferenceErrorsFollowSourceNameOrder(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("b/../a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include/></xs:schema>`)),
		source.Bytes("a/../b.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:import namespace=""/></xs:schema>`)),
	})

	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)
}

func TestLocalReferenceErrorsPrecedeResolvedEdgeErrors(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:import namespace="urn:a"/></xs:schema>`)),
		source.Bytes("z.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:z"><xs:include schemaLocation="child.xsd"/></xs:schema>`)),
		source.Bytes("child.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:child"/>`)),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "import namespace cannot match enclosing schema targetNamespace") {
		t.Fatalf("Compile() error = %v, want local import error", err)
	}
}

func TestChameleonIncludesCloneTransitivelyForMultipleTargets(t *testing.T) {
	const common = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="leaf.xsd"/>
  <xs:element name="common" type="xs:string"/>
</xs:schema>`
	const leaf = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="leaf" type="xs:string"/>
</xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "common.xsd":
			return source.Bytes("common.xsd", []byte(common)), nil
		case "leaf.xsd":
			return source.Bytes("leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	root := func(target string) source.Source {
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `">
  <xs:include schemaLocation="common.xsd"/>
</xs:schema>`
		return source.Bytes(strings.TrimPrefix(target, "urn:")+".xsd", []byte(xsdText)).WithResolver(resolver)
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{root("urn:b"), root("urn:a")})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	for _, doc := range []string{
		`<common xmlns="urn:a">a</common>`,
		`<leaf xmlns="urn:a">a</leaf>`,
		`<common xmlns="urn:b">b</common>`,
		`<leaf xmlns="urn:b">b</leaf>`,
	} {
		mustValidate(t, engine, doc)
	}
	mustNotValidate(t, engine, `<common/>`, xsderrors.CodeValidationRoot)
	mustNotValidate(t, engine, `<leaf/>`, xsderrors.CodeValidationRoot)
}

func TestChameleonIncludesInstantiateAbsentAndNonEmptyTargetsTransitively(t *testing.T) {
	const common = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="leaf.xsd"/>
  <xs:element name="common" type="xs:string"/>
</xs:schema>`
	const leaf = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="leaf" type="xs:string"/>
</xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		switch location {
		case "common.xsd":
			return source.Bytes("common.xsd", []byte(common)), nil
		case "leaf.xsd":
			return source.Bytes("leaf.xsd", []byte(leaf)), nil
		default:
			return source.Source{}, errors.New("unexpected location " + location)
		}
	})
	root := func(name, target string) source.Source {
		targetAttribute := ""
		if target != "" {
			targetAttribute = ` targetNamespace="` + target + `"`
		}
		xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"` + targetAttribute + `>
  <xs:include schemaLocation="common.xsd"/>
</xs:schema>`
		return source.Bytes(name, []byte(xsdText)).WithResolver(resolver)
	}
	for _, tt := range []struct {
		name       string
		absentName string
		namedName  string
	}{
		{name: "absent target assigned first", absentName: "a-absent.xsd", namedName: "z-named.xsd"},
		{name: "non-empty target assigned first", absentName: "z-absent.xsd", namedName: "a-named.xsd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			engine, err := schema.Compile(schema.Options{}, []source.Source{
				root(tt.absentName, ""),
				root(tt.namedName, "urn:test"),
			})

			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			for _, doc := range []string{
				`<common>absent</common>`,
				`<leaf>absent</leaf>`,
				`<common xmlns="urn:test">named</common>`,
				`<leaf xmlns="urn:test">named</leaf>`,
			} {
				mustValidate(t, engine, doc)
			}
		})
	}
}

func TestExplicitChameleonSourceRetainsAbsentTargetContext(t *testing.T) {
	const common = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="shared" type="xs:string"/>
</xs:schema>`
	const named = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:named">
  <xs:include schemaLocation="common.xsd"/>
</xs:schema>`
	sources := func() []source.Source {
		return []source.Source{
			source.Bytes("common.xsd", []byte(common)),
			source.Bytes("named.xsd", []byte(named)),
		}
	}
	engine, err := schema.Compile(schema.Options{MaxSchemaTargetContexts: 3}, sources())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<shared>absent</shared>`)
	mustValidate(t, engine, `<shared xmlns="urn:named">named</shared>`)

	_, err = schema.Compile(schema.Options{MaxSchemaTargetContexts: 2}, sources())
	expectCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestImportedAbsentTargetChecksTransitiveIncludeTarget(t *testing.T) {
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:root">
  <xs:import schemaLocation="child.xsd"/>
</xs:schema>`
	const child = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="foreign.xsd"/>
</xs:schema>`
	const foreign = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:foreign"/>`
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(root)),
		source.Bytes("child.xsd", []byte(child)),
		source.Bytes("foreign.xsd", []byte(foreign)),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	if !strings.Contains(err.Error(), "included schema targetNamespace does not match including schema") {
		t.Fatalf("Compile() error = %v, want include target mismatch", err)
	}
}

func TestResolverImportAndNamedIncludeInstantiateSharedChameleonTransitively(t *testing.T) {
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:named">
  <xs:import schemaLocation="imported.xsd"/>
  <xs:include schemaLocation="shared.xsd"/>
</xs:schema>`
	documents := map[string]string{
		"imported.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="middle.xsd"/>
</xs:schema>`,
		"middle.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="shared.xsd"/>
</xs:schema>`,
		"shared.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="shared" type="xs:string"/>
</xs:schema>`,
	}
	var resolver source.Resolver
	resolver = func(_, location string) (source.Source, error) {
		schema, ok := documents[location]
		if !ok {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes(location, []byte(schema)).WithResolver(resolver), nil
	}
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("root.xsd", []byte(root)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<shared>absent</shared>`)
	mustValidate(t, engine, `<shared xmlns="urn:named">named</shared>`)
}

func TestAbsentTargetIncludeCycleEstablishesRootContext(t *testing.T) {
	const a = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="b.xsd"/>
  <xs:element name="a" type="xs:string"/>
</xs:schema>`
	const b = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="a.xsd"/>
  <xs:element name="b" type="xs:string"/>
</xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("a.xsd", []byte(a)),
		source.Bytes("b.xsd", []byte(b)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<a>one</a>`)
	mustValidate(t, engine, `<b>two</b>`)
}

func TestIdenticalSchemasResolveSourceRelativeIncludesIndependently(t *testing.T) {
	const main = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test">
  <xs:include schemaLocation="common.xsd"/>
</xs:schema>`
	resolver := source.Resolver(func(base, location string) (source.Source, error) {
		if location != "common.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		switch base {
		case "a/main.xsd":
			return source.Bytes("a/common.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="a"/>
</xs:schema>`)), nil
		case "b/main.xsd":
			return source.Bytes("b/common.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="b"/>
</xs:schema>`)), nil
		default:
			return source.Source{}, errors.New("unexpected base " + base)
		}
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("b/main.xsd", []byte(main)).WithResolver(resolver),
		source.Bytes("a/main.xsd", []byte(main)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}

	mustValidate(t, engine, `<t:a xmlns:t="urn:test"/>`)
	mustValidate(t, engine, `<t:b xmlns:t="urn:test"/>`)
}

func TestSameLocationIncludedTwiceIsOneDocument(t *testing.T) {
	resolver := source.Resolver(func(base, location string) (source.Source, error) {
		if location != "common.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		return source.Bytes("common.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="shared"/>
</xs:schema>`)), nil
	})
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("one.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test">
  <xs:include schemaLocation="common.xsd"/>
  <xs:element name="one"/>
</xs:schema>`)).WithResolver(resolver),
		source.Bytes("two.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test">
  <xs:include schemaLocation="common.xsd"/>
  <xs:element name="two"/>
</xs:schema>`)).WithResolver(resolver),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<t:shared xmlns:t="urn:test"/>`)
}

// Structures 1.1 §4.2.3: distinct resolved locations are distinct schema
// documents, so byte-identical copies declare duplicate global components
// (sch-props-correct.2).
func TestByteIdenticalSchemasAtDistinctLocationsConflict(t *testing.T) {
	const identity = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="code" type="xs:string" use="required"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
    <xs:key name="itemCode">
      <xs:selector xpath="item"/>
      <xs:field xpath="@code"/>
    </xs:key>
  </xs:element>
</xs:schema>`
	const includer = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test">
  <xs:include schemaLocation="common.xsd"/>
</xs:schema>`
	includes := source.Resolver(func(base, location string) (source.Source, error) {
		if location != "common.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		dir, _, _ := strings.Cut(base, "/")
		return source.Bytes(dir+"/common.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="dup"/>
</xs:schema>`)), nil
	})
	for _, test := range []struct {
		name    string
		sources []source.Source
	}{
		{
			name: "no-target roots",
			sources: []source.Source{
				source.Bytes("b/schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)),
				source.Bytes("a/schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)),
			},
		},
		{
			name: "target roots with identity constraints",
			sources: []source.Source{
				source.Bytes("b/schema.xsd", []byte(identity)),
				source.Bytes("a/schema.xsd", []byte(identity)),
			},
		},
		{
			name: "source-relative chameleon includes",
			sources: []source.Source{
				source.Bytes("b/main.xsd", []byte(includer)).WithResolver(includes),
				source.Bytes("a/main.xsd", []byte(includer)).WithResolver(includes),
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := schema.Compile(schema.Options{}, test.sources)
			expectCode(t, err, xsderrors.CodeSchemaDuplicate)
		})
	}
}

func TestIPv6ZoneCaseKeepsSourceIdentitiesDistinct(t *testing.T) {
	engine, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("http://[fe80::1%25ZoneA]/schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a"><xs:element name="a"/></xs:schema>`)),
		source.Bytes("http://[fe80::1%25zonea]/schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:b"><xs:element name="b"/></xs:schema>`)),
	})

	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<a:a xmlns:a="urn:a"/>`)
	mustValidate(t, engine, `<b:b xmlns:b="urn:b"/>`)
}

func TestByteIdenticalSameTargetDuplicateKeepsImportGraphValidation(t *testing.T) {
	const main = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:main">
  <xs:import namespace="urn:dep" schemaLocation="dep.xsd"/>
</xs:schema>`
	resolver := source.Resolver(func(base, location string) (source.Source, error) {
		if location != "dep.xsd" {
			return source.Source{}, errors.New("unexpected location " + location)
		}
		switch base {
		case "a/main.xsd":
			return source.Bytes("a/dep.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:dep"/>`)), nil
		case "b/main.xsd":
			return source.Bytes("b/dep.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:wrong"/>`)), nil
		default:
			return source.Source{}, errors.New("unexpected base " + base)
		}
	})
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("b/main.xsd", []byte(main)).WithResolver(resolver),
		source.Bytes("a/main.xsd", []byte(main)).WithResolver(resolver),
	})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func expectSchemaCompileLine(t *testing.T, err error, line int) {
	t.Helper()
	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error type = %T, want *xsderrors.Error", err)
	}
	if x.Category() != xsderrors.CategorySchema {
		t.Fatalf("error category = %s, want %s", x.Category(), xsderrors.CategorySchema)
	}
	if x.Line() != line || x.Column() == 0 {
		t.Fatalf("error location = %d:%d, want line %d and non-zero column", x.Line(), x.Column(), line)
	}
}

func lineOf(s, needle string) int {
	before, _, ok := strings.Cut(s, needle)
	if !ok {
		return 0
	}
	return strings.Count(before, "\n") + 1
}

func TestInvalidSchemaContentOrdering(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="bad">
    <xs:attribute name="a"/>
    <xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="bad">
    <xs:attribute name="a"/>
    <xs:complexType/>
  </xs:element>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="bad">
    <xs:attribute name="a"/>
    <xs:annotation/>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="bad"><xs:complexType name="localName"/></xs:element>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="bad" block="substitution"/>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base"><xs:sequence><xs:element name="a"/></xs:sequence></xs:complexType>
  <xs:complexType name="bad"><xs:complexContent mixed="true"><xs:extension base="base"/></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base"/>
  <xs:complexType name="bad"><xs:complexContent><xs:extension base="base"/><xs:annotation/></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base"/>
  <xs:complexType name="bad"><xs:complexContent><xs:restriction base="base"><xs:sequence/><xs:choice/></xs:restriction></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base"><xs:sequence><xs:element name="a"/></xs:sequence></xs:complexType>
  <xs:complexType name="bad"><xs:complexContent><xs:extension base="base"><xs:all><xs:element name="b"/></xs:all></xs:extension></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestInvalidAnnotationStructureIsSchemaError(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation><xs:annotation/></xs:annotation>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:annotation/>
    <xs:annotation/>
  </xs:element>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation foo="bar"/>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation><xs:documentation xml:lang=" "/></xs:annotation>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attributeGroup name="g">
    <xs:attribute name="a"/>
    <xs:annotation/>
  </xs:attributeGroup>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestComplexContentCannotDeriveFromItself(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="bad"><xs:complexContent><xs:extension base="bad"><xs:sequence><xs:element name="child"/></xs:sequence></xs:extension></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestSimpleTypeCannotRestrictAnySimpleType(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="bad"><xs:restriction base="xs:anySimpleType"/></xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestSimpleAndComplexTypesShareNames(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="dup"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:complexType name="dup"/>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaDuplicate)
}

func TestAnonymousComplexDerivationWaitsForCompilingBase(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="Base"/>
  <xs:complexType name="Base">
    <xs:sequence>
      <xs:element name="child" minOccurs="0">
        <xs:complexType>
          <xs:complexContent>
            <xs:extension base="Base">
              <xs:sequence>
                <xs:element name="leaf" type="xs:string"/>
              </xs:sequence>
            </xs:extension>
          </xs:complexContent>
        </xs:complexType>
      </xs:element>
    </xs:sequence>
  </xs:complexType>
</xs:schema>`)

	mustValidate(t, engine, `<root><child><child><leaf>x</leaf></child><leaf>x</leaf></child></root>`)
}

func TestSubstitutionImplicitTypeInheritanceWaitsForCompleteHead(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head">
    <xs:complexType>
      <xs:sequence>
        <xs:element ref="member" minOccurs="0"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
  <xs:element name="member" substitutionGroup="head"/>
</xs:schema>`)

	mustValidate(t, engine, `<head><member/></head>`)
}

func TestSubstitutionInheritedTypeReplaysValueConstraint(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head" type="xs:int"/>
  <xs:element name="member" substitutionGroup="head" default="not-int"/>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaFacet)
}

func TestDuplicateSingleValueFacetRejectedPerRestrictionStep(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="bad">
    <xs:restriction base="xs:string">
      <xs:minLength value="1"/>
      <xs:minLength value="2"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaFacet)
}

func TestRepeatedPatternAndEnumerationFacetsRemainLegal(t *testing.T) {
	mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="code">
    <xs:restriction base="xs:string">
      <xs:pattern value="A"/>
      <xs:pattern value="B"/>
      <xs:enumeration value="A"/>
      <xs:enumeration value="B"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="root" type="code"/>
</xs:schema>`)
}

func TestValidationComparesRawLexicalElementNames(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
           targetNamespace="urn:test"
           xmlns:tns="urn:test">
  <xs:element name="root">
    <xs:complexType/>
  </xs:element>
</xs:schema>`)

	err := validateWithRuntime(engine, `<p:root xmlns:p="urn:test" xmlns:q="urn:test"></q:root>`)
	expectCode(t, err, xsderrors.CodeValidationXML)
	if !strings.Contains(err.Error(), `end element "q:root" does not match start element "p:root"`) {
		t.Fatalf("Validate() error = %v, want raw lexical mismatch", err)
	}

	err = validateWithRuntime(engine, `<p:root xmlns:p="urn:test"></q:root>`)
	expectCode(t, err, xsderrors.CodeValidationXML)
	if !strings.Contains(err.Error(), `unbound namespace prefix "q"`) {
		t.Fatalf("Validate() error = %v, want namespace resolution error", err)
	}
}

func TestMissingElementTypeInvalidatesOnlyThatElement(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="good" type="xs:int"/>
  <xs:element name="bad" type="absent"/>
	</xs:schema>`)
	mustValidate(t, engine, `<good>1</good>`)
	mustNotValidate(t, engine, `<bad>1</bad>`, xsderrors.CodeValidationElement)
}

func TestUnionMissingMemberInvalidatesOnlyAffectedType(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badUnion"><xs:union memberTypes="absent xs:int"/></xs:simpleType>
  <xs:element name="bad" type="badUnion"/>
  <xs:element name="good" type="xs:int"/>
</xs:schema>`)
	mustValidate(t, engine, `<good>1</good>`)
	mustNotValidate(t, engine, `<bad>1</bad>`, xsderrors.CodeValidationElement)
}

func TestUnionRejectsMissingSchemaNamespaceMember(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="bad"><xs:union memberTypes="xs:absent"/></xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
	expectSchemaCompileLine(t, err, 3)
}

func TestUnionPreservesConstrainedUnionMembers(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="baseUnion"><xs:union memberTypes="xs:int"/></xs:simpleType>
  <xs:simpleType name="constrainedUnion">
    <xs:restriction base="baseUnion"><xs:enumeration value="1"/></xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="namedOuter"><xs:union memberTypes="constrainedUnion"/></xs:simpleType>
  <xs:simpleType name="anonymousOuter"><xs:union>
    <xs:simpleType><xs:restriction base="baseUnion"><xs:enumeration value="1"/></xs:restriction></xs:simpleType>
  </xs:union></xs:simpleType>
  <xs:element name="named" type="namedOuter"/>
  <xs:element name="anonymous" type="anonymousOuter"/>
</xs:schema>`)
	mustValidate(t, engine, `<named>1</named>`)
	mustValidate(t, engine, `<anonymous>1</anonymous>`)
	mustNotValidate(t, engine, `<named>2</named>`, xsderrors.CodeValidationFacet)
	mustNotValidate(t, engine, `<anonymous>2</anonymous>`, xsderrors.CodeValidationFacet)
}

func TestUnionCanonicalizesRepeatedFlattenedMembers(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="inner"><xs:union memberTypes="xs:int xs:string xs:int"/></xs:simpleType>
  <xs:simpleType name="outer"><xs:union memberTypes="inner inner xs:boolean inner"/></xs:simpleType>
  <xs:element name="value" type="outer"/>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	outer := simpleBuildTypeIDByName(t, build, "outer")
	derivation, ok, err := build.SimpleTypeDerivation(outer)
	if err != nil || !ok {
		t.Fatalf("SimpleTypeDerivation(outer) = %v, %v; want a completed derivation", ok, err)
	}
	if got := len(derivation.Union); got != 3 {
		t.Fatalf("outer flattened members = %d, want 3 unique members", got)
	}
	var names []string
	for _, member := range derivation.Union {
		names = append(names, build.Names.Format(build.SimpleTypes[member].Name))
	}
	want := []string{
		`"{http://www.w3.org/2001/XMLSchema}int"`,
		`"{http://www.w3.org/2001/XMLSchema}string"`,
		`"{http://www.w3.org/2001/XMLSchema}boolean"`,
	}
	if !slices.Equal(names, want) {
		t.Fatalf("outer flattened member order = %v, want %v", names, want)
	}
	engine := mustCompile(t, xsdText)
	mustValidate(t, engine, `<value>1</value>`)
	mustValidate(t, engine, `<value>true</value>`)
}

func TestSimpleUnionMemberEntryLimit(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="u0"><xs:union memberTypes="xs:int"/></xs:simpleType>
  <xs:simpleType name="u1"><xs:union memberTypes="u0 xs:string"/></xs:simpleType>
  <xs:simpleType name="u2"><xs:union memberTypes="u1 xs:boolean"/></xs:simpleType>
</xs:schema>`
	sourceFor := func() []source.Source { return []source.Source{source.Bytes("schema.xsd", []byte(xsdText))} }
	if _, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: 6}, sourceFor()); err != nil {
		t.Fatalf("Compile(exact union member entries) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: 5}, sourceFor())
	expectCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestSimpleUnionMemberEntryLimitCountsAMemberOnceAcrossUnionsCompiledInsideAUnion(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="outer">
    <xs:union memberTypes="xs:int later xs:int xs:string">
      <xs:simpleType><xs:union memberTypes="xs:string xs:boolean xs:int"/></xs:simpleType>
    </xs:union>
  </xs:simpleType>
  <xs:simpleType name="later"><xs:union memberTypes="xs:string xs:int xs:date"/></xs:simpleType>
  <xs:simpleType name="after"><xs:union memberTypes="xs:int xs:string xs:date xs:boolean"/></xs:simpleType>
</xs:schema>`
	sourceFor := func() []source.Source { return []source.Source{source.Bytes("schema.xsd", []byte(xsdText))} }
	const entries = 3 + 3 + 4 + 4
	if _, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: entries}, sourceFor()); err != nil {
		t.Fatalf("Compile(exact union member entries) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: entries - 1}, sourceFor())
	expectCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestUnionResolvesEveryMemberBeforeItCountsOne(t *testing.T) {
	tests := []struct {
		name   string
		union  string
		code   xsderrors.Code
		line   int
		column int
	}{
		{
			name:  "a later member that names no type is reported before the limit",
			union: `<xs:union memberTypes="xs:int xs:string xs:nosuch"/>`,
			code:  xsderrors.CodeSchemaReference, line: 2, column: 25,
		},
		{
			name: "a union compiled for a later member is counted first",
			union: `<xs:union memberTypes="xs:int xs:string">
<xs:simpleType><xs:restriction><xs:simpleType><xs:union memberTypes="xs:date xs:time"/></xs:simpleType><xs:pattern value="1"/></xs:restriction></xs:simpleType>
</xs:union>`,
			code: xsderrors.CodeSchemaLimit, line: 3, column: 47,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:simpleType name="u">` + test.union + `</xs:simpleType></xs:schema>`
			_, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: 1}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
			var diagnostic *xsderrors.Error
			if !errors.As(err, &diagnostic) {
				t.Fatalf("Compile() error = %v, want a diagnostic", err)
			}
			if diagnostic.Code() != test.code || diagnostic.Line() != test.line || diagnostic.Column() != test.column {
				t.Fatalf("Compile() error = %v, want %s at %d:%d", err, test.code, test.line, test.column)
			}
		})
	}
}

func TestSimpleUnionMemberEntryLimitCountsNoRestrictionOfAUnion(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="u"><xs:union memberTypes="xs:int xs:string"/></xs:simpleType>
  <xs:simpleType name="r1"><xs:restriction base="u"/></xs:simpleType>
  <xs:simpleType name="r2"><xs:restriction base="r1"><xs:pattern value="1"/></xs:restriction></xs:simpleType>
</xs:schema>`
	sourceFor := func() []source.Source { return []source.Source{source.Bytes("schema.xsd", []byte(xsdText))} }
	if _, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: 2}, sourceFor()); err != nil {
		t.Fatalf("Compile(the union's member entries) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: 1}, sourceFor())
	expectCode(t, err, xsderrors.CodeSchemaLimit)
}

func TestUnionHoldsTheMembersOfARestrictedUnionOnce(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="u"><xs:union memberTypes="xs:int xs:date"/></xs:simpleType>
  <xs:simpleType name="r1"><xs:restriction base="u"/></xs:simpleType>
  <xs:simpleType name="r2"><xs:restriction base="r1"/></xs:simpleType>
  <xs:simpleType name="other"><xs:restriction><xs:simpleType><xs:union memberTypes="xs:time xs:int"/></xs:simpleType></xs:restriction></xs:simpleType>
  <xs:simpleType name="v">
    <xs:union memberTypes="r2 xs:boolean r1 u other">
      <xs:simpleType><xs:restriction base="r2"/></xs:simpleType>
    </xs:union>
  </xs:simpleType>
  <xs:element name="root" type="v"/>
</xs:schema>`
	sourceFor := func() []source.Source { return []source.Source{source.Bytes("schema.xsd", []byte(xsdText))} }
	const entries = 2 + 2 + 4
	if _, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: entries}, sourceFor()); err != nil {
		t.Fatalf("Compile(exact union member entries) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{MaxSimpleUnionMemberEntries: entries - 1}, sourceFor())
	expectCode(t, err, xsderrors.CodeSchemaLimit)

	engine := mustCompile(t, xsdText)
	for _, text := range []string{"1", "2001-02-03", "true", "04:05:06"} {
		mustValidate(t, engine, `<root>`+text+`</root>`)
	}
	mustNotValidate(t, engine, `<root>x</root>`, xsderrors.CodeValidationFacet)
}

func TestRestrictionsOfUnavailableTypesDeferFacetValues(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badUnion"><xs:union memberTypes="absent xs:int"/></xs:simpleType>
  <xs:simpleType name="restrictedUnion"><xs:restriction base="badUnion"><xs:enumeration value="x"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:simpleType name="restrictedList"><xs:restriction base="badList"><xs:enumeration value="x"/></xs:restriction></xs:simpleType>
  <xs:complexType name="badContent"><xs:simpleContent><xs:extension base="badUnion"/></xs:simpleContent></xs:complexType>
  <xs:complexType name="restrictedContent"><xs:simpleContent><xs:restriction base="badContent"><xs:enumeration value="x"/></xs:restriction></xs:simpleContent></xs:complexType>
  <xs:element name="union" type="restrictedUnion"/>
  <xs:element name="list" type="restrictedList"/>
  <xs:element name="content" type="restrictedContent"/>
  <xs:element name="good" type="xs:int"/>
</xs:schema>`)
	mustValidate(t, engine, `<good>1</good>`)
	for _, doc := range []string{`<union>x</union>`, `<list>x</list>`, `<content>x</content>`} {
		mustNotValidate(t, engine, doc, xsderrors.CodeValidationElement)
	}
}

func TestUnavailableRestrictionsRetainDecidableFacetState(t *testing.T) {
	for _, restriction := range []string{
		`<xs:length value="4"/>`,
		`<xs:maxLength value="2"/>`,
	} {
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:simpleType name="base"><xs:restriction base="badList">
    <xs:length value="3" fixed="true"/>
  </xs:restriction></xs:simpleType>
  <xs:simpleType name="derived"><xs:restriction base="base">`+restriction+`</xs:restriction></xs:simpleType>
</xs:schema>`))})

		expectCode(t, err, xsderrors.CodeSchemaFacet)
	}
}

func TestUnavailableSimpleContentRestrictionsRetainDecidableFacetState(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:complexType name="badContent">
    <xs:simpleContent><xs:extension base="badList"/></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="base">
    <xs:simpleContent><xs:restriction base="badContent"><xs:length value="3" fixed="true"/></xs:restriction></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="derived">
    <xs:simpleContent><xs:restriction base="base"><xs:length value="4"/></xs:restriction></xs:simpleContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaFacet)
}

func TestUnavailableRestrictionStillValidatesFacetSyntax(t *testing.T) {
	for _, facet := range []string{
		`<xs:length value="1"/>`,
		`<xs:pattern value="["/>`,
		`<xs:enumeration/>`,
	} {
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="bad"><xs:union memberTypes="absent xs:int"/></xs:simpleType>
  <xs:simpleType name="restricted"><xs:restriction base="bad">`+facet+`</xs:restriction></xs:simpleType>
</xs:schema>`))})

		if err == nil {
			t.Fatalf("Compile() accepted invalid unavailable-base facet %s", facet)
		}
	}
}

func TestMissingSchemaNamespaceTypesInvalidateSchema(t *testing.T) {
	for _, test := range []struct {
		name        string
		declaration string
	}{
		{name: "element", declaration: `<xs:element name="bad" type="xs:absent"/>`},
		{name: "attribute", declaration: `<xs:attribute name="bad" type="xs:absent"/>`},
		{name: "list", declaration: `<xs:simpleType name="bad"><xs:list itemType="xs:absent"/></xs:simpleType>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+test.declaration+`</xs:schema>`))})

			expectCode(t, err, xsderrors.CodeSchemaReference)
			xerr, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || xerr.Path() != "schema.xsd" || xerr.Line() != 2 || xerr.Column() == 0 {
				t.Fatalf("Compile() location = %#v, want schema.xsd:2 with nonzero column", err)
			}
		})
	}
}

func TestMissingListItemTypeInvalidatesAffectedElements(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:complexType name="badComplex"><xs:simpleContent><xs:extension base="badList"/></xs:simpleContent></xs:complexType>
  <xs:element name="bad" type="badList" nillable="true"/>
  <xs:element name="badComplex" type="badComplex"/>
  <xs:element name="good" type="xs:int"/>
</xs:schema>`)
	mustValidate(t, engine, `<good>1</good>`)
	mustNotValidate(t, engine, `<bad>value</bad>`, xsderrors.CodeValidationElement)
	mustNotValidate(t, engine, `<bad xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="true"/>`, xsderrors.CodeValidationElement)
	mustNotValidate(t, engine, `<badComplex>value</badComplex>`, xsderrors.CodeValidationElement)
}

func TestUnavailableElementRecoverySkipsBrokenValuePath(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="bad" type="badList"/>
      <xs:element name="good" type="xs:int"/>
    </xs:sequence></xs:complexType>
  </xs:element>
  <xs:element name="num" type="xs:int"/>
</xs:schema>`)
	session, err := validate.NewSessionPool(engine).NewSession(validate.Options{MaxErrors: 10})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	// The broken list type is never evaluated, but the anyType subtree is still
	// assessed: num is a global xs:int declaration.
	err = session.Validate(strings.NewReader(`<root><bad><num>x</num></bad><good>1</good></root>`))
	if got, want := validationErrorCodes(err), []xsderrors.Code{xsderrors.CodeValidationElement, xsderrors.CodeValidationFacet}; !slices.Equal(got, want) {
		t.Fatalf("validation codes = %v, want %v; err=%v", got, want, err)
	}
}

func TestUnavailableElementTypeDefersValueConstraintAssessment(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:element name="direct" type="absent" default="value"/>
  <xs:element name="transitive" type="badList" fixed="value"/>
</xs:schema>`)
	mustNotValidate(t, engine, `<direct/>`, xsderrors.CodeValidationElement)
	mustNotValidate(t, engine, `<transitive>value</transitive>`, xsderrors.CodeValidationElement)
}

func TestUnavailableElementTypePrecedesXSIProcessingAndAssessesLaxlyAsAnyType(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="bad" type="absent" nillable="true"/>
  <xs:element name="good" type="xs:int"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="bad"/><xs:element ref="good"/></xs:sequence></xs:complexType>
  </xs:element>
</xs:schema>`)
	const ns = ` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema"`
	for _, test := range []struct {
		doc  string
		want []string
	}{
		{`<bad` + ns + ` xsi:nil="invalid"><ignored/></bad>`, []string{"validation.element@/bad", "validation.nil@/bad"}},
		{`<bad` + ns + ` xsi:type="unknown"><ignored/></bad>`, []string{"validation.element@/bad", "validation.type@/bad"}},
		// anyType governs, so a valid xsi:type override still applies.
		{`<bad` + ns + ` xsi:type="xs:string"><ignored/></bad>`, []string{"validation.element@/bad", "validation.content@/bad"}},
		{`<bad><good>x</good></bad>`, []string{"validation.element@/bad", "validation.facet@/bad/good"}},
		{`<root><bad><good>x</good></bad><good>y</good></root>`, []string{"validation.element@/root/bad", "validation.facet@/root/bad/good", "validation.facet@/root/good"}},
	} {
		session, err := validate.NewSessionPool(engine).NewSession(validate.Options{MaxErrors: 10})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}
		err = session.Validate(strings.NewReader(test.doc))
		var got []string
		for _, leaf := range xsderrors.Flatten(err) {
			x, ok := errors.AsType[*xsderrors.Error](leaf)
			if !ok {
				t.Fatalf("diagnostic %T %v is not structured", leaf, leaf)
			}
			got = append(got, string(x.Code())+"@"+x.Path())
		}
		if !slices.Equal(got, test.want) {
			t.Fatalf("%s: diagnostics = %v, want %v; err=%v", test.doc, got, test.want, err)
		}
	}
}

func TestUnavailableAttributeTypesReportValidationErrors(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="badList"><xs:list itemType="absent"/></xs:simpleType>
  <xs:attribute name="globalBad" type="badList" default="value"/>
  <xs:attribute name="directBad" type="absent" default="value"/>
  <xs:element name="local"><xs:complexType><xs:attribute name="bad" type="badList"/></xs:complexType></xs:element>
  <xs:element name="directLocal"><xs:complexType><xs:attribute name="bad" type="absent"/></xs:complexType></xs:element>
  <xs:element name="strict"><xs:complexType><xs:anyAttribute processContents="strict"/></xs:complexType></xs:element>
  <xs:element name="lax"><xs:complexType><xs:anyAttribute processContents="lax"/></xs:complexType></xs:element>
  <xs:element name="skip"><xs:complexType><xs:anyAttribute processContents="skip"/></xs:complexType></xs:element>
</xs:schema>`)
	for _, doc := range []string{
		`<local bad="value"/>`,
		`<directLocal bad="value"/>`,
		`<strict globalBad="value"/>`,
		`<strict directBad="value"/>`,
		`<lax globalBad="value"/>`,
		`<lax directBad="value"/>`,
	} {
		mustNotValidate(t, engine, doc, xsderrors.CodeValidationAttribute)
	}
	mustValidate(t, engine, `<skip globalBad="value"/>`)
}

func TestElementDeclarationsMustBeConsistent(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="bad">
    <xs:sequence>
      <xs:element name="a" type="xs:string"/>
      <xs:element name="a" type="xs:int"/>
    </xs:sequence>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestExtendedElementDeclarationsMustBeConsistent(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base">
    <xs:sequence><xs:element name="item" type="xs:int"/></xs:sequence>
  </xs:complexType>
  <xs:complexType name="bad">
    <xs:complexContent>
      <xs:extension base="base">
        <xs:sequence><xs:element name="item" type="xs:date"/></xs:sequence>
      </xs:extension>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestTypeFinalBlocksDerivation(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:tns="urn:test" targetNamespace="urn:test">
  <xs:complexType name="Base" final="extension"><xs:sequence><xs:element name="a" type="xs:string"/></xs:sequence></xs:complexType>
  <xs:complexType name="Derived"><xs:complexContent><xs:extension base="tns:Base"><xs:sequence><xs:element name="b" type="xs:string"/></xs:sequence></xs:extension></xs:complexContent></xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:tns="urn:test" targetNamespace="urn:test">
  <xs:simpleType name="Base" final="restriction"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:simpleType name="Derived"><xs:restriction base="tns:Base"><xs:minLength value="1"/></xs:restriction></xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base" final="extension">
    <xs:simpleContent>
      <xs:extension base="xs:string"><xs:attribute name="a"/></xs:extension>
    </xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="Derived">
    <xs:complexContent>
      <xs:extension base="Base"><xs:attribute name="b"/></xs:extension>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestAnonymousSimpleTypeCannotHaveName(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="parent"><xs:restriction><xs:simpleType name="child"><xs:restriction base="xs:string"/></xs:simpleType></xs:restriction></xs:simpleType></xs:schema>`))})
	expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)
}

func TestSimpleDerivationAnnotationMustPrecedeContent(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="t">
    <xs:list>
      <xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType>
      <xs:annotation/>
    </xs:list>
  </xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="t">
    <xs:union>
      <xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType>
      <xs:annotation/>
    </xs:union>
  </xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestSimpleContentRestrictionSimpleTypeMustPrecedeFacets(t *testing.T) {
	const prefix = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base"><xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent></xs:complexType>
  <xs:element name="root"><xs:complexType><xs:simpleContent><xs:restriction base="Base">`
	const inline = `<xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType>`
	const suffix = `</xs:restriction></xs:simpleContent></xs:complexType></xs:element></xs:schema>`

	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("ordered.xsd", []byte(prefix+inline+`<xs:minLength value="1"/>`+suffix))}); err != nil {
		t.Fatalf("Compile(ordered) error = %v", err)
	}
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("reversed.xsd", []byte(prefix+`<xs:minLength value="1"/>`+inline+suffix))})
	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestTopLevelSimpleTypeRequiresName(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestRestrictionElementPropertiesCannotBeLoosened(t *testing.T) {
	tests := []string{
		`<xs:complexType name="base"><xs:choice><xs:element name="e1" fixed="foo" type="xs:string"/></xs:choice></xs:complexType>
		 <xs:complexType name="derived"><xs:complexContent><xs:restriction base="base"><xs:choice><xs:element name="e1" fixed="bar" type="xs:string"/></xs:choice></xs:restriction></xs:complexContent></xs:complexType>`,
		`<xs:complexType name="base"><xs:choice><xs:element name="e1" block="extension restriction"/></xs:choice></xs:complexType>
		 <xs:complexType name="derived"><xs:complexContent><xs:restriction base="base"><xs:choice><xs:element name="e1" block="extension substitution"/></xs:choice></xs:restriction></xs:complexContent></xs:complexType>`,
	}
	for _, body := range tests {
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+body+`</xs:schema>`))})
		expectCode(t, err, xsderrors.CodeSchemaContentModel)
	}
}

func TestRestrictionElementPreservesFixedValueIdentity(t *testing.T) {
	mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="intValue"><xs:restriction base="xs:integer"/></xs:simpleType>
  <xs:complexType name="base">
    <xs:sequence><xs:element name="a" type="xs:decimal" fixed="5.0"/></xs:sequence>
  </xs:complexType>
  <xs:complexType name="derived">
    <xs:complexContent>
      <xs:restriction base="base">
        <xs:sequence><xs:element name="a" type="intValue" fixed="5"/></xs:sequence>
      </xs:restriction>
    </xs:complexContent>
  </xs:complexType>
  <xs:element name="root" type="derived"/>
</xs:schema>`)
}

func TestRestrictionElementTypeCannotUseExtension(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test" xmlns:t="urn:test">
  <xs:complexType name="baseType"><xs:choice><xs:element name="f1"/><xs:element name="f2"/></xs:choice></xs:complexType>
  <xs:complexType name="extendedType">
    <xs:complexContent>
      <xs:extension base="t:baseType"><xs:choice><xs:element name="f3"/><xs:element name="f4"/></xs:choice></xs:extension>
    </xs:complexContent>
  </xs:complexType>
  <xs:complexType name="base"><xs:choice><xs:element name="c1" type="t:baseType"/><xs:element name="c2"/></xs:choice></xs:complexType>
  <xs:complexType name="derived">
    <xs:complexContent>
      <xs:restriction base="t:base"><xs:choice><xs:element name="c1" type="t:extendedType"/><xs:element name="c2"/></xs:choice></xs:restriction>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestRestrictionElementCanUseSubstitutionMember(t *testing.T) {
	mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="c" substitutionGroup="d" type="xs:anyType"/>
  <xs:element name="d" type="xs:anyType"/>
  <xs:complexType name="base"><xs:sequence><xs:element ref="d"/></xs:sequence></xs:complexType>
  <xs:complexType name="derived"><xs:complexContent><xs:restriction base="base"><xs:sequence><xs:element ref="c"/></xs:sequence></xs:restriction></xs:complexContent></xs:complexType>
</xs:schema>`)
}

func TestSubstitutionMemberInheritsHeadType(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head" type="xs:int"/>
  <xs:element name="member" substitutionGroup="head"/>
</xs:schema>`)
	mustValidate(t, engine, `<member>1</member>`)
	mustNotValidate(t, engine, `<member>x</member>`, xsderrors.CodeValidationFacet)
}

func TestSubstitutionMemberWithMissingHeadUsesDefaultType(t *testing.T) {
	engine := mustCompile(t, `
		<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
		  <xs:element name="member" substitutionGroup="missing"/>
		</xs:schema>`)
	mustValidate(t, engine, `<member>anything</member>`)
}

func TestSchemaAdmissionRejectsForeignElementsOutsideAnnotationPayload(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("foreign.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:foreign">
  <f:extension/>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestSchemaAdmissionTreatsAnnotationPayloadAsOpaque(t *testing.T) {
	xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:annotation id="outer"><xs:appinfo>
    <xs:element xs:unknown="allowed-in-payload" id="outer" name="not a schema name">
      <xs:future id="outer"/>
    </xs:element>
  </xs:appinfo></xs:annotation>
  <xs:element name="root"/>
</xs:schema>`
	engine, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("opaque.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	mustValidate(t, engine, `<root/>`)
}

func TestSchemaAdmissionRejectsSchemaAttributesOnAnnotationEnvelopes(t *testing.T) {
	for _, envelope := range []string{"appinfo", "documentation"} {
		t.Run(envelope, func(t *testing.T) {
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:` + envelope + ` xs:bogus="value"/></xs:annotation></xs:schema>`
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes(envelope+".xsd", []byte(xsdText))})
			expectCode(t, err, xsderrors.CodeSchemaInvalidAttribute)
		})
	}
}

func TestSchemaAdmissionRejectsDirectiveChildren(t *testing.T) {
	for _, directive := range []string{"include", "import"} {
		t.Run(directive, func(t *testing.T) {
			attrs := ` schemaLocation=""`
			if directive == "import" {
				attrs += ` namespace="urn:other"`
			}
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:` + directive + attrs + `><xs:element name="bad"/></xs:` + directive + `></xs:schema>`
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes(directive+".xsd", []byte(xsdText))})
			expectCode(t, err, xsderrors.CodeSchemaContentModel)
		})
	}
}

func TestSchemaCompileDiagnosticIdentifiesSource(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{
		source.Bytes("good.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:good"/>`)),
		source.Bytes("broken.xsd", []byte("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n<xs:element/>\n</xs:schema>")),
	})

	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Path() != "broken.xsd" || xerr.Line() != 2 {
		t.Fatalf("Compile() error = %#v, want broken.xsd:2", err)
	}
}

func TestContentModelSubstitutionRespectsElementBlock(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="head" type="xs:int"/>
  <xs:element name="member" substitutionGroup="head"/>
  <xs:element name="blocked" type="xs:int" block="substitution"/>
  <xs:element name="blockedMember" substitutionGroup="blocked"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:choice>
        <xs:element ref="head"/>
        <xs:element ref="blocked"/>
      </xs:choice>
    </xs:complexType>
  </xs:element>
</xs:schema>`)
	mustValidate(t, engine, `<root><member>1</member></root>`)
	mustNotValidate(t, engine, `<root><blockedMember>1</blockedMember></root>`, xsderrors.CodeValidationElement)
}

func TestAnonymousLocalTypeCanRestrictContainingType(t *testing.T) {
	engine := mustCompile(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test" xmlns="urn:test">
  <xs:complexType name="base">
    <xs:sequence>
      <xs:element name="foo"/>
      <xs:element name="bar" minOccurs="0">
        <xs:complexType>
          <xs:complexContent>
            <xs:restriction base="base">
              <xs:sequence><xs:element name="foo"/></xs:sequence>
            </xs:restriction>
          </xs:complexContent>
        </xs:complexType>
      </xs:element>
    </xs:sequence>
  </xs:complexType>
  <xs:element name="root" type="base"/>
</xs:schema>`)
	mustValidate(t, engine, `<t:root xmlns:t="urn:test"><foo/><bar><foo/></bar></t:root>`)
}

func TestNamedComplexTypeCannotDeriveFromItself(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="self">
    <xs:complexContent><xs:extension base="self"/></xs:complexContent>
  </xs:complexType>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaReference)
}

func TestComplexContentExtensionCannotDropMixedBase(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base" mixed="true">
    <xs:sequence><xs:element name="a"/></xs:sequence>
  </xs:complexType>
  <xs:complexType name="derived">
    <xs:complexContent>
      <xs:extension base="base"/>
    </xs:complexContent>
  </xs:complexType>
</xs:schema>`))})

	if err != nil {
		t.Fatalf("Compile() unexpected error: %v", err)
	}

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="base" mixed="true">
    <xs:sequence><xs:element name="a" minOccurs="0"/></xs:sequence>
  </xs:complexType>
  <xs:element name="r">
    <xs:complexType>
      <xs:complexContent>
        <xs:extension base="base">
          <xs:sequence><xs:element name="b" minOccurs="0"/></xs:sequence>
        </xs:extension>
      </xs:complexContent>
    </xs:complexType>
  </xs:element>
</xs:schema>`))})

	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestRecursiveComplexTypeThroughElementRefCompiles(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="node"/>
  <xs:element name="child" type="node"/>
  <xs:complexType name="node">
    <xs:choice maxOccurs="unbounded">
      <xs:element ref="child" minOccurs="0"/>
    </xs:choice>
  </xs:complexType>
</xs:schema>`))})

	if err != nil {
		t.Fatalf("Compile() unexpected error: %v", err)
	}
}

func TestUnsupportedFeaturesAreExplicit(t *testing.T) {
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:redefine schemaLocation="a.xsd"/></xs:schema>`))})
	expectCode(t, err, xsderrors.CodeUnsupportedRedefine)

	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:anyAttribute notQName="##defined"/></xs:complexType></xs:element></xs:schema>`))})
	expectCode(t, err, xsderrors.CodeUnsupportedXSD11)
}

func TestCompileOptionsSchemaXMLLimits(t *testing.T) {
	deepSchema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:documentation>ok</xs:documentation></xs:annotation></xs:schema>`
	_, err := schema.Compile(schema.Options{MaxSchemaDepth: 2}, []source.Source{source.Bytes("schema.xsd", []byte(deepSchema))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if _, boundaryErr := schema.Compile(schema.Options{MaxSchemaDepth: 3}, []source.Source{source.Bytes("schema.xsd", []byte(deepSchema))}); boundaryErr != nil {
		t.Fatalf("Compile() depth boundary error = %v", boundaryErr)
	}

	attrSchema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:test"><xs:element name="root"/></xs:schema>`
	_, err = schema.Compile(schema.Options{MaxSchemaAttributes: 1}, []source.Source{source.Bytes("schema.xsd", []byte(attrSchema))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	if _, boundaryErr := schema.Compile(schema.Options{MaxSchemaAttributes: 2}, []source.Source{source.Bytes("schema.xsd", []byte(attrSchema))}); boundaryErr != nil {
		t.Fatalf("Compile() attribute boundary error = %v", boundaryErr)
	}

	textSchema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:documentation>` + strings.Repeat("x", 129) + `</xs:documentation></xs:annotation></xs:schema>`
	_, err = schema.Compile(schema.Options{MaxSchemaTokenBytes: 128}, []source.Source{source.Bytes("schema.xsd", []byte(textSchema))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)

	t.Run("token forms", func(t *testing.T) {
		const head = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"`
		pad := func(n int) string { return strings.Repeat("x", n) }
		// Each form exceeds the 128-byte limit with n=200; the at-limit
		// boundary is covered by the cases above.
		forms := map[string]func(n int) string{
			"start element names and values": func(n int) string {
				return head + `><xs:annotation a="` + pad(n) + `" b="` + pad(n) + `"/></xs:schema>`
			},
			"element text": func(n int) string {
				return head + `><xs:annotation><xs:documentation>` + pad(n) + `</xs:documentation></xs:annotation></xs:schema>`
			},
			"processing instruction target": func(n int) string {
				return head + `><?` + pad(n) + ` t?></xs:schema>`
			},
		}
		for name, build := range forms {
			t.Run(name, func(t *testing.T) {
				opts := schema.Options{MaxSchemaTokenBytes: 128}
				_, tokenErr := schema.Compile(opts, []source.Source{source.Bytes("big.xsd", []byte(build(200)))})
				expectCategoryCode(t, tokenErr, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
				if !strings.Contains(tokenErr.Error(), "MaxSchemaTokenBytes=128") {
					t.Fatalf("error %q does not name MaxSchemaTokenBytes=128", tokenErr)
				}
			})
		}
	})

	nodeSchema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:appinfo><payload/></xs:appinfo></xs:annotation></xs:schema>`
	_, err = schema.Compile(schema.Options{MaxSchemaInstantiatedNodes: 3}, []source.Source{source.Bytes("schema.xsd", []byte(nodeSchema))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func TestSchemaParserDoesNotRetainOpaqueAnnotationPayload(t *testing.T) {
	limits, err := schema.NormalizeOptionsForTest(schema.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := schema.ParseSchemaRootForTest([]byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:appinfo>text<payload attr="value"><nested/></payload></xs:appinfo></xs:annotation></xs:schema>`), limits)
	if err != nil {
		t.Fatal(err)
	}
	annotation := root.ChildForTest(0)
	if annotation == nil {
		t.Fatal("xs:annotation is not retained")
	}
	if children := annotation.ChildrenForTest(); len(children) != 0 || annotation.HasNonWhitespaceText() {
		t.Fatalf("retained opaque payload: text=%t children=%d", annotation.HasNonWhitespaceText(), len(children))
	}
}

func TestCompileOptionsSchemaSourceByteLimit(t *testing.T) {
	xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`
	if _, err := schema.Compile(schema.Options{MaxSchemaSourceBytes: int64(len(xsdText))}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
		t.Fatalf("Compile() source byte boundary error = %v", err)
	}

	_, err := schema.Compile(schema.Options{MaxSchemaSourceBytes: int64(len(xsdText) - 1)}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
}

func TestSchemaNamespaceContextsAreIsolated(t *testing.T) {
	limits, err := schema.NormalizeOptionsForTest(schema.Options{})
	if err != nil {
		t.Fatalf("NormalizeOptionsForTest() error = %v", err)
	}
	root, err := schema.ParseSchemaRootForTest([]byte(`
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
           xmlns:t="urn:test"
           xmlns="urn:test"
           targetNamespace="urn:test">
  <xs:simpleType name="base"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:annotation xmlns:t="urn:other" xmlns="">
    <xs:documentation>namespace reset must stay local</xs:documentation>
  </xs:annotation>
  <xs:element name="prefixed" type="t:base"/>
  <xs:element name="defaulted" type="base" default="value"/>
  <xs:element name="local" xmlns:u="urn:test" type="u:base" fixed="u:value"/>
</xs:schema>`), limits)
	if err != nil {
		t.Fatalf("parse() error = %v", err)
	}
	if _, ok := root.NamespaceLookupForTest("t"); ok {
		t.Fatal("root namespace context should not be retained")
	}
	annotation := root.ChildForTest(1)
	if _, ok := annotation.NamespaceLookupForTest("t"); ok {
		t.Fatal("annotation namespace context should not be retained")
	}
	prefixed := root.ChildForTest(2)
	if _, ok := prefixed.NamespaceLookupForTest("t"); ok {
		t.Fatal("ordinary element namespace context should not be retained")
	}
	defaulted := root.ChildForTest(3)
	if got, ok := defaulted.NamespaceLookupForTest(""); !ok || got != "urn:test" {
		t.Fatalf("default value namespace = %q, %t; want urn:test, true", got, ok)
	}
	local := root.ChildForTest(4)
	if got, ok := local.NamespaceLookupForTest("u"); !ok || got != "urn:test" {
		t.Fatalf("fixed value namespace = %q, %t; want urn:test, true", got, ok)
	}
}

func TestPublishReplaysResolvedQNameValueConstraint(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:t="urn:test">
  <xs:element name="root" type="xs:QName" default="t:item"/>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(build); err != nil {
		t.Fatalf("validateSchemaBuild() error = %v", err)
	}
}

func TestRuntimeKeyRefAmbiguousSiblingKeysWithSameDisplayPathDoesNotResolve(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="group" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="id" type="xs:string" use="required"/>
          </xs:complexType>
          <xs:key name="groupKey">
            <xs:selector xpath="."/>
            <xs:field xpath="@id"/>
          </xs:key>
        </xs:element>
      </xs:sequence>
      <xs:attribute name="rid" type="xs:string" use="required"/>
    </xs:complexType>
    <xs:keyref name="rootRef" refer="groupKey">
      <xs:selector xpath="."/>
      <xs:field xpath="@rid"/>
    </xs:keyref>
  </xs:element>
</xs:schema>`
	engine := mustCompile(t, xsdText)
	mustNotValidate(t, engine, `<root rid="1"><group id="1"/><group id="1"/></root>`, xsderrors.CodeValidationIdentity)
}

func TestPublishConsumesCompilerRuntime(t *testing.T) {
	c, rt := publishedCompilerRuntime(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Code">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z]+"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="r">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="child" type="xs:string"/>
      </xs:sequence>
      <xs:attribute name="code" type="Code" use="required" fixed="US"/>
    </xs:complexType>
    <xs:key name="k">
      <xs:selector xpath="child"/>
      <xs:field xpath="."/>
    </xs:key>
  </xs:element>
</xs:schema>`)
	engine := rt
	mustValidate(t, engine, `<r code="US"><child>x</child></r>`)

	if !reflect.ValueOf(*c.RuntimeForTest()).IsZero() {
		t.Fatal("publishSchema did not clear compile.Compiler runtime")
	}
	mustValidate(t, engine, `<r code="US"><child>x</child></r>`)
}

func TestPublishClearsCompilerMutationAliases(t *testing.T) {
	c := compiledCompilerRuntime(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Code">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z]+"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="r">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="child" type="xs:string"/>
      </xs:sequence>
      <xs:attribute name="code" type="Code" use="required" fixed="US"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`)
	published, err := schema.PublishCompilerRuntimeForTest(c)
	if err != nil {
		t.Fatalf("compile.PublishCompilerRuntimeForTest() error = %v", err)
	}
	rt := validationRuntimeForTest(t, published)
	engine := rt

	if !reflect.ValueOf(*c.RuntimeForTest()).IsZero() {
		t.Fatal("publishSchema did not clear compile.Compiler runtime")
	}
	if !c.NameInternerIsZeroForTest() {
		t.Fatal("publishSchema did not clear compile.Compiler name interner")
	}
	mustValidate(t, engine, `<r code="US"><child>x</child></r>`)
}

func TestPublishedSchemaOwnsValidationStorage(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Code">
    <xs:union memberTypes="xs:int xs:string"/>
  </xs:simpleType>
  <xs:complexType name="Item">
    <xs:attribute name="id" type="xs:string" use="required"/>
    <xs:attribute name="code" type="Code" use="required" fixed="US"/>
  </xs:complexType>
  <xs:element name="head" type="Item" abstract="true"/>
  <xs:element name="item" type="Item" substitutionGroup="head"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:choice maxOccurs="unbounded">
        <xs:element ref="head"/>
        <xs:element name="a"/>
        <xs:element name="b"/>
        <xs:element name="c"/>
        <xs:element name="d"/>
        <xs:element name="e"/>
        <xs:element name="f"/>
        <xs:element name="g"/>
        <xs:element name="h"/>
      </xs:choice>
    </xs:complexType>
    <xs:key name="itemKey">
      <xs:selector xpath="item"/>
      <xs:field xpath="@id | child | child/@id | child/@*"/>
    </xs:key>
  </xs:element>
</xs:schema>`
	c := compiledCompilerRuntime(t, xsdText)
	build := c.RuntimeForTest()
	aliases := *build

	rootName := mustQName(t, &aliases.Names, "root")
	headName := mustQName(t, &aliases.Names, "head")
	itemName := mustQName(t, &aliases.Names, "item")
	codeName := mustQName(t, &aliases.Names, "code")
	childName := mustQName(t, &aliases.Names, "child")
	idName := mustQName(t, &aliases.Names, "id")
	rootID := aliases.GlobalElements[rootName]
	headID := aliases.GlobalElements[headName]
	itemType := complexBuildTypeIDByName(t, &aliases, "Item")
	attrSetID := aliases.ComplexTypes[itemType].Attrs
	identityID := aliases.Elements[rootID].Identity[0]

	published, err := publishSchema(build)
	if err != nil {
		t.Fatalf("runtime.PublishSchema() error = %v", err)
	}

	aliases.GlobalElements[rootName] = headID
	aliases.Elements[rootID].Identity[0] = schema.NoIdentityConstraint
	aliases.Identities[identityID].Selector[0].Steps[0].Name = headName
	aliases.Identities[identityID].Fields[0].Paths[0].Attribute.Name = itemName
	aliases.Identities[identityID].Fields[0].Paths[1].Steps[0].Name = headName
	aliases.Identities[identityID].Fields[0].Paths[2].Steps[0].Name = headName
	aliases.Identities[identityID].Fields[0].Paths[3].Steps[0].Name = headName

	if _, ok := published.IdentityDispatch().Program(identityID); !ok {
		t.Fatal("published identity program is missing")
	}
	elementBranches := slices.Collect(published.IdentityDispatch().ElementExact(childName).All())
	if len(elementBranches) != 1 || elementBranches[0].Constraint() != identityID || elementBranches[0].Field() != 0 {
		t.Fatalf("published element field dispatch for child = %+v; want one branch of field 0", elementBranches)
	}
	elementPath := elementBranches[0].Path()
	if steps := elementPath.StepNamesForTest(); !slices.Equal(steps, []schema.QName{childName}) {
		t.Fatalf("published element field path steps = %v, want child", steps)
	}
	attributeBranches := slices.Collect(published.IdentityDispatch().AttributeExact(idName).All())
	if len(attributeBranches) != 2 || attributeBranches[1].Constraint() != identityID {
		t.Fatalf("published exact attribute field dispatch for id = %d branches, want @id and child/@id", len(attributeBranches))
	}
	attributePath := attributeBranches[1].Path()
	if steps := attributePath.StepNamesForTest(); !slices.Equal(steps, []schema.QName{childName}) {
		t.Fatalf("published exact attribute field path steps = %v, want child", steps)
	}
	if published.IdentityDispatch().AttributeExact(codeName).Len() != 0 {
		t.Fatal("published exact attribute field lost its id attribute test")
	}
	wildcardBranches := slices.Collect(published.IdentityDispatch().AttributeAny().All())
	if len(wildcardBranches) != 1 || wildcardBranches[0].Constraint() != identityID {
		t.Fatalf("published wildcard attribute field dispatch = %d branches, want child/@*", len(wildcardBranches))
	}
	wildcardPath := wildcardBranches[0].Path()
	if steps := wildcardPath.StepNamesForTest(); !slices.Equal(steps, []schema.QName{childName}) {
		t.Fatalf("published wildcard attribute field path steps = %v, want child", steps)
	}

	attrs := &aliases.AttributeUseSets[attrSetID]
	codeSlot := attrs.Index[codeName]
	attrs.Uses[codeSlot].ValueConstraint.Lexical = "CA"
	attrs.Uses[attrs.Index[idName]].Required = false
	attrs.Uses[codeSlot].ValueConstraint = nil

	engine := validationRuntimeForTest(t, published)
	if member, ok := aliases.Substitutions.MemberByName(headID, itemName); !ok || member == schema.NoElement {
		t.Fatal("test schema did not compile a substitution lookup")
	}
	mustValidate(t, engine, `<root><item id="one" code="US"/><h/></root>`)
	mustNotValidate(t, engine, `<root><item code="US"/></root>`, xsderrors.CodeValidationAttribute)
	mustNotValidate(t, engine, `<root><item id="one" code="CA"/></root>`, xsderrors.CodeValidationAttribute)
	mustNotValidate(t, engine, `<root><item id="same" code="US"/><item id="same" code="US"/></root>`, xsderrors.CodeValidationIdentity)
}

func TestPublishKeepsCompilerStateOnValidationFailure(t *testing.T) {
	c := compiledCompilerRuntime(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
	<xs:element name="r" type="xs:string"/>
</xs:schema>`)
	build := c.RuntimeForTest()
	rootName := mustQName(t, &build.Names, "r")
	build.GlobalElements[rootName] = schema.NoElement

	_, err := schema.PublishCompilerRuntimeForTest(c)
	if err == nil {
		t.Fatal("compile.PublishCompilerRuntimeForTest() error = nil, want validation error")
	}
	expectCategoryCode(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if reflect.ValueOf(*c.RuntimeForTest()).IsZero() {
		t.Fatal("PublishCompilerRuntimeForTest cleared compile.Compiler runtime after validation failure")
	}
	if c.NameInternerIsZeroForTest() {
		t.Fatal("PublishCompilerRuntimeForTest cleared compile.Compiler name interner after validation failure")
	}
}

func publishedCompilerRuntime(t *testing.T, xsdText string) (*schema.Compiler, *schema.Schema) {
	t.Helper()
	c := compiledCompilerRuntime(t, xsdText)
	published, err := schema.PublishCompilerRuntimeForTest(c)
	if err != nil {
		t.Fatalf("compile.PublishCompilerRuntimeForTest() error = %v", err)
	}
	return c, validationRuntimeForTest(t, published)
}

func validationRuntimeForTest(tb testing.TB, rt *schema.Schema) *schema.Schema {
	tb.Helper()
	if rt != nil {
		return rt
	}
	tb.Fatal("published runtime view is nil")
	return nil
}

func compiledCompilerRuntime(t *testing.T, xsdText string) *schema.Compiler {
	t.Helper()
	limits, err := schema.NormalizeOptionsForTest(schema.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := schema.NewCompilerForTest(limits)
	if err != nil {
		t.Fatal(err)
	}
	err = c.LoadForTest([]source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatalf("load() error = %v", err)
	}
	err = c.IndexForTest()
	if err != nil {
		t.Fatalf("index() error = %v", err)
	}
	err = c.CompileGlobalsForTest()
	if err != nil {
		t.Fatalf("compileGlobals() error = %v", err)
	}
	return c
}

func TestSimpleContentFacetRestrictionValidatesBounds(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Base">
    <xs:simpleContent>
      <xs:extension base="xs:int"/>
    </xs:simpleContent>
  </xs:complexType>
  <xs:element name="root">
    <xs:complexType>
      <xs:simpleContent>
        <xs:restriction base="Base">
          <xs:maxInclusive value="10"/>
        </xs:restriction>
      </xs:simpleContent>
    </xs:complexType>
	</xs:element>
</xs:schema>`
	engine := mustCompile(t, xsdText)
	mustValidate(t, engine, `<root>10</root>`)
	mustNotValidate(t, engine, `<root>11</root>`, xsderrors.CodeValidationFacet)
}

func TestSimpleContentRestrictionAllowsEmptiableMixedBaseWithInlineType(t *testing.T) {
	engine := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Mixed" mixed="true"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:simpleContent>
        <xs:restriction base="Mixed">
          <xs:simpleType>
            <xs:restriction base="xs:string"/>
          </xs:simpleType>
        </xs:restriction>
      </xs:simpleContent>
    </xs:complexType>
  </xs:element>
</xs:schema>`)

	mustValidate(t, engine, `<root>value</root>`)
}

type qnameLookup interface {
	LookupQName(namespace, local string) (schema.QName, bool)
}

func writeCompileTestFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustQName(t *testing.T, rt qnameLookup, local string) schema.QName {
	t.Helper()
	q, ok := rt.LookupQName("", local)
	if !ok {
		t.Fatalf("LookupQName(%q) failed", local)
	}
	return q
}

func TestFixedWhitespaceFacetPublishes(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Collapsed">
    <xs:restriction base="xs:string">
      <xs:whiteSpace value="collapse" fixed="true"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:element name="root" type="Collapsed"/>
</xs:schema>`
	build := mutableSchemaBuild(t, xsdText)
	if err := validateSchemaBuild(build); err != nil {
		t.Fatalf("validateSchemaBuild() error = %v", err)
	}
}

func TestSimpleContentMixedAttributeDoesNotAdmitMixedExtension(t *testing.T) {
	const mixedBase = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A" mixed="true">
    <xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="B">
    <xs:complexContent mixed="true"><xs:extension base="A"/></xs:complexContent>
  </xs:complexType>
  <xs:complexType name="C">
    <xs:complexContent mixed="true"><xs:extension base="B"/></xs:complexContent>
  </xs:complexType>
  <xs:element name="root" type="C"/>
</xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(mixedBase))})
	expectCode(t, err, xsderrors.CodeSchemaContentModel)

	const nonMixedBase = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="A">
    <xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent>
  </xs:complexType>
  <xs:complexType name="B">
    <xs:complexContent mixed="true"><xs:extension base="A"/></xs:complexContent>
  </xs:complexType>
  <xs:element name="root" type="B"/>
</xs:schema>`
	_, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(nonMixedBase))})
	expectCode(t, err, xsderrors.CodeSchemaContentModel)
}

func TestRuntimeElementAccessor(t *testing.T) {
	engine := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:string"/></xs:schema>`)
	rt := engineRuntime(t, engine)
	for _, id := range []schema.ElementID{schema.NoElement, schema.ElementID(1 << 30)} {
		var start schema.TypeStart
		if _, ok := rt.ElementStart(id, &start); ok {
			t.Errorf("ElementStart(%d) resolved, want miss", id)
		}
	}
	root, ok := rt.GlobalElement(rt.ResolveName("", "root"))
	if !ok {
		t.Fatal("root element is missing")
	}
	var start schema.TypeStart
	if _, ok = rt.ElementStart(root, &start); !ok {
		t.Fatal("ElementStart(root) did not resolve")
	}
	if _, simple := start.Type.Simple(); !simple {
		t.Fatalf("ElementStart(root) starts %+v; want a simple type", start.Type)
	}
}

func TestGlobalAttributeTypeRequiresSimpleType(t *testing.T) {
	t.Parallel()

	const invalid = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="C"/>
  <xs:complexType name="T">
    <xs:attribute name="a" type="C"/>
  </xs:complexType>
  <xs:element name="r" type="T"/>
</xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("kind.xsd", []byte(invalid))})
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Category() != xsderrors.CategorySchema || diagnostic.Code() != xsderrors.CodeSchemaReference || diagnostic.Message() != `unknown simple type "C"` {
		t.Fatalf("Compile(complex attribute type) = %v; want schema reference error for unknown simple type C", err)
	}
	if diagnostic.Path() != "kind.xsd" || diagnostic.Line() != 4 || diagnostic.Column() != 5 {
		t.Fatalf("diagnostic location = %s:%d:%d; want kind.xsd:4:5", diagnostic.Path(), diagnostic.Line(), diagnostic.Column())
	}

	const valid = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="C"><xs:restriction base="xs:string"/></xs:simpleType>
  <xs:complexType name="T">
    <xs:attribute name="a" type="C"/>
  </xs:complexType>
  <xs:element name="r" type="T"/>
</xs:schema>`
	compiled, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("kind.xsd", []byte(valid))})
	if err != nil {
		t.Fatal(err)
	}
	mustValidate(t, compiled, `<r a="value"/>`)
}

func TestCompileReportsIDReferenceValueConstraintOnAttributeUse(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="a" type="xs:ID"/>
  <xs:element name="r"><xs:complexType><xs:attribute ref="a" fixed="x"/></xs:complexType></xs:element>
</xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("id-reference.xsd", []byte(xsdText))})
	expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaInvalidAttribute)
	diagnostic, _ := errors.AsType[*xsderrors.Error](err)
	if diagnostic.Line() != 3 || !strings.Contains(err.Error(), "ID-typed attribute use stores value constraint") {
		t.Fatalf("Compile() error = %v, want ID-typed attribute use at line 3", err)
	}
}

func TestCompileLocatesNameLimitBreachAtIdentityConstraint(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string">
    <xs:key name="onlyIdentityName"><xs:selector xpath="."/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`
	compile := func(maxNames int) error {
		_, err := schema.Compile(schema.Options{MaxSchemaNames: maxNames}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
		return err
	}
	fits := 1
	for compile(fits) != nil {
		if fits > 4096 {
			t.Fatal("Compile() fails at every MaxSchemaNames up to 4096")
		}
		fits++
	}

	err := compile(fits - 1)
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile(MaxSchemaNames=%d) error = %v, want %s", fits-1, err, xsderrors.CodeSchemaLimit)
	}
	if diagnostic.Path() != "schema.xsd" || diagnostic.Line() != 3 || diagnostic.Column() != 5 {
		t.Fatalf("Compile(MaxSchemaNames=%d) location = %s:%d:%d, want the xs:key start tag at schema.xsd:3:5", fits-1, diagnostic.Path(), diagnostic.Line(), diagnostic.Column())
	}
}

func TestSimpleContentBaseThatNamesNoTypeIsAnUnknownType(t *testing.T) {
	t.Parallel()

	const invalid = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="T">
    <xs:simpleContent>
      <xs:extension base="nope"/>
    </xs:simpleContent>
  </xs:complexType>
</xs:schema>`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("base.xsd", []byte(invalid))})
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || diagnostic.Category() != xsderrors.CategorySchema || diagnostic.Code() != xsderrors.CodeSchemaReference || diagnostic.Message() != `unknown type "nope"` {
		t.Fatalf("Compile(simpleContent base names no type) = %v; want schema reference error for unknown type nope", err)
	}
	if diagnostic.Path() != "base.xsd" || diagnostic.Line() != 4 || diagnostic.Column() != 7 {
		t.Fatalf("diagnostic location = %s:%d:%d; want base.xsd:4:7", diagnostic.Path(), diagnostic.Line(), diagnostic.Column())
	}
}
