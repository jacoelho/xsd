package schema

import "github.com/jacoelho/xsd/internal/value"

// AttributeDecl returns the validation read projection for an attribute.
func (rt *Schema) AttributeDecl(id AttributeID) (AttributeDeclRead, bool) {
	return attributeDeclReadByID(rt.program.Attributes, id)
}

// ElementIdentityConstraints returns an immutable view of identity constraints
// attached to an element.
func (rt *Schema) ElementIdentityConstraints(id ElementID) (IdentityConstraintIDs, bool) {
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
// reach, or nil for an invalid ID and for a detached type.
func (rt *Schema) publishedComplexType(id complexTypeID) *complexTypeRead {
	if !validComplexTypeID(id, len(rt.program.ComplexTypes)) {
		return nil
	}
	read := &rt.program.ComplexTypes[id]
	if read.flags&complexTypeReadDetached != 0 {
		return nil
	}
	return read
}

func (rt *Schema) complexAttributeUses(id complexTypeID) (AttributeUseSetRead, bool) {
	read := rt.publishedComplexType(id)
	if read == nil {
		return AttributeUseSetRead{}, false
	}
	set := read.attributeUseSet
	if !validAttributeUseSetID(set, len(rt.program.AttributeUseSets)) {
		return AttributeUseSetRead{}, false
	}
	return rt.program.AttributeUseSets[set], true
}

// AttributeUseSetForType returns attribute-use reads for a runtime type.
func (rt *Schema) AttributeUseSetForType(typ TypeID) (set AttributeUseSetRead, present, valid bool) {
	id, ok := typ.complexID()
	if !ok {
		return AttributeUseSetRead{}, false, true
	}
	set, valid = rt.complexAttributeUses(id)
	return set, true, valid
}

// ElementValueConstraints returns value constraints for an element declaration.
func (rt *Schema) ElementValueConstraints(id ElementID) (constraints ElementValueConstraints, present, valid bool) {
	return rt.program.Elements.valueConstraints(id)
}

// SimpleTypeUnavailable reports whether id contains an intentionally absent
// schema subcomponent. ok is false only for invalid published metadata.
func (rt *Schema) SimpleTypeUnavailable(id SimpleTypeID) (unavailable, ok bool) {
	if !validSimpleTypeID(id, len(rt.program.SimpleTypeUnavailable)) {
		return false, false
	}
	return rt.program.SimpleTypeUnavailable[id], true
}

// GlobalAttribute returns the global attribute declaration for name.
func (rt *Schema) GlobalAttribute(name QName) (id AttributeID, present, valid bool) {
	return globalAttributeByName(rt.program.GlobalAttributes, rt.program.Attributes, name)
}

// WildcardView returns a validation-facing wildcard view.
func (rt *Schema) WildcardView(id WildcardID) (WildcardView, bool) {
	return wildcardViewByID(rt.program.Wildcards, id)
}

// globalTypeByName returns a global type ID from a published global type read
// map.
func globalTypeByName(reads map[QName]TypeID, derivations typeDerivationRead, name QName) (TypeID, bool) {
	typ, ok := reads[name]
	if !ok || !validTypeID(typ, derivations.SimpleTypeCount(), derivations.ComplexTypeCount()) {
		return TypeID{}, false
	}
	return typ, true
}

// globalAttributeByName returns a global attribute declaration ID from a
// published global attribute read map. The final bool distinguishes missing
// declarations from invalid published metadata.
func globalAttributeByName(reads map[QName]AttributeID, decls []AttributeDeclRead, name QName) (id AttributeID, present, valid bool) {
	id, ok := reads[name]
	if !ok {
		return noAttribute, false, true
	}
	if !validAttributeID(id, len(decls)) {
		return noAttribute, false, false
	}
	return id, true, true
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
