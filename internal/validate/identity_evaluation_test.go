package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestIdentityEvaluationEnforcesOneOutstandingValueTarget(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	target, err := evaluation.prepareElementValue(1)
	if err != nil {
		t.Fatalf("prepareElementValue() error = %v", err)
	}
	if !target.needsIdentity() {
		t.Fatal("prepareElementValue() returned an inactive target")
	}
	if _, err = evaluation.prepareAttributeValue(fixture.attrName, 1); err == nil {
		t.Fatal("prepareAttributeValue() accepted an overlapping target")
	} else {
		expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	}
	err = evaluation.rejectValue(target)
	if err != nil {
		t.Fatalf("rejectValue() error = %v", err)
	}
	target, err = evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue() after release error = %v", err)
	}
	if err = evaluation.rejectValue(target); err != nil {
		t.Fatalf("rejectValue(attribute) error = %v", err)
	}
}

func TestIdentitySelectorUnionOverlappingBranchesSelectsNodeOnce(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:attribute name="id" type="xs:string"/></xs:complexType>
    <xs:key name="ids"><xs:selector xpath=". | ."/><xs:field xpath="@id | @*"/></xs:key>
  </xs:element>
</xs:schema>`)
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Validate(strings.NewReader(`<root id="same"/>`)); err != nil {
		t.Fatalf("Validate() error = %v, want one identity selection", err)
	}
}

func TestIdentitySelectorDescendantSelfBranchUsesBroadDispatch(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:attribute name="id" type="xs:string"/></xs:complexType>
    <xs:key name="ids"><xs:selector xpath=".//."/><xs:field xpath="@id"/></xs:key>
  </xs:element>
</xs:schema>`)
	session, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Validate(strings.NewReader(`<root id="same"/>`)); err != nil {
		t.Fatalf("Validate() error = %v, want descendant-self selection", err)
	}
}

func TestIdentityEvaluationAssessesValueAndClosesElement(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	target, err := evaluation.prepareElementValue(1)
	if err != nil {
		t.Fatalf("prepareElementValue() error = %v", err)
	}
	ctx := identityTestContext("/root", 2, 3)
	rootKey := identityValueForTest(t, "string", "root-key", value.NeedIdentity)
	if err = evaluation.assessValue(ctx, target, rootKey, nil); err != nil {
		t.Fatalf("assessValue() error = %v", err)
	}
	err = evaluation.endElement(identityElementEnd{context: ctx, mode: elementAssessed, contentCaptured: true}, failIdentityReport(t))
	if err != nil {
		t.Fatalf("endElement() error = %v", err)
	}
	if len(evaluation.path) != 0 || len(evaluation.scopes) != 0 || len(evaluation.selections) != 0 {
		t.Fatalf("endElement() retained lifecycle state: path=%d scopes=%d selections=%d",
			len(evaluation.path), len(evaluation.scopes), len(evaluation.selections))
	}
	err = evaluation.assessValue(ctx, target, rootKey, nil)
	if err == nil {
		t.Fatal("assessValue() accepted a stale target")
	} else {
		expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	}
}

func TestIdentityEvaluationResetInvalidatesBorrowedTarget(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	target, err := evaluation.prepareElementValue(1)
	if err != nil {
		t.Fatalf("prepareElementValue() error = %v", err)
	}
	evaluation.reset()
	err = evaluation.rejectValue(target)
	if err == nil {
		t.Fatal("rejectValue() accepted a target borrowed before reset")
	} else {
		expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	}
	if len(evaluation.path) != 0 || evaluation.targetActive {
		t.Fatal("reset() retained active evaluator lifecycle state")
	}
	err = evaluation.startElement(identityElementStart{
		context: identityTestContext("/root", 0, 0),
		name:    fixture.elemName,
		element: fixture.elemID,
		mode:    elementAssessed,
	})
	if err != nil {
		t.Fatalf("startElement() after reset error = %v", err)
	}
}

func TestIdentityEvaluationRejectsSecondIDAttributeOnElement(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	ctx := identityTestContext("/root", 2, 3)
	target, err := evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue(first) error = %v", err)
	}
	err = evaluation.assessValue(ctx, target, identityValueForTest(t, "ID", "first", value.NeedIdentity), nil)
	if err != nil {
		t.Fatalf("assessValue(first) error = %v", err)
	}

	target, err = evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue(second) error = %v", err)
	}
	err = evaluation.assessValue(ctx, target, identityValueForTest(t, "ID", "second", value.NeedIdentity), nil)
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, "an element must not have more than one attribute of type xs:ID")
	if evaluation.targetActive {
		t.Fatal("assessValue(second) retained the rejected target")
	}
	if _, ok := evaluation.ids["second"]; ok {
		t.Fatal("assessValue(second) stored the rejected ID")
	}
}

func TestIdentityEvaluationRejectsSecondIDAfterFirstIDRecordFails(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	evaluation.limits.tupleBytes = 1
	ctx := identityTestContext("/root", 2, 3)
	target, err := evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue(first) error = %v", err)
	}
	err = evaluation.assessValue(ctx, target, identityValueForTest(t, "ID", "too-long", value.NeedIdentity), nil)
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)

	target, err = evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue(second) error = %v", err)
	}
	err = evaluation.assessValue(ctx, target, identityValueForTest(t, "ID", "x", value.NeedIdentity), nil)
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, "an element must not have more than one attribute of type xs:ID")
	if _, ok := evaluation.ids["x"]; ok {
		t.Fatal("assessValue(second) stored the rejected ID")
	}
}

func TestIdentityEvaluationFieldValueWithoutIdentityIsAnInternalInvariant(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value func(*testing.T) value.Value
		name  string
	}{
		{name: "identity not requested", value: func(t *testing.T) value.Value {
			t.Helper()
			return identityValueForTest(t, "string", "text", 0)
		}},
		{name: "zero value", value: func(*testing.T) value.Value { return value.Value{} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := startedIdentityEvaluationForTest(t)
			evaluation := fixture.evaluation
			target, err := evaluation.prepareElementValue(1)
			if err != nil {
				t.Fatal(err)
			}
			if !target.matched {
				t.Fatal("the fixture's element matches no field")
			}
			err = evaluation.assessValue(identityTestContext("/root", 2, 3), target, test.value(t), nil)
			expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestIdentityEvaluationRecordsIDBatchAtomically(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	evaluation.limits.entries = 1
	target, err := evaluation.prepareAttributeValue(fixture.attrName, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = evaluation.assessValue(identityTestContext("/root", 0, 0), target, identityValueForTest(t, "IDREFS", "one two", value.NeedIdentity), nil)
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if len(evaluation.ids) != 0 || evaluation.entries != 0 {
		t.Fatalf("failed ID batch changed identity state: ids=%v entries=%d", evaluation.ids, evaluation.entries)
	}
	if len(evaluation.fieldStaging.ids) != 0 || len(evaluation.fieldStaging.values) != 0 {
		t.Fatalf("failed ID batch retained staging: %+v", evaluation.fieldStaging)
	}
}

func TestIdentityEvaluationFinishesOnlySelectionsAtCurrentDepth(t *testing.T) {
	t.Parallel()

	fixture := startedIdentityEvaluationForTest(t)
	evaluation := fixture.evaluation
	if len(evaluation.selections) != 1 {
		t.Fatalf("started selections = %d, want 1", len(evaluation.selections))
	}
	shallower := evaluation.selections[0]
	if err := evaluation.startSelection(
		identityTestContext("/root/child", 2, 1), shallower.scope,
		shallower.depth+1,
		shallower.constraint,
		int(shallower.fieldLen),
		defaultMaxIdentityEntries,
	); err != nil {
		t.Fatalf("startSelection() error = %v", err)
	}
	evaluation.linkSelection(1, shallower.activity)
	if err := evaluation.finishSelections(
		identityTestContext("/root/child", 2, 1), shallower.depth+1,
		identitySelectionsOwnedByAncestorScope,
		func(error) error { return nil },
	); err != nil {
		t.Fatalf("finishSelections() error = %v", err)
	}
	if len(evaluation.selections) != 1 || evaluation.selections[0] != shallower {
		t.Fatalf("remaining selections = %+v, want shallower selection %+v", evaluation.selections, shallower)
	}
}

type startedIdentityEvaluationFixture struct {
	evaluation *identityEvaluation
	elemID     schema.ElementID
	elemName   schema.RuntimeName
	attrName   schema.RuntimeName
}

func startedIdentityEvaluationForTest(t *testing.T) startedIdentityEvaluationFixture {
	t.Helper()
	return startedIdentityEvaluationWithSelectorForTest(t, ".")
}

// startedIdentityEvaluationWithSelectorForTest starts the root element of
// compiledIdentityRuntimeWithSelectorForTest(t, selector).
func startedIdentityEvaluationWithSelectorForTest(t *testing.T, selector string) startedIdentityEvaluationFixture {
	t.Helper()

	fixture := compiledIdentityRuntimeWithSelectorForTest(t, selector)
	evaluation := newIdentityEvaluationForTest(fixture.rt)
	if err := evaluation.startElement(identityElementStart{
		context: identityTestContext("/root", 1, 1),
		name:    fixture.elemName,
		element: fixture.elemID,
		mode:    elementAssessed,
	}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}
	return startedIdentityEvaluationFixture{
		evaluation: &evaluation,
		elemID:     fixture.elemID,
		elemName:   fixture.elemName,
		attrName:   fixture.attrRuntime,
	}
}

func TestIdentityNilledFieldsHaveNoTupleValue(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		kind       string
		body       string
		message    string
		complexNil bool
	}{
		{name: "unique ignores nilled rows", kind: "unique", body: `<row><v xsi:nil="true"/></row><row><v xsi:nil="true"/></row>`},
		{name: "nil differs from empty string", kind: "unique", body: `<row><v xsi:nil="true"/></row><row><v/></row>`},
		{name: "empty strings duplicate", kind: "unique", body: `<row><v/></row><row><v/></row>`, message: "duplicate value for identity constraint \"values\"; first seen at /root/row"},
		{name: "nil then value selects two nodes", kind: "unique", body: `<row><v xsi:nil="true"/><v>x</v></row>`, message: "identity constraint \"values\", field 1: selects multiple nodes; at most one is allowed"},
		{name: "value then nil selects two nodes", kind: "unique", body: `<row><v>x</v><v xsi:nil="true"/></row>`, message: "identity constraint \"values\", field 1: selects multiple nodes; at most one is allowed"},
		{name: "two nils select two nodes", kind: "unique", body: `<row><v xsi:nil="true"/><v xsi:nil="true"/></row>`, message: "identity constraint \"values\", field 1: selects multiple nodes; at most one is allowed"},
		{name: "key nil has no value", kind: "key", body: `<row><v xsi:nil="true"/></row>`, message: "identity constraint \"values\", field 1: a key requires a value, but the selected node is absent or nilled"},
		{name: "key still rejects nillable declaration", kind: "key", body: `<row><v>x</v></row>`, message: "identity constraint \"values\", field 1: a key field must not select a nillable element declaration"},
		{name: "keyref ignores nil", kind: "keyref", body: `<row><v xsi:nil="true"/></row>`},
		{name: "keyref physical value resolves", kind: "keyref", body: `<target id="x"/><row><v>x</v></row>`},
		{name: "keyref physical value is unresolved", kind: "keyref", body: `<row><v xsi:nil="true"/></row><row><v>x</v></row>`, message: "keyref value does not match any value of referenced identity constraint \"targets\""},
		{name: "nil does not waive field type", kind: "unique", complexNil: true, body: `<row><v xsi:nil="true"/></row>`, message: "identity constraint \"values\", field 1: selects a node without a simple value"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			field := `<xs:element name="v" type="xs:string" nillable="true" minOccurs="0" maxOccurs="2"/>`
			if test.complexNil {
				field = `<xs:element name="v" nillable="true" minOccurs="0" maxOccurs="2"><xs:complexType/></xs:element>`
			}
			refer := ""
			if test.kind == "keyref" {
				refer = ` refer="targets"`
			}
			text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence>
<xs:element name="target" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id" type="xs:string" use="required"/></xs:complexType></xs:element>
<xs:element name="row" minOccurs="0" maxOccurs="unbounded"><xs:complexType><xs:sequence>` + field + `</xs:sequence></xs:complexType></xs:element>
</xs:sequence></xs:complexType>
<xs:key name="targets"><xs:selector xpath="target"/><xs:field xpath="@id"/></xs:key>
<xs:` + test.kind + ` name="values"` + refer + `><xs:selector xpath="row"/><xs:field xpath="v"/></xs:` + test.kind + `>
</xs:element></xs:schema>`
			rt := compileRuntimeForTest(t, text)
			session, err := newSessionForTest(rt, Options{})
			if err != nil {
				t.Fatal(err)
			}
			err = session.Validate(strings.NewReader(`<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + test.body + `</root>`))
			if test.message == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			expectXSDCode(t, err, xsderrors.CodeValidationIdentity)
			expectXSDMessage(t, err, test.message)
		})
	}
}
