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
	element, ok := rt.GlobalElement(n)
	if !ok {
		t.Fatal("GlobalElement(n) failed")
	}
	return &fieldJoinFixture{rt: rt, evaluation: newIdentityEvaluationForTest(rt), n: n, element: element}
}

func (f *fieldJoinFixture) start(t *testing.T, name schema.RuntimeName, element schema.ElementID) {
	t.Helper()
	if err := f.evaluation.startElement(identityElementStart{Context: identityTestContext("/n", 1, 1), Name: name, Element: element, Mode: elementAssessed}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}
}

func (f *fieldJoinFixture) fieldsNamed(t *testing.T, local string) schema.IdentityFieldDispatchReads {
	t.Helper()
	name, ok := f.rt.ResolveName("", local).QName()
	if !ok {
		t.Fatalf("the schema does not know the name %s", local)
	}
	return f.rt.IdentityDispatch().ElementExact(name)
}

// TestFieldDispatchBySelectionReadsAtMostEightCandidatesForEachPath counts
// the field path candidates a join by selection matches against the element
// path: for each pending selection, the candidates of its constraint under
// the name of the node. Where every pending selection reads the widest run of
// its name test, the join must also be by selection whenever that count is
// within the bound.
func TestFieldDispatchBySelectionReadsAtMostEightCandidatesForEachPath(t *testing.T) {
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

// TestFieldDispatchByPathWalksEachBaseDepthOfAFieldOnce reads the base depths
// that a join by path walks for every path under the name v, at v below w
// below six n, and requires those of one field to be the union of what its
// paths match from, each depth once: a selection that several paths of a
// field match from is visited once, not once for each path.
func TestFieldDispatchByPathWalksEachBaseDepthOfAFieldOnce(t *testing.T) {
	t.Parallel()
	fixture := newFieldJoinFixture(t, []string{
		"n/n/w/v | .//n/w/v | */v | .//w/v | w/v | .//v | .//v",
		"n/w/v | w/v | w/v",
	})
	const chain = 6
	for range chain {
		fixture.start(t, fixture.n, fixture.element)
	}
	fixture.start(t, fixture.rt.ResolveName("", "w"), schema.NoElement)
	fixture.start(t, fixture.rt.ResolveName("", "v"), schema.NoElement)
	depth := len(fixture.evaluation.path)

	type field struct {
		constraint schema.IdentityConstraintID
		field      int
	}
	matched, walked := map[field][]bool{}, map[field][]int{}
	paths := fixture.fieldsNamed(t, "v")
	unwalked := unwalkedFieldDepths{field: -1}
	for index := range paths.Len() {
		entry, ok := paths.At(index)
		if !ok {
			t.Fatalf("no candidate at %d", index)
		}
		key := field{constraint: entry.Constraint(), field: entry.Field()}
		if matched[key] == nil {
			matched[key], walked[key] = make([]bool, depth+1), make([]int, depth+1)
		}
		path := entry.Path()
		from, to := path.BaseDepths(fixture.rt, fixture.evaluation.path, depth)
		for base := from; base < to; base++ {
			matched[key][base] = true
		}
		from, to = unwalked.narrow(entry.Constraint(), entry.Field(), from, to)
		for base := from; base < to; base++ {
			walked[key][base]++
		}
	}
	if len(matched) != 2 {
		t.Fatalf("the name v holds the paths of %d fields, want 2", len(matched))
	}
	for key, depths := range matched {
		some := false
		for base, want := range depths {
			some = some || want
			if got := walked[key][base]; (got == 1) != want || got > 1 {
				t.Errorf("field %d of constraint %d walks base depth %d %d times, matched = %t", key.field, key.constraint, base, got, want)
			}
		}
		if !some {
			t.Errorf("no path of field %d of constraint %d matches", key.field, key.constraint)
		}
	}
}
