package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestIdentityEvaluationActivatesDocumentIdentityAtValidatedValueDepth(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	evaluation := newIdentityEvaluation(rt)
	if evaluation.constraintsEnabled {
		t.Fatal("constraint-free schema unexpectedly enabled key identity")
	}
	if err := evaluation.startElement(identityElementStart{
		Context: identityTestContext("/root", 1, 1),
		Mode:    elementAssessed,
	}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}
	if evaluation.documentIdentityActive || len(evaluation.elements) != 0 {
		t.Fatalf("dormant identity state = active %t, elements=%d; want inactive and empty", evaluation.documentIdentityActive, len(evaluation.elements))
	}

	target, err := evaluation.prepareAttributeValue(evaluation.rt.ResolveName("", "id"), 1)
	if err != nil {
		t.Fatalf("prepareAttributeValue() error = %v", err)
	}
	if target.depth != 1 || target.needsIdentity() {
		t.Fatalf("target = %+v, want depth 1 and no key-field match", target)
	}
	if err := evaluation.recordValue(identityTestContext("/root", 1, 5), target, identityValueForTest(t, "ID", "root-id", value.NeedIdentity)); err != nil {
		t.Fatalf("recordValue() error = %v", err)
	}
	if !evaluation.documentIdentityActive || len(evaluation.elements) != 1 {
		t.Fatalf("activated identity state = active %t, elements=%d; want active with one frame", evaluation.documentIdentityActive, len(evaluation.elements))
	}
	if _, ok := evaluation.ids["root-id"]; !ok {
		t.Fatal("recordValue() did not retain validated ID")
	}

	if err := evaluation.commitValue(target); err != nil {
		t.Fatalf("commitValue() error = %v", err)
	}
	if _, err := evaluation.endElement(identityElementEnd{
		Context:         identityTestContext("/root", 1, 10),
		ContentCaptured: true,
	}, failIdentityReport(t)); err != nil {
		t.Fatalf("endElement() error = %v", err)
	}
	if len(evaluation.elements) != 0 {
		t.Fatalf("endElement() retained identity frames = %d, want 0", len(evaluation.elements))
	}
}

func TestIdentityEvaluationLazyIDREFStillRunsDocumentFinalCheck(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:anyType"/>
</xs:schema>`)
	evaluation := newIdentityEvaluation(rt)
	if err := evaluation.startElement(identityElementStart{
		Context: identityTestContext("/root", 1, 1),
		Mode:    elementAssessed,
	}); err != nil {
		t.Fatalf("startElement() error = %v", err)
	}
	target, err := evaluation.prepareElementValue(1)
	if err != nil {
		t.Fatalf("prepareElementValue() error = %v", err)
	}
	if err := evaluation.recordValue(identityTestContext("/root", 2, 3), target, identityValueForTest(t, "IDREF", "missing", value.NeedIdentity)); err != nil {
		t.Fatalf("recordValue() error = %v", err)
	}
	if err := evaluation.commitValue(target); err != nil {
		t.Fatalf("commitValue() error = %v", err)
	}
	if _, err := evaluation.endElement(identityElementEnd{
		Context:         identityTestContext("/root", 2, 3),
		ContentCaptured: true,
	}, failIdentityReport(t)); err != nil {
		t.Fatalf("endElement() error = %v", err)
	}
	var got error
	if err := evaluation.endDocument(identityTestPaths, func(err error) error {
		got = err
		return nil
	}); err != nil {
		t.Fatalf("endDocument() error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationType)
	expectXSDMessage(t, got, `IDREF "missing" does not match any xs:ID value in the document`)
}

func TestDormantIdentityEvaluationRejectsValueOutsideAnElement(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`)
	evaluation := newIdentityEvaluation(rt)
	if evaluation.constraintsEnabled {
		t.Fatal("constraint-free schema unexpectedly enabled key identity")
	}
	if _, err := evaluation.prepareElementValue(0); err == nil {
		t.Fatal("prepareElementValue(0) succeeded, want internal invariant")
	} else {
		expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	}
	if _, err := evaluation.prepareAttributeValue(evaluation.rt.ResolveName("", "id"), 0); err == nil {
		t.Fatal("prepareAttributeValue(depth 0) succeeded, want internal invariant")
	} else {
		expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	}
}
