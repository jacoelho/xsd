package schema

import (
	"github.com/jacoelho/xsd/xsderrors"
)

// checkComplexTypeFinalAllows reports a base complex type whose final blocks
// derivation, the extension or restriction being compiled.
func checkComplexTypeFinalAllows(final DerivationMask, derivation derivationKind) error {
	err := validateComplexTypeFinalAllows(final, derivationKindMask(derivation))
	if err == nil || isBuildDefect(err) {
		return compileRuleError(xsderrors.CodeSchemaReference, "", err)
	}
	message := "base complex type final blocks restriction"
	if derivation == derivationKindExtension {
		message = "base complex type final blocks extension"
	}
	return xsderrors.SchemaCompile(xsderrors.CodeSchemaReference, message, nil)
}

// checkSimpleBaseComplexExtensionFinalAllows maps runtime final-mask rejection
// for complex types extending a simple-type base into a schema diagnostic.
func checkSimpleBaseComplexExtensionFinalAllows(final DerivationMask) error {
	if err := validateSimpleBaseComplexExtensionFinalAllows(final); err != nil {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaReference, "base simple type final blocks extension", nil)
	}
	return nil
}

// checkComplexContentRestrictionBase rejects complexContent restriction from a
// simple-content complex base.
func checkComplexContentRestrictionBase(base complexTypeMetadata) error {
	if base.SimpleContent() {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaContentModel, "complexContent restriction base cannot have simple content", nil)
	}
	return nil
}

// checkSimpleContentSimpleBase rejects xs:simpleContent restriction from an
// xs:simpleType base.
func checkSimpleContentSimpleBase(kind derivationKind) error {
	if kind == derivationKindRestriction {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaContentModel, "simpleContent restriction base must be complex type", nil)
	}
	return nil
}

// simpleContentComplexBaseMissingError reports a missing complex base during
// xs:simpleContent base resolution.
func simpleContentComplexBaseMissingError() error {
	return xsderrors.SchemaCompile(xsderrors.CodeSchemaReference, "simpleContent base must be simple or simple-content complex type", nil)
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
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaContentModel, "simpleContent base must have simple content", nil)
	}
	return nil
}

// checkSimpleContentRestrictionTextTypePresent rejects simpleContent
// restriction of mixed content when no explicit simpleType is supplied.
func checkSimpleContentRestrictionTextTypePresent(textType SimpleTypeID) error {
	if textType == NoSimpleType {
		return xsderrors.SchemaCompile(xsderrors.CodeSchemaContentModel, "simpleContent restriction of mixed content requires simpleType", nil)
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

// checkComplexContentMixedDerivationBase maps runtime mixed-base admission into
// the schema diagnostic for xs:complexContent derivation.
func checkComplexContentMixedDerivationBase(base complexTypeMetadata, derivation derivationKind, content complexContentVariety) error {
	if err := validateComplexContentMixedDerivationBase(base, derivation, content); err != nil {
		return compileRuleError(xsderrors.CodeSchemaContentModel, "", err)
	}
	return nil
}
