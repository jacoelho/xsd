package validate

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func TestIdentityEvaluationUsesCompiledDispatchForSelectorAndFields(t *testing.T) {
	t.Parallel()

	fixture := compiledIdentityRuntimeForTest(t)
	evaluation := newIdentityEvaluationForTest(fixture.rt)
	if err := evaluation.startElement(identityElementStart{
		context: identityTestContext("/root", 1, 1),
		name:    fixture.elemName,
		element: fixture.elemID,
		mode:    elementAssessed,
	}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}

	elementMatches := evaluation.dispatchElementFieldMatches()
	if len(elementMatches) != 1 || elementMatches[0] != (identityFieldMatch{selection: 0, field: 0}) {
		t.Fatalf("dispatchElementFieldMatches() = %+v, want selection 0 field 0", elementMatches)
	}

	attrMatches := evaluation.dispatchAttributeFieldMatches(attributeFieldName{name: fixture.attrName, known: true})
	if len(attrMatches) != 1 || attrMatches[0] != (identityFieldMatch{selection: 0, field: 0}) {
		t.Fatalf("dispatchAttributeFieldMatches() = %+v, want one deduplicated field match", attrMatches)
	}
	unknownMatches := evaluation.dispatchAttributeFieldMatches(attributeFieldNameOf(fixture.rt.ResolveName("urn:a", "unknown")))
	if len(unknownMatches) != 1 || unknownMatches[0] != (identityFieldMatch{selection: 0, field: 0}) {
		t.Fatalf("dispatchAttributeFieldMatches(unknown) = %+v, want namespace-wildcard match", unknownMatches)
	}
	wrongNamespace := evaluation.dispatchAttributeFieldMatches(attributeFieldNameOf(fixture.rt.ResolveName("urn:other", "unknown")))
	if len(wrongNamespace) != 0 {
		t.Fatalf("dispatchAttributeFieldMatches(wrong namespace) = %+v, want no match", wrongNamespace)
	}
}

func TestCompiledIdentityAttributeFieldPathsMatchExactAndWildcardBranches(t *testing.T) {
	t.Parallel()

	fixture := compiledIdentityRuntimeForTest(t)
	otherAttr, ok := fixture.rt.ResolveName("", "id").QName()
	if !ok {
		t.Fatal("the schema does not know the unqualified name id")
	}
	dispatch := fixture.rt.IdentityDispatch()
	nested := []schema.RuntimeName{fixture.elemName, fixture.elemName}
	for name, fields := range map[string]schema.IdentityFieldDispatchReads{
		"exact":     dispatch.AttributeExact(fixture.attrName),
		"namespace": dispatch.AttributeNamespace(fixture.attrName),
	} {
		published := slices.Collect(fields.All())
		if len(published) != 1 || published[0].Constraint() != fixture.constraintID || published[0].Field() != 0 {
			t.Fatalf("%s attribute fields = %+v; want the one field of the key", name, published)
		}
		path := published[0].Path()
		if from, to := path.BaseDepths(nested, 1); from != 1 || to != 2 {
			t.Fatalf("%s attribute path at depth 1 matches from [%d, %d), want [1, 2)", name, from, to)
		}
		if from, to := path.BaseDepths(nested, 2); from != 2 || to != 3 {
			t.Fatalf("%s attribute path at depth 2 matches from [%d, %d), want [2, 3): a direct path matches from its own element only", name, from, to)
		}
	}
	if dispatch.AttributeExact(otherAttr).Len() != 0 || dispatch.AttributeNamespace(otherAttr).Len() != 0 {
		t.Fatal("an attribute in no namespace matched a field of the urn:a namespace")
	}
	unknownInNamespace, _ := fixture.rt.ResolveName("urn:a", "unknown").QName()
	unknownNamespace, _ := fixture.rt.ResolveName("urn:other", "unknown").QName()
	if dispatch.AttributeNamespace(unknownInNamespace).Len() != 1 || dispatch.AttributeNamespace(unknownNamespace).Len() != 0 || dispatch.AttributeAny().Len() != 0 {
		t.Fatal("the namespace wildcard field is not held under its namespace alone")
	}
}

type compiledIdentityFixture struct {
	rt           *schema.Schema
	elemID       schema.ElementID
	constraintID schema.IdentityConstraintID
	elemName     schema.RuntimeName
	attrName     schema.QName
	attrRuntime  schema.RuntimeName
}

func compiledIdentityRuntimeForTest(tb testing.TB) compiledIdentityFixture {
	tb.Helper()
	return compiledIdentityRuntimeWithSelectorForTest(tb, ".")
}

// compiledIdentityRuntimeWithSelectorForTest compiles the shared root key with
// selector in place of ".".
func compiledIdentityRuntimeWithSelectorForTest(tb testing.TB, selector string) compiledIdentityFixture {
	tb.Helper()

	const schemaTemplate = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:a" targetNamespace="urn:a" elementFormDefault="qualified">
	<xs:attribute name="id" type="xs:string"/>
  <xs:element name="root">
	<xs:complexType mixed="true"><xs:attribute ref="t:id"/></xs:complexType>
	<xs:key name="k">
	  <xs:selector xpath="SELECTOR"/>
	  <xs:field xpath=". | @t:id | @t:*"/>
	</xs:key>
  </xs:element>
</xs:schema>`
	xsdText := strings.Replace(schemaTemplate, "SELECTOR", selector, 1)
	rt, err := compileSources([]source.Source{source.Bytes("identity.xsd", []byte(xsdText))})
	if err != nil {
		tb.Fatalf("Compile() error = %v", err)
	}
	elemName := resolveKnownNameForTest(tb, rt, "urn:a", "root")
	attrRuntime := resolveKnownNameForTest(tb, rt, "urn:a", "id")
	attrName, _ := attrRuntime.QName()
	elemID, ok := rt.GlobalElement(elemName)
	if !ok {
		tb.Fatal("GlobalElement(root) failed")
	}
	constraints, ok := rt.ElementIdentityConstraints(elemID)
	if !ok {
		tb.Fatal("ElementIdentityConstraints(root) failed")
	}
	var ids []schema.IdentityConstraintID
	for _, id := range constraints.All() {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		tb.Fatal("root has no identity constraint")
	}
	constraintID := ids[0]
	return compiledIdentityFixture{
		rt:           rt,
		elemID:       elemID,
		constraintID: constraintID,
		elemName:     elemName,
		attrName:     attrName,
		attrRuntime:  attrRuntime,
	}
}

func BenchmarkIdentityDirectFieldPath(b *testing.B) {
	fixture := compiledIdentityRuntimeForTest(b)
	fields := slices.Collect(fixture.rt.IdentityDispatch().AttributeExact(fixture.attrName).All())
	if len(fields) == 0 {
		b.Fatal("IdentityDispatch().AttributeExact() returned no field")
	}
	program := fields[0].Path()
	namePath := make([]schema.RuntimeName, 256)
	for i := range namePath {
		namePath[i] = fixture.elemName
	}

	tests := []struct {
		name          string
		selectedDepth int
		currentDepth  int
		want          bool
	}{
		{name: "match", selectedDepth: 256, currentDepth: 256, want: true},
		{name: "miss", selectedDepth: 1, currentDepth: 256, want: false},
	}
	for _, test := range tests {
		b.Run("compiled_"+test.name, func(b *testing.B) {
			for b.Loop() {
				from, to := program.BaseDepths(namePath, test.currentDepth)
				if got := from <= test.selectedDepth && test.selectedDepth < to; got != test.want {
					b.Fatalf("identityPathProgram.BaseDepths() holds the selected depth = %t, want %t", got, test.want)
				}
			}
		})
	}
}
