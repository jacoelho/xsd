package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

const globalAttributeDocument = `<a:root xmlns:a="urn:a" a:v="%s"/>`

// globalAttributeSchemas compiles two schemas that differ only in how root
// admits the global attribute a:v: by an attribute use that references it, and
// by an attribute wildcard.
func globalAttributeSchemas(t *testing.T, attribute string) (declared, admitted *schema.Schema) {
	t.Helper()
	compile := func(admission string) *schema.Schema {
		return compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" xmlns:a="urn:a">`+
			attribute+`<xs:element name="root"><xs:complexType>`+admission+`</xs:complexType></xs:element></xs:schema>`)
	}
	return compile(`<xs:attribute ref="a:v"/>`), compile(`<xs:anyAttribute namespace="##targetNamespace"/>`)
}

func globalAttributeAllocations(t *testing.T, rt *schema.Schema, lexical string) float64 {
	t.Helper()
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	document := strings.Replace(globalAttributeDocument, "%s", lexical, 1)
	validate := func() {
		if err := session.Validate(strings.NewReader(document)); err != nil {
			t.Fatalf("Validate(%s) = %v", document, err)
		}
	}
	for range 10 {
		validate()
	}
	return testing.AllocsPerRun(100, validate)
}

func TestWildcardAdmittedAttributeAllocatesLikeADeclaredOne(t *testing.T) {
	for _, test := range []struct{ typ, lexical string }{
		{typ: "xs:date", lexical: "2024-02-29"},
		{typ: "xs:int", lexical: "42"},
		{typ: "xs:NMTOKENS", lexical: "a b c"},
		{typ: "xs:string", lexical: "plain text"},
		{typ: "xs:language", lexical: "en-GB"},
	} {
		t.Run(test.typ, func(t *testing.T) {
			declared, admitted := globalAttributeSchemas(t, `<xs:attribute name="v" type="`+test.typ+`"/>`)
			want := globalAttributeAllocations(t, declared, test.lexical)
			if got := globalAttributeAllocations(t, admitted, test.lexical); got != want {
				t.Errorf("wildcard-admitted attribute allocations = %.0f, declared use = %.0f", got, want)
			}
		})
	}
}

func TestAttributeOfATypeWithoutATextScannerAllocatesLikeAString(t *testing.T) {
	plain, _ := globalAttributeSchemas(t, `<xs:attribute name="v" type="xs:string"/>`)
	want := globalAttributeAllocations(t, plain, "en-GB")
	for _, test := range []struct{ name, typ, lexical string }{
		{name: "language", typ: `<xs:attribute name="v" type="xs:language"/>`, lexical: "en-GB"},
		{name: "list of int", typ: `<xs:attribute name="v"><xs:simpleType><xs:list itemType="xs:int"/></xs:simpleType></xs:attribute>`, lexical: "1 2 3"},
		{name: "bounded date", typ: `<xs:attribute name="v"><xs:simpleType><xs:restriction base="xs:date"><xs:minInclusive value="2000-01-01"/></xs:restriction></xs:simpleType></xs:attribute>`, lexical: "2024-02-29"},
		{name: "union led by language", typ: `<xs:attribute name="v"><xs:simpleType><xs:union memberTypes="xs:language xs:int"/></xs:simpleType></xs:attribute>`, lexical: "en-GB"},
		{name: "union led by language, second member", typ: `<xs:attribute name="v"><xs:simpleType><xs:union memberTypes="xs:language xs:int"/></xs:simpleType></xs:attribute>`, lexical: "42"},
		{name: "union led by a list of int", typ: `<xs:attribute name="v"><xs:simpleType><xs:union><xs:simpleType><xs:list itemType="xs:int"/></xs:simpleType><xs:simpleType><xs:restriction base="xs:string"/></xs:simpleType></xs:union></xs:simpleType></xs:attribute>`, lexical: "1 2 3"},
		{name: "union within a union led by language", typ: `<xs:attribute name="v"><xs:simpleType><xs:union><xs:simpleType><xs:union memberTypes="xs:language xs:int"/></xs:simpleType><xs:simpleType><xs:restriction base="xs:boolean"/></xs:simpleType></xs:union></xs:simpleType></xs:attribute>`, lexical: "en-GB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			declared, _ := globalAttributeSchemas(t, test.typ)
			if got := globalAttributeAllocations(t, declared, test.lexical); got != want {
				t.Errorf("allocations = %.0f, an xs:string attribute = %.0f", got, want)
			}
		})
	}
}

func globalAttributeDiagnostics(t *testing.T, rt *schema.Schema, lexical string) []string {
	t.Helper()
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, diagnostic := range xsderrors.Flatten(session.Validate(strings.NewReader(strings.Replace(globalAttributeDocument, "%s", lexical, 1)))) {
		messages = append(messages, diagnostic.Error())
	}
	return messages
}

func TestWildcardAdmittedFixedAttributeIsDiagnosedLikeADeclaredOne(t *testing.T) {
	for _, test := range []struct {
		name, attribute, lexical string
		want                     []string
	}{
		{name: "same spelling", attribute: `<xs:attribute name="v" type="xs:int" fixed="7"/>`, lexical: "7"},
		{name: "equal value", attribute: `<xs:attribute name="v" type="xs:int" fixed="7"/>`, lexical: " +07 "},
		{
			name: "different value", attribute: `<xs:attribute name="v" type="xs:int" fixed="7"/>`, lexical: "8",
			want: []string{`has value "8"; expected fixed value "7"`},
		},
		{name: "same text", attribute: `<xs:attribute name="v" type="xs:string" fixed="a b"/>`, lexical: "a b"},
		{
			name: "different text", attribute: `<xs:attribute name="v" type="xs:string" fixed="a b"/>`, lexical: "a  b",
			want: []string{`has value "a  b"; expected fixed value "a b"`},
		},
		{
			name: "type not loaded", attribute: `<xs:attribute name="v" type="a:missing"/>`, lexical: "7",
			want: []string{"has a type whose schema declaration was not loaded"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			declared, admitted := globalAttributeSchemas(t, test.attribute)
			got := globalAttributeDiagnostics(t, declared, test.lexical)
			if len(got) != len(test.want) {
				t.Fatalf("declared use diagnostics = %q, want %d", got, len(test.want))
			}
			for i, fact := range test.want {
				if !strings.Contains(got[i], fact) {
					t.Errorf("declared use diagnostic %q lacks %q", got[i], fact)
				}
			}
			if viaWildcard := globalAttributeDiagnostics(t, admitted, test.lexical); strings.Join(viaWildcard, "\n") != strings.Join(got, "\n") {
				t.Errorf("wildcard-admitted diagnostics = %q, declared use = %q", viaWildcard, got)
			}
		})
	}
}

func TestWildcardAdmittedIDAttributeConflictsBeforeItsValueIsRead(t *testing.T) {
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" xmlns:a="urn:a">
  <xs:attribute name="v" type="xs:ID"/>
  <xs:element name="root"><xs:complexType><xs:attribute name="id" type="xs:ID"/><xs:anyAttribute namespace="##targetNamespace"/></xs:complexType></xs:element>
</xs:schema>`)
	for _, lexical := range []string{"valid", "not an ID"} {
		got := globalAttributeDiagnostics(t, rt, lexical)
		if len(got) != 1 || !strings.Contains(got[0], msgWildcardIDDeclaredUse) {
			t.Errorf("a:v=%q diagnostics = %q, want only %q", lexical, got, msgWildcardIDDeclaredUse)
		}
	}
}

// identityFieldAttributeSchema admits the global attribute a on item and on
// its child c through admission. K1 reads both attributes of an item as one
// field, K2 reads only the child's, and R refers to K2.
func identityFieldAttributeSchema(t *testing.T, attribute, admission string) *schema.Schema {
	t.Helper()
	return compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+attribute+`
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="item" minOccurs="0" maxOccurs="unbounded"><xs:complexType>
        <xs:sequence><xs:element name="c" minOccurs="0"><xs:complexType>`+admission+`</xs:complexType></xs:element></xs:sequence>`+admission+`
      </xs:complexType></xs:element>
      <xs:element name="ref" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:attribute name="to" type="xs:int"/></xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:unique name="K1"><xs:selector xpath="item"/><xs:field xpath="@a | c/@a"/></xs:unique>
    <xs:unique name="K2"><xs:selector xpath="item"/><xs:field xpath="c/@a"/></xs:unique>
    <xs:keyref name="R" refer="K2"><xs:selector xpath="ref"/><xs:field xpath="@to"/></xs:keyref>
  </xs:element>
</xs:schema>`)
}

func TestWildcardAdmittedAttributeIsAFieldLikeADeclaredOne(t *testing.T) {
	const plain = `<xs:attribute name="a" type="xs:int"/>`
	for _, test := range []struct {
		name, attribute, document string
		want                      []string
	}{
		{name: "distinct values", attribute: plain, document: `<root><item a="1"/><item><c a="2"/></item><ref to="2"/></root>`},
		{
			name: "equal values", attribute: plain, document: `<root><item><c a="7"/></item><item><c a="7"/></item></root>`,
			want: []string{`duplicate value for identity constraint "K1"`, `duplicate value for identity constraint "K2"`},
		},
		{
			name: "invalid values", attribute: plain, document: `<root><item><c a="x"/></item><item><c a="x"/></item></root>`,
			want: []string{`value "x" is not valid for xs:int`, `value "x" is not valid for xs:int`},
		},
		{
			name: "values that differ from the fixed one", attribute: `<xs:attribute name="a" type="xs:int" fixed="7"/>`,
			document: `<root><item a="8"/><item a="8"/></root>`,
			want:     []string{`has value "8"; expected fixed value "7"`, `has value "8"; expected fixed value "7"`},
		},
		{
			name: "two nodes in one field and an equal value in the other constraint", attribute: plain,
			document: `<root><item a="1"><c a="7"/></item><item><c a="7"/></item></root>`,
			want:     []string{`identity constraint "K1", field 1: selects multiple nodes`, `duplicate value for identity constraint "K2"`},
		},
		{
			name: "two nodes in one field and a keyref to the other constraint", attribute: plain,
			document: `<root><item a="1"><c a="7"/></item><ref to="7"/></root>`,
			want:     []string{`identity constraint "K1", field 1: selects multiple nodes`},
		},
	} {
		for _, admission := range []struct{ name, particle string }{
			{name: "attribute use", particle: `<xs:attribute ref="a"/>`},
			{name: "strict wildcard", particle: `<xs:anyAttribute namespace="##local" processContents="strict"/>`},
			{name: "lax wildcard", particle: `<xs:anyAttribute namespace="##local" processContents="lax"/>`},
		} {
			t.Run(test.name+"/"+admission.name, func(t *testing.T) {
				session, err := newSessionForTest(identityFieldAttributeSchema(t, test.attribute, admission.particle), Options{})
				if err != nil {
					t.Fatal(err)
				}
				got := xsderrors.Flatten(session.Validate(strings.NewReader(test.document)))
				if len(got) != len(test.want) {
					t.Fatalf("diagnostics = %q, want %d", got, len(test.want))
				}
				for i, fact := range test.want {
					if !strings.Contains(got[i].Error(), fact) {
						t.Errorf("diagnostic %q lacks %q", got[i], fact)
					}
				}
			})
		}
	}
}
