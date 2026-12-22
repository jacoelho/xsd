package value

import "slices"

// TypeView is completed construction metadata for schema callers. It remains
// valid across further construction and sealing.
type TypeView struct {
	// Members holds the member types of a union and is nil for any other type.
	// Every restriction of the union shares the slice, so callers must not
	// write it.
	Members []TypeID
	Base    TypeID
	// ListItem is the item type of a list, and NoType for any other type.
	ListItem       TypeID
	Variety        Variety
	Whitespace     WhitespaceMode
	HasEnumeration bool
	// UnionHasFacets reports a union with effective constraints. Inherited
	// facets count: member derivation cannot bypass a restriction.
	UnionHasFacets bool
}

// InputRequirements is the immutable admission and evaluation metadata for a
// type. It is deliberately scalar: validation can query the completed plan
// without copying facet, union, or dependency records.
type InputRequirements struct {
	// NeedsQName reports that a value of the type can hold a QName or
	// NOTATION, so validation needs a Resolver with namespace context.
	NeedsQName bool
	// DocumentIdentity reports that values can project xs:ID or xs:IDREF
	// through the type, a list item, or a union member.
	DocumentIdentity bool
	// CarriesID is the single ID-ness predicate for schema value-constraint
	// and ID-use rules and for instance ID-attribute accounting (I-016).
	CarriesID bool
	// UnconstrainedString reports an atomic xs:string value space with
	// preserved whitespace, no ID/IDREF carriers, and no effective facets,
	// including inherited ones: every lexical form is valid and equals its
	// canonical value, so callers may compare raw text directly.
	UnconstrainedString bool
	// LexicalCanonical reports an atomic xs:string value space with preserved
	// whitespace and no ID/IDREF carriers: an accepted lexical form is its own
	// canonical value, so after validation callers may compare raw text with a
	// canonical constraint. Facets may still reject values.
	LexicalCanonical bool
	// BorrowedText reports that ValidateBytes reads a value of the type from
	// the borrowed bytes when no projection is requested. It validates a value
	// of any other type from a copy, so a caller that holds an owned spelling
	// gives that to Validate instead. AdmitBytes leaves such a type undecided.
	BorrowedText bool
}

// InputRequirements returns the scalar value-admission requirements for a
// sealed program type, and false for a type the seal did not keep. The
// returned value contains no program-owned storage.
func (p *Program) InputRequirements(id TypeID) (InputRequirements, bool) {
	t, ok := p.typeDef(id)
	if !ok || t.variety == varietyDiscarded {
		return InputRequirements{}, false
	}
	return t.inputs, true
}

// InputRequirements returns the scalar requirements of a completed builder
// type.
func (b *Builder) InputRequirements(id TypeID) (InputRequirements, bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return InputRequirements{}, false
	}
	return t.inputs, true
}

// inputRequirements returns the requirements of t. borrowedText is whether
// evalBytes decides a value of t without the typed evaluator.
func inputRequirements(t *typeDef, borrowedText bool) InputRequirements {
	lexicalCanonical := t.variety == Atomic &&
		t.primitive == primitiveString &&
		t.whitespace == WhitespacePreserve &&
		t.carriers == 0
	return InputRequirements{
		NeedsQName:          t.needsQName,
		DocumentIdentity:    t.carriers != 0,
		CarriesID:           t.carriers&carriesID != 0,
		LexicalCanonical:    lexicalCanonical,
		UnconstrainedString: lexicalCanonical && t.facets.present == 0,
		BorrowedText:        borrowedText,
	}
}

// TypeView returns the metadata of a completed builder type.
func (b *Builder) TypeView(id TypeID) (TypeView, bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return TypeView{}, false
	}
	view := TypeView{
		Variety:        t.variety,
		Whitespace:     t.whitespace,
		Base:           t.base,
		ListItem:       NoType,
		HasEnumeration: t.facets.enumeration != nil,
	}
	switch t.variety { //nolint:exhaustive // Only lists and unions are built from other types.
	case List:
		view.ListItem = t.listItem
	case Union:
		view.Members = slices.Clip(t.union)
		view.UnionHasFacets = t.facets.present != 0
	}
	return view, true
}

// NotationWithoutEnumeration reports whether a completed type is atomic
// NOTATION without any effective enumeration. Restriction bases may have this
// property; the schema owner decides which references are actual type uses.
func (b *Builder) NotationWithoutEnumeration(id TypeID) (bare, ok bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return false, false
	}
	return t.variety == Atomic && t.primitive == primitiveNotation && t.facets.enumeration == nil, true
}

// ListItem returns the item type of list type id.
func (p *Program) ListItem(id TypeID) (TypeID, bool) {
	t, ok := p.typeDef(id)
	if !ok || t.variety != List {
		return NoType, false
	}
	return t.listItem, true
}

// completedTypeDef returns the definition of a builtin or committed type of
// an unsealed builder.
func (b *Builder) completedTypeDef(id TypeID) (*typeDef, bool) {
	if !b.mutable() {
		return nil, false
	}
	return b.program.typeDef(id)
}
