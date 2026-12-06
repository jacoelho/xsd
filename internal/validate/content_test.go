package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestChildPolicies(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	simpleType, complexType := builtinTypeForTest(t, rt, "string"), builtinTypeForTest(t, rt, "anyType")
	tests := []struct {
		name          string
		typ           schema.TypeID
		simpleContent schema.SimpleTypeID
		code          xsderrors.Code
	}{
		{name: "simple type", typ: simpleType, simpleContent: schema.NoSimpleType, code: xsderrors.CodeValidationContent},
		{name: "simple content", typ: complexType, simpleContent: 0, code: xsderrors.CodeValidationContent},
		{name: "element content", typ: complexType, simpleContent: schema.NoSimpleType},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := childContentPolicy(tc.typ, tc.simpleContent); got.code != tc.code {
				t.Fatalf("childContentPolicy() = %+v, want code %q", got, tc.code)
			}
		})
	}
}

func builtinTypeForTest(t *testing.T, rt *schema.Schema, local string) schema.TypeID {
	t.Helper()
	name, ok := rt.ResolveName("http://www.w3.org/2001/XMLSchema", local).LookupQName()
	if !ok {
		t.Fatalf("ResolveName(xs:%s).QName() did not find the name", local)
	}
	typ, ok := rt.LookupGlobalType(name)
	if !ok {
		t.Fatalf("Type(xs:%s) did not find the type", local)
	}
	return typ
}
