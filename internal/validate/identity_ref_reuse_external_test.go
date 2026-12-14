package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestLargeIdentityReferenceListsPreserveOrderAndReleaseClosedScopes(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="g" maxOccurs="unbounded">
      <xs:complexType><xs:sequence>
        <xs:element name="id" type="xs:ID"/>
        <xs:element name="ref" type="xs:IDREF" maxOccurs="unbounded"/>
      </xs:sequence></xs:complexType>
      <xs:key name="ids"><xs:selector xpath="id"/><xs:field xpath="."/></xs:key>
      <xs:keyref name="refs" refer="ids"><xs:selector xpath="ref"/><xs:field xpath="."/></xs:keyref>
    </xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	const references = 8194
	// Both groups' IDs and IDREFs stay live. Only the second group's key
	// and keyrefs are still live at the peak.
	const peak = 3 * (1 + references)
	pool := compileIdentityDispatchPool(t, xsdText)
	group := func(id string, n int) string {
		return "<g><id>" + id + "</id>\n" + strings.Repeat("<ref>"+id+"</ref>\n", n) + "</g>"
	}
	valid := "<root>" + group("a", references) + group("b", references) + "</root>"
	expectValidationCode(t, pool.Validate(strings.NewReader(valid), validate.Options{MaxIdentityEntries: peak - 1}), xsderrors.CodeValidationLimit)
	session, err := pool.NewSession(validate.Options{MaxIdentityEntries: peak, MaxErrors: 7})
	if err != nil {
		t.Fatal(err)
	}
	const hit, miss = "<ref>a</ref>\n", "<ref>b</ref>\n"
	invalid := "<root><g><id>a</id>\n" + strings.Repeat(hit, 4095) + miss + miss + strings.Repeat(hit, 4095) + miss + miss + "</g></root>"
	diagnostics := xsderrors.Flatten(session.Validate(strings.NewReader(invalid)))
	wantLines := []int{4097, 4098, 8194, 8195, 4097, 4098, 8194}
	if len(diagnostics) != len(wantLines) {
		t.Fatalf("diagnostics = %v, want four keyref and three IDREF errors", diagnostics)
	}
	for i, line := range wantLines {
		code := xsderrors.CodeValidationIdentity
		if i >= 4 {
			code = xsderrors.CodeValidationType
		}
		d, ok := errors.AsType[*xsderrors.Error](diagnostics[i])
		if !ok || d.Code() != code || d.Line() != int64(line) || d.Path() != "/root/g/ref" {
			t.Fatalf("diagnostic %d = %v, want %s on line %d at /root/g/ref", i, diagnostics[i], code, line)
		}
	}
	if err := session.Validate(strings.NewReader(valid)); err != nil {
		t.Fatalf("exact entry limit after a diagnostic stop: %v", err)
	}
}

func TestIdentityReferencesSurviveNestedScopeReuse(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="root"><xs:complexType><xs:choice minOccurs="0" maxOccurs="unbounded">
<xs:element ref="root"/><xs:element name="row"><xs:complexType><xs:attribute name="id" type="xs:string"/><xs:attribute name="ref" type="xs:string"/></xs:complexType></xs:element>
</xs:choice></xs:complexType>
<xs:key name="k"><xs:selector xpath="row"/><xs:field xpath="@id"/></xs:key>
<xs:keyref name="r" refer="k"><xs:selector xpath="row"/><xs:field xpath="@ref"/></xs:keyref>
</xs:element></xs:schema>`
	pool := compileIdentityDispatchPool(t, xsdText)
	session, err := pool.NewSession(validate.Options{MaxErrors: 1})
	if err != nil {
		t.Fatal(err)
	}
	const children = `<root><row id="child" ref="child"/></root><root><row id="sibling" ref="sibling"/></root>`
	const valid = `<root><row id="parent" ref="parent"/>` + children + `</root>`
	for range 2 {
		if validateErr := session.Validate(strings.NewReader(valid)); validateErr != nil {
			t.Fatal(validateErr)
		}
	}
	err = session.Validate(strings.NewReader(`<root><row id="parent" ref="missing"/>` + children + `</root>`))
	diagnostics := xsderrors.Flatten(err)
	if len(diagnostics) != 1 {
		t.Fatalf("parent unresolved reference: %v", err)
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](diagnostics[0])
	if !ok || diagnostic.Code() != xsderrors.CodeValidationIdentity || diagnostic.Path() != "/root/row" {
		t.Fatalf("parent unresolved reference lost its location: %v", err)
	}
	snapshot := err.Error()
	if validateErr := session.Validate(strings.NewReader(`<root><root><row id="child" ref="missing"/></root></root>`)); validateErr == nil {
		t.Fatal("unresolved child reference accepted")
	}
	if validateErr := session.Validate(strings.NewReader(valid)); validateErr != nil {
		t.Fatalf("reuse after nested reference failure: %v", validateErr)
	}
	if err.Error() != snapshot || diagnostic.Path() != "/root/row" {
		t.Fatal("later session reuse changed a returned diagnostic")
	}
}
