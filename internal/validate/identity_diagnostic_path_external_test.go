package validate_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestIdentityDiagnosticsUseSelectedElementPaths(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="item"><xs:complexType><xs:sequence>
      <xs:element name="value" type="xs:string" maxOccurs="2"/>
    </xs:sequence></xs:complexType></xs:element></xs:sequence></xs:complexType>
    <xs:unique name="values"><xs:selector xpath="item"/><xs:field xpath="value"/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	err := pool.Validate(strings.NewReader(`<root><item><value>a</value><value>b</value></item></root>`), validate.Options{})
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Code() != xsderrors.CodeValidationIdentity {
		t.Fatalf("Validate() error = %v, want identity diagnostic", err)
	}
	if xerr.Path() != "/root/item" {
		t.Fatalf("identity diagnostic path = %q, want /root/item", xerr.Path())
	}

	const duplicateSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="a"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
      <xs:element name="b"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="ids"><xs:selector xpath="a|b"/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`
	pool = validate.NewSessionPool(compileSchema(t, duplicateSchema))
	err = pool.Validate(strings.NewReader(`<root><a id="same"/><b id="same"/></root>`), validate.Options{})
	xerr, ok = errors.AsType[*xsderrors.Error](err)
	if !ok || xerr.Code() != xsderrors.CodeValidationIdentity {
		t.Fatalf("Validate(duplicate) error = %v, want identity diagnostic", err)
	}
	if xerr.Path() != "/root/b" || !strings.Contains(xerr.Message(), "first seen at /root/a") {
		t.Fatalf("duplicate diagnostic = path %q message %q", xerr.Path(), xerr.Message())
	}
}

func TestIdentityDiagnosticsRetainDocumentPaths(t *testing.T) {
	t.Run("duplicate ID", func(t *testing.T) {
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="a"><xs:complexType><xs:attribute name="id" type="xs:ID" use="required"/></xs:complexType></xs:element>
    <xs:element name="b"><xs:complexType><xs:attribute name="id" type="xs:ID" use="required"/></xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))
		session, err := pool.NewSession(validate.Options{})
		if err != nil {
			t.Fatal(err)
		}
		err = session.Validate(strings.NewReader(`<root><a id="same"/><b id="same"/></root>`))
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || xerr.Path() != "/root/b" || !strings.Contains(xerr.Message(), "first seen at /root/a") {
			t.Fatalf("duplicate ID diagnostic = %v", err)
		}
		message := err.Error()
		reuseErr := session.Validate(strings.NewReader(`<root><a id="one"/><b id="two"/></root>`))
		if reuseErr != nil {
			t.Fatalf("session reuse after duplicate ID: %v", reuseErr)
		}
		if err.Error() != message {
			t.Fatal("returned duplicate ID diagnostic changed after session reset")
		}
	})

	t.Run("unresolved IDREF", func(t *testing.T) {
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="ref"><xs:complexType><xs:attribute name="id" type="xs:IDREF" use="required"/></xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))
		err := pool.Validate(strings.NewReader(`<root><ref id="missing"/></root>`), validate.Options{})
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || xerr.Path() != "/root/ref" || !strings.Contains(xerr.Message(), `IDREF "missing" does not match any xs:ID value`) {
			t.Fatalf("IDREF diagnostic = %v", err)
		}
	})

	t.Run("unresolved keyref", func(t *testing.T) {
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="key" minOccurs="0"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
      <xs:element name="ref"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="ids"><xs:selector xpath="key"/><xs:field xpath="@id"/></xs:key>
    <xs:keyref name="refs" refer="ids"><xs:selector xpath="ref"/><xs:field xpath="@id"/></xs:keyref>
  </xs:element>
</xs:schema>`))
		err := pool.Validate(strings.NewReader(`<root><ref id="missing"/></root>`), validate.Options{})
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || xerr.Path() != "/root/ref" || !strings.Contains(xerr.Message(), `keyref value does not match any value of referenced identity constraint "ids"`) {
			t.Fatalf("keyref diagnostic = %v", err)
		}
	})

	t.Run("expanded unknown names", func(t *testing.T) {
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:any processContents="lax" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
    <xs:unique name="values"><xs:selector xpath="*"/><xs:field xpath="."/></xs:unique>
  </xs:element>
</xs:schema>`))
		namespace := "urn:" + strings.Repeat("u", 100)
		doc := fmt.Sprintf(
			`<root xmlns:p="%s" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema"><p:a xsi:type="xs:string">same</p:a><p:b xsi:type="xs:string">same</p:b></root>`,
			namespace,
		)
		err := pool.Validate(strings.NewReader(doc), validate.Options{})
		xerr, ok := errors.AsType[*xsderrors.Error](err)
		wantPath := "/root/{" + namespace + "}b"
		wantFirst := "first seen at /root/{" + namespace + "}a"
		if !ok || xerr.Path() != wantPath || !strings.Contains(xerr.Message(), wantFirst) {
			t.Fatalf("expanded-name duplicate diagnostic = %v", err)
		}
	})
}
