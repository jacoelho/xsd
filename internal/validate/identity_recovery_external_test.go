package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestFailedAssessmentSuppressesNillableKeyError(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="code" type="xs:int" nillable="true"/></xs:sequence></xs:complexType>
    <xs:key name="codes"><xs:selector xpath="."/><xs:field xpath="code"/></xs:key>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, doc := range []string{
		`<root><code>not-an-int</code></root>`,
		`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><code xsi:nil="bogus">1</code></root>`,
	} {
		err := pool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: 0})
		if err == nil {
			t.Fatalf("Validate(%s) succeeded", doc)
		}
		if errorTreeContains(err, "a key field must not select a nillable element declaration") {
			t.Fatalf("Validate(%s) error = %v, want no secondary nillable-key error", doc, err)
		}
	}

	const attributeSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="code"><xs:simpleContent><xs:extension base="xs:int"><xs:attribute name="required" use="required"/></xs:extension></xs:simpleContent></xs:complexType>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="code" type="code" nillable="true"/></xs:sequence></xs:complexType>
    <xs:key name="codes"><xs:selector xpath="."/><xs:field xpath="code"/></xs:key>
  </xs:element>
</xs:schema>`
	attributePool := validate.NewSessionPool(compileSchema(t, attributeSchema))
	err := attributePool.Validate(strings.NewReader(`<root><code>1</code></root>`), validate.Options{MaxErrors: 0})
	if err == nil {
		t.Fatal("Validate(missing required attribute) succeeded")
	}
	if errorTreeContains(err, "a key field must not select a nillable element declaration") {
		t.Fatalf("Validate(missing required attribute) error = %v, want no secondary nillable-key error", err)
	}

	const complexSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="code" nillable="true"><xs:complexType><xs:sequence>
      <xs:element name="value" type="xs:int"/>
    </xs:sequence></xs:complexType></xs:element></xs:sequence></xs:complexType>
    <xs:key name="codes"><xs:selector xpath="."/><xs:field xpath="code"/></xs:key>
  </xs:element>
</xs:schema>`
	complexPool := validate.NewSessionPool(compileSchema(t, complexSchema))
	for _, doc := range []string{
		`<root><code><value>1</value></code></root>`,
		`<root><code><value>not-an-int</value></code></root>`,
	} {
		err = complexPool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: 0})
		if err == nil || !errorTreeContains(err, "without a simple value") {
			t.Fatalf("Validate(%s) error = %v, want complex-field identity error", doc, err)
		}
		if errorTreeContains(err, "a key field must not select a nillable element declaration") {
			t.Fatalf("Validate(%s) error = %v, want no nillable-key error for an unqualified sequence", doc, err)
		}
	}

	const incompleteKeySchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="row"><xs:complexType><xs:sequence>
      <xs:element name="code" type="xs:string" nillable="true" minOccurs="0"/>
      <xs:element name="other" type="xs:string" minOccurs="0"/>
    </xs:sequence></xs:complexType></xs:element></xs:sequence></xs:complexType>
    <xs:key name="codes"><xs:selector xpath="row"/><xs:field xpath="code"/><xs:field xpath="other"/></xs:key>
  </xs:element>
</xs:schema>`
	incompleteKeyPool := validate.NewSessionPool(compileSchema(t, incompleteKeySchema))
	err = incompleteKeyPool.Validate(strings.NewReader(`<root><row><code>present</code></row></root>`), validate.Options{MaxErrors: 0})
	if err == nil || !errorTreeContains(err, "a key requires a value, but the selected node is absent or nilled") {
		t.Fatalf("Validate(incomplete key) error = %v, want missing-field error", err)
	}
	if errorTreeContains(err, "a key field must not select a nillable element declaration") {
		t.Fatalf("Validate(incomplete key) error = %v, want no nillable-key error for an unqualified sequence", err)
	}
}

func errorTreeContains(err error, text string) bool {
	if err == nil {
		return false
	}
	if strings.Contains(err.Error(), text) {
		return true
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if errorTreeContains(child, text) {
				return true
			}
		}
	}
	return false
}

func errorTreeLeafCount(err error) int {
	if err == nil {
		return 0
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		count := 0
		for _, child := range many.Unwrap() {
			count += errorTreeLeafCount(child)
		}
		return count
	}
	return 1
}

func TestIdentityCaptureDoesNotDuplicateXSIStartDiagnostics(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root" nillable="true">
    <xs:complexType><xs:sequence>
      <xs:element name="child" type="xs:string" nillable="true" minOccurs="0"/>
      <xs:element name="number" type="xs:int" minOccurs="0"/>
    </xs:sequence></xs:complexType>
    <xs:unique name="nilValue"><xs:selector xpath="."/><xs:field xpath="@xsi:nil"/></xs:unique>
    <xs:unique name="typeValue"><xs:selector xpath="."/><xs:field xpath="@xsi:type"/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	tests := []struct {
		name string
		doc  string
		text string
	}{
		{name: "selected nil", doc: `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="bogus"/>`, text: `xsi:nil has value "bogus"; expected one of ["true", "false", "1", "0"]`},
		{name: "unselected nil", doc: `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><child xsi:nil="bogus"/></root>`, text: `xsi:nil has value "bogus"; expected one of ["true", "false", "1", "0"]`},
		{name: "selected type", doc: `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="p:Missing"/>`, text: "xsi:type"},
		{name: "unselected type", doc: `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><child xsi:type="p:Missing"/></root>`, text: "xsi:type"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			validationErr := pool.Validate(strings.NewReader(test.doc), validate.Options{MaxErrors: 0})
			if validationErr == nil || !errorTreeContains(validationErr, test.text) {
				t.Fatalf("Validate() error = %v, want %q", validationErr, test.text)
			}
			if count := errorTreeLeafCount(validationErr); count != 1 {
				t.Fatalf("Validate() errors = %d, want 1: %v", count, validationErr)
			}
		})
	}

	err := pool.Validate(strings.NewReader(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="bogus"><number>not-an-int</number></root>`),
		validate.Options{MaxErrors: 2})

	if count := errorTreeLeafCount(err); count != 2 {
		t.Fatalf("Validate(MaxErrors=2) errors = %d, want 2: %v", count, err)
	}
	if !errorTreeContains(err, "invalid simple content") {
		t.Fatalf("Validate(MaxErrors=2) error = %v, want later facet diagnostic", err)
	}
}

func TestInvalidXSIHintURIUnderIdentityFieldReportsOneDiagnostic(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:simpleType name="URIs"><xs:list itemType="xs:anyURI"/></xs:simpleType>
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="source"><xs:complexType/></xs:element>
      <xs:element name="ref" minOccurs="0"><xs:complexType>
        <xs:attribute name="single" type="xs:anyURI" use="required"/>
        <xs:attribute name="many" type="URIs" use="required"/>
      </xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="noNamespace"><xs:selector xpath="source"/><xs:field xpath="@xsi:noNamespaceSchemaLocation"/></xs:key>
    <xs:keyref name="noNamespaceRef" refer="noNamespace"><xs:selector xpath="ref"/><xs:field xpath="@single"/></xs:keyref>
    <xs:key name="locations"><xs:selector xpath="source"/><xs:field xpath="@xsi:schemaLocation"/></xs:key>
    <xs:keyref name="locationsRef" refer="locations"><xs:selector xpath="ref"/><xs:field xpath="@many"/></xs:keyref>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))

	for _, test := range []struct {
		name string
		doc  string
		text string
	}{
		{
			name: "invalid schemaLocation item",
			doc:  `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><source xsi:noNamespaceSchemaLocation="one.xsd" xsi:schemaLocation="urn:a %zz"/></root>`,
			text: `invalid xsi:schemaLocation URI "%zz"`,
		},
		{
			name: "invalid noNamespaceSchemaLocation",
			doc:  `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><source xsi:noNamespaceSchemaLocation="http://[bad]/" xsi:schemaLocation="urn:a a.xsd"/></root>`,
			text: `invalid xsi:noNamespaceSchemaLocation URI "http://[bad]/"`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := pool.Validate(strings.NewReader(test.doc), validate.Options{MaxErrors: 10})
			expectValidationCode(t, err, xsderrors.CodeValidationAttribute)
			if count := errorTreeLeafCount(err); count != 1 || !errorTreeContains(err, test.text) {
				t.Fatalf("Validate() error = %v, want one %q diagnostic", err, test.text)
			}
		})
	}
}

func TestXSIStartAssessmentIsAttributeOrderIndependent(t *testing.T) {
	tests := []struct {
		name        string
		schema      string
		documents   [2]string
		diagnostics []string
	}{
		{
			name: "valid nil survives invalid type",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string" nillable="true"/>
</xs:schema>`,
			documents: [2]string{
				`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="true" xsi:type="p:Missing">value</root>`,
				`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="p:Missing" xsi:nil="true">value</root>`,
			},
			diagnostics: []string{"xsi:type", `an element with xsi:nil="true" must have no text or child elements`},
		},
		{
			name: "valid type survives invalid nil",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:decimal" nillable="true"/>
</xs:schema>`,
			documents: [2]string{
				`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xsi:nil="bogus" xsi:type="xs:int">1.5</root>`,
				`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xsi:type="xs:int" xsi:nil="bogus">1.5</root>`,
			},
			diagnostics: []string{`xsi:nil has value "bogus"; expected one of ["true", "false", "1", "0"]`, "invalid simple content"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := validate.NewSessionPool(compileSchema(t, test.schema))
			session, err := pool.NewSession(validate.Options{MaxErrors: 2})
			if err != nil {
				t.Fatalf("NewSession() error = %v", err)
			}
			var got [2]error
			for i, document := range test.documents {
				got[i] = session.Validate(strings.NewReader(document))
				if count := errorTreeLeafCount(got[i]); count != len(test.diagnostics) {
					t.Fatalf("Validate(document %d) errors = %d, want %d: %v", i, count, len(test.diagnostics), got[i])
				}
				for _, diagnostic := range test.diagnostics {
					if !errorTreeContains(got[i], diagnostic) {
						t.Fatalf("Validate(document %d) error = %v, want %q", i, got[i], diagnostic)
					}
				}
			}
			if got[0].Error() != got[1].Error() {
				t.Fatalf("attribute permutations produced different diagnostics:\nfirst:  %v\nsecond: %v", got[0], got[1])
			}
		})
	}
}

func TestOwnedIdentityFailureSuppressesOuterNillableKeyError(t *testing.T) {
	const selfKeySchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string" nillable="true">
    <xs:key name="self"><xs:selector xpath="."/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`
	selfKeyPool := validate.NewSessionPool(compileSchema(t, selfKeySchema))
	for _, test := range []struct{ document, diagnostic string }{
		{`<root>value</root>`, "a key field must not select a nillable element declaration"},
		{`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:nil="true"/>`, "a key requires a value, but the selected node is absent or nilled"},
	} {
		validationErr := selfKeyPool.Validate(strings.NewReader(test.document), validate.Options{})
		if !errorTreeContains(validationErr, test.diagnostic) {
			t.Fatalf("Validate(self key %s) error = %v, want %q", test.document, validationErr, test.diagnostic)
		}
	}

	const schemaTemplate = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="code" nillable="true">
        <xs:complexType><xs:simpleContent><xs:extension base="xs:string">
          <xs:attribute name="id" type="xs:string"/>
        </xs:extension></xs:simpleContent></xs:complexType>
        <xs:key name="inner"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:key>
      </xs:element>
    </xs:sequence></xs:complexType>
    %s
  </xs:element>
</xs:schema>`
	outerKeys := []struct {
		name string
		key  string
	}{
		{name: "ancestor selection", key: `<xs:key name="outer"><xs:selector xpath="."/><xs:field xpath="code"/></xs:key>`},
		{name: "selected element", key: `<xs:key name="outer"><xs:selector xpath="code"/><xs:field xpath="."/></xs:key>`},
	}
	for _, outer := range outerKeys {
		t.Run(outer.name, func(t *testing.T) {
			xsdText := strings.Replace(schemaTemplate, "%s", outer.key, 1)
			pool := validate.NewSessionPool(compileSchema(t, xsdText))
			session, err := pool.NewSession(validate.Options{MaxErrors: 2})
			if err != nil {
				t.Fatalf("NewSession() error = %v", err)
			}

			validationErr := session.Validate(strings.NewReader(`<root><code>value</code></root>`))
			if !errorTreeContains(validationErr, "a key requires a value, but the selected node is absent or nilled") {
				t.Fatalf("Validate(missing inner key) error = %v, want missing-field error", validationErr)
			}
			if errorTreeContains(validationErr, "a key field must not select a nillable element declaration") {
				t.Fatalf("Validate(missing inner key) error = %v, want no secondary nillable-key error", validationErr)
			}
			if count := errorTreeLeafCount(validationErr); count != 1 {
				t.Fatalf("Validate(missing inner key) errors = %d, want 1: %v", count, validationErr)
			}

			validationErr = session.Validate(strings.NewReader(`<root><code id="present">value</code></root>`))
			if !errorTreeContains(validationErr, "a key field must not select a nillable element declaration") {
				t.Fatalf("Validate(valid inner key) error = %v, want nillable-key error", validationErr)
			}
			if errorTreeContains(validationErr, "a key requires a value, but the selected node is absent or nilled") {
				t.Fatalf("Validate(valid inner key) error = %v, stale missing-field state", validationErr)
			}
		})
	}

	const keyrefSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="code" nillable="true">
        <xs:complexType><xs:simpleContent><xs:extension base="xs:string">
          <xs:attribute name="id" type="xs:string" use="required"/>
          <xs:attribute name="ref" type="xs:string" use="required"/>
        </xs:extension></xs:simpleContent></xs:complexType>
        <xs:key name="inner"><xs:selector xpath="."/><xs:field xpath="@id"/></xs:key>
        <xs:keyref name="innerRef" refer="inner"><xs:selector xpath="."/><xs:field xpath="@ref"/></xs:keyref>
      </xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="outer"><xs:selector xpath="code"/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, keyrefSchema))
	validationErr := pool.Validate(strings.NewReader(`<root><code id="one" ref="two">value</code></root>`),
		validate.Options{MaxErrors: 2})

	if !errorTreeContains(validationErr, `keyref value does not match any value of referenced identity constraint "inner"`) {
		t.Fatalf("Validate(unresolved inner keyref) error = %v, want keyref error", validationErr)
	}
	if errorTreeContains(validationErr, "a key field must not select a nillable element declaration") {
		t.Fatalf("Validate(unresolved inner keyref) error = %v, want no secondary nillable-key error", validationErr)
	}
}

func TestIdentityRecoveryDoesNotReclassifyMatchedNodesAsMissing(t *testing.T) {
	xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="row"><xs:complexType><xs:sequence><xs:element name="good" minOccurs="0"/></xs:sequence></xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:key name="k"><xs:selector xpath="row"/><xs:field xpath="bad"/></xs:key>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	err := pool.Validate(strings.NewReader(`<root><row><bad/></row></root>`), validate.Options{MaxErrors: 10})
	expectValidationCode(t, err, xsderrors.CodeValidationElement)
	if strings.Contains(err.Error(), "a key requires a value, but the selected node is absent or nilled") {
		t.Fatalf("Validate() added missing-field cascade after recovery: %v", err)
	}
}

func TestInvalidTypedIdentityFieldsDoNotBecomeMissingFields(t *testing.T) {
	for _, test := range []struct {
		name     string
		schema   string
		instance string
	}{
		{
			name: "element value",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="row" type="xs:int"/></xs:sequence></xs:complexType>
    <xs:key name="k"><xs:selector xpath="row"/><xs:field xpath="."/></xs:key>
  </xs:element>
</xs:schema>`,
			instance: `<root><row>bad</row></root>`,
		},
		{
			name: "attribute value",
			schema: `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:attribute name="code" type="xs:int"/></xs:complexType>
    <xs:key name="k"><xs:selector xpath="."/><xs:field xpath="@code"/></xs:key>
  </xs:element>
</xs:schema>`,
			instance: `<root code="bad"/>`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool := validate.NewSessionPool(compileSchema(t, test.schema))
			err := pool.Validate(strings.NewReader(test.instance), validate.Options{MaxErrors: 10})
			expectValidationCode(t, err, xsderrors.CodeValidationFacet)
			if strings.Contains(err.Error(), "a key requires a value, but the selected node is absent or nilled") {
				t.Fatalf("Validate() added missing-field cascade after invalid typed value: %v", err)
			}
		})
	}
}
