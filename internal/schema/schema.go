package schema

import (
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// Schema is sealed validation-ready schema state.
type Schema struct {
	program schemaProgram
}

// schemaProgram is the immutable validation representation produced by one
// successful publication. It contains only data consumed after compilation;
// compiler records and provenance stay in schemaBuild until sealing succeeds.
type schemaProgram struct {
	DiagnosticNames  diagnosticNames
	GlobalElements   map[QName]ElementID
	GlobalTypes      map[QName]TypeID
	Notations        map[QName]struct{}
	TypeDerivations  typeDerivationRead
	GlobalAttributes map[QName]AttributeID
	Value            *value.Program
	Elements         elementReadTable
	Substitutions    substitutionTable
	Names            nameReadView
	// SimpleTypeUnavailable preserves the compiler's optional-import recovery
	// fact. The value program owns all other simple-type metadata.
	SimpleTypeUnavailable []bool
	AttributeUseSets      []AttributeUseSetRead
	CompiledModels        []compiledModelRead
	Attributes            []AttributeDeclRead
	Wildcards             []WildcardView
	ComplexTypes          []complexTypeRead
	IdentityDispatch      IdentityDispatchRead
	// AnyTypeStart is TypeStart(xs:anyType, NoElement), read once so the
	// starts that fall back to it cannot fail.
	AnyTypeStart TypeStart
}

type complexTypeRead struct {
	attributeUseSet attributeUseSetID
	contentModel    contentModelID
	textType        SimpleTypeID
	block           DerivationMask
	contentKind     complexContentVariety
	flags           complexTypeReadFlags
}

type complexTypeReadFlags uint8

const (
	complexTypeReadAbstract complexTypeReadFlags = 1 << iota
	// complexTypeReadDetached marks a type validation never reaches
	// (complexTypeMetadata.Detached). It has no content model or attribute
	// uses, and publishedComplexType rejects it.
	complexTypeReadDetached
)

// newComplexTypeReads points each type at publishedModels[i], its model's
// index in the published content-model table, and returns the attribute-use
// sets to publish: only those a type that is not detached uses, each once.
// Attribute group sets and the sets only detached types use are not published.
func newComplexTypeReads(types []complexTypeMetadata, publishedModels []contentModelID, sets []attributeUseSet) ([]complexTypeRead, []attributeUseSet, error) {
	reads := make([]complexTypeRead, len(types))
	position := make([]attributeUseSetID, len(sets))
	for set := range position {
		position[set] = noAttributeUseSet
	}
	kept := 0
	for i := range types {
		if types[i].Detached {
			reads[i] = complexTypeRead{attributeUseSet: noAttributeUseSet, contentModel: noContentModel, textType: NoSimpleType, flags: complexTypeReadDetached}
			continue
		}
		set := types[i].Attrs
		if !validAttributeUseSetID(set, len(sets)) {
			return nil, nil, xsderrors.InternalInvariant("complex type references invalid attribute use set", nil)
		}
		if position[set] == noAttributeUseSet {
			position[set] = attributeUseSetID(kept) // #nosec G115 -- at most one set per complex type, and complex-type IDs are uint32.
			kept++
		}
		reads[i] = newComplexTypeRead(types[i], publishedModels[i], position[set])
	}
	return reads, publishedAttributeUseSets(sets, position, kept), nil
}

// publishedAttributeUseSets returns kept sets; the kept positions are dense
// from 0 to kept-1.
func publishedAttributeUseSets(sets []attributeUseSet, position []attributeUseSetID, kept int) []attributeUseSet {
	published := make([]attributeUseSet, kept)
	for set, at := range position {
		if at != noAttributeUseSet {
			published[at] = sets[set]
		}
	}
	return published
}

func newComplexTypeRead(ct complexTypeMetadata, contentModel contentModelID, attributeUseSet attributeUseSetID) complexTypeRead {
	var flags complexTypeReadFlags
	if ct.Abstract {
		flags |= complexTypeReadAbstract
	}
	return complexTypeRead{
		attributeUseSet: attributeUseSet,
		contentModel:    contentModel,
		textType:        ct.TextType,
		block:           ct.Block,
		contentKind:     ct.ContentKind,
		flags:           flags,
	}
}

func (r complexTypeRead) typeInfo() TypeInfo {
	return TypeInfo{
		Block:    r.block,
		Abstract: r.flags&complexTypeReadAbstract != 0,
	}
}

func (r complexTypeRead) simpleContent() (SimpleTypeID, bool) {
	if !r.contentKind.Simple() {
		return NoSimpleType, false
	}
	return r.textType, true
}

func (r complexTypeRead) textContent(fixed, constrained bool) ElementTextContent {
	return ElementTextContent{
		kind:        r.contentKind,
		fixed:       fixed,
		constrained: constrained,
	}
}
