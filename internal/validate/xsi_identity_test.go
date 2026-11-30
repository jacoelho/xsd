package validate

import (
	"encoding/xml"
	"errors"
	"testing"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestXSIAttributeIdentityKey(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="URIs"><xs:list itemType="xs:anyURI"/></xs:simpleType>
</xs:schema>`)
	nilName, _ := rt.LookupQName(vocab.XSINamespaceURI, vocab.XSIAttrNil)
	typeName, _ := rt.LookupQName(vocab.XSINamespaceURI, vocab.XSIAttrType)
	schemaLocationName, _ := rt.LookupQName(vocab.XSINamespaceURI, vocab.XSIAttrSchemaLocation)
	noNamespaceSchemaLocationName, _ := rt.LookupQName(vocab.XSINamespaceURI, vocab.XSIAttrNoNamespaceSchemaLocation)
	ctx := startContext{Line: 2, Column: 3, Path: "/root"}

	identity, err := xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNil}, " 1 ", nil, testEval())
	if err != nil {
		t.Fatalf("xsiAttributeIdentityKey(nil) error = %v", err)
	}
	if !identity.present || identity.name != nilName || identity.key != primitiveKeyForTest(value.PrimitiveBoolean, "true") {
		t.Fatalf("xsiAttributeIdentityKey(nil) = %+v, want nil boolean true", identity)
	}

	const typeCanonical = "{urn:test}T"
	resolveType := func(lexical string) (value.ExpandedName, bool) {
		if lexical != "p:T" {
			return value.ExpandedName{}, false
		}
		return value.ExpandedName{Namespace: "urn:test", Local: "T"}, true
	}
	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrType}, " p:T ", resolveType, testEval())
	if err != nil {
		t.Fatalf("xsiAttributeIdentityKey(type) error = %v", err)
	}
	if !identity.present || identity.name != typeName || identity.key != primitiveKeyForTest(value.PrimitiveQName, typeCanonical) {
		t.Fatalf("xsiAttributeIdentityKey(type) = %+v, want type key", identity)
	}

	anyURI := simpleTypeIDByNameForTest(t, rt, vocab.XSDNamespaceURI, "anyURI")
	ordinaryAnyURI, err := rt.ValueProgram().Validate(anyURI, "one.xsd", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("ValueProgram.Validate(anyURI) error = %v", err)
	}
	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNoNamespaceSchemaLocation}, "  one.xsd\t", nil, testEval())
	if err != nil {
		t.Fatalf("xsiAttributeIdentityKey(noNamespaceSchemaLocation) error = %v", err)
	}
	if !identity.present || identity.name != noNamespaceSchemaLocationName || identity.key != ordinaryAnyURI.IdentityKey() {
		t.Fatalf("xsiAttributeIdentityKey(noNamespaceSchemaLocation) = %+v, want ordinary anyURI key %q", identity, ordinaryAnyURI.IdentityKey())
	}
	emptyAnyURI, err := rt.ValueProgram().Validate(anyURI, "", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("ValueProgram.Validate(empty anyURI) error = %v", err)
	}
	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNoNamespaceSchemaLocation}, " \t", nil, testEval())
	if err != nil {
		t.Fatalf("xsiAttributeIdentityKey(empty noNamespaceSchemaLocation) error = %v", err)
	}
	if !identity.present || identity.name != noNamespaceSchemaLocationName || identity.key != emptyAnyURI.IdentityKey() {
		t.Fatalf("xsiAttributeIdentityKey(empty noNamespaceSchemaLocation) = %+v, want ordinary empty anyURI key %q", identity, emptyAnyURI.IdentityKey())
	}

	uriList := simpleTypeIDByNameForTest(t, rt, "", "URIs")
	ordinaryList, err := rt.ValueProgram().Validate(uriList, "urn:a a.xsd urn:b b.xsd", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("ValueProgram.Validate(list<anyURI>) error = %v", err)
	}
	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrSchemaLocation}, " urn:a\ta.xsd\nurn:b  b.xsd ", nil, testEval())
	if err != nil {
		t.Fatalf("xsiAttributeIdentityKey(schemaLocation) error = %v", err)
	}
	if !identity.present || identity.name != schemaLocationName || identity.key != ordinaryList.IdentityKey() {
		t.Fatalf("xsiAttributeIdentityKey(schemaLocation) = %+v, want ordinary list<anyURI> key %q", identity, ordinaryList.IdentityKey())
	}

	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: "other"}, " a\tb ", nil, testEval())
	if err != nil || identity != (xsiIdentityKey{}) {
		t.Fatalf("xsiAttributeIdentityKey(other) = %+v err %v, want ignored", identity, err)
	}
}

func TestXSIAttributeIdentityKeyErrors(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	ctx := startContext{Line: 2, Column: 3, Path: "/root"}

	identity, err := xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: "unknown"}, "x", nil, testEval())
	if err != nil || identity != (xsiIdentityKey{}) {
		t.Fatalf("xsiAttributeIdentityKey(unknown) = %+v err %v, want ignored", identity, err)
	}

	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNil}, "maybe", nil, testEval())
	if identity != (xsiIdentityKey{}) {
		t.Fatalf("xsiAttributeIdentityKey(invalid nil) = %+v, want empty error result", identity)
	}
	expectXSDCode(t, err, xsderrors.CodeValidationAttribute)

	identity, err = xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrType}, "bad", func(string) (value.ExpandedName, bool) {
		return value.ExpandedName{}, false
	}, testEval())
	if identity != (xsiIdentityKey{}) {
		t.Fatalf("xsiAttributeIdentityKey(invalid type) = %+v, want empty error result", identity)
	}
	expectXSDCode(t, err, xsderrors.CodeValidationAttribute)

	for _, test := range []struct {
		name    string
		local   string
		lexical string
		message string
	}{
		{name: "schemaLocation", local: vocab.XSIAttrSchemaLocation, lexical: "urn:test %zz", message: `invalid xsi:schemaLocation URI "%zz"`},
		{name: "noNamespaceSchemaLocation", local: vocab.XSIAttrNoNamespaceSchemaLocation, lexical: "%zz", message: `invalid xsi:noNamespaceSchemaLocation URI "%zz"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			identity, err := xsiAttributeIdentityKey(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: test.local}, test.lexical, nil, testEval())
			if identity != (xsiIdentityKey{}) {
				t.Fatalf("xsiAttributeIdentityKey(invalid %s) = %+v, want empty error result", test.local, identity)
			}
			expectXSDCode(t, err, xsderrors.CodeValidationAttribute)
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Message() != test.message || diagnostic.Cause() != nil {
				t.Fatalf("diagnostic = %v; want message %q without cause", err, test.message)
			}
		})
	}
}

func simpleTypeIDByNameForTest(t *testing.T, rt *xsdSchema.Schema, ns, local string) xsdSchema.SimpleTypeID {
	t.Helper()

	name, ok := rt.LookupQName(ns, local)
	if !ok {
		t.Fatalf("LookupQName(%q, %q) did not find compiled name", ns, local)
	}
	typ, ok := rt.Type(name)
	if !ok {
		t.Fatalf("Type(%q, %q) did not find compiled type", ns, local)
	}
	id, ok := typ.Simple()
	if !ok {
		t.Fatalf("Type(%q, %q) is not simple", ns, local)
	}
	return id
}

func testLimits() Limits {
	return Limits{InstanceValueWork: defaultMaxInstanceValueWork, InstancePatternWork: defaultMaxInstancePatternWork}
}

func testEval() value.EvaluationLimits {
	return testLimits().evaluation(testPatternTotal())
}

// Every XSI identity evaluation must use the caller-supplied evaluation
// limits: an eval without a funded pattern account is rejected as invalid
// metadata for each attribute kind, which proves no path rebuilds its own.
func TestXSIAttributeIdentityKeyUsesSuppliedEvaluation(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	unfunded := value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: defaultMaxInstancePatternWork}
	resolveType := func(string) (value.ExpandedName, bool) { return value.ExpandedName{Local: "T"}, true }
	for _, local := range []string{vocab.XSIAttrNil, vocab.XSIAttrType, vocab.XSIAttrNoNamespaceSchemaLocation, vocab.XSIAttrSchemaLocation} {
		_, err := xsiAttributeIdentityKey(startContext{}, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: local}, "a b", resolveType, unfunded)
		if diagnostic, ok := errors.AsType[*xsderrors.Error](err); !ok || diagnostic.Code() != xsderrors.CodeInternalInvariant {
			t.Errorf("%s: error = %v, want internal invariant from the unfunded evaluation", local, err)
		}
	}
}

func TestCaptureXSIAttributeDropsOnlyConclusiveValueFailures(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root" nillable="true">
    <xs:complexType/>
    <xs:key name="k"><xs:selector xpath="."/><xs:field xpath="@xsi:nil"/></xs:key>
  </xs:element>
</xs:schema>`)
	elemName := resolveKnownNameForTest(t, rt, "", "root")
	elemID, ok := rt.GlobalElement(elemName)
	if !ok {
		t.Fatal("GlobalElement(root) failed")
	}
	xsiNil := xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNil}
	unfunded := value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: defaultMaxInstancePatternWork}
	tests := []struct {
		name     string
		lexical  string
		eval     value.EvaluationLimits
		wantCode xsderrors.Code
	}{
		{name: "invalid boolean is left to start assessment", lexical: "maybe", eval: testEval()},
		{name: "internal invariant propagates", lexical: "true", eval: unfunded, wantCode: xsderrors.CodeInternalInvariant},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			evaluation := newIdentityEvaluation(rt, identityLimits{})
			ctx := identityTestContext("/root", 1, 1)
			if err := evaluation.startElement(identityElementStart{
				Context: ctx,
				Name:    elemName,
				Element: elemID,
				Mode:    elementAssessed,
			}); err != nil {
				t.Fatalf("startElement() error = %v", err)
			}
			target, err := evaluation.prepareAttributeValue(rt.ResolveName(xsiNil.Space, xsiNil.Local), 1)
			if err != nil {
				t.Fatalf("prepareAttributeValue(xsi:nil) error = %v", err)
			}
			if !target.needsIdentity() {
				t.Fatal("prepareAttributeValue(xsi:nil) did not match the key field")
			}
			err = evaluation.captureXSIAttribute(ctx, target, xsiNil, test.lexical, nil, test.eval)
			if test.wantCode == "" {
				if err != nil {
					t.Fatalf("captureXSIAttribute(%q) error = %v, want nil", test.lexical, err)
				}
				return
			}
			expectXSDCode(t, err, test.wantCode)
		})
	}
}

// primitiveKeyForTest spells the identity key of a primitive value: its kind,
// a record separator and its canonical text.
func primitiveKeyForTest(kind value.PrimitiveKind, canonical string) string {
	return string([]byte{byte(kind), 0x1e}) + canonical
}
