package schema

import (
	"errors"

	"github.com/jacoelho/xsd/internal/value"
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
	Lexical string
	Value   value.Value
	Fixed   bool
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
	Lexical string
	Value   value.Value
}

// ValueConstraintRead exposes prevalidated default/fixed value data to
// validation without exposing compiler-owned pointer storage.
type ValueConstraintRead struct {
	application string
	value       value.Value
}

// newValueConstraintRead returns the immutable validation read projection for
// one prevalidated value constraint.
func newValueConstraintRead(application string, v value.Value) ValueConstraintRead {
	return ValueConstraintRead{
		application: application,
		value:       v,
	}
}

// newValueConstraintReadFromConstraint returns the immutable validation read
// projection for one prevalidated value constraint.
func newValueConstraintReadFromConstraint(vc *valueConstraint) (ValueConstraintRead, bool) {
	if vc == nil {
		return ValueConstraintRead{}, false
	}
	return newValueConstraintRead(valueConstraintApplication(vc.Lexical, vc.Value), vc.Value), true
}

func valueConstraintApplication(lexical string, v value.Value) string {
	if v.HasQualifiedNames() {
		// Expanded QName/NOTATION projections are not lexical XML values.
		return lexical
	}
	return v.CanonicalText()
}

// ApplicationText returns the lexical spelling for applying the constraint.
// Context-free values use canonical text; resolved names retain source spelling.
func (v ValueConstraintRead) ApplicationText() string {
	return v.application
}

// CanonicalText returns the canonical text used for fixed-value comparison.
func (v ValueConstraintRead) CanonicalText() string {
	return v.value.CanonicalText()
}

// DiagnosticText returns the text a diagnostic quotes
// (value.Value.DiagnosticText): the canonical text, or, for a value that
// holds a namespace name, the text that writes every name
// "{namespace}local".
func (v ValueConstraintRead) DiagnosticText() string {
	return v.value.DiagnosticText()
}

// Value returns the cached canonical value.
func (v ValueConstraintRead) Value() value.Value {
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

// fixedValueComparisonBytesPerStep is how much of the shorter of two fixed
// values one step of the caller's budget pays for when
// fixedValueConstraintEqual compares them: bytes of its identity text
// (value.Value.IdentityTextBytes), or of its canonical text when it has no
// simple type.
const fixedValueComparisonBytesPerStep = 4 << 10

// fixedValueConstraintEqual reports whether two fixed value constraints, nil
// when absent, carry the same actual value, whatever their lexical forms. A
// constraint compared with itself, as when a use restates the declaration its
// base references, is equal without being read. Comparing two constraints
// reads both values, so spend is first charged one step for each
// fixedValueComparisonBytesPerStep bytes of the shorter one: derived types can
// restate one long value any number of times, and only the charge bounds
// that work.
func fixedValueConstraintEqual(base, derived *valueConstraint, spend func(steps int) error) (bool, error) {
	if base == derived {
		return true, nil
	}
	if base == nil || derived == nil {
		return false, nil
	}
	if err := spend(min(base.comparedBytes(), derived.comparedBytes()) / fixedValueComparisonBytesPerStep); err != nil {
		return false, err
	}
	return fixedValueEqual(base, derived), nil
}

// comparedBytes returns the length of the text of vc that fixedValueEqual
// can read.
func (vc *valueConstraint) comparedBytes() int {
	if vc.Value.Type() == value.NoType {
		return len(vc.Value.CanonicalText())
	}
	return vc.Value.IdentityTextBytes()
}

// fixedValueEqual compares untyped (mixed or anySimpleType-free) constraints
// as strings and typed ones only in value space; internal/value owns typed
// equality, so no lexical or canonical fallback applies.
func fixedValueEqual(base, derived *valueConstraint) bool {
	if base.Value.Type() == value.NoType || derived.Value.Type() == value.NoType {
		// The canonical text of a QName or NOTATION value is no lexical
		// form, so untyped text never equals it.
		if base.Value.HasQualifiedNames() || derived.Value.HasQualifiedNames() {
			return false
		}
		return base.Value.CanonicalText() == derived.Value.CanonicalText()
	}
	return base.Value.Equal(derived.Value)
}

// newValueConstraintValidation returns the runtime validation projection for a
// prevalidated value constraint.
func newValueConstraintValidation(vc *valueConstraint) valueConstraintValidation {
	return valueConstraintValidation{
		Lexical: vc.Lexical,
		Value:   vc.Value,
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
	if id, ok := typ.simpleID(); ok {
		return id, mixedValueConstraintContent{}, nil
	}
	id, ok := typ.complexID()
	if !ok {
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
		if vc.Value.Type() != value.NoType ||
			vc.Value.CanonicalText() != vc.Lexical ||
			vc.Value.IDs() != "" ||
			vc.Value.IDRefs() != "" ||
			vc.Value.HasIdentity() {
			return newBuildDefect("mixed value constraint is not untyped lexical text")
		}
		return nil
	}
	_, ok := rt.valueBuilder.InputRequirements(vc.Value.Type())
	if !ok {
		return newBuildDefect("value type does not match owner type")
	}
	if vc.Value.Type() != expected {
		return newBuildDefect("value type does not match owner type")
	}
	return nil
}
