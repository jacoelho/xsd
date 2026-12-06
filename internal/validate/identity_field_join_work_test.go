package validate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// fieldJoinSchema declares n, which nests in itself and holds w, which holds
// v, and one unique constraint on n for each entry of fields, with that entry
// as its field XPath and a selector of every n below it: a chain of depth n
// elements holds depth*(depth-1)/2 selections of each constraint pending.
func fieldJoinSchema(fields []string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="n">
    <xs:complexType>
      <xs:choice minOccurs="0" maxOccurs="unbounded">
        <xs:element ref="n"/>
        <xs:element name="w">
          <xs:complexType>
            <xs:sequence><xs:element name="v" type="xs:string" minOccurs="0" maxOccurs="unbounded"/></xs:sequence>
          </xs:complexType>
        </xs:element>
      </xs:choice>
    </xs:complexType>`)
	for i, field := range fields {
		fmt.Fprintf(&b, `<xs:unique name="u%d"><xs:selector xpath=".//n"/><xs:field xpath="%s"/></xs:unique>`, i, field)
	}
	b.WriteString(`</xs:element></xs:schema>`)
	return b.String()
}

func fieldPathAlternatives(count int) string {
	paths := make([]string, count)
	for i := range paths {
		paths[i] = fmt.Sprintf("p%d/v", i)
	}
	return strings.Join(paths, "|")
}

type fieldJoinFixture struct {
	rt         *schema.Schema
	evaluation identityEvaluation
	n          schema.RuntimeName
	element    schema.ElementID
}

func newFieldJoinFixture(t *testing.T, fields []string) *fieldJoinFixture {
	t.Helper()
	rt, err := compileSources([]source.Source{source.Bytes("join.xsd", []byte(fieldJoinSchema(fields)))})
	if err != nil {
		t.Fatal(err)
	}
	n := resolveKnownNameForTest(t, rt, "", "n")
	element, ok := rt.LookupGlobalElement(n)
	if !ok {
		t.Fatal("GlobalElement(n) failed")
	}
	return &fieldJoinFixture{rt: rt, evaluation: newIdentityEvaluationForTest(rt), n: n, element: element}
}

func (f *fieldJoinFixture) start(t *testing.T, name schema.RuntimeName, element schema.ElementID) {
	t.Helper()
	if err := f.evaluation.startElement(identityElementStart{context: identityTestContext("/n", 1, 1), name: name, element: element, mode: elementAssessed}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}
}

func (f *fieldJoinFixture) fieldsNamed(t *testing.T, local string) schema.IdentityFieldDispatchReads {
	t.Helper()
	name, ok := f.rt.ResolveName("", local).LookupQName()
	if !ok {
		t.Fatalf("the schema does not know the name %s", local)
	}
	return f.rt.IdentityDispatch().ElementExact(name)
}

// TestFieldJoinIsBySelectionOnlyWithinEightCandidatesForEachPath counts
// the field path candidates a join by selection matches against the element
// path: for each pending selection, the candidates of its constraint under
// the name of the node. Where every pending selection reads the widest run of
// its name test, the join must also be by selection whenever that count is
// within the bound.
func TestFieldJoinIsBySelectionOnlyWithinEightCandidatesForEachPath(t *testing.T) {
	t.Parallel()
	repeated := func(count int, field string) []string {
		fields := make([]string, count)
		for i := range fields {
			fields[i] = field
		}
		return fields
	}
	tests := []struct {
		name   string
		fields []string
		exact  bool
	}{
		{name: "one constraint of a hundred paths", fields: []string{fieldPathAlternatives(100)}, exact: true},
		{name: "three constraints of thirty paths", fields: repeated(3, fieldPathAlternatives(30)), exact: true},
		{name: "forty constraints of one path", fields: repeated(40, "w/v"), exact: true},
		{name: "one constraint of sixty paths beside twenty of one", fields: append([]string{fieldPathAlternatives(60)}, repeated(20, "w/v")...)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newFieldJoinFixture(t, test.fields)
			paths := fixture.fieldsNamed(t, "v")
			limit := 8 * paths.Len()
			for depth := 1; depth <= 30; depth++ {
				fixture.start(t, fixture.n, fixture.element)
				pending, read := len(fixture.evaluation.selections), 0
				for _, selection := range fixture.evaluation.selections {
					read += paths.ForConstraint(selection.constraint).Len()
				}
				bySelection := joinsFieldsBySelection(pending, paths)
				if bySelection && read > limit {
					t.Fatalf("depth %d: a join by selection reads %d candidates for %d pending selections, want at most %d for %d field paths",
						depth, read, pending, limit, paths.Len())
				}
				if test.exact && !bySelection && read <= limit {
					t.Fatalf("depth %d: field dispatch follows %d paths although %d pending selections read %d candidates, within %d",
						depth, paths.Len(), pending, read, limit)
				}
			}
		})
	}
}
