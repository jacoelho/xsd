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
