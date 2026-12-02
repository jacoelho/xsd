package schema_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// fixedValueComparisonBytesPerStep is the fixed-value text one
// MaxSchemaDependencySteps step pays for, as docs/RESOURCE_LIMITS.md states.
const fixedValueComparisonBytesPerStep = 4 << 10

// referencedFixedAttribute is a base type's use of the global attribute a, so
// a restriction that restates the attribute compares the declaration's value
// with itself.
const referencedFixedAttribute = `<xs:attribute ref="t:a"/>`

// ownFixedAttribute returns a base type's local attribute with the expanded
// name of the global attribute a and an equal fixed value of its own, so a
// restriction that restates the global attribute compares two values.
func ownFixedAttribute(valueBytes int) string {
	return fmt.Sprintf(`<xs:attribute name="a" form="qualified" type="xs:string" fixed="%s"/>`, strings.Repeat("v", valueBytes))
}

// restatedFixedSchema returns a global attribute a fixed to a value of the
// given length, a base type on line 3 holding baseAttribute, and the given
// number of restrictions, one a line from line 4, that each restate the
// global attribute.
func restatedFixedSchema(restrictions, valueBytes int, baseAttribute string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">` + "\n")
	fmt.Fprintf(&b, `<xs:attribute name="a" type="xs:string" fixed="%s"/>`+"\n", strings.Repeat("v", valueBytes))
	b.WriteString(`<xs:complexType name="B">` + baseAttribute + `</xs:complexType>` + "\n")
	for i := range restrictions {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:complexContent><xs:restriction base="t:B"><xs:attribute ref="t:a"/></xs:restriction></xs:complexContent></xs:complexType>`+"\n", i)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

// restatedFixedElementSchema returns a global element e fixed to a value of
// the given length, a base type holding a local element of the same expanded
// name fixed to an equal value of its own, and the given number of
// restrictions that each reference the global element, so each compares two
// values.
func restatedFixedElementSchema(restrictions, valueBytes int) string {
	value := strings.Repeat("v", valueBytes)
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">`)
	fmt.Fprintf(&b, `<xs:element name="e" type="xs:string" fixed="%s"/>`, value)
	fmt.Fprintf(&b, `<xs:complexType name="B"><xs:sequence><xs:element name="e" form="qualified" type="xs:string" fixed="%s"/></xs:sequence></xs:complexType>`, value)
	for i := range restrictions {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:complexContent><xs:restriction base="t:B"><xs:sequence><xs:element ref="t:e"/></xs:sequence></xs:restriction></xs:complexContent></xs:complexType>`, i)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func leastSteps(t *testing.T, xsdText, option string, set func(*schema.Options, int)) int {
	t.Helper()
	ample := schema.Options{MaxSchemaDependencySteps: oracleCostCeiling, MaxContentModelAnalysisSteps: oracleCostCeiling}
	return leastLimit(t, xsdText, ample, oracleCostLimit{name: option, names: option, set: set})
}

func leastDependencySteps(t *testing.T, xsdText string) int {
	t.Helper()
	return leastSteps(t, xsdText, "MaxSchemaDependencySteps", func(o *schema.Options, n int) { o.MaxSchemaDependencySteps = n })
}

func TestFixedValueComparisonIsCharged(t *testing.T) {
	t.Parallel()

	const restrictions = 64
	t.Run("two values are charged by their length", func(t *testing.T) {
		t.Parallel()
		const valueBytes = 16 * fixedValueComparisonBytesPerStep
		short := leastDependencySteps(t, restatedFixedSchema(restrictions, 1, ownFixedAttribute(1)))
		long := leastDependencySteps(t, restatedFixedSchema(restrictions, valueBytes, ownFixedAttribute(valueBytes)))
		if want := short + restrictions*valueBytes/fixedValueComparisonBytesPerStep; long != want {
			t.Fatalf("%d restrictions restating a fixed value of %d bytes need %d steps, want the %d of a 1-byte value and %d for each comparison: %d", restrictions, valueBytes, long, short, valueBytes/fixedValueComparisonBytesPerStep, want)
		}
	})
	t.Run("a value under one step of text is free", func(t *testing.T) {
		t.Parallel()
		short := leastDependencySteps(t, restatedFixedSchema(restrictions, 1, ownFixedAttribute(1)))
		long := leastDependencySteps(t, restatedFixedSchema(restrictions, fixedValueComparisonBytesPerStep-1, ownFixedAttribute(fixedValueComparisonBytesPerStep-1)))
		if long != short {
			t.Fatalf("%d restrictions restating a fixed value of %d bytes need %d steps, want the %d of a 1-byte value", restrictions, fixedValueComparisonBytesPerStep-1, long, short)
		}
	})
	t.Run("a value compared with itself is free", func(t *testing.T) {
		t.Parallel()
		const valueBytes = 16 * fixedValueComparisonBytesPerStep
		short := leastDependencySteps(t, restatedFixedSchema(restrictions, 1, referencedFixedAttribute))
		long := leastDependencySteps(t, restatedFixedSchema(restrictions, valueBytes, referencedFixedAttribute))
		if long != short {
			t.Fatalf("%d restrictions restating the declaration their base references, fixed to %d bytes, need %d steps, want the %d of a 1-byte value", restrictions, valueBytes, long, short)
		}
	})
	t.Run("two element values are charged to the content-model budget", func(t *testing.T) {
		t.Parallel()
		const valueBytes = 16 * fixedValueComparisonBytesPerStep
		analysis := func(o *schema.Options, n int) { o.MaxContentModelAnalysisSteps = n }
		short := leastSteps(t, restatedFixedElementSchema(restrictions, 1), "MaxContentModelAnalysisSteps", analysis)
		long := leastSteps(t, restatedFixedElementSchema(restrictions, valueBytes), "MaxContentModelAnalysisSteps", analysis)
		if want := short + restrictions*valueBytes/fixedValueComparisonBytesPerStep; long != want {
			t.Fatalf("%d restrictions restating a fixed element value of %d bytes need %d steps, want the %d of a 1-byte value and %d for each comparison: %d", restrictions, valueBytes, long, short, valueBytes/fixedValueComparisonBytesPerStep, want)
		}
	})
	t.Run("the limit is reported at the restating attribute", func(t *testing.T) {
		t.Parallel()
		// One comparison of these values costs 512 steps, more than the limit
		// leaves, so compilation ends at the first one.
		const valueBytes = 512 * fixedValueComparisonBytesPerStep
		limit := leastDependencySteps(t, restatedFixedSchema(1, 1, ownFixedAttribute(1))) + 100
		_, err := schema.Compile(schema.Options{MaxSchemaDependencySteps: limit}, []source.Source{source.Bytes("fixed.xsd", []byte(restatedFixedSchema(1, valueBytes, ownFixedAttribute(valueBytes))))})
		expectDependencyLimit(t, err)
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || diagnostic.Line() != 4 {
			t.Fatalf("limit reported at %v, want line 4, the restriction", err)
		}
	})
}
