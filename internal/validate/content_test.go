package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestChildPolicies(t *testing.T) {
	t.Parallel()

	if got := childFramePolicy(&frame{Nilled: true}); got.issue.code != xsderrors.CodeValidationNil {
		t.Fatalf("childFramePolicy(nilled) = %+v", got)
	}

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	name := rt.ResolveName("", "child")
	simpleType, complexType := builtinTypeForTest(t, rt, "string"), builtinTypeForTest(t, rt, "anyType")
	tests := []struct {
		name          string
		typ           schema.TypeID
		simpleContent schema.SimpleTypeID
		code          xsderrors.Code
	}{
		{name: "simple type", typ: simpleType, simpleContent: schema.NoSimpleType, code: xsderrors.CodeValidationContent},
		{name: "simple content", typ: complexType, simpleContent: 0, code: xsderrors.CodeValidationContent},
		{name: "no model", typ: complexType, simpleContent: schema.NoSimpleType, code: xsderrors.CodeValidationElement},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := childContentPolicy(tc.typ, tc.simpleContent, schema.ContentState{}, name); got.code != tc.code {
				t.Fatalf("childContentPolicy() = %+v, want code %q", got, tc.code)
			}
		})
	}
}

func TestContentCompletionRequiredPolicy(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	if contentCompletionRequired(false, builtinTypeForTest(t, rt, "anyType"), schema.ContentState{}) {
		t.Fatal("contentCompletionRequired(no model) = true")
	}
	if contentCompletionRequired(false, builtinTypeForTest(t, rt, "string"), schema.ContentState{}) {
		t.Fatal("contentCompletionRequired(simple type) = true")
	}
}

func builtinTypeForTest(t *testing.T, rt *schema.Schema, local string) schema.TypeID {
	t.Helper()
	name, ok := rt.LookupQName("http://www.w3.org/2001/XMLSchema", local)
	if !ok {
		t.Fatalf("LookupQName(xs:%s) did not find the name", local)
	}
	typ, ok := rt.GlobalType(name)
	if !ok {
		t.Fatalf("Type(xs:%s) did not find the type", local)
	}
	return typ
}
