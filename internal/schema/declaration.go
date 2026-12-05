package schema

import (
	"errors"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// declRefLimits are table sizes used to validate declaration references when
// a schema build is published.
type declRefLimits struct {
	SimpleTypeCount  int
	ComplexTypeCount int
	ElementCount     int
}

// declarationScope records whether a compiler-owned declaration must have an
// exact global registry binding. Publication erases this construction
// provenance from validation-facing read projections.
type declarationScope uint8

const (
	// declarationScopeInvalid is the unset construction-provenance state.
	declarationScopeInvalid declarationScope = iota
	// declarationScopeNonGlobal identifies local, anonymous, sentinel, or
	// compiler-synthetic declarations without a global registry binding. A
	// non-global type is named noQName, except the intrinsics
	// intrinsicNamedSimpleType admits.
	declarationScopeNonGlobal
	// declarationScopeGlobal identifies declarations requiring an exact global
	// registry binding.
	declarationScopeGlobal
)

// elementDecl is the runtime record for one element declaration.
type elementDecl struct {
	ValueConstraint              *valueConstraint
	Identity                     []IdentityConstraintID
	Type                         TypeID
	Name                         QName
	SubstitutionGroupAffiliation ElementID
	Nillable                     bool
	Abstract                     bool
	Block                        DerivationMask
	Final                        DerivationMask
	Scope                        declarationScope
	// dependencyDepth is set when the declaration compiles; see componentScope.
	dependencyDepth uint16
}

// elementDeclByID resolves an element declaration ID against an element table.
func elementDeclByID(decls []elementDecl, id ElementID) (*elementDecl, bool) {
	if !validElementID(id, len(decls)) {
		return nil, false
	}
	return &decls[id], true
}

// elementTypeByID resolves an element declaration's type against an element
// table.
func elementTypeByID(decls []elementDecl, id ElementID) (TypeID, bool) {
	decl, ok := elementDeclByID(decls, id)
	if !ok {
		return TypeID{}, false
	}
	return decl.Type, true
}

// attributeDecl is the runtime record for one attribute declaration.
type attributeDecl struct {
	ValueConstraint *valueConstraint
	Name            QName
	Type            SimpleTypeID
	// dependencyDepth is set when a global declaration compiles; see
	// componentScope.
	dependencyDepth uint16
}

// validateElementDeclRuntime validates element declaration metadata that can be
// expressed in runtime vocabulary.
func validateElementDeclRuntime(names *nameTable, decl elementDecl, limits declRefLimits) error {
	if !names.ValidQName(decl.Name) || !validTypeID(decl.Type, limits.SimpleTypeCount, limits.ComplexTypeCount) {
		return newBuildDefect("element declaration references invalid name or type")
	}
	if !validElementBlockMask(decl.Block) {
		return newBuildDefect("element declaration block mask contains invalid derivation")
	}
	if !validElementFinalMask(decl.Final) {
		return newBuildDefect("element declaration final mask contains invalid derivation")
	}
	if decl.SubstitutionGroupAffiliation != NoElement && !validElementID(decl.SubstitutionGroupAffiliation, limits.ElementCount) {
		return newBuildDefect("element declaration references invalid substitution head")
	}
	return nil
}

// validateAttributeDeclRuntime validates attribute declaration metadata that can
// be expressed in runtime vocabulary.
func validateAttributeDeclRuntime(names *nameTable, decl attributeDecl, limits declRefLimits) error {
	if !names.ValidQName(decl.Name) || !validSimpleTypeID(decl.Type, limits.SimpleTypeCount) {
		return newBuildDefect("attribute declaration references invalid name or type")
	}
	return nil
}

// validateAttributeDeclName validates reserved attribute declaration names.
func validateAttributeDeclName(names *nameTable, name QName) error {
	if !names.ValidQName(name) {
		return newBuildDefect("attribute declaration references invalid name")
	}
	if names.Namespace(name.namespace) == vocab.XSINamespaceURI {
		return errors.New("attribute target namespace cannot be XMLSchema-instance")
	}
	return nil
}

// typedValueConstraint returns constraint, which n carries for the
// component named name, validated against typ, the simple type that owns it:
// nil when typ is unavailable (I-023 in docs/spec/INTERPRETATIONS.md), and a
// violation when typ carries ID (validateValueConstraintIdentity).
func (c *compiler) typedValueConstraint(typ SimpleTypeID, constraint *valueConstraint, n *schemaNode, name QName, owner valueConstraintOwner) (*valueConstraint, error) {
	unavailable, ok := c.rt.unavailableSimpleType(typ)
	if !ok {
		return nil, xsderrors.InternalInvariant(owner.label()+" value constraint references invalid simple type", nil)
	}
	if unavailable {
		return nil, nil //nolint:nilnil // A nil constraint is the absent {value constraint}; see valueConstraint.
	}
	if err := validateValueConstraintIdentity(&c.rt, typ, owner); err != nil {
		return nil, invalidAttributeError(err)
	}
	validated, err := c.rt.valueBuilder.Validate(typ, constraint.Lexical, c.literalNames.of(n), value.NeedCanonical|value.NeedIdentity)
	if failure := c.literalNames.failure(); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, schemaValueError(c.limits, xsderrors.CodeSchemaFacet, "invalid "+owner.component()+" "+constraint.kind().label()+" value for "+c.rt.Names.Format(name), err)
	}
	return &valueConstraint{
		Lexical: constraint.Lexical,
		Value:   validated,
		Fixed:   constraint.Fixed,
	}, nil
}

// component names the kind of component that carries a value constraint of
// owner in a diagnostic.
func (o valueConstraintOwner) component() string {
	if o == valueConstraintOwnerElementDeclaration {
		return schemaComponentElementLabel
	}
	return schemaComponentAttributeLabel
}

// validateValueConstraintIdentity rejects a value constraint that owner
// carries when typ, the simple type that validates it, carries ID: it is or
// derives from xs:ID, or is a list or union that carries ID (I-016 in
// docs/spec/INTERPRETATIONS.md).
func validateValueConstraintIdentity(rt *schemaBuild, typ SimpleTypeID, owner valueConstraintOwner) error {
	carriesID, ok := rt.SimpleTypeCarriesID(typ)
	if !ok {
		return newBuildDefect("declaration value constraint references invalid type")
	}
	if carriesID {
		return errors.New("ID-typed " + owner.label() + " stores value constraint")
	}
	return nil
}
