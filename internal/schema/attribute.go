package schema

import (
	"errors"
	"slices"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// attributeUseSet is the runtime record for one attribute-use set.
type attributeUseSet struct {
	Index    map[QName]uint32
	Uses     []attributeUse
	Wildcard WildcardID
}

// attributeUse is the construction record for one attribute use. Copies retain
// componentID for set union; publication discards this compiler-local identity.
// Prohibitions remain source-name directives and never enter this record.
type attributeUse struct {
	ValueConstraint *valueConstraint
	Name            QName
	Type            SimpleTypeID
	componentID     uint32
	Required        bool
}

// AttributeUseSetRead exposes validation-facing attribute-use-set behavior
// without exposing raw slot slices to the validator.
type AttributeUseSetRead struct {
	index            map[QName]uint32
	uses             []AttributeUseRead
	required         []uint32
	valueConstraints []uint32
	wildcard         WildcardID
	singleUse        bool
	hasIDUse         bool
}

// AttributeUseSlots is an immutable ordered view of attribute-use slots.
// Its backing slice is never exposed.
type AttributeUseSlots struct {
	values []uint32
}

// Len returns the number of slots.
func (r AttributeUseSlots) Len() int {
	return len(r.values)
}

// At returns slot index.
func (r AttributeUseSlots) At(index int) (uint32, bool) {
	if index < 0 || index >= len(r.values) {
		return 0, false
	}
	return r.values[index], true
}

func attributeUseSetReadHasSingleUse(s *AttributeUseSetRead) bool {
	if len(s.uses) != 1 || len(s.index) != 1 {
		return false
	}
	slot, ok := s.index[s.uses[0].name]
	return ok && slot == 0
}

// publishedValueConstraints holds the one read of each value constraint the
// published attribute uses carry. A use shares its constraint with the
// declaration it references and with every copy a derived type inherits, so
// the uses of a schema retain one read for each distinct constraint, which
// source nodes bound, and not one for each MaxSchemaDependencySteps step.
type publishedValueConstraints map[*valueConstraint]*ValueConstraintRead

// newPublishedValueConstraints sizes the map for the set that carries the
// most constraints. The uses of one set have distinct names, so they share
// no constraint and that count is a lower bound on the distinct constraints;
// it is the exact count when every other set inherits from that one.
func newPublishedValueConstraints(sets []attributeUseSet) publishedValueConstraints {
	most := 0
	for i := range sets {
		constrained := 0
		for _, use := range sets[i].Uses {
			if use.ValueConstraint != nil {
				constrained++
			}
		}
		most = max(most, constrained)
	}
	if most == 0 {
		return nil
	}
	return make(publishedValueConstraints, most)
}

func (p publishedValueConstraints) read(vc *valueConstraint) *ValueConstraintRead {
	if read, ok := p[vc]; ok {
		return read
	}
	read, _ := newValueConstraintReadFromConstraint(vc)
	p[vc] = &read
	return &read
}

func newAttributeUseSetReads(names *nameTable, sets []attributeUseSet, values *value.Builder, unavailable []bool) ([]AttributeUseSetRead, error) {
	out := make([]AttributeUseSetRead, len(sets))
	constraints := newPublishedValueConstraints(sets)
	for i := range sets {
		read, err := newAttributeUseSetRead(names, &sets[i], values, unavailable, constraints)
		if err != nil {
			return nil, err
		}
		out[i] = read
	}
	return out, nil
}

// newAttributeUseSetRead runs on effective uses, after inheritance and
// restriction. HasIDUse and the type facts of each use come only from
// completed value-builder input requirements and unavailable, the build's
// record of types that lost a subcomponent; missing metadata is an invariant
// error, never a cue to scan raw type specifications or ancestry. The read
// takes the index of set without copying it.
func newAttributeUseSetRead(names *nameTable, set *attributeUseSet, values *value.Builder, unavailable []bool, constraints publishedValueConstraints) (AttributeUseSetRead, error) {
	uses := make([]AttributeUseRead, len(set.Uses))
	var required, valueConstraints []uint32
	var hasIDUse bool
	for j := range set.Uses {
		uses[j] = newAttributeUseRead(names, set.Uses[j], constraints)
		input, ok := values.InputRequirements(set.Uses[j].Type)
		if !ok || !validSimpleTypeID(set.Uses[j].Type, len(unavailable)) {
			return AttributeUseSetRead{}, xsderrors.InternalInvariant("attribute use input metadata is invalid", nil)
		}
		uses[j].facts = newAttributeTypeFacts(input, unavailable[set.Uses[j].Type])
		hasIDUse = hasIDUse || input.CarriesID
		if set.Uses[j].Required {
			required = append(required, uint32(j))
		}
		if _, applies := uses[j].AbsentValueConstraint(); applies {
			valueConstraints = append(valueConstraints, uint32(j))
		}
	}
	read := AttributeUseSetRead{
		index:            set.Index,
		uses:             uses,
		required:         slices.Clone(required),
		valueConstraints: slices.Clone(valueConstraints),
		wildcard:         set.Wildcard,
		hasIDUse:         hasIDUse,
	}
	read.singleUse = attributeUseSetReadHasSingleUse(&read)
	return read, nil
}

// HasIDUse reports whether an effective declared use has an ID-derived type.
func (s *AttributeUseSetRead) HasIDUse() bool {
	return s.hasIDUse
}

// UseCount returns the number of declared uses in the set.
func (s *AttributeUseSetRead) UseCount() int {
	return len(s.uses)
}

// UseAt returns the declared use stored at slot.
func (s *AttributeUseSetRead) UseAt(slot int) (AttributeUseRead, bool) {
	if slot < 0 || slot >= len(s.uses) {
		return AttributeUseRead{}, false
	}
	return s.uses[slot], true
}

// DeclaredUse returns the declared use matching name and its slot, if
// present.
func (s *AttributeUseSetRead) DeclaredUse(name QName) (DeclaredAttributeUse, int, bool) {
	var slot uint32
	if !s.singleUse {
		var ok bool
		slot, ok = s.index[name]
		if !ok || !validUint32Index(slot, len(s.uses)) {
			return DeclaredAttributeUse{}, -1, false
		}
	}
	use := &s.uses[slot]
	if use.name != name {
		return DeclaredAttributeUse{}, -1, false
	}
	return DeclaredAttributeUse{typ: use.typ, facts: use.facts, fixed: use.kind == valueConstraintFixed}, int(slot), true
}

// FixedValue returns the fixed value of the declared use stored at slot, if
// it has one.
func (s *AttributeUseSetRead) FixedValue(slot int) (ValueConstraintRead, bool) {
	if slot < 0 || slot >= len(s.uses) || s.uses[slot].kind != valueConstraintFixed {
		return ValueConstraintRead{}, false
	}
	return *s.uses[slot].constraint, true
}

// Wildcard returns the attribute wildcard attached to the set.
func (s *AttributeUseSetRead) Wildcard() WildcardID {
	return s.wildcard
}

// RequiredSlots returns an immutable view of required-use slots.
func (s *AttributeUseSetRead) RequiredSlots() AttributeUseSlots {
	return AttributeUseSlots{values: s.required}
}

// emptyAttributesComplete reports whether an element with no attributes
// satisfies the set and takes no default or fixed value from it.
func (s *AttributeUseSetRead) emptyAttributesComplete() bool {
	return len(s.required) == 0 && len(s.valueConstraints) == 0
}

// ValueConstraintSlots returns slots whose constraints can supply absent values.
func (s *AttributeUseSetRead) ValueConstraintSlots() AttributeUseSlots {
	return AttributeUseSlots{values: s.valueConstraints}
}

// AttributeUseRead exposes validation-facing facts for one declared attribute
// use without exposing compiler-owned storage. A derived type holds a record
// for every use it inherits, one MaxSchemaDependencySteps step each, so the
// record holds what an attribute occurrence reads and a pointer to the rest:
// constraint is nil exactly when kind is valueConstraintNone.
type AttributeUseRead struct {
	constraint *ValueConstraintRead
	name       QName
	typ        SimpleTypeID
	required   bool
	kind       valueConstraintKind
	facts      attributeTypeFacts
}

// attributeTypeFacts packs what validation reads from the type of an
// attribute use for every occurrence of the attribute: whether the type is
// unavailable, and its value.InputRequirements. It fits the padding of
// AttributeUseRead, so publishing it retains nothing.
type attributeTypeFacts uint8

const (
	attributeTypeUnavailable attributeTypeFacts = 1 << iota
	attributeTypeNeedsQName
	attributeTypeDocumentIdentity
	attributeTypeCarriesID
	attributeTypeUnconstrainedString
	attributeTypeLexicalCanonical
	attributeTypeBorrowedText
)

// The conversion compiles only while value.InputRequirements has exactly the
// fields newAttributeTypeFacts packs and DeclaredAttributeUse.InputRequirements
// unpacks, so a requirement added there fails this build instead of reading
// false for every declared attribute.
var _ = struct {
	NeedsQName, DocumentIdentity, CarriesID, UnconstrainedString, LexicalCanonical, BorrowedText bool
}(value.InputRequirements{})

func newAttributeTypeFacts(input value.InputRequirements, unavailable bool) attributeTypeFacts {
	var facts attributeTypeFacts
	for _, fact := range [...]struct {
		holds bool
		bit   attributeTypeFacts
	}{
		{unavailable, attributeTypeUnavailable},
		{input.NeedsQName, attributeTypeNeedsQName},
		{input.DocumentIdentity, attributeTypeDocumentIdentity},
		{input.CarriesID, attributeTypeCarriesID},
		{input.UnconstrainedString, attributeTypeUnconstrainedString},
		{input.LexicalCanonical, attributeTypeLexicalCanonical},
		{input.BorrowedText, attributeTypeBorrowedText},
	} {
		if fact.holds {
			facts |= fact.bit
		}
	}
	return facts
}

// DeclaredAttributeUse is what validation reads from a declared attribute use
// for every occurrence of the attribute. AttributeUseSetRead reads the rest of
// the use by its slot.
type DeclaredAttributeUse struct {
	typ   SimpleTypeID
	facts attributeTypeFacts
	fixed bool
}

// TypeID returns the simple type used to validate the attribute.
func (u DeclaredAttributeUse) TypeID() SimpleTypeID {
	return u.typ
}

// TypeUnavailable reports what Schema.SimpleTypeUnavailable reports for the
// use's type.
func (u DeclaredAttributeUse) TypeUnavailable() bool {
	return u.facts&attributeTypeUnavailable != 0
}

// InputRequirements returns the input requirements of the use's type, as the
// schema's value program reports them.
func (u DeclaredAttributeUse) InputRequirements() value.InputRequirements {
	return value.InputRequirements{
		NeedsQName:          u.facts&attributeTypeNeedsQName != 0,
		DocumentIdentity:    u.facts&attributeTypeDocumentIdentity != 0,
		CarriesID:           u.facts&attributeTypeCarriesID != 0,
		UnconstrainedString: u.facts&attributeTypeUnconstrainedString != 0,
		LexicalCanonical:    u.facts&attributeTypeLexicalCanonical != 0,
		BorrowedText:        u.facts&attributeTypeBorrowedText != 0,
	}
}

// HasFixedValue reports whether the use fixes the attribute's value;
// AttributeUseSetRead.FixedValue returns it.
func (u DeclaredAttributeUse) HasFixedValue() bool {
	return u.fixed
}

// newAttributeUseRead returns an immutable validation read projection for one
// attribute use, whose value constraint it reads from constraints.
func newAttributeUseRead(names *nameTable, use attributeUse, constraints publishedValueConstraints) AttributeUseRead {
	// Adopted WG correction 4363 (I-007 in docs/spec/INTERPRETATIONS.md)
	// makes XSI constraints inapplicable during
	// validation. Keep them on construction records for schema correctness and
	// derivation; publication permits only the four intrinsic XSI declarations.
	if names.Namespace(use.Name.namespace) == vocab.XSINamespaceURI {
		use.ValueConstraint = nil
	}
	read := AttributeUseRead{
		name:     use.Name,
		typ:      use.Type,
		kind:     use.ValueConstraint.kind(),
		required: use.Required,
	}
	if use.ValueConstraint != nil {
		read.constraint = constraints.read(use.ValueConstraint)
	}
	return read
}

// Name returns the runtime QName for the use.
func (u AttributeUseRead) Name() QName {
	return u.name
}

// Required reports whether the attribute must be present.
func (u AttributeUseRead) Required() bool {
	return u.required
}

// AbsentValueConstraint returns the fixed/default value applied when the
// attribute is absent.
func (u AttributeUseRead) AbsentValueConstraint() (ValueConstraintRead, bool) {
	if !u.kind.present() {
		return ValueConstraintRead{}, false
	}
	return *u.constraint, true
}

// AttributeDeclRead exposes validation-facing facts for one global attribute
// declaration without exposing compiler-owned storage.
type AttributeDeclRead struct {
	fixed    ValueConstraintRead
	typ      SimpleTypeID
	hasFixed bool
}

// newAttributeDeclRead returns an immutable validation read projection for one
// global attribute declaration.
func newAttributeDeclRead(decl attributeDecl) AttributeDeclRead {
	fixed, hasFixed := newValueConstraintReadFromConstraint(decl.ValueConstraint.fixedConstraint())
	return AttributeDeclRead{
		typ:      decl.Type,
		fixed:    fixed,
		hasFixed: hasFixed,
	}
}

// newAttributeDeclReadsForDecls returns immutable validation read projections
// for published global attribute declarations.
func newAttributeDeclReadsForDecls(decls []attributeDecl) []AttributeDeclRead {
	out := make([]AttributeDeclRead, len(decls))
	for i := range decls {
		out[i] = newAttributeDeclRead(decls[i])
	}
	return out
}

// attributeDeclReadByID returns the validation read projection for id.
func attributeDeclReadByID(reads []AttributeDeclRead, id AttributeID) (AttributeDeclRead, bool) {
	if !validAttributeID(id, len(reads)) {
		return AttributeDeclRead{}, false
	}
	return reads[id], true
}

// TypeID returns the simple type used to validate the attribute.
func (d AttributeDeclRead) TypeID() SimpleTypeID {
	return d.typ
}

// FixedValue returns the fixed value, if present.
func (d AttributeDeclRead) FixedValue() (ValueConstraintRead, bool) {
	return d.fixed, d.hasFixed
}

// validateAttributeUseSetRecord validates the uses and index of an
// attribute-use set directly from runtime records.
func validateAttributeUseSetRecord(names *nameTable, simpleTypeCount int, set attributeUseSet) error {
	if len(set.Index) != len(set.Uses) {
		return newBuildDefect("attribute use set index size does not match uses")
	}
	for i, use := range set.Uses {
		if err := validateAttributeUseRuntime(names, simpleTypeCount, set.Index, i, use); err != nil {
			return err
		}
	}
	return nil
}

// checkAttributeUseSetIdentity checks the xs:ID rules of an attribute-use
// set: a use whose type is or derives from xs:ID carries no value constraint,
// and the set holds at most one such use.
func checkAttributeUseSetIdentity(rt *schemaBuild, set attributeUseSet) error {
	idAttrs := 0
	for _, use := range set.Uses {
		carriesID, ok := rt.SimpleTypeCarriesID(use.Type)
		if !ok {
			return newBuildDefect("attribute use references invalid type")
		}
		if !carriesID {
			continue
		}
		if use.ValueConstraint != nil {
			return errors.New("ID-typed attribute use stores value constraint")
		}
		idAttrs++
		if idAttrs > 1 {
			return errors.New("attribute use set stores multiple ID attributes")
		}
	}
	return nil
}

// validateAttributeUseRestriction validates one derived attribute use against
// its base use. Attached constraints remain immutable during derivation calls.
func validateAttributeUseRestriction(
	rt *schemaBuild,
	base, derived attributeUse,
) error {
	if base.Required && !derived.Required {
		return errors.New("required attribute cannot become optional by restriction")
	}
	typeDerived := derived.Type == base.Type
	var err error
	if typeDerived {
		err = rt.spendTypeDerivationWork(1)
	} else {
		_, typeDerived, err = deriveTypeMask(rt, simpleRef(derived.Type), simpleRef(base.Type), rt.spendTypeDerivationWork)
	}
	if err != nil {
		return err
	}
	if !typeDerived {
		return errors.New("restricted attribute type is not derived from base")
	}
	baseFixed := base.ValueConstraint.fixedConstraint()
	if baseFixed == nil {
		return nil
	}
	preserved, err := fixedValueConstraintEqual(baseFixed, derived.ValueConstraint.fixedConstraint(), rt.spendTypeDerivationWork)
	if err != nil {
		return err
	}
	if !preserved {
		return errors.New("fixed attribute constraint must be preserved by restriction")
	}
	return nil
}

func validateAttributeUseRuntime(
	names *nameTable,
	simpleTypeCount int,
	index map[QName]uint32,
	i int,
	use attributeUse,
) error {
	if !names.ValidQName(use.Name) || !validSimpleTypeID(use.Type, simpleTypeCount) {
		return newBuildDefect("attribute use references invalid name or type")
	}
	slot, ok := newUint32Index(i)
	if !ok {
		return newBuildDefect("attribute use slot is invalid")
	}
	if indexed, ok := index[use.Name]; !ok || indexed != slot {
		return newBuildDefect("attribute use index does not match use slice")
	}
	return nil
}
