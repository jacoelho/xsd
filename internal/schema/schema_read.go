package schema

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
