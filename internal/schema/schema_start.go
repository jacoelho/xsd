package schema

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

// ElementStart sets start to the start of an element governed by declaration
// id at its declared type and returns the declaration. It reports false,
// leaving start unspecified, when the schema publishes no declaration id or
// no start for its declared type.
func (rt *Schema) ElementStart(id ElementID, start *TypeStart) (ElementStartInfo, bool) {
	declaration, ok := rt.program.Elements.start(id)
	if !ok {
		return ElementStartInfo{}, false
	}
	return declaration, rt.startOfType(declaration.typ, declaration.constraint, start)
}

// TypeStart sets start to the start of an element assessed by typ, the
// effective type after any xsi:type selection. elem is the governing
// declaration, which owns the value constraint, or NoElement when none
// governs. It reports false, leaving start unspecified, when typ or elem is
// not published, or typ is a complex type without a published content model.
func (rt *Schema) TypeStart(typ TypeID, elem ElementID, start *TypeStart) bool {
	constraint, valid := rt.program.Elements.valueConstraint(elem)
	if !valid {
		return false
	}
	return rt.startOfType(typ, constraint, start)
}

func (rt *Schema) startOfType(typ TypeID, constraint *ElementValueConstraint, start *TypeStart) bool {
	if id, ok := typ.simpleID(); ok {
		return rt.simpleTypeStart(typ, id, constraint, start)
	}
	id, ok := typ.complexID()
	if !ok {
		return false
	}
	read := rt.publishedComplexType(id)
	if read == nil {
		return false
	}
	content, allWords, valid := rt.contentStartOfModel(read.contentModel)
	if !valid {
		return false
	}
	*start = TypeStart{
		Type: typ,
		Info: read.typeInfo(),
		Frame: ElementFrameRead{
			SimpleContent: NoSimpleType,
			TextContent:   read.textContent(constraint),
			Content:       content,
			AllWords:      allWords,
		},
	}
	if textType, simple := read.simpleContent(); simple {
		unavailable, ok := rt.SimpleTypeUnavailable(textType)
		if !ok {
			return false
		}
		start.Info.Unavailable = unavailable
		start.Frame.SimpleContent = textType
	}
	if !validAttributeUseSetID(read.attributeUseSet, len(rt.program.AttributeUseSets)) {
		return false
	}
	start.EmptyAttributesComplete = rt.program.AttributeUseSets[read.attributeUseSet].emptyAttributesComplete()
	return true
}

func (rt *Schema) simpleTypeStart(typ TypeID, id SimpleTypeID, constraint *ElementValueConstraint, start *TypeStart) bool {
	unavailable, valid := rt.SimpleTypeUnavailable(id)
	if !valid {
		return false
	}
	*start = TypeStart{
		Type: typ,
		Info: TypeInfo{Unavailable: unavailable},
		Frame: ElementFrameRead{
			SimpleContent: id,
			TextContent:   ElementTextContent{constraint: constraint, kind: contentSimple},
		},
		EmptyAttributesComplete: true,
	}
	return true
}

// GlobalType returns the global type declaration for name.
func (rt *Schema) GlobalType(name QName) (TypeID, bool) {
	return globalTypeByName(rt.program.GlobalTypes, rt.program.TypeDerivations, name)
}

// TypeDerivation reports how derived derives from base.
func (rt *Schema) TypeDerivation(derived, base TypeID) (DerivationMask, bool) {
	return rt.program.TypeDerivations.derivation(derived, base)
}

// ElementStartInfo is the runtime-published data needed to start validating an
// element declaration.
type ElementStartInfo struct {
	constraint *ElementValueConstraint
	typ        TypeID
	Block      DerivationMask
	Abstract   bool
	Nillable   bool
}

// HasFixedValue reports whether the declaration fixes the element's value.
func (d ElementStartInfo) HasFixedValue() bool {
	return d.constraint != nil && d.constraint.fixed
}

// TypeInfo is the runtime-published data needed to start validating a runtime
// type.
type TypeInfo struct {
	Block       DerivationMask
	Abstract    bool
	Unavailable bool
}

// TypeStart is the runtime-published data that starts an element assessed by
// Type: how the type restricts the start, and the initial state of the
// element frame.
type TypeStart struct {
	Frame ElementFrameRead
	Type  TypeID
	Info  TypeInfo
	// EmptyAttributesComplete reports that an element with no attributes
	// satisfies the type's attribute uses and receives no default or fixed
	// attribute value that validation can observe.
	EmptyAttributesComplete bool
}

// ElementFrameRead is the immutable schema projection needed to initialize
// one validation element frame, the Frame of a TypeStart. The fields are
// values copied from published schema tables, so changing one cannot mutate
// the Schema.
//
// SimpleContent is NoSimpleType when the effective type has no simple
// content. TextContent carries the element declaration's value constraint.
// Content is the initial child content-model state of a
// complex type, which always has a content model, and zero for a simple type.
// AllWords is the number of 64-bit all-group words Content needs.
type ElementFrameRead struct {
	TextContent   ElementTextContent
	SimpleContent SimpleTypeID
	Content       ContentState
	AllWords      int
}

// ElementTextContent summarizes whether character data is allowed in one
// element frame and the value constraint it is assessed against.
type ElementTextContent struct {
	constraint *ElementValueConstraint
	kind       complexContentVariety
}

// AllowsMixedContent reports whether non-whitespace character data is allowed
// alongside child elements.
func (c ElementTextContent) AllowsMixedContent() bool {
	return c.kind.Mixed()
}

// IsEmptyContent reports whether the effective complex content is the XSD
// empty variety. Empty content rejects every non-empty character information
// item, including XML whitespace; zero-length CDATA has no such item.
func (c ElementTextContent) IsEmptyContent() bool {
	return c.kind == contentEmpty
}

// HasFixedElementValue reports whether a fixed element constraint requires
// retaining mixed character data for later comparison.
func (c ElementTextContent) HasFixedElementValue() bool {
	return c.constraint != nil && c.constraint.fixed
}

// HasValueConstraint reports whether the element has a default or fixed value.
func (c ElementTextContent) HasValueConstraint() bool {
	return c.constraint != nil
}

// ValueConstraint returns the value constraint of the element declaration
// that governs the frame, if it has one.
func (c ElementTextContent) ValueConstraint() (ElementValueConstraint, bool) {
	if c.constraint == nil {
		return ElementValueConstraint{}, false
	}
	return *c.constraint, true
}
