package schema

import "github.com/jacoelho/xsd/xsderrors"

// checkSimpleRestrictionBase rejects direct restriction of xs:anySimpleType.
func checkSimpleRestrictionBase(baseID, anySimpleType SimpleTypeID) error {
	if baseID == anySimpleType {
		return xsderrors.New(xsderrors.CodeSchemaReference, "simple type cannot restrict xs:anySimpleType", nil)
	}
	return nil
}

// checkSimpleTypeFinalAllows reports a simple type whose final blocks
// derivation: restriction of a base, use as a list item, or use as a union
// member.
func checkSimpleTypeFinalAllows(final, derivation DerivationMask) error {
	err := validateSimpleTypeFinalAllows(final, derivation)
	if err == nil || isBuildDefect(err) {
		return compileRuleError(xsderrors.CodeSchemaReference, "", err)
	}
	return xsderrors.New(xsderrors.CodeSchemaReference, simpleTypeFinalMessage(derivation), nil)
}

func simpleListItemListReachError() error {
	return xsderrors.New(xsderrors.CodeSchemaContentModel, "list item type cannot be a list type", nil)
}

// DerivationMask is a bitmask; validateSimpleTypeFinalAllows admits only these
// single derivation bits.
func simpleTypeFinalMessage(derivation DerivationMask) string {
	//exhaustive:ignore
	switch derivation {
	case DerivationRestriction:
		return "base simple type final blocks restriction"
	case DerivationList:
		return "item simple type final blocks list"
	case DerivationUnion:
		return "member simple type final blocks union"
	default:
		return "simple type final blocks derivation"
	}
}
