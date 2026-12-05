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

// checkSimpleBaseComplexExtensionFinalAllows reports a simple base type whose
// final blocks the extension of a complex type with simple content.
func checkSimpleBaseComplexExtensionFinalAllows(final DerivationMask) error {
	if final&DerivationExtension != 0 {
		return xsderrors.New(xsderrors.CodeSchemaReference, "base simple type final blocks extension", nil)
	}
	return nil
}

// checkComplexContentRestrictionBase rejects complexContent restriction from a
// simple-content complex base.
func checkComplexContentRestrictionBase(base complexTypeMetadata) error {
	if base.SimpleContent() {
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

// checkComplexContentMixedDerivationBase rejects a mixed xs:complexContent
// derivation from a base that does not admit it.
func checkComplexContentMixedDerivationBase(base complexTypeMetadata, derivation derivationKind, content complexContentVariety) error {
	if content.Mixed() && !complexContentMixedDerivationBaseAllowed(base, derivation) {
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
		id, ok := derivedComplexType(rt, current)
		if !ok {
			return nil, nil
		}
		if err := rt.spendTypeDerivationWork(1); err != nil {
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

// derivedComplexType returns the complex type t names unless t is a simple
// type or anyType.
func derivedComplexType(rt *schemaBuild, t TypeID) (complexTypeID, bool) {
	id, isComplex := t.complexID()
	return id, isComplex && id != rt.AnyType
}

func validateRetainedAncestorAttributes(rt *schemaBuild, retained []attributeUse, derivedID attributeUseSetID) error {
	derived := rt.AttributeUseSets[derivedID]
	for _, use := range retained {
		if err := rt.spendTypeDerivationWork(1); err != nil {
			return err
		}
		slot, present := derived.Index[use.Name]
		if !present {
			if use.Required {
				return errors.New("extension omits required ancestor attribute")
			}
			continue
		}
		if err := validateAttributeUseRestriction(rt, use, derived.Uses[slot]); err != nil {
			return wrapUnlessLimit(err, fmt.Sprintf("extension attribute %s violates original ancestor", rt.formatName(use.Name)))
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
	if base.SimpleContent() {
		return true, nil
	}
	if derivation != derivationKindRestriction || !base.Mixed() {
		return false, nil
	}
	return analysis.ModelEmptiable(base.Content)
}

// complexContentMixedDerivationBaseAllowed reports whether a complexContent
// derivation with mixed=true may derive from base.
func complexContentMixedDerivationBaseAllowed(base complexTypeMetadata, derivation derivationKind) bool {
	if base.Mixed() {
		return true
	}
	return derivation == derivationKindExtension && base.ContentKind == contentEmpty
}
