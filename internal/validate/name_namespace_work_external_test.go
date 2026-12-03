package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/timeratio"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

// validating returns a workload that validates document against pool, which
// must report want diagnostics.
func validating(t *testing.T, pool *validate.SessionPool, document string, options validate.Options, want int) func() {
	t.Helper()
	return func() {
		err := pool.Validate(strings.NewReader(document), options)
		if got := len(xsderrors.Flatten(err)); got != want {
			t.Fatalf("Validate reported %d diagnostics, want %d: %v", got, want, err)
		}
	}
}

// requireValidationTimeIndependentOfNamespaceLength holds the validation
// that validation returns for the given number of rows under namespace names
// of long bytes to two control validations, which together do the work that
// validation is allowed (timeratio.WithinControls): one row under the long
// names, which reads their declarations, and all the rows under 256-byte
// names, which a diagnostic quotes as much of as it quotes of the long ones.
func requireValidationTimeIndependentOfNamespaceLength(t *testing.T, long, rows int, validation func(length, rows int) func()) {
	t.Helper()
	const short = 256
	timeratio.WithinControls(t, validation(long, rows), validation(long, 1), validation(short, rows))
}

// namespaceOfLength returns a namespace name of length bytes that differs
// from every other one of its length in its last byte alone, so that telling
// two of them apart by their bytes reads them whole.
func namespaceOfLength(last byte, length int) string {
	return "urn:" + strings.Repeat("n", length-5) + string(last)
}

func nameWorkSchema(target, other string) string {
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="` + target + `" xmlns:o="` + other + `" targetNamespace="` + target + `" elementFormDefault="qualified">
  <xs:notation name="png" public="image/png"/>
  <xs:simpleType name="colour"><xs:restriction base="xs:QName">
    <xs:enumeration value="t:red"/><xs:enumeration value="o:red"/>
  </xs:restriction></xs:simpleType>
  <xs:simpleType name="format"><xs:restriction base="xs:NOTATION"><xs:enumeration value="t:png"/></xs:restriction></xs:simpleType>
  <xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>
  <xs:complexType name="base"/>
  <xs:complexType name="derived"><xs:complexContent><xs:extension base="t:base"/></xs:complexContent></xs:complexType>
  <xs:element name="root"><xs:complexType><xs:choice maxOccurs="unbounded">
    <xs:element name="colour" type="t:colour"/>
    <xs:element name="image"><xs:complexType><xs:attribute name="format" type="t:format"/></xs:complexType></xs:element>
    <xs:element name="item" type="t:base"/>
    <xs:element name="list" type="t:names" fixed="a"/>
  </xs:choice></xs:complexType></xs:element>
</xs:schema>`
}

func TestNameValueWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long   = 512 << 10
		values = 200_000
	)
	tests := []struct {
		name string
		body func(values int) string
		want int
	}{
		{name: "enumerated QName", body: func(values int) string { return strings.Repeat("<colour>t:red</colour>", values) }},
		{name: "enumerated QName in a second namespace", body: func(values int) string { return strings.Repeat("<colour>o:red</colour>", values) }},
		{name: "NOTATION", body: func(values int) string { return strings.Repeat(`<image format="t:png"/>`, values) }},
		{name: "xsi:type", body: func(values int) string { return strings.Repeat(`<item xsi:type="t:derived"/>`, values) }},
		{name: "list of QNames in two namespaces the schema does not name", body: func(values int) string {
			return "<list>" + strings.Repeat("x:a y:a ", (values+1)/2) + "</list>"
		}, want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireValidationTimeIndependentOfNamespaceLength(t, long, values, func(length, values int) func() {
				target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
				pool := validate.NewSessionPool(compileSchema(t, nameWorkSchema(target, other)))
				document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other +
					`" xmlns:x="` + namespaceOfLength('x', length) + `" xmlns:y="` + namespaceOfLength('y', length) +
					`" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + test.body(values) + "</root>"
				return validating(t, pool, document, validate.Options{}, test.want)
			})
		})
	}
}

func attributeNameWorkSchema(target, attributeWildcard, identity string) string {
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="` + target + `" targetNamespace="` + target + `" elementFormDefault="qualified" attributeFormDefault="qualified">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="row" maxOccurs="unbounded"><xs:complexType>
      <xs:attribute name="a" type="xs:string"/><xs:attribute name="b" type="xs:string"/>` + attributeWildcard + `
    </xs:complexType></xs:element>
  </xs:sequence></xs:complexType>` + identity + `</xs:element>
</xs:schema>`
}

func TestAttributeNameWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long = 512 << 10
		// A row of the test is a number of start tags that carry 200,000
		// attributes between them, or 170,000.
		narrowRows, wideRows = 100_000, 10_000
	)
	var namespaceTests strings.Builder
	namespaceTests.WriteString(`<xs:unique name="u"><xs:selector xpath="t:row"/><xs:field`)
	for i := range 9 {
		namespaceTests.WriteString(` xmlns:o` + string(rune('0'+i)) + `="urn:o` + string(rune('0'+i)) + `"`)
	}
	namespaceTests.WriteString(` xpath="@o0:*|@o1:*|@o2:*|@o3:*|@o4:*|@o5:*|@o6:*|@o7:*|@o8:*"/></xs:unique>`)
	// wide returns seventeen attributes, one more than the reader compares
	// pairwise for duplicates, under the two prefixes in turn.
	wide := func(first, second string) string {
		var b strings.Builder
		for i := range 17 {
			fmt.Fprintf(&b, ` %s:w%d="1"`, []string{first, second}[i%2], i)
		}
		return b.String()
	}
	tests := []struct {
		name     string
		wildcard string
		identity string
		row      string
		rows     int
	}{
		{name: "declared attributes", row: `<row t:a="1" t:b="2"/>`, rows: narrowRows},
		{name: "declared attributes under a field of nine namespace tests", identity: namespaceTests.String(), row: `<row t:a="1" t:b="2"/>`, rows: narrowRows},
		{name: "attributes the schema does not name", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" t:y="2"/>`, rows: narrowRows},
		{name: "attributes the schema does not name under a field of nine namespace tests", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, identity: namespaceTests.String(), row: `<row t:x="1" t:y="2"/>`, rows: narrowRows},
		{name: "attributes of one local name in two namespaces", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" o:x="2"/>`, rows: narrowRows},
		{name: "attributes of one local name under two prefixes of one namespace and a third of another", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" o:x="2" p:y="3"/>`, rows: narrowRows},
		{name: "seventeen attributes of one namespace", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: "<row" + wide("t", "t") + "/>", rows: wideRows},
		{name: "seventeen attributes that alternate between two namespaces", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: "<row" + wide("t", "o") + "/>", rows: wideRows},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireValidationTimeIndependentOfNamespaceLength(t, long, test.rows, func(length, rows int) func() {
				target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
				pool := validate.NewSessionPool(compileSchema(t, attributeNameWorkSchema(target, test.wildcard, test.identity)))
				document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `" xmlns:p="` + other + `">` + strings.Repeat(test.row, rows) + "</root>"
				return validating(t, pool, document, validate.Options{}, 0)
			})
		})
	}
}

func TestWorkForANameTheReaderDoesNotCacheDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long = 512 << 10
		rows = 50_000
	)
	// The reader holds no symbol for a local name of more than 256 bytes.
	local := strings.Repeat("e", 257)
	const (
		rowElement   = `<xs:element name="row" type="t:row" minOccurs="0" maxOccurs="unbounded"/>`
		laxAttribute = `<xs:complexType name="row"><xs:anyAttribute namespace="##any" processContents="lax"/></xs:complexType>`
	)
	tests := []struct {
		name    string
		content string
		rowType string
		row     string
	}{
		{name: "elements the schema declares", content: `<xs:element name="` + local + `" type="xs:string" minOccurs="0" maxOccurs="unbounded"/>`, row: "<t:" + local + "/>"},
		{name: "elements a lax wildcard admits", content: `<xs:any namespace="##any" processContents="lax" minOccurs="0" maxOccurs="unbounded"/>`, row: "<t:" + local + "/>"},
		{name: "attributes the schema declares", content: rowElement, rowType: `<xs:complexType name="row"><xs:attribute name="` + local + `" type="xs:string"/></xs:complexType>`, row: "<t:row t:" + local + `="1"/>`},
		{name: "attributes a lax wildcard admits", content: rowElement, rowType: laxAttribute, row: "<t:row t:" + local + `="1"/>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireValidationTimeIndependentOfNamespaceLength(t, long, rows, func(length, rows int) func() {
				target := namespaceOfLength('t', length)
				pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="`+target+`" targetNamespace="`+target+
					`" elementFormDefault="qualified" attributeFormDefault="qualified"><xs:element name="root"><xs:complexType><xs:sequence>`+test.content+
					`</xs:sequence></xs:complexType></xs:element>`+test.rowType+`</xs:schema>`))
				document := `<root xmlns="` + target + `" xmlns:t="` + target + `">` + strings.Repeat(test.row, rows) + "</root>"
				return validating(t, pool, document, validate.Options{}, 0)
			})
		})
	}
}

func TestRetainedPathWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long = 512 << 10
		ids  = 50_000
	)
	// An ID keeps the path of its element, whose segments are written with
	// their namespace when the schema does not know the element.
	tests := []struct {
		name string
		// row holds two IDs, each written with %d.
		row string
	}{
		{name: "siblings that alternate between two namespaces", row: `<t:x t:id="a%[1]d"/><o:x t:id="b%[1]d"/>`},
		{name: "an element of one namespace inside one of another", row: `<t:x><o:x t:id="a%[1]d"/><o:x t:id="b%[1]d"/></t:x>`},
		{name: "siblings under two prefixes of one namespace", row: `<o:x t:id="a%[1]d"/><p:x t:id="b%[1]d"/>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireValidationTimeIndependentOfNamespaceLength(t, long, ids/2, func(length, rows int) func() {
				target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
				pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="`+target+`" elementFormDefault="qualified" attributeFormDefault="qualified">
  <xs:attribute name="id" type="xs:ID"/>
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:any namespace="##any" processContents="lax" minOccurs="0" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))
				var document strings.Builder
				document.WriteString(`<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `" xmlns:p="` + other + `">`)
				for i := range rows {
					fmt.Fprintf(&document, test.row, i)
				}
				document.WriteString("</root>")
				return validating(t, pool, document.String(), validate.Options{}, 0)
			})
		})
	}
}

func TestWildcardWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long = 512 << 10
		rows = 100_000
	)
	elements := func(namespaces string) func(target, other string) string {
		return func(target, other string) string {
			return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + target + `" elementFormDefault="qualified">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:any namespace="` + strings.ReplaceAll(namespaces, "OTHER", other) + `" processContents="lax" minOccurs="0" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
		}
	}
	attributes := func(namespaces string) func(target, other string) string {
		return func(target, other string) string {
			return attributeNameWorkSchema(target, `<xs:anyAttribute namespace="`+strings.ReplaceAll(namespaces, "OTHER", other)+`" processContents="lax"/>`, "")
		}
	}
	tests := []struct {
		name   string
		schema func(target, other string) string
		row    string
	}{
		{name: "elements under a wildcard of the target namespace", schema: elements("##targetNamespace"), row: "<t:x/>"},
		{name: "elements under a wildcard of other namespaces", schema: elements("##other"), row: "<o:x/>"},
		{name: "elements under a wildcard of two namespaces", schema: elements("##targetNamespace OTHER"), row: "<o:x/>"},
		{name: "attributes under a wildcard of the target namespace", schema: attributes("##targetNamespace"), row: `<row t:x="1" t:y="2"/>`},
		{name: "attributes under a wildcard of other namespaces", schema: attributes("##other"), row: `<row o:x="1" o:y="2"/>`},
		{name: "attributes under a wildcard of two namespaces", schema: attributes("##targetNamespace OTHER"), row: `<row o:x="1" o:y="2"/>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireValidationTimeIndependentOfNamespaceLength(t, long, rows, func(length, rows int) func() {
				target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
				pool := validate.NewSessionPool(compileSchema(t, test.schema(target, other)))
				document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `">` + strings.Repeat(test.row, rows) + "</root>"
				return validating(t, pool, document, validate.Options{}, 0)
			})
		})
	}
}

func TestExpectedContentWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		long        = 1 << 20
		diagnostics = 400
	)
	// Each diagnostic lists what a choice of 255 elements in two namespaces
	// admits.
	requireValidationTimeIndependentOfNamespaceLength(t, long, diagnostics, func(length, rows int) func() {
		const xs = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" elementFormDefault="qualified"`
		target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
		var imported, main strings.Builder
		imported.WriteString(xs + ` targetNamespace="` + other + `">`)
		main.WriteString(xs + ` xmlns:o="` + other + `" targetNamespace="` + target + `"><xs:import namespace="` + other + `" schemaLocation="other.xsd"/>` +
			`<xs:element name="root"><xs:complexType><xs:sequence><xs:element name="row" maxOccurs="unbounded"><xs:complexType><xs:choice>`)
		for i := range 4 {
			fmt.Fprintf(&imported, `<xs:element name="o%d" type="xs:string"/>`, i)
			fmt.Fprintf(&main, `<xs:element ref="o:o%d"/>`, i)
		}
		imported.WriteString("</xs:schema>")
		for i := 250; i >= 0; i-- {
			fmt.Fprintf(&main, `<xs:element name="e%03d" type="xs:string"/>`, i)
		}
		main.WriteString(`</xs:choice></xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`)
		pool := validate.NewSessionPool(compileSources(t, schema.Options{},
			source.Bytes("other.xsd", []byte(imported.String())), source.Bytes("main.xsd", []byte(main.String()))))
		document := `<root xmlns="` + target + `">` + strings.Repeat("<row><unexpected/></row>", rows) + "</root>"
		return validating(t, pool, document, validate.Options{MaxErrors: rows}, rows)
	})
}
