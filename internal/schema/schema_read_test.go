package schema

import (
	"testing"
)

func TestGlobalLookupHelpers(t *testing.T) {
	t.Parallel()

	_, qnames := runtimeGlobalsFixture(t)
	attributes := map[QName]AttributeID{qnames["attr"]: 0}
	types := map[QName]TypeID{qnames["simple"]: simpleRef(0)}
	rt := &Schema{program: schemaProgram{GlobalTypes: types, GlobalAttributes: attributes}}
	if typ, ok := rt.LookupGlobalType(qnames["simple"]); !ok || typ != simpleRef(0) {
		t.Fatalf("LookupGlobalType() = %v, %v; want simple 0, true", typ, ok)
	}
	if typ, ok := rt.LookupGlobalType(qnames["other"]); ok || typ != (TypeID{}) {
		t.Fatalf("LookupGlobalType(missing) = %v, %v; want zero, false", typ, ok)
	}
	if id, ok := rt.LookupGlobalAttribute(qnames["attr"]); !ok || id != 0 {
		t.Fatalf("LookupGlobalAttribute() = %v, %v; want 0, true", id, ok)
	}
	if _, ok := rt.LookupGlobalAttribute(qnames["other"]); ok {
		t.Fatal("LookupGlobalAttribute(missing) found a declaration")
	}
	if got, ok := typeNameByID([]simpleType{{Name: qnames["simple"]}}, nil, simpleRef(0)); !ok || got != qnames["simple"] {
		t.Fatalf("TypeNameByID(simple) = %v, %v; want simple name, true", got, ok)
	}
	if got, ok := typeNameByID(nil, []complexTypeMetadata{{Name: qnames["complex"]}}, complexRef(0)); !ok || got != qnames["complex"] {
		t.Fatalf("TypeNameByID(complex) = %v, %v; want complex name, true", got, ok)
	}
}

func runtimeGlobalsFixture(t *testing.T) (nameTable, map[string]QName) {
	t.Helper()

	names, err := newNameTable(16, []string{EmptyNamespaceURI}, []ExpandedName{
		{Namespace: EmptyNamespaceURI, Local: "attr"},
		{Namespace: EmptyNamespaceURI, Local: "elem"},
		{Namespace: EmptyNamespaceURI, Local: "simple"},
		{Namespace: EmptyNamespaceURI, Local: "complex"},
		{Namespace: EmptyNamespaceURI, Local: "identity"},
		{Namespace: EmptyNamespaceURI, Local: "notation"},
		{Namespace: EmptyNamespaceURI, Local: "other"},
	})
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	qnames := make(map[string]QName)
	for _, local := range []string{"attr", "elem", "simple", "complex", "identity", "notation", "other"} {
		q, ok := names.LookupQName(EmptyNamespaceURI, local)
		if !ok {
			t.Fatalf("missing QName for %s", local)
		}
		qnames[local] = q
	}
	return names, qnames
}
