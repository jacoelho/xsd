package validate_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestXSIStartDiagnosticsIdentifyElement(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="child" nillable="true" minOccurs="0"/><xs:element name="required" minOccurs="0"/><xs:any namespace="##other" processContents="lax" minOccurs="0" maxOccurs="unbounded"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, test := range []struct {
		name, child, path string
		code              xsderrors.Code
	}{
		{"invalid nil", `<child xsi:nil="bad"/>`, "/root/child", xsderrors.CodeValidationNil},
		{"empty nil", `<child xsi:nil=""/>`, "/root/child", xsderrors.CodeValidationNil},
		{"empty type", `<child xsi:type=""/>`, "/root/child", xsderrors.CodeValidationType},
		{"not nillable", `<required xsi:nil="true"/>`, "/root/required", xsderrors.CodeValidationNil},
		{"wildcard type", `<o:unknown xsi:type="xs:missing"/>`, "/root/{urn:o}unknown", xsderrors.CodeValidationType},
		{"wildcard nil", `<o:unknown xsi:nil="bad"/>`, "/root/{urn:o}unknown", xsderrors.CodeValidationNil},
		{"child prefix shadow", `<o:unknown xmlns:o="urn:child" xsi:type="xs:missing"/>`, "/root/{urn:child}unknown", xsderrors.CodeValidationType},
		{"child default namespace", `<unknown xmlns="urn:child" xsi:nil="bad"/>`, "/root/{urn:child}unknown", xsderrors.CodeValidationNil},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:o="urn:o">` + "\n  " + test.child + "\n</root>"
			assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: 1}), []startDiagnostic{{test.code, test.path, 2, 3}})
		})
	}
}

func TestXSIStartDiagnosticsPreserveNilBeforeType(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="child" type="xs:string" nillable="true"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, attrs := range []string{
		`xsi:nil="bad" xsi:type="p:Missing"`,
		`xsi:type="p:Missing" xsi:nil="bad"`,
	} {
		t.Run(attrs, func(t *testing.T) {
			doc := `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p="urn:missing">` + "\n  <child " + attrs + "/>\n</root>"
			want := []startDiagnostic{
				{xsderrors.CodeValidationNil, "/root/child", 2, 3},
				{xsderrors.CodeValidationType, "/root/child", 2, 3},
			}
			for _, maxErrors := range []int{1, 2} {
				assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: maxErrors}), want[:maxErrors])
			}
		})
	}
}

func TestDTDDiagnosticReportedOnce(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, compileErr := schema.Compile(schema.Options{}, []source.Source{source.Bytes("dtd.xsd", []byte("\n<!DOCTYPE xs:schema>"+xsdText))})
	for _, test := range []struct {
		name         string
		err          error
		path         string
		line, column int64
	}{
		{"schema", compileErr, "dtd.xsd", 2, 1},
		{"instance", session.Validate(strings.NewReader("\n<!DOCTYPE root><root/>")), "/", 2, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			leaves := xsderrors.Flatten(test.err)
			if len(leaves) != 1 {
				t.Fatalf("diagnostics = %v, want one", leaves)
			}
			diagnostic, ok := errors.AsType[*xsderrors.Error](leaves[0])
			if !ok {
				t.Fatalf("diagnostic = %T, want structured error", leaves[0])
			}
			if diagnostic.Category() != xsderrors.CategoryUnsupported || diagnostic.Code() != xsderrors.CodeUnsupportedDTD {
				t.Fatalf("unexpected diagnostic: %v", diagnostic)
			}
			if diagnostic.Path() != test.path || diagnostic.Line() != test.line || diagnostic.Column() != test.column {
				t.Errorf("location = %s %d:%d, want %s %d:%d", diagnostic.Path(), diagnostic.Line(), diagnostic.Column(), test.path, test.line, test.column)
			}
			if count := strings.Count(test.err.Error(), "DTD declarations are not supported"); count != 1 {
				t.Errorf("DTD message appears %d times: %v", count, test.err)
			}
		})
	}
	if err := session.Validate(strings.NewReader(`<root/>`)); err != nil {
		t.Fatalf("session reuse: %v", err)
	}
}

type diagnosticLocation struct {
	code         xsderrors.Code
	path         string
	line, column int64
}

func diagnosticLocations(t *testing.T, err error) []diagnosticLocation {
	t.Helper()
	var got []diagnosticLocation
	for _, leaf := range xsderrors.Flatten(err) {
		diagnostic, ok := errors.AsType[*xsderrors.Error](leaf)
		if !ok {
			t.Fatalf("diagnostic %T %v is not structured", leaf, leaf)
		}
		got = append(got, diagnosticLocation{diagnostic.Code(), diagnostic.Path(), diagnostic.Line(), diagnostic.Column()})
	}
	return got
}

func requireLocations(t *testing.T, err error, want ...diagnosticLocation) {
	t.Helper()
	got := diagnosticLocations(t, err)
	if len(got) != len(want) {
		t.Fatalf("diagnostics = %+v, want %+v (error %v)", got, want, err)
	}
	for i := range want {
		// Columns are asserted only where the case names one.
		if want[i].column == 0 {
			got[i].column = 0
		}
		if got[i] != want[i] {
			t.Fatalf("diagnostic %d = %+v, want %+v (error %v)", i, got[i], want[i], err)
		}
	}
}

func compileLocationSchema(t *testing.T, xsdText string) *validate.SessionPool {
	t.Helper()
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	return pool
}

func TestUnsupportedValueDiagnosticsAreLocated(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="e" type="xs:ENTITY" minOccurs="0"/>
  </xs:sequence><xs:attribute name="a" type="xs:ENTITY"/></xs:complexType></xs:element>
</xs:schema>`)
	t.Run("attribute", func(t *testing.T) {
		err := pool.Validate(strings.NewReader("<!-- one -->\n<!-- two -->\n<root a=\"x\"/>"), validate.Options{})
		requireLocations(t, err, diagnosticLocation{xsderrors.CodeUnsupportedEntity, "/root", 3, 0})
	})
	t.Run("element content", func(t *testing.T) {
		err := pool.Validate(strings.NewReader("<root>\n<e>x</e>\n</root>"), validate.Options{})
		requireLocations(t, err, diagnosticLocation{xsderrors.CodeUnsupportedEntity, "/root/e", 2, 0})
	})
}

func TestSchemaLocationHintDiagnosticsAreLocatedOnTheElement(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r"><xs:complexType><xs:sequence>
    <xs:element name="a"><xs:complexType><xs:sequence>
      <xs:element name="c" nillable="true" minOccurs="0"/>
    </xs:sequence></xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	const xsi = `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	for _, test := range []struct {
		name, doc string
		want      diagnosticLocation
	}{
		{"invalid schemaLocation item", "<r " + xsi + ">\n<a>\n<c xsi:schemaLocation=\"urn:x %zz\"/>\n</a>\n</r>", diagnosticLocation{xsderrors.CodeValidationAttribute, "/r/a/c", 3, 0}},
		{"invalid noNamespaceSchemaLocation", "<r " + xsi + ">\n<a>\n<c xsi:noNamespaceSchemaLocation=\"%zz\"/>\n</a>\n</r>", diagnosticLocation{xsderrors.CodeValidationAttribute, "/r/a/c", 3, 0}},
		{"root", "<r " + xsi + " xsi:schemaLocation=\"urn:x %zz\">\n<a/>\n</r>", diagnosticLocation{xsderrors.CodeValidationAttribute, "/r", 1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			requireLocations(t, pool.Validate(strings.NewReader(test.doc), validate.Options{}), test.want)
		})
	}
	t.Run("same element as xsi:nil", func(t *testing.T) {
		// Order within one element start is not contractual: compare as a multiset.
		doc := "<r " + xsi + ">\n<a>\n<c xsi:schemaLocation=\"%zz\" xsi:nil=\"bad\"/>\n</a>\n</r>"
		got := diagnosticLocations(t, pool.Validate(strings.NewReader(doc), validate.Options{}))
		slices.SortFunc(got, func(a, b diagnosticLocation) int { return strings.Compare(string(a.code), string(b.code)) })
		want := []diagnosticLocation{
			{xsderrors.CodeValidationAttribute, "/r/a/c", 3, 0},
			{xsderrors.CodeValidationNil, "/r/a/c", 3, 0},
		}
		if len(got) != 2 {
			t.Fatalf("diagnostics = %+v, want %+v", got, want)
		}
		for i := range want {
			got[i].column = 0
			if got[i] != want[i] {
				t.Fatalf("diagnostics = %+v, want %+v", got, want)
			}
		}
	})
}

func TestDocumentEndDiagnosticsAreLocated(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:any processContents="lax" minOccurs="0"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	err := pool.Validate(strings.NewReader("<root>\n<a>\n"), validate.Options{})
	requireLocations(t, err, diagnosticLocation{xsderrors.CodeValidationXML, "/root/a", 3, 0})
	if d, _ := errors.AsType[*xsderrors.Error](err); !strings.Contains(d.Message(), "unclosed element") {
		t.Fatalf("message = %q, want unclosed element", d.Message())
	}
	err = pool.Validate(strings.NewReader(""), validate.Options{})
	got := diagnosticLocations(t, err)
	if len(got) != 1 || got[0].code != xsderrors.CodeValidationXML || got[0].path == "" || got[0].line != 1 {
		t.Fatalf("empty document diagnostics = %+v, want validation.xml with a path and line 1", got)
	}
}

func TestUnexpectedChildStaysLocatedOnTheParent(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="a" minOccurs="0"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	err := pool.Validate(strings.NewReader("<root>\n<b/>\n</root>"), validate.Options{})
	requireLocations(t, err, diagnosticLocation{xsderrors.CodeValidationElement, "/root", 2, 0})
}

func TestAttributePatternLimitIsLocatedOnTheStartTag(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence><xs:element name="e" minOccurs="0"><xs:complexType><xs:attribute name="a"><xs:simpleType><xs:restriction base="xs:string"><xs:pattern value="[a-z]+"/></xs:restriction></xs:simpleType></xs:attribute></xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	doc := "<root>\n<e\n a=\"" + strings.Repeat("a", 1_000) + "\"/>\n</root>"
	err := pool.Validate(strings.NewReader(doc), validate.Options{MaxInstancePatternWork: 10})
	got := diagnosticLocations(t, err)
	if len(got) != 1 || got[0].code != xsderrors.CodeValidationLimit || got[0].path != "/root/e" || got[0].line != 2 {
		t.Fatalf("diagnostics = %+v, want validation.limit on /root/e line 2", got)
	}
}

func TestIdentityDiagnosticsKeepTheirStoredLocation(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence><xs:element name="e" maxOccurs="unbounded"><xs:complexType><xs:attribute name="k" type="xs:string"/></xs:complexType></xs:element></xs:sequence></xs:complexType>
    <xs:key name="keys"><xs:selector xpath="e"/><xs:field xpath="@k"/></xs:key>
  </xs:element>
</xs:schema>`)
	err := pool.Validate(strings.NewReader("<root>\n<e k=\"1\"/>\n<e k=\"1\"/>\n</root>"), validate.Options{})
	requireLocations(t, err, diagnosticLocation{xsderrors.CodeValidationIdentity, "/root/e", 3, 0})
}

func TestPrologueFailureIsLocatedAtTheDocumentStart(t *testing.T) {
	pool := compileLocationSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`)
	got := diagnosticLocations(t, pool.Validate(strings.NewReader("\xff\xfe"), validate.Options{}))
	if len(got) != 1 || got[0].code != xsderrors.CodeUnsupportedNonUTF8 || got[0].path == "" || got[0].line != 1 {
		t.Fatalf("diagnostics = %+v, want unsupported.non_utf8 with a path and line 1", got)
	}
}

func TestInvalidSemanticXSITypeIdentityPreservesLexicalQName(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element name="row" type="xs:string" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
    <xs:unique name="typeValue"><xs:selector xpath="row"/><xs:field xpath="@xsi:type"/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, test := range []struct {
		name, value string
		duplicate   bool
	}{
		{"bound unknown type", "p:Missing", true},
		{"bound non-derived type", "xs:int", true},
		{"malformed QName", "p::Missing", false},
		{"unbound QName", "u:Missing", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := fmt.Sprintf(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:missing">
  <row xsi:type="%s">
  </row>
  <row xsi:type="%s">
  </row>
</root>`, test.value, test.value)
			want := []startDiagnostic{
				{xsderrors.CodeValidationType, "/root/row", 2, 3},
				{xsderrors.CodeValidationType, "/root/row", 4, 3},
			}
			if test.duplicate {
				want = append(want, startDiagnostic{xsderrors.CodeValidationIdentity, "/root/row", 5, 3})
			}
			opts := validate.Options{MaxErrors: 10}
			assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), opts), want)
			session, err := pool.NewSession(opts)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				assertStartDiagnostics(t, session.Validate(strings.NewReader(doc)), want)
				if reuseErr := session.Validate(strings.NewReader(`<root><row/></root>`)); reuseErr != nil {
					t.Fatalf("valid document after XSI failure: %v", reuseErr)
				}
			}
			limited, err := pool.NewSession(validate.Options{MaxErrors: 1})
			if err != nil {
				t.Fatal(err)
			}
			assertStartDiagnostics(t, limited.Validate(strings.NewReader(doc)), want[:1])
			malformed := strings.TrimSuffix(doc, "</root>") + "</wrong>"
			requireLocations(t, limited.Validate(strings.NewReader(malformed)), diagnosticLocation{xsderrors.CodeValidationXML, "/root", 6, 1})
			if err := limited.Validate(strings.NewReader(`<root><row/></root>`)); err != nil {
				t.Fatalf("valid document after semantic stop: %v", err)
			}
		})
	}
}

func TestUndeclaredRootXSISelectionOrder(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="declared" type="xs:string"/></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	const namespaces = ` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:missing" `
	for _, test := range []struct {
		name, element, attrs string
		codes                []xsderrors.Code
	}{
		{name: "missing declaration", element: "root", codes: []xsderrors.Code{xsderrors.CodeValidationRoot}},
		{name: "matching root hint", element: "p:root", attrs: `xsi:schemaLocation="urn:missing ignored.xsd"`, codes: []xsderrors.Code{xsderrors.CodeValidationRoot}},
		{name: "selected type before root hint", element: "p:root", attrs: `xsi:type="xs:string" xsi:schemaLocation="urn:missing ignored.xsd"`},
		{name: "unknown type before malformed nil", element: "root", attrs: `xsi:type="p:Missing" xsi:nil="bad"`, codes: []xsderrors.Code{xsderrors.CodeValidationType, xsderrors.CodeValidationNil}},
		// Without a governing declaration xsi:nil="true" has no effect (cvc-elt 3.2).
		{name: "unknown type and true nil", element: "root", attrs: `xsi:type="p:Missing" xsi:nil="true"`, codes: []xsderrors.Code{xsderrors.CodeValidationType}},
		{name: "namespaced unknown type", element: "p:root", attrs: `xsi:type="p:Missing"`, codes: []xsderrors.Code{xsderrors.CodeValidationType}},
		{name: "unknown type after malformed nil spelling", element: "root", attrs: `xsi:nil="bad" xsi:type="p:Missing"`, codes: []xsderrors.Code{xsderrors.CodeValidationType, xsderrors.CodeValidationNil}},
		{name: "type hint before malformed nil", element: "root", attrs: `xsi:type="p:Missing" xsi:nil="bad" xsi:schemaLocation="urn:missing ignored.xsd"`, codes: []xsderrors.Code{xsderrors.CodeValidationType, xsderrors.CodeValidationNil}},
		{name: "selected type and absent nil", element: "root", attrs: `xsi:type="xs:string"`},
		{name: "selected type and false nil", element: "root", attrs: `xsi:type="xs:string" xsi:nil="false"`},
		{name: "selected type and zero nil", element: "root", attrs: `xsi:type="xs:string" xsi:nil="0"`},
		// Without a governing declaration xsi:nil cannot nil the element (cvc-elt 3.2);
		// the selected type alone assesses its content.
		{name: "selected type and true nil", element: "root", attrs: `xsi:type="xs:string" xsi:nil="true"`},
		{name: "selected type and malformed nil", element: "root", attrs: `xsi:type="xs:string" xsi:nil="bad"`, codes: []xsderrors.Code{xsderrors.CodeValidationNil}},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := "<" + test.element + namespaces + test.attrs + "/>"
			var want []startDiagnostic
			for _, code := range test.codes {
				path := "/"
				if code != xsderrors.CodeValidationRoot {
					path = "/root"
					if test.element == "p:root" {
						path = "/{urn:missing}root"
					}
				}
				want = append(want, startDiagnostic{code, path, 1, 1})
			}
			opts := validate.Options{MaxErrors: 10}
			assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), opts), want)
			session, err := pool.NewSession(opts)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				assertStartDiagnostics(t, session.Validate(strings.NewReader(doc)), want)
				if err := session.Validate(strings.NewReader(`<declared>valid</declared>`)); err != nil {
					t.Fatalf("valid document after root assessment: %v", err)
				}
			}
			// The selection diagnostic stays first under a one-error budget.
			assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), validate.Options{MaxErrors: 1}), want[:min(1, len(want))])
		})
	}
}

type startDiagnostic struct {
	code         xsderrors.Code
	path         string
	line, column int64
}

func assertStartDiagnostics(t *testing.T, err error, want []startDiagnostic) {
	t.Helper()
	var got []startDiagnostic
	for i, leaf := range xsderrors.Flatten(err) {
		diagnostic, ok := errors.AsType[*xsderrors.Error](leaf)
		if !ok {
			t.Fatalf("diagnostic %d = %T %v, want structured diagnostic", i, leaf, leaf)
		}
		got = append(got, startDiagnostic{diagnostic.Code(), diagnostic.Path(), diagnostic.Line(), diagnostic.Column()})
		category := xsderrors.CategoryValidation
		if diagnostic.Category() != category || diagnostic.Cause() != nil {
			t.Fatalf("diagnostic %d category/cause = %s/%v, want %s/no cause", i, diagnostic.Category(), diagnostic.Cause(), category)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diagnostics = %+v, want %+v", got, want)
	}
}

func TestElementStartIssueMessagesNameTheirCause(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">
<xs:complexType name="Base" abstract="true"/>
<xs:complexType name="Abstract" abstract="true"><xs:complexContent><xs:extension base="t:Base"/></xs:complexContent></xs:complexType>
<xs:element name="root"><xs:complexType><xs:sequence>
<xs:element name="base" type="t:Base" minOccurs="0" form="qualified"/>
<xs:element name="plain" type="xs:string" minOccurs="0" form="qualified"/>
<xs:element name="fixed" type="xs:string" fixed="v" nillable="true" minOccurs="0" form="qualified"/>
</xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, test := range []struct {
		name, child, message string
		code                 xsderrors.Code
	}{
		{"abstract declared type", `<t:base/>`, `complex type "{urn:t}Base" is abstract; use a concrete derived xsi:type`, xsderrors.CodeValidationType},
		{"abstract xsi:type", `<t:base xsi:type="t:Abstract"/>`, `complex type "{urn:t}Abstract" is abstract; use a concrete derived xsi:type`, xsderrors.CodeValidationType},
		{"not nillable", `<t:plain xsi:nil="true"/>`, `element "{urn:t}plain": xsi:nil is not allowed because the element declaration is not nillable`, xsderrors.CodeValidationNil},
		{"nilled fixed", `<t:fixed xsi:nil="true"/>`, `element "{urn:t}fixed": xsi:nil cannot be true because the element has a fixed value`, xsderrors.CodeValidationNil},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := `<t:root xmlns:t="urn:t" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + test.child + `</t:root>`
			leaves := xsderrors.Flatten(pool.Validate(strings.NewReader(doc), validate.Options{}))
			if len(leaves) != 1 {
				t.Fatalf("diagnostics = %v, want one", leaves)
			}
			var got *xsderrors.Error
			if !errors.As(leaves[0], &got) {
				t.Fatalf("diagnostic %T is not *xsderrors.Error", leaves[0])
			}
			if got.Code() != test.code || got.Message() != test.message {
				t.Fatalf("diagnostic = %s %q, want %s %q", got.Code(), got.Message(), test.code, test.message)
			}
		})
	}
}
