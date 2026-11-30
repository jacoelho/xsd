package schema

import (
	"slices"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
	"github.com/jacoelho/xsd/xsderrors"
)

// compileFacetChildren admits source facet syntax and records one local facet
// step in the draft's value specification. value.Builder admits each bound and enumeration literal
// against the base (AdmitBoundLiteral, Validate); effective inheritance, bound
// ordering, and fixed-facet derivation are owned by value.Builder.Complete.
func (c *compiler) compileFacetChildren(parent *schemaNode, st *simpleTypeDraft, base SimpleTypeID) error {
	state := compiledFacetState{unavailable: c.rt.simpleTypeUnavailable[base]}
	for child := range parent.xsdChildren() {
		if !isFacetLocal(child.local) {
			continue
		}
		if err := c.compileFacetChild(child, st, base, &state); err != nil {
			return err
		}
	}
	if !state.unavailable {
		state.apply(st)
	}
	step := orderedFacetStep{
		MinInclusive: state.stepFacets&value.FacetMinInclusive != 0,
		MinExclusive: state.stepFacets&value.FacetMinExclusive != 0,
		MaxInclusive: state.stepFacets&value.FacetMaxInclusive != 0,
		MaxExclusive: state.stepFacets&value.FacetMaxExclusive != 0,
	}
	if err := validateOrderedFacetStep(step); err != nil {
		return xsderrors.Schema(xsderrors.CodeSchemaFacet, err.Error(), nil)
	}
	if state.unavailable {
		state.apply(st)
	}
	return nil
}

type compiledFacetState struct {
	valueEnumeration []value.LiteralSpec
	valuePatterns    []*value.Pattern
	stepFacets       value.FacetMask
	// unavailable marks a base lost to optional-import recovery. Bound and
	// enumeration literals are then skipped rather than evaluated, while
	// source checks and facets decidable without the base still run.
	unavailable bool
}

func (s *compiledFacetState) apply(st *simpleTypeDraft) {
	if len(s.valueEnumeration) != 0 {
		st.spec.Facets.Enumeration = slices.Clone(s.valueEnumeration)
	}
	if len(s.valuePatterns) != 0 {
		// Patterns declared by one restriction step form one OR group. The
		// value builder intersects groups inherited through the base chain.
		st.spec.Facets.Patterns = append(st.spec.Facets.Patterns, slices.Clone(s.valuePatterns))
	}
}

func (c *compiler) compileFacetChild(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, state *compiledFacetState) error {
	flag, err := validateFacetChildSource(child, st)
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
// that the base type admits it. A facet the restriction repeats was rejected
// at its start tag; see childOrderState.acceptFacet.
func validateFacetChildSource(child *schemaNode, st *simpleTypeDraft) (value.FacetMask, error) {
	if _, err := requiredSemanticSource[*schemaFacetSource](child); err != nil {
		return 0, err
	}
	mask, err := validateFacetSource(facetSource{
		Local: child.local, Variety: st.restricted.Variety, Primitive: st.restricted.Primitive,
	})
	if err != nil {
		return 0, withSchemaCompileLocation(child, err)
	}
	return mask, nil
}

func (c *compiler) compileFacetValue(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, state *compiledFacetState, facet facetInput) error {
	switch facet.flag {
	case value.FacetLength, value.FacetMinLength, value.FacetMaxLength, value.FacetTotalDigits, value.FacetFractionDigits:
		compileSizeFacet(st, facet)
		return nil
	case value.FacetMinInclusive, value.FacetMaxInclusive, value.FacetMinExclusive, value.FacetMaxExclusive:
		return c.compileBoundFacet(child, st, base, facet, state)
	case value.FacetEnumeration:
		if state.unavailable {
			return nil
		}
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
	literal, err := c.compileLiteral(literalType, lexical, schemaQNameResolver(child))
	if err != nil {
		return withSchemaCompileLocation(child, err)
	}
	state.valueEnumeration = append(state.valueEnumeration, literal)
	return nil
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
	fixed  bool
}

func facetAttrs(n *schemaNode, flag value.FacetMask) (facetInput, error) {
	source, err := requiredSemanticSource[*schemaFacetSource](n)
	if err != nil {
		return facetInput{}, err
	}
	lexical := source.Value.Value
	return facetInput{value: lexical, parsed: source.Parsed, flag: flag, fixed: source.Parsed.fixed}, nil
}

func compileSizeFacet(st *simpleTypeDraft, facet facetInput) {
	setValueCardinalityFacet(&st.spec.Facets, facet.flag, facet.parsed.size)
	if facet.fixed {
		st.spec.Facets.Fixed |= facet.flag
	}
}

// compileBoundFacet admits an ordered-bound literal against its base. Ordered
// primitives have no QName or NOTATION values, so the literal carries no name
// resolver.
func (c *compiler) compileBoundFacet(child *schemaNode, st *simpleTypeDraft, base SimpleTypeID, facet facetInput, state *compiledFacetState) error {
	if state.unavailable {
		return nil
	}
	if err := c.ensureValueBuilder().AdmitBoundLiteral(base, facet.flag, facet.value); err != nil {
		return withSchemaCompileLocation(child, c.facetValueError(facet.value, err))
	}
	setValueBoundFacet(&st.spec.Facets, facet, value.LiteralSpec{Lexical: facet.value, Type: base})
	return nil
}

func compileWhitespaceFacet(st *simpleTypeDraft, facet facetInput) {
	st.spec.Facets.Whitespace = value.WhitespaceFacet{Mode: facet.parsed.whitespace, Present: true}
	if facet.fixed {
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

func setValueBoundFacet(f *value.FacetSpec, facet facetInput, literal value.LiteralSpec) {
	bound := value.BoundFacet{LiteralSpec: literal, Present: true}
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
	if facet.fixed {
		f.Fixed |= facet.flag
	}
}

func (c *compiler) compileLiteral(base SimpleTypeID, lexical string, resolve value.QNameResolver) (value.LiteralSpec, error) {
	_, names, err := c.validateValue(base, lexical, resolve, value.NeedCanonical|value.NeedIdentity)
	if err != nil {
		return value.LiteralSpec{}, c.facetValueError(lexical, err)
	}
	literal := value.LiteralSpec{
		Lexical: lexical,
		Type:    base,
		Resolver: value.Resolver{Notation: func(namespace, local string) bool {
			q, ok := c.rt.lookupQName(namespace, local)
			return ok && c.rt.notationDeclared(q)
		}},
	}
	if len(names) != 0 {
		replay, replayErr := newValueConstraintNameReplay(names)
		if replayErr != nil {
			return value.LiteralSpec{}, c.facetValueError(lexical, replayErr)
		}
		literal.Resolver.QName = replay.ResolveQName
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
		return xsderrors.Schema(xsderrors.CodeSchemaLimit, "pattern exceeds fixed compile limit: "+err.Error(), nil)
	}
	if xsdregex.IsInternal(err) {
		return xsderrors.InternalInvariant("pattern compilation failed", err)
	}
	return xsderrors.Schema(xsderrors.CodeSchemaFacet, "invalid pattern: "+err.Error(), nil)
}
