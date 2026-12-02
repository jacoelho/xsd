package validate_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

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
		short, long = 16, 512 << 10
		values      = 200_000
		// Reading a 512 KiB namespace name once for each of 200,000 values
		// takes several seconds. The allowance covers what a long name does
		// cost: reading its declarations.
		factor, allowance = 3, 300 * time.Millisecond
	)
	tests := []struct {
		name string
		body string
		want int
	}{
		{name: "enumerated QName", body: strings.Repeat("<colour>t:red</colour>", values)},
		{name: "enumerated QName in a second namespace", body: strings.Repeat("<colour>o:red</colour>", values)},
		{name: "NOTATION", body: strings.Repeat(`<image format="t:png"/>`, values)},
		{name: "xsi:type", body: strings.Repeat(`<item xsi:type="t:derived"/>`, values)},
		{name: "list of QNames in two namespaces the schema does not name", body: "<list>" + strings.Repeat("x:a y:a ", values/2) + "</list>", want: 1},
	}
	elapsed := func(t *testing.T, length int, body string, want int) time.Duration {
		t.Helper()
		target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
		pool := validate.NewSessionPool(compileSchema(t, nameWorkSchema(target, other)))
		document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other +
			`" xmlns:x="` + namespaceOfLength('x', length) + `" xmlns:y="` + namespaceOfLength('y', length) +
			`" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + body + "</root>"
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document), validate.Options{})
			took := time.Since(start)
			if got := len(xsderrors.Flatten(err)); got != want {
				t.Fatalf("Validate reported %d diagnostics, want %d: %v", got, want, err)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withShort := elapsed(t, short, test.body, test.want)
			withLong := elapsed(t, long, test.body, test.want)
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d values took %v with %d-byte namespace names and %v with %d-byte ones, want at most %d times as long plus %v",
					values, withLong, long, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte names: %v, %d-byte names: %v", short, withShort, long, withLong)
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
		short, long = 16, 512 << 10
		rows        = 100_000
		// Reading a 512 KiB namespace name once for each of 200,000
		// attributes takes several seconds. The allowance covers what a long
		// name does cost: reading its declarations.
		factor, allowance = 3, 300 * time.Millisecond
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
	}{
		{name: "declared attributes", row: `<row t:a="1" t:b="2"/>`},
		{name: "declared attributes under a field of nine namespace tests", identity: namespaceTests.String(), row: `<row t:a="1" t:b="2"/>`},
		{name: "attributes the schema does not name", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" t:y="2"/>`},
		{name: "attributes the schema does not name under a field of nine namespace tests", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, identity: namespaceTests.String(), row: `<row t:x="1" t:y="2"/>`},
		{name: "attributes of one local name in two namespaces", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" o:x="2"/>`},
		{name: "attributes of one local name under two prefixes of one namespace and a third of another", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: `<row t:x="1" o:x="2" p:y="3"/>`},
		{name: "seventeen attributes of one namespace", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: "<row" + wide("t", "t") + "/>"},
		{name: "seventeen attributes that alternate between two namespaces", wildcard: `<xs:anyAttribute namespace="##any" processContents="lax"/>`, row: "<row" + wide("t", "o") + "/>"},
	}
	elapsed := func(t *testing.T, length int, wildcard, identity, row string) time.Duration {
		t.Helper()
		target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
		pool := validate.NewSessionPool(compileSchema(t, attributeNameWorkSchema(target, wildcard, identity)))
		document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `" xmlns:p="` + other + `">` + strings.Repeat(row, rows) + "</root>"
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document), validate.Options{})
			took := time.Since(start)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withShort := elapsed(t, short, test.wildcard, test.identity, test.row)
			withLong := elapsed(t, long, test.wildcard, test.identity, test.row)
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d rows of two attributes took %v with a %d-byte namespace name and %v with a %d-byte one, want at most %d times as long plus %v",
					rows, withLong, long, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte name: %v, %d-byte name: %v", short, withShort, long, withLong)
		})
	}
}

func TestWorkForANameTheReaderDoesNotCacheDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		short, long = 16, 512 << 10
		rows        = 50_000
		// The reader holds no symbol for a local name of more than 256 bytes.
		// Reading a 512 KiB namespace name once for each of 50,000 names
		// takes more than half a second. The allowance covers what a long
		// name does cost: reading its declarations.
		factor, allowance = 3, 300 * time.Millisecond
	)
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
	elapsed := func(t *testing.T, length int, content, rowType, row string) time.Duration {
		t.Helper()
		target := namespaceOfLength('t', length)
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="`+target+`" targetNamespace="`+target+
			`" elementFormDefault="qualified" attributeFormDefault="qualified"><xs:element name="root"><xs:complexType><xs:sequence>`+content+
			`</xs:sequence></xs:complexType></xs:element>`+rowType+`</xs:schema>`))
		document := `<root xmlns="` + target + `" xmlns:t="` + target + `">` + strings.Repeat(row, rows) + "</root>"
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document), validate.Options{})
			took := time.Since(start)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withShort := elapsed(t, short, test.content, test.rowType, test.row)
			withLong := elapsed(t, long, test.content, test.rowType, test.row)
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d rows took %v with a %d-byte namespace name and %v with a %d-byte one, want at most %d times as long plus %v",
					rows, withLong, long, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte name: %v, %d-byte name: %v", short, withShort, long, withLong)
		})
	}
}

func TestRetainedPathWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		short, long = 16, 512 << 10
		ids         = 50_000
		// An ID keeps the path of its element, whose segments are written
		// with their namespace when the schema does not know the element.
		// Comparing two 512 KiB namespace names once for each of 50,000 IDs
		// takes more than a second. The allowance covers what a long name
		// does cost: reading its declarations.
		factor, allowance = 3, 300 * time.Millisecond
	)
	tests := []struct {
		name string
		// row holds one ID, written %d.
		row string
	}{
		{name: "siblings that alternate between two namespaces", row: `<t:x t:id="a%[1]d"/><o:x t:id="b%[1]d"/>`},
		{name: "an element of one namespace inside one of another", row: `<t:x><o:x t:id="a%[1]d"/><o:x t:id="b%[1]d"/></t:x>`},
		{name: "siblings under two prefixes of one namespace", row: `<o:x t:id="a%[1]d"/><p:x t:id="b%[1]d"/>`},
	}
	elapsed := func(t *testing.T, length int, row string) time.Duration {
		t.Helper()
		target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
		pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="`+target+`" elementFormDefault="qualified" attributeFormDefault="qualified">
  <xs:attribute name="id" type="xs:ID"/>
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:any namespace="##any" processContents="lax" minOccurs="0" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))
		var document strings.Builder
		document.WriteString(`<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `" xmlns:p="` + other + `">`)
		for i := range ids / 2 {
			fmt.Fprintf(&document, row, i)
		}
		document.WriteString("</root>")
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document.String()), validate.Options{})
			took := time.Since(start)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withShort := elapsed(t, short, test.row)
			withLong := elapsed(t, long, test.row)
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d IDs took %v with %d-byte namespace names and %v with %d-byte ones, want at most %d times as long plus %v",
					ids, withLong, long, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte names: %v, %d-byte names: %v", short, withShort, long, withLong)
		})
	}
}

func TestWildcardWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		short, long = 16, 512 << 10
		rows        = 100_000
		// Comparing a 512 KiB namespace name with the names of a wildcard
		// once for each of 100,000 elements or 200,000 attributes takes
		// seconds. The allowance covers what a long name does cost: reading
		// its declarations.
		factor, allowance = 3, 300 * time.Millisecond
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
	elapsed := func(t *testing.T, length int, schema func(target, other string) string, row string) time.Duration {
		t.Helper()
		target, other := namespaceOfLength('t', length), namespaceOfLength('o', length)
		pool := validate.NewSessionPool(compileSchema(t, schema(target, other)))
		document := `<root xmlns="` + target + `" xmlns:t="` + target + `" xmlns:o="` + other + `">` + strings.Repeat(row, rows) + "</root>"
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document), validate.Options{})
			took := time.Since(start)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withShort := elapsed(t, short, test.schema, test.row)
			withLong := elapsed(t, long, test.schema, test.row)
			if withLong > factor*withShort+allowance {
				t.Fatalf("%d rows took %v with %d-byte namespace names and %v with %d-byte ones, want at most %d times as long plus %v",
					rows, withLong, long, withShort, short, factor, allowance)
			}
			t.Logf("%d-byte names: %v, %d-byte names: %v", short, withShort, long, withLong)
		})
	}
}

func TestExpectedContentWorkDoesNotGrowWithNamespaceLength(t *testing.T) {
	const (
		short, long = 16, 1 << 20
		diagnostics = 400
		// Each diagnostic lists what a choice of 255 elements in two
		// namespaces admits. Ordering those by the text of two 1 MiB
		// namespace names for each of 400 diagnostics takes seconds.
		factor, allowance = 3, 300 * time.Millisecond
	)
	elapsed := func(t *testing.T, length int) time.Duration {
		t.Helper()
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
		document := `<root xmlns="` + target + `">` + strings.Repeat("<row><unexpected/></row>", diagnostics) + "</root>"
		best := time.Duration(-1)
		for range 3 {
			start := time.Now()
			err := pool.Validate(strings.NewReader(document), validate.Options{MaxErrors: diagnostics})
			took := time.Since(start)
			if reported, ok := errors.AsType[*xsderrors.Errors](err); !ok || reported.Len() != diagnostics {
				t.Fatalf("Validate: %v, want %d diagnostics", err, diagnostics)
			}
			if best < 0 || took < best {
				best = took
			}
		}
		return best
	}
	withShort := elapsed(t, short)
	withLong := elapsed(t, long)
	if withLong > factor*withShort+allowance {
		t.Fatalf("%d diagnostics took %v with %d-byte namespace names and %v with %d-byte ones, want at most %d times as long plus %v",
			diagnostics, withLong, long, withShort, short, factor, allowance)
	}
	t.Logf("%d-byte names: %v, %d-byte names: %v", short, withShort, long, withLong)
}
