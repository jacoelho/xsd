package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkValidateSmallInvalidDocument(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, benchmarkSchema))
	doc := `<rows><row code="bad"><id>x</id><name>alpha</name><amount>-1</amount></row></rows>`
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err == nil {
			b.Fatal("Validate() succeeded unexpectedly")
		}
	}
}

func BenchmarkValidateManyRecoverablePathErrors(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `
	<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
	  <xs:element name="rows">
	    <xs:complexType>
	      <xs:sequence>
	        <xs:element name="row" type="xs:int" maxOccurs="unbounded"/>
	      </xs:sequence>
	    </xs:complexType>
	  </xs:element>
	</xs:schema>`))
	doc := `<rows>` + strings.Repeat(`<row>x</row>`, 100) + `</rows>`
	opts := validate.Options{MaxErrors: 100}
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), opts); err == nil {
			b.Fatal("ValidateWithOptions() succeeded")
		}
	}
}

func BenchmarkValidateDuplicateAttributes(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"/></xs:schema>`))
	doc := duplicateAttributeDoc()
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err == nil {
			b.Fatal("Validate() succeeded")
		}
	}
}

const benchmarkDuplicateAttrs = 1000

func duplicateAttributeDoc() string {
	var b strings.Builder
	b.WriteString("<root")
	for i := range benchmarkDuplicateAttrs {
		fmt.Fprintf(&b, ` a%d="%d"`, i, i)
	}
	fmt.Fprintf(&b, ` a%d="dup"/>`, benchmarkDuplicateAttrs-1)
	return b.String()
}
