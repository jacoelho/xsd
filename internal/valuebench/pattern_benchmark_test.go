package valuebench

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

func BenchmarkSimplePatternVariableNoMatchGroupScratch(b *testing.B) {
	pattern, err := xsdregex.Compile(`[a-z]{0,}[a-z]{0,}x`)
	if err != nil {
		b.Fatal(err)
	}
	patterns := make([]*value.Pattern, 8)
	for i := range patterns {
		patterns[i] = pattern
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		b.Fatalf("Reserve() error = %v", err)
	}
	err = builder.Complete(id, value.TypeSpec{
		Base:     value.BuiltinType(value.PrimitiveString),
		ListItem: value.NoType,
		Facets:   value.FacetSpec{Patterns: [][]*value.Pattern{patterns}},
	})
	if err != nil {
		b.Fatal(err)
	}
	program, err := sealAll(builder)
	if err != nil {
		b.Fatal(err)
	}
	input := strings.Repeat("a", 4096)
	var scratch value.Scratch
	if _, err := program.Validate(id, input, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, &scratch); !errors.Is(err, value.ErrFacet) {
		b.Fatalf("pattern validation = %v; want %v", err, value.ErrFacet)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := program.Validate(id, input, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, &scratch); !errors.Is(err, value.ErrFacet) {
			b.Fatalf("pattern validation = %v; want %v", err, value.ErrFacet)
		}
	}
}
