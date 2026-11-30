package value

import "testing"

func TestSealedInputRequirementsMatchTypeDefinitions(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	define := func(spec TypeText) TypeID {
		t.Helper()
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		if err := CompleteText(builder, id, spec); err != nil {
			t.Fatal(err)
		}
		return id
	}
	plainString := define(TypeText{Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespacePreserve, Present: true}}, Base: builtinString, ListItem: NoType})
	boundedString := define(TypeText{Base: builtinString, ListItem: NoType,
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespacePreserve, Present: true}, MaxLength: CardinalityFacet{Present: true, Value: 3}}})
	refList := define(TypeText{Base: NoType, ListItem: builtinIDREF})
	qnameUnion := define(TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{builtinString, builtinQName}})
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	want := map[TypeID]InputRequirements{
		builtinString: {LexicalCanonical: true, UnconstrainedString: true, BorrowedText: true},
		builtinToken:  {BorrowedText: true},
		builtinID:     {DocumentIdentity: true, CarriesID: true},
		builtinIDREFS: {DocumentIdentity: true},
		builtinQName:  {NeedsQName: true},
		plainString:   {LexicalCanonical: true, UnconstrainedString: true, BorrowedText: true},
		boundedString: {LexicalCanonical: true, BorrowedText: true},
		refList:       {DocumentIdentity: true},
		qnameUnion:    {NeedsQName: true, BorrowedText: true},
	}
	for id, expected := range want {
		got, ok := program.InputRequirements(id)
		if !ok || got != expected {
			t.Errorf("InputRequirements(%d) = %+v, %v; want %+v", id, got, ok, expected)
		}
	}
	for id := TypeID(0); id < qnameUnion+1; id++ {
		def, _ := program.typeDef(id)
		got, ok := program.InputRequirements(id)
		if !ok || got != inputRequirements(def) {
			t.Errorf("InputRequirements(%d) = %+v, want recomputed %+v", id, got, inputRequirements(def))
		}
	}
}
