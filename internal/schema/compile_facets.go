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
	state := compiledFacetState{restriction: parent, unavailable: unavailable}
	for child := range parent.xsdChildren() {
		if !isFacetLocal(child.local) {
			continue
		}
		if err := c.compileFacetChild(child, st, base, &state); err != nil {
			return err
		}
	}
	if err := checkBoundKinds(state.stepFacets); err != nil {
		return err
	}
	state.apply(st)
	return nil
}

// checkBoundKinds rejects a restriction step that declares an inclusive and
// an exclusive bound of one side (Datatypes minInclusive-minExclusive and
// maxInclusive-maxExclusive). It reads only the facets the step declares, so
// it also holds for a base lost to optional-import recovery.
func checkBoundKinds(declared value.FacetMask) error {
	if declared&(value.FacetMinInclusive|value.FacetMinExclusive) == value.FacetMinInclusive|value.FacetMinExclusive {
		return xsderrors.New(xsderrors.CodeSchemaFacet, "minInclusive and minExclusive cannot both be specified", nil)
	}
	if declared&(value.FacetMaxInclusive|value.FacetMaxExclusive) == value.FacetMaxInclusive|value.FacetMaxExclusive {
		return xsderrors.New(xsderrors.CodeSchemaFacet, "maxInclusive and maxExclusive cannot both be specified", nil)
	}
	return nil
}

type compiledFacetState struct {
	// restriction is the element whose facet children the state compiles.
	restriction      *schemaNode
	valueEnumeration []value.EnumerationLiteral
	valuePatterns    []*value.Pattern
	stepFacets       value.FacetMask
	// unavailable marks a base lost to optional-import recovery. Bound and
	// enumeration literals are then skipped rather than evaluated, while
	// source checks and facets decidable without the base still run.
	unavailable bool
}

func (s *compiledFacetState) apply(st *simpleTypeDraft) {
	if len(s.valueEnumeration) != 0 {
		st.spec.Facets.Enumeration = s.valueEnumeration
	}
	if len(s.valuePatterns) != 0 {
		st.spec.Facets.Patterns = s.valuePatterns
	}
}

func (c *compiler) compileFacetChild(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, state *compiledFacetState) error {
	flag, err := c.validateFacetChildSource(child, base)
	if err != nil {
		return err
	}
	state.stepFacets |= flag
	facet, err := facetAttrs(child, flag)
	if err != nil {
		return err
	}
	return c.compileFacetValue(child, st, base, state, facet)
}

// validateFacetChildSource returns the facet child declares after checking
// that base, the type the restriction derives from, admits it. A facet the
// restriction repeats was rejected at its start tag; see
// childOrderState.acceptFacet.
func (c *compiler) validateFacetChildSource(child *schemaNode, base SimpleTypeID) (value.FacetMask, error) {
	if _, err := requiredSemanticSource[*schemaFacetSource](child); err != nil {
		return 0, err
	}
	mask, err := validateFacetSource(c.rt.valueBuilder, base, child.local)
	if err != nil {
		return 0, withSchemaCompileLocation(child, err)
	}
	return mask, nil
}

// baseLiteralFacets are the facets whose literals are values of the base
// type, which a restriction of an unavailable base cannot evaluate.
const baseLiteralFacets = value.FacetMinInclusive | value.FacetMaxInclusive | value.FacetMinExclusive | value.FacetMaxExclusive | value.FacetEnumeration

func (c *compiler) compileFacetValue(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, state *compiledFacetState, facet facetInput) error {
	if state.unavailable && facet.flag&baseLiteralFacets != 0 {
		return nil
	}
	switch facet.flag {
	case value.FacetLength, value.FacetMinLength, value.FacetMaxLength, value.FacetTotalDigits, value.FacetFractionDigits:
		compileSizeFacet(st, facet)
		return nil
	case value.FacetMinInclusive, value.FacetMaxInclusive, value.FacetMinExclusive, value.FacetMaxExclusive:
		return c.compileBoundFacet(child, st, base, facet)
	case value.FacetEnumeration:
		return c.compileEnumerationFacet(child, base, facet.value, state)
	case value.FacetPattern:
		return c.compilePatternFacet(child, facet.parsed.pattern, state)
	case value.FacetWhiteSpace:
		compileWhitespaceFacet(st, facet)
		return nil
	}
	return nil
}

func (c *compiler) compileEnumerationFacet(child *schemaNode, literalType SimpleTypeID, lexical string, state *compiledFacetState) error {
	literal, err := c.compileLiteral(literalType, lexical, child)
	if err != nil {
		return withSchemaCompileLocation(child, err)
	}
	if state.valueEnumeration == nil {
		state.valueEnumeration = make([]value.EnumerationLiteral, 0, enumerationFacets(state.restriction))
	}
	state.valueEnumeration = append(state.valueEnumeration, literal)
	return nil
}

// enumerationFacets returns the number of enumeration facets restriction
// declares, the capacity that holds its admitted literals without growing.
func enumerationFacets(restriction *schemaNode) int {
	count := 0
	for child := range restriction.xsdChildren() {
		if child.local == vocab.XSDFacetEnumeration {
			count++
		}
	}
	return count
}

// compilePatternFacet adds pattern, which the facet's start tag admitted, to
// the patterns of the restriction step.
func (*compiler) compilePatternFacet(child *schemaNode, pattern *xsdregex.Pattern, state *compiledFacetState) error {
	if pattern == nil {
		return withSchemaCompileLocation(child, xsderrors.InternalInvariant("pattern facet was not admitted at its start tag", nil))
	}
	state.valuePatterns = append(state.valuePatterns, pattern)
	return nil
}

type facetInput struct {
	value  string
	parsed facetValue
	flag   value.FacetMask
}

func facetAttrs(n *schemaNode, flag value.FacetMask) (facetInput, error) {
	source, err := requiredSemanticSource[*schemaFacetSource](n)
	if err != nil {
		return facetInput{}, err
	}
	lexical := source.Value.Value
	return facetInput{value: lexical, parsed: source.Parsed, flag: flag}, nil
}

func compileSizeFacet(st *simpleTypeDraft, facet facetInput) {
	setValueCardinalityFacet(&st.spec.Facets, facet.flag, facet.parsed.size)
	if facet.parsed.fixed {
		st.spec.Facets.Fixed |= facet.flag
	}
}

// compileBoundFacet admits an ordered-bound literal against its base. Ordered
// primitives have no QName or NOTATION values, so the literal carries no name
// resolver.
func (c *compiler) compileBoundFacet(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, facet facetInput) error {
	literal, err := c.rt.valueBuilder.AdmitBound(base, facet.flag, facet.value)
	if err != nil {
		return withSchemaCompileLocation(child, c.facetValueError(facet.value, err))
	}
	setValueBoundFacet(&st.spec.Facets, facet, literal)
	return nil
}

func compileWhitespaceFacet(st *simpleTypeDraft, facet facetInput) {
	st.spec.Facets.Whitespace = value.WhitespaceFacet{Mode: facet.parsed.whitespace, Present: true}
	if facet.parsed.fixed {
		st.spec.Facets.Fixed |= value.FacetWhiteSpace
	}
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

func setValueBoundFacet(f *value.FacetSpec, facet facetInput, bound value.BoundLiteral) {
	switch facet.flag {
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
	if facet.parsed.fixed {
		f.Fixed |= facet.flag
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
	if err == nil {
		return nil
	}
	if xsdregex.IsLimit(err) {
		return xsderrors.New(xsderrors.CodeSchemaLimit, "pattern exceeds fixed compile limit: "+err.Error(), nil)
	}
	if xsdregex.IsInternal(err) {
		return xsderrors.InternalInvariant("pattern compilation failed", err)
	}
	return xsderrors.New(xsderrors.CodeSchemaFacet, "invalid pattern: "+err.Error(), nil)
}
