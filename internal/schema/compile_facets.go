package schema

import (
	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xsdregex"
	"github.com/jacoelho/xsd/xsderrors"
)

// compileFacetChildren admits source facet syntax and records one local facet
// step in the draft's value specification. value.Builder admits each bound and enumeration literal
// against the base (AdmitBound, AdmitEnumeration); effective inheritance, bound
// ordering, and fixed-facet derivation are owned by value.Builder.Complete.
func (c *compiler) compileFacetChildren(parent *schemaNode, st *simpleTypeDraft, base SimpleTypeID) error {
	unavailable, ok := c.rt.unavailableSimpleType(base)
	if !ok {
		return xsderrors.InternalInvariant("facet restriction references invalid base simple type", nil)
	}
	var skipped value.FacetMask
	if unavailable {
		skipped = baseLiteralFacets
	}
	for _, child := range parent.children {
		if !isFacetLocal(child.local) {
			continue
		}
		if err := c.compileFacetChild(parent, child, base, skipped, &st.spec.Facets); err != nil {
			return err
		}
	}
	return nil
}

// compileFacetChild adds the facet child declares to facets after checking
// that base, the type the restriction parent derives from, admits it. The
// value of a facet in skipped is not compiled. A facet the restriction repeats
// was rejected at its start tag; see childOrderState.acceptFacet.
func (c *compiler) compileFacetChild(parent, child *schemaNode, base SimpleTypeID, skipped value.FacetMask, facets *value.FacetSpec) error {
	source, err := requiredSemanticSource[*schemaFacetSource](child)
	if err != nil {
		return err
	}
	flag, err := validateFacetSource(c.rt.valueBuilder, base, child.local)
	if err != nil {
		return withSchemaCompileLocation(child, err)
	}
	if flag&skipped != 0 {
		return nil
	}
	if source.Parsed.fixed {
		facets.Fixed |= flag
	}
	switch flag {
	case value.FacetLength, value.FacetMinLength, value.FacetMaxLength, value.FacetTotalDigits, value.FacetFractionDigits:
		setValueCardinalityFacet(facets, flag, source.Parsed.size)
	case value.FacetMinInclusive, value.FacetMaxInclusive, value.FacetMinExclusive, value.FacetMaxExclusive:
		return c.compileBoundFacet(child, base, flag, source.Value.Value, facets)
	case value.FacetEnumeration:
		return c.compileEnumerationFacet(parent, child, base, source.Value.Value, facets)
	case value.FacetPattern:
		return compilePatternFacet(child, source.Parsed.pattern, facets)
	case value.FacetWhiteSpace:
		facets.Whitespace = value.WhitespaceFacet{Mode: source.Parsed.whitespace, Present: true}
	}
	return nil
}

// baseLiteralFacets are the facets whose literals are values of the base
// type, which a restriction of an unavailable base cannot evaluate.
const baseLiteralFacets = value.FacetMinInclusive | value.FacetMaxInclusive | value.FacetMinExclusive | value.FacetMaxExclusive | value.FacetEnumeration

// compileBoundFacet admits an ordered-bound literal against its base. Ordered
// primitives have no QName or NOTATION values, so the literal carries no name
// resolver.
func (c *compiler) compileBoundFacet(child *schemaNode, base SimpleTypeID, flag value.FacetMask, lexical string, facets *value.FacetSpec) error {
	literal, err := c.rt.valueBuilder.AdmitBound(base, flag, lexical)
	if err != nil {
		return withSchemaCompileLocation(child, c.facetValueError(lexical, err))
	}
	setValueBoundFacet(facets, flag, literal)
	return nil
}

func (c *compiler) compileEnumerationFacet(parent, child *schemaNode, base SimpleTypeID, lexical string, facets *value.FacetSpec) error {
	literal, err := c.compileLiteral(base, lexical, child)
	if err != nil {
		return withSchemaCompileLocation(child, err)
	}
	if facets.Enumeration == nil {
		facets.Enumeration = make([]value.EnumerationLiteral, 0, enumerationFacets(parent))
	}
	facets.Enumeration = append(facets.Enumeration, literal)
	return nil
}

// compilePatternFacet adds pattern, which the facet's start tag admitted, to
// the patterns of the restriction step.
func compilePatternFacet(child *schemaNode, pattern *xsdregex.Pattern, facets *value.FacetSpec) error {
	if pattern == nil {
		return withSchemaCompileLocation(child, xsderrors.InternalInvariant("pattern facet was not admitted at its start tag", nil))
	}
	facets.Patterns = append(facets.Patterns, pattern)
	return nil
}

// enumerationFacets returns the number of enumeration facets restriction
// declares, the capacity that holds its admitted literals without growing.
func enumerationFacets(restriction *schemaNode) int {
	count := 0
	for _, child := range restriction.children {
		if child.local == vocab.XSDFacetEnumeration {
			count++
		}
	}
	return count
}

func setValueCardinalityFacet(f *value.FacetSpec, flag value.FacetMask, size uint32) {
	cardinality := value.CardinalityFacet{Value: size, Present: true}
	switch flag {
	case value.FacetLength:
		f.Length = cardinality
	case value.FacetMinLength:
		f.MinLength = cardinality
	case value.FacetMaxLength:
		f.MaxLength = cardinality
	case value.FacetTotalDigits:
		f.TotalDigits = cardinality
	case value.FacetFractionDigits:
		f.FractionDigits = cardinality
	case value.FacetMinInclusive, value.FacetMaxInclusive, value.FacetMinExclusive, value.FacetMaxExclusive,
		value.FacetEnumeration, value.FacetPattern, value.FacetWhiteSpace:
	}
}

func setValueBoundFacet(f *value.FacetSpec, flag value.FacetMask, bound value.BoundLiteral) {
	switch flag {
	case value.FacetMinInclusive:
		f.MinInclusive = bound
	case value.FacetMaxInclusive:
		f.MaxInclusive = bound
	case value.FacetMinExclusive:
		f.MinExclusive = bound
	case value.FacetMaxExclusive:
		f.MaxExclusive = bound
	case value.FacetLength, value.FacetMinLength, value.FacetMaxLength, value.FacetTotalDigits, value.FacetFractionDigits,
		value.FacetEnumeration, value.FacetPattern, value.FacetWhiteSpace:
	}
}

func (c *compiler) compileLiteral(base SimpleTypeID, lexical string, n *schemaNode) (value.EnumerationLiteral, error) {
	literal, err := c.rt.valueBuilder.AdmitEnumeration(base, lexical, c.literalNames.of(n))
	if failure := c.literalNames.failure(); failure != nil {
		return value.EnumerationLiteral{}, failure
	}
	if err != nil {
		return value.EnumerationLiteral{}, c.facetValueError(lexical, err)
	}
	return literal, nil
}

func (c *compiler) facetValueError(lexical string, err error) error {
	return schemaValueError(c.limits, xsderrors.CodeSchemaFacet, "invalid facet value "+diagnostictext.Quote(lexical), err)
}

// schemaRegexError maps an xsdregex compile error to its schema diagnostic: a
// fixed compile limit, a defect of the pattern compiler, or else the pattern's
// syntax.
func schemaRegexError(err error) error {
	if xsdregex.IsLimit(err) {
		return xsderrors.New(xsderrors.CodeSchemaLimit, "pattern exceeds fixed compile limit: "+err.Error(), nil)
	}
	if xsdregex.IsInternal(err) {
		return xsderrors.InternalInvariant("pattern compilation failed", err)
	}
	return xsderrors.New(xsderrors.CodeSchemaFacet, "invalid pattern: "+err.Error(), nil)
}
