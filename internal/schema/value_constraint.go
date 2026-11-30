package schema

import (
	"errors"

	"github.com/jacoelho/xsd/internal/lex"
	valuepkg "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// valueConstraint is a prevalidated {value constraint}: one value that is
// either a default or, when Fixed is set, a fixed value. A nil
// *valueConstraint means absent. Once attached to a runtime component, the
// value is immutable; declarations and uses may share the same pointer.
// The cached value's type is the exact owning simple type, including an outer
// union, never the member that accepted the text; publication rejects a
// member-typed cache even when that member accepts the same lexical value.
type valueConstraint struct {
	Lexical       string
	Canonical     string
	ResolvedNames []resolvedValueName
	Value         valuepkg.Value
	Fixed         bool
}

// sourceValueConstraint returns the unvalidated constraint that the default
// and fixed attributes of n, an xs:element or xs:attribute, give, or nil when
// they give none. Start-tag admission rejects a source that gives both
// (checkValueConstraintAttributes), so both here is an internal invariant.
func sourceValueConstraint(n *schemaNode, defaultAttr, fixedAttr lexicalAttribute) (*valueConstraint, error) {
	switch {
	case defaultAttr.Present && fixedAttr.Present:
		return nil, withSchemaCompileLocation(n, xsderrors.InternalInvariant("start tag admitted default with fixed", nil))
	case defaultAttr.Present:
		return &valueConstraint{Lexical: defaultAttr.Value}, nil
	case fixedAttr.Present:
		return &valueConstraint{Lexical: fixedAttr.Value, Fixed: true}, nil
	default:
		return nil, nil //nolint:nilnil // A nil constraint is the absent {value constraint}; see valueConstraint.
	}
}

// valueConstraintKind is the variety of a {value constraint}: absent, default
// or fixed.
type valueConstraintKind uint8

const (
	valueConstraintNone valueConstraintKind = iota
	valueConstraintDefault
	valueConstraintFixed
)

func (k valueConstraintKind) present() bool {
	return k != valueConstraintNone
}

// label names k in diagnostics.
func (k valueConstraintKind) label() string {
	switch k {
	case valueConstraintDefault:
		return "default"
	case valueConstraintFixed:
		return "fixed"
	case valueConstraintNone:
	}
	return "absent"
}

// valueConstraintOwner is the kind of component that carries a {value
// constraint}.
type valueConstraintOwner uint8

const (
	valueConstraintOwnerElementDeclaration valueConstraintOwner = iota
	valueConstraintOwnerAttributeDeclaration
	valueConstraintOwnerAttributeUse
)

// label names o in diagnostics.
func (o valueConstraintOwner) label() string {
	switch o {
	case valueConstraintOwnerElementDeclaration:
		return elementDeclarationLabel
	case valueConstraintOwnerAttributeDeclaration:
		return attributeDeclarationLabel
	case valueConstraintOwnerAttributeUse:
		return attributeUseLabel
	}
	return "component"
}

// kind classifies vc; nil is valueConstraintNone.
func (vc *valueConstraint) kind() valueConstraintKind {
	switch {
	case vc == nil:
		return valueConstraintNone
	case vc.Fixed:
		return valueConstraintFixed
	default:
		return valueConstraintDefault
	}
}

// fixedConstraint returns vc when it is fixed and nil otherwise.
func (vc *valueConstraint) fixedConstraint() *valueConstraint {
	if vc == nil || !vc.Fixed {
		return nil
	}
	return vc
}

// valueConstraintValidation is the runtime projection needed to validate cached
// value-constraint shape and owner type references.
type valueConstraintValidation struct {
	Lexical          string
	Canonical        string
	Value            valuepkg.Value
	HasResolvedNames bool
}

// ValueConstraintRead exposes prevalidated default/fixed value data to
// validation without exposing compiler-owned pointer storage.
type ValueConstraintRead struct {
	application string
	canonical   string
	value       valuepkg.Value
}

// newValueConstraintRead returns the immutable validation read projection for
// one prevalidated value constraint.
func newValueConstraintRead(application, canonical string, value valuepkg.Value) ValueConstraintRead {
	return ValueConstraintRead{
		application: application,
		canonical:   canonical,
		value:       value,
	}
}

// newValueConstraintReadFromConstraint returns the immutable validation read
// projection for one prevalidated value constraint.
func newValueConstraintReadFromConstraint(vc *valueConstraint) (ValueConstraintRead, bool) {
	if vc == nil {
		return ValueConstraintRead{}, false
	}
	application := valueConstraintApplication(vc.Lexical, vc.Canonical, vc.Value)
	return newValueConstraintRead(application, vc.Canonical, vc.Value), true
}

func valueConstraintApplication(lexical, canonical string, value valuepkg.Value) string {
	if value.HasQualifiedNames() {
		// Expanded QName/NOTATION projections are not lexical XML values.
		return lexical
	}
	return canonical
}

// ApplicationText returns the lexical spelling for applying the constraint.
// Context-free values use canonical text; resolved names retain source spelling.
func (v ValueConstraintRead) ApplicationText() string {
	return v.application
}

// CanonicalText returns the canonical text used for fixed-value comparison.
func (v ValueConstraintRead) CanonicalText() string {
	return v.canonical
}

// Value returns the cached canonical value.
func (v ValueConstraintRead) Value() valuepkg.Value {
	return v.value
}

// ElementValueConstraints exposes prevalidated default/fixed values attached to
// one element declaration.
type ElementValueConstraints struct {
	constraint elementConstraintRead
	owner      TypeID
}

// OwnerType returns the declaration type that validated the cached value.
func (c ElementValueConstraints) OwnerType() TypeID {
	return c.owner
}

// FixedValue returns the fixed value, if present.
func (c ElementValueConstraints) FixedValue() (ValueConstraintRead, bool) {
	if c.constraint.kind != valueConstraintFixed {
		return ValueConstraintRead{}, false
	}
	return c.constraint.value, true
}

// DefaultValueConstraint returns the default value, if present.
func (c ElementValueConstraints) DefaultValueConstraint() (ValueConstraintRead, bool) {
	if c.constraint.kind != valueConstraintDefault {
		return ValueConstraintRead{}, false
	}
	return c.constraint.value, true
}

// resolvedValueName records one QName resolution proof entry captured while
// validating a value constraint.
type resolvedValueName struct {
	Lexical string
	NS      string
	Local   string
}

// valueConstraintNameReplay replays QName resolution proofs captured while
// validating a value constraint.
type valueConstraintNameReplay struct {
	entries []resolvedValueName
	used    []bool
}

// newValueConstraintNameReplay validates resolved QName proof entries and
// returns replay state for datatype validation.
func newValueConstraintNameReplay(entries []resolvedValueName) (valueConstraintNameReplay, error) {
	seen := make(map[string]resolvedValueName, len(entries))
	for _, entry := range entries {
		parts, valid := resolvedValueNameLexicalParts(entry.Lexical)
		if !valid || entry.Local != parts.Local {
			return valueConstraintNameReplay{}, newBuildDefect("resolved name proof is not deterministic")
		}
		prev, ok := seen[entry.Lexical]
		if !ok {
			seen[entry.Lexical] = entry
			continue
		}
		if prev.NS != entry.NS || prev.Local != entry.Local {
			return valueConstraintNameReplay{}, newBuildDefect("resolved name proof is not deterministic")
		}
	}
	return valueConstraintNameReplay{
		entries: entries,
		used:    make([]bool, len(entries)),
	}, nil
}

// ResolveQName replays one captured QName resolution.
func (r *valueConstraintNameReplay) ResolveQName(lexical string) (valuepkg.ExpandedName, bool) {
	parts, ok := resolvedValueNameLexicalParts(lexical)
	if !ok {
		return valuepkg.ExpandedName{}, false
	}
	for i, resolved := range r.entries {
		if r.used[i] || resolved.Lexical != lexical {
			continue
		}
		if resolved.Local != parts.Local {
			return valuepkg.ExpandedName{}, false
		}
		r.used[i] = true
		return valuepkg.ExpandedName{Namespace: resolved.NS, Local: resolved.Local}, true
	}
	return valuepkg.ExpandedName{}, false
}

func resolvedValueNameLexicalParts(lexical string) (lex.QName, bool) {
	return lex.SplitQName(lex.TrimXMLWhitespaceString(lexical))
}

// constraintIdentity is the equality projection used when runtime rules
// must prove that an inherited value constraint was preserved unchanged.
type constraintIdentity struct {
	Lexical       string
	Canonical     string
	ResolvedNames []resolvedValueName
	Value         valuepkg.Value
	Present       bool
}

// newValueConstraintIdentity returns the equality projection for a
// prevalidated value constraint.
func newValueConstraintIdentity(vc *valueConstraint) constraintIdentity {
	if vc == nil {
		return constraintIdentity{}
	}
	return cloneValueConstraintIdentity(constraintIdentity{
		ResolvedNames: vc.ResolvedNames,
		Lexical:       vc.Lexical,
		Canonical:     vc.Canonical,
		Value:         vc.Value,
		Present:       true,
	})
}

// fixedValueConstraintEqual reports whether two fixed value constraints carry
// the same actual value. Exact lexical preservation is checked separately by
// valueConstraintIdentityEqual.
func fixedValueConstraintEqual(base, derived constraintIdentity) bool {
	if base.Present != derived.Present {
		return false
	}
	if !base.Present {
		return true
	}
	return fixedValueEqual(base, derived)
}

// fixedValueEqual compares untyped (mixed or anySimpleType-free) constraints
// as strings and typed ones only in value space; internal/value owns typed
// equality, so no lexical or canonical fallback applies.
func fixedValueEqual(base, derived constraintIdentity) bool {
	if base.Value.Type() == valuepkg.NoType || derived.Value.Type() == valuepkg.NoType {
		return base.Canonical == derived.Canonical
	}
	return base.Value.Equal(derived.Value)
}

// newValueConstraintValidation returns the runtime validation projection for a
// prevalidated value constraint.
func newValueConstraintValidation(vc *valueConstraint) valueConstraintValidation {
	if vc == nil {
		return valueConstraintValidation{}
	}
	return valueConstraintValidation{
		Lexical:          vc.Lexical,
		Canonical:        vc.Canonical,
		Value:            vc.Value,
		HasResolvedNames: len(vc.ResolvedNames) != 0,
	}
}

// valueConstraintComplexType is the complex-type projection needed to
// determine the owner type for an element value constraint.
type valueConstraintComplexType struct {
	Content     contentModelID
	TextType    SimpleTypeID
	ContentKind complexContentVariety
}

// newValueConstraintComplexTypeForComplexType projects a runtime complex type
// into the shape needed to determine an element value-constraint owner.
func newValueConstraintComplexTypeForComplexType(ct complexTypeMetadata) valueConstraintComplexType {
	return valueConstraintComplexType{
		Content:     ct.Content,
		TextType:    ct.TextType,
		ContentKind: ct.ContentKind,
	}
}

// elementValueConstraintType returns the simple type that must own an element's
// value constraint, admitting mixed content only when it is emptiable.
// NoSimpleType means the constraint is allowed only as mixed lexical text.
func elementValueConstraintType(
	rt *schemaBuild,
	analysis *contentModelAnalysis,
	typ TypeID,
) (SimpleTypeID, error) {
	owner, mixed, err := elementValueConstraintOwner(rt, typ)
	if err != nil || !mixed.present {
		return owner, err
	}
	if analysis == nil {
		return NoSimpleType, newBuildDefect("content model analysis is nil")
	}
	emptiable, err := analysis.ModelEmptiable(mixed.content)
	if err != nil {
		return NoSimpleType, err
	}
	if !emptiable {
		return NoSimpleType, errors.New("element value constraint requires simple content")
	}
	return NoSimpleType, nil
}

// mixedValueConstraintContent is the content model of a mixed complex type
// that an element value constraint applies to as lexical text.
type mixedValueConstraintContent struct {
	content contentModelID
	present bool
}

// elementValueConstraintOwner returns the simple type the records of typ give
// an element's value constraint: the type itself, the text type of simple
// content, or NoSimpleType with the content model of mixed content.
func elementValueConstraintOwner(rt *schemaBuild, typ TypeID) (SimpleTypeID, mixedValueConstraintContent, error) {
	if id, ok := typ.Simple(); ok {
		return id, mixedValueConstraintContent{}, nil
	}
	id, ok := typ.Complex()
	if !ok || rt == nil {
		return NoSimpleType, mixedValueConstraintContent{}, newBuildDefect("element value constraint references invalid type")
	}
	ct, ok := rt.ValueConstraintComplexType(id)
	if !ok {
		return NoSimpleType, mixedValueConstraintContent{}, newBuildDefect("element value constraint references invalid type")
	}
	switch {
	case ct.ContentKind.Simple():
		return ct.TextType, mixedValueConstraintContent{}, nil
	case ct.ContentKind.Mixed():
		return NoSimpleType, mixedValueConstraintContent{content: ct.Content, present: true}, nil
	default:
		return NoSimpleType, mixedValueConstraintContent{}, errors.New("element value constraint requires simple content")
	}
}

// validateValueConstraintShape validates cached value-constraint metadata that
// is independent of datatype replay.
func validateValueConstraintShape(rt *schemaBuild, vc valueConstraintValidation, expected SimpleTypeID) error {
	if expected == NoSimpleType {
		if vc.Value.CanonicalText() != vc.Canonical {
			return newBuildDefect("canonical value mismatch")
		}
		if vc.Value.Type() != valuepkg.NoType ||
			vc.Canonical != vc.Lexical ||
			vc.Value.IDs() != "" ||
			vc.Value.IDRefs() != "" ||
			vc.Value.HasIdentity() ||
			vc.HasResolvedNames {
			return newBuildDefect("mixed value constraint is not untyped lexical text")
		}
		return nil
	}
	if rt == nil {
		return newBuildDefect("value type does not match owner type")
	}
	_, ok := rt.valueBuilder.InputRequirements(vc.Value.Type())
	if !ok {
		return newBuildDefect("value type does not match owner type")
	}
	if vc.Value.Type() != expected {
		return newBuildDefect("value type does not match owner type")
	}
	if vc.Value.CanonicalText() != vc.Canonical {
		return newBuildDefect("canonical value mismatch")
	}
	return nil
}

// validateResolvedNameProof checks that each proof entry is a valid QName
// field of the application text. Membership only: a union retry can record one
// field more than once.
func validateResolvedNameProof(application string, names []resolvedValueName) error {
	fields := make(map[string]struct{})
	for field := range lex.XMLFieldsSeq(application) {
		fields[field] = struct{}{}
	}
	for _, entry := range names {
		if _, ok := fields[entry.Lexical]; !ok {
			return newBuildDefect("resolved name proof is not used by the value constraint")
		}
		if _, ok := resolvedValueNameLexicalParts(entry.Lexical); !ok {
			return newBuildDefect("resolved name proof is not a valid QName")
		}
	}
	return nil
}
