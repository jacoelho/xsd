package schema_test

import (
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

func TestIdentityFieldCandidatesOfANameTestAreOrderedByConstraintFieldAndSteps(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:any processContents="lax" minOccurs="0" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
    <xs:unique name="first">
      <xs:selector xpath=".//*"/>
      <xs:field xpath="a/b/@x | @x"/>
      <xs:field xpath="a/b/c/@x | a/@x | @x | a/@y"/>
    </xs:unique>
    <xs:unique name="second">
      <xs:selector xpath=".//*"/>
      <xs:field xpath="c/@x | .//a/b/@x | @x | .//@x | b/@x"/>
    </xs:unique>
  </xs:element>
</xs:schema>`
	rt, err := publishSchema(compiledCompilerRuntime(t, xsdText).RuntimeForTest())
	if err != nil {
		t.Fatalf("publish schema: %v", err)
	}
	attribute := func(local string) schema.IdentityFieldDispatchReads {
		name, known := rt.ResolveName("", local).QName()
		if !known {
			t.Fatalf("the schema does not name %q", local)
		}
		return rt.IdentityDispatch().AttributeExact(name)
	}

	type candidate struct {
		constraint schema.IdentityConstraintID
		field      int
		steps      int
	}
	fields := attribute("x")
	var got []candidate
	for index := range fields.Len() {
		field, ok := fields.At(index)
		if !ok {
			t.Fatalf("candidate %d is missing", index)
		}
		got = append(got, candidate{constraint: field.Constraint(), field: field.Field(), steps: len(field.Path().StepNamesForTest())})
	}
	want := []candidate{
		{0, 0, 0}, {0, 0, 2},
		{0, 1, 0}, {0, 1, 1}, {0, 1, 3},
		{1, 0, 0}, {1, 0, 0}, {1, 0, 1}, {1, 0, 1}, {1, 0, 2},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("candidates of @x as constraint, field and steps = %v, want %v", got, want)
	}
	if got := fields.WidestConstraintRun(); got != 5 {
		t.Fatalf("WidestConstraintRun() of @x = %d, want the 5 candidates of each constraint", got)
	}
	if got := fields.ForConstraint(1).WidestConstraintRun(); got != 5 {
		t.Fatalf("WidestConstraintRun() of the candidates of one constraint = %d, want the 5 of its name test", got)
	}
	if got := attribute("y").WidestConstraintRun(); got != 1 {
		t.Fatalf("WidestConstraintRun() of @y = %d, want 1", got)
	}
	if got := (schema.IdentityFieldDispatchReads{}).WidestConstraintRun(); got != 0 {
		t.Fatalf("WidestConstraintRun() of no candidates = %d, want 0", got)
	}
}
