package value

// TypeText is a TypeSpec whose bound and enumeration facets are lexical
// text, as a schema document states them. A literal is admitted against the
// restriction base, so a list or union that declares one is completed the way
// a schema declares it: as a restriction of a new, unfaceted list or union.
type TypeText struct {
	Union    []TypeID
	Facets   FacetText
	Base     TypeID
	ListItem TypeID
}

// FacetText is a FacetSpec with its literals as text.
type FacetText struct {
	Patterns       [][]*Pattern
	Enumeration    []LiteralText
	MinInclusive   BoundText
	MaxExclusive   BoundText
	MinExclusive   BoundText
	MaxInclusive   BoundText
	MinLength      CardinalityFacet
	FractionDigits CardinalityFacet
	TotalDigits    CardinalityFacet
	MaxLength      CardinalityFacet
	Length         CardinalityFacet
	Whitespace     WhitespaceFacet
	Fixed          FacetMask
}

// LiteralText is the text of an enumeration literal and its name context.
type LiteralText struct {
	Resolver Resolver
	Lexical  string
}

// BoundText is the text of an optional ordered-bound literal.
type BoundText struct {
	Lexical string
	Present bool
}

// CompleteText completes id from spec after admitting its literals.
func CompleteText(b *Builder, id TypeID, spec TypeText) error {
	admitted, err := AdmitText(b, spec)
	if err != nil {
		return err
	}
	return b.Complete(id, admitted)
}

// AdmitText returns spec with its literals admitted against its base: the
// bounds, then the enumeration literals in order. It returns the first
// admission failure. For a list or union that declares a literal it first
// reserves and completes the unfaceted list or union, which becomes the base.
func AdmitText(b *Builder, spec TypeText) (TypeSpec, error) {
	source := spec.Facets
	if spec.Base == NoType && source.declaresLiteral() {
		inner, err := b.Reserve()
		if err != nil {
			return TypeSpec{}, err
		}
		if err := b.Complete(inner, TypeSpec{Union: spec.Union, Base: NoType, ListItem: spec.ListItem}); err != nil {
			return TypeSpec{}, err
		}
		spec = TypeText{Base: inner, ListItem: NoType}
	}
	facets := FacetSpec{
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
	if facets.MinInclusive, err = admitBoundText(b, spec.Base, FacetMinInclusive, source.MinInclusive); err != nil {
		return TypeSpec{}, err
	}
	if facets.MinExclusive, err = admitBoundText(b, spec.Base, FacetMinExclusive, source.MinExclusive); err != nil {
		return TypeSpec{}, err
	}
	if facets.MaxInclusive, err = admitBoundText(b, spec.Base, FacetMaxInclusive, source.MaxInclusive); err != nil {
		return TypeSpec{}, err
	}
	if facets.MaxExclusive, err = admitBoundText(b, spec.Base, FacetMaxExclusive, source.MaxExclusive); err != nil {
		return TypeSpec{}, err
	}
	if len(source.Enumeration) != 0 {
		facets.Enumeration = make([]EnumerationLiteral, 0, len(source.Enumeration))
	}
	for _, text := range source.Enumeration {
		literal, err := b.AdmitEnumeration(spec.Base, text.Lexical, text.Resolver)
		if err != nil {
			return TypeSpec{}, err
		}
		facets.Enumeration = append(facets.Enumeration, literal)
	}
	return TypeSpec{Union: spec.Union, Facets: facets, Base: spec.Base, ListItem: spec.ListItem}, nil
}

// admitBoundText admits text for facet against base, or returns the absent
// bound when text is not present.
func admitBoundText(b *Builder, base TypeID, facet FacetMask, text BoundText) (BoundLiteral, error) {
	if !text.Present {
		return BoundLiteral{}, nil
	}
	return b.AdmitBound(base, facet, text.Lexical)
}

func (f *FacetText) declaresLiteral() bool {
	return len(f.Enumeration) != 0 || f.MinInclusive.Present || f.MinExclusive.Present || f.MaxInclusive.Present || f.MaxExclusive.Present
}
