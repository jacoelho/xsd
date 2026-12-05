package schema

// derivationKind is the derivation method wherever one is named: how a
// complex type derives from its base, which of xs:extension and
// xs:restriction a content container holds, and how an attribute use set and
// its wildcard combine with inherited ones.
type derivationKind uint8

const (
	// derivationKindNone is xs:anyType's own derivation and a use set that
	// inherits nothing.
	derivationKindNone derivationKind = iota
	// derivationKindRestriction records derivation by restriction.
	derivationKindRestriction
	// derivationKindExtension records derivation by extension.
	derivationKindExtension
)

// validDerivationKind reports whether kind is a known derivation kind.
func validDerivationKind(kind derivationKind) bool {
	switch kind {
	case derivationKindNone, derivationKindRestriction, derivationKindExtension:
		return true
	default:
		return false
	}
}

// complexContentVariety identifies the complex type {content type} variety.
type complexContentVariety uint8

const (
	// contentElementOnly is element-only complex content.
	contentElementOnly complexContentVariety = iota
	// contentMixed is mixed complex content.
	contentMixed
	// contentSimple is simple content.
	contentSimple
	// contentEmpty is empty complex content. It permits neither character nor
	// element information items.
	contentEmpty
)

// Mixed reports whether content permits character text mixed with elements.
func (k complexContentVariety) Mixed() bool {
	return k == contentMixed
}

// Simple reports whether content is simple content.
func (k complexContentVariety) Simple() bool {
	return k == contentSimple
}

// validContentKind reports whether kind is a known complex-type content kind.
func validContentKind(kind complexContentVariety) bool {
	switch kind {
	case contentElementOnly, contentMixed, contentSimple, contentEmpty:
		return true
	default:
		return false
	}
}

// complexTypeMetadata stores compiled complex-type runtime metadata.
type complexTypeMetadata struct {
	Name        QName
	Base        TypeID
	Content     contentModelID
	Attrs       attributeUseSetID
	TextType    SimpleTypeID
	ContentKind complexContentVariety
	Abstract    bool
	Derivation  derivationKind
	Block       DerivationMask
	Final       DerivationMask
	Scope       declarationScope
	// Detached marks a type no instance element reaches
	// (detachUnreachableComponents). Publication keeps its ID but no content
	// model or attribute uses for it.
	Detached bool
}

// complexTypeByID resolves a complex type ID against a complex-type table.
func complexTypeByID(types []complexTypeMetadata, id complexTypeID) (*complexTypeMetadata, bool) {
	if !validComplexTypeID(id, len(types)) {
		return nil, false
	}
	return &types[id], true
}

// complexTypeRefLimits are table sizes used to validate complex-type
// references when a schema build is published.
type complexTypeRefLimits struct {
	SimpleTypeCount      int
	ComplexTypeCount     int
	AttributeUseSetCount int
	AnyType              complexTypeID
}

// Mixed reports whether the complex type permits mixed character content.
func (ct complexTypeMetadata) Mixed() bool {
	return ct.ContentKind.Mixed()
}

// SimpleContent reports whether the complex type has simple content.
func (ct complexTypeMetadata) SimpleContent() bool {
	return ct.ContentKind.Simple()
}

// validateComplexTypeRuntime validates complex-type metadata that can be
// expressed in runtime vocabulary.
func validateComplexTypeRuntime(
	id complexTypeID,
	ct complexTypeMetadata,
	models []contentModelNode,
	limits complexTypeRefLimits,
) error {
	if err := validateComplexTypeShape(ct); err != nil {
		return err
	}
	if err := validateComplexTypeReferences(id, ct, models, limits); err != nil {
		return err
	}
	return validateComplexTypeContent(ct, models, limits.SimpleTypeCount)
}

func validateComplexTypeShape(ct complexTypeMetadata) error {
	if !validContentKind(ct.ContentKind) {
		return newBuildDefect("complex type has invalid content kind")
	}
	if !validDerivationKind(ct.Derivation) {
		return newBuildDefect("complex type has invalid derivation kind")
	}
	if !validComplexBlockMask(ct.Block) {
		return newBuildDefect("complex type block mask contains invalid derivation")
	}
	if !validComplexFinalMask(ct.Final) {
		return newBuildDefect("complex type final mask contains invalid derivation")
	}
	return nil
}

func validateComplexTypeReferences(id complexTypeID, ct complexTypeMetadata, models []contentModelNode, limits complexTypeRefLimits) error {
	if ct.Base == (TypeID{}) {
		if id != limits.AnyType {
			return newBuildDefect("complex type has no base type")
		}
	} else if !validTypeID(ct.Base, limits.SimpleTypeCount, limits.ComplexTypeCount) {
		return newBuildDefect("complex type references invalid base")
	}
	if !validContentModelID(ct.Content, len(models)) {
		return newBuildDefect("complex type references invalid content model")
	}
	if !validAttributeUseSetID(ct.Attrs, limits.AttributeUseSetCount) {
		return newBuildDefect("complex type references invalid attribute use set")
	}
	return nil
}

func validateComplexTypeContent(ct complexTypeMetadata, models []contentModelNode, simpleTypeCount int) error {
	if ct.SimpleContent() {
		return validateSimpleComplexTypeContent(ct, models, simpleTypeCount)
	}
	if ct.TextType != NoSimpleType {
		return newBuildDefect("complex type stores text type without simple content")
	}
	if ct.ContentKind == contentEmpty {
		model := models[ct.Content]
		if model.Kind != modelEmpty {
			return newBuildDefect("empty complex type must reference an empty content model")
		}
	}
	return nil
}

func validateSimpleComplexTypeContent(ct complexTypeMetadata, models []contentModelNode, simpleTypeCount int) error {
	if !validSimpleTypeID(ct.TextType, simpleTypeCount) {
		return newBuildDefect("complex type references invalid text type")
	}
	if models[ct.Content].Kind != modelEmpty {
		return newBuildDefect("complex type simple content must have empty content model")
	}
	return nil
}

// complexTypeDerivationBaseID returns the complex base ID for a derivation
// whose base must be a complex type.
func complexTypeDerivationBaseID(base TypeID, complexTypeCount int) (complexTypeID, error) {
	baseID, ok := base.complexID()
	if !ok || !validComplexTypeID(baseID, complexTypeCount) {
		return noComplexType, newBuildDefect("complex type derivation references non-complex base")
	}
	return baseID, nil
}
