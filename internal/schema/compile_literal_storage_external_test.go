package schema_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func enumeratedPatternSchema(pattern string, literals int) string {
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="base"><xs:restriction base="xs:string">
    <xs:pattern value="` + pattern + `"/>
  </xs:restriction></xs:simpleType>
  <xs:simpleType name="enumerated"><xs:restriction base="base">
`)
	for literal := range literals {
		xsdText.WriteString(`    <xs:enumeration value="`)
		for bit := range 11 {
			xsdText.WriteByte("ab"[literal>>bit&1])
		}
		xsdText.WriteString("\"/>\n")
	}
	xsdText.WriteString(`  </xs:restriction></xs:simpleType>
  <xs:element name="root" type="enumerated"/>
</xs:schema>`)
	return xsdText.String()
}

func compileAllocatedBytes(t *testing.T, xsdText string) uint64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("literals.xsd", []byte(xsdText))}); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestCompileLiteralsReuseMatcherStorage(t *testing.T) {
	// The pattern compiles to the general matcher with 80,000 tracked states,
	// about 320 KiB of match storage. The bound allows 16 KiB for each literal.
	const (
		pattern  = "(a|b){1,20000}"
		literals = 2_000
		bound    = literals * 16 << 10
	)
	without := compileAllocatedBytes(t, enumeratedPatternSchema(pattern, 0))
	with := compileAllocatedBytes(t, enumeratedPatternSchema(pattern, literals))
	if with > without+bound {
		t.Fatalf("%d literals allocated %d bytes more than none, want at most %d", literals, with-without, bound)
	}
}
