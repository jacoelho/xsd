package validate

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

const fuzzValidateSchema = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
    xmlns:t="urn:fuzz" targetNamespace="urn:fuzz" elementFormDefault="qualified">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" type="t:Item" minOccurs="0" maxOccurs="unbounded"/>
        <xs:element ref="t:head" minOccurs="0" maxOccurs="unbounded"/>
        <xs:element name="link" minOccurs="0" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="to" type="xs:int"/>
            <xs:attribute name="refs" type="xs:IDREFS"/>
          </xs:complexType>
        </xs:element>
        <xs:element name="all" type="t:All" minOccurs="0"/>
        <xs:element name="open" type="t:Open" minOccurs="0" maxOccurs="unbounded"/>
      </xs:sequence>
      <xs:attribute name="version" type="xs:string" fixed="1"/>
      <xs:attribute name="mode" type="xs:token" default="plain"/>
    </xs:complexType>
    <xs:key name="itemKey"><xs:selector xpath="t:item"/><xs:field xpath="@id"/></xs:key>
    <xs:keyref name="linkRef" refer="t:itemKey"><xs:selector xpath="t:link"/><xs:field xpath="@to"/></xs:keyref>
    <xs:unique name="headValue"><xs:selector xpath=".//t:head | .//t:member"/><xs:field xpath="."/></xs:unique>
    <xs:unique name="openAttribute"><xs:selector xpath="t:open"/><xs:field xpath="@*"/></xs:unique>
    <xs:unique name="itemTypeAndName"><xs:selector xpath="t:item"/><xs:field xpath="@xsi:type"/><xs:field xpath="t:name"/></xs:unique>
  </xs:element>
  <xs:complexType name="Item">
    <xs:sequence>
      <xs:element name="name" type="xs:string" nillable="true" minOccurs="0"/>
      <xs:element name="count" type="xs:int" default="1" minOccurs="0"/>
      <xs:element name="kind" type="xs:token" fixed="plain" minOccurs="0"/>
    </xs:sequence>
    <xs:attribute name="id" type="xs:int" use="required"/>
    <xs:attribute name="uid" type="xs:ID"/>
  </xs:complexType>
  <xs:complexType name="BigItem">
    <xs:complexContent>
      <xs:extension base="t:Item">
        <xs:sequence><xs:element name="extra" type="xs:date" minOccurs="0"/></xs:sequence>
      </xs:extension>
    </xs:complexContent>
  </xs:complexType>
  <xs:element name="head" type="xs:string"/>
  <xs:element name="member" type="xs:string" substitutionGroup="t:head"/>
  <xs:complexType name="All">
    <xs:all>
      <xs:element name="a" type="xs:int"/>
      <xs:element name="b" type="xs:boolean" minOccurs="0"/>
    </xs:all>
  </xs:complexType>
  <xs:complexType name="Open">
    <xs:sequence>
      <xs:any namespace="##other" processContents="lax" minOccurs="0"/>
      <xs:any namespace="##targetNamespace" processContents="strict" minOccurs="0"/>
      <xs:any namespace="##local" processContents="skip" minOccurs="0" maxOccurs="unbounded"/>
    </xs:sequence>
    <xs:anyAttribute namespace="##any" processContents="lax"/>
  </xs:complexType>
  <xs:attribute name="flag" type="xs:boolean"/>
</xs:schema>`

const fuzzValidateNamespaces = `xmlns:t="urn:fuzz" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`

var fuzzValidateSeeds = []string{
	`<t:root ` + fuzzValidateNamespaces + `/>`,
	`<t:root ` + fuzzValidateNamespaces + ` version="1" mode="x"><t:item id="1" uid="a"><t:name>n</t:name><t:count/><t:kind>plain</t:kind></t:item><t:link to="1" refs="a"/></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:item id="1"/><t:item id="1"/><t:link to="2" refs="missing"/></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:item id="x"/><t:item id="y"/><t:item id="1" uid="a"/><t:item id="2" uid="a"/></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + ` version="2"><t:item id="1"><t:name xsi:nil="true"/><t:kind>other</t:kind></t:item><t:item id="2" xsi:type="t:BigItem"><t:name>n</t:name><t:extra>2001-01-01</t:extra></t:item><t:item id="3" xsi:type="t:BigItem"><t:name>n</t:name><t:extra>no</t:extra></t:item></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:head>a</t:head><t:member>a</t:member><t:head>b</t:head></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:all><t:b>true</t:b><t:a>1</t:a></t:all></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:all><t:b>maybe</t:b><t:b>true</t:b></t:all></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:open t:flag="true"><o:any xmlns:o="urn:other" id="1"/><t:head>h</t:head><local a="1"><x/></local></t:open><t:open t:flag="true"/><t:open t:flag="2" other="1"/></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:item/><t:unknown/><t:link to=""/><t:all/></t:root>`,
	`<t:root ` + fuzzValidateNamespaces + `><t:item id="1"><t:name>n</t:name></t:root>`,
	`<other/>`,
}

// FuzzValidateNeverPanics validates each document with every stopping point
// MaxErrors 1 to 7 and the default give, once through a session reused across
// inputs and once through the pool. A result must be made only of diagnostics,
// none of them internal, each validation or unsupported one located, and the
// two routes must agree.
func FuzzValidateNeverPanics(f *testing.F) {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(fuzzValidateSchema))})
	if err != nil {
		f.Fatal(err)
	}
	for i, seed := range fuzzValidateSeeds {
		f.Add(seed, uint8(i))
		f.Add(seed, uint8(1))
	}
	pool := NewSessionPool(rt)
	var sessions [8]*Session
	for maxErrors := range sessions {
		sessions[maxErrors], err = pool.NewSession(Options{MaxErrors: maxErrors})
		if err != nil {
			f.Fatal(err)
		}
	}
	f.Fuzz(func(t *testing.T, doc string, limit uint8) {
		if len(doc) > 4096 {
			t.Skip()
		}
		maxErrors := int(limit % 8)
		reused := sessions[maxErrors].Validate(strings.NewReader(doc))
		requireLocatedDiagnostics(t, reused, doc)
		pooled := pool.Validate(strings.NewReader(doc), Options{MaxErrors: maxErrors})
		requireLocatedDiagnostics(t, pooled, doc)
		if errorText(reused) != errorText(pooled) {
			t.Fatalf("MaxErrors %d: a reused session reports %q and the pool %q for %q", maxErrors, errorText(reused), errorText(pooled), doc)
		}
	})
}

func requireLocatedDiagnostics(t *testing.T, err error, doc string) {
	t.Helper()
	for _, leaf := range xsderrors.Flatten(err) {
		diagnostic, ok := errors.AsType[*xsderrors.Error](leaf)
		if !ok {
			t.Fatalf("result leaf %T %q is not a diagnostic for %q", leaf, leaf, doc)
		}
		switch diagnostic.Category() {
		case xsderrors.CategoryInternal, xsderrors.CategorySchema:
			t.Fatalf("%s diagnostic %s %q for %q", diagnostic.Category(), diagnostic.Code(), diagnostic.Message(), doc)
		case xsderrors.CategoryValidation, xsderrors.CategoryUnsupported:
			if diagnostic.Path() == "" || diagnostic.Line() <= 0 {
				t.Fatalf("unlocated %s diagnostic %q for %q", diagnostic.Code(), diagnostic.Message(), doc)
			}
		}
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
