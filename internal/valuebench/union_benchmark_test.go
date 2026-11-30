package valuebench

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

func BenchmarkPublishedRawUnionLateMember(b *testing.B) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	booleanID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = builder.Complete(booleanID, value.TypeSpec{
		Base:     value.BuiltinType(value.PrimitiveBoolean),
		ListItem: value.NoType,
	})
	if err != nil {
		b.Fatal(err)
	}
	stringID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = builder.Complete(stringID, value.TypeSpec{
		Facets:   value.FacetSpec{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}},
		Base:     value.BuiltinType(value.PrimitiveString),
		ListItem: value.NoType,
	})
	if err != nil {
		b.Fatal(err)
	}
	unionID, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = builder.Complete(unionID, value.TypeSpec{
		Base:     value.NoType,
		ListItem: value.NoType,
		Union:    []value.TypeID{booleanID, stringID},
	})
	if err != nil {
		b.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		b.Fatal(err)
	}
	raw := []byte("value")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := program.ValidateBytes(unionID, raw, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPublishedUnionRejectedMember(b *testing.B) {
	pattern, err := xsdregex.Compile(`[0-9]+`)
	if err != nil {
		b.Fatal(err)
	}
	integerID, ok := builtinTypeID("integer")
	if !ok {
		b.Fatal("missing integer builtin")
	}
	for _, fixture := range []struct {
		name, input string
		first       value.TypeSpec
	}{
		{name: "Enumeration", input: "waiting", first: value.TypeSpec{
			Base: value.BuiltinType(value.PrimitiveString), ListItem: value.NoType,
			Facets: value.FacetSpec{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}, Enumeration: []value.LiteralSpec{{Lexical: "ready", Type: value.NoType}}},
		}},
		{name: "Pattern", input: "other", first: value.TypeSpec{
			Base: value.BuiltinType(value.PrimitiveString), ListItem: value.NoType,
			Facets: value.FacetSpec{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}, Patterns: [][]*value.Pattern{{pattern}}},
		}},
		{name: "IntegerBound", input: "9", first: value.TypeSpec{
			Base: integerID, ListItem: value.NoType,
			Facets: value.FacetSpec{MinInclusive: value.BoundFacet{
				LiteralSpec: value.LiteralSpec{Lexical: "10", Type: value.NoType}, Present: true,
			}},
		}},
		{name: "ListItem", input: "1 other", first: value.TypeSpec{
			Base: value.NoType, ListItem: integerID,
		}},
		{name: "ListLength", input: "1 2 3", first: value.TypeSpec{
			Base: value.NoType, ListItem: integerID,
			Facets: value.FacetSpec{Length: value.CardinalityFacet{Value: 2, Present: true}},
		}},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			firstID, reserveErr := builder.Reserve()
			if reserveErr != nil {
				b.Fatal(reserveErr)
			}
			if completeErr := builder.Complete(firstID, fixture.first); completeErr != nil {
				b.Fatal(completeErr)
			}
			stringID := value.BuiltinType(value.PrimitiveString)
			unionID, reserveErr := builder.Reserve()
			if reserveErr != nil {
				b.Fatal(reserveErr)
			}
			if completeErr := builder.Complete(unionID, value.TypeSpec{
				Base: value.NoType, ListItem: value.NoType,
				Union: []value.TypeID{firstID, stringID},
			}); completeErr != nil {
				b.Fatal(completeErr)
			}
			program, sealErr := sealAll(builder)
			if sealErr != nil {
				b.Fatal(sealErr)
			}
			raw := []byte(fixture.input)
			for _, api := range []string{"string", "bytes", "admitted"} {
				b.Run(api, func(b *testing.B) {
					var scratch value.Scratch
					validate := func(needs value.Needs) (value.Value, error) {
						switch api {
						case "bytes":
							return program.ValidateBytes(unionID, raw, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, &scratch)
						case "admitted":
							return program.ValidateAdmitted(unionID, fixture.input, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, &scratch)
						default:
							return program.Validate(unionID, fixture.input, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, &scratch)
						}
					}
					projected, validationErr := validate(value.NeedCanonical | value.NeedIdentity)
					if validationErr != nil || projected.Type() != unionID || projected.CanonicalText() != fixture.input || !projected.HasIdentity() {
						b.Fatalf("projected validation: type=%d canonical=%q identity=%t error=%v", projected.Type(), projected.CanonicalText(), projected.HasIdentity(), validationErr)
					}
					unprojected, validationErr := validate(0)
					if validationErr != nil || unprojected.Type() != unionID || unprojected.CanonicalText() != "" || unprojected.HasIdentity() {
						b.Fatalf("unprojected validation: type=%d canonical=%q identity=%t error=%v", unprojected.Type(), unprojected.CanonicalText(), unprojected.HasIdentity(), validationErr)
					}
					b.ReportAllocs()
					for b.Loop() {
						if _, validationErr := validate(0); validationErr != nil {
							b.Fatal(validationErr)
						}
					}
				})
			}
		})
	}
}
