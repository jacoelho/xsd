package schema

// typeNameByID resolves a runtime type ID against simple and complex type
// declaration tables.
func typeNameByID(simpleTypes []simpleType, complexTypes []complexTypeMetadata, typ TypeID) (QName, bool) {
	if !validTypeID(typ, len(simpleTypes), len(complexTypes)) {
		return QName{}, false
	}
	if id, ok := typ.simpleID(); ok {
		return simpleTypes[id].Name, true
	}
	id, _ := typ.complexID()
	return complexTypes[id].Name, true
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

// publishedNotations returns the notation declarations a published schema
// reads, which it shares with the build: nil when the schema declares none.
func publishedNotations(notations map[QName]struct{}) map[QName]struct{} {
	if len(notations) == 0 {
		return nil
	}
	return notations
}
