package schema

import (
	"strconv"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xsdregex"
	"github.com/jacoelho/xsd/xsderrors"
)

// isFacetLocal reports whether local is one of the XSD facet element names.
func isFacetLocal(local string) bool {
	_, ok := facetMaskForLocal(local)
	return ok
}

// validateFacetSource returns the facet that the facet element named local
// declares on a restriction of base, a type builder completed, or an error
// when base does not admit that facet.
func validateFacetSource(builder *value.Builder, base SimpleTypeID, local string) (value.FacetMask, error) {
	mask, ok := facetMaskForLocal(local)
	if !ok {
		return 0, xsderrors.InternalInvariant("facet source is not a facet element", nil)
	}
	allowed, ok := builder.FacetAllowed(base, mask)
	if !ok {
		return 0, xsderrors.InternalInvariant("restriction base has no completed simple type", nil)
	}
	if !allowed {
		return 0, xsderrors.New(xsderrors.CodeSchemaFacet, "facet "+facetLabel(local)+" is not allowed", nil)
	}
	return mask, nil
}

// facetValue is what the start tag of a facet admits from its value and
// fixed attributes: the size of a size facet, the mode of xs:whiteSpace, the
// compiled pattern of xs:pattern, and fixed. The facet's typed source record
// stores it and compilation reads it.
type facetValue struct {
	pattern    *xsdregex.Pattern
	size       uint32
	whitespace value.WhitespaceMode
	fixed      bool
}

// admitFacetValue parses lexical, the value attribute of the facet element
// named element, when the element is a size facet, xs:whiteSpace or
// xs:pattern, and is the only owner of their value syntax and limits. A value
// it rejects is a violation of the facet's start tag, whatever the base type
// of the restriction. Every other facet value depends on the base type and is
// compiled with it. A pattern is admitted through patterns, under the limits
// schemaPatterns documents.
func admitFacetValue(element, lexical string, patterns *schemaPatterns) (facetValue, error) {
	switch {
	case element == vocab.XSDFacetPattern:
		pattern, err := patterns.admit(lexical)
		return facetValue{pattern: pattern}, err
	case isSizeFacet(element):
		size, err := parseSizeFacetValue(element, lexical)
		return facetValue{size: size}, err
	case element == vocab.XSDFacetWhiteSpace:
		mode, err := parseWhitespaceFacetValue(lexical)
		return facetValue{whitespace: mode}, err
	}
	return facetValue{}, nil
}

// facetValueCollapses reports whether the value of the facet element local
// has a type that collapses white space: the size facets, whose value is a
// nonNegativeInteger, and xs:whiteSpace. The value of every other facet is
// read under the white-space facet of the type it restricts.
func facetValueCollapses(local string) bool {
	return isSizeFacet(local) || local == vocab.XSDFacetWhiteSpace
}

// isSizeFacet reports whether local names a facet whose value is a
// nonNegativeInteger size.
func isSizeFacet(local string) bool {
	switch local {
	case vocab.XSDFacetLength, vocab.XSDFacetMinLength, vocab.XSDFacetMaxLength, vocab.XSDFacetTotalDigits, vocab.XSDFacetFractionDigits:
		return true
	default:
		return false
	}
}

// parseWhitespaceFacetValue parses an xs:whiteSpace facet value. Loosening the
// base whiteSpace is rejected by value.Builder during derivation.
func parseWhitespaceFacetValue(lexical string) (value.WhitespaceMode, error) {
	var mode value.WhitespaceMode
	switch lexical {
	case vocab.XSDWhitespacePreserve:
		mode = value.WhitespacePreserve
	case vocab.XSDWhitespaceReplace:
		mode = value.WhitespaceReplace
	case vocab.XSDWhitespaceCollapse:
		mode = value.WhitespaceCollapse
	default:
		return 0, xsderrors.New(xsderrors.CodeSchemaFacet, "invalid whiteSpace facet "+diagnostictext.Quote(lexical), nil)
	}
	return mode, nil
}

func facetMaskForLocal(local string) (value.FacetMask, bool) {
	switch local {
	case vocab.XSDFacetLength:
		return value.FacetLength, true
	case vocab.XSDFacetMinLength:
		return value.FacetMinLength, true
	case vocab.XSDFacetMaxLength:
		return value.FacetMaxLength, true
	case vocab.XSDFacetTotalDigits:
		return value.FacetTotalDigits, true
	case vocab.XSDFacetFractionDigits:
		return value.FacetFractionDigits, true
	case vocab.XSDFacetMinInclusive:
		return value.FacetMinInclusive, true
	case vocab.XSDFacetMaxInclusive:
		return value.FacetMaxInclusive, true
	case vocab.XSDFacetMinExclusive:
		return value.FacetMinExclusive, true
	case vocab.XSDFacetMaxExclusive:
		return value.FacetMaxExclusive, true
	case vocab.XSDFacetEnumeration:
		return value.FacetEnumeration, true
	case vocab.XSDFacetPattern:
		return value.FacetPattern, true
	case vocab.XSDFacetWhiteSpace:
		return value.FacetWhiteSpace, true
	default:
		return 0, false
	}
}

const maxUint32Value = uint64(^uint32(0))

// facetLabel renders a facet name for diagnostics. Recognised facet names are
// vocabulary constants; anything else is schema text and is quoted.
func facetLabel(name string) string {
	if _, ok := facetMaskForLocal(name); ok {
		return name
	}
	return diagnostictext.Quote(name)
}

// parseSizeFacetValue parses length/minLength/maxLength/totalDigits/
// fractionDigits facet values.
func parseSizeFacetValue(name, lexical string) (uint32, error) {
	size, err := parseSchemaNonNegativeInteger(lexical)
	if err != nil {
		return 0, xsderrors.New(xsderrors.CodeSchemaFacet, "invalid "+facetLabel(name)+" facet "+diagnostictext.Quote(lexical), nil)
	}
	if name == vocab.XSDFacetTotalDigits && size == 0 {
		return 0, xsderrors.New(xsderrors.CodeSchemaFacet, "totalDigits must be positive", nil)
	}
	if size > maxUint32Value {
		return 0, xsderrors.New(xsderrors.CodeSchemaLimit, facetLabel(name)+" facet exceeds uint32 limit", nil)
	}
	return uint32(size), nil
}

// parseSchemaNonNegativeInteger is exact through uint32. Larger results signal
// overflow; every remaining byte is still checked for valid integer syntax.
func parseSchemaNonNegativeInteger(lexical string) (uint64, error) {
	start, negative, err := parseNonNegativeIntegerSign(lexical)
	if err != nil {
		return 0, err
	}
	if start == len(lexical) {
		return 0, strconv.ErrSyntax
	}
	digitStart := skipSchemaLeadingZeros(lexical, start, len(lexical))
	if negative && digitStart != len(lexical) {
		return 0, strconv.ErrSyntax
	}
	if digitStart == len(lexical) {
		return 0, nil
	}
	return parseNonNegativeIntegerDigits(lexical, digitStart)
}

func parseNonNegativeIntegerSign(lexical string) (int, bool, error) {
	if lexical == "" {
		return 0, false, strconv.ErrSyntax
	}
	if lexical[0] == '+' {
		return 1, false, nil
	}
	if lexical[0] == '-' {
		return 1, true, nil
	}
	return 0, false, nil
}

func parseNonNegativeIntegerDigits(lexical string, start int) (uint64, error) {
	var n uint64
	for i := start; i < len(lexical); i++ {
		b := lexical[i]
		if b < '0' || b > '9' {
			return 0, strconv.ErrSyntax
		}
		if n <= maxUint32Value {
			n = n*10 + uint64(b-'0')
		}
	}
	return n, nil
}

func skipSchemaLeadingZeros(s string, start, end int) int {
	for start < end && s[start] == '0' {
		start++
	}
	return start
}
