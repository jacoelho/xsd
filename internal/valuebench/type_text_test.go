package valuebench

import "github.com/jacoelho/xsd/internal/value"

// typeText is a value.TypeSpec whose bound and enumeration facets are lexical
// text, as a schema document states them. A literal is admitted against the
// restriction base, so a list or union that declares one is completed the way
// a schema declares it: as a restriction of a new, unfaceted list or union.
type typeText struct {
	Union    []value.TypeID
	Facets   facetText
	Base     value.TypeID
	ListItem value.TypeID
}

// facetText is a value.FacetSpec with its literals as text.
type facetText struct {
	Patterns       [][]*value.Pattern
	Enumeration    []literalText
	MinInclusive   boundText
	MaxExclusive   boundText
	MinExclusive   boundText
	MaxInclusive   boundText
	MinLength      value.CardinalityFacet
	FractionDigits value.CardinalityFacet
	TotalDigits    value.CardinalityFacet
	MaxLength      value.CardinalityFacet
	Length         value.CardinalityFacet
	Whitespace     value.WhitespaceFacet
	Fixed          value.FacetMask
}

// literalText is the text of an enumeration literal and its name context.
type literalText struct {
	Resolver value.Resolver
	Lexical  string
}

// boundText is the text of an optional ordered-bound literal.
type boundText struct {
	Lexical string
	Present bool
}

// completeText completes id from spec after admitting its literals.
func completeText(b *value.Builder, id value.TypeID, spec typeText) error {
	admitted, err := admitText(b, spec)
	if err != nil {
		return err
	}
	return b.Complete(id, admitted)
}

// admitText returns spec with its literals admitted against its base: the
// bounds, then the enumeration literals in order. It returns the first
// admission failure. For a list or union that declares a literal it first
// reserves and completes the unfaceted list or union, which becomes the base.
func admitText(b *value.Builder, spec typeText) (value.TypeSpec, error) {
	source := spec.Facets
	if spec.Base == value.NoType && source.declaresLiteral() {
		inner, err := b.Reserve()
		if err != nil {
			return value.TypeSpec{}, err
		}
		if err := b.Complete(inner, value.TypeSpec{Union: spec.Union, Base: value.NoType, ListItem: spec.ListItem}); err != nil {
			return value.TypeSpec{}, err
		}
		spec = typeText{Base: inner, ListItem: value.NoType}
	}
	facets := value.FacetSpec{
		Patterns:       source.Patterns,
		MinLength:      source.MinLength,
		FractionDigits: source.FractionDigits,
		TotalDigits:    source.TotalDigits,
		MaxLength:      source.MaxLength,
		Length:         source.Length,
		Whitespace:     source.Whitespace,
		Fixed:          source.Fixed,
	}
	var err error
	if facets.MinInclusive, err = admitBoundText(b, spec.Base, value.FacetMinInclusive, source.MinInclusive); err != nil {
		return value.TypeSpec{}, err
	}
	if facets.MinExclusive, err = admitBoundText(b, spec.Base, value.FacetMinExclusive, source.MinExclusive); err != nil {
		return value.TypeSpec{}, err
	}
	if facets.MaxInclusive, err = admitBoundText(b, spec.Base, value.FacetMaxInclusive, source.MaxInclusive); err != nil {
		return value.TypeSpec{}, err
	}
	if facets.MaxExclusive, err = admitBoundText(b, spec.Base, value.FacetMaxExclusive, source.MaxExclusive); err != nil {
		return value.TypeSpec{}, err
	}
	if len(source.Enumeration) != 0 {
		facets.Enumeration = make([]value.EnumerationLiteral, 0, len(source.Enumeration))
	}
	for _, text := range source.Enumeration {
		literal, err := b.AdmitEnumeration(spec.Base, text.Lexical, text.Resolver)
		if err != nil {
			return value.TypeSpec{}, err
		}
		facets.Enumeration = append(facets.Enumeration, literal)
	}
	return value.TypeSpec{Union: spec.Union, Facets: facets, Base: spec.Base, ListItem: spec.ListItem}, nil
}

// admitBoundText admits text for facet against base, or returns the absent
// bound when text is not present.
func admitBoundText(b *value.Builder, base value.TypeID, facet value.FacetMask, text boundText) (value.BoundLiteral, error) {
	if !text.Present {
		return value.BoundLiteral{}, nil
	}
	return b.AdmitBound(base, facet, text.Lexical)
}

func (f *facetText) declaresLiteral() bool {
	return len(f.Enumeration) != 0 || f.MinInclusive.Present || f.MinExclusive.Present || f.MaxInclusive.Present || f.MaxExclusive.Present
}
