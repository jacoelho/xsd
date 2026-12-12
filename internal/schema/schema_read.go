package schema

import "github.com/jacoelho/xsd/internal/value"

// AttributeDecl returns the validation read projection of the published
// attribute declaration id.
func (rt *Schema) AttributeDecl(id AttributeID) AttributeDeclRead {
	return rt.program.Attributes[id]
}

// ElementIdentityConstraints returns an immutable view of identity constraints
// attached to the published element declaration id.
func (rt *Schema) ElementIdentityConstraints(id ElementID) IdentityConstraintIDs {
	return rt.program.Elements.identityConstraints(id)
}

// HasIdentityConstraints reports whether a reachable element declaration owns
// an identity constraint, so validation has a constraint to evaluate. A schema
// whose only constraints are detached has none.
func (rt *Schema) HasIdentityConstraints() bool {
	return len(rt.program.Elements.identities) != 0
}

// IdentityDispatch returns the immutable selector and field dispatch index
// derived during schema publication.
func (rt *Schema) IdentityDispatch() IdentityDispatchRead {
	return rt.program.IdentityDispatch
}

// publishedComplexType returns the read of a complex type validation can
// reach. A detached type has no content model or attribute-use set, so a read
// of either through it fails its table's bounds check.
func (rt *Schema) publishedComplexType(typ TypeID) *complexTypeRead {
	id, _ := typ.complexID()
	return &rt.program.ComplexTypes[id]
}

// AttributeUses returns the attribute uses of typ. It reports false for a
// simple type, which has none.
func (rt *Schema) AttributeUses(typ TypeID) (AttributeUseSetRead, bool) {
	if !typ.IsComplex() {
		return AttributeUseSetRead{}, false
	}
	return rt.program.AttributeUseSets[rt.publishedComplexType(typ).attributeUseSet], true
}

// SimpleTypeUnavailable reports whether the published simple type id contains
// an intentionally absent schema subcomponent.
func (rt *Schema) SimpleTypeUnavailable(id SimpleTypeID) bool {
	return rt.program.SimpleTypeUnavailable[id]
}

// LookupGlobalAttribute returns the global attribute declaration for name.
func (rt *Schema) LookupGlobalAttribute(name QName) (AttributeID, bool) {
	id, ok := rt.program.GlobalAttributes[name]
	return id, ok
}

// WildcardView returns the validation-facing view of the published wildcard
// id.
func (rt *Schema) WildcardView(id WildcardID) WildcardView {
	return rt.program.Wildcards[id]
}

// ValueProgram returns the immutable value program used by validation.
func (rt *Schema) ValueProgram() *value.Program {
	return rt.program.Value
}

// NotationDeclared reports whether name is a schema notation.
func (rt *Schema) NotationDeclared(name value.ExpandedName) bool {
	if len(rt.program.Notations) == 0 {
		return false
	}
	q, known := rt.LookupValueName(name)
	if !known {
		return false
	}
	_, declared := rt.program.Notations[q]
	return declared
}
