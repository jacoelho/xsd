package validate

import (
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func TestIdentityFieldMatchMarksDeduplicateBySlotAndClear(t *testing.T) {
	t.Parallel()
	evaluation := identityEvaluation{selections: []identitySelection{
		{constraint: 3, fieldStart: 2, fieldLen: 1},
		{constraint: 7, fieldStart: 63, fieldLen: 1},
		{constraint: 3, fieldStart: 64, fieldLen: 2},
	}, fieldValues: make([]identityFieldValue, 130)}
	var matches []identityFieldMatch
	for range 2 {
		for _, selection := range []int{0, 2} {
			matches = evaluation.appendIdentityFieldMatch(matches, selection, 0)
		}
	}
	if want := []identityFieldMatch{{selection: 0, field: 0}, {selection: 2, field: 0}}; !slices.Equal(matches, want) {
		t.Fatalf("repeated matches = %v, want %v", matches, want)
	}
	matches = evaluation.appendIdentityFieldMatch(matches, 1, 0)
	matches = evaluation.appendIdentityFieldMatch(matches, 2, 1)
	if len(matches) != 4 {
		t.Fatalf("adjacent bitset words lost distinct fields: %v", matches)
	}

	evaluation.clearIdentityFieldMatches(matches)
	evaluation.selections = []identitySelection{{constraint: 3, fieldStart: 63, fieldLen: 3}}
	matches = matches[:0]
	for _, field := range []int{0, 1, 2, 0, 1, 2} {
		matches = evaluation.appendIdentityFieldMatch(matches, 0, field)
	}
	if want := []identityFieldMatch{{selection: 0, field: 0}, {selection: 0, field: 1}, {selection: 0, field: 2}}; !slices.Equal(matches, want) {
		t.Fatalf("cleared marks kept stale match bits: %v, want %v", matches, want)
	}
	evaluation.clearIdentityFieldMatches(matches)
	if got := evaluation.appendIdentityFieldMatch(nil, 0, 2); len(got) != 1 {
		t.Fatalf("next collection retained an earlier field match: %v", got)
	}
}

func TestIdentityFieldMatchMarksRetentionBounds(t *testing.T) {
	t.Parallel()
	const matchWords = maxRetainedSliceCap / 64
	for _, extra := range []int{0, 1} {
		evaluation := identityEvaluation{fieldMatchMarks: identityFieldMatchMarks{matched: make([]uint64, matchWords+extra)}}
		evaluation.fieldMatchMarks.matched[0] = 1
		evaluation.fieldMatchMarks.reset()
		matched := evaluation.fieldMatchMarks.matched
		for _, word := range matched[:cap(matched)] {
			if word != 0 {
				t.Fatal("reset retained dirty bits after interrupted collection")
			}
		}
		if extra == 0 {
			if cap(evaluation.fieldMatchMarks.matched) != matchWords {
				t.Fatal("reset discarded marks at their retention bound")
			}
		} else if cap(evaluation.fieldMatchMarks.matched) != 0 {
			t.Fatal("reset retained marks above their bound")
		}
		evaluation.selections = []identitySelection{{constraint: 1, fieldLen: 1}}
		evaluation.fieldValues = make([]identityFieldValue, 1)
		if got := evaluation.appendIdentityFieldMatch(nil, 0, 0); len(got) != 1 {
			t.Fatalf("reuse after reset: %v", got)
		}
		evaluation.discard()
		if cap(evaluation.fieldMatchMarks.matched) != 0 {
			t.Fatal("discard retained field match marks")
		}
	}
}

func TestIdentityFieldDispatchDoesNotAdmitBitmapWithoutMatches(t *testing.T) {
	t.Parallel()
	fixture := compiledIdentityRuntimeForTest(t)
	evaluation := newIdentityEvaluationForTest(fixture.rt)
	if err := evaluation.startElement(identityElementStart{
		name:    fixture.elemName,
		element: fixture.elemID,
		mode:    elementAssessed,
	}); err != nil {
		t.Fatal(err)
	}
	matches := evaluation.dispatchAttributeFieldMatches(attributeFieldNameOf(fixture.rt.ResolveName("urn:other", "absent")))
	if len(matches) != 0 || cap(evaluation.fieldMatchMarks.matched) != 0 {
		t.Fatalf("unmatched attribute admitted a field bitmap: %v", matches)
	}
	evaluation.fieldValues = make([]identityFieldValue, 65)
	evaluation.selections[0].fieldStart = 64
	for range 2 {
		matches = evaluation.dispatchElementFieldMatches()
		if !slices.Equal(matches, []identityFieldMatch{{selection: 0, field: 0}}) {
			t.Fatalf("first match at slot64 after no-hit collection: %v", matches)
		}
	}
}

// TestIdentityFieldJoinStrategiesAgree opens a chain of n elements that each
// declare five constraints and compares, at every depth on the way down, on
// the way up and after descending again, the matches of an id attribute and
// of the element itself under both join strategies with counts derived from
// the selector and field paths:
//
//	own:      selector .//n, field @id        d-1 selections at depth d
//	child:    selector n,    field n/@id      one selection at depth d-1, from depth 3
//	below:    selector .,    field .//n/@id   d-1 selections above depth d
//	elements: selector .//n, field . | n/n    d-1 at depth d and d-3 at depth d-2
//	overlap:  selector .//n, field n/n | .//n | */n | n
//	          every selection above depth d, (d-1)(d-2)/2, each from several paths
func TestIdentityFieldJoinStrategiesAgree(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="n">
    <xs:complexType>
      <xs:sequence><xs:element ref="n" minOccurs="0" maxOccurs="unbounded"/></xs:sequence>
      <xs:attribute name="id" type="xs:string"/>
    </xs:complexType>
    <xs:unique name="own"><xs:selector xpath=".//n"/><xs:field xpath="@id"/></xs:unique>
    <xs:unique name="child"><xs:selector xpath="n"/><xs:field xpath="n/@id"/></xs:unique>
    <xs:unique name="below"><xs:selector xpath="."/><xs:field xpath=".//n/@id"/></xs:unique>
    <xs:unique name="elements"><xs:selector xpath=".//n"/><xs:field xpath=". | n/n"/></xs:unique>
    <xs:unique name="overlap"><xs:selector xpath=".//n"/><xs:field xpath="n/n | .//n | */n | n"/></xs:unique>
  </xs:element>
</xs:schema>`
	rt, err := compileSources([]source.Source{source.Bytes("join.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatal(err)
	}
	name := resolveKnownNameForTest(t, rt, "", "n")
	element, ok := rt.LookupGlobalElement(name)
	if !ok {
		t.Fatal("GlobalElement(n) failed")
	}
	nameID, _ := name.LookupQName()
	id, ok := rt.ResolveName("", "id").LookupQName()
	if !ok {
		t.Fatal("the schema does not know the name id")
	}
	evaluation := newIdentityEvaluationForTest(rt)
	ctx := identityTestContext("/n", 1, 1)
	dispatch := rt.IdentityDispatch()

	type strategy func(matches []identityFieldMatch, entries schema.IdentityFieldDispatchReads) []identityFieldMatch
	join := func(appendMatches strategy, buckets ...schema.IdentityFieldDispatchReads) []identityFieldMatch {
		matches := evaluation.matches[:0]
		for _, bucket := range buckets {
			matches = appendMatches(matches, bucket)
		}
		return slices.Clone(evaluation.collectedFieldMatches(matches))
	}
	check := func(step string) {
		t.Helper()
		depth := len(evaluation.path)
		bySelection := func(matches []identityFieldMatch, entries schema.IdentityFieldDispatchReads) []identityFieldMatch {
			return evaluation.appendFieldMatchesBySelection(matches, entries, 0, len(evaluation.selections), depth)
		}
		byPath := func(matches []identityFieldMatch, entries schema.IdentityFieldDispatchReads) []identityFieldMatch {
			return evaluation.appendFieldMatchesByPath(matches, entries, depth)
		}
		wantAttribute := 2 * (depth - 1)
		if depth >= 3 {
			wantAttribute++
		}
		wantElement := depth - 1 + max(0, depth-3) + (depth-1)*(depth-2)/2
		for _, test := range []struct {
			name    string
			buckets []schema.IdentityFieldDispatchReads
			chosen  []identityFieldMatch
			want    int
		}{
			{name: "attribute", buckets: []schema.IdentityFieldDispatchReads{dispatch.AttributeExact(id)}, chosen: slices.Clone(evaluation.dispatchAttributeFieldMatches(attributeFieldName{name: id, known: true})), want: wantAttribute},
			{name: "element", buckets: []schema.IdentityFieldDispatchReads{dispatch.ElementSelf(), dispatch.ElementExact(nameID)}, chosen: slices.Clone(evaluation.dispatchElementFieldMatches()), want: wantElement},
		} {
			selections, paths := join(bySelection, test.buckets...), join(byPath, test.buckets...)
			if len(selections) != test.want || !slices.Equal(selections, paths) || !slices.Equal(selections, test.chosen) {
				t.Fatalf("%s, depth %d, %s fields: %d matches by selection, %d by path, %d dispatched; want the same %d",
					step, depth, test.name, len(selections), len(paths), len(test.chosen), test.want)
			}
		}
	}
	descend := func(step string, levels int) {
		t.Helper()
		for range levels {
			if err := evaluation.startElement(identityElementStart{context: ctx, name: name, element: element, mode: elementAssessed}); err != nil {
				t.Fatalf("%s: startElement() error = %v", step, err)
			}
			check(step)
		}
	}
	ascend := func(step string, levels int) {
		t.Helper()
		for range levels {
			if err := evaluation.endElement(identityElementEnd{context: ctx, mode: elementAssessed, contentCaptured: true}, failIdentityReport(t)); err != nil {
				t.Fatalf("%s: endElement() error = %v", step, err)
			}
			if len(evaluation.path) != 0 {
				check(step)
			}
		}
	}
	const depth = 40
	descend("first descent", depth)
	ascend("partial ascent", depth-5)
	descend("second descent", depth-5)
	ascend("full ascent", depth)
	if len(evaluation.selections) != 0 || len(evaluation.fieldValues) != 0 {
		t.Fatalf("closed chain left %d selections and %d field slots pending", len(evaluation.selections), len(evaluation.fieldValues))
	}
	for constraint, index := range evaluation.activityByConstraint {
		if activity := evaluation.activities[index]; activity.lastSelection != noIdentitySelection || len(activity.scopes) != 0 {
			t.Fatalf("closed chain left constraint %d active: %+v", constraint, activity)
		}
	}
}
