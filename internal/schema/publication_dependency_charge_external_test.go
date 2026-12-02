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

// unionOfMembersSchema declares members string restrictions, one union that
// names all of them and one element of the union type. The xs:schema start tag
// is alone on line 1.
func unionOfMembersSchema(members int) string {
	var text strings.Builder
	names := make([]string, members)
	text.WriteString("<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\">\n")
	for i := range names {
		names[i] = fmt.Sprintf("M%d", i)
		fmt.Fprintf(&text, "<xs:simpleType name=\"%s\"><xs:restriction base=\"xs:string\"/></xs:simpleType>\n", names[i])
	}
	fmt.Fprintf(&text, "<xs:simpleType name=\"U\"><xs:union memberTypes=\"%s\"/></xs:simpleType>\n", strings.Join(names, " "))
	text.WriteString("<xs:element name=\"root\" type=\"U\"/>\n</xs:schema>")
	return text.String()
}

// dependencyLimitsReportedOnTheSchemaSet counts the MaxSchemaDependencySteps
// values at which text does not compile and the failure is located at the
// start of the document instead of at a component.
func dependencyLimitsReportedOnTheSchemaSet(t *testing.T, text string) int {
	t.Helper()
	count := 0
	for limit := 1; ; limit++ {
		_, err := schema.Compile(schema.Options{MaxSchemaDependencySteps: limit}, []source.Source{source.Bytes("union.xsd", []byte(text))})
		if err == nil {
			return count
		}
		diagnostic, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || diagnostic.Code() != xsderrors.CodeSchemaLimit {
			t.Fatalf("MaxSchemaDependencySteps=%d: error = %v, want a %s diagnostic", limit, err, xsderrors.CodeSchemaLimit)
		}
		if diagnostic.Line() == 1 && diagnostic.Column() == 1 {
			count++
		}
		if limit == 1<<16 {
			t.Fatalf("schema does not compile at MaxSchemaDependencySteps=%d", limit)
		}
	}
}

func TestDependencyLimitExhaustedByUnionMembersIsNotReportedOnTheSchemaSet(t *testing.T) {
	t.Parallel()

	few := dependencyLimitsReportedOnTheSchemaSet(t, unionOfMembersSchema(10))
	many := dependencyLimitsReportedOnTheSchemaSet(t, unionOfMembersSchema(40))
	if few != many {
		t.Errorf("MaxSchemaDependencySteps values reported on the schema set: %d with 10 union members, %d with 40; want equal, since each member is charged once, where the union is compiled", few, many)
	}
}
