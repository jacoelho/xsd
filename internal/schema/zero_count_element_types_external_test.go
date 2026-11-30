package schema_test

import (
	"strings"
	"testing"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
)

func TestLiveSimpleTypesBesideZeroCountSimpleTypesReportAsWithoutThem(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction><xs:simpleType><xs:restriction base="xs:int"><xs:maxInclusive value="50"/></xs:restriction></xs:simpleType><xs:minInclusive value="10"/></xs:restriction></xs:simpleType>
  <xs:complexType name="B"><xs:simpleContent><xs:extension base="xs:string"/></xs:simpleContent></xs:complexType>
  <xs:element name="root"><xs:complexType><xs:sequence>
    UNREACHED
    <xs:element name="t" type="T"/>
    <xs:element name="l"><xs:simpleType><xs:list><xs:simpleType><xs:restriction base="xs:decimal"><xs:totalDigits value="2"/></xs:restriction></xs:simpleType></xs:list></xs:simpleType></xs:element>
    <xs:element name="u"><xs:simpleType><xs:union memberTypes="xs:boolean"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[a-c]+"/></xs:restriction></xs:simpleType></xs:union></xs:simpleType></xs:element>
    <xs:element name="c"><xs:complexType><xs:simpleContent><xs:restriction base="B"><xs:enumeration value="yes"/></xs:restriction></xs:simpleContent></xs:complexType></xs:element>
  </xs:sequence><xs:attribute name="a"><xs:simpleType><xs:restriction base="xs:string"><xs:length value="2"/></xs:restriction></xs:simpleType></xs:attribute></xs:complexType></xs:element>
</xs:schema>`
	const unreached = `<xs:element name="z1" minOccurs="0" maxOccurs="0"><xs:simpleType><xs:restriction base="xs:int"><xs:maxInclusive value="5"/></xs:restriction></xs:simpleType></xs:element>
    <xs:element name="z2" minOccurs="0" maxOccurs="0"><xs:complexType><xs:simpleContent><xs:restriction base="B"><xs:enumeration value="no"/></xs:restriction></xs:simpleContent></xs:complexType></xs:element>
    <xs:element name="z3" minOccurs="0" maxOccurs="0"><xs:complexType><xs:attribute name="a"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[0-9]"/></xs:restriction></xs:simpleType></xs:attribute></xs:complexType></xs:element>`
	compile := func(t *testing.T, unreached string) *xsdSchema.Schema {
		t.Helper()
		return mustCompile(t, strings.Replace(schema, "UNREACHED", unreached, 1))
	}
	with, without := compile(t, unreached), compile(t, "")
	for _, test := range []struct {
		name     string
		document string
		valid    bool
	}{
		{name: "valid", document: `<root a="ab"><t>20</t><l>1 2.5</l><u>abc</u><c>yes</c></root>`, valid: true},
		{name: "above anonymous base bound", document: `<root a="ab"><t>60</t><l>1</l><u>true</u><c>yes</c></root>`},
		{name: "below own bound", document: `<root a="ab"><t>5</t><l>1</l><u>true</u><c>yes</c></root>`},
		{name: "list item digits", document: `<root a="ab"><t>20</t><l>1 123</l><u>true</u><c>yes</c></root>`},
		{name: "no union member", document: `<root a="ab"><t>20</t><l>1</l><u>xyz</u><c>yes</c></root>`},
		{name: "text enumeration", document: `<root a="ab"><t>20</t><l>1</l><u>true</u><c>no</c></root>`},
		{name: "attribute length", document: `<root a="abc"><t>20</t><l>1</l><u>true</u><c>yes</c></root>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, want := validateWithRuntime(with, test.document), validateWithRuntime(without, test.document)
			if (want == nil) != test.valid {
				t.Fatalf("without zero-count elements: Validate(%s) error = %v, want valid %v", test.document, want, test.valid)
			}
			if (got == nil) != (want == nil) || got != nil && got.Error() != want.Error() {
				t.Fatalf("Validate(%s) error = %v, want %v as without the zero-count elements", test.document, got, want)
			}
		})
	}
}
