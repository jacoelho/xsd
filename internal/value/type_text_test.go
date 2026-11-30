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
	for _, bound := range []struct {
		text  BoundText
		facet FacetMask
		into  *BoundLiteral
	}{
		{source.MinInclusive, FacetMinInclusive, &facets.MinInclusive},
		{source.MinExclusive, FacetMinExclusive, &facets.MinExclusive},
		{source.MaxInclusive, FacetMaxInclusive, &facets.MaxInclusive},
		{source.MaxExclusive, FacetMaxExclusive, &facets.MaxExclusive},
	} {
		if !bound.text.Present {
			continue
		}
		literal, err := b.AdmitBound(spec.Base, bound.facet, bound.text.Lexical)
		if err != nil {
			return TypeSpec{}, err
		}
		*bound.into = literal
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

func (f *FacetText) declaresLiteral() bool {
	return len(f.Enumeration) != 0 || f.MinInclusive.Present || f.MinExclusive.Present || f.MaxInclusive.Present || f.MaxExclusive.Present
}
