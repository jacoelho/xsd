package schema

type simpleTypeAvailability uint8

const (
	simpleTypeAvailabilityInvalid simpleTypeAvailability = iota
	simpleTypeAvailabilityAvailable
	simpleTypeAvailabilityUnavailable
)

// AnyTypeStart returns the start of an element assessed by xs:anyType under no
// declaration, as an element the schema does not declare is.
func (rt *Schema) AnyTypeStart() TypeStart {
	return rt.program.AnyTypeStart
}

// GlobalElement returns the global element declaration for name, the
// declaration root selection and lax assessment use.
func (rt *Schema) GlobalElement(name RuntimeName) (ElementID, bool) {
	if !name.known {
		return NoElement, false
	}
	id, ok := rt.program.GlobalElements[name.name]
	if !ok {
		return NoElement, false
	}
	return id, true
}

// Element returns validation start data for an element declaration.
func (rt *Schema) Element(id ElementID) (ElementStartInfo, bool) {
	return rt.program.Elements.start(id)
}

// ElementStart sets start to the start of an element governed by declaration
// id at its declared type and returns the declaration. It reports false,
// leaving start unspecified, when the schema publishes no declaration id or
// no start for its declared type.
func (rt *Schema) ElementStart(id ElementID, start *TypeStart) (ElementStartInfo, bool) {
	declaration, ok := rt.program.Elements.start(id)
	if !ok {
		return ElementStartInfo{}, false
	}
	return declaration, rt.startOfType(declaration.Type, declaration.Fixed, declaration.Fixed || declaration.Default, start)
}

// TypeStart sets start to the start of an element assessed by typ, the
// effective type after any xsi:type selection. elem is the governing
// declaration, which owns the value constraint, or NoElement when none
// governs. It reports false, leaving start unspecified, when typ or elem is
// not published.
func (rt *Schema) TypeStart(typ TypeID, elem ElementID, start *TypeStart) bool {
	fixed, constrained, valid := rt.program.Elements.constraintFlags(elem)
	if !valid {
		return false
	}
	return rt.startOfType(typ, fixed, constrained, start)
}

func (rt *Schema) startOfType(typ TypeID, fixed, constrained bool, start *TypeStart) bool {
	if id, ok := typ.Simple(); ok {
		return rt.simpleTypeStart(typ, id, fixed, constrained, start)
	}
	id, ok := typ.Complex()
	if !ok {
		return false
	}
	read := rt.publishedComplexType(id)
	if read == nil {
		return false
	}
	content, valid := rt.contentFrameForModel(read.contentModel)
	if !valid {
		return false
	}
	*start = TypeStart{
		Type: typ,
		Info: read.typeInfo(),
		Frame: ElementFrameRead{
			SimpleContent: NoSimpleType,
			TextContent:   read.textContent(fixed, constrained),
			Content:       content,
		},
	}
	if textType, simple := read.simpleContent(); simple {
		availability, present, valid := rt.simpleTypeAvailability(textType)
		if !valid || !present {
			return false
		}
		start.Info.Unavailable = availability == simpleTypeAvailabilityUnavailable
		start.Frame.SimpleContent = textType
	}
	// An invalid set stays incomplete, so attribute validation reports it.
	if validAttributeUseSetID(read.attributeUseSet, len(rt.program.AttributeUseSets)) {
		start.EmptyAttributesComplete = rt.program.AttributeUseSets[read.attributeUseSet].emptyAttributesComplete()
	}
	return true
}

func (rt *Schema) simpleTypeStart(typ TypeID, id SimpleTypeID, fixed, constrained bool, start *TypeStart) bool {
	availability, _, valid := rt.simpleTypeAvailability(id)
	if !valid {
		return false
	}
	content, valid := rt.contentFrameForModel(noContentModel)
	if !valid {
		return false
	}
	*start = TypeStart{
		Type: typ,
		Info: TypeInfo{Unavailable: availability == simpleTypeAvailabilityUnavailable},
		Frame: ElementFrameRead{
			SimpleContent: id,
			TextContent:   ElementTextContent{kind: contentSimple, fixed: fixed, constrained: constrained},
			Content:       content,
		},
		EmptyAttributesComplete: true,
	}
	return true
}

// Type returns the global type for name.
func (rt *Schema) Type(name QName) (TypeID, bool) {
	return rt.GlobalType(name)
}

// GlobalType returns the global type declaration for name.
func (rt *Schema) GlobalType(name QName) (TypeID, bool) {
	return globalTypeByName(rt.program.GlobalTypes, rt.program.TypeDerivations, name)
}

// LookupQName returns the runtime QName for a namespace URI and local name.
func (rt *Schema) LookupQName(ns, local string) (QName, bool) {
	return rt.program.Names.LookupQName(ns, local)
}

// Namespace returns the namespace URI for id.
func (rt *Schema) Namespace(id namespaceID) string {
	return rt.program.Names.Namespace(id)
}

func (rt *Schema) simpleTypeAvailability(id SimpleTypeID) (availability simpleTypeAvailability, present, valid bool) {
	if rt == nil || rt.program.Value == nil || !validSimpleTypeID(id, len(rt.program.SimpleTypeUnavailable)) {
		return simpleTypeAvailabilityInvalid, false, false
	}
	if rt.program.SimpleTypeUnavailable[id] {
		return simpleTypeAvailabilityUnavailable, true, true
	}
	return simpleTypeAvailabilityAvailable, true, true
}

// SimpleTypeUnavailable reports whether id contains an intentionally absent
// schema subcomponent. ok is false only for invalid published metadata.
func (rt *Schema) SimpleTypeUnavailable(id SimpleTypeID) (unavailable, ok bool) {
	availability, _, ok := rt.simpleTypeAvailability(id)
	return availability == simpleTypeAvailabilityUnavailable, ok
}

// TypeDerivationWithScratch reports how derived derives from base while reusing
// document-local union traversal storage.
func (rt *Schema) TypeDerivationWithScratch(derived, base TypeID, scratch *TypeDerivationScratch) (DerivationMask, bool) {
	return rt.program.TypeDerivations.derivation(derived, base, scratch)
}

// GlobalAttribute returns the global attribute declaration for name.
func (rt *Schema) GlobalAttribute(name QName) (id AttributeID, present, valid bool) {
	return globalAttributeByName(rt.program.GlobalAttributes, rt.program.Attributes, name)
}

// WildcardView returns a validation-facing wildcard view.
func (rt *Schema) WildcardView(id WildcardID) (WildcardView, bool) {
	return wildcardViewByID(rt.program.Wildcards, id)
}
