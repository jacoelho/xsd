package value

import "slices"

// TypeView is completed construction metadata for schema callers. Slices in a
// returned view are caller-owned copies; the program owns the type records.
type TypeView struct {
	Union          []TypeID
	Base           TypeID
	ListItem       TypeID
	Variety        Variety
	Primitive      PrimitiveKind
	Whitespace     WhitespaceMode
	HasEnumeration bool
}

// InputRequirements is the immutable admission and evaluation metadata for a
// type. It is deliberately scalar: validation can query the completed plan
// without copying facet, union, or dependency records.
type InputRequirements struct {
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
	// gives that to Validate instead.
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
		t.primitive == PrimitiveString &&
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

// scansBorrowedText reports whether evalBytes decides a value of t, an atomic
// or list type, without the typed evaluator.
func scansBorrowedText(t *typeDef) bool {
	return t.facets.raw.kind != rawPlanNone
}

// probesBorrowedText reports whether evalUnionBytes tries the members of
// union t on borrowed text. A union that projects identity or carries a
// facet goes to the typed evaluator, which keeps the selected member's value.
func probesBorrowedText(t *typeDef) bool {
	return t.carriers == 0 && t.facets.present == 0
}

// readsBorrowedText reports whether evalBytes decides a value of t, the type
// being completed, without the typed evaluator. evalUnionBytes leaves a value
// to the typed evaluator as soon as a member it tries does, and it tries the
// first member for every value. That member is committed, so its answer is
// stored.
func (p *Program) readsBorrowedText(t *typeDef) bool {
	if t.variety != Union {
		return scansBorrowedText(t)
	}
	first, ok := p.typeDef(t.union[0])
	return ok && probesBorrowedText(t) && first.inputs.BorrowedText
}

// TypeView returns the metadata of a completed builder type.
func (b *Builder) TypeView(id TypeID) (TypeView, bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return TypeView{}, false
	}
	view := TypeView{
		Variety:        t.variety,
		Primitive:      t.primitive,
		Whitespace:     t.whitespace,
		Base:           t.base,
		ListItem:       t.listItem,
		Union:          append([]TypeID(nil), t.union...),
		HasEnumeration: t.facets.enumeration != nil,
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
	return t.variety == Atomic && t.primitive == PrimitiveNotation && t.facets.enumeration == nil, true
}

// UnionHasFacets reports whether a completed union has effective constraints.
// Inherited facets count: member derivation cannot bypass a restriction.
func (b *Builder) UnionHasFacets(id TypeID) (constrained, ok bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return false, false
	}
	return t.variety == Union && t.facets.present != 0, true
}

// ListItem returns the item type of list type id.
func (p *Program) ListItem(id TypeID) (TypeID, bool) {
	t, ok := p.typeDef(id)
	if !ok || t.variety != List {
		return NoType, false
	}
	return t.listItem, true
}

// ConstructorUses is an immutable view of immediate list-item or union-member
// type uses. Atomic restriction bases are excluded. Its zero value is empty.
// A returned view remains valid across further construction and sealing.
type ConstructorUses struct {
	members []TypeID
	item    TypeID
	list    bool
}

// Len returns the number of immediate constructor uses.
func (u ConstructorUses) Len() int {
	if u.list {
		return 1
	}
	return len(u.members)
}

// At returns the type at index, or false when index is outside the view.
func (u ConstructorUses) At(index int) (TypeID, bool) {
	if index < 0 || index >= u.Len() {
		return NoType, false
	}
	if u.list {
		return u.item, true
	}
	return u.members[index], true
}

// ConstructorUses borrows immutable dependencies from a completed definition.
// Invalid, reserved or sealed builder queries return false rather than an empty
// successful view. Committed definitions cannot be completed again.
func (b *Builder) ConstructorUses(id TypeID) (ConstructorUses, bool) {
	t, ok := b.completedTypeDef(id)
	if !ok {
		return ConstructorUses{}, false
	}
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		return ConstructorUses{}, true
	case List:
		return ConstructorUses{item: t.listItem, list: true}, true
	case Union:
		return ConstructorUses{members: t.union}, true
	default:
		return ConstructorUses{}, false
	}
}

// completedTypeDef returns the definition of a builtin or committed type of
// an unsealed builder.
func (b *Builder) completedTypeDef(id TypeID) (*typeDef, bool) {
	if !b.mutable() {
		return nil, false
	}
	return b.program.typeDef(id)
}

// typeNeedsQName reports whether evaluating t, the type being completed,
// needs a QName resolver. Its list item and union members are committed, so
// their answers are stored.
func (p *Program) typeNeedsQName(t *typeDef) bool {
	if t.primitive == PrimitiveQName || t.primitive == PrimitiveNotation {
		return true
	}
	switch t.variety { //nolint:exhaustive // an atomic type has no members, and Complete admits no other variety.
	case List:
		return p.committedNeedsQName(t.listItem)
	case Union:
		return slices.ContainsFunc(t.union, p.committedNeedsQName)
	default:
		return false
	}
}

func (p *Program) committedNeedsQName(id TypeID) bool {
	child, ok := p.typeDef(id)
	return ok && child.needsQName
}
