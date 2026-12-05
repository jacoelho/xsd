package schema

import (
	"errors"
	"fmt"

	"github.com/jacoelho/xsd/xsderrors"
)

// checkComplexTypeFinalAllows reports a base complex type whose final blocks
// derivation, the extension or restriction being compiled.
func checkComplexTypeFinalAllows(final DerivationMask, derivation derivationKind) error {
	if !validComplexFinalMask(final) {
		return xsderrors.InternalInvariant("complex type final mask contains invalid derivation", nil)
	}
	if final&derivationKindMask(derivation) == 0 {
		return nil
	}
	message := "base complex type final blocks restriction"
	if derivation == derivationKindExtension {
		message = "base complex type final blocks extension"
	}
	return xsderrors.New(xsderrors.CodeSchemaReference, message, nil)
}

// checkComplexContentRestrictionBase rejects complexContent restriction from a
// simple-content complex base.
func checkComplexContentRestrictionBase(base complexTypeMetadata) error {
	if base.ContentKind.Simple() {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent restriction base cannot have simple content", nil)
	}
	return nil
}

// checkSimpleContentSimpleBase rejects xs:simpleContent restriction from an
// xs:simpleType base.
func checkSimpleContentSimpleBase(kind derivationKind) error {
	if kind == derivationKindRestriction {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "simpleContent restriction base must be complex type", nil)
	}
	return nil
}

// simpleContentComplexBaseMissingError reports a missing complex base during
// xs:simpleContent base resolution.
func simpleContentComplexBaseMissingError() error {
	return xsderrors.New(xsderrors.CodeSchemaReference, "simpleContent base must be simple or simple-content complex type", nil)
}

// checkSimpleContentDerivationBase maps runtime base admissibility into the
// schema diagnostic for xs:simpleContent derivation.
func checkSimpleContentDerivationBase(
	analysis *contentModelAnalysis,
	base complexTypeMetadata,
	derivation derivationKind,
) error {
	allowed, err := simpleContentDerivationBaseAllowed(analysis, base, derivation)
	if err != nil {
		return contentRestrictionCompileError(err)
	}
	if !allowed {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "simpleContent base must have simple content", nil)
	}
	return nil
}

// checkSimpleContentRestrictionTextTypePresent rejects simpleContent
// restriction of mixed content when no explicit simpleType is supplied.
func checkSimpleContentRestrictionTextTypePresent(textType SimpleTypeID) error {
	if textType == NoSimpleType {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "simpleContent restriction of mixed content requires simpleType", nil)
	}
	return nil
}

// checkSimpleContentRestrictionTextType maps runtime text-type derivation
// validation into a schema compile diagnostic.
func checkSimpleContentRestrictionTextType(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) error {
	if err := validateSimpleContentRestrictionTextType(rt, derived, base, work); err != nil {
		return compileRuleError(xsderrors.CodeSchemaContentModel, "", err)
	}
	return nil
}

// checkComplexContentExtensionMixed rejects an extension whose base content
// and effective content are not both mixed or both element-only (Derivation
// Valid (Extension) clause 1.4.3.2.2.1).
func checkComplexContentExtensionMixed(base, effective complexContentVariety) error {
	switch {
	case base.Mixed() && !effective.Mixed():
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent extension cannot drop mixed base content", nil)
	case !base.Mixed() && effective.Mixed():
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent mixed derivation requires mixed base", nil)
	}
	return nil
}

// checkComplexContentRestrictionMixedBase rejects a mixed xs:complexContent
// restriction of a base that is not mixed (Derivation Valid (Restriction,
// Complex) clause 5.4.1.2).
func checkComplexContentRestrictionMixedBase(base complexTypeMetadata, content complexContentVariety) error {
	if content.Mixed() && !base.ContentKind.Mixed() {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent mixed derivation requires mixed base", nil)
	}
	return nil
}

// Extension after restriction must retain the attribute obligations of the
// ancestor whose base is anyType (cos-ct-extends 1.5). Intermediate restrictions
// can be discarded by the required two-step reconstruction; their uses are not
// retained.
func validateComplexExtensionAttributeAncestry(rt *schemaBuild, derived complexTypeMetadata) error {
	if derived.Derivation != derivationKindExtension {
		return nil
	}
	retained, err := retainedAncestorAttributeUses(rt, derived.Base)
	if err != nil || len(retained) == 0 {
		return err
	}
	return validateRetainedAncestorAttributes(rt, retained, derived.Attrs)
}

// retainedAncestorAttributeUses returns the attribute uses of the ancestor of
// base whose base is anyType when a restriction lies on the path to it, and
// none otherwise.
func retainedAncestorAttributeUses(rt *schemaBuild, base TypeID) ([]attributeUse, error) {
	current := base
	restricted := false
	for range len(rt.ComplexTypes) {
		id, derived, err := derivedComplexType(rt, current)
		if err != nil || !derived {
			return nil, err
		}
		// Base references are admitted before derivation checks.
		ancestor := &rt.ComplexTypes[id]
		if ancestor.Base != complexRef(rt.AnyType) {
			restricted = restricted || ancestor.Derivation == derivationKindRestriction
			current = ancestor.Base
			continue
		}
		if restricted {
			return rt.AttributeUseSets[ancestor.Attrs].Uses, nil
		}
		return nil, nil
	}
	return nil, newBuildDefect("extension ancestry contains a cycle")
}

// derivedComplexType returns the complex type t names, charging one type step,
// unless t is a simple type or anyType.
func derivedComplexType(rt *schemaBuild, t TypeID) (complexTypeID, bool, error) {
	if t.isSimple() || t == complexRef(rt.AnyType) {
		return 0, false, nil
	}
	id, ok := t.complexID()
	if !ok {
		return 0, false, newBuildDefect("extension ancestry reaches a type without a base")
	}
	return id, true, rt.typeWork.spend(1)
}

func validateRetainedAncestorAttributes(rt *schemaBuild, retained []attributeUse, derivedID attributeUseSetID) error {
	derived := rt.AttributeUseSets[derivedID]
	for _, use := range retained {
		if err := rt.typeWork.spend(1); err != nil {
			return err
		}
		slot, present := derived.Index[use.Name]
		if !present {
			if use.Required {
				return newBuildDefect("extension omits required ancestor attribute")
			}
			continue
		}
		if err := validateAttributeUseRestriction(rt, use, derived.Uses[slot]); err != nil {
			return wrapUnlessLimit(err, fmt.Sprintf("extension attribute %s violates original ancestor", rt.Names.Format(use.Name)))
		}
	}
	return nil
}

// validateSimpleContentRestrictionTextType validates that a simple-content
// restriction text type is derived from its simple-content base text type.
func validateSimpleContentRestrictionTextType(
	rt *schemaBuild,
	derived, base SimpleTypeID,
	work func(int) error,
) error {
	if base == NoSimpleType {
		return nil
	}
	_, ok, err := deriveTypeMask(rt, simpleRef(derived), simpleRef(base), work)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("simpleContent restriction type is not derived from base")
	}
	return nil
}

// baseIsUrType reports whether the {base type definition} of ct is the
// ur-type itself (Derivation Valid (Restriction, Complex) clauses 5.1 and
// 4.3). A type that shares xs:anyType's content or wildcard, or derives from
// it, is not the ur-type.
func baseIsUrType(rt *schemaBuild, ct complexTypeMetadata) bool {
	return ct.Base == complexRef(rt.AnyType)
}

// validateComplexRestrictionAttributeWildcard decides Derivation Valid
// (Restriction, Complex) clause 4.3: unless the base is the ur-type, a
// restriction's attribute wildcard is as strict as its base's.
// attributeWildcardBuilder.finishRestriction has decided clauses 4.1 and 4.2.
func validateComplexRestrictionAttributeWildcard(rt *schemaBuild, ct complexTypeMetadata) error {
	if ct.Derivation != derivationKindRestriction || baseIsUrType(rt, ct) {
		return nil
	}
	derivedID := rt.AttributeUseSets[ct.Attrs].Wildcard
	if derivedID == NoWildcard {
		return nil
	}
	baseID, err := complexTypeDerivationBaseID(ct.Base, len(rt.ComplexTypes))
	if err != nil {
		return err
	}
	base := rt.AttributeUseSets[rt.ComplexTypes[baseID].Attrs]
	if !validWildcardID(base.Wildcard, len(rt.Wildcards)) || !validWildcardID(derivedID, len(rt.Wildcards)) {
		return newBuildDefect("attribute wildcard restriction references invalid wildcard")
	}
	// Read only admitted scalars; the cloning lookup would copy namespaces.
	if rt.Wildcards[derivedID].Process.weakerThan(rt.Wildcards[base.Wildcard].Process) {
		return errors.New("attribute wildcard restriction weakens processContents")
	}
	return nil
}

// simpleContentDerivationBaseAllowed reports whether a simpleContent derivation
// may use base. Restrictions may derive simple content from an emptiable mixed
// complex base; extensions require an existing simple-content base.
func simpleContentDerivationBaseAllowed(analysis *contentModelAnalysis, base complexTypeMetadata, derivation derivationKind) (bool, error) {
	if base.ContentKind.Simple() {
		return true, nil
	}
	if derivation != derivationKindRestriction || !base.ContentKind.Mixed() {
		return false, nil
	}
	return analysis.ModelEmptiable(base.Content)
}

// validateAttributeUseRestriction validates one derived attribute use against
// its base use. Attached constraints remain immutable during derivation calls.
func validateAttributeUseRestriction(
	rt *schemaBuild,
	base, derived attributeUse,
) error {
	if base.Required && !derived.Required {
		return errors.New("required attribute cannot become optional by restriction")
	}
	typeDerived := derived.Type == base.Type
	var err error
	if typeDerived {
		err = rt.typeWork.spend(1)
	} else {
		_, typeDerived, err = deriveTypeMask(rt, simpleRef(derived.Type), simpleRef(base.Type), rt.typeWork.spend)
	}
	if err != nil {
		return err
	}
	if !typeDerived {
		return errors.New("restricted attribute type is not derived from base")
	}
	baseFixed := base.ValueConstraint.fixedConstraint()
	if baseFixed == nil {
		return nil
	}
	preserved, err := fixedValueConstraintEqual(baseFixed, derived.ValueConstraint.fixedConstraint(), rt.typeWork.spend)
	if err != nil {
		return err
	}
	if !preserved {
		return errors.New("fixed attribute constraint must be preserved by restriction")
	}
	return nil
}

// addContentModelFunc appends a generated content model to the compiler's
// mutable runtime model table.
type addContentModelFunc func(contentModelNode) (contentModelID, error)

// contentTypeParticle returns the particle of the {content type} whose model
// is id, as Structures §3.4.2 complex content clause 3.2.3 composes it: the
// first particle of an extension's content sequence. Mixed empty content is
// stored as an empty model, and noContentModel is the effective content of
// mixed empty explicit content; both stand for the synthetic 1..1 empty
// sequence of clause 2.1.4. Any other root carries its occurrence on its
// record and is shared with the base type, so a repeated root moves its
// occurrence onto the particle and names a generated exactly-one model that
// shares its particles.
func contentTypeParticle(rt *schemaBuild, add addContentModelFunc, id contentModelID) (contentParticle, error) {
	one := occurrence{Min: 1, Max: 1}
	if id == noContentModel {
		sequence, err := add(contentModelNode{Kind: modelSequence, Occurs: one})
		return modelParticle(sequence, one), err
	}
	model, ok := contentModelByID(rt.Models, id)
	if !ok {
		return contentParticle{}, xsderrors.InternalInvariant("content type particle references missing content model", nil)
	}
	if model.Kind == modelEmpty {
		sequence, err := add(contentModelNode{Kind: modelSequence, Occurs: one})
		return modelParticle(sequence, one), err
	}
	occurs := model.Occurs
	if occurs.IsAbsent() {
		return contentParticle{}, xsderrors.InternalInvariant("content type particle has no occurrence", nil)
	}
	if occurs.IsExactlyOne() {
		return modelParticle(id, occurs), nil
	}
	normalized := model
	normalized.Occurs = one
	normalizedID, err := add(normalized)
	if err != nil {
		return contentParticle{}, err
	}
	return modelParticle(normalizedID, occurs), nil
}

// validateExtensionSequenceTerms rejects an all group in the sequence clause
// 3.2.3 builds from the base content model and the effective content: All
// Group Limited admits an all group only as the whole {content type} particle.
// Effective content with no model is mixed empty content, whose particle is
// the synthetic empty sequence of clause 2.1.4.
func validateExtensionSequenceTerms(rt *schemaBuild, base contentModelID, effective effectiveContent) error {
	if effective.model != noContentModel {
		model, ok := contentModelByID(rt.Models, effective.model)
		if !ok {
			return xsderrors.InternalInvariant("complex extension effective content references missing content model", nil)
		}
		if model.Kind == modelAll {
			return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent extension cannot use xs:all", nil)
		}
	}
	baseModel, ok := contentModelByID(rt.Models, base)
	if !ok {
		return xsderrors.InternalInvariant("complex extension base content references missing content model", nil)
	}
	if baseModel.Kind != modelAll {
		return nil
	}
	if effective.model == noContentModel {
		return xsderrors.New(xsderrors.CodeSchemaContentModel, "mixed complexContent extension with empty content cannot extend an xs:all base: its content type is a sequence of the xs:all group and an empty sequence", nil)
	}
	return xsderrors.New(xsderrors.CodeSchemaContentModel, "complexContent extension cannot add particles to xs:all base", nil)
}
