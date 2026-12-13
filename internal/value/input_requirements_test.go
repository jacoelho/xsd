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
	plainString := define(TypeText{Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespacePreserve, Present: true}}, Base: BuiltinString, ListItem: NoType})
	boundedString := define(TypeText{Base: BuiltinString, ListItem: NoType,
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespacePreserve, Present: true}, MaxLength: CardinalityFacet{Present: true, Value: 3}}})
	refList := define(TypeText{Base: NoType, ListItem: BuiltinIDREF})
	qnameUnion := define(TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{BuiltinString, BuiltinQName}})
	languageUnion := define(TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{BuiltinLanguage, BuiltinString}})
	nestedUnion := define(TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{languageUnion, BuiltinString}})
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	want := map[TypeID]InputRequirements{
		BuiltinString: {LexicalCanonical: true, UnconstrainedString: true, BorrowedText: true},
		BuiltinToken:  {BorrowedText: true},
		BuiltinID:     {DocumentIdentity: true, CarriesID: true},
		BuiltinIDREFS: {DocumentIdentity: true},
		BuiltinQName:  {NeedsQName: true},
		plainString:   {LexicalCanonical: true, UnconstrainedString: true, BorrowedText: true},
		boundedString: {LexicalCanonical: true, BorrowedText: true},
		refList:       {DocumentIdentity: true},
		qnameUnion:    {NeedsQName: true, BorrowedText: true},
		languageUnion: {BorrowedText: true},
		nestedUnion:   {BorrowedText: true},
	}
	for id, expected := range want {
		got, ok := program.InputRequirements(id)
		if !ok || got != expected {
			t.Errorf("InputRequirements(%d) = %+v, %v; want %+v", id, got, ok, expected)
		}
	}
}
