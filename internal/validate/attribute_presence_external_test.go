package validate_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func attributePresenceSchema(uses int, required ...int) string {
	var schema strings.Builder
	schema.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="e" minOccurs="0" maxOccurs="unbounded"><xs:complexType>`)
	for i := range uses {
		use := "optional"
		for _, index := range required {
			if index == i {
				use = "required"
			}
		}
		fmt.Fprintf(&schema, `<xs:attribute name="a%d" type="xs:string" use="%s"/>`, i, use)
	}
	schema.WriteString(`</xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	return schema.String()
}

func attributePresenceDocument(elements ...[]int) string {
	var document strings.Builder
	document.WriteString("<root>")
	for _, attributes := range elements {
		document.WriteString("<e")
		for _, index := range attributes {
			fmt.Fprintf(&document, ` a%d="x"`, index)
		}
		document.WriteString("/>")
	}
	document.WriteString("</root>")
	return document.String()
}

func missingAttributeDiagnostics(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	diagnostics, ok := errors.AsType[*xsderrors.Errors](err)
	if !ok {
		t.Fatalf("Validate() = %v, want diagnostics", err)
	}
	for i := range diagnostics.Len() {
		diagnostic, ok := errors.AsType[*xsderrors.Error](diagnostics.At(i))
		if !ok || diagnostic.Code() != xsderrors.CodeValidationAttribute {
			t.Fatalf("Validate() diagnostic %d = %v, want %s", i, diagnostics.At(i), xsderrors.CodeValidationAttribute)
		}
	}
	return diagnostics.Len()
}

func TestAttributePresenceAllocatesNothingPerElement(t *testing.T) {
	const uses = 5_000
	for _, test := range []struct {
		name     string
		required []int
	}{
		{name: "one required use", required: []int{uses - 1}},
		{name: "no use that is read", required: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool := validate.NewSessionPool(compileSchema(t, attributePresenceSchema(uses, test.required...)))
			allocations := func(elements int) float64 {
				document := attributePresenceDocument(slicesRepeat([]int{uses - 1}, elements)...)
				reader := strings.NewReader(document)
				return testing.AllocsPerRun(10, func() {
					reader.Reset(document)
					if err := pool.Validate(reader, validate.Options{}); err != nil {
						t.Fatalf("Validate() = %v, want valid", err)
					}
				})
			}
			if short, long := allocations(1_000), allocations(2_000); short != long {
				t.Errorf("a document of 2,000 elements allocates %v times and one of 1,000 elements %v times, want the same", long, short)
			}
		})
	}
}

func slicesRepeat(element []int, count int) [][]int {
	elements := make([][]int, count)
	for i := range elements {
		elements[i] = element
	}
	return elements
}

func TestRequiredAttributePresenceIsReadForEachElement(t *testing.T) {
	t.Parallel()

	for _, uses := range []int{64, 65, 5_000} {
		t.Run(fmt.Sprint(uses), func(t *testing.T) {
			t.Parallel()

			first, last := 0, uses-1
			pool := validate.NewSessionPool(compileSchema(t, attributePresenceSchema(uses, first, last)))
			for _, test := range []struct {
				name     string
				elements [][]int
				missing  int
			}{
				{name: "every element carries both", elements: [][]int{{first, last}, {last, 1, first}, {first, last}}},
				{name: "an element after a complete one carries neither", elements: [][]int{{first, last}, {1}}, missing: 2},
				{name: "each element carries what the one before omitted", elements: [][]int{{last}, {first}, {last}}, missing: 3},
				{name: "the only element carries neither after a complete document", elements: [][]int{{}}, missing: 2},
				{name: "every element carries both after a document that omitted them", elements: [][]int{{last, first}, {first, last}}},
			} {
				err := pool.Validate(strings.NewReader(attributePresenceDocument(test.elements...)), validate.Options{})
				if got := missingAttributeDiagnostics(t, err); got != test.missing {
					t.Errorf("%s: Validate() = %v, want %d missing required attributes", test.name, err, test.missing)
				}
			}
		})
	}
}
