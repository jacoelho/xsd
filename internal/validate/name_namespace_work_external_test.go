package validate_test

import (
	"strings"
	"testing"
	"time"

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
