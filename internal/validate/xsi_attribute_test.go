package validate

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestParseXSINil(t *testing.T) {
	t.Parallel()

	tests := []struct {
		lexical string
		value   bool
		ok      bool
	}{
		{"true", true, true},
		{"false", false, true},
		{"1", true, true},
		{"0", false, true},
		{" true ", true, true},
		{"\ttrue\n", true, true},
		{"yes", false, false},
		{"tr\tue", false, false},
		{"TRUE", false, false},
		{"", false, false},
	}
	for _, tt := range tests {
		isNil, ok := parseXSINil(tt.lexical)
		if isNil != tt.value || ok != tt.ok {
			t.Errorf("ParseXSINil(%q) = (%v, %v), want (%v, %v)", tt.lexical, isNil, ok, tt.value, tt.ok)
		}
	}
}

func TestXSIStartIndexesUseExpandedNames(t *testing.T) {
	attrs := []xmlstream.Attr{
		{Name: xml.Name{Local: "nil"}},
		{Name: xml.Name{Space: "urn:other", Local: "type"}},
		{Name: xml.Name{Space: vocab.XSINamespaceURI, Local: "type"}},
		{Name: xml.Name{Space: vocab.XSINamespaceURI, Local: "nil"}},
	}
	if got := indexXSIStart(attrs[:2]); got.typ >= 0 || got.nilAttr >= 0 {
		t.Fatalf("unqualified nil or foreign type treated as XSI: %+v", got)
	}
	if got := indexXSIStart(attrs); got.typ != 2 || got.nilAttr != 3 {
		t.Fatalf("XSI attributes at %+v, want type at 2 and nil at 3", got)
	}
}

func TestResolveXSITypeReportsUnknownType(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	for _, lexical := range []string{"p:Missing", "Missing"} {
		t.Run(lexical, func(t *testing.T) {
			t.Parallel()

			_, err := resolveXSIType(
				rt,
				lexical,
				func(prefix string) (value.Namespace, error) {
					if prefix != "" && prefix != "p" {
						return value.Namespace{}, value.ErrUnresolvedQName
					}
					return value.Namespace{URI: "urn:missing", ID: 1}, nil
				},
			)
			want := "validation.type: xsi:type \"" + lexical + "\" resolves to \"{urn:missing}Missing\", but no global type declaration is available"
			if err == nil || err.Error() != want {
				t.Fatalf("resolveXSIType(%q) error = %v, want %q", lexical, err, want)
			}
			expectXSDCode(t, err, xsderrors.CodeValidationType)
		})
	}
}

func TestSessionStartOwnsXSITypeAndNilPolicy(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    targetNamespace="urn:t" xmlns:t="urn:t" elementFormDefault="qualified">
  <xs:complexType name="Base"/>
  <xs:complexType name="Derived">
    <xs:complexContent><xs:extension base="t:Base"/></xs:complexContent>
  </xs:complexType>
  <xs:complexType name="TypeBlockedBase" block="extension"/>
  <xs:complexType name="TypeBlockedDerived">
    <xs:complexContent><xs:extension base="t:TypeBlockedBase"/></xs:complexContent>
  </xs:complexType>
  <xs:element name="allowed" type="t:Base" nillable="true" block="substitution"/>
  <xs:element name="blocked" type="t:Base" block="extension"/>
  <xs:element name="typeBlocked" type="t:TypeBlockedBase"/>
</xs:schema>`
	rt, err := compileSources([]source.Source{
		source.Bytes("schema.xsd", []byte(xsdText)),
	})

	if err != nil {
		t.Fatal(err)
	}
	s, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	const namespaces = `xmlns:t="urn:t" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	err = s.Validate(strings.NewReader(`<t:allowed ` + namespaces + ` xsi:type="t:Derived" xsi:nil="true"/>`))
	if err != nil {
		t.Fatalf("valid xsi:type/xsi:nil: %v", err)
	}
	err = s.Validate(strings.NewReader(`<t:blocked ` + namespaces + ` xsi:type="t:Derived"/>`))
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	err = s.Validate(strings.NewReader(`<t:typeBlocked ` + namespaces + ` xsi:type="t:TypeBlockedDerived"/>`))
	expectXSDCode(t, err, xsderrors.CodeValidationType)
}

// Structures 3.3.4 Element Locally Valid (Element) 4.3 and Type Derivation OK
// (Complex) 1 block xsi:type separately; the message names the declaration
// when both block the same method.
func TestXSITypeBlockNamesBlockingComponent(t *testing.T) {
	t.Parallel()

	const (
		byDeclaration = `xsi:type "Ext" uses extension, which the element declaration blocks`
		byType        = `xsi:type "Ext" uses extension, which declared type "Base" blocks`
	)
	for _, test := range []struct {
		name, schemaAttr, elementAttr, typeAttr, want string
	}{
		{name: "neither", want: ""},
		{name: "element", elementAttr: `block="extension"`, want: byDeclaration},
		{name: "type", typeAttr: `block="extension"`, want: byType},
		{name: "blockDefault on type", schemaAttr: `blockDefault="extension"`, elementAttr: `block=""`, want: byType},
		{name: "blockDefault on element", schemaAttr: `blockDefault="extension"`, typeAttr: `block=""`, want: byDeclaration},
		{name: "both", elementAttr: `block="extension"`, typeAttr: `block="extension"`, want: byDeclaration},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" `+test.schemaAttr+`>
  <xs:complexType name="Base" `+test.typeAttr+`><xs:sequence/></xs:complexType>
  <xs:complexType name="Ext"><xs:complexContent><xs:extension base="Base"/></xs:complexContent></xs:complexType>
  <xs:element name="root" type="Base" `+test.elementAttr+`/>
</xs:schema>`)
			err := NewSessionPool(rt).Validate(strings.NewReader(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="Ext"/>`), Options{})
			if test.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want valid", err)
				}
				return
			}
			var x *xsderrors.Error
			if !errors.As(err, &x) || x.Code() != xsderrors.CodeValidationType || x.Message() != test.want {
				t.Fatalf("Validate() = %v, want %s %q", err, xsderrors.CodeValidationType, test.want)
			}
		})
	}
}
