package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestIDREFWithoutIdentityConstraintsRunsTheDocumentFinalCheck(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:IDREF"/>
</xs:schema>`)
	leaves := xsderrors.Flatten(NewSessionPool(rt).Validate(strings.NewReader(`<root>missing</root>`), Options{}))
	if len(leaves) != 1 {
		t.Fatalf("diagnostics = %v, want one", leaves)
	}
	expectXSDCode(t, leaves[0], xsderrors.CodeValidationType)
	expectXSDMessage(t, leaves[0], `IDREF "missing" does not match any xs:ID value in the document`)
}

func TestIdentityEvaluationWithoutConstraintsRejectsAValueOutsideAnElement(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root" type="xs:string"/>
</xs:schema>`)
	evaluation := newIdentityEvaluationForTest(rt)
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

func TestIDAttributesAreCountedPerElement(t *testing.T) {
	t.Parallel()

	const head = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="a" type="xs:ID"/>
  <xs:attribute name="b" type="xs:ID"/>
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence><xs:element name="child" minOccurs="0" maxOccurs="unbounded">
        <xs:complexType><xs:anyAttribute processContents="strict"/></xs:complexType>
      </xs:element></xs:sequence>
      <xs:anyAttribute processContents="strict"/>
    </xs:complexType>`
	const tail = `
  </xs:element>
</xs:schema>`
	for name, schema := range map[string]string{
		"without identity constraints": head + tail,
		"with an identity constraint":  head + `<xs:unique name="u"><xs:selector xpath="child"/><xs:field xpath="@a"/></xs:unique>` + tail,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := NewSessionPool(compileRuntimeForTest(t, schema))
			err := pool.Validate(strings.NewReader(`<root><child a="x" b="y"/></root>`), Options{})
			leaves := xsderrors.Flatten(err)
			if len(leaves) != 1 {
				t.Fatalf("two ID attributes on one element: diagnostics = %v, want one", leaves)
			}
			expectXSDCode(t, leaves[0], xsderrors.CodeValidationType)
			if err := pool.Validate(strings.NewReader(`<root a="x"><child a="y"/><child b="z"/></root>`), Options{}); err != nil {
				t.Fatalf("one ID attribute on a parent and on each child: %v", err)
			}
		})
	}
}
