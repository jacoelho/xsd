package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNameValuesAreComparedByNamespaceName(t *testing.T) {
	t.Parallel()
	const schemaText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" xmlns:o="urn:o" targetNamespace="urn:t" elementFormDefault="qualified">
  <xs:notation name="png" public="image/png"/>
  <xs:simpleType name="colour"><xs:restriction base="xs:QName">
    <xs:enumeration value="t:red"/><xs:enumeration value="o:red"/><xs:enumeration value="xml:lang"/><xs:enumeration value="plain"/>
  </xs:restriction></xs:simpleType>
  <xs:simpleType name="format"><xs:restriction base="xs:NOTATION"><xs:enumeration value="t:png"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>
  <xs:complexType name="base"/>
  <xs:complexType name="derived"><xs:complexContent><xs:extension base="t:base"/></xs:complexContent></xs:complexType>
  <xs:element name="root">
    <xs:complexType><xs:choice maxOccurs="unbounded">
      <xs:element name="colour" type="t:colour"/>
      <xs:element name="image"><xs:complexType><xs:attribute name="format" type="t:format"/></xs:complexType></xs:element>
      <xs:element name="item" type="t:base"/>
      <xs:element name="pair" type="t:names" fixed="o:a o:b"/>
      <xs:element name="key" type="t:names"/>
    </xs:choice></xs:complexType>
    <xs:unique name="keys"><xs:selector xpath="t:key"/><xs:field xpath="."/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, schemaText))
	for _, test := range []struct {
		name string
		body string
		want int
	}{
		{name: "enumerated names by any prefix of their namespace", body: `<colour>t:red</colour><colour>t2:red</colour><colour>red</colour><colour>o:red</colour><colour>xml:lang</colour><t:colour xmlns="">plain</t:colour>`},
		{name: "enumerated name under a prefix declared again", body: `<colour xmlns:x="urn:t">x:red</colour><colour xmlns:y="urn:o" xmlns:x="urn:y">y:red</colour>`},
		{name: "name in a namespace the schema does not name", body: `<colour>x:red</colour>`, want: 1},
		{name: "name in the wrong namespace of the schema", body: `<colour xmlns:t="urn:x">t:red</colour><colour>xml:red</colour><colour>plain</colour>`, want: 3},
		{name: "declared notation", body: `<image format="t:png"/><image format="t2:png"/><image format="png"/>`},
		{name: "undeclared notation", body: `<image format="x:png"/><image format="o:png"/><image format="xml:png"/>`, want: 3},
		{name: "xsi:type", body: `<item xsi:type="t:derived"/><item xsi:type="t2:derived"/><item xsi:type="derived"/>`},
		{name: "xsi:type that names no type", body: `<item xsi:type="x:derived"/><item xsi:type="o:derived"/><item xsi:type="xml:derived"/>`, want: 3},
		{name: "fixed list by any prefix", body: `<pair>o:a o2:b</pair><pair xmlns:p="urn:o" xmlns:o="urn:x">p:a p:b</pair>`},
		{name: "fixed list in other namespaces", body: `<pair>o:a x:b</pair><pair>x:a x:b</pair><pair>y:a x:b</pair><pair xmlns:o="urn:x">o:a o:b</pair>`, want: 4},
		{name: "distinct lists", body: `<key>x:a y:b</key><key>y:a x:b</key><key>x:a t:b</key><key>x:a x:b</key><key>xml:a x:b</key><key>a x:b</key>`},
		{name: "equal lists under other prefixes", body: `<key>x:a y:b xml:c t:d</key><key>x2:a y:b xml:c t2:d</key>`, want: 1},
		{name: "equal lists under prefixes declared again", body: `<key>x:a y:b</key><key xmlns:x="urn:y" xmlns:y="urn:x">y:a x:b</key>`, want: 1},
		{name: "distinct lists under prefixes declared again", body: `<key>x:a y:b</key><key xmlns:x="urn:y" xmlns:y="urn:x">x:a y:b</key><key xmlns:x="urn:z">x:a y:b</key>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := `<root xmlns="urn:t" xmlns:t="urn:t" xmlns:t2="urn:t" xmlns:o="urn:o" xmlns:o2="urn:o" xmlns:x="urn:x" xmlns:x2="urn:x" xmlns:y="urn:y" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + test.body + "</root>"
			err := pool.Validate(strings.NewReader(document), validate.Options{MaxErrors: 10})
			if got := len(xsderrors.Flatten(err)); got != test.want {
				t.Fatalf("Validate reported %d diagnostics, want %d: %v", got, test.want, err)
			}
		})
	}
}
