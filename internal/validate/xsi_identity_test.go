package validate

import (
	"encoding/xml"
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestXSIAttributeIdentityKey(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="URIs"><xs:list itemType="xs:anyURI"/></xs:simpleType>
</xs:schema>`)
	ctx := identityTestContext("/root", 2, 3)
	ordinary := func(local, lexical string, resolve value.QNameResolver) value.Value {
		t.Helper()
		v, err := rt.ValueProgram().Validate(simpleTypeIDByNameForTest(t, rt, vocab.XSDNamespaceURI, local), lexical, value.Resolver{QName: resolve}, value.NeedIdentity, testEval(), new(value.Scratch))
		if err != nil {
			t.Fatalf("ValueProgram.Validate(%s, %q) error = %v", local, lexical, err)
		}
		return v
	}

	identity, err := xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNil}, nil, testEval()).identityKey(" 1 ")
	if err != nil {
		t.Fatalf("identityKey(nil) error = %v", err)
	}
	if want := ordinary("boolean", "true", nil).IdentityKey(); identity.invalid || identity.key != want {
		t.Fatalf("identityKey(nil) = %+v, want ordinary boolean true key %q", identity, want)
	}

	resolveType := func(lexical string) (value.ExpandedName, bool) {
		if lexical != "p:T" {
			return value.ExpandedName{}, false
		}
		return value.ExpandedName{Namespace: "urn:test", Local: "T", NamespaceID: 1}, true
	}
	identity, err = xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrType}, resolveType, testEval()).identityKey(" p:T ")
	if err != nil {
		t.Fatalf("identityKey(type) error = %v", err)
	}
	if want := ordinary("QName", "p:T", resolveType).IdentityKey(); identity.invalid || identity.key != want {
		t.Fatalf("identityKey(type) = %+v, want ordinary QName key %q", identity, want)
	}

	anyURI := simpleTypeIDByNameForTest(t, rt, vocab.XSDNamespaceURI, "anyURI")
	ordinaryAnyURI, err := rt.ValueProgram().Validate(anyURI, "one.xsd", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		t.Fatalf("ValueProgram.Validate(anyURI) error = %v", err)
	}
	identity, err = xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNoNamespaceSchemaLocation}, nil, testEval()).identityKey("  one.xsd\t")
	if err != nil {
		t.Fatalf("identityKey(noNamespaceSchemaLocation) error = %v", err)
	}
	if identity.invalid || identity.key != ordinaryAnyURI.IdentityKey() {
		t.Fatalf("identityKey(noNamespaceSchemaLocation) = %+v, want ordinary anyURI key %q", identity, ordinaryAnyURI.IdentityKey())
	}
	emptyAnyURI, err := rt.ValueProgram().Validate(anyURI, "", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		t.Fatalf("ValueProgram.Validate(empty anyURI) error = %v", err)
	}
	identity, err = xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrNoNamespaceSchemaLocation}, nil, testEval()).identityKey(" \t")
	if err != nil {
		t.Fatalf("identityKey(empty noNamespaceSchemaLocation) error = %v", err)
	}
	if identity.invalid || identity.key != emptyAnyURI.IdentityKey() {
		t.Fatalf("identityKey(empty noNamespaceSchemaLocation) = %+v, want ordinary empty anyURI key %q", identity, emptyAnyURI.IdentityKey())
	}

	uriList := simpleTypeIDByNameForTest(t, rt, "", "URIs")
	ordinaryList, err := rt.ValueProgram().Validate(uriList, "urn:a a.xsd urn:b b.xsd", value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		t.Fatalf("ValueProgram.Validate(list<anyURI>) error = %v", err)
	}
	identity, err = xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrSchemaLocation}, nil, testEval()).identityKey(" urn:a\ta.xsd\nurn:b  b.xsd ")
	if err != nil {
		t.Fatalf("identityKey(schemaLocation) error = %v", err)
	}
	if identity.invalid || identity.key != ordinaryList.IdentityKey() {
		t.Fatalf("identityKey(schemaLocation) = %+v, want ordinary list<anyURI> key %q", identity, ordinaryList.IdentityKey())
	}
}

func TestXSIEvaluationOfANameTheSchemaDoesNotDeclareIsAnInternalInvariant(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="declaredElement"/></xs:schema>`)

	for _, test := range []struct {
		name      string
		attribute xml.Name
	}{
		{name: "a name the schema does not hold", attribute: xml.Name{Space: vocab.XSINamespaceURI, Local: "other"}},
		{name: "a name the schema holds for no attribute", attribute: xml.Name{Local: "declaredElement"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := xsiEvaluationForTest(identityTestContext("", 0, 0), rt, test.attribute, nil, testEval()).identityKey("a")
			expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
			err = xsiEvaluationForTest(identityTestContext("", 0, 0), rt, test.attribute, nil, testEval()).checkSchemaLocationHint("a")
			expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
		})
	}
}

func TestXSIAttributeWithoutAValidDeclaredValueHasNoIdentityKeyAndNoDiagnostic(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	ctx := identityTestContext("/root", 2, 3)
	unbound := func(string) (value.ExpandedName, bool) { return value.ExpandedName{}, false }

	for _, test := range []struct {
		name    string
		local   string
		lexical string
	}{
		{name: "nil that is not a boolean", local: vocab.XSIAttrNil, lexical: "maybe"},
		{name: "type with an unbound prefix", local: vocab.XSIAttrType, lexical: "p:bad"},
		{name: "schemaLocation item that is not a URI", local: vocab.XSIAttrSchemaLocation, lexical: "urn:test %zz"},
		{name: "noNamespaceSchemaLocation that is not a URI", local: vocab.XSIAttrNoNamespaceSchemaLocation, lexical: "%zz"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			identity, err := xsiEvaluationForTest(ctx, rt, xml.Name{Space: vocab.XSINamespaceURI, Local: test.local}, unbound, testEval()).identityKey(test.lexical)
			if err != nil || !identity.invalid || identity.key != "" || identity.textBytes != 0 {
				t.Fatalf("identityKey(%q) = %+v, error %v; want an invalid value with no key and no error", test.lexical, identity, err)
			}
		})
	}
}

func simpleTypeIDByNameForTest(t *testing.T, rt *schema.Schema, ns, local string) schema.SimpleTypeID {
	t.Helper()

	name, ok := rt.ResolveName(ns, local).LookupQName()
	if !ok {
		t.Fatalf("ResolveName(%q, %q).QName() did not find compiled name", ns, local)
	}
	typ, ok := rt.LookupGlobalType(name)
	if !ok {
		t.Fatalf("Type(%q, %q) did not find compiled type", ns, local)
	}
	var start schema.TypeStart
	if rt.TypeStart(typ, schema.NoElement, &start); start.Frame.SimpleContent == schema.NoSimpleType {
		t.Fatalf("Type(%q, %q) has no simple content", ns, local)
	}
	return start.Frame.SimpleContent
}

func xsiEvaluationForTest(ctx startContext, rt *schema.Schema, name xml.Name, resolve value.QNameResolver, eval value.EvaluationLimits) *xsiEvaluation {
	return &xsiEvaluation{ctx: ctx, rt: rt, name: name, resolver: value.Resolver{QName: resolve}, eval: eval, scratch: new(value.Scratch)}
}

func testLimits() validationLimits {
	return validationLimits{MaxInstanceValueWork: defaultMaxInstanceValueWork, MaxInstancePatternWork: defaultMaxInstancePatternWork}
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
		_, err := xsiEvaluationForTest(identityTestContext("", 0, 0), rt, xml.Name{Space: vocab.XSINamespaceURI, Local: local}, resolveType, unfunded).identityKey("a b")
		if diagnostic, ok := errors.AsType[*xsderrors.Error](err); !ok || diagnostic.Code() != xsderrors.CodeInternalInvariant {
			t.Errorf("%s: error = %v, want internal invariant from the unfunded evaluation", local, err)
		}
	}
}

func TestCaptureXSIAttributeReportsOnlyFailuresThatEndTheDocument(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <xs:element name="root" nillable="true">
    <xs:complexType/>
    <xs:key name="k"><xs:selector xpath="."/><xs:field xpath="@xsi:nil"/></xs:key>
  </xs:element>
</xs:schema>`)
	elemName := resolveKnownNameForTest(t, rt, "", "root")
	elemID, ok := rt.LookupGlobalElement(elemName)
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
			evaluation := newIdentityEvaluationForTest(rt)
			ctx := identityTestContext("/root", 1, 1)
			if err := evaluation.startElement(identityElementStart{
				context: ctx,
				name:    elemName,
				element: elemID,
				mode:    elementAssessed,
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
			err = evaluation.captureXSIAttribute(target, xsiEvaluationForTest(ctx, rt, xsiNil, nil, test.eval), test.lexical)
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
